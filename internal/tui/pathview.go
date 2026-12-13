package tui

import (
	"fmt"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// Pane widths, in cells, as the design canvas drew them; below these window
// widths the tree, then the pane, are left out.
const (
	treeWidth = 28
	paneWidth = 36
	treeFrom  = 110
	paneFrom  = 90
	tabWidth  = 4
)

// step is one stop of the path view: a node of a path, or a whole file for
// the files no path reaches.
type step struct {
	node  *protocol.Node
	file  string
	depth int
}

type jump struct {
	step, cursor int
}

type pathView struct {
	title  string
	pathID string
	path   *protocol.Path
	steps  []step
	at     int
	cursor int
	top    int
	// whole shows the whole file instead of the step's declaration.
	whole bool
	side  bool
	// visual is the line a V selection started at, or -1.
	visual int
	back   []jump
	search string
	// cursorTo is a head line to put the cursor on once the diff is in.
	cursorTo int
}

func (r *review) openPath(a *App, i, row int) tea.Cmd {
	paths := r.pathList()
	if i < 0 || i >= len(paths) {
		return nil
	}
	p := paths[i]
	var steps []step
	for _, row := range p.Rows {
		n, ok := r.nodes[row.Node]
		if !ok {
			continue
		}
		steps = append(steps, step{node: &n, file: n.Path, depth: row.Depth})
	}
	at := 0
	for i, st := range steps {
		if st.node.Status != protocol.NodeContext {
			at = i
			break
		}
	}
	if row >= 0 {
		at = row
	} else if pos, ok := r.state.Positions[p.ID]; ok {
		at = pos.Step
	}
	r.pv = pathView{title: fmt.Sprintf("path %d · %s", i+1, r.pathName(p)), pathID: p.ID, path: &paths[i], steps: steps, visual: -1}
	r.view = viewPath
	return r.goStep(a, min(at, max(len(steps)-1, 0)))
}

// openFiles opens a group of files, starting at one.
func (r *review) openFiles(a *App, group, file string) tea.Cmd {
	tests, unpathed := r.fileGroups()
	files := map[string][]string{"tests": tests, "unpathed": unpathed}[group]
	if len(files) == 0 {
		return nil
	}
	steps := make([]step, 0, len(files))
	at := 0
	for i, f := range files {
		steps = append(steps, step{file: f})
		if f == file {
			at = i
		}
	}
	names := map[string]string{"tests": "changed tests", "unpathed": "hunks in no path"}
	r.pv = pathView{title: names[group], steps: steps, visual: -1, whole: true}
	r.view = viewPath
	return r.goStep(a, at)
}

func (r *review) goStep(a *App, at int) tea.Cmd {
	pv := &r.pv
	if len(pv.steps) == 0 {
		return nil
	}
	pv.at = max(0, min(at, len(pv.steps)-1))
	pv.cursor, pv.top = 0, 0
	if pv.pathID != "" {
		if r.state.Positions == nil {
			r.state.Positions = map[string]store.Position{}
		}
		r.state.Positions[pv.pathID] = store.Position{Step: pv.at, Path: pv.steps[pv.at].file}
	}
	pv.firstChange(a, r)
	return tea.Batch(a.loadDiff(pv.steps[pv.at].file), r.markSeen(a), a.save())
}

func (pv *pathView) current() step {
	if pv.at < len(pv.steps) {
		return pv.steps[pv.at]
	}
	return step{}
}

// lines are the diff lines the view shows for the current step.
func (r *review) lines(a *App) []diffLine {
	st := r.pv.current()
	doc := r.diffs[st.file]
	if doc == nil {
		return []diffLine{}
	}
	folding := a.foldUnchanged()
	if st.node != nil && !r.pv.whole {
		// A step the change doesn't touch shows the whole function: it's
		// on the path for how it calls the next one.
		return doc.within(st.node.Lines, st.node.BaseLines, folding && st.node.Status != protocol.NodeContext)
	}
	if folding {
		return fold(doc.lines)
	}
	return doc.lines
}

func (a *App) foldUnchanged() bool {
	if f := a.opts.Config.Review.FoldUnchanged; f != nil {
		return *f
	}
	return true
}

func (a *App) seenOnScroll() bool {
	if f := a.opts.Config.Review.SeenOnScroll; f != nil {
		return *f
	}
	return true
}

func (pv *pathView) firstChange(a *App, r *review) {
	lines := r.lines(a)
	if pv.cursorTo > 0 && len(lines) > 0 {
		for i, l := range lines {
			if l.new >= pv.cursorTo && l.kind != lineDel {
				pv.cursor, pv.cursorTo = i, 0
				pv.clamp(a)
				return
			}
		}
	}
	for i, l := range lines {
		if l.kind == lineAdd || l.kind == lineDel {
			pv.cursor = i
			return
		}
	}
}

// bodyHeight is the lines the diff has: the window less the tab bar, the
// status line and the call chain above the diff.
func (a *App) bodyHeight() int {
	return max(a.height-3, 1)
}

func (pv *pathView) clamp(a *App) {
	r := a.review
	n := len(r.lines(a))
	pv.cursor = max(0, min(pv.cursor, n-1))
	h := a.bodyHeight()
	if pv.cursor < pv.top {
		pv.top = pv.cursor
	}
	if pv.cursor >= pv.top+h {
		pv.top = pv.cursor - h + 1
	}
	pv.top = max(0, min(pv.top, max(n-h, 0)))
}

// markSeen marks the hunks whose last line is on screen.
func (r *review) markSeen(a *App) tea.Cmd {
	if r.view != viewPath || !a.seenOnScroll() {
		return nil
	}
	lines := r.lines(a)
	st := r.pv.current()
	f, ok := r.files[st.file]
	if !ok || len(lines) == 0 {
		return nil
	}
	end := min(r.pv.top+a.bodyHeight(), len(lines))
	visible := lines[r.pv.top:end]
	var ids []string
	for _, id := range f.Hunks {
		h := r.hunks[id]
		for _, l := range visible {
			if (h.New.Count > 0 && l.new == h.New.Start+h.New.Count-1 && l.kind != lineDel) ||
				(h.New.Count == 0 && l.old == h.Old.Start+h.Old.Count-1 && l.kind == lineDel) {
				ids = append(ids, id)
				break
			}
		}
	}
	if r.markHunks(ids, true) {
		return a.save()
	}
	return nil
}

// hunkAt is the hunk a line belongs to.
func (r *review) hunkAt(path string, l diffLine) (string, bool) {
	f, ok := r.files[path]
	if !ok {
		return "", false
	}
	for _, id := range f.Hunks {
		h := r.hunks[id]
		switch {
		case l.kind == lineDel && l.old >= h.Old.Start && l.old < h.Old.Start+max(h.Old.Count, 1):
			return id, true
		case l.kind != lineDel && l.new >= h.New.Start && l.new < h.New.Start+max(h.New.Count, 1):
			return id, true
		}
	}
	return "", false
}

var pathKeys = []string{
	"j", "k", "down", "up", "gg", "G", "ctrl+d", "ctrl+u", "{", "}", "]s", "[s", "]c", "[c", "]h", "[h", "]t", "[t",
	"]]", "[[", "K", "gd", "e", "cc", "cb", "cq", "cn", "ce", "cd", "mh", "mr", "t", "o", "-", "/", "n", "N", "V", "esc",
	"r", "x", "T", "S", "C", "gm", "ctrl+p", "enter",
}

func (r *review) pathKey(a *App, cmd string, n int) tea.Cmd {
	pv := &r.pv
	lines := r.lines(a)
	move := func(to int) tea.Cmd {
		pv.cursor = to
		pv.clamp(a)
		return r.markSeen(a)
	}
	switch cmd {
	case "j", "down":
		return move(pv.cursor + n)
	case "k", "up":
		return move(pv.cursor - n)
	case "gg":
		return move(0)
	case "G":
		return move(len(lines) - 1)
	case "ctrl+d":
		return move(pv.cursor + a.bodyHeight()/2*n)
	case "ctrl+u":
		return move(pv.cursor - a.bodyHeight()/2*n)
	case "}", "]c":
		if i, ok := nextChange(lines, pv.cursor, 1); ok {
			return move(i)
		}
		if cmd == "]c" && pv.at < len(pv.steps)-1 {
			return r.goStep(a, pv.at+1)
		}
	case "{", "[c":
		if i, ok := nextChange(lines, pv.cursor, -1); ok {
			return move(i)
		}
		if cmd == "[c" && pv.at > 0 {
			return r.goStep(a, pv.at-1)
		}
	case "]s":
		return r.goStep(a, pv.at+n)
	case "[s":
		return r.goStep(a, pv.at-n)
	case "]h", "[h":
		dir := 1
		if cmd == "[h" {
			dir = -1
		}
		if i, ok := r.nextHunk(lines, pv.cursor, dir); ok {
			return move(i)
		}
	case "]t", "[t":
		dir := 1
		if cmd == "[t" {
			dir = -1
		}
		for i := pv.cursor + dir; i >= 0 && i < len(lines); i += dir {
			if r.marked(pv.current().file, lines[i]) {
				return move(i)
			}
		}
	case "]]":
		return r.follow(a, lines, n)
	case "[[":
		if len(pv.back) > 0 {
			j := pv.back[len(pv.back)-1]
			pv.back = pv.back[:len(pv.back)-1]
			cmd := r.goStep(a, j.step)
			pv.cursor = j.cursor
			pv.clamp(a)
			return cmd
		}
	case "mh":
		var ids []string
		from, to := pv.selection()
		for i := from; i <= to && i < len(lines); i++ {
			if id, ok := r.hunkAt(pv.current().file, lines[i]); ok {
				ids = append(ids, id)
			}
		}
		pv.visual = -1
		if len(ids) > 0 && r.markHunks(ids, !r.state.Seen[ids[0]]) {
			return a.save()
		}
	case "mr":
		if pv.path != nil {
			for i, p := range r.pathList() {
				if p.ID == pv.pathID {
					return r.markPath(a, i)
				}
			}
		}
	case "t":
		pv.side = !pv.side
	case "o":
		pv.whole = !pv.whole
		pv.firstChange(a, r)
		pv.clamp(a)
	case "-":
		r.view = viewOverview
	case "V":
		if pv.visual >= 0 {
			pv.visual = -1
		} else {
			pv.visual = pv.cursor
		}
	case "esc":
		pv.visual = -1
	case "/":
		r.openSearch()
	case "n", "N":
		dir := 1
		if cmd == "N" {
			dir = -1
		}
		if i, ok := searchFrom(lines, pv.cursor, dir, pv.search); ok {
			return move(i)
		}
		a.notice = "not found: " + pv.search
	case "K":
		return r.showFunction(a)
	case "gd":
		return r.peekOnLine(a, lines)
	case "e":
		return r.edit(a, lines)
	case "cc", "cb", "cq", "cn":
		kind := map[string]store.CommentKind{"cc": a.defaultKind(), "cb": store.KindBlocking, "cq": store.KindQuestion, "cn": store.KindNit}[cmd]
		return r.compose(a, lines, kind)
	case "ce":
		return r.editComment(a, lines)
	case "cd":
		return r.deleteComment(a, lines)
	case "r":
		return r.replyOnLine(a, lines)
	case "x":
		return r.resolveOnLine(a, lines)
	case "T":
		r.view = viewThreads
	case "S":
		r.view = viewSend
	case "C":
		r.view = viewCommits
		return a.loadCommits()
	case "gm":
		r.view = viewMap
	case "ctrl+p":
		r.openFinder()
	case "enter":
		return r.showThread(a, lines)
	}
	return nil
}

func (pv *pathView) selection() (int, int) {
	if pv.visual < 0 {
		return pv.cursor, pv.cursor
	}
	return min(pv.visual, pv.cursor), max(pv.visual, pv.cursor)
}

func nextChange(lines []diffLine, from, dir int) (int, bool) {
	changed := func(i int) bool { return lines[i].kind == lineAdd || lines[i].kind == lineDel }
	i := from
	for i >= 0 && i < len(lines) && changed(i) {
		i += dir
	}
	for ; i >= 0 && i < len(lines); i += dir {
		if changed(i) {
			if dir < 0 {
				for i > 0 && changed(i-1) {
					i--
				}
			}
			return i, true
		}
	}
	return 0, false
}

func (r *review) nextHunk(lines []diffLine, from, dir int) (int, bool) {
	if len(lines) == 0 {
		return 0, false
	}
	file := r.pv.current().file
	cur, _ := r.hunkAt(file, lines[max(0, min(from, len(lines)-1))])
	for i := from + dir; i >= 0 && i < len(lines); i += dir {
		if id, ok := r.hunkAt(file, lines[i]); ok && id != cur {
			if dir < 0 {
				for i > 0 {
					if prev, ok := r.hunkAt(file, lines[i-1]); !ok || prev != id {
						break
					}
					i--
				}
			}
			return i, true
		}
	}
	return 0, false
}

func searchFrom(lines []diffLine, from, dir int, text string) (int, bool) {
	if text == "" || len(lines) == 0 {
		return 0, false
	}
	for k := 1; k <= len(lines); k++ {
		i := ((from+dir*k)%len(lines) + len(lines)) % len(lines)
		if strings.Contains(lines[i].text, text) {
			return i, true
		}
	}
	return 0, false
}

// follow goes into the function the line's nth call reaches, by the path's
// edges, pushing where it was so [[ comes back.
func (r *review) follow(a *App, lines []diffLine, n int) tea.Cmd {
	pv := &r.pv
	st := pv.current()
	if st.node == nil || pv.path == nil || len(lines) == 0 {
		return nil
	}
	line := lines[pv.cursor].new
	var targets []string
	for _, e := range pv.path.Edges {
		if e.From != st.node.ID {
			continue
		}
		for _, l := range e.Lines {
			if l == line {
				targets = append(targets, e.To)
				break
			}
		}
	}
	if len(targets) == 0 {
		a.notice = "no call on this line the path follows"
		return nil
	}
	target := targets[min(n, len(targets))-1]
	for i, s := range pv.steps {
		if s.node != nil && s.node.ID == target {
			pv.back = append(pv.back, jump{step: pv.at, cursor: pv.cursor})
			return r.goStep(a, i)
		}
	}
	return nil
}

func (r *review) marked(path string, l diffLine) bool {
	side, line := sideOf(l)
	return len(r.threadsAt(path, l.new)) > 0 || len(r.commentsAt(path, side, line)) > 0
}

func sideOf(l diffLine) (store.Side, int) {
	if l.kind == lineDel {
		return store.SideBase, l.old
	}
	return store.SideHead, l.new
}

func (a *App) defaultKind() store.CommentKind {
	switch k := store.CommentKind(a.opts.Config.Review.CommentKind); k {
	case store.KindBlocking, store.KindQuestion, store.KindNit, store.KindNote:
		return k
	}
	return store.KindBlocking
}

// --- drawing

func (r *review) pathLines(a *App, height int) []string {
	s := a.styles
	treeW, paneW := 0, 0
	if a.width >= treeFrom {
		treeW = treeWidth
	}
	if a.width >= paneFrom {
		paneW = paneWidth
	}
	diffW := a.width - treeW - paneW
	if treeW > 0 {
		diffW--
	}
	if paneW > 0 {
		diffW--
	}
	diff := r.diffColumn(a, diffW, height)
	cols := []string{}
	sep := s.border.Render(strings.Repeat("│\n", height-1) + "│")
	if treeW > 0 {
		cols = append(cols, column(r.treeColumn(a, treeW, height), treeW, height, s.body), sep)
	}
	cols = append(cols, column(diff, diffW, height, s.body))
	if paneW > 0 {
		cols = append(cols, sep, column(r.paneColumn(a, paneW, height), paneW, height, s.body))
	}
	return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, cols...), "\n")
}

