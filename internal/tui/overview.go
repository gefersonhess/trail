package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// progressWidth is the overview's progress bar, in cells.
const progressWidth = 24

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

// fileGroups splits the review's files by the rail's groups: changed tests,
// files with hunks no path reaches, and files with hunks no path can reach
// because the build leaves them out.
func (r *review) fileGroups() map[string][]string {
	groups := map[string][]string{}
	if r.opened == nil {
		return groups
	}
	in, unbuilt := r.pathed(), map[string]bool{}
	if r.paths != nil {
		for _, id := range r.paths.NotInBuild {
			for _, h := range r.nodes[id].Hunks {
				unbuilt[h] = true
			}
		}
	}
	for _, f := range r.opened.Files {
		if r.sinceOnly && !newSince(f.Since) {
			continue
		}
		if f.Test {
			groups["tests"] = append(groups["tests"], f.Path)
			continue
		}
		out := func(h string) bool { return !in[h] }
		if !slices.ContainsFunc(f.Hunks, out) {
			continue
		}
		group := "unpathed"
		if slices.ContainsFunc(f.Hunks, func(h string) bool { return out(h) && unbuilt[h] }) {
			group = "unbuilt"
		}
		groups[group] = append(groups[group], f.Path)
	}
	for _, files := range groups {
		sortTree(files)
	}
	return groups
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

func (r *review) hidden() []string {
	if r.opened == nil {
		return nil
	}
	return r.opened.Ignored
}

// resume opens the path last reviewed where it was left, the first path, or
// the first file on no path when no path exists.
func (r *review) resume(a *App) tea.Cmd {
	paths := r.pathList()
	best := -1
	for i, p := range paths {
		if r.sinceOnly && !r.pathSince(p) {
			continue
		}
		if pos, ok := r.state.Positions[p.ID]; ok && pos.Step >= 0 {
			if best < 0 || pos.Step > 0 {
				best = i
			}
		}
	}
	if best < 0 {
		for i, p := range paths {
			if !r.sinceOnly || r.pathSince(p) {
				best = i
				break
			}
		}
	}
	if best >= 0 {
		return r.openPath(a, best, -1)
	}
	groups := r.fileGroups()
	for _, name := range []string{"unpathed", "unbuilt", "tests"} {
		if files := groups[name]; len(files) > 0 {
			return r.openFiles(a, name, files[0])
		}
	}
	return nil
}

func (r *review) markPath(a *App, i int) tea.Cmd {
	paths := r.pathList()
	if i < 0 || i >= len(paths) {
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

// pathProgress counts a path's changes, each once, and how many of them the
// reviewer has seen.
func (r *review) pathProgress(p protocol.Path) (done, all int) {
	for _, id := range slices.Concat(r.changedCalls(p), r.changedTypes(p)) {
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
