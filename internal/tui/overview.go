package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// progressWidth is the overview's progress bar, in cells.
const progressWidth = 24

func (r *review) hidden() []string {
	if r.Opened == nil {
		return nil
	}
	return r.Opened.Ignored
}

// resume opens the path last reviewed where it was left, the first path, or
// the first file on no path when no path exists.
func (r *review) resume(a *App) tea.Cmd {
	paths := r.PathList()
	best := -1
	for i, p := range paths {
		if r.SinceOnly && !r.PathSince(p) {
			continue
		}
		if pos, ok := r.State.Positions[p.ID]; ok && pos.Step >= 0 {
			if best < 0 || pos.Step > 0 {
				best = i
			}
		}
	}
	if best < 0 {
		for i, p := range paths {
			if !r.SinceOnly || r.PathSince(p) {
				best = i
				break
			}
		}
	}
	if best >= 0 {
		return r.openPath(a, best, -1)
	}
	groups := r.FileGroups()
	for _, name := range []string{"unpathed", "unbuilt", "tests"} {
		if files := groups[reviewing.Group(name)]; len(files) > 0 {
			return r.openFiles(a, name, files[0])
		}
	}
	return nil
}

func (r *review) markPath(a *App, i int) tea.Cmd {
	paths := r.PathList()
	if i < 0 || i >= len(paths) {
		return nil
	}
	var hunks []string
	all := true
	for _, row := range paths[i].Rows {
		n := r.Nodes[row.Node]
		if n.Status == protocol.NodeContext {
			continue
		}
		hunks = append(hunks, n.Hunks...)
		all = all && r.Seen(n)
	}
	if r.MarkHunks(hunks, !all) {
		return a.save()
	}
	return nil
}

func (r *review) attention() []string {
	var out []string
	if r.Pull != nil {
		open := 0
		for _, t := range r.Pull.Threads {
			if !t.Resolved {
				open++
			}
		}
		if open > 0 {
			out = append(out, count(open, "unresolved thread"))
		}
	}
	blocking := 0
	for _, c := range r.State.Comments {
		if c.Kind == store.KindBlocking && !c.Sent {
			blocking++
		}
	}
	if blocking > 0 {
		out = append(out, count(blocking, "blocking comment")+" of yours, not sent yet")
	}
	untested := map[string]bool{}
	for _, p := range r.PathList() {
		for _, u := range p.Untested {
			untested[u] = true
		}
	}
	if len(untested) > 0 {
		names := make([]string, 0, len(untested))
		for id := range untested {
			names = append(names, r.Short(id))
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
