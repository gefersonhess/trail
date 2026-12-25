package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// EdgeKind is how a caller depends on what it reaches: it calls a function
// or method, or it uses a type, constant or variable.
type EdgeKind int

const (
	EdgeKindUnknown EdgeKind = iota
	EdgeCall
	EdgeUse
)

func (k EdgeKind) String() string {
	switch k {
	case EdgeKindUnknown:
		return "unknown"
	case EdgeCall:
		return "call"
	case EdgeUse:
		return "use"
	}
	return "unknown"
}

// Call is one call into a function, or one use of a type or value. At is its
// line inside the caller, which orders a function's children the way its
// body reaches them. A call through an interface is a call into each
// method the language server says it can reach.
type Call struct {
	Caller Node
	At     Line
	Kind   EdgeKind
}

// ErrNotInBuild is a CallFinder's answer for a node the build it reads
// leaves out, whose callers it can't know.
var ErrNotInBuild = errors.New("not in this build")

// CallFinder finds what reaches a node: the calls into a function, or the
// functions that use a type or value.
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
	From NodeID
	To   NodeID
	Kind EdgeKind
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
	// Tests are the tests that call a node in Rows, in row order.
	Tests []TestCall
	// Untested are the Changes no test reaches, directly or through the
	// functions above them.
	Untested []NodeID
}

// TestCall is a test calling a node, on the lines where it calls it. A test
// is any node its language marked Test.
type TestCall struct {
	Test  NodeID
	Calls NodeID
	Lines []Line
}

type Impact struct {
	Paths []Path
	// Context are the unchanged nodes the paths name, entry points included,
	// in the order they first appear.
	Context []Node
	// NotInBuild are the changed nodes no path has because the build leaves
	// them out.
	NotInBuild []NodeID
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
	// Progress, when set, hears how many functions have had their callers
	// found, out of how many the walk has found so far.
	Progress func(done, found int)
}

// Walk finds the paths from entry points to the changed nodes. It walks
// callers up from each change until it reaches functions nothing calls, the
// entry points, then lays out each entry point's tree down to the changes it
// reaches, children in the order their caller calls them. A change no entry
// point reaches, inside a cycle of calls, is its own entry point. Deleted
// nodes aren't walked: nothing in the head can call them. Changed tests
// aren't walked either: they are reviewed as tests, and still count as
// reaching what they call.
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
	id    NodeID
	lines []Line
	kind  EdgeKind
}

type walker struct {
	opts      WalkOptions
	nodes     map[NodeID]Node
	changed   map[NodeID]bool
	queue     []NodeID
	hasCaller map[NodeID]bool
	children  map[NodeID][]child
	cut       bool
	excluded  []NodeID
	// tests are the test functions that call walked nodes, and testCalls
	// their calls, by the node called.
	tests     map[NodeID]Node
	testCalls map[NodeID][]TestCall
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
		tests:     map[NodeID]Node{},
		testCalls: map[NodeID][]TestCall{},
	}
	for _, n := range changed {
		if n.Status == NodeDeleted || n.Test || w.changed[n.ID] {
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
		if errors.Is(err, ErrNotInBuild) {
			w.exclude(callee)
			calls, err = nil, nil
		}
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

// exclude takes a change the build leaves out off the walk. One already
// found calling something stays: some build has it.
func (w *walker) exclude(id NodeID) {
	if !w.changed[id] || len(w.children[id]) > 0 {
		return
	}
	delete(w.changed, id)
	delete(w.nodes, id)
	w.excluded = append(w.excluded, id)
}

func (w *walker) addCall(callee NodeID, call Call) {
	caller := call.Caller.ID
	if caller == callee {
		return
	}
	if call.Caller.Test {
		w.addTestCall(callee, call)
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
	w.children[caller] = append(w.children[caller], child{id: callee, lines: []Line{call.At}, kind: call.Kind})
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

	w.addTests(paths)
	return Impact{Paths: paths, Context: w.context(paths), NotInBuild: w.excluded}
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
				p.Edges = append(p.Edges, Edge{From: id, To: c.id, Kind: c.kind, Lines: slices.Clone(c.lines)})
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

func (w *walker) addTestCall(callee NodeID, call Call) {
	test := call.Caller
	test.Status = NodeContext
	w.tests[test.ID] = test
	calls := w.testCalls[callee]
	for i := range calls {
		if calls[i].Test == test.ID {
			if !slices.Contains(calls[i].Lines, call.At) {
				calls[i].Lines = append(calls[i].Lines, call.At)
				slices.Sort(calls[i].Lines)
			}
			return
		}
	}
	w.testCalls[callee] = append(calls, TestCall{Test: test.ID, Calls: callee, Lines: []Line{call.At}})
}

// addTests fills in each path's Tests and Untested. A test reaches every
// change below the node it calls, so one walk down from all the nodes tests
// call finds every change a test reaches.
func (w *walker) addTests(paths []Path) {
	reached := map[NodeID]bool{}
	var down func(id NodeID)
	down = func(id NodeID) {
		if reached[id] {
			return
		}
		reached[id] = true
		for _, c := range w.children[id] {
			down(c.id)
		}
	}
	for id := range w.testCalls {
		down(id)
	}
	for i := range paths {
		p := &paths[i]
		p.Tests, p.Untested = []TestCall{}, []NodeID{}
		listed := map[NodeID]bool{}
		for _, r := range p.Rows {
			if listed[r.Node] {
				continue
			}
			listed[r.Node] = true
			calls := slices.Clone(w.testCalls[r.Node])
			slices.SortFunc(calls, func(a, b TestCall) int { return cmp.Compare(a.Test, b.Test) })
			for _, c := range calls {
				c.Lines = slices.Clone(c.Lines)
				p.Tests = append(p.Tests, c)
			}
		}
		for _, id := range p.Changes {
			if !reached[id] {
				p.Untested = append(p.Untested, id)
			}
		}
	}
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
	for _, p := range paths {
		for _, c := range p.Tests {
			if !seen[c.Test] {
				seen[c.Test] = true
				nodes = append(nodes, w.tests[c.Test])
			}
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
