package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// progressWidth is the overview's progress bar, in cells.
const progressWidth = 30

type overview struct {
	cursor   int
	unfolded map[string]bool
}

type itemKind int

const (
	itemUnset itemKind = iota
	itemPath
	itemRow
	itemFiles
	itemFile
)

// item is one line the overview's cursor can rest on.
type item struct {
	kind itemKind
	path int
	row  int
	// group names a folded list of files: tests, unpathed or hidden.
	group string
	file  string
}

func (r *review) pathList() []protocol.Path {
	if r.paths == nil {
		return []protocol.Path{}
	}
	return r.paths.Paths
}

// pathed is every hunk that some path reaches.
func (r *review) pathed() map[string]bool {
	in := map[string]bool{}
	for _, p := range r.pathList() {
		for _, row := range p.Rows {
			for _, h := range r.nodes[row.Node].Hunks {
				in[h] = true
			}
		}
	}
	return in
}

// fileGroups splits the review's files: changed tests, and files with hunks
// no path reaches.
func (r *review) fileGroups() (tests, unpathed []string) {
	if r.opened == nil {
		return nil, nil
	}
	in := r.pathed()
	for _, f := range r.opened.Files {
		if r.sinceOnly && !newSince(f.Since) {
			continue
		}
		if f.Test {
			tests = append(tests, f.Path)
			continue
		}
		for _, h := range f.Hunks {
			if !in[h] {
				unpathed = append(unpathed, f.Path)
				break
			}
		}
	}
	return tests, unpathed
}

// pathSince reports whether a path reaches something that changed since the
// previous review.
func (r *review) pathSince(p protocol.Path) bool {
	for _, row := range p.Rows {
		if newSince(r.nodes[row.Node].Since) {
			return true
		}
	}
	return false
}

func (r *review) items() []item {
	var items []item
	for i, p := range r.pathList() {
		if r.sinceOnly && !r.pathSince(p) {
			continue
		}
		items = append(items, item{kind: itemPath, path: i})
		if r.ov.unfolded[p.ID] {
			for _, c := range r.callRows(p) {
				items = append(items, item{kind: itemRow, path: i, row: c.at})
			}
		}
	}
	tests, unpathed := r.fileGroups()
	groups := []struct {
		name  string
		files []string
	}{{"tests", tests}, {"unpathed", unpathed}, {"hidden", r.hidden()}}
	for _, g := range groups {
		if len(g.files) == 0 {
			continue
		}
		items = append(items, item{kind: itemFiles, group: g.name})
		if r.ov.unfolded[g.name] {
			for _, f := range g.files {
				items = append(items, item{kind: itemFile, group: g.name, file: f})
			}
		}
	}
	return items
}

func (r *review) hidden() []string {
	if r.opened == nil {
		return nil
	}
	return r.opened.Ignored
}

var overviewKeys = []string{"j", "k", "down", "up", "gg", "G", "enter", "za", "r", "mr", "S", "T", "C", "gm", "ctrl+p", "gc", "gs",
	"1", "2", "3", "4", "5", "6", "7", "8", "9"}

// boxOf is the overview box an item sits in.
func boxOf(it item) string {
	switch {
	case it.kind == itemPath || it.kind == itemRow:
		return "paths"
	case it.group == "tests":
		return "changed tests"
	}
	return "changes on no path"
}

// overviewPanes are the overview's boxes that have something in them, the
// paths first.
func (r *review) overviewPanes() []pane {
	panes := []pane{{name: "paths", row: 1, col: 0, keys: [][2]string{{"⏎", "open"}, {"za", "unfold"}, {"mr", "mark reviewed"}, {"gs", "only since"}}}}
	if len(r.openFindings()) > 0 {
		panes = append(panes, pane{name: "ai", row: 0, col: 0, keys: [][2]string{{"⏎", "the findings on the card"}}})
	}
	has := map[string]bool{}
	for _, it := range r.items() {
		has[boxOf(it)] = true
	}
	if has["changed tests"] {
		panes = append(panes, pane{name: "changed tests", row: 2, col: 0, keys: [][2]string{{"⏎", "open"}, {"za", "unfold"}}})
	}
	if has["changes on no path"] {
		panes = append(panes, pane{name: "changes on no path", row: 2, col: 1, keys: [][2]string{{"⏎", "open"}, {"za", "unfold"}}})
	}
	return panes
}

