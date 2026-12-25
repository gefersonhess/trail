package mermaid

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

//go:embed assets/resvg.wasm
var resvgCode []byte

//go:embed assets/LiberationSans-Regular.ttf
var regular []byte

//go:embed assets/LiberationSans-Bold.ttf
var bold []byte

//go:embed assets/LiberationSans-Italic.ttf
var italic []byte

// maxPages bounds resvg's memory at 512 MiB, far more than the biggest
// picture takes.
const maxPages = 512 << 20 / 65536

// resvg rasterises SVG with resvg's WebAssembly build for JavaScript.
type resvg struct {
	cacheDir string
	cache    wazero.CompilationCache
	runtime  wazero.Runtime
	module   wazero.CompiledModule
}

func (r *resvg) load(ctx context.Context) error {
	cache := wazero.NewCompilationCache()
	if r.cacheDir != "" {
		c, err := wazero.NewCompilationCacheWithDir(r.cacheDir)
		if err != nil {
			return fmt.Errorf("opening the cache: %w", err)
		}
		cache = c
	}
	r.cache = cache
	// The engines outlive the diagram that loads them.
	ctx = context.WithoutCancel(ctx)
	r.runtime = wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithCompilationCache(cache).
		WithMemoryLimitPages(maxPages))
	if err := exportGlue(ctx, r.runtime); err != nil {
		return errors.Join(err, r.close(ctx))
	}
	module, err := r.runtime.CompileModule(ctx, resvgCode)
	if err != nil {
		return errors.Join(fmt.Errorf("compiling resvg: %w", err), r.close(ctx))
	}
	r.module = module
	return nil
}

func (r *resvg) close(ctx context.Context) error {
	var errs []error
	if r.runtime != nil {
		errs = append(errs, r.runtime.Close(ctx))
	}
	if r.cache != nil {
		errs = append(errs, r.cache.Close(ctx))
	}
	r.runtime, r.cache, r.module = nil, nil, nil
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("closing resvg: %w", err)
	}
	return nil
}

type options struct {
	Background string      `json:"background,omitempty"`
	FitTo      fitTo       `json:"fitTo"`
	Font       fontOptions `json:"font"`
}

type fitTo struct {
	Mode  string  `json:"mode"`
	Value float64 `json:"value"`
}

type fontOptions struct {
	Default   string `json:"defaultFontFamily"`
	Sans      string `json:"sansSerifFamily"`
	Monospace string `json:"monospaceFamily"`
}

// rasterise draws an SVG as a PNG, zoom pixels to each of its own. It can't
// be stopped halfway: making wazero check for that takes five times as long.
// The bounds on the SVG and its pixels keep it short instead.
func (r *resvg) rasterise(ctx context.Context, svg, background string, zoom float64) (_ []byte, err error) {
	if r.module == nil {
		if err := r.load(ctx); err != nil {
			return nil, err
		}
	}
	opts, err := json.Marshal(options{
		Background: background,
		FitTo:      fitTo{Mode: "zoom", Value: zoom},
		Font:       fontOptions{Default: fontFamily, Sans: fontFamily, Monospace: fontFamily},
	})
	if err != nil {
		return nil, fmt.Errorf("encoding the options: %w", err)
	}
	// Each picture gets its own instance, so nothing a diagram does to
	// resvg's memory reaches the next one.
	h := &heap{values: map[uint32]any{}}
	ctx = context.WithValue(ctx, heapKey{}, h)
	mod, err := r.runtime.InstantiateModule(ctx, r.module, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("starting resvg: %w", err)
	}
	defer func() {
		if cerr := mod.Close(context.WithoutCancel(ctx)); cerr != nil && err == nil {
			err = fmt.Errorf("closing resvg's instance: %w", cerr)
		}
	}()
	return h.draw(ctx, mod, svg, string(opts))
}

func (h *heap) draw(ctx context.Context, mod api.Module, svg, opts string) ([]byte, error) {
	optsPtr, err := pass(ctx, mod, opts)
	if err != nil {
		return nil, err
	}
	image, err := h.call(ctx, mod, "resvg_new", h.add(svg), optsPtr, uint64(len(opts)), h.add([][]byte{regular, bold, italic}))
	if err != nil {
		return nil, err
	}
	rendered, err := h.call(ctx, mod, "resvg_render", image)
	if err != nil {
		return nil, err
	}
	encoded, err := h.call(ctx, mod, "renderedimage_asPng", rendered)
	if err != nil {
		return nil, err
	}
	png, ok := h.get(encoded).([]byte)
	if !ok {
		return nil, errors.New("resvg answered no picture")
	}
	return png, nil
}

// call runs an exported function that writes its answer, and whether it is
// an error, where its first argument points.
func (h *heap) call(ctx context.Context, mod api.Module, name string, args ...uint64) (uint64, error) {
	const answerSize = 16
	ret, err := invoke(ctx, mod, "__wbindgen_add_to_stack_pointer", api.EncodeI32(-answerSize))
	if err != nil {
		return 0, err
	}
	if _, err := invoke(ctx, mod, name, append([]uint64{ret}, args...)...); err != nil {
		return 0, err
	}
	at := api.DecodeU32(ret)
	mem := mod.Memory()
	value, ok := mem.ReadUint32Le(at)
	thrown, ok2 := mem.ReadUint32Le(at + 4)
	bad, ok3 := mem.ReadUint32Le(at + 8)
	if !ok || !ok2 || !ok3 {
		return 0, errors.New("resvg answered outside its memory")
	}
	if bad != 0 {
		if err, ok := h.get(uint64(thrown)).(error); ok {
			return 0, err
		}
		return 0, errors.New("resvg said no reason")
	}
	if _, err := invoke(ctx, mod, "__wbindgen_add_to_stack_pointer", api.EncodeI32(answerSize)); err != nil {
		return 0, err
	}
	return uint64(value), nil
}

// invoke runs an exported function that answers one value or none.
func invoke(ctx context.Context, mod api.Module, name string, args ...uint64) (uint64, error) {
	fn := mod.ExportedFunction(name)
	if fn == nil {
		return 0, errors.New("resvg lacks a function it should have")
	}
	out, err := fn.Call(ctx, args...)
	if err != nil {
		return 0, fmt.Errorf("running resvg: %w", err)
	}
	if len(out) == 0 {
		return 0, nil
	}
	return out[0], nil
}

// pass copies a string into the module's memory, which then owns it.
func pass(ctx context.Context, mod api.Module, s string) (uint64, error) {
	ptr, err := invoke(ctx, mod, "__wbindgen_malloc", uint64(len(s)), 1)
	if err != nil {
		return 0, err
	}
	if !mod.Memory().WriteString(api.DecodeU32(ptr), s) {
		return 0, errors.New("resvg has no room for the diagram")
	}
	return ptr, nil
}
