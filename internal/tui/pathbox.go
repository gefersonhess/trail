package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// pathPanes are the path view's boxes: the diff first, so it has the focus
// when a path opens, and "this line" while the cursor's line has a comment,
// a thread or an AI finding under it.
func (r *review) pathPanes(a *App) []pane {
	panes := []pane{{name: "diff", row: 0, col: 1, keys: [][2]string{{"]c", "change"}, {"]]", "follow the call"}, {"cc", "comment"}, {"V", "select"}, {"mh", "seen"}, {"t", "side by side"}}}}
	if keys := r.lineKeys(a); len(keys) > 0 {
		panes = append(panes, pane{name: "this line", row: 1, col: 1, keys: keys})
	}
	if a.width >= fullFrom {
		panes = append(panes,
			pane{name: "graph", row: 0, col: 0, keys: [][2]string{{"j k", "function"}, {"⏎", "show it"}}},
			pane{name: "tests", row: 1, col: 0, keys: [][2]string{{"]s", "next step"}}})
	}
	return panes
}

// lineKeys are what the boxes under the cursor's line answer.
func (r *review) lineKeys(a *App) [][2]string {
	dl := r.lines(a)
	pv := &r.pv
	if pv.cursor >= len(dl) || pv.side {
		return nil
	}
	l := dl[pv.cursor]
	file := pv.current().file
	var keys [][2]string
	if len(r.lineComments(file, l)) > 0 {
		keys = append(keys, [2]string{"e", "edit"}, [2]string{"d", "delete"})
	}
	if l.kind != lineDel && len(r.threadsAt(file, l.new)) > 0 {
		keys = append(keys, [2]string{"r", "reply"}, [2]string{"x", "resolve"})
	}
	if len(r.lineFindings(file, l)) > 0 {
		keys = append(keys, [2]string{"y", "make it my comment"}, [2]string{"n", "dismiss"})
	}
	return keys
}

// lineComments are the reviewer's comments that end on l.
func (r *review) lineComments(file string, l diffLine) []int {
	side, line := sideOf(l)
	var out []int
	for _, i := range r.commentsAt(file, side, line) {
		c := r.state.Comments[i]
		if line == max(c.Line, c.EndLine) {
			out = append(out, i)
		}
	}
	return out
}

// lineFindings are the open AI findings on l, a line of the head.
func (r *review) lineFindings(file string, l diffLine) []store.Finding {
	if l.kind == lineDel {
		return nil
	}
	var out []store.Finding
	for _, f := range r.openFindings() {
		if f.Path == file && f.Line == l.new {
			out = append(out, f)
		}
	}
	return out
}

// pathFocusKey answers the keys that mean something else in the focused
// box: moving in the graph, or acting on the boxes under the line.
func (r *review) pathFocusKey(a *App, cmd string) (tea.Cmd, bool) {
	focus, _ := a.focusOf("path", r.pathPanes(a))
	pv := &r.pv
	switch focus.name {
	case "graph":
		_, refs := r.graph(a, graphOptions{cursor: -1, current: graphRef{path: -1, row: -1}, path: r.pathIndex()})
		var picks []graphRef
		for _, g := range refs {
			if g.path >= 0 {
				picks = append(picks, g)
			}
		}
		switch cmd {
		case "j", "down":
			pv.graphAt = min(pv.graphAt+1, max(len(picks)-1, 0))
		case "k", "up":
			pv.graphAt = max(pv.graphAt-1, 0)
		case "gg":
			pv.graphAt = 0
		case "G":
			pv.graphAt = max(len(picks)-1, 0)
		case "enter":
			if pv.graphAt < len(picks) {
				g := picks[pv.graphAt]
				a.setFocus("path", r.pathPanes(a), "diff")
				if g.path == r.pathIndex() {
					for i, st := range pv.steps {
						if st.row == g.row {
							return r.goStep(a, i), true
						}
					}
				}
				return r.openPath(a, g.path, g.row), true
			}
		default:
			return nil, false
		}
		return nil, true
	case "this line":
		dl := r.lines(a)
		if pv.cursor >= len(dl) {
			return nil, false
		}
		l := dl[pv.cursor]
		file := pv.current().file
		switch cmd {
		case "e":
			return r.pathKey(a, "ce", 1), true
		case "d":
			return r.pathKey(a, "cd", 1), true
		case "y", "n":
			fs := r.lineFindings(file, l)
			if len(fs) == 0 {
				return nil, false
			}
			if cmd == "y" {
				return r.keep(a, fs[0]), true
			}
			return r.dismiss(a, fs[0]), true
		}
	}
	return nil, false
}