// within moves the overview's cursor by step among the items of the
// focused box, or to its first or last item with step 0 and edge.
func (r *review) within(items []item, focus string, step int, last bool) {
	var at []int
	for i, it := range items {
		if boxOf(it) == focus {
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return
	}
	pos := slices.Index(at, r.ov.cursor)
	switch {
	case step == 0 && last:
		pos = len(at) - 1
	case step == 0, pos < 0:
		pos = 0
	default:
		pos = min(max(pos+step, 0), len(at)-1)
	}
	r.ov.cursor = at[pos]
}

func (r *review) overviewKey(a *App, cmd string) tea.Cmd {
	items := r.items()
	focus, _ := a.focusOf("overview", r.overviewPanes())
	if len(items) > 0 && (r.ov.cursor >= len(items) || boxOf(items[r.ov.cursor]) != focus.name) {
		r.within(items, focus.name, 0, false)
	}
	switch focus.name {
	case "ai":
		if cmd == "enter" {
			r.view = viewResume
			a.setFocus("card", cardPanes, "ai")
			return nil
		}
	}
	switch cmd {
	case "j", "down":
		r.within(items, focus.name, 1, false)
	case "k", "up":
		r.within(items, focus.name, -1, false)
	case "gg":
		r.within(items, focus.name, 0, false)
	case "G":
		r.within(items, focus.name, 0, true)
	case "za":
		if r.ov.cursor < len(items) {
			it := items[r.ov.cursor]
			key := it.group
			if it.kind == itemPath || it.kind == itemRow {
				key = r.pathList()[it.path].ID
			}
			if r.ov.unfolded == nil {
				r.ov.unfolded = map[string]bool{}
			}
			r.ov.unfolded[key] = !r.ov.unfolded[key]
			if it.kind == itemRow || it.kind == itemFile {
				r.ov.cursor = r.ov.findHeader(r.items(), it)
			}
		}
	case "enter":
		if r.ov.cursor < len(items) {
			return r.openItem(a, items[r.ov.cursor])
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		n, _ := strconv.Atoi(cmd)
		if n <= len(r.pathList()) {
			return r.openPath(a, n-1, -1)
		}
	case "r":
		return r.resume(a)
	case "mr":
		if r.ov.cursor < len(items) && (items[r.ov.cursor].kind == itemPath || items[r.ov.cursor].kind == itemRow) {
			return r.markPath(a, items[r.ov.cursor].path)
		}
	case "S":
		r.view = viewSend
	case "T":
		r.view = viewThreads
		return r.showThreads(a)
	case "C":
		r.view = viewCommits
		return a.loadCommits()
	case "gm":
		r.view = viewMap
	case "ctrl+p":
		r.openFinder()
	case "gc":
		r.view = viewResume
	case "gs":
		r.sinceOnly = !r.sinceOnly && r.hasSince()
		r.ov.cursor = 0
	}
	return nil
}

func (o *overview) findHeader(items []item, it item) int {
	for i, x := range items {
		if (it.kind == itemRow && x.kind == itemPath && x.path == it.path) ||
			(it.kind == itemFile && x.kind == itemFiles && x.group == it.group) {
			return i
		}
	}
	return 0
}

func (r *review) openItem(a *App, it item) tea.Cmd {
	switch it.kind {
	case itemPath:
		return r.openPath(a, it.path, -1)
	case itemRow:
		return r.openPath(a, it.path, it.row)
	case itemFiles:
		if r.ov.unfolded == nil {
			r.ov.unfolded = map[string]bool{}
		}
		r.ov.unfolded[it.group] = !r.ov.unfolded[it.group]
	case itemFile:
		return r.openFiles(a, it.group, it.file)
	case itemUnset:
	}
	return nil
}

// resume opens the path last reviewed where it was left, or the first path.
func (r *review) resume(a *App) tea.Cmd {
	best := -1
	for i, p := range r.pathList() {
		if pos, ok := r.state.Positions[p.ID]; ok && pos.Step >= 0 {
			if best < 0 || pos.Step > 0 {
				best = i
			}
		}
	}
	if best < 0 {
		if len(r.pathList()) == 0 {
			return nil
		}
		best = 0
	}
	return r.openPath(a, best, -1)
}

func (r *review) markPath(a *App, i int) tea.Cmd {
	paths := r.pathList()
	if i >= len(paths) {
		return nil
	}
	var hunks []string
	all := true
	for _, row := range paths[i].Rows {
		n := r.nodes[row.Node]
		if n.Status == protocol.NodeContext {
			continue
		}
		hunks = append(hunks, n.Hunks...)
		all = all && r.seen(n)
	}
	if r.markHunks(hunks, !all) {
		return a.save()
	}
	return nil
}

func (r *review) overviewLines(a *App, height int) []string {
	s := a.styles
	w := a.width
	lines := []string{"", s.title.Render("  "+r.title()) + s.muted.Render("   "+strings.Join(r.meta(), " · "))}
	if r.pull != nil && strings.TrimSpace(r.pull.Body) != "" {
		first, _, _ := strings.Cut(strings.TrimSpace(r.pull.Body), "\n")
		lines = append(lines, s.muted.Render("  "+clip(first, min(w-4, proseMax))))
	}
	if r.opened == nil {
		if r.err != nil {
			return append(lines, "", s.danger.Render("  "+errorText(r.err)))
		}
		return append(lines, "", s.muted.Render("  opening"))
	}
	seen, total := r.seenCount()
	lines = append(lines, "  "+r.bar(a, seen, total)+s.muted.Render(fmt.Sprintf("  %d of %s seen", seen, count(total, "hunk"))), "")
	panes := r.overviewPanes()
	st := func(name string) boxState { return a.state("overview", panes, name) }
	keys := func(name string) [][2]string {
		for _, p := range panes {
			if p.name == name {
				return p.keys
			}
		}
		return nil
	}
	var hits []paneHit
	var top [][]string
	findings := r.openFindings()
	if len(findings) > 0 {
		var rows []string
		for _, f := range findings[:min(len(findings), 3)] {
			mark, style := "?", s.warn
			switch f.Severity {
			case store.KindBlocking:
				mark, style = "!", s.danger
			case store.KindNit, store.KindNote:
				mark, style = "·", s.muted
			case store.KindQuestion:
			}
			rows = append(rows, style.Bold(true).Render(mark+" ")+s.body.Render(f.Text))
		}
		aiBox := a.render(box{title: "ai", tag: "suggestions", tone: toneAI, rows: rows, keys: keys("ai")}, w, st("ai"))
		hits = append(hits, paneHit{rect: rect{x: 0, y: len(lines), w: w, h: len(aiBox)}, layout: "overview", pane: "ai"})
		top = append(top, aiBox)
	}
	lines = append(lines, a.besideOrStacked(w, top...)...)
	items := r.items()
	byBox := map[string][]string{}
	cursorAt := map[string]int{}
	for i, it := range items {
		b := boxOf(it)
		if i == r.ov.cursor {
			cursorAt[b] = len(byBox[b])
		}
		byBox[b] = append(byBox[b], r.itemLine(a, it, i == r.ov.cursor && st(b) != boxDimmed, w-4))
	}
	pathRows := []string{s.muted.Render("from entry points to what changed · " + a.pathsLine())}
	if r.sinceOnly {
		pathRows = append(pathRows, s.accentBold.Render("only what changed since "+short(r.state.ReviewedHead))+s.muted.Render(" · gs shows everything"))
	}
	pathRows = append(pathRows, "")
	pathRows = append(pathRows, byBox["paths"]...)
	pathsBox := a.render(box{title: "paths", tone: toneStructure, rows: pathRows, keys: keys("paths")}, w, st("paths"))
	hits = append(hits, paneHit{rect: rect{x: 0, y: len(lines), w: w, h: len(pathsBox)}, layout: "overview", pane: "paths"})
	lines = append(lines, pathsBox...)
	var bottom [][]string
	halves := split(w, 2, 1, 1)
	both := len(byBox["changed tests"]) > 0 && len(byBox["changes on no path"]) > 0 && w >= narrowBelow
	bottomY := len(lines)
	if rows := byBox["changed tests"]; len(rows) > 0 {
		bw := w
		if both {
			bw = halves[0]
		}
		boxLines := a.render(box{title: "changed tests", tone: toneNeutral, rows: rows, keys: keys("changed tests")}, bw, st("changed tests"))
		hits = append(hits, paneHit{rect: rect{x: 0, y: bottomY, w: bw, h: len(boxLines)}, layout: "overview", pane: "changed tests"})
		bottom = append(bottom, boxLines)
		if !both {
			bottomY += len(boxLines)
		}
	}
	if rows := byBox["changes on no path"]; len(rows) > 0 {
		bw, bx := w, 0
		if both {
			bw, bx = halves[1], halves[0]+2
		}
		boxLines := a.render(box{title: "changes on no path", tone: toneNeutral, rows: rows, keys: keys("changes on no path")}, bw, st("changes on no path"))
		hits = append(hits, paneHit{rect: rect{x: bx, y: bottomY, w: bw, h: len(boxLines)}, layout: "overview", pane: "changes on no path"})
		bottom = append(bottom, boxLines)
	}
	lines = append(lines, a.besideOrStacked(w, bottom...)...)
	focus, _ := a.focusOf("overview", panes)
	at := 0
	if focus.name == "paths" {
		at = 8 + cursorAt["paths"]
	}
	off := scrollTop(len(lines), at, height)
	for _, h := range hits {
		y0 := max(h.rect.y-off, 0)
		y1 := min(h.rect.y+h.rect.h-off, height)
		a.addHit(h.rect.x, 1+y0, h.rect.w, y1-y0, h.layout, h.pane)
	}
	return scrollTo(lines, at, height)
}

// itemLine draws one item of the overview w cells wide, inside its box.
func (r *review) itemLine(a *App, it item, current bool, w int) string {
	s := a.styles
	style := s.body
	if current {
		style = s.cursor
	}
	switch it.kind {
	case itemPath:
		p := r.pathList()[it.path]
		done, all := r.pathProgress(p)
		fold := "▸"
		if r.ov.unfolded[p.ID] {
			fold = "▾"
		}
		label := fmt.Sprintf("%s %d  %s", fold, it.path+1, r.pathName(p))
		info := fmt.Sprintf("  %d/%d reviewed", done, all)
		if n := len(p.Untested); n > 0 {
			info += fmt.Sprintf(" · %s no test reaches", count(n, "change"))
		}
		if !r.sinceOnly && r.pathSince(p) {
			info += " · changed since your review"
		}
		info = clip(info, max(w/2, 0))
		return style.Render(cell(label, w-lipgloss.Width(info), false)) + s.muted.Render(info)
	case itemRow:
		p := r.pathList()[it.path]
		var rows []protocol.Row
		at := 0
		for _, c := range r.callRows(p) {
			if c.at == it.row {
				at = len(rows)
			}
			rows = append(rows, c.row)
		}
		if len(rows) == 0 {
			return ""
		}
		return r.drawRow(a, rows, at, addedEdges(p), r.breakingNodes(), "    ", nil, false, current)
	case itemFiles:
		names := map[string]string{"tests": "test files", "unpathed": "files no path reaches", "hidden": "hidden files"}
		var n int
		tests, unpathed := r.fileGroups()
		switch it.group {
		case "tests":
			n = len(tests)
		case "unpathed":
			n = len(unpathed)
		default:
			n = len(r.hidden())
		}
		fold := "▸"
		if r.ov.unfolded[it.group] {
			fold = "▾"
		}
		return style.Render(fmt.Sprintf("%s %s", fold, names[it.group])) + s.muted.Render("  "+count(n, "file"))
	case itemFile:
		return style.Render("    " + clipLeft(it.file, w-4))
	case itemUnset:
	}
	return ""
}

func statusMark(st protocol.NodeStatus) string {
	switch st {
	case protocol.NodeAdded:
		return "+"
	case protocol.NodeDeleted:
		return "−"
	case protocol.NodeChanged:
		return "~"
	case protocol.NodeContext:
	}
	return ""
}

// pathProgress counts a path's changed functions, each once, and how many
// of them the reviewer has seen.
func (r *review) pathProgress(p protocol.Path) (done, all int) {
	for _, id := range r.changedCalls(p) {
		all++
		if r.seen(r.nodes[id]) {
			done++
		}
	}
	return done, all
}

// pathName names a path by its first changed function and how many it
// reaches, or by its first change when it changes no function.
func (r *review) pathName(p protocol.Path) string {
	calls := r.changedCalls(p)
	name := ""
	switch {
	case len(calls) > 0:
		name = r.short(calls[0])
	case len(p.Changes) > 0:
		name = r.short(p.Changes[0])
	case len(p.Entries) > 0:
		name = r.short(p.Entries[0])
	case len(p.Rows) > 0:
		name = r.short(p.Rows[0].Node)
	}
	if len(calls) > 0 {
		return name + " · " + count(len(calls), "change")
	}
	return name
}

func (r *review) short(id string) string {
	if n, ok := r.nodes[id]; ok && n.Short != "" {
		return n.Short
	}
	return id
}

func (r *review) attention() []string {
	var out []string
	if r.pull != nil {
		open := 0
		for _, t := range r.pull.Threads {
			if !t.Resolved {
				open++
			}
		}
		if open > 0 {
			out = append(out, count(open, "unresolved thread"))
		}
	}
	blocking := 0
	for _, c := range r.state.Comments {
		if c.Kind == store.KindBlocking && !c.Sent {
			blocking++
		}
	}
	if blocking > 0 {
		out = append(out, count(blocking, "blocking comment")+" of yours, not sent yet")
	}
	untested := map[string]bool{}
	for _, p := range r.pathList() {
		for _, u := range p.Untested {
			untested[u] = true
		}
	}
	if len(untested) > 0 {
		names := make([]string, 0, len(untested))
		for id := range untested {
			names = append(names, r.short(id))
		}
		slices.Sort(names)
		out = append(out, count(len(names), "change")+" no test reaches: "+strings.Join(names, ", "))
	}
	return out
}

func (r *review) bar(a *App, done, total int) string {
	filled := 0
	if total > 0 {
		filled = done * progressWidth / total
	}
	return a.styles.ok.Render(strings.Repeat("█", filled)) + a.styles.faint.Render(strings.Repeat("░", progressWidth-filled))
}

func scrollTop(n, at, height int) int {
	if n <= height || height <= 0 {
		return 0
	}
	return max(0, min(at-height/2, n-height))
}

// scrollTo keeps line at in view within height lines.
func scrollTo(lines []string, at, height int) []string {
	if len(lines) <= height || height <= 0 {
		return lines
	}
	top := scrollTop(len(lines), at, height)
	return lines[top : top+height]
}
