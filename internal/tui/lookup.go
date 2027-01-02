package tui

import (
	"context"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

var names = regexp.MustCompile(`[\p{L}_][\p{L}\p{N}_]*`)

// nameAt is where the name col is in starts and ends, or the next one of the
// line, or false.
func nameAt(text string, col int) ([2]int, bool) {
	for _, at := range names.FindAllStringIndex(text, -1) {
		if at[1] > col {
			return [2]int{at[0], at[1]}, true
		}
	}
	return [2]int{}, false
}

// along moves the cursor in its line, or by a word, onto the next line or the
// one before when this one has no more.
func (pv *pathView) along(lines []diffLine, cmd string, n int) {
	if pv.cursor >= len(lines) {
		return
	}
	text := lines[pv.cursor].text
	pv.col = min(pv.col, lastRune(text))
	switch cmd {
	case "0":
		pv.col = 0
	case "$":
		pv.col = lastRune(text)
	case "h", "left":
		for range n {
			pv.col = lastRune(text[:pv.col])
		}
	case "l", "right":
		for i := range text[pv.col:] {
			if i > 0 && n > 0 {
				n--
				if n == 0 {
					pv.col += i
				}
			}
		}
		if n > 0 {
			pv.col = lastRune(text)
		}
	case "w":
		for range n {
			pv.nextWord(lines)
		}
	case "b":
		for range n {
			pv.wordBefore(lines)
		}
	}
}

func (pv *pathView) nextWord(lines []diffLine) {
	for row := pv.cursor; row < len(lines); row++ {
		for _, at := range names.FindAllStringIndex(lines[row].text, -1) {
			if row > pv.cursor || at[0] > pv.col {
				pv.cursor, pv.col = row, at[0]
				return
			}
		}
	}
}

func (pv *pathView) wordBefore(lines []diffLine) {
	for row := pv.cursor; row >= 0; row-- {
		found := names.FindAllStringIndex(lines[row].text, -1)
		for i := len(found) - 1; i >= 0; i-- {
			if row < pv.cursor || found[i][0] < pv.col {
				pv.cursor, pv.col = row, found[i][0]
				return
			}
		}
	}
}

// lastRune is where the last character of text starts.
func lastRune(text string) int {
	last := 0
	for i := range text {
		last = i
	}
	return last
}

// textAt is how many cells stand before the text of a line.
func textAt(split bool) int {
	return lipgloss.Width(formatLineNums(1, 1, split)) + lipgloss.Width("+▎ ")
}

// colAt is the byte of text drawn off cells from its start, or its last.
func colAt(text string, off int) int {
	for i := range text {
		if lipgloss.Width(expand(text[:i])) > off {
			return lastRune(text[:i])
		}
	}
	return lastRune(text)
}

// withCursor draws the cursor's cell on a line whose text starts prefix cells
// in.
func withCursor(line, text string, col, prefix int, cell ansiStyle) string {
	at := prefix + lipgloss.Width(expand(text[:min(col, lastRune(text))]))
	under := ansi.Strip(ansi.Cut(line, at, at+1))
	if under == "" {
		under = " "
	}
	return ansi.Cut(line, 0, at) + cell.render(under) + ansi.Cut(line, at+1, lipgloss.Width(line))
}

type (
	hoverMsg struct {
		from spot
		name string
		text string
		err  error
	}
	declaredMsg struct {
		from  spot
		name  string
		found []reviewing.Declared
		err   error
	}
)

// lookUp asks the language server about the name at the cursor: what it is, or
// where it's declared.
func (r *review) lookUp(a *App, lines []diffLine, cmd string) tea.Cmd {
	if r.pv.cursor >= len(lines) || r.Opened == nil {
		return nil
	}
	l := lines[r.pv.cursor]
	side, line := sideOf(l)
	at, ok := nameAt(l.text, r.pv.col)
	if !ok || line == 0 || l.md != nil {
		a.warn("there is no name here")
		return nil
	}
	name, from := l.text[at[0]:at[1]], r.spot(a)
	spot := reviewing.Spot{Path: r.pv.current().file, Side: side, Line: line, Column: at[0]}
	a.done("looking up " + name)
	asked := r.Review
	return a.do(func(ctx context.Context) tea.Msg {
		if cmd == "K" {
			text, err := asked.Hover(ctx, a.client, spot)
			return hoverMsg{from: from, name: name, text: text, err: err}
		}
		found, err := asked.Declarations(ctx, a.client, spot)
		return declaredMsg{from: from, name: name, found: found, err: err}
	})
}

func (r *review) hovered(a *App, msg hoverMsg) {
	if !r.stillAt(a, msg.from) {
		return
	}
	a.notice = message{}
	switch {
	case msg.err != nil:
		a.fail("look up "+msg.name, msg.err)
	case msg.text == "":
		a.warn("the language server says nothing about " + msg.name)
	default:
		text := strings.ReplaceAll(msg.text, "\n\n---\n\n", "\n\n")
		r.popup = &popup{kind: popupText, title: msg.name, markdown: text}
	}
}

// declared goes to where a name is declared, or shows it over the review when
// that is in a library.
func (r *review) declared(a *App, msg declaredMsg) tea.Cmd {
	if !r.stillAt(a, msg.from) {
		return nil
	}
	a.notice = message{}
	if msg.err != nil {
		a.fail("look up "+msg.name, msg.err)
		return nil
	}
	if len(msg.found) == 0 {
		a.warn("the language server knows no declaration of " + msg.name)
		return nil
	}
	d := msg.found[0]
	if d.Library && d.Text == nil {
		a.warn(msg.name + " is declared outside the repository")
		return nil
	}
	if d.Library {
		r.popup = &popup{kind: popupText, title: d.Path, lines: numbered(d.Text, 1), top: max(0, d.Line-3)}
		return nil
	}
	return r.openSpot(a, d.Spot)
}

// stillAt reports whether the reviewer waited for an answer where they asked.
func (r *review) stillAt(a *App, from spot) bool {
	now := r.spot(a)
	return r.popup == nil && now.inDiff && now.file == from.file && now.node == from.node && now.at == from.at
}

// openSpot goes to a line: in its function when a path shows that, the one on
// screen first, or in its whole file.
func (r *review) openSpot(a *App, to reviewing.Spot) tea.Cmd {
	land := landing{line: to.Line, col: to.Column}
	if to.Side == store.SideBase {
		land = landing{old: to.Line, col: to.Column}
	}
	paths := r.PathList()
	order := make([]int, 0, len(paths)+1)
	if at := r.pathIndex(); at >= 0 {
		order = append(order, at)
	}
	for i := range paths {
		order = append(order, i)
	}
	cmd, found := tea.Cmd(nil), false
	for _, path := range order {
		for _, row := range r.CallRows(paths[path]) {
			for _, id := range append([]string{row.Row.Node}, row.Chain...) {
				n := r.Nodes[id]
				in := n.Lines
				if to.Side == store.SideBase {
					if n.BaseLines == nil {
						continue
					}
					in = *n.BaseLines
				}
				if !found && row.Kind != reviewing.GroupRow && n.Path == to.Path && to.Line >= in[0] && to.Line <= in[1] {
					r.landOn, found = land, true
					cmd = r.openFunction(a, path, id, nil)
				}
			}
		}
	}
	r.landOn = landing{}
	if !found {
		r.pv = pathView{title: to.Path, steps: []step{{file: to.Path, row: -1}}, visual: -1, side: a.sideBySide(), land: land}
		r.wb.inDiff = true
		a.setFocus("workbench", r.workbenchPanes(a), "diff")
		cmd = r.goStep(a, 0)
	}
	return cmd
}
