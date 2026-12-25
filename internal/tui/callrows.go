package tui

import (
	"slices"

	"github.com/gefersonhess/trail/internal/protocol"
)

// callRowKind distinguishes normal tree rows from folded converging-caller
// rows in a path's rail tree.
type callRowKind int

const (
	callRowUnset callRowKind = iota
	callRowNode              // regular function/method (or ┆ join)
	callRowGroup             // "N callers → Target" header
	callRowChain             // "A › B" caller chain inside a group
)

// callRow is a row of a path's tree as the graph draws it: at is its index
// in the path's rows (or -1 for a callRowGroup header, whose targetAt names
// the target row), and row its node at the depth it hangs from among the
// rows kept.
type callRow struct {
	at       int
	targetAt int
	row      protocol.Row
	kind     callRowKind
	count    int
	chain    []string
	// changedType is true for one of the changed types listed after a path's
	// tree.
	changedType bool
}

type callTreeNode struct {
	at       int
	targetAt int
	row      protocol.Row
	kind     callRowKind
	count    int
	chain    []string
	children []*callTreeNode
}

// callRows are a path's tree of what runs followed by its other changed types,
// constants and variables: a function stays when it changed, or when a
// function under it in the tree is on the path. A changed type reaches every
// method that mentions it, so in the tree it buried the change under
// functions it never touched; it is listed once after the tree instead, as a
// step of its own so its hunks can be reviewed. Sibling unchanged caller
// chains that converge on the same target fold into one group above a single
// copy of that target, and later occurrences of an already-expanded node
// collapse to a ┆ join row.
func (r *review) callRows(p protocol.Path) []callRow {
	runs := r.running(p)
	keep := make([]bool, len(p.Rows))
	for i := len(p.Rows) - 1; i >= 0; i-- {
		n := r.nodes[p.Rows[i].Node]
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
		tn := &callTreeNode{at: i, targetAt: -1, row: row, kind: callRowNode}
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
			case callRowNode:
				if n.row.Join || expanded[n.row.Node] {
					n.row.Join = true
					n.children = nil
					continue
				}
				expanded[n.row.Node] = true
				markJoins(n.children)
			case callRowGroup:
				markJoins(n.children)
			case callRowChain, callRowUnset:
			}
		}
	}
	markJoins(roots)

	out := []callRow{}
	var flatten func(nodes []*callTreeNode, depth int)
	flatten = func(nodes []*callTreeNode, depth int) {
		for _, n := range nodes {
			row := n.row
			row.Depth = depth
			out = append(out, callRow{
				at:       n.at,
				targetAt: n.targetAt,
				row:      row,
				kind:     n.kind,
				count:    n.count,
				chain:    n.chain,
			})
			flatten(n.children, depth+1)
		}
	}
	flatten(roots, 0)
	for _, id := range r.changedTypes(p) {
		at := slices.IndexFunc(p.Rows, func(row protocol.Row) bool { return row.Node == id })
		if at < 0 {
			at = len(p.Rows) + len(out)
		}
		out = append(out, callRow{at: at, targetAt: -1, row: protocol.Row{Node: id}, kind: callRowNode, changedType: true})
	}
	return out
}

func (r *review) foldConverging(nodes []*callTreeNode) []*callTreeNode {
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
				kind:     callRowChain,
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
			kind:     callRowGroup,
			count:    len(idxs),
			children: groupChildren,
		})
	}
	return out
}

func (r *review) linearChain(n *callTreeNode) ([]*callTreeNode, *callTreeNode) {
	var chain []*callTreeNode
	cur := n
	for cur != nil && cur.kind == callRowNode && !cur.row.Join && len(cur.children) == 1 && r.nodes[cur.row.Node].Status == protocol.NodeContext {
		chain = append(chain, cur)
		cur = cur.children[0]
	}
	if len(chain) == 0 || cur == nil || cur.kind != callRowNode {
		return nil, nil
	}
	return chain, cur
}

// trimCallRows bounds rows to at most limit distinct nodes (tracked across
// unfolded paths in drawn). Whenever a row exceeds limit, its entire
// subtree (every following row at greater depth) is skipped too so no
// descendant is ever orphaned at a broken depth.
func trimCallRows(rows []callRow, limit int, drawn, skipped map[string]bool) []callRow {
	kept := make([]callRow, 0, len(rows))
	for i := 0; i < len(rows); {
		c := rows[i]
		switch c.kind {
		case callRowGroup:
			if len(drawn) >= limit && !drawn[c.row.Node] {
				i = skipSubtree(rows, i, drawn, skipped)
				continue
			}
			kept = append(kept, c)
			i++
			for i < len(rows) && rows[i].kind == callRowChain && rows[i].row.Depth == c.row.Depth+1 {
				kept = append(kept, rows[i])
				i++
			}
		case callRowNode:
			if len(drawn) >= limit && !drawn[c.row.Node] {
				i = skipSubtree(rows, i, drawn, skipped)
				continue
			}
			drawn[c.row.Node] = true
			kept = append(kept, c)
			i++
		case callRowChain:
			kept = append(kept, c)
			i++
		case callRowUnset:
			i++
		}
	}
	return kept
}

func skipSubtree(rows []callRow, start int, drawn, skipped map[string]bool) int {
	depth := rows[start].row.Depth
	record := func(c callRow) {
		if c.kind == callRowNode && !drawn[c.row.Node] {
			skipped[c.row.Node] = true
		}
	}
	record(rows[start])
	i := start + 1
	for i < len(rows) && rows[i].row.Depth > depth {
		record(rows[i])
		i++
	}
	return i
}

// changedTypes are the types, constants and variables a path changes that
// aren't in its tree, each once, in the order the path reaches them.
func (r *review) changedTypes(p protocol.Path) []string {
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

// changedCalls are the changes in a path's tree, each once, in the order the
// path reaches them.
func (r *review) changedCalls(p protocol.Path) []string {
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
func (r *review) running(p protocol.Path) func(id string) bool {
	calls := map[string]bool{}
	for _, e := range p.Edges {
		if e.Kind == protocol.EdgeCall {
			calls[e.From] = true
		}
	}
	return func(id string) bool {
		kind := r.nodes[id].Kind
		return kind == protocol.NodeFunction || kind == protocol.NodeMethod || calls[id]
	}
}
