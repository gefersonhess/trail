// Package reviewing holds the rules of a review that every screen shares: what
// counts as seen, how a path becomes a call tree, and where comments sit. It
// draws nothing and knows no screen (ADR 0044).
package reviewing

import (
	"slices"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// Review is what an open review knows, whatever draws it: the change the
// server described, the reviewer's own state in it, and the pull request.
type Review struct {
	Opened *protocol.OpenResult
	Paths  *protocol.Paths
	// SinceOnly leaves out what did not change since the last review.
	SinceOnly bool

	Nodes map[string]protocol.Node
	Hunks map[string]protocol.Hunk
	Files map[string]protocol.File
	State store.ReviewState
	Pull  *forge.PullRequest
}

func (r *Review) Index(nodes []protocol.Node) {
	for _, n := range nodes {
		r.Nodes[n.ID] = n
	}
}

// ChangedNodes are the nodes the change touches, as opposed to the context
// nodes paths pass through.
func (r *Review) ChangedNodes() []protocol.Node {
	var out []protocol.Node
	for _, n := range r.Nodes {
		if n.Status != protocol.NodeContext {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b protocol.Node) int {
		if a.Path != b.Path {
			if a.Path < b.Path {
				return -1
			}
			return 1
		}
		return a.Lines[0] - b.Lines[0]
	})
	return out
}

// Seen reports whether every hunk of a node has been seen.
func (r *Review) Seen(n protocol.Node) bool {
	if len(n.Hunks) == 0 {
		return false
	}
	for _, h := range n.Hunks {
		if !r.State.Seen[h] {
			return false
		}
	}
	return true
}

func (r *Review) SeenCount() (seen, total int) {
	for id := range r.Hunks {
		total++
		if r.State.Seen[id] {
			seen++
		}
	}
	return seen, total
}

func (r *Review) MarkHunks(ids []string, seen bool) bool {
	changed := false
	for _, id := range ids {
		if r.State.Seen[id] == seen {
			continue
		}
		if r.State.Seen == nil {
			r.State.Seen = map[string]bool{}
		}
		if seen {
			r.State.Seen[id] = true
		} else {
			delete(r.State.Seen, id)
		}
		changed = true
	}
	return changed
}

func (r *Review) ThreadsAt(path string, line int) []forge.Thread {
	if r.Pull == nil {
		return nil
	}
	var out []forge.Thread
	for _, t := range r.Pull.Threads {
		if t.Path == path && t.Line == line && line != 0 {
			out = append(out, t)
		}
	}
	return out
}

func (r *Review) CommentsAt(path string, side store.Side, line int) []int {
	var out []int
	for i, c := range r.State.Comments {
		last := max(c.Line, c.EndLine)
		if c.Path == path && c.Side == side && line >= c.Line && line <= last && !c.Sent {
			out = append(out, i)
		}
	}
	return out
}

// RowKind distinguishes normal tree rows from folded converging-caller
// rows in a path's rail tree.
type RowKind int

const (
	UnsetRow RowKind = iota
	NodeRow          // regular function/method (or ┆ join)
	GroupRow         // "N callers → Target" header
	ChainRow         // "A › B" caller chain inside a group
)

// CallRow is a row of a path's tree as the graph draws it: At is its index
// in the path's rows (or -1 for a GroupRow header, whose TargetAt names
// the target row), and Row its node at the depth it hangs from among the
// rows kept.
type CallRow struct {
	At       int
	TargetAt int
	Row      protocol.Row
	Kind     RowKind
	Count    int
	Chain    []string
	// ChangedType is true for one of the changed types listed after a path's
	// tree.
	ChangedType bool
}

type callTreeNode struct {
	at       int
	targetAt int
	row      protocol.Row
	kind     RowKind
	count    int
	chain    []string
	children []*callTreeNode
}

// CallRows are a path's tree of what runs followed by its other changed types,
// constants and variables: a function stays when it changed, or when a
// function under it in the tree is on the path. A changed type reaches every
// method that mentions it, so in the tree it buried the change under
// functions it never touched; it is listed once after the tree instead, as a
// step of its own so its hunks can be reviewed. Sibling unchanged caller
// chains that converge on the same target fold into one group above a single
// copy of that target, and later occurrences of an already-expanded node
// collapse to a ┆ join row.
func (r *Review) CallRows(p protocol.Path) []CallRow {
	runs := r.running(p)
	keep := make([]bool, len(p.Rows))
	for i := len(p.Rows) - 1; i >= 0; i-- {
		n := r.Nodes[p.Rows[i].Node]
		if !runs(p.Rows[i].Node) {
			continue
		}
		keep[i] = n.Status != protocol.NodeContext
		for j := i + 1; j < len(p.Rows) && p.Rows[j].Depth > p.Rows[i].Depth; j++ {
			if keep[j] {
				keep[i] = true
				break
			}
		}
	}
	type frame struct {
		origDepth int
		node      *callTreeNode
	}
	var roots []*callTreeNode
	var stack []frame
	for i, row := range p.Rows {
		for len(stack) > 0 && stack[len(stack)-1].origDepth >= row.Depth {
			stack = stack[:len(stack)-1]
		}
		if !keep[i] {
			continue
		}
		tn := &callTreeNode{at: i, targetAt: -1, row: row, kind: NodeRow}
		if len(stack) == 0 {
			roots = append(roots, tn)
		} else {
			parent := stack[len(stack)-1].node
			parent.children = append(parent.children, tn)
		}
		stack = append(stack, frame{origDepth: row.Depth, node: tn})
	}
	// Fold converging callers before collapsing in-tree repeats so two sibling
	// chains sharing an unchanged wrapper reach the same target instead of the
	// second stopping early at a join on the wrapper.
	for _, root := range roots {
		root.children = r.foldConverging(root.children)
	}
	expanded := map[string]bool{}
	var markJoins func(nodes []*callTreeNode)
	markJoins = func(nodes []*callTreeNode) {
		for _, n := range nodes {
			switch n.kind {
			case NodeRow:
				if n.row.Join || expanded[n.row.Node] {
					n.row.Join = true
					n.children = nil
					continue
				}
				expanded[n.row.Node] = true
				markJoins(n.children)
			case GroupRow:
				markJoins(n.children)
			case ChainRow, UnsetRow:
			}
		}
	}
	markJoins(roots)

	out := []CallRow{}
	var flatten func(nodes []*callTreeNode, depth int)
	flatten = func(nodes []*callTreeNode, depth int) {
		for _, n := range nodes {
			row := n.row
			row.Depth = depth
			out = append(out, CallRow{
				At:       n.at,
				TargetAt: n.targetAt,
				Row:      row,
				Kind:     n.kind,
				Count:    n.count,
				Chain:    n.chain,
			})
			flatten(n.children, depth+1)
		}
	}
	flatten(roots, 0)
	for _, id := range r.ChangedTypes(p) {
		at := slices.IndexFunc(p.Rows, func(row protocol.Row) bool { return row.Node == id })
		if at < 0 {
			at = len(p.Rows) + len(out)
		}
		out = append(out, CallRow{At: at, TargetAt: -1, Row: protocol.Row{Node: id}, Kind: NodeRow, ChangedType: true})
	}
	return out
}

func (r *Review) foldConverging(nodes []*callTreeNode) []*callTreeNode {
	for _, n := range nodes {
		n.children = r.foldConverging(n.children)
	}
	type linear struct {
		chain  []*callTreeNode
		target *callTreeNode
	}
	lin := make([]*linear, len(nodes))
	byTarget := map[string][]int{}
	for i, n := range nodes {
		if chain, target := r.linearChain(n); target != nil {
			lin[i] = &linear{chain: chain, target: target}
			byTarget[target.row.Node] = append(byTarget[target.row.Node], i)
		}
	}
	if len(byTarget) == 0 {
		return nodes
	}
	emitted := map[string]bool{}
	out := make([]*callTreeNode, 0, len(nodes))
	for i, n := range nodes {
		l := lin[i]
		if l == nil {
			out = append(out, n)
			continue
		}
		targetID := l.target.row.Node
		idxs := byTarget[targetID]
		if len(idxs) < 2 {
			out = append(out, n)
			continue
		}
		if emitted[targetID] {
			continue
		}
		emitted[targetID] = true
		var target *callTreeNode
		groupChildren := make([]*callTreeNode, 0, len(idxs)+1)
		for _, idx := range idxs {
			entry := lin[idx]
			if entry == nil {
				continue
			}
			if target == nil || (target.row.Join && !entry.target.row.Join) {
				target = entry.target
			}
			ids := make([]string, len(entry.chain))
			for k, cn := range entry.chain {
				ids[k] = cn.row.Node
			}
			last := entry.chain[len(entry.chain)-1]
			groupChildren = append(groupChildren, &callTreeNode{
				at:       last.at,
				targetAt: -1,
				row:      protocol.Row{Node: last.row.Node},
				kind:     ChainRow,
				chain:    ids,
			})
		}
		if target == nil {
			continue
		}
		groupChildren = append(groupChildren, target)
		out = append(out, &callTreeNode{
			at:       -1,
			targetAt: target.at,
			row:      protocol.Row{Node: targetID},
			kind:     GroupRow,
			count:    len(idxs),
			children: groupChildren,
		})
	}
	return out
}

func (r *Review) linearChain(n *callTreeNode) ([]*callTreeNode, *callTreeNode) {
	var chain []*callTreeNode
	cur := n
	for cur != nil && cur.kind == NodeRow && !cur.row.Join && len(cur.children) == 1 && r.Nodes[cur.row.Node].Status == protocol.NodeContext {
		chain = append(chain, cur)
		cur = cur.children[0]
	}
	if len(chain) == 0 || cur == nil || cur.kind != NodeRow {
		return nil, nil
	}
	return chain, cur
}

// TrimCallRows bounds rows to at most limit distinct nodes (tracked across
// unfolded paths in drawn). Whenever a row exceeds limit, its entire
// subtree (every following row at greater depth) is skipped too so no
// descendant is ever orphaned at a broken depth.
func TrimCallRows(rows []CallRow, limit int, drawn, skipped map[string]bool) []CallRow {
	kept := make([]CallRow, 0, len(rows))
	for i := 0; i < len(rows); {
		c := rows[i]
		switch c.Kind {
		case GroupRow:
			if len(drawn) >= limit && !drawn[c.Row.Node] {
				i = skipSubtree(rows, i, drawn, skipped)
				continue
			}
			kept = append(kept, c)
			i++
			for i < len(rows) && rows[i].Kind == ChainRow && rows[i].Row.Depth == c.Row.Depth+1 {
				kept = append(kept, rows[i])
				i++
			}
		case NodeRow:
			if len(drawn) >= limit && !drawn[c.Row.Node] {
				i = skipSubtree(rows, i, drawn, skipped)
				continue
			}
			drawn[c.Row.Node] = true
			kept = append(kept, c)
			i++
		case ChainRow:
			kept = append(kept, c)
			i++
		case UnsetRow:
			i++
		}
	}
	return kept
}

func skipSubtree(rows []CallRow, start int, drawn, skipped map[string]bool) int {
	depth := rows[start].Row.Depth
	record := func(c CallRow) {
		if c.Kind == NodeRow && !drawn[c.Row.Node] {
			skipped[c.Row.Node] = true
		}
	}
	record(rows[start])
	i := start + 1
	for i < len(rows) && rows[i].Row.Depth > depth {
		record(rows[i])
		i++
	}
	return i
}

// ChangedTypes are the types, constants and variables a path changes that
// aren't in its tree, each once, in the order the path reaches them.
func (r *Review) ChangedTypes(p protocol.Path) []string {
	var out []string
	seen := map[string]bool{}
	runs := r.running(p)
	for _, id := range p.Changes {
		if runs(id) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// ChangedCalls are the changes in a path's tree, each once, in the order the
// path reaches them.
func (r *Review) ChangedCalls(p protocol.Path) []string {
	var out []string
	runs := r.running(p)
	for _, id := range p.Changes {
		if runs(id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// running tells the nodes that belong in p's tree: functions, methods, and
// anything else that calls one of p's, such as a Java field holding a lambda.
func (r *Review) running(p protocol.Path) func(id string) bool {
	calls := map[string]bool{}
	for _, e := range p.Edges {
		if e.Kind == protocol.EdgeCall {
			calls[e.From] = true
		}
	}
	return func(id string) bool {
		kind := r.Nodes[id].Kind
		return kind == protocol.NodeFunction || kind == protocol.NodeMethod || calls[id]
	}
}
