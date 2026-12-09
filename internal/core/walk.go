package core

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type EdgeSource int

const (
	EdgeSourceUnknown EdgeSource = iota
	EdgeLSP
	EdgeNameMatch
)

func (s EdgeSource) String() string {
	switch s {
	case EdgeSourceUnknown:
		return "unknown"
	case EdgeLSP:
		return "lsp"
	case EdgeNameMatch:
		return "name_match"
	}
	return "unknown"
}

// Call is one call into a function. At is the line of the call inside the
// caller, which orders a function's children the way its body calls them.
// Via is the interface or trait method the call goes through, when known.
type Call struct {
	Caller Node
	At     Line
	Source EdgeSource
	Via    NodeID
}

// CallFinder finds the calls into a function. The language server finds them
// precisely; name matching finds them when it can't.
type CallFinder interface {
	Callers(ctx context.Context, fn Node) ([]Call, error)
}

// Row is one line of a path's tree: a node at a depth below the entry point.
// A join is a node an earlier tree of the path already showed, so its calls
// aren't repeated.
type Row struct {
	Node  NodeID
	Depth int
	Join  bool
}

type Edge struct {
	From   NodeID
	To     NodeID
	Source EdgeSource
	Via    NodeID
	// Lines are where From calls To, in From's file, in order.
	Lines []Line
}

// Path is the call trees from one or more entry points down to every change
// they reach. Entry points that reach the same changes share a path; its rows
// are a tree for each, in order, the later ones ending in joins.
type Path struct {
	Entries   []NodeID
	Changes   []NodeID
	Rows      []Row
	Edges     []Edge
	Truncated bool
}

type Impact struct {
	Paths []Path
	// Context are the unchanged nodes the paths name, entry points included,
	// in the order they first appear.
	Context []Node
}

// Limits bound a walk so one change to a hub function can't make it ask for
// the callers of most of a repository, or lay out a tree no one can read.
type Limits struct {
	MaxNodes int
	MaxRows  int
}

const (
	// defaultMaxNodes is how many functions a walk visits: enough for a deep
	// call chain from several handlers, small enough to finish in a minute
	// at a language server's usual few milliseconds per question.
	defaultMaxNodes = 2000
	// defaultMaxRows is how many rows one path's tree may have, well past
	// what a reviewer reads before narrowing the review.
	defaultMaxRows = 1000
)

type WalkOptions struct {
	Limits Limits
	// IsTest reports whether a file holds tests. Calls from tests are left
	// out, so a function only tests call is an entry point. Nil means no
	// file is a test.
	IsTest func(path string) bool
	// Progress, when set, hears how many functions have had their callers
	// found, out of how many the walk has found so far.
	Progress func(done, found int)
}

// Walk finds the paths from entry points to the changed nodes. It walks
// callers up from each change until it reaches functions nothing calls, the
// entry points, then lays out each entry point's tree down to the changes it
// reaches, children in the order their caller calls them. A change no entry
// point reaches, inside a cycle of calls, is its own entry point. Deleted
// nodes aren't walked: nothing in the head can call them.
func Walk(ctx context.Context, changed []Node, finder CallFinder, opts WalkOptions) (Impact, error) {
	w := newWalker(changed, opts)
	if err := w.climb(ctx, finder); err != nil {
		return Impact{}, fmt.Errorf("walking callers: %w", err)
	}
	return w.layOut(), nil
}

// child is a function a caller calls. Its lines, never empty, are where the
// caller calls it, in order; the first orders a caller's children.
type child struct {
	id     NodeID
	lines  []Line
	source EdgeSource
	via    NodeID
}

type walker struct {
	opts      WalkOptions
	nodes     map[NodeID]Node
	changed   map[NodeID]bool
	queue     []NodeID
	hasCaller map[NodeID]bool
	children  map[NodeID][]child
	cut       bool
}

