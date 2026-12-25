package mermaid

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/dop251/goja"
)

//go:embed assets/pele.js
var peleSource string

const (
	// maxCallStack ends runaway recursion as a JavaScript error. The engine's
	// own limit is higher than a Go stack can grow, which would end trail.
	maxCallStack = 4000

	// maxDiagramSide, in CSS pixels, is past any diagram readable in a window.
	maxDiagramSide = 20_000
)

// pele runs Pele, which lays Mermaid out as SVG without a browser.
type pele struct {
	vm     *goja.Runtime
	render goja.Callable
}

type layout struct {
	svg           string
	width, height int
}

func (p *pele) load() error {
	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStack)
	if _, err := vm.RunScript("pele.js", peleSource); err != nil {
		return fmt.Errorf("loading pele: %w", err)
	}
	lib := vm.Get("pele")
	if lib == nil {
		return errors.New("loading pele: it defines no pele object")
	}
	render, ok := goja.AssertFunction(lib.ToObject(vm).Get("render"))
	if !ok {
		return errors.New("loading pele: it has no render function")
	}
	p.vm, p.render = vm, render
	return nil
}

func (p *pele) layout(ctx context.Context, source string, width int) (layout, error) {
	if p.vm == nil {
		if err := p.load(); err != nil {
			return layout{}, err
		}
	}
	vm := p.vm
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(context.Cause(ctx)) })
	defer func() {
		// An interrupt that lands after the call would end the next one.
		if !stop() {
			*p = pele{}
		}
	}()
	out, err := p.render(goja.Undefined(), vm.ToValue(source), vm.ToValue(map[string]any{
		"maxWidth": width, "autoDirection": true, "links": false, "images": false,
	}))
	if err != nil {
		return layout{}, scriptError(err)
	}
	res := out.ToObject(vm)
	svg, w, h := res.Get("svg"), res.Get("width"), res.Get("height")
	if svg == nil || w == nil || h == nil {
		return layout{}, errors.New("pele answered no picture")
	}
	wide, high := math.Ceil(w.ToFloat()), math.Ceil(h.ToFloat())
	switch {
	case !(wide > 0 && high > 0):
		return layout{}, errors.New("it has nothing to draw")
	case wide > maxDiagramSide || high > maxDiagramSide:
		return layout{}, errTooBig
	}
	return layout{svg: svg.String(), width: int(wide), height: int(high)}, nil
}

// scriptError is what Pele or the engine said, without the engine's stack.
func scriptError(err error) error {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if cause, ok := interrupted.Value().(error); ok {
			return cause
		}
	}
	var overflow *goja.StackOverflowError
	if errors.As(err, &overflow) {
		return errors.New("it nests too deep")
	}
	var thrown *goja.Exception
	if errors.As(err, &thrown) {
		if obj, ok := thrown.Value().(*goja.Object); ok {
			if msg := obj.Get("message"); msg != nil {
				return errors.New(oneLine(msg.String()))
			}
		}
	}
	return fmt.Errorf("running pele: %w", err)
}

// oneLine keeps a parse error's first line, which says where it is, and its
// last, which says what was expected. The source is between them.
func oneLine(msg string) string {
	lines := strings.Split(strings.TrimSpace(msg), "\n")
	if len(lines) == 1 {
		return lines[0]
	}
	return lines[0] + " " + lines[len(lines)-1]
}
