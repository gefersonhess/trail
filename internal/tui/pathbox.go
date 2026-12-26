package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// cursorLines are the diff lines on the cursor's visual row: just the cursor's
// line in unified view, or both halves of a paired row in side-by-side view.
func (r *review) cursorLines(a *App) []diffLine {
	dl := r.lines(a)
	pv := &r.pv
	if pv.cursor >= len(dl) {
		return nil
	}
	l := dl[pv.cursor]
	if !pv.side || l.md != nil || (l.kind != lineDel && l.kind != lineAdd) {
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
		keys = append(keys, findingKeys(r.lineFindingsUnder(file, cls)[0])...)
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
		if f.Path == file && max(f.Line, f.EndLine) == l.new {
			out = append(out, f)
		}
	}
	return out
}

func (r *review) lineFindingsUnder(file string, lines []diffLine) []store.Finding {
	var out []store.Finding
	for _, l := range lines {
		out = append(out, r.lineFindings(file, l)...)
	}
	return out
}

func findingKeys(f store.Finding) [][2]string {
	if f.Suggested {
		return [][2]string{{"y", "keep"}, {"e", "edit"}, {"n", "discard"}, {"i", "talk"}}
	}
	return [][2]string{{"y", "make it my comment"}, {"n", "dismiss"}}
}

// pathFocusKey answers the keys that act on the inline boxes under the
// cursor's line when "this line" has the focus.
func (r *review) pathFocusKey(a *App, cmd string) (tea.Cmd, bool) {
	focus, _ := a.focusOf("workbench", r.workbenchPanes(a))
	if focus.name != "this line" {
		return nil, false
	}
	cls := r.cursorLines(a)
	if len(cls) == 0 {
		return nil, false
	}
	file := r.pv.current().file
	switch cmd {
	case "e":
		if fs := r.lineFindingsUnder(file, cls); len(fs) > 0 && fs[0].Suggested && !slices.ContainsFunc(cls, func(l diffLine) bool { return len(r.lineComments(file, l)) > 0 }) {
			return r.keepEditing(a, fs[0]), true
		}
		return r.pathKey(a, "ce", 1), true
	case "d":
		return r.pathKey(a, "cd", 1), true
	case "y", "n":
		fs := r.lineFindingsUnder(file, cls)
		if len(fs) == 0 {
			return nil, false
		}
		if cmd == "y" {
			return r.keep(a, fs[0]), true
		}
		return r.dismiss(a, fs[0]), true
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
	pv.drawnW = w
	if r.rendered(a) {
		pv.mdWidth = w - mdGutter
	}
	if pv.side && !r.rendered(a) {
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
		inline := r.inlineBoxes(a, st.file, dl[i], w, i == pv.cursor, lineFocused)
		entry := make([]string, 0, 1+len(inline))
		entry = append(entry, line)
		a.mark(target{pane: "diff", row: i}, entry)
		a.mark(target{pane: "diff", row: i, inline: true}, inline)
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
// pull request's threads and the AI's findings. Folded comments and threads
// still show under the cursor's line, so landing on a ● reads it.
func (r *review) inlineBoxes(a *App, file string, l diffLine, w int, cursor, lineFocused bool) []string {
	s := a.styles
	bw := min(w-8, proseMax)
	state := boxDimmed
	if cursor && lineFocused {
		state = boxFocused
	}
	if l.more {
		return nil
	}
	showComments := cursor || !r.foldComments
	var out []string
	prefix := s.bodyAnsi.render("        ")
	pad := ""
	if p := w - 8 - max(bw, 8); p > 0 {
		pad = s.bodyAnsi.render(strings.Repeat(" ", p))
	}
	if s.page {
		prefix, pad = "", ""
	}
	indent := func(lines []string) {
		for _, b := range lines {
			out = append(out, prefix+b+pad)
		}
	}
	_, line := sideOf(l)
	var comments []int
	if showComments {
		comments = r.lineComments(file, l)
	}
	for _, i := range comments {
		c := r.state.Comments[i]
		title := fmt.Sprintf("● your %s · line %d · not sent", c.Kind, line)
		if c.ReplyTo != "" {
			title = fmt.Sprintf("● your reply · line %d · not sent", line)
		}
		if r.adrift[c.ID] {
			title += " · its line changed"
		}
		indent(a.render(box{inline: true, title: title, tone: toneAttention, rows: s.markdown(c.Body, bw-4),
			keys: [][2]string{{"e", "edit"}, {"d", "delete"}}}, bw, state))
	}
	if showComments {
		for _, n := range r.notesOn(file, l) {
			if line == n.last() {
				indent(a.render(box{inline: true, title: "✎ note · " + n.where(), tag: "only you", tone: toneNeutral,
					rows: s.markdown(n.Body, bw-4), keys: [][2]string{{"gn", "edit"}}}, bw, state))
			}
		}
	}
	if l.kind != lineDel && showComments {
		for _, t := range r.threadsAt(file, l.new) {
			status := "open"
			if t.Resolved {
				status = "resolved"
			}
			var rows []string
			for i, c := range t.Comments {
				if i > 0 {
					rows = append(rows, "")
				}
				rows = append(rows, commentRows(s, c, bw-4, false)...)
			}
			title := "thread · " + status
			if s.page && len(rows) > 1 {
				title, rows = pageThreadTitle(t), rows[1:]
			}
			indent(a.render(box{inline: true, title: title, tone: toneNeutral, rows: rows,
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
		if f.Checked != "" && cursor {
			rows = append(rows, wrapIn(s.muted, "checked: "+f.Checked, bw-4)...)
		}
		title := fmt.Sprintf("◆ ai · line %d", line)
		if f.Thread != "" {
			title = "◆ ai · reply"
		}
		indent(a.render(box{inline: true, title: title, tag: "suggestion", tone: toneAI, rows: rows, keys: findingKeys(f)}, bw, state))
	}
	return out
}

// diffTag names the file shown, what lined its versions up, where in the
// path the step sits, and its test coverage.
func (r *review) diffTag(a *App, placed bool) string {
	pv := &r.pv
	cur := pv.current()
	file := cur.file
	tag := file
	if doc := r.diffs[file]; doc != nil {
		tag = file + " · " + string(doc.engine)
		if doc.engine == protocol.EngineLine {
			tag = file + " · line diff"
		}
		if r.rendered(a) {
			tag = file + " · rendered"
		}
	}
	if len(pv.steps) > 0 {
		tag += fmt.Sprintf(" · step %d/%d", pv.at+1, len(pv.steps))
	}
	if cur.node != nil && pv.path != nil {
		var tests []string
		for _, t := range pv.path.Tests {
			if t.Calls == cur.node.ID {
				tests = append(tests, "+"+r.short(t.Test))
			}
		}
		if len(tests) > 0 {
			tag += " · " + strings.Join(tests, ", ")
		} else if slices.Contains(pv.path.Untested, cur.node.ID) {
			tag += " · untested"
		}
	}
	if r.foldComments {
		tag += " · comments folded"
	}
	if next := r.nextStepTag(a, placed); next != "" {
		tag += " · " + next
	}
	return tag
}

// pageThreadTitle is who started a thread, which on a page takes the place of
// the first comment's own heading.
func pageThreadTitle(t forge.Thread) string {
	title := t.Comments[0].Author
	if t.Resolved {
		title += " · resolved"
	}
	return title
}