func newWalker(changed []Node, opts WalkOptions) *walker {
	if opts.Limits.MaxNodes <= 0 {
		opts.Limits.MaxNodes = defaultMaxNodes
	}
	if opts.Limits.MaxRows <= 0 {
		opts.Limits.MaxRows = defaultMaxRows
	}
	w := &walker{
		opts:      opts,
		nodes:     map[NodeID]Node{},
		changed:   map[NodeID]bool{},
		hasCaller: map[NodeID]bool{},
		children:  map[NodeID][]child{},
	}
	for _, n := range changed {
		if n.Status == NodeDeleted || w.changed[n.ID] {
			continue
		}
		w.changed[n.ID] = true
		w.nodes[n.ID] = n
		w.queue = append(w.queue, n.ID)
	}
	return w
}

func (w *walker) climb(ctx context.Context, finder CallFinder) error {
	for i := 0; i < len(w.queue); i++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("walk stopped: %w", err)
		}
		callee := w.queue[i]
		calls, err := finder.Callers(ctx, w.nodes[callee])
		if err != nil {
			return fmt.Errorf("finding callers: %w", err)
		}
		for _, call := range calls {
			w.addCall(callee, call)
		}
		if w.opts.Progress != nil {
			w.opts.Progress(i+1, len(w.queue))
		}
	}
	return nil
}

func (w *walker) addCall(callee NodeID, call Call) {
	caller := call.Caller.ID
	if caller == callee || (w.opts.IsTest != nil && w.opts.IsTest(call.Caller.Path)) {
		return
	}
	if _, known := w.nodes[caller]; !known {
		if len(w.nodes) >= w.opts.Limits.MaxNodes {
			w.cut = true
			return
		}
		node := call.Caller
		node.Status = NodeContext
		w.nodes[caller] = node
		w.queue = append(w.queue, caller)
	}
	w.hasCaller[callee] = true
	for i, existing := range w.children[caller] {
		if existing.id == callee {
			c := &w.children[caller][i]
			if !slices.Contains(c.lines, call.At) {
				c.lines = append(c.lines, call.At)
				slices.Sort(c.lines)
			}
			return
		}
	}
	w.children[caller] = append(w.children[caller], child{id: callee, lines: []Line{call.At}, source: call.Source, via: call.Via})
}

func (w *walker) layOut() Impact {
	for caller := range w.children {
		slices.SortStableFunc(w.children[caller], func(a, b child) int {
			return cmp.Or(cmp.Compare(a.lines[0], b.lines[0]), strings.Compare(string(a.id), string(b.id)))
		})
	}

	var paths []Path
	byChanges := map[string]int{}
	covered := map[NodeID]bool{}
	add := func(entry NodeID, t Path) {
		if len(t.Changes) == 0 {
			return
		}
		for _, id := range t.Changes {
			covered[id] = true
		}
		key := changeKey(t.Changes)
		if i, ok := byChanges[key]; ok {
			paths[i].Entries = append(paths[i].Entries, entry)
			paths[i].Truncated = paths[i].Truncated || t.Truncated
			return
		}
		byChanges[key] = len(paths)
		t.Entries = []NodeID{entry}
		paths = append(paths, t)
	}
	for _, entry := range w.entries() {
		add(entry, w.trees([]NodeID{entry}))
	}
	// The row limit can cut every tree before it reaches a change. Such a
	// change starts a path of its own, marked truncated, so no change is
	// ever missing from the paths.
	var hidden []NodeID
	for id := range w.changed {
		if !covered[id] {
			hidden = append(hidden, id)
		}
	}
	slices.SortFunc(hidden, w.byPosition)
	for _, id := range hidden {
		if covered[id] {
			continue
		}
		t := w.trees([]NodeID{id})
		t.Truncated = true
		add(id, t)
	}
	for i, p := range paths {
		laid := w.trees(p.Entries)
		laid.Entries = p.Entries
		laid.Truncated = laid.Truncated || p.Truncated || w.cut
		paths[i] = laid
	}
	slices.SortStableFunc(paths, func(a, b Path) int {
		return cmp.Compare(len(b.Changes), len(a.Changes))
	})

	return Impact{Paths: paths, Context: w.context(paths)}
}

