package mermaid_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/mermaid"
)

// The tests share a renderer: compiling resvg takes most of a minute with
// the race detector on.
var (
	cacheDir string
	renderer *mermaid.Renderer
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "trail-mermaid")
	if err != nil {
		panic(err)
	}
	cacheDir, renderer = dir, mermaid.New(dir)
	goleak.VerifyTestMain(m, goleak.Cleanup(func(code int) {
		if err := os.RemoveAll(dir); err != nil {
			panic(err)
		}
		os.Exit(code)
	}))
}

func night() mermaid.Palette {
	return mermaid.Palette{
		Canvas: "#0e100f", Background: "#0e100f", Text: "#d6ded8", Muted: "#8e998f", Line: "#8e998f", Surface: "#151816",
		SurfaceAlt: "#2d332f", Border: "#5ccfe6", Accent: "#5ccfe6", Critical: "#ff7b72",
		Series: []string{"#6cb6ff", "#ffc266", "#56d364", "#ff7b72", "#b4a0f0", "#5ccfe6", "#d6ded8", "#8e998f"},
	}
}

func decode(t *testing.T, p mermaid.Picture) *image.NRGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(p.PNG))
	require.NoError(t, err)
	out, ok := img.(*image.NRGBA)
	require.True(t, ok, "got %T", img)
	return out
}

func count(img *image.NRGBA, want color.NRGBA) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if (color.NRGBA{R: img.Pix[i], G: img.Pix[i+1], B: img.Pix[i+2], A: img.Pix[i+3]}) == want {
			n++
		}
	}
	return n
}

// TestDraw_EveryType draws one of each diagram type. Black is no colour of
// the palette: resvg paints it where a colour was left out.
func TestDraw_EveryType(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/*.mmd")
	require.NoError(t, err)
	require.Len(t, files, 33)
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".mmd"), func(t *testing.T) {
			src, err := os.ReadFile(f)
			require.NoError(t, err)
			pic, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: string(src), Width: 904, Palette: night()})
			require.NoError(t, err)
			img := decode(t, pic)
			assert.Equal(t, image.Pt(2*pic.Width, 2*pic.Height), img.Bounds().Size(), "two pixels to a CSS pixel")
			assert.Zero(t, count(img, color.NRGBA{A: 255}), "black pixels")
			area := img.Bounds().Dx() * img.Bounds().Dy()
			assert.Less(t, count(img, color.NRGBA{R: 0x0e, G: 0x10, B: 0x0f, A: 255}), area, "something is drawn")
		})
	}
}

func TestDraw_Refuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, src, want string
	}{
		{name: "a type nobody knows", src: "nonsense\n  a --> b", want: "No diagram type detected"},
		{name: "a syntax error", src: "sequenceDiagram\n  A->>", want: "Parse error on line 2: Expecting 'ACTOR', got 'NEWLINE'"},
		{name: "nothing", src: "", want: "No diagram type detected"},
		{name: "text the font can't draw", src: "graph LR\n  A[注文] --> B", want: "script the diagram font doesn't have"},
		{name: "a huge source", src: "graph LR\n" + strings.Repeat("A --> B\n", 200000), want: "longer than the limit"},
		{name: "a huge picture", src: "graph LR\n  A[" + strings.Repeat("x", 10000) + "]", want: "too big to draw"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: tt.src, Width: 800, Palette: night()})
			require.ErrorContains(t, err, tt.want)
			assert.NotContains(t, err.Error(), "\n")
			assert.Less(t, len(err.Error()), 200, "short enough for a line")
		})
	}
	_, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: "graph LR\n  A --> B", Width: 800, Palette: night()})
	require.NoError(t, err, "a refused diagram doesn't stop the next one")
}

func TestDraw_FitsTheWidth(t *testing.T) {
	t.Parallel()
	src := "graph LR\n  A[Poll GitHub] --> B[Read threads] --> C[Classify each one] --> D[Notify the reviewer]"
	wide, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: src, Width: 900, Palette: night()})
	require.NoError(t, err)
	narrow, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: src, Width: 300, Palette: night()})
	require.NoError(t, err)
	assert.Greater(t, wide.Width, wide.Height)
	assert.LessOrEqual(t, narrow.Width, 300)
	assert.Greater(t, narrow.Height, narrow.Width, "it turned to fit")
}

// An emoji's place is left blank: the picture is the one a label of the same
// size without it would give, not one with an empty box.
func TestDraw_BlanksEmoji(t *testing.T) {
	t.Parallel()
	text := color.NRGBA{R: 0xd6, G: 0xde, B: 0xd8, A: 255}
	ink := func(label string) int {
		pic, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: "graph LR\n  A[" + label + "]", Width: 800, Palette: night()})
		require.NoError(t, err)
		return count(decode(t, pic), text)
	}
	assert.Positive(t, ink("Ship"))
	assert.Zero(t, ink("🚀✅"))
	assert.Positive(t, ink("♥"), "the font has this one")
}

func TestDraw_TransparentWithoutACanvas(t *testing.T) {
	t.Parallel()
	p := night()
	p.Canvas = ""
	pic, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: "graph LR\n  A --> B", Width: 800, Palette: p})
	require.NoError(t, err)
	_, _, _, a := decode(t, pic).At(0, 0).RGBA()
	assert.Zero(t, a)
}

func TestDraw_StopsWithItsContext(t *testing.T) {
	t.Parallel()
	small := mermaid.Diagram{Source: "graph LR\n  A --> B", Width: 800, Palette: night()}
	_, err := renderer.Draw(context.Background(), small)
	require.NoError(t, err)

	slow := "treemap-beta\n\"all\"\n" + strings.Repeat("  \"part\": 3\n", 3000)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = renderer.Draw(ctx, mermaid.Diagram{Source: slow, Width: 800, Palette: night()})
	require.ErrorIs(t, err, context.DeadlineExceeded)

	_, err = renderer.Draw(context.Background(), small)
	require.NoError(t, err, "the next diagram is drawn")
}

func TestDraw_KeepsCompiledCode(t *testing.T) {
	t.Parallel()
	_, err := renderer.Draw(context.Background(), mermaid.Diagram{Source: "graph LR\n  A --> B", Width: 800, Palette: night()})
	require.NoError(t, err)
	kept, err := os.ReadDir(cacheDir)
	require.NoError(t, err)
	assert.NotEmpty(t, kept)
}