// column pads lines to w by h in style.
func column(lines []string, w, h int, style lipgloss.Style) string {
	out := make([]string, h)
	for i := range h {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(lines[i], w, "")
		}
		if pad := w - lipgloss.Width(l); pad > 0 {
			l += style.Render(strings.Repeat(" ", pad))
		}
		out[i] = l
	}
	return strings.Join(out, "\n")
}

func (r *review) treeColumn(a *App, w, height int) []string {
	s := a.styles
	pv := &r.pv
	lines := []string{s.accentBold.Render(" " + clip(pv.title, w-2))}
	for i, st := range pv.steps {
		mark, name, extra := "○", st.file, ""
		if st.node != nil {
			name = st.node.Short
			extra = statusMark(st.node.Status)
			if r.seen(*st.node) {
				mark = "✓"
			}
			if st.node.Status == protocol.NodeContext {
				mark = "·"
			}
		}
		if i == pv.at {
			mark = "▸"
		}
		text := fmt.Sprintf(" %s%s %s %s", strings.Repeat(" ", st.depth), mark, name, extra)
		style := s.body
		if i == pv.at {
			style = s.activeRow
		}
		lines = append(lines, style.Render(clip(text, w)))
	}
	if st := pv.current(); st.node != nil && pv.path != nil {
		var tests []string
		for _, t := range pv.path.Tests {
			if t.Calls == st.node.ID {
				tests = append(tests, r.short(t.Test))
			}
		}
		lines = append(lines, "", s.accentBold.Render(" tests reaching it"))
		if len(tests) == 0 {
			lines = append(lines, s.danger.Render(" none"))
		}
		for _, t := range tests {
			lines = append(lines, s.ok.Render(clip(" + "+t, w)))
		}
	}
	return scrollTo(lines, pv.at+1, height)
}

