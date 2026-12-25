package mermaid

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// heap holds the values resvg's module knows by number. wasm-bindgen
// generated the module to run beside JavaScript, so it asks its host for
// strings, arrays and iterators as JavaScript would keep them.
type heap struct {
	values map[uint32]any
	last   uint32
}

type (
	// memory stands for the module's memory, and view for part of it.
	memory struct{}
	view   struct{ from, size uint32 }

	iterator struct{ rest [][]byte }
	step     struct {
		value []byte
		done  bool
	}
)

func (h *heap) add(v any) uint64 {
	h.last++
	h.values[h.last] = v
	return uint64(h.last)
}

func (h *heap) get(i uint64) any { return h.values[api.DecodeU32(i)] }

// bytes is what a Uint8Array would hold: the host's own bytes, or the
// module's, which a write to reaches.
func (h *heap) bytes(mod api.Module, i uint64) []byte {
	switch v := h.get(i).(type) {
	case []byte:
		return v
	case view:
		b, _ := mod.Memory().Read(v.from, v.size)
		return b
	case memory:
		b, _ := mod.Memory().Read(0, mod.Memory().Size())
		return b
	}
	return nil
}

type heapKey struct{}

// glue is a function the module imports. Its error ends the module's call.
type glue struct {
	name    string
	params  int
	results int
	fn      func(ctx context.Context, h *heap, mod api.Module, args []uint64) (uint64, error)
}

var errGlue = errors.New("resvg asked for something it wasn't given")

// exportGlue provides what the module imports, under the names
// wasm-bindgen gave this build. Another build of resvg has other names and
// fails to start.
func exportGlue(ctx context.Context, rt wazero.Runtime) error {
	host := rt.NewHostModuleBuilder("wbg")
	for _, g := range glues {
		run := api.GoModuleFunc(func(ctx context.Context, mod api.Module, stack []uint64) {
			err := errGlue
			var out uint64
			if h, ok := ctx.Value(heapKey{}).(*heap); ok {
				out, err = g.fn(ctx, h, mod, stack[:g.params])
			}
			if err != nil {
				panic(err) //nolint:forbidigo // how a wazero host function ends the call: the runtime recovers it and returns it
			}
			if g.results > 0 {
				stack[0] = out
			}
		})
		host.NewFunctionBuilder().WithGoModuleFunction(run, i32s(g.params), i32s(g.results)).Export(g.name)
	}
	if _, err := host.Instantiate(ctx); err != nil {
		return fmt.Errorf("preparing resvg's host: %w", err)
	}
	return nil
}

func i32s(n int) []api.ValueType { return bytes.Repeat([]byte{api.ValueTypeI32}, n) }

func text(mod api.Module, ptr, size uint64) string {
	b, _ := mod.Memory().Read(api.DecodeU32(ptr), api.DecodeU32(size))
	return string(b)
}

