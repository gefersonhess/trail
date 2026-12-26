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
	// exact says every row in rows is already inner cells wide, so render can
	// skip per-row ANSI width measurement and truncation.
	exact bool
	// keys are what the box answers when focused, drawn in its bottom edge.
	keys [][2]string
	// inline is a box under a line of the diff.
	inline bool
	// hint takes the keys' place in the bottom edge while another box has
	// the focus: the keys that still move this one from there.
	hint [][2]string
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
	if a.drawing != nil && b.inline {
		return a.pageInline(b, w-4, state == boxFocused)
	}
	if a.drawing != nil {
		return a.pageRender(b, w, state)
	}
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
	out := make([]string, 0, len(b.rows)+2)
	out = append(out, top)
	pipe := edge.Render(e[5])
	space := s.bodyAnsi.render(" ")
	// The left edge leaves the body's colours on, for a row that starts with
	// plain spaces.
	leftEdge := pipe + s.bodyAnsi.open + " "
	rightEdge := space + pipe
	for _, r := range b.rows {
		if b.exact {
			out = append(out, leftEdge+r+rightEdge)
			continue
		}
		rw := lipgloss.Width(r)
		if rw > inner {
			r = ansi.Truncate(r, inner, "…")
			rw = lipgloss.Width(r)
		}
		if pad := inner - rw; pad > 0 {
			out = append(out, leftEdge+r+s.bodyAnsi.render(strings.Repeat(" ", pad))+rightEdge)
		} else {
			out = append(out, leftEdge+r+rightEdge)
		}
	}
	bottom := edge.Render(e[2])
	edgeKeys := b.keys
	if state != boxFocused {
		edgeKeys = b.hint
	}
	if (state == boxFocused || state == boxDimmed) && len(edgeKeys) > 0 {
		bottom += edge.Render(e[4] + " ")
		keys := keyHints(s, edgeKeys, " · ")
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

// emptyBox is an empty or loading state: a box w by h holding muted lines,
// centred top to bottom.
func (a *App) emptyBox(title string, t tone, w, h int, state boxState, keys [][2]string, lines ...string) []string {
	styled := make([]string, len(lines))
	for i, l := range lines {
		styled[i] = a.styles.muted.Render(l)
	}
	return a.messageBox(box{title: title, tone: t, keys: keys}, w, h, state, styled...)
}

// messageBox is b, w by h, holding styled lines centred top to bottom.
func (a *App) messageBox(b box, w, h int, state boxState, lines ...string) []string {
	room := max(h-2, 1)
	b.rows = make([]string, room)
	top := max((room-len(lines))/2, 0)
	for i, l := range lines {
		if top+i < room {
			b.rows[top+i] = l
		}
	}
	return a.render(b, w, state)
}

// beside lays out columns of lines left to right, gap cells apart, each
// column as wide as its widest line.
func (a *App) beside(gap int, columns ...[]string) []string {
	s := a.styles
	height := 0
	widths := make([]int, len(columns))
	cellWidths := make([][]int, len(columns))
	for i, c := range columns {
		height = max(height, len(c))
		cw := make([]int, len(c))
		for j, l := range c {
			w := lipgloss.Width(l)
			cw[j] = w
			widths[i] = max(widths[i], w)
		}
		cellWidths[i] = cw
	}
	gapStr := s.bodyAnsi.render(strings.Repeat(" ", gap))
	out := make([]string, height)
	for row := range height {
		var b strings.Builder
		for i, c := range columns {
			if i > 0 {
				b.WriteString(gapStr)
			}
			l, cw := "", 0
			if row < len(c) {
				l = c[row]
				cw = cellWidths[i][row]
			}
			b.WriteString(l)
			if i < len(columns)-1 {
				if pad := widths[i] - cw; pad > 0 {
					b.WriteString(s.bodyAnsi.render(strings.Repeat(" ", pad)))
				}
			}
		}
		out[row] = b.String()
	}
	return out
}

// besideExact lays out two columns of already-exact widths leftW and rightW,
// gap cells apart, skipping per-row ANSI width measurement.
func (a *App) besideExact(gap int, left []string, leftW int, right []string, rightW int) []string {
	s := a.styles
	height := max(len(left), len(right))
	gapStr := s.bodyAnsi.render(strings.Repeat(" ", gap))
	leftBlank := s.bodyAnsi.render(strings.Repeat(" ", max(leftW, 0)))
	rightBlank := s.bodyAnsi.render(strings.Repeat(" ", max(rightW, 0)))
	out := make([]string, height)
	for row := range height {
		l := leftBlank
		if row < len(left) {
			l = left[row]
		}
		r := rightBlank
		if row < len(right) {
			r = right[row]
		}
		out[row] = l + gapStr + r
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

// callout is a warning set apart from what is around it: a bar and a soft
// background w cells wide, a bold title, then body lines.
func (a *App) callout(title string, body []string, w int) []string {
	s := a.styles
	bg := s.body.Background(s.p.WarnSoft)
	bar := bg.Foreground(s.p.Warn).Render("▌ ")
	room := max(w-2, 1)
	out := []string{bar + bg.Foreground(s.p.Warn).Bold(true).Render(cell("⚠ "+title, room, false))}
	for _, l := range body {
		out = append(out, bar+bg.Render(cell(l, room, false)))
	}
	return out
}
