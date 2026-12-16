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

// cursorLines are the diff lines on the cursor's visual row: just the cursor's
// line in unified view, or both halves of a paired row in side-by-side view.
func (r *review) cursorLines(a *App) []diffLine {
	dl := r.lines(a)
	pv := &r.pv
	if pv.cursor >= len(dl) {
		return nil
	}
	l := dl[pv.cursor]
	if !pv.side || (l.kind != lineDel && l.kind != lineAdd) {
		return []diffLine{l}
	}
	doc := r.diffs[pv.current().file]
	if doc == nil {
		return []diffLine{l}
	}
	row := doc.rowOf(l)
	lo, hi := pv.cursor, pv.cursor
	for lo > 0 && (dl[lo-1].kind == lineDel || dl[lo-1].kind == lineAdd) {
		lo--
	}
	for hi+1 < len(dl) && (dl[hi+1].kind == lineDel || dl[hi+1].kind == lineAdd) {
		hi++
	}
	var out []diffLine
	for i := lo; i <= hi; i++ {
		if doc.rowOf(dl[i]) == row {
			out = append(out, dl[i])
		}
	}
	if len(out) == 0 {
		return []diffLine{l}
	}
	return out
}

// lineKeys are what the boxes under the cursor's line answer.
func (r *review) lineKeys(a *App) [][2]string {
	cls := r.cursorLines(a)
	if len(cls) == 0 {
		return nil
	}
	file := r.pv.current().file
	var hasComment, hasThread, hasFinding bool
	for _, l := range cls {
		if len(r.lineComments(file, l)) > 0 {
			hasComment = true
		}
		if l.kind != lineDel && len(r.threadsAt(file, l.new)) > 0 {
			hasThread = true
		}
		if len(r.lineFindings(file, l)) > 0 {
			hasFinding = true
		}
	}
	var keys [][2]string
	if hasComment {
		keys = append(keys, [2]string{"e", "edit"}, [2]string{"d", "delete"})
	}
	if hasThread {
		keys = append(keys, [2]string{"r", "reply"}, [2]string{"x", "resolve"})
	}
	if hasFinding {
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
		cls := r.cursorLines(a)
		if len(cls) == 0 {
			return nil, false
		}
		file := pv.current().file
		switch cmd {
		case "e":
			return r.pathKey(a, "ce", 1), true
		case "d":
			return r.pathKey(a, "cd", 1), true
		case "y", "n":
			var fs []store.Finding
			for _, l := range cls {
				fs = append(fs, r.lineFindings(file, l)...)
			}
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
	sideW := 0
	if w >= fullFrom {
		sideW = a.reviewSidebar(a.width)
		side = r.sideBoxes(a, st, keys)
		w -= sideW + 1
	}
	diffFocused := st("diff") == boxFocused || st("this line") == boxFocused
	diffState := boxPlain
	var diffKeys [][2]string
	lineFocused := false
	if len(panes) >= 2 {
		diffState = map[bool]boxState{true: boxFocused, false: boxDimmed}[diffFocused]
		diffKeys = keys("diff")
		lineFocused = st("this line") == boxFocused
	}
	chips, placed := r.enterChips(a, r.lines(a))
	rows, exact := r.diffRows(a, w-4, height-2, lineFocused, chips)
	diff := a.render(box{title: r.chain(), tag: r.diffTag(a, placed), tone: toneStructure,
		rows: rows, exact: exact && w >= 8, keys: diffKeys}, w, diffState)
	if side == nil {
		return diff
	}
	return a.besideExact(1, side, sideW, diff, max(w, 8))
}

func (r *review) sideBoxes(a *App, st func(string) boxState, keys func(string) [][2]string) []string {
	s := a.styles
	pv := &r.pv
	sideW := a.reviewSidebar(a.width)
	current := graphRef{path: r.pathIndex(), row: -1}
	if pv.at < len(pv.steps) {
		current.row = pv.steps[pv.at].row
	}
	cursor := -1
	if st("graph") == boxFocused {
		cursor = pv.graphAt
	}
	graph, refs := r.graph(a, graphOptions{cursor: cursor, current: current, path: current.path})
	if st("graph") != boxFocused {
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
// scrolling further when the cursor's line wouldn't. It reports whether every
// returned row is already w cells wide.
func (r *review) diffRows(a *App, w, h int, lineFocused bool, chips map[int]string) ([]string, bool) {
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
		return []string{s.muted.Render(msg)}, false
	}
	dl := r.lines(a)
	if len(dl) == 0 || h <= 0 {
		return nil, false
	}
	from, to := pv.selection()
	if pv.side {
		rows, drawn := r.sideBySide(a, dl, w, h, from, to, lineFocused, chips)
		pv.shown = drawn
		return rows, w >= 16
	}
	// Render each line once and drop leading entries when inline boxes push
	// the cursor past h rows, instead of restarting from pv.top++.
	entries := make([][]string, 0, h)
	total := 0
	for i := pv.top; i < len(dl); i++ {
		if i > pv.cursor && total >= h {
			break
		}
		line := r.renderLine(a, st.file, dl[i], i == pv.cursor, i >= from && i <= to && pv.visual >= 0, false, w, chips[i])
		inline := r.inlineBoxes(a, st.file, dl[i], w, lineFocused && i == pv.cursor)
		entry := make([]string, 0, 1+len(inline))
		entry = append(entry, line)
		entry = append(entry, inline...)
		entries = append(entries, entry)
		total += len(entry)
		for pv.top < pv.cursor && len(entries) > 1 && total-len(entry) >= h {
			total -= len(entries[0])
			entries = entries[1:]
			pv.top++
		}
	}
	rows := make([]string, 0, h)
	drawn := 0
	for _, entry := range entries {
		if len(rows) >= h {
			break
		}
		drawn++
		rows = append(rows, entry...)
	}
	pv.shown = drawn
	rows = rows[:min(len(rows), h)]
	exact := w >= 16
	emptyRow := ""
	if exact {
		emptyRow = s.bodyAnsi.render(strings.Repeat(" ", w))
	}
	for len(rows) < h {
		rows = append(rows, emptyRow)
	}
	return rows, exact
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
	prefix := s.bodyAnsi.render("        ")
	pad := ""
	if p := w - 8 - max(bw, 8); p > 0 {
		pad = s.bodyAnsi.render(strings.Repeat(" ", p))
	}
	indent := func(lines []string) {
		for _, b := range lines {
			out = append(out, prefix+b+pad)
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
func (r *review) diffTag(a *App, placed bool) string {
	file := r.pv.current().file
	doc := r.diffs[file]
	if doc == nil {
		return file
	}
	tag := file + " · " + string(doc.engine)
	if doc.engine == protocol.EngineLine {
		tag = file + " · line diff"
	}
	if next := r.nextStepTag(a, placed); next != "" {
		tag += " · " + next
	}
	return tag
}