func boolean(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

var glues = []glue{
	{"__wbindgen_throw", 2, 0, func(_ context.Context, _ *heap, mod api.Module, a []uint64) (uint64, error) {
		return 0, errors.New(text(mod, a[0], a[1]))
	}},
	{"__wbg_new_28c511d9baebfa89", 2, 1, func(_ context.Context, h *heap, mod api.Module, a []uint64) (uint64, error) {
		return h.add(errors.New(text(mod, a[0], a[1]))), nil
	}},
	{"__wbindgen_string_new", 2, 1, func(_ context.Context, h *heap, mod api.Module, a []uint64) (uint64, error) {
		return h.add(text(mod, a[0], a[1])), nil
	}},
	{"__wbindgen_string_get", 2, 0, func(ctx context.Context, h *heap, mod api.Module, a []uint64) (uint64, error) {
		s, ok := h.get(a[1]).(string)
		var ptr uint64
		if ok {
			p, err := pass(ctx, mod, s)
			if err != nil {
				return 0, err
			}
			ptr = p
		}
		at := api.DecodeU32(a[0])
		if !mod.Memory().WriteUint32Le(at, api.DecodeU32(ptr)) || !mod.Memory().WriteUint32Le(at+4, uint32(len(s))) {
			return 0, errGlue
		}
		return 0, nil
	}},
	{"__wbindgen_object_drop_ref", 1, 0, func(_ context.Context, h *heap, _ api.Module, a []uint64) (uint64, error) {
		delete(h.values, api.DecodeU32(a[0]))
		return 0, nil
	}},

	{"__wbindgen_memory", 0, 1, func(_ context.Context, h *heap, _ api.Module, _ []uint64) (uint64, error) {
		return h.add(memory{}), nil
	}},
	{"__wbg_buffer_12d079cc21e14bdb", 1, 1, func(_ context.Context, h *heap, _ api.Module, _ []uint64) (uint64, error) {
		return h.add(memory{}), nil
	}},
	{"__wbg_newwithbyteoffsetandlength_aa4a17c33a06e5cb", 3, 1, func(_ context.Context, h *heap, _ api.Module, a []uint64) (uint64, error) {
		return h.add(view{from: api.DecodeU32(a[1]), size: api.DecodeU32(a[2])}), nil
	}},
	{"__wbg_new_63b92bc8671ed464", 1, 1, func(_ context.Context, h *heap, mod api.Module, a []uint64) (uint64, error) {
		if _, ok := h.get(a[0]).(memory); ok {
			return h.add(memory{}), nil
		}
		return h.add(bytes.Clone(h.bytes(mod, a[0]))), nil
	}},
	{"__wbg_instanceof_Uint8Array_2b3bbecd033d19f6", 1, 1, func(_ context.Context, h *heap, mod api.Module, a []uint64) (uint64, error) {
		return boolean(h.bytes(mod, a[0]) != nil), nil
	}},
	{"__wbg_length_c20a40f15020d68a", 1, 1, func(_ context.Context, h *heap, mod api.Module, a []uint64) (uint64, error) {
		return uint64(len(h.bytes(mod, a[0]))), nil
	}},
	{"__wbg_set_a47bac70306a19a7", 3, 0, func(_ context.Context, h *heap, mod api.Module, a []uint64) (uint64, error) {
		dst, src, from := h.bytes(mod, a[0]), h.bytes(mod, a[1]), int(api.DecodeU32(a[2]))
		if from+len(src) > len(dst) {
			return 0, errGlue
		}
		copy(dst[from:], src)
		return 0, nil
	}},

	{"__wbg_values_839f3396d5aac002", 1, 1, func(_ context.Context, h *heap, _ api.Module, a []uint64) (uint64, error) {
		list, ok := h.get(a[0]).([][]byte)
		if !ok {
			return 0, errGlue
		}
		return h.add(&iterator{rest: list}), nil
	}},
	{"__wbg_next_196c84450b364254", 1, 1, func(_ context.Context, h *heap, _ api.Module, a []uint64) (uint64, error) {
		it, ok := h.get(a[0]).(*iterator)
		if !ok {
			return 0, errGlue
		}
		if len(it.rest) == 0 {
			return h.add(step{done: true}), nil
		}
		s := step{value: it.rest[0]}
		it.rest = it.rest[1:]
		return h.add(s), nil
	}},
	{"__wbg_done_298b57d23c0fc80c", 1, 1, func(_ context.Context, h *heap, _ api.Module, a []uint64) (uint64, error) {
		s, ok := h.get(a[0]).(step)
		if !ok {
			return 0, errGlue
		}
		return boolean(s.done), nil
	}},
	{"__wbg_value_d93c65011f51a456", 1, 1, func(_ context.Context, h *heap, _ api.Module, a []uint64) (uint64, error) {
		s, ok := h.get(a[0]).(step)
		if !ok {
			return 0, errGlue
		}
		return h.add(s.value), nil
	}},

	// Only listing an SVG's images makes arrays, and trail never asks for it.
	{"__wbg_new_16b304a2cfa7ff4a", 0, 1, func(context.Context, *heap, api.Module, []uint64) (uint64, error) {
		return 0, errGlue
	}},
	{"__wbg_push_a5b05aedc7234f9f", 2, 1, func(context.Context, *heap, api.Module, []uint64) (uint64, error) {
		return 0, errGlue
	}},
}