// pathIndex is the open path's index among the review's paths, or -1.
func (r *review) pathIndex() int {
	for i, p := range r.pathList() {
		if p.ID == r.pv.pathID {
			return i
		}
	}
	return -1
}

func (r *review) pathLines(a *App, height int) []string {
	panes := r.pathPanes(a)
	st := func(name string) boxState { return a.state("path", panes, name) }
	keys := func(name string) [][2]string {
		for _, p := range panes {
			if p.name == name {
				return p.keys
			}
		}
		return nil
	}
	w := a.width
	var side []string
	if w >= fullFrom {
		side = r.sideBoxes(a, st, keys)
		w -= a.reviewSidebar(a.width) + 1
	}
	diffFocused := st("diff") == boxFocused || st("this line") == boxFocused
	diff := a.render(box{title: r.chain(), tag: r.diffTag(a), tone: toneStructure,
		rows: r.diffRows(a, w-4, height-2, st("this line") == boxFocused), keys: keys("diff")}, w, map[bool]boxState{true: boxFocused, false: boxDimmed}[diffFocused])
	if len(panes) < 2 {
		diff = a.render(box{title: r.chain(), tag: r.diffTag(a), tone: toneStructure,
			rows: r.diffRows(a, w-4, height-2, false)}, w, boxPlain)
	}
	if side == nil {
		return diff
	}
	return a.beside(1, side, diff)
}

func (r *review) sideBoxes(a *App, st func(string) boxState, keys func(string) [][2]string) []string {
	s := a.styles
	pv := &r.pv
	sideW := a.reviewSidebar(a.width)
	current := graphRef{path: r.pathIndex(), row: -1}
	if pv.at < len(pv.steps) {
		current.row = pv.steps[pv.at].row
	}
	if st("graph") != boxFocused {
		_, refs := r.graph(a, graphOptions{cursor: -1, current: current, path: current.path})
		pick := 0
		for _, g := range refs {
			if g.path < 0 {
				continue
			}
			if g == current {
				pv.graphAt = pick
			}
			pick++
		}
	}
	cursor := -1
	if st("graph") == boxFocused {
		cursor = pv.graphAt
	}
	graph, _ := r.graph(a, graphOptions{cursor: cursor, current: current, path: current.path})
	rows := append([]string{s.muted.Render(r.pathTag())}, "")
	rows = append(rows, graph...)
	out := a.render(box{title: "graph", tone: toneStructure, rows: rows, keys: keys("graph")}, sideW, st("graph"))

	var tests []string
	if cur := pv.current(); cur.node != nil && pv.path != nil {
		for _, t := range pv.path.Tests {
			if t.Calls == cur.node.ID {
				tests = append(tests, s.ok.Render("+ "+r.short(t.Test))+s.muted.Render(" → "+cur.node.Short))
			}
		}
		if len(tests) == 0 {
			tests = append(tests, s.muted.Render("no test calls "+cur.node.Short))
		}
		var untested []string
		for _, id := range pv.path.Untested {
			untested = append(untested, r.short(id))
		}
		if len(untested) > 0 {
			tests = append(tests, "", s.warn.Render("none reach:"))
			tests = append(tests, wrapIn(s.warn, strings.Join(untested, ", "), sideW-4)...)
		}
	}
	return append(out, a.render(box{title: "tests", tone: toneNeutral, rows: tests, keys: keys("tests")}, sideW, st("tests"))...)
}

// pathTag says which path is open and where in it.
func (r *review) pathTag() string {
	pv := &r.pv
	if i := r.pathIndex(); i >= 0 {
		return fmt.Sprintf("path %d of %d · step %d/%d", i+1, len(r.pathList()), pv.at+1, len(pv.steps))
	}
	return fmt.Sprintf("step %d/%d", pv.at+1, len(pv.steps))
}

