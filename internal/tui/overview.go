package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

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
			for j := range p.Rows {
				items = append(items, item{kind: itemRow, path: i, row: j})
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

var overviewKeys = []string{"j", "k", "down", "up", "g", "gg", "G", "enter", "za", "r", "mr", "S", "T", "C", "gm", "ctrl+p", "gc", "gs",
	"1", "2", "3", "4", "5", "6", "7", "8", "9"}

func (r *review) overviewKey(a *App, cmd string) tea.Cmd {
	items := r.items()
	switch cmd {
	case "j", "down":
		r.ov.cursor = min(r.ov.cursor+1, max(len(items)-1, 0))
	case "k", "up":
		r.ov.cursor = max(r.ov.cursor-1, 0)
	case "gg":
		r.ov.cursor = 0
	case "G":
		r.ov.cursor = max(len(items)-1, 0)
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
	best, bestStep := -1, -1
	for i, p := range r.pathList() {
		if pos, ok := r.state.Positions[p.ID]; ok && pos.Step >= 0 {
			if best < 0 || pos.Step > 0 {
				best, bestStep = i, pos.Step
			}
		}
	}
	if best < 0 {
		if len(r.pathList()) == 0 {
			return nil
		}
		best = 0
	}
	return r.openPath(a, best, bestStep)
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
	var lines []string
	add := func(l ...string) { lines = append(lines, l...) }
	add("", s.title.Render("  "+r.title()))
	var meta []string
	if r.pull != nil {
		meta = []string{r.pull.Author, r.pull.BaseRef + ".." + r.pull.HeadRef}
	}
	if o := r.opened; o != nil {
		meta = append(meta, count(len(o.Files), "file"), short(o.Commits.Head))
	}
	add(s.muted.Render("  " + strings.Join(meta, " · ")))
	if r.pull != nil && strings.TrimSpace(r.pull.Body) != "" {
		first, _, _ := strings.Cut(strings.TrimSpace(r.pull.Body), "\n")
		add(s.muted.Render("  " + clip(first, a.width-4)))
	}
	if r.opened == nil {
		if r.err != nil {
			add("", s.danger.Render("  "+errorText(r.err)))
		} else {
			add("", s.muted.Render("  opening"))
		}
		return lines
	}
	seen, total := r.seenCount()
	add("", "  "+r.bar(a, seen, total)+s.muted.Render(fmt.Sprintf("  %d of %s seen", seen, count(total, "hunk"))))
	if attention := r.attention(); len(attention) > 0 {
		add("", s.title.Render("  needs your attention"))
		for _, l := range attention {
			add(s.warn.Render("  " + l))
		}
	}
	add("", s.title.Render("  paths")+s.muted.Render("  "+a.pathsLine()))
	if r.sinceOnly {
		add(s.accentBold.Render("  only what changed since "+short(r.state.ReviewedHead)) + s.muted.Render(" · gs shows everything"))
	}
	header := len(lines)
	items := r.items()
	for i, it := range items {
		add(r.itemLine(a, it, i == r.ov.cursor))
	}
	return scrollTo(lines, header+r.ov.cursor, height)
}

func (r *review) itemLine(a *App, it item, current bool) string {
	s := a.styles
	style := s.body
	if current {
		style = s.cursor
	}
	switch it.kind {
	case itemPath:
		p := r.pathList()[it.path]
		done, all := 0, 0
		for _, row := range p.Rows {
			n := r.nodes[row.Node]
			if n.Status == protocol.NodeContext {
				continue
			}
			all++
			if r.seen(n) {
				done++
			}
		}
		fold := "▸"
		if r.ov.unfolded[p.ID] {
			fold = "▾"
		}
		label := fmt.Sprintf("  %s %d  %s", fold, it.path+1, r.pathName(p))
		info := fmt.Sprintf("  %d/%d reviewed", done, all)
		if n := len(p.Untested); n > 0 {
			info += fmt.Sprintf(" · %s no test reaches", count(n, "change"))
		}
		if !r.sinceOnly && r.pathSince(p) {
			info += " · changed since your review"
		}
		return a.fill(style.Render(clip(label, a.width-30))+s.muted.Render(info), style)
	case itemRow:
		p := r.pathList()[it.path]
		row := p.Rows[it.row]
		n := r.nodes[row.Node]
		mark := "○"
		if r.seen(n) {
			mark = "●"
		}
		if n.Status == protocol.NodeContext {
			mark = "·"
		}
		text := fmt.Sprintf("      %s%s %s %s", strings.Repeat("  ", row.Depth), mark, n.Short, statusMark(n.Status))
		if newSince(n.Since) {
			text += "  since your review"
		}
		return a.fill(style.Render(clip(text, a.width)), style)
	case itemFiles:
		names := map[string]string{"tests": "changed tests", "unpathed": "hunks in no path", "hidden": "hidden files"}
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
		return a.fill(style.Render(fmt.Sprintf("  %s %s", fold, names[it.group]))+s.muted.Render("  "+count(n, "file")), style)
	case itemFile:
		return a.fill(style.Render("      "+clip(it.file, a.width-8)), style)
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

// pathName names a path by its entry points and its changes.
func (r *review) pathName(p protocol.Path) string {
	var names []string
	for _, e := range p.Entries {
		names = append(names, r.short(e))
	}
	if len(names) == 0 && len(p.Rows) > 0 {
		names = append(names, r.short(p.Rows[0].Node))
	}
	changes := ""
	if len(p.Changes) > 0 {
		changes = " · " + count(len(p.Changes), "change")
	}
	return strings.Join(names, ", ") + changes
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

// scrollTo keeps line at in view within height lines.
func scrollTo(lines []string, at, height int) []string {
	if len(lines) <= height || height <= 0 {
		return lines
	}
	top := max(0, min(at-height/2, len(lines)-height))
	return lines[top : top+height]
}