func (r *review) chain() string {
	pv := &r.pv
	if pv.at >= len(pv.steps) || pv.steps[pv.at].node == nil {
		return pv.current().file
	}
	var names []string
	depth := pv.steps[pv.at].depth
	for i := pv.at - 1; i >= 0 && depth > 0; i-- {
		if pv.steps[i].depth < depth && pv.steps[i].node != nil {
			names = append([]string{pv.steps[i].node.Short}, names...)
			depth = pv.steps[i].depth
		}
	}
	names = append(names, pv.steps[pv.at].node.Short)
	return strings.Join(names, " › ")
}

func (r *review) diffColumn(a *App, w, height int) []string {
	s := a.styles
	pv := &r.pv
	st := pv.current()
	lines := []string{s.bar.Render(clip(" "+r.chain()+"  ·  "+st.file, w))}
	doc := r.diffs[st.file]
	if doc == nil {
		msg := "loading " + st.file
		if f, ok := r.files[st.file]; ok && f.Binary {
			msg = st.file + " is binary"
		}
		return append(lines, s.muted.Render(" "+msg))
	}
	dl := r.lines(a)
	if len(dl) == 0 {
		return lines
	}
	from, to := pv.selection()
	end := min(pv.top+height-1, len(dl))
	if pv.side {
		return append(lines, r.sideBySide(a, dl, w, from, to)...)
	}
	for i := pv.top; i < end; i++ {
		lines = append(lines, r.renderLine(a, st.file, dl[i], w, i == pv.cursor, i >= from && i <= to && pv.visual >= 0))
	}
	return lines
}