// diffRows draws the step's lines from the top of the view, each comment,
// thread and AI finding in a box under its line, as many as fit in h rows,
// scrolling further when the cursor's line wouldn't.
func (r *review) diffRows(a *App, w, h int, lineFocused bool) []string {
	s := a.styles
	pv := &r.pv
	st := pv.current()
	doc := r.diffs[st.file]
	if doc == nil {
		msg := st.file + " isn't loaded"
		switch f, ok := r.files[st.file]; {
		case ok && f.Binary:
			msg = st.file + " is binary"
		case r.loading[st.file]:
			msg = "difftastic is lining up " + st.file
		}
		return []string{s.muted.Render(msg)}
	}
	dl := r.lines(a)
	if len(dl) == 0 {
		return nil
	}
	from, to := pv.selection()
	if pv.side {
		rows := r.sideBySide(a, dl, w, h, from, to)
		pv.shown = min(len(rows), h)
		return rows
	}
	for {
		rows := []string{}
		drawn, cursorShown := 0, false
		// at is the row each line is drawn on, so its jump hints can go on
		// it once the lines in view are known.
		at := map[int]int{}
		for i := pv.top; i < len(dl) && len(rows) < h; i++ {
			at[i] = len(rows)
			rows = append(rows, r.renderLine(a, st.file, dl[i], i == pv.cursor, i >= from && i <= to && pv.visual >= 0, false, w, ""))
			drawn++
			if i == pv.cursor {
				cursorShown = true
			}
			rows = append(rows, r.inlineBoxes(a, st.file, dl[i], w, lineFocused && i == pv.cursor)...)
		}
		if cursorShown || pv.top >= pv.cursor {
			chips, _ := r.enterChips(a, dl)
			for i, chips := range chips {
				if row, ok := at[i]; ok && row < len(rows) {
					rows[row] = r.renderLine(a, st.file, dl[i], i == pv.cursor, i >= from && i <= to && pv.visual >= 0, false, w, chips)
				}
			}
			pv.shown = drawn
			rows = rows[:min(len(rows), h)]
			for len(rows) < h {
				rows = append(rows, "")
			}
			return rows
		}
		pv.top++
	}
}

// inlineBoxes are the boxes under a line: the reviewer's comments, the
// pull request's threads and the AI's findings.
func (r *review) inlineBoxes(a *App, file string, l diffLine, w int, focused bool) []string {
	s := a.styles
	bw := min(w-8, proseMax)
	state := boxDimmed
	if focused {
		state = boxFocused
	}
	var out []string
	indent := func(lines []string) {
		for _, b := range lines {
			out = append(out, s.body.Render("        ")+b)
		}
	}
	_, line := sideOf(l)
	for _, i := range r.lineComments(file, l) {
		c := r.state.Comments[i]
		title := fmt.Sprintf("● your %s · line %d · not sent", c.Kind, line)
		if c.ReplyTo != "" {
			title = fmt.Sprintf("● your reply · line %d · not sent", line)
		}
		indent(a.render(box{title: title, tone: toneAttention, rows: wrapIn(s.body, c.Body, bw-4),
			keys: [][2]string{{"e", "edit"}, {"d", "delete"}}}, bw, state))
	}
	if l.kind != lineDel {
		for _, t := range r.threadsAt(file, l.new) {
			status := "open"
			if t.Resolved {
				status = "resolved"
			}
			var rows []string
			for _, c := range t.Comments {
				rows = append(rows, wrapIn(s.body, c.Author+": "+c.Body, bw-4)...)
			}
			indent(a.render(box{title: "thread · " + status, tone: toneNeutral, rows: rows,
				keys: [][2]string{{"r", "reply"}, {"x", "resolve"}}}, bw, state))
		}
	}
	for _, f := range r.lineFindings(file, l) {
		mark, style := "? ", s.warn
		switch f.Severity {
		case store.KindBlocking:
			mark, style = "! ", s.danger
		case store.KindNit, store.KindNote:
			mark, style = "· ", s.muted
		case store.KindQuestion:
		}
		rows := wrapIn(s.body, f.Text, bw-6)
		rows[0] = style.Bold(true).Render(mark) + rows[0]
		for i := 1; i < len(rows); i++ {
			rows[i] = s.body.Render("  ") + rows[i]
		}
		indent(a.render(box{title: fmt.Sprintf("◆ ai · line %d", line), tag: "suggestion", tone: toneAI, rows: rows,
			keys: [][2]string{{"y", "make it my comment"}, {"n", "dismiss"}}}, bw, state))
	}
	return out
}

// diffTag names the file shown and what lined its versions up, so a
// fallback to the line diff is never silent.
func (r *review) diffTag(a *App) string {
	file := r.pv.current().file
	doc := r.diffs[file]
	if doc == nil {
		return file
	}
	tag := file + " · " + string(doc.engine)
	if doc.engine == protocol.EngineLine {
		tag = file + " · line diff"
	}
	if next := r.nextStepTag(a); next != "" {
		tag += " · " + next
	}
	return tag
}
