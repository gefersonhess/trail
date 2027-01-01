package reviewing

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/gefersonhess/trail/internal/protocol"
)

func (r *Review) PathList() []protocol.Path {
	if r.Paths == nil {
		return []protocol.Path{}
	}
	return r.Paths.Paths
}

// pathed is every hunk that some path reaches.
func (r *Review) pathed() map[string]bool {
	in := map[string]bool{}
	for _, p := range r.PathList() {
		for _, row := range p.Rows {
			for _, h := range r.Nodes[row.Node].Hunks {
				in[h] = true
			}
		}
	}
	return in
}

// FileGroups splits the review's files by the rail's groups: changed tests,
// files with hunks no path reaches, and files with hunks no path can reach
// because the build leaves them out.
func (r *Review) FileGroups() map[Group][]string {
	groups := map[Group][]string{}
	if r.Opened == nil {
		return groups
	}
	in, unbuilt := r.pathed(), map[string]bool{}
	if r.Paths != nil {
		for _, id := range r.Paths.NotInBuild {
			for _, h := range r.Nodes[id].Hunks {
				unbuilt[h] = true
			}
		}
	}
	for _, f := range r.Opened.Files {
		if r.SinceOnly && !NewSince(f.Since) {
			continue
		}
		if f.Test {
			groups[GroupTests] = append(groups[GroupTests], f.Path)
			continue
		}
		out := func(h string) bool { return !in[h] }
		if !slices.ContainsFunc(f.Hunks, out) {
			continue
		}
		group := GroupUnpathed
		if slices.ContainsFunc(f.Hunks, func(h string) bool { return out(h) && unbuilt[h] }) {
			group = GroupUnbuilt
		}
		groups[group] = append(groups[group], f.Path)
	}
	for _, files := range groups {
		sortTree(files)
	}
	return groups
}

// PathSince reports whether a path reaches something that changed since the
// previous review.
func (r *Review) PathSince(p protocol.Path) bool {
	for _, row := range p.Rows {
		if NewSince(r.Nodes[row.Node].Since) {
			return true
		}
	}
	return false
}

// PathProgress counts a path's changes, each once, and how many of them the
// reviewer has seen.
func (r *Review) PathProgress(p protocol.Path) (done, all int) {
	for _, id := range slices.Concat(r.ChangedCalls(p), r.ChangedTypes(p)) {
		all++
		if r.Seen(r.Nodes[id]) {
			done++
		}
	}
	return done, all
}

// PathName names a path by its first changed function and how many it
// reaches, or by its first change when it changes no function.
func (r *Review) PathName(p protocol.Path) string {
	calls := r.ChangedCalls(p)
	name := ""
	switch {
	case len(calls) > 0:
		name = r.Short(calls[0])
	case len(p.Changes) > 0:
		name = r.Short(p.Changes[0])
	case len(p.Entries) > 0:
		name = r.Short(p.Entries[0])
	case len(p.Rows) > 0:
		name = r.Short(p.Rows[0].Node)
	}
	if len(calls) > 0 {
		if len(calls) == 1 {
			return name + " · 1 change"
		}
		return fmt.Sprintf("%s · %d changes", name, len(calls))
	}
	return name
}

func (r *Review) Short(id string) string {
	if n, ok := r.Nodes[id]; ok && n.Short != "" {
		return n.Short
	}
	return id
}

func sortTree(files []string) {
	slices.SortFunc(files, treeLess)
}

