package tui

import (
	"slices"

	"github.com/gefersonhess/trail/internal/protocol"
)

// callRow is a row of a path's tree as the graph draws it: at is its index
// in the path's rows, and row its node at the depth it hangs from among the
// rows kept.
type callRow struct {
	at  int
	row protocol.Row
}

// callRows are a path's rows without the types, constants and variables:
// a function stays when it changed, or when a function under it in the tree
// is on the path. A changed type reaches every method that mentions it, so
// as rows they buried the change under functions it never touched; the
// graph names them once instead (changedTypes). Each kept row hangs under
// its nearest kept ancestor.
func (r *review) callRows(p protocol.Path) []callRow {
	keep := make([]bool, len(p.Rows))
	for i := len(p.Rows) - 1; i >= 0; i-- {
		n := r.nodes[p.Rows[i].Node]
		if !callable(n.Kind) {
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
	out := []callRow{}
	// ancestors are the kept rows' depths in the path, the nearest last.
	var ancestors []int
	for i, row := range p.Rows {
		for len(ancestors) > 0 && ancestors[len(ancestors)-1] >= row.Depth {
			ancestors = ancestors[:len(ancestors)-1]
		}
		if !keep[i] {
			continue
		}
		kept := row
		kept.Depth = len(ancestors)
		out = append(out, callRow{at: i, row: kept})
		ancestors = append(ancestors, row.Depth)
	}
	return out
}

// changedTypes names the types, constants and variables a path's change
// touched, each once, in the order the path reaches them.
func (r *review) changedTypes(p protocol.Path) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range p.Changes {
		n := r.nodes[id]
		if callable(n.Kind) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, r.short(id))
	}
	return out
}

// changedCalls are the functions and methods a path changes, each once,
// in the order the path reaches them.
func (r *review) changedCalls(p protocol.Path) []string {
	var out []string
	for _, id := range p.Changes {
		if callable(r.nodes[id].Kind) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func callable(k protocol.NodeKind) bool {
	return k == protocol.NodeFunction || k == protocol.NodeMethod
}
