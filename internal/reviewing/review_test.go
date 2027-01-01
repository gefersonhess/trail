package reviewing_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

func TestReview_Seen(t *testing.T) {
	t.Parallel()
	node := protocol.Node{ID: "total", Hunks: []string{"h1", "h2"}}
	r := reviewing.Review{Hunks: map[string]protocol.Hunk{"h1": {}, "h2": {}, "h3": {}}}

	assert.True(t, r.MarkHunks([]string{"h1"}, true))
	assert.False(t, r.Seen(node), "one of its two hunks is left")
	assert.True(t, r.MarkHunks([]string{"h1", "h2"}, true))
	assert.True(t, r.Seen(node))
	assert.False(t, r.MarkHunks([]string{"h1", "h2"}, true), "nothing is new")
	seen, total := r.SeenCount()
	assert.Equal(t, []int{2, 3}, []int{seen, total})

	assert.True(t, r.MarkHunks([]string{"h2"}, false))
	assert.False(t, r.Seen(node))
	assert.False(t, r.Seen(protocol.Node{}), "a function with no hunk has nothing to see")
}

func TestReview_CommentsAt(t *testing.T) {
	t.Parallel()
	r := reviewing.Review{
		State: store.ReviewState{Comments: []store.Comment{
			{Path: "a.go", Side: store.SideHead, Line: 4, EndLine: 6},
			{Path: "a.go", Side: store.SideHead, Line: 5, Sent: true},
			{Path: "a.go", Side: store.SideBase, Line: 5},
		}},
		Pull: &forge.PullRequest{Threads: []forge.Thread{{ID: "t1", Path: "a.go", Line: 5}, {ID: "outdated", Path: "a.go"}}},
	}

	assert.Equal(t, []int{0}, r.CommentsAt("a.go", store.SideHead, 5))
	assert.Equal(t, []int{2}, r.CommentsAt("a.go", store.SideBase, 5))
	assert.Empty(t, r.CommentsAt("a.go", store.SideHead, 7))
	assert.Len(t, r.ThreadsAt("a.go", 5), 1)
	assert.Empty(t, r.ThreadsAt("a.go", 0), "an outdated thread is on no line")
}

func TestReview_CallRows(t *testing.T) {
	t.Parallel()
	r := reviewing.Review{Nodes: map[string]protocol.Node{
		"main":   {ID: "main", Kind: protocol.NodeFunction, Status: protocol.NodeContext},
		"job":    {ID: "job", Kind: protocol.NodeFunction, Status: protocol.NodeContext},
		"web":    {ID: "web", Kind: protocol.NodeFunction, Status: protocol.NodeContext},
		"total":  {ID: "total", Kind: protocol.NodeFunction, Status: protocol.NodeChanged},
		"unused": {ID: "unused", Kind: protocol.NodeFunction, Status: protocol.NodeContext},
		"Config": {ID: "Config", Kind: protocol.NodeType, Status: protocol.NodeChanged},
	}}
	path := protocol.Path{
		Changes: []string{"total", "Config"},
		Rows: []protocol.Row{
			{Node: "main"}, {Node: "job", Depth: 1}, {Node: "total", Depth: 2},
			{Node: "web", Depth: 1}, {Node: "total", Depth: 2, Join: true}, {Node: "unused", Depth: 1},
		},
	}

	var got []string
	for _, row := range r.CallRows(path) {
		got = append(got, row.Row.Node)
	}
	assert.Equal(t, []string{"main", "total", "job", "web", "total", "Config"}, got,
		"two callers of one function fold into a group, a caller of nothing changed goes, and a type comes last")
}

func TestReview_PathGraph(t *testing.T) {
	t.Parallel()
	r := reviewing.Review{Nodes: map[string]protocol.Node{
		"main":  {ID: "main", Short: "main", Status: protocol.NodeContext, Path: "main.go", Lines: [2]int{3, 9}},
		"total": {ID: "total", Short: "Cart.Total", Status: protocol.NodeChanged, Path: "cart.go", Lines: [2]int{7, 12}},
	}}
	path := protocol.Path{
		Rows: []protocol.Row{{Node: "main"}, {Node: "total", Depth: 1}, {Node: "total", Depth: 1, Join: true}},
		Edges: []protocol.Edge{
			{From: "main", To: "total", Status: protocol.EdgeAdded},
			{From: "total", To: "elsewhere"},
		},
	}

	assert.Equal(t, `Functions:
1. main (not changed) main.go:3
2. Cart.Total (changed) cart.go:7
Calls:
1 calls 2 (new)`, r.PathGraph(path))
}