// treeLess orders paths as a file tree lists them: each folder's
// subfolders before its files, both by name.
func treeLess(a, b string) int {
	da, db := strings.Split(path.Dir(a), "/"), strings.Split(path.Dir(b), "/")
	if path.Dir(a) == "." {
		da = nil
	}
	if path.Dir(b) == "." {
		db = nil
	}
	for i := 0; i < len(da) && i < len(db); i++ {
		if c := strings.Compare(da[i], db[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(da) > len(db):
		return -1
	case len(da) < len(db):
		return 1
	}
	return strings.Compare(path.Base(a), path.Base(b))
}

// NewSince reports whether a node or file changed since the previous review.
func NewSince(s protocol.Since) bool {
	return s == protocol.SinceNew || s == protocol.SinceChanged
}

// Group names the files outside every path, by why they are.
type Group string

// Groups are in the order a review lists them, after its paths.
const (
	GroupTests    Group = "tests"
	GroupUnpathed Group = "unpathed"
	GroupUnbuilt  Group = "unbuilt"
)

// Stop is one change to review: a changed function, type, constant or variable
// where it first shows in a path, or a file no path reaches.
type Stop struct {
	// Path is the index of its path in PathList, or -1 for a file.
	Path int `json:"path"`
	// Row is its row in the path, as CallRow.At.
	Row   int    `json:"row"`
	Node  string `json:"node,omitempty"`
	Group Group  `json:"group,omitempty"`
	File  string `json:"file"`
}

// Stops are the changes in the order they are numbered, across the whole
// review. It doesn't depend on what was seen, so the way back is the way there.
func (r *Review) Stops() []Stop {
	out := []Stop{}
	numbered := map[string]bool{}
	for i, p := range r.PathList() {
		if r.SinceOnly && !r.PathSince(p) {
			continue
		}
		for _, row := range r.CallRows(p) {
			n, ok := r.Nodes[row.Row.Node]
			if !ok || row.Kind != NodeRow || n.Status == protocol.NodeContext || numbered[n.ID] {
				continue
			}
			numbered[n.ID] = true
			out = append(out, Stop{Path: i, Row: row.At, Node: n.ID, File: n.Path})
		}
	}
	files := r.FileGroups()
	for _, g := range []Group{GroupTests, GroupUnpathed, GroupUnbuilt} {
		for _, f := range files[g] {
			out = append(out, Stop{Path: -1, Row: -1, Group: g, File: f})
		}
	}
	return out
}

// Beside is the stop after here (dir 1) or before it (dir -1), or -1 when
// there is none. Between stops, such as at a caller that didn't change, it goes
// by where the tree shows here.
func (r *Review) Beside(stops []Stop, here Stop, dir int) int {
	in := func(i int) int {
		if i < 0 || i >= len(stops) {
			return -1
		}
		return i
	}
	if at := slices.IndexFunc(stops, func(s Stop) bool {
		return s.Node == here.Node && (here.Node != "" || s.File == here.File)
	}); at >= 0 {
		return in(at + dir)
	}
	paths := r.PathList()
	if here.Path < 0 || here.Path >= len(paths) {
		return in(min(dir, 0))
	}
	rows := r.CallRows(paths[here.Path])
	place := func(row int) int { return slices.IndexFunc(rows, func(c CallRow) bool { return c.At == row }) }
	below := slices.IndexFunc(stops, func(s Stop) bool {
		return s.Path < 0 || s.Path > here.Path || s.Path == here.Path && place(s.Row) >= place(here.Row)
	})
	if below < 0 {
		below = len(stops)
	}
	return in(below + min(dir, 0))
}

// StopSeen reports whether everything at a stop has been seen.
func (r *Review) StopSeen(s Stop) bool {
	if s.Node != "" {
		return r.Seen(r.Nodes[s.Node])
	}
	return !slices.ContainsFunc(r.Files[s.File].Hunks, func(h string) bool { return !r.State.Seen[h] })
}

// Site is a place that calls or uses a function.
type Site struct {
	// Path is the index of the path it is in, and Node the caller.
	Path  int    `json:"path"`
	Node  string `json:"node"`
	Lines []int  `json:"lines"`
}

// Callers are who calls or uses a node, each once, in the order their paths
// show them.
func (r *Review) Callers(id string) []Site {
	var out []Site
	seen := map[string]bool{}
	for i, p := range r.PathList() {
		at := map[string]int{}
		for k, row := range p.Rows {
			if _, ok := at[row.Node]; !ok {
				at[row.Node] = k
			}
		}
		var here []Site
		for _, e := range p.Edges {
			if e.To == id && e.From != id && len(e.Lines) > 0 && !seen[e.From] {
				seen[e.From] = true
				here = append(here, Site{Path: i, Node: e.From, Lines: e.Lines})
			}
		}
		slices.SortStableFunc(here, func(a, b Site) int { return at[a.Node] - at[b.Node] })
		out = append(out, here...)
	}
	return out
}
