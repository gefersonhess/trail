package vim

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// Styles are the box's colors. Insert is the cursor while typing, and Block
// the cursor in the other modes.
type Styles struct {
	Text, Muted, Insert, Block, Selected lipgloss.Style
}

// segment is a run of a line's characters shown on one row.
type segment struct{ row, from, to int }

// View draws the box w cells wide: h rows, scrolled to keep the cursor in
// view, or one row for a box of one line.
func (e *Editor) View(w, h int, s Styles) []string {
	w, h = max(w, 2), max(h, 1)
	if e.single {
		h = 1
	}
	e.height = h
	if e.Value() == "" && e.Placeholder != "" {
		first, rest := e.Placeholder[:1], e.Placeholder[1:]
		out := []string{e.cursorStyle(s).Render(first) + s.Muted.Render(rest)}
		return pad(out, h)
	}
	if e.single {
		return []string{e.draw(e.window(w), s)}
	}
	// One cell stays free for the cursor past a full row's last character.
	segs := []segment{}
	for i := range e.lines {
		segs = append(segs, e.wrap(i, w-1)...)
	}
	at := 0
	for i, g := range segs {
		if g.row == e.at.row && g.from <= e.at.col {
			at = i
		}
	}
	e.top = max(min(e.top, at), at-h+1)
	e.top = max(min(e.top, len(segs)-h), 0)
	var out []string
	for _, g := range segs[e.top:min(e.top+h, len(segs))] {
		out = append(out, e.draw(g, s))
	}
	return pad(out, h)
}

func pad(rows []string, h int) []string {
	for len(rows) < h {
		rows = append(rows, "")
	}
	return rows
}

// window is the part of a one-line box around the cursor that fits w cells.
func (e *Editor) window(w int) segment {
	line := e.lines[0]
	from, used := e.at.col, 1
	for from > 0 && used+width(line[from-1]) <= w {
		from--
		used += width(line[from])
	}
	to, used := from, 0
	for to < len(line) && used+width(line[to]) <= w {
		used += width(line[to])
		to++
	}
	return segment{0, from, to}
}

// wrap breaks a line after the last space that fits w cells, or in the
// middle of a longer word.
func (e *Editor) wrap(row, w int) []segment {
	line := e.lines[row]
	var out []segment
	from, space, used := 0, 0, 0
	for i := 0; i < len(line); i++ {
		if used+width(line[i]) > w && i > from {
			end := i
			if space > from {
				end = space
			}
			out = append(out, segment{row, from, end})
			from, used = end, 0
			for _, r := range line[end:i] {
				used += width(r)
			}
		}
		used += width(line[i])
		if line[i] == ' ' || line[i] == '\t' {
			space = i + 1
		}
	}
	return append(out, segment{row, from, len(line)})
}

// tab is how a tab shows, wherever it is in its line.
const tab = "    "

func width(r rune) int {
	if r == '\t' {
		return len(tab)
	}
	if r < unicode.MaxASCII {
		return 1
	}
	return lipgloss.Width(string(r))
}

func shown(text []rune) string { return strings.ReplaceAll(string(text), "\t", tab) }

func (e *Editor) cursorStyle(s Styles) lipgloss.Style {
	if e.mode == Insert {
		return s.Insert
	}
	return s.Block
}

func (e *Editor) draw(g segment, s Styles) string {
	line := e.lines[g.row]
	selecting := e.mode == Visual || e.mode == VisualLine
	var from, to pos
	if selecting {
		from, to = e.selection()
	}
	selected := func(i int) bool {
		p := pos{g.row, i}
		return selecting && !p.before(from) && p.before(to)
	}
	var b strings.Builder
	for i := g.from; i < g.to; {
		if e.at == (pos{g.row, i}) {
			b.WriteString(e.cursorStyle(s).Render(shown(line[i : i+1])))
			i++
			continue
		}
		j := i + 1
		for j < g.to && selected(j) == selected(i) && e.at != (pos{g.row, j}) {
			j++
		}
		style := s.Text
		if selected(i) {
			style = s.Selected
		}
		b.WriteString(style.Render(shown(line[i:j])))
		i = j
	}
	if e.at == (pos{g.row, len(line)}) && g.to == len(line) {
		b.WriteString(e.cursorStyle(s).Render(" "))
	} else if len(line) == 0 && selecting && g.row >= from.row && g.row <= to.row {
		b.WriteString(s.Selected.Render(" "))
	}
	return b.String()
}
