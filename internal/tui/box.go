package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// tone says what a box holds, which is its color: each color keeps one
// meaning on every screen.
type tone int

const (
	toneNeutral tone = iota
	// toneStructure is the change itself: graph, paths, diff.
	toneStructure
	// toneAttention is what waits on the reviewer: their comments, gaps.
	toneAttention
	// toneAI is what the AI agent wrote, and nothing else.
	toneAI
	// toneContext is why and where: the reason, the note, the last review.
	toneContext
)

func (s styles) toneColor(t tone) lipgloss.Color {
	switch t {
	case toneStructure:
		return s.p.Info
	case toneAttention:
		return s.p.Warn
	case toneAI:
		return s.p.AIAccent
	case toneContext:
		return s.p.Accent
	case toneNeutral:
	}
	return s.p.Muted
}

// box is one bordered section of a screen.
type box struct {
	title string
	// tag follows the title in the top edge, muted.
	tag  string
	tone tone
	rows []string
	// keys are what the box answers when focused, drawn in its bottom edge.
	keys [][2]string
}

type boxState int

const (
	// boxPlain is a box on a screen where nothing has the focus.
	boxPlain boxState = iota
	boxFocused
	// boxDimmed is a box on a screen where another box has the focus.
	boxDimmed
)

var (
	lightEdges = [6]string{"╭", "╮", "╰", "╯", "─", "│"}
	heavyEdges = [6]string{"┏", "┓", "┗", "┛", "━", "┃"}
)

// render draws b w cells wide: rows cut to fit, the title in the top edge
// and, when focused, the keys in the bottom one.
func (a *App) render(b box, w int, state boxState) []string {
	s := a.styles
	w = max(w, 8)
	inner := w - 4
	color := s.toneColor(b.tone)
	edge := s.body.Foreground(color)
	e := lightEdges
	switch state {
	case boxFocused:
		e = heavyEdges
	case boxDimmed:
		edge = s.border
	case boxPlain:
	}
	title := s.body.Foreground(s.toneColor(b.tone)).Bold(true).Render(clip(b.title, inner-2))
	top := edge.Render(e[0]+e[4]+" ") + title
	if b.tag != "" {
		top += s.muted.Render(clip("  "+b.tag, w-lipgloss.Width(top)-3))
	}
	top += edge.Render(" ")
	top += edge.Render(strings.Repeat(e[4], max(w-lipgloss.Width(top)-1, 0)) + e[1])
	out := []string{top}
	for _, r := range b.rows {
		r = ansi.Truncate(r, inner, "…")
		pad := s.body.Render(strings.Repeat(" ", max(inner-lipgloss.Width(r), 0)))
		out = append(out, edge.Render(e[5])+s.body.Render(" ")+r+pad+s.body.Render(" ")+edge.Render(e[5]))
	}
	bottom := edge.Render(e[2])
	if state == boxFocused && len(b.keys) > 0 {
		bottom += edge.Render(e[4] + " ")
		keys := keyHints(s, b.keys, " · ")
		bottom += ansi.Truncate(keys, w-6, "…") + edge.Render(" ")
	}
	bottom += edge.Render(strings.Repeat(e[4], max(w-lipgloss.Width(bottom)-1, 0)) + e[3])
	return append(out, bottom)
}

func keyHints(s styles, keys [][2]string, sep string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = s.body.Foreground(s.p.Accent).Bold(true).Render(k[0]) + s.body.Render(" "+k[1])
	}
	return strings.Join(parts, s.muted.Render(sep))
}

// besideOrStacked lays boxes side by side, two cells apart, or one under
// another in a window under narrowBelow.
func (a *App) besideOrStacked(w int, boxes ...[]string) []string {
	if len(boxes) == 0 {
		return nil
	}
	if w >= narrowBelow {
		return a.beside(2, boxes...)
	}
	var out []string
	for _, b := range boxes {
		out = append(out, b...)
	}
	return out
}

// beside lays out columns of lines left to right, gap cells apart, each
// column as wide as its widest line.
func (a *App) beside(gap int, columns ...[]string) []string {
	s := a.styles
	height := 0
	widths := make([]int, len(columns))
	for i, c := range columns {
		height = max(height, len(c))
		for _, l := range c {
			widths[i] = max(widths[i], lipgloss.Width(l))
		}
	}
	out := make([]string, height)
	for row := range height {
		var b strings.Builder
		for i, c := range columns {
			if i > 0 {
				b.WriteString(s.body.Render(strings.Repeat(" ", gap)))
			}
			l := ""
			if row < len(c) {
				l = c[row]
			}
			b.WriteString(l)
			if i < len(columns)-1 {
				b.WriteString(s.body.Render(strings.Repeat(" ", max(widths[i]-lipgloss.Width(l), 0))))
			}
		}
		out[row] = b.String()
	}
	return out
}

// pane is a box that can take the focus: where it sits, for ctrl+h j k l,
// and the keys the status line shows while it has it.
type pane struct {
	name     string
	row, col int
	keys     [][2]string
}

// focusOf returns the focused pane of a layout, and its index.
func (a *App) focusOf(layout string, panes []pane) (pane, int) {
	if len(panes) == 0 {
		return pane{}, -1
	}
	i := min(max(a.focus[layout], 0), len(panes)-1)
	return panes[i], i
}

// state is how a pane's box is drawn: focused, or dimmed beside the focus.
func (a *App) state(layout string, panes []pane, name string) boxState {
	if len(panes) < 2 {
		return boxPlain
	}
	if p, _ := a.focusOf(layout, panes); p.name == name {
		return boxFocused
	}
	return boxDimmed
}

// moveFocus answers tab, shift+tab and ctrl+h j k l, which move the focus
// between a screen's boxes. It reports whether key was one of them.
func (a *App) moveFocus(layout string, panes []pane, key string) bool {
	if len(panes) < 2 {
		return false
	}
	_, at := a.focusOf(layout, panes)
	cur := panes[at]
	var next int
	switch key {
	case "tab":
		next = (at + 1) % len(panes)
	case "shift+tab":
		next = (at + len(panes) - 1) % len(panes)
	case "ctrl+h", "ctrl+l":
		next = nearest(panes, at, func(p pane) bool {
			if key == "ctrl+h" {
				return p.row == cur.row && p.col < cur.col
			}
			return p.row == cur.row && p.col > cur.col
		})
	case "ctrl+j", "ctrl+k":
		next = nearest(panes, at, func(p pane) bool {
			if key == "ctrl+k" {
				return p.row < cur.row
			}
			return p.row > cur.row
		})
	default:
		return false
	}
	if a.focus == nil {
		a.focus = map[string]int{}
	}
	a.focus[layout] = next
	return true
}

// nearest is the pane among those ok accepts closest to panes[at], by rows
// then columns; at itself when there is none.
func nearest(panes []pane, at int, ok func(pane) bool) int {
	best, dist := at, -1
	cur := panes[at]
	for i, p := range panes {
		if i == at || !ok(p) {
			continue
		}
		d := abs(p.row-cur.row)*100 + abs(p.col-cur.col)
		if dist < 0 || d < dist {
			best, dist = i, d
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// setFocus gives the focus to the pane called name.
func (a *App) setFocus(layout string, panes []pane, name string) {
	for i, p := range panes {
		if p.name == name {
			if a.focus == nil {
				a.focus = map[string]int{}
			}
			a.focus[layout] = i
			return
		}
	}
}
