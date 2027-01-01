package tui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// tabWidth is how many cells a tab takes in the diff, as most editors
// draw Go.
const tabWidth = 4

// step is one stop of the path view: a node of a path, or a whole file for
// the files no path reaches.
type step struct {
	node  *protocol.Node
	file  string
	depth int
	// row is the step's row in its path, or -1 for a whole file.
	row   int
	join  bool
	chain []string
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
	// trim folds away what a step shows outside its function, or the
	// unchanged runs of a whole file.
	trim bool
	// built are the lines last built for the step, and builtFor what
	// they were built from.
	built    []diffLine
	builtFor linesKey
	side     bool
	// mdWidth is the width rendered Markdown was last drawn at, and
	// mdShown whether the step's lines were last built rendered.
	mdWidth int
	mdShown bool
	// visual is the line a V selection started at, or -1.
	visual int
	back   []jump
	search string
	// cursorTo is a head line to put the cursor on once the diff is in.
	cursorTo int
	// shown is how many of the step's lines the diff box drew last, fewer
	// than its height when boxes sit under some of them.
	shown int
	// drawnW is how wide it drew them.
	drawnW int
}

func (r *review) previewPath(a *App, i, row int) tea.Cmd {
	paths := r.PathList()
	if i < 0 || i >= len(paths) {
		return nil
	}
	p := paths[i]
	var steps []step
	// groupDepths tracks the tree depths of active reviewing.GroupRow ancestors so
	// omitted group headers don't leave their children looking deeper than
	// preceding siblings in chain() and stepHasUnseen().
	var groupDepths []int
	for _, c := range r.CallRows(p) {
		for len(groupDepths) > 0 && groupDepths[len(groupDepths)-1] >= c.Row.Depth {
			groupDepths = groupDepths[:len(groupDepths)-1]
		}
		if c.Kind == reviewing.GroupRow {
			groupDepths = append(groupDepths, c.Row.Depth)
			continue
		}
		n, ok := r.Nodes[c.Row.Node]
		if !ok {
			continue
		}
		steps = append(steps, step{
			node:  &n,
			file:  n.Path,
			depth: c.Row.Depth - len(groupDepths),
			row:   c.At,
			join:  c.Row.Join,
			chain: c.Chain,
		})
	}
	at := 0
	firstChanged := -1
	for si, st := range steps {
		if st.join || len(st.chain) > 0 || st.node.Status == protocol.NodeContext {
			continue
		}
		if firstChanged < 0 {
			firstChanged = si
		}
		if !r.Seen(*st.node) {
			at = si
			firstChanged = -1
			break
		}
	}
	if firstChanged >= 0 {
		at = firstChanged
	}
	if row >= 0 {
		matched := false
		for si, st := range steps {
			if st.row == row {
				at = si
				matched = true
				break
			}
		}
		if !matched {
			for si, st := range steps {
				if st.row <= row {
					at = si
				}
			}
		}
	} else if pos, ok := r.State.Positions[p.ID]; ok {
		at = pos.Step
	}
	at = min(at, max(len(steps)-1, 0))
	side := a.sideBySide()
	if len(r.pv.steps) > 0 {
		side = r.pv.side
	}
	r.pv = pathView{
		title:  fmt.Sprintf("path %d · %s", i+1, r.PathName(p)),
		pathID: p.ID, path: &paths[i], steps: steps, at: at, visual: -1, side: side,
	}
	r.pv.firstChange(a, r)
	if len(steps) == 0 {
		return nil
	}
	return tea.Batch(a.loadDiff(steps[at].file), r.prefetch(a))
}

func (r *review) openPath(a *App, i, row int) tea.Cmd {
	paths := r.PathList()
	if i < 0 || i >= len(paths) {
		return nil
	}
	if r.wb.unfolded == nil {
		r.wb.unfolded = map[string]bool{}
	}
	r.wb.unfolded[paths[i].ID] = true
	r.wb.inDiff = true
	pre := r.previewPath(a, i, row)
	r.syncRailToCurrent()
	a.setFocus("workbench", r.workbenchPanes(a), "diff")
	return tea.Batch(pre, r.goStep(a, r.pv.at))
}