func (r *review) renderLine(a *App, file string, l diffLine, w int, cursor, selected bool) string {
	s := a.styles
	base := s.body
	switch {
	case selected:
		base = s.selected
	case cursor:
		base = s.cursor
	}
	if l.kind == lineFold {
		return base.Render(fmt.Sprintf("       ··· %s unchanged", count(l.folded, "line")))
	}
	mark, num, textStyle, spanStyle := " ", l.new, base, base
	switch l.kind {
	case lineAdd:
		mark, textStyle, spanStyle = "+", base.Foreground(s.p.AddText), base.Foreground(s.p.AddText).Background(s.p.AddSoft).Bold(true)
	case lineDel:
		mark, num, textStyle, spanStyle = "-", l.old, base.Foreground(s.p.DelText), base.Foreground(s.p.DelText).Background(s.p.DelSoft).Bold(true)
	case lineSame, lineUnset, lineFold:
	}
	markStyle := base.Foreground(s.p.Muted)
	if l.kind == lineAdd {
		markStyle = base.Foreground(s.p.Ok)
	}
	if l.kind == lineDel {
		markStyle = base.Foreground(s.p.Danger)
	}
	if r.marked(file, l) {
		mark, markStyle = "●", base.Foreground(s.p.Warn)
	}
	reviewed := " "
	if id, ok := r.hunkAt(file, l); ok && r.state.Seen[id] && l.kind != lineSame {
		reviewed = "▎"
	}
	prefix := markStyle.Render(mark) + base.Foreground(s.p.Muted).Render(fmt.Sprintf(" %4d", num)) + base.Foreground(s.p.Ok).Render(reviewed) + base.Render(" ")
	text := highlight(l.text, l.spans, textStyle, spanStyle)
	hint := ""
	side, line := sideOf(l)
	for _, i := range r.commentsAt(file, side, line) {
		c := r.state.Comments[i]
		if line == max(c.Line, c.EndLine) {
			hint = base.Foreground(s.p.Warn).Render("   ● " + string(c.Kind))
		}
	}
	return prefix + text + hint
}

