// Package mermaid draws Mermaid diagrams as PNG images inside the process:
// Pele lays a diagram out as SVG in a JavaScript engine, and resvg, compiled
// to WebAssembly, rasterises it. Neither can reach the network, the file
// system or another program.
package mermaid

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/gefersonhess/trail/internal/guard"
)

// layoutTimeout ends a diagram that takes far longer than real ones, which
// take tens of milliseconds.
const layoutTimeout = 5 * time.Second

// Diagram is a diagram to draw.
type Diagram struct {
	Source string
	// Width is the most the picture may take, in CSS pixels. A diagram that
	// can be laid out again to fit it is.
	Width int
	Palette
}

// Palette is the colours a diagram is drawn in, as #rrggbb.
type Palette struct {
	// Canvas fills the picture; empty leaves it transparent.
	Canvas string
	// Background is what the diagram is drawn over, for the shapes that hide
	// the lines behind them.
	Background, Text, Muted, Line, Surface, SurfaceAlt, Border, Accent, Critical string
	// Series are the colours charts give their parts, in order.
	Series []string
}

// Picture is a drawn diagram. Width and Height are its size in CSS pixels:
// the PNG has more, to stay sharp on a dense screen.
type Picture struct {
	PNG           []byte
	Width, Height int
}

// Renderer draws diagrams one at a time. It loads its engines at the first
// one.
type Renderer struct {
	// turn holds one token, which whoever draws takes.
	turn  chan struct{}
	pele  pele
	resvg resvg
}

// New is a renderer that keeps resvg's compiled code under cacheDir, so only
// the first run pays for compiling it. An empty cacheDir keeps it in memory.
func New(cacheDir string) *Renderer {
	r := &Renderer{turn: make(chan struct{}, 1), resvg: resvg{cacheDir: cacheDir}}
	r.turn <- struct{}{}
	return r
}

// Draw draws a diagram. Its error says why in words the reader of the
// diagram can use.
func (r *Renderer) Draw(ctx context.Context, d Diagram) (Picture, error) {
	if err := readable(d.Source); err != nil {
		return Picture{}, fmt.Errorf("reading the diagram: %w", err)
	}
	if err := r.take(ctx); err != nil {
		return Picture{}, err
	}
	defer r.release()
	pic, err := guard.Call(func() (Picture, error) { return r.draw(ctx, d) })
	if errors.Is(err, guard.ErrPanic) {
		r.pele = pele{}
	}
	return pic, err
}

func (r *Renderer) draw(ctx context.Context, d Diagram) (Picture, error) {
	limited, cancel := context.WithTimeoutCause(ctx, layoutTimeout, errors.New("it takes too long"))
	defer cancel()
	laid, err := r.pele.layout(limited, d.Source, d.Width)
	if err != nil {
		return Picture{}, fmt.Errorf("laying the diagram out: %w", err)
	}
	svg, err := resolveColors(laid.svg, d.Palette)
	if err != nil {
		return Picture{}, fmt.Errorf("colouring the diagram: %w", err)
	}
	if ctx.Err() != nil {
		return Picture{}, fmt.Errorf("drawing the diagram: %w", context.Cause(ctx))
	}
	png, err := r.resvg.rasterise(ctx, svg, d.Canvas, zoom(laid.width, laid.height))
	if err != nil {
		return Picture{}, fmt.Errorf("rasterising the diagram: %w", err)
	}
	return Picture{PNG: png, Width: laid.width, Height: laid.height}, nil
}

// Close waits for the diagram being drawn and frees the engines.
func (r *Renderer) Close(ctx context.Context) error {
	if err := r.take(ctx); err != nil {
		return err
	}
	defer r.release()
	r.pele = pele{}
	return r.resvg.close(ctx)
}

func (r *Renderer) take(ctx context.Context) error {
	select {
	case <-r.turn:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting to draw: %w", context.Cause(ctx))
	}
}

func (r *Renderer) release() { r.turn <- struct{}{} }

const (
	// density is how many PNG pixels a CSS pixel gets.
	density = 2
	// maxPixels is more than a terminal window shows, and bounds how long a
	// picture takes to rasterise and send.
	maxPixels = 4 << 20
)

func zoom(width, height int) float64 {
	return min(density, math.Sqrt(maxPixels/(float64(width)*float64(height))))
}
