package markdown

import (
	"errors"
	"fmt"
	"strings"

	"github.com/AlexanderGrooff/mermaid-ascii/pkg/diagram"
	"github.com/AlexanderGrooff/mermaid-ascii/pkg/render"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
)

var errOnlyImage = errors.New("this type needs images")

func isMermaid(n ast.Node, src []byte) bool {
	f, ok := n.(*ast.FencedCodeBlock)
	return ok && strings.EqualFold(string(f.Language(src)), "mermaid")
}

// diagram draws a mermaid fence through the caller's Diagram, or as
// box-drawing text. One neither can draw shows as its code with the reason
// under it.
func (r *renderer) diagram(n ast.Node, w int) []string {
	var b strings.Builder
	lines := n.Lines()
	for i := range lines.Len() {
		seg := lines.At(i)
		b.Write(seg.Value(r.src))
	}
	var rows []string
	why := ""
	if r.opt.Diagram != nil {
		if rows, why = r.opt.Diagram(b.String(), w); len(rows) > 0 {
			return rows
		}
	}
	out, err := drawMermaid(b.String(), w)
	if err != nil {
		if why == "" {
			why = err.Error()
		}
		return append(r.code(n, w), r.st.Faint.Render(ansi.Truncate("mermaid not drawn: "+why, w, "…")))
	}
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		l = ansi.Truncate(ansi.Strip(l), w, "…")
		rows = append(rows, r.st.Body.Render(l+strings.Repeat(" ", max(w-ansi.StringWidth(l), 0))))
	}
	return rows
}

// drawMermaid runs mermaid-ascii, which panics on some input it doesn't
// expect, such as an unknown graph direction.
func drawMermaid(src string, w int) (out string, err error) {
	defer func() {
		if p := recover(); p != nil {
			out, err = "", fmt.Errorf("drawing mermaid: %v", p)
		}
	}()
	cfg := diagram.DefaultConfig()
	cfg.MaxWidth = w
	out, err = render.RenderDiagram(src, cfg)
	switch {
	case err == nil:
		return out, nil
	case strings.Contains(err.Error(), "unsupported graph type"):
		return "", errOnlyImage
	}
	return "", fmt.Errorf("drawing mermaid: %w", err)
}