// highlight draws text with its changed byte spans in spanStyle, tabs
// expanded.
func highlight(text string, spans []protocol.ByteRange, style, spanStyle lipgloss.Style) string {
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		start, end := max(sp[0], pos), min(sp[1], len(text))
		if start >= end {
			continue
		}
		b.WriteString(style.Render(expand(text[pos:start])))
		b.WriteString(spanStyle.Render(expand(text[start:end])))
		pos = end
	}
	if pos < len(text) {
		b.WriteString(style.Render(expand(text[pos:])))
	}
	return b.String()
}

func expand(s string) string {
	return strings.ReplaceAll(s, "\t", strings.Repeat(" ", tabWidth))
}

// sideBySide draws the lines as pairs: unchanged lines on both sides, and a
// run of deleted lines beside the added lines that replace them.
func (r *review) sideBySide(a *App, dl []diffLine, w, from, to int) []string {
	s := a.styles
	half := (w - 1) / 2
	type pair struct {
		left, right *diffLine
		at          int
	}
	var pairs []pair
	for i := 0; i < len(dl); {
		switch dl[i].kind {
		case lineDel:
			var dels, adds []int
			for i < len(dl) && dl[i].kind == lineDel {
				dels = append(dels, i)
				i++
			}
			for i < len(dl) && dl[i].kind == lineAdd {
				adds = append(adds, i)
				i++
			}
			for k := 0; k < max(len(dels), len(adds)); k++ {
				p := pair{}
				if k < len(dels) {
					p.left, p.at = &dl[dels[k]], dels[k]
				}
				if k < len(adds) {
					p.right = &dl[adds[k]]
					if p.left == nil {
						p.at = adds[k]
					}
				}
				pairs = append(pairs, p)
			}
		case lineAdd:
			pairs = append(pairs, pair{right: &dl[i], at: i})
			i++
		case lineSame, lineFold, lineUnset:
			pairs = append(pairs, pair{left: &dl[i], right: &dl[i], at: i})
			i++
		}
	}
	file := r.pv.current().file
	var out []string
	for _, p := range pairs {
		if p.at < r.pv.top {
			continue
		}
		cur := p.at == r.pv.cursor
		sel := r.pv.visual >= 0 && p.at >= from && p.at <= to
		left, right := s.body.Render(""), s.body.Render("")
		if p.left != nil {
			l := *p.left
			if l.kind == lineSame {
				l = diffLine{kind: lineSame, new: l.old, text: l.text}
			}
			left = r.renderLine(a, file, l, half, cur, sel)
		}
		if p.right != nil {
			right = r.renderLine(a, file, *p.right, half, cur, sel)
		}
		out = append(out, column([]string{left}, half, 1, s.body)+s.border.Render("│")+column([]string{right}, w-half-1, 1, s.body))
	}
	return out
}