// entries are the walked functions nothing calls, in file and line order,
// then each change no entry point reaches.
func (w *walker) entries() []NodeID {
	var entries []NodeID
	for id := range w.nodes {
		if !w.hasCaller[id] {
			entries = append(entries, id)
		}
	}
	slices.SortFunc(entries, w.byPosition)

	reached := map[NodeID]bool{}
	for _, entry := range entries {
		w.reach(entry, reached)
	}
	var orphans []NodeID
	for id := range w.changed {
		if !reached[id] {
			orphans = append(orphans, id)
		}
	}
	slices.SortFunc(orphans, w.byPosition)
	for _, id := range orphans {
		if !reached[id] {
			entries = append(entries, id)
			w.reach(id, reached)
		}
	}
	return entries
}

func (w *walker) reach(id NodeID, reached map[NodeID]bool) {
	if reached[id] {
		return
	}
	reached[id] = true
	for _, c := range w.children[id] {
		w.reach(c.id, reached)
	}
}

func (w *walker) byPosition(a, b NodeID) int {
	na, nb := w.nodes[a], w.nodes[b]
	return cmp.Or(
		strings.Compare(na.Path, nb.Path),
		cmp.Compare(na.Start, nb.Start),
		strings.Compare(string(a), string(b)),
	)
}

// trees lays out a path: one tree per entry point, each going depth first
// through the calls. A function reached from several callers appears under
// each; a call back into a function already on the way down is left out, so
// cycles end. A later tree stops at a function an earlier one showed: its row
// is a join, with nothing under it.
func (w *walker) trees(entries []NodeID) Path {
	var p Path
	seenChange := map[NodeID]bool{}
	seenEdge := map[[2]NodeID]bool{}
	shown := map[NodeID]bool{}
	var earlier map[NodeID]bool
	onWay := map[NodeID]bool{}
	var visit func(id NodeID, depth int)
	visit = func(id NodeID, depth int) {
		if len(p.Rows) >= w.opts.Limits.MaxRows {
			p.Truncated = true
			return
		}
		join := depth > 0 && earlier[id]
		p.Rows = append(p.Rows, Row{Node: id, Depth: depth, Join: join})
		shown[id] = true
		if w.changed[id] && !seenChange[id] {
			seenChange[id] = true
			p.Changes = append(p.Changes, id)
		}
		if join {
			return
		}
		onWay[id] = true
		for _, c := range w.children[id] {
			if onWay[c.id] {
				continue
			}
			if edge := [2]NodeID{id, c.id}; !seenEdge[edge] {
				seenEdge[edge] = true
				p.Edges = append(p.Edges, Edge{From: id, To: c.id, Source: c.source, Via: c.via, Lines: slices.Clone(c.lines)})
			}
			visit(c.id, depth+1)
		}
		delete(onWay, id)
	}
	for _, entry := range entries {
		earlier = maps.Clone(shown)
		visit(entry, 0)
	}
	return p
}

func (w *walker) context(paths []Path) []Node {
	var nodes []Node
	seen := map[NodeID]bool{}
	add := func(id NodeID) {
		if seen[id] || w.changed[id] {
			return
		}
		seen[id] = true
		nodes = append(nodes, w.nodes[id])
	}
	for _, p := range paths {
		for _, id := range p.Entries {
			add(id)
		}
		for _, r := range p.Rows {
			add(r.Node)
		}
	}
	return nodes
}

func changeKey(changes []NodeID) string {
	sorted := slices.Clone(changes)
	slices.Sort(sorted)
	parts := make([]string, len(sorted))
	for i, id := range sorted {
		parts[i] = string(id)
	}
	return strings.Join(parts, "\x00")
}