// prefetch asks for the diffs of the open path's other files, so a step in
// them opens without waiting for difftastic. The server answers requests
// concurrently, and goStep asked for the current file first.
func (r *review) prefetch(a *App) tea.Cmd {
	var cmds []tea.Cmd
	for _, st := range r.pv.steps {
		if cmd := a.loadDiff(st.file); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return tea.Batch(cmds...)
}

func (r *review) previewFiles(a *App, group, file string) tea.Cmd {
	files := r.FileGroups()[reviewing.Group(group)]
	if len(files) == 0 {
		return nil
	}
	steps := make([]step, 0, len(files))
	at := 0
	for i, f := range files {
		steps = append(steps, step{file: f, row: -1})
		if f == file {
			at = i
		}
	}
	side := a.sideBySide()
	if len(r.pv.steps) > 0 {
		side = r.pv.side
	}
	names := map[string]string{"tests": "changed tests", "unpathed": "hunks in no path", "unbuilt": "not in this build"}
	r.pv = pathView{title: names[group], steps: steps, at: at, visual: -1, side: side}
	r.pv.firstChange(a, r)
	return a.loadDiff(steps[at].file)
}

// openFiles opens a group of files, starting at one.
func (r *review) openFiles(a *App, group, file string) tea.Cmd {
	if r.wb.unfolded == nil {
		r.wb.unfolded = map[string]bool{}
	}
	r.wb.unfolded[group] = true
	r.wb.inDiff = true
	pre := r.previewFiles(a, group, file)
	if len(r.pv.steps) == 0 {
		return nil
	}
	r.syncRailToFile(group, file)
	a.setFocus("workbench", r.workbenchPanes(a), "diff")
	return tea.Batch(pre, r.goStep(a, r.pv.at))
}

func (r *review) syncRailToCurrent() {
	pv := &r.pv
	if pv.pathID == "" || pv.at >= len(pv.steps) {
		return
	}
	pIdx := r.pathIndex()
	if pIdx < 0 {
		return
	}
	wantRow := pv.steps[pv.at].row
	items := r.railItems()
	for idx, it := range items {
		if it.kind == railStep && it.path == pIdx && it.row == wantRow {
			r.wb.cursor = idx
			return
		}
	}
	for idx, it := range items {
		if it.kind == railPath && it.path == pIdx {
			r.wb.cursor = idx
			return
		}
	}
}

func (r *review) syncRailToFile(group, file string) {
	for idx, it := range r.railItems() {
		if it.kind == railFile && it.group == group && it.file == file {
			r.wb.cursor = idx
			return
		}
	}
}

func (r *review) goStep(a *App, at int) tea.Cmd {
	pv := &r.pv
	if len(pv.steps) == 0 {
		return nil
	}
	pv.at = max(0, min(at, len(pv.steps)-1))
	pv.cursor, pv.top = 0, 0
	if pv.pathID != "" {
		if r.State.Positions == nil {
			r.State.Positions = map[string]store.Position{}
		}
		r.State.Positions[pv.pathID] = store.Position{Step: pv.at, Path: pv.steps[pv.at].file}
	}
	r.syncRailToCurrent()
	pv.firstChange(a, r)
	return tea.Batch(a.loadDiff(pv.steps[pv.at].file), r.markSeen(a), a.save())
}

func (pv *pathView) current() step {
	if pv.at < len(pv.steps) {
		return pv.steps[pv.at]
	}
	return step{}
}

// lines are the diff lines the view shows for the current step. They are
// built once for each step, diff and fold, since drawing a frame and
// answering a key each ask for them several times.
func (r *review) lines(a *App) []diffLine {
	st := r.pv.current()
	doc := r.diffs[st.file]
	if doc == nil {
		return []diffLine{}
	}
	key := linesKey{doc: doc, node: st.node, trim: r.pv.trim, fold: a.foldUnchanged()}
	rendered := r.rendered(a)
	r.pv.mdShown = rendered
	if rendered {
		key.mdWidth = max(cmp.Or(r.pv.mdWidth, mdDefaultWidth), 10)
		key.images = r.imagesLoaded + a.diagrams.drawn
		key.theme = a.styles.theme
	}
	if r.pv.built != nil && r.pv.builtFor == key {
		return r.pv.built
	}
	var out []diffLine
	switch {
	case rendered:
		out = r.renderedLines(a, st.file, doc, key.mdWidth)
		if key.fold != r.pv.trim {
			out = fold(out)
		}
	case st.node != nil:
		// A step shows its whole file, its function in full and the rest
		// dimmed, or folded away with o.
		out = doc.zen(st.node, r.pv.trim)
	case key.fold != r.pv.trim:
		out = fold(doc.lines)
	default:
		out = doc.lines
	}
	r.pv.built, r.pv.builtFor = out, key
	return out
}

// linesKey is what a step's lines are built from.
type linesKey struct {
	doc        *diffDoc
	node       *protocol.Node
	trim, fold bool
	// mdWidth, images and theme are what rendered Markdown was laid out for.
	mdWidth, images int
	theme           Theme
}

// mdDefaultWidth lays Markdown out before the diff box has been drawn.
const mdDefaultWidth = 80

func (a *App) foldUnchanged() bool {
	if f := a.opts.Config.Review.FoldUnchanged; f != nil {
		return *f
	}
	return true
}

// sideBySide is how a diff opens, from review.layout; t switches it.
func (a *App) sideBySide() bool {
	return a.opts.Config.Review.Layout == config.LayoutSideBySide
}

func (a *App) seenOnScroll() bool {
	if f := a.opts.Config.Review.SeenOnScroll; f != nil {
		return *f
	}
	return true
}

func (a *App) renderMarkdown() bool {
	if f := a.opts.Config.Review.RenderMarkdown; f != nil {
		return *f
	}
	return true
}

func (a *App) lineTint() bool {
	f := a.opts.Config.Review.LineTint
	return f != nil && *f
}

func (pv *pathView) firstChange(a *App, r *review) {
	defer pv.center(a, r)
	lines := r.lines(a)
	if pv.cursorTo > 0 && len(lines) > 0 {
		for i, l := range lines {
			if l.new >= pv.cursorTo && l.kind != lineDel {
				pv.cursor, pv.cursorTo = i, 0
				return
			}
		}
	}
	for i, l := range lines {
		if (l.kind == lineAdd || l.kind == lineDel) && !l.dim {
			pv.cursor = i
			return
		}
	}
	for i, l := range lines {
		if !l.dim {
			pv.cursor = i
			return
		}
	}
}

// bodyHeight is the lines the diff has: the window less the tab bar, the
// status line and the diff box's top and bottom edges.
func (a *App) bodyHeight() int {
	if a.opts.Page && a.bodyRows > 0 {
		return a.bodyRows
	}
	return max(a.height-4, 1)
}

// center scrolls a step's function into view once the cursor is in it:
// the function's first line near the top, a few faded lines above it, when
// the function fits; else the cursor's line a third of the way down.
func (pv *pathView) center(a *App, r *review) {
	lines := r.lines(a)
	if len(lines) == 0 {
		return
	}
	pv.cursor = max(0, min(pv.cursor, len(lines)-1))
	h := a.bodyHeight()
	start, end := pv.cursor, pv.cursor
	for start > 0 && !lines[start-1].dim {
		start--
	}
	for end+1 < len(lines) && !lines[end+1].dim {
		end++
	}
	if end-start+1 <= h-foldContext {
		pv.top = max(start-foldContext, 0)
	} else {
		pv.top = max(pv.cursor-h/3, 0)
	}
	pv.clamp(a)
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

// markSeen marks the hunks whose last line is on screen; in a step, the
// last line inside its function, since the rest is dimmed or folded away.
func (r *review) markSeen(a *App) tea.Cmd {
	if !r.diffFocused(a) || !a.seenOnScroll() {
		return nil
	}
	lines := r.lines(a)
	st := r.pv.current()
	f, ok := r.Files[st.file]
	if !ok || len(lines) == 0 {
		return nil
	}
	shown := a.bodyHeight()
	if r.pv.shown > 0 {
		shown = r.pv.shown
	}
	end := min(r.pv.top+shown, len(lines))
	var ids []string
	for _, id := range f.Hunks {
		h := r.Hunks[id]
		last, lastLit := -1, -1
		changed, lit := false, false
		for i, l := range lines {
			if l.kind == lineFold {
				continue
			}
			if (l.md == nil && h.New.Count > 0 && l.new == h.New.Start+h.New.Count-1 && l.kind != lineDel) ||
				(l.md == nil && h.New.Count == 0 && l.old == h.Old.Start+h.Old.Count-1 && l.kind == lineDel) ||
				(l.md != nil && inHunk(l, h)) {
				last = i
			}
			if inHunk(l, h) {
				changed = changed || l.kind == lineAdd || l.kind == lineDel
				if !l.dim {
					lit, lastLit = true, i
				}
			}
		}
		// difftastic saw nothing but formatting in the hunk, so it draws no
		// change to scroll to: showing its function is enough.
		if !changed && lit {
			ids = append(ids, id)
			continue
		}
		if last >= 0 && lines[last].dim && lastLit >= 0 {
			last = lastLit
		}
		if last >= r.pv.top && last < end && !lines[last].dim {
			ids = append(ids, id)
		}
	}
	before, wasOpen := r.openPathProgress()
	if !r.MarkHunks(ids, true) {
		return nil
	}
	if after, _ := r.openPathProgress(); wasOpen && before < after && r.pathDone() && len(r.visiblePathIndices()) > 1 {
		if r.jumped {
			if r.allPathsDone() {
				a.notice.text += "\nall paths reviewed · S to send"
			}
			return a.save()
		}
		r.jumped = true
		return tea.Batch(a.save(), r.nextPath(a))
	}
	return a.save()
}

// openPathProgress is how many changes of the open path are seen, and
// whether a path is open.
func (r *review) openPathProgress() (int, bool) {
	for _, p := range r.PathList() {
		if p.ID == r.pv.pathID {
			done, _ := r.PathProgress(p)
			return done, true
		}
	}
	return 0, false
}

// allPathsDone reports whether every shown path's changes are seen.
func (r *review) allPathsDone() bool {
	paths := r.PathList()
	for _, i := range r.visiblePathIndices() {
		if done, all := r.PathProgress(paths[i]); done < all {
			return false
		}
	}
	return true
}

// pathDone reports whether every change on the open path is seen.
func (r *review) pathDone() bool {
	for _, p := range r.PathList() {
		if p.ID == r.pv.pathID {
			done, all := r.PathProgress(p)
			return all > 0 && done == all
		}
	}
	return false
}

// nextPath says the open path is reviewed and opens the next one with
// changes left to see, after it and then from the top; when none is left it
// says the review is through and stays.
func (r *review) nextPath(a *App) tea.Cmd {
	paths := r.PathList()
	shown := r.visiblePathIndices()
	at := -1
	for k, i := range shown {
		if paths[i].ID == r.pv.pathID {
			at = k
		}
	}
	if at < 0 {
		return nil
	}
	name := r.PathName(paths[shown[at]])
	for step := 1; step < len(shown); step++ {
		i := shown[(at+step)%len(shown)]
		if done, all := r.PathProgress(paths[i]); done < all {
			a.done(fmt.Sprintf("path %d reviewed: %s · → path %d", shown[at]+1, name, i+1))
			return r.openPath(a, i, -1)
		}
	}
	a.done("all paths reviewed · S to send")
	return nil
}

// hunkAt is the hunk a line belongs to.
func (r *review) hunkAt(path string, l diffLine) (string, bool) {
	f, ok := r.Files[path]
	if !ok {
		return "", false
	}
	for _, id := range f.Hunks {
		if inHunk(l, r.Hunks[id]) {
			return id, true
		}
	}
	return "", false
}

// inHunk reports whether l is one of h's lines.
func inHunk(l diffLine, h protocol.Hunk) bool {
	if l.md != nil {
		return slices.Contains(l.hunks, h.ID)
	}
	if l.kind == lineDel {
		return l.old >= h.Old.Start && l.old < h.Old.Start+max(h.Old.Count, 1)
	}
	return l.new >= h.New.Start && l.new < h.New.Start+max(h.New.Count, 1)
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
		if cmd == "]c" {
			if next := r.nextChangeStep(pv.at, 1); next >= 0 {
				return r.goStep(a, next)
			}
		}
	case "{", "[c":
		if i, ok := nextChange(lines, pv.cursor, -1); ok {
			return move(i)
		}
		if cmd == "[c" {
			if prev := r.nextChangeStep(pv.at, -1); prev >= 0 {
				return r.goStep(a, prev)
			}
		}
	case "]s", "[s":
		dir := 1
		if cmd == "[s" {
			dir = -1
		}
		to := pv.at
		for range n {
			next := r.nextStep(to, dir)
			if next < 0 {
				break
			}
			to = next
		}
		if to == pv.at {
			return nil
		}
		return r.goStep(a, to)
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
			if file := pv.current().file; r.marked(file, lines[i]) || len(r.notesOn(file, lines[i])) > 0 {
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
		if len(ids) > 0 && r.MarkHunks(ids, !r.State.Seen[ids[0]]) {
			return a.save()
		}
	case "mr":
		if pv.path != nil {
			for i, p := range r.PathList() {
				if p.ID == pv.pathID {
					return r.markPath(a, i)
				}
			}
		}
	case "\\":
		return r.toggleRail(a)
	case "<":
		return a.resizeSidebar(-2 * n)
	case ">":
		return a.resizeSidebar(2 * n)
	case "=":
		return a.resizeSidebar(0)
	case "t":
		pv.side = !pv.side
	case "p":
		if isMarkdown(pv.current().file) && pv.current().node == nil {
			r.mdSource = !r.mdSource
			pv.cursor, pv.top = 0, 0
			pv.firstChange(a, r)
		}
	case "za":
		r.foldComments = !r.foldComments
	case "o":
		pv.trim = !pv.trim
		pv.firstChange(a, r)
		pv.clamp(a)
	case "V":
		if pv.visual >= 0 {
			pv.visual = -1
		} else {
			pv.visual = pv.cursor
		}
	case "y":
		return r.copyLines(a, lines)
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
		a.warn("not found: " + pv.search)
	case "K":
		return r.showFunction(a)
	case "gd":
		return r.peekOnLine(a, lines)
	case "e", "E":
		return r.edit(a, lines, cmd == "E")
	case "cc", "cb", "cq", "cn":
		kind := map[string]store.CommentKind{"cc": a.defaultKind(), "cb": store.KindBlocking, "cq": store.KindQuestion, "cn": store.KindNit}[cmd]
		return r.compose(a, lines, kind)
	case "gn":
		return r.writeNote(a, lines)
	case "ce":
		return r.editComment(a, lines)
	case "cd":
		return r.deleteComment(a, lines)
	case "r":
		return r.replyOnLine(a, lines)
	case "x":
		return r.resolveOnLine(a, lines)
	case "T", "C", "S":
		return r.openPane(a, paneKinds[cmd])
	case "A":
		return r.focusFirstFinding(a)
	case "a":
		return r.runAI(a)
	case "i":
		return r.openAsk(a)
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

func (r *review) copyLines(a *App, lines []diffLine) tea.Cmd {
	from, to := r.pv.selection()
	r.pv.visual = -1
	var out []string
	for _, l := range lines[min(from, len(lines)):min(to+1, len(lines))] {
		if l.kind != lineFold {
			out = append(out, l.text)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return copyText(a, strings.Join(out, "\n"), count(len(out), "line"))
}

func nextChange(lines []diffLine, from, dir int) (int, bool) {
	changed := func(i int) bool { return !lines[i].dim && (lines[i].kind == lineAdd || lines[i].kind == lineDel) }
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

// follow enters the function of the cursor's line's nth call into the path,
// pushing where it was so [[ comes back. On a line without one it moves to
// the next line of the step that has one.
func (r *review) follow(a *App, lines []diffLine, n int) tea.Cmd {
	pv := &r.pv
	if pv.cursor >= len(lines) {
		return nil
	}
	here := r.calls(lines[pv.cursor])
	if len(here) == 0 {
		for i := pv.cursor + 1; i < len(lines); i++ {
			if len(r.calls(lines[i])) > 0 {
				pv.cursor = i
				pv.clamp(a)
				return r.markSeen(a)
			}
		}
		a.warn("no call into the path below")
		return nil
	}
	if n > len(here) {
		a.warn(fmt.Sprintf("this line makes %s into the path", count(len(here), "call")))
		return nil
	}
	pv.back = append(pv.back, jump{step: pv.at, cursor: pv.cursor})
	return r.goStep(a, here[n-1].step)
}

// A call is a call on a line of the step's function into another step of
// the path.
type call struct {
	step int
	name string
	// at is where the name starts in the line, or -1 when it isn't there.
	at int
}

// calls are the calls l makes into the path's steps by the path's edges,
// each function once, in the order the line makes them: what ]], 2]] and so
// on enter.
func (r *review) calls(l diffLine) []call {
	pv := &r.pv
	st := pv.current()
	if st.node == nil || pv.path == nil || l.new == 0 || l.kind == lineDel {
		return nil
	}
	var out []call
	for _, e := range pv.path.Edges {
		if e.From != st.node.ID || !slices.Contains(e.Lines, l.new) {
			continue
		}
		for i, s := range pv.steps {
			if s.node != nil && s.node.ID == e.To && !slices.ContainsFunc(out, func(c call) bool { return c.step == i }) {
				out = append(out, call{step: i, name: s.node.Short, at: callAt(l.text, s.node.Short)})
				break
			}
		}
	}
	slices.SortStableFunc(out, func(x, y call) int { return cmp.Compare(uint(x.at), uint(y.at)) })
	return out
}

// callAt is where text calls name: name( or name[ first, else name alone,
// or -1.
func callAt(text, name string) int {
	short := name[strings.LastIndex(name, ".")+1:]
	for i := 0; i+len(short) <= len(text); {
		j := strings.Index(text[i:], short)
		if j < 0 {
			break
		}
		k := i + j + len(short)
		rest := strings.TrimLeft(text[k:], " ")
		if rest != "" && (rest[0] == '(' || rest[0] == '[') {
			return i + j
		}
		i = k
	}
	return strings.Index(text, short)
}

func (r *review) marked(path string, l diffLine) bool {
	side, line := sideOf(l)
	return len(r.ThreadsAt(path, l.new)) > 0 || len(r.CommentsAt(path, side, line)) > 0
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

func (r *review) stepHasUnseen(i int) bool {
	steps := r.pv.steps
	if i < 0 || i >= len(steps) {
		return false
	}
	st := steps[i]
	if st.node == nil {
		return true
	}
	if st.join || len(st.chain) > 0 {
		return false
	}
	if st.node.Status != protocol.NodeContext {
		return !r.Seen(*st.node)
	}
	for j := i + 1; j < len(steps) && steps[j].depth > st.depth; j++ {
		desc := steps[j]
		if desc.node != nil && !desc.join && len(desc.chain) == 0 && desc.node.Status != protocol.NodeContext && !r.Seen(*desc.node) {
			return true
		}
	}
	return false
}

func (r *review) hasUnseenSteps() bool {
	for _, st := range r.pv.steps {
		if st.node == nil {
			return true
		}
		if !st.join && len(st.chain) == 0 && st.node.Status != protocol.NodeContext && !r.Seen(*st.node) {
			return true
		}
	}
	return false
}

// nextStep is the step ]s (dir > 0) or [s (dir < 0) lands on from from,
// or -1 when there is none. Forward skips ┆ joins, folded caller-chain
// fan-in rows, already-seen ● steps, and ◇ callers whose subtree has no
// unreviewed ○ changes left (falling back to non-join steps once every
// change in the path is seen). Backward skips only ┆ joins and fan-in
// chains so [s can always return to the step just reviewed.
func (r *review) nextStep(from, dir int) int {
	steps := r.pv.steps
	if len(steps) == 0 || dir == 0 {
		return -1
	}
	skipSeen := dir > 0 && r.hasUnseenSteps()
	for i := from + dir; i >= 0 && i < len(steps); i += dir {
		st := steps[i]
		if st.node == nil {
			return i
		}
		if st.join || len(st.chain) > 0 {
			continue
		}
		if skipSeen && !r.stepHasUnseen(i) {
			continue
		}
		return i
	}
	return -1
}

// nextChangeStep is the step ]c / [c crosses to when the current step has
// no more changed lines in dir, or -1 when there is none.
func (r *review) nextChangeStep(from, dir int) int {
	steps := r.pv.steps
	if len(steps) == 0 || dir == 0 {
		return -1
	}
	skipSeen := dir > 0 && r.hasUnseenSteps()
	for i := from + dir; i >= 0 && i < len(steps); i += dir {
		st := steps[i]
		if st.node == nil {
			return i
		}
		if st.join || len(st.chain) > 0 || st.node.Status == protocol.NodeContext {
			continue
		}
		if skipSeen && r.Seen(*st.node) {
			continue
		}
		return i
	}
	return -1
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
	if ch := pv.steps[pv.at].chain; len(ch) > 0 {
		for _, id := range ch {
			names = append(names, r.Nodes[id].Short)
		}
	} else {
		names = append(names, pv.steps[pv.at].node.Short)
	}
	return strings.Join(names, " › ")
}

// renderLine draws one diff line w cells wide. An added or deleted line has
// its changed tokens in green or red, sits on a tinted background when
// review.line_tint asks for it, and gets + or - only when it has some; lines outside the step's function fade
// into the background, their changes too. The unified view numbers both
// sides, a side-by-side half its own.
func (r *review) renderLine(a *App, file string, l diffLine, cursor, selected, split bool, w int, chips string) string {
	s := &a.styles
	lp := &s.lineBody
	switch {
	case selected:
		lp = &s.lineSel
	case cursor:
		lp = &s.lineCursor
	case l.dim || !a.lineTint():
	case l.kind == lineAdd:
		lp = &s.lineAddBg
	case l.kind == lineDel:
		lp = &s.lineDelBg
	}
	if l.kind == lineFold {
		what := "unchanged"
		if l.dim {
			what = "outside this step"
		}
		return withChips(lp.muted.render(fmt.Sprintf("       ··· %s %s", count(l.folded, "line"), what)), chips, lp.base, w, split)
	}
	textStyle, textUnder := lp.text, lp.textUnder
	spanStyle, spanUnder := lp.text, lp.textUnder
	markStyle, numStyle := lp.muted, lp.muted
	mark := " "
	switch l.kind {
	case lineAdd:
		spanStyle, spanUnder = lp.addSpan, lp.addSpanUnder
		if l.changed {
			mark, markStyle = "+", lp.okBold
		}
	case lineDel:
		spanStyle, spanUnder = lp.delSpan, lp.delSpanUnder
		if l.changed {
			mark, markStyle = "-", lp.dangerBold
		}
	case lineSame, lineUnset, lineFold:
	}
	if l.dim {
		textStyle, textUnder, numStyle = lp.dimText, lp.dimText, lp.dimText
		faded := lp.dimText
		switch l.kind {
		case lineAdd:
			faded = lp.dimAdd
		case lineDel:
			faded = lp.dimDel
		case lineSame, lineUnset, lineFold:
		}
		spanStyle, spanUnder, markStyle = faded, faded, faded
	}
	switch {
	case r.marked(file, l):
		mark, markStyle = "●", lp.warn
	case len(r.notesOn(file, l)) > 0:
		mark, markStyle = "✎", lp.warn
	}
	reviewed := " "
	if l.kind != lineSame {
		if id, ok := r.hunkAt(file, l); ok && r.State.Seen[id] {
			reviewed = "▎"
		}
	}
	nums := formatLineNums(l.old, l.new, split)
	if l.md != nil {
		if l.cont {
			nums, mark = strings.Repeat(" ", len(nums)), " "
		}
		prefix := numStyle.render(nums) + markStyle.render(mark) + lp.ok.render(reviewed) + lp.base.render(" ")
		return withChips(prefix+l.md.on(cursor, selected), chips, lp.base, w, split)
	}
	prefix := numStyle.render(nums) + markStyle.render(mark) + lp.ok.render(reviewed) + lp.base.render(" ")
	return withChips(prefix+highlight(l.text, l.spans, textStyle, textUnder, spanStyle, spanUnder, r.underlines(a, l)), chips, lp.base, w, split)
}

// withChips ends line with the jump hints that land on it, cutting the
// line's text to make room, and fits it to w cells in base.
func withChips(line, chips string, base ansiStyle, w int, split bool) string {
	if chips != "" {
		room := max(w-lipgloss.Width(chips)-1, 0)
		line = ansi.Truncate(line, room, "…") + base.render(" ") + chips
	}
	lw := lipgloss.Width(line)
	if lw > w {
		tail := "…"
		if split {
			tail = ""
		}
		line = ansi.Truncate(line, w, tail)
		lw = lipgloss.Width(line)
	}
	if pad := w - lw; pad > 0 {
		line += base.render(strings.Repeat(" ", pad))
	}
	return line
}

func formatLineNums(old, newLine int, split bool) string {
	var buf [24]byte
	b := buf[:0]
	if split {
		b = appendLineNum(b, max(old, newLine))
		b = append(b, ' ')
		return string(b)
	}
	b = appendLineNum(b, old)
	b = append(b, ' ')
	b = appendLineNum(b, newLine)
	b = append(b, ' ')
	return string(b)
}

func appendLineNum(dst []byte, n int) []byte {
	if n == 0 {
		return append(dst, ' ', ' ', ' ', ' ')
	}
	var tmp [12]byte
	digits := strconv.AppendInt(tmp[:0], int64(n), 10)
	for i := len(digits); i < 4; i++ {
		dst = append(dst, ' ')
	}
	return append(dst, digits...)
}

// highlight draws text with its changed byte spans in spanStyle, tabs
// expanded.
func highlight(text string, spans []protocol.ByteRange, style, styleUnder, spanStyle, spanUnder ansiStyle, under [][2]int) string {
	if len(spans) == 0 {
		return underline(text, under, style, styleUnder)
	}
	var b strings.Builder
	pos := 0
	part := func(end int, st, stUnder ansiStyle) {
		var in [][2]int
		for _, u := range under {
			if u[1] > pos && u[0] < end {
				in = append(in, [2]int{max(u[0], pos) - pos, min(u[1], end) - pos})
			}
		}
		b.WriteString(underline(text[pos:end], in, st, stUnder))
		pos = end
	}
	for _, sp := range spans {
		start, end := max(sp[0], pos), min(sp[1], len(text))
		if start >= end {
			continue
		}
		part(start, style, styleUnder)
		part(end, spanStyle, spanUnder)
	}
	if pos < len(text) {
		part(len(text), style, styleUnder)
	}
	return b.String()
}

func expand(s string) string {
	return strings.ReplaceAll(s, "\t", strings.Repeat(" ", tabWidth))
}

// sideBySide draws the lines as difftastic lined them up: each of the
// server's rows is one pair, and a side with no line in the row is filled
// with ╱. A run of changed lines pairs by row; unchanged lines and folds
// sit on both sides. Inline boxes (comments, threads, AI findings) render
// under their pair, scrolling further when they would push the cursor off
// screen.
func (r *review) sideBySide(a *App, dl []diffLine, w, h, from, to int, lineFocused bool, chips map[int]string) ([]string, int) {
	s := a.styles
	half := (w - 1) / 2
	doc := r.diffs[r.pv.current().file]
	if doc == nil {
		return nil, 0
	}
	type pair struct {
		left, right *diffLine
		at          int
		// leftAt and rightAt are the sides' indices in dl, or -1 for a side
		// that isn't one of them.
		leftAt, rightAt int
	}
	type entry struct {
		start int
		lines []string
	}
	file := r.pv.current().file
	leftFiller := s.faint.Render(strings.Repeat("╱", max(half, 0)))
	rightW := w - half - 1
	rightFiller := leftFiller
	if pad := rightW - half; pad > 0 {
		rightFiller += s.bodyAnsi.render(strings.Repeat(" ", pad))
	}
	sep := s.border.Render("│")
	if a.drawing != nil {
		blank := s.body.Background(s.p.Border).Render(" ")
		sep, leftFiller, rightFiller = otherHalf, blank, blank
	}

	renderPair := func(p pair) entry {
		cur := p.leftAt == r.pv.cursor || p.rightAt == r.pv.cursor
		sel := r.pv.visual >= 0 && p.at >= from && p.at <= to
		left, right := leftFiller, rightFiller
		// A pair's hints show on its right side, or its left when that is
		// all it has.
		here := chips[p.leftAt] + chips[p.rightAt]
		if p.leftAt == p.rightAt {
			here = chips[p.rightAt]
		}
		if p.left != nil {
			on := ""
			if p.right == nil {
				on = here
			}
			left = r.renderLine(a, file, *p.left, cur, sel, true, half, on)
		}
		if p.right != nil {
			l := *p.right
			l.old = 0
			right = r.renderLine(a, file, l, cur, sel, true, rightW, here)
		}
		var inline []string
		if p.left != nil && p.left.kind == lineDel {
			inline = append(inline, r.inlineBoxes(a, file, *p.left, w, cur, lineFocused)...)
		}
		if p.right != nil {
			inline = append(inline, r.inlineBoxes(a, file, *p.right, w, cur, lineFocused)...)
		}
		halves := []string{left, right}
		for i, at := range []int{p.leftAt, p.rightAt} {
			if at < 0 {
				at = p.at
			}
			a.mark(target{pane: "diff", row: at}, halves[i:i+1])
		}
		a.mark(target{pane: "diff", row: p.at, inline: true}, inline)
		rows := make([]string, 0, 1+len(inline))
		rows = append(rows, halves[0]+sep+halves[1])
		rows = append(rows, inline...)
		return entry{start: p.at, lines: rows}
	}

	entries := make([]entry, 0, h)
	total := 0
	appendPair := func(p pair) {
		e := renderPair(p)
		entries = append(entries, e)
		total += len(e.lines)
		for r.pv.top < r.pv.cursor && len(entries) > 1 && total-len(e.lines) >= h {
			total -= len(entries[0].lines)
			entries = entries[1:]
			r.pv.top = entries[0].start
		}
	}

	for i := min(r.pv.top, len(dl)); i < len(dl); {
		if i > r.pv.cursor && total >= h {
			break
		}
		if dl[i].kind != lineDel && dl[i].kind != lineAdd {
			l := dl[i]
			p := pair{right: &dl[i], at: i, leftAt: -1, rightAt: i}
			if l.kind == lineFold {
				p.left = &dl[i]
			} else if l.old != 0 {
				left := diffLine{kind: lineSame, old: l.old, text: at(doc.oldText, l.old), dim: l.dim}
				p.left = &left
			}
			appendPair(p)
			i++
			continue
		}
		byRow := map[int]*pair{}
		var order []int
		for ; i < len(dl) && (dl[i].kind == lineDel || dl[i].kind == lineAdd); i++ {
			row := doc.rowOf(dl[i])
			p, ok := byRow[row]
			if !ok {
				p = &pair{at: i, leftAt: -1, rightAt: -1}
				byRow[row] = p
				order = append(order, row)
			}
			if dl[i].kind == lineDel {
				p.left, p.leftAt = &dl[i], i
			} else {
				p.right, p.rightAt = &dl[i], i
			}
		}
		slices.Sort(order)
		for _, row := range order {
			if p := byRow[row]; p != nil {
				appendPair(*p)
			}
		}
	}

	out := make([]string, 0, h)
	drawn := 0
	for _, e := range entries {
		if len(out) >= h {
			break
		}
		drawn++
		out = append(out, e.lines...)
	}
	return out[:min(len(out), h)], drawn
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