func (r *review) paneColumn(a *App, w, height int) []string {
	s := a.styles
	pv := &r.pv
	dl := r.lines(a)
	if len(dl) == 0 || pv.cursor >= len(dl) {
		return nil
	}
	l := dl[pv.cursor]
	side, line := sideOf(l)
	file := pv.current().file
	out := []string{s.accentBold.Render(fmt.Sprintf(" line %d", line))}
	for _, t := range r.threadsAt(file, l.new) {
		out = append(out, "")
		state := "open"
		if t.Resolved {
			state = "resolved"
		}
		out = append(out, s.muted.Render(" thread · "+state))
		for _, c := range t.Comments {
			out = append(out, wrapIn(s.body, " "+c.Author+": "+c.Body, w)...)
		}
		out = append(out, s.key.Render(" r")+s.muted.Render(" reply  ")+s.key.Render("x")+s.muted.Render(" resolve"))
	}
	for _, i := range r.commentsAt(file, side, line) {
		c := r.state.Comments[i]
		head := fmt.Sprintf(" %s · not sent", c.Kind)
		if c.ReplyTo != "" {
			head = " reply · not sent"
		}
		out = append(out, "", s.warn.Render(head))
		out = append(out, wrapIn(s.body, " "+c.Body, w)...)
		out = append(out, s.key.Render(" ce")+s.muted.Render(" edit  ")+s.key.Render("cd")+s.muted.Render(" delete"))
	}
	if len(out) == 1 {
		out = append(out, "", s.muted.Render(" cc comment · cb blocking"), s.muted.Render(" cq question · cn nit"), s.muted.Render(" V select lines first"))
	}
	return out
}

// wrapIn breaks plain text to width w at spaces, cutting a word only when
// it is longer than a whole line, and draws each line in style.
func wrapIn(style lipgloss.Style, text string, w int) []string {
	lines := strings.Split(ansi.Wrap(text, max(w-1, 10), ""), "\n")
	for i, l := range lines {
		lines[i] = style.Render(strings.TrimRight(l, " "))
	}
	return lines
}

// callName finds calls on a line: a name, maybe qualified, before "(".
var callName = regexp.MustCompile(`(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Za-z_][A-Za-z0-9_]*)\(`)

// clip cuts plain text to n cells.
func clip(text string, n int) string {
	if n <= 0 {
		return ""
	}
	return ansi.Truncate(text, n, "…")
}
