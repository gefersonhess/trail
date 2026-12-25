package core_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
)

// graph is a stub language server: for each callee, the calls into it.
type graph struct {
	nodes map[core.NodeID]core.Node
	calls map[core.NodeID][]core.Call
	fail  map[core.NodeID]error
	asked []core.NodeID
}

func newGraph() *graph {
	return &graph{nodes: map[core.NodeID]core.Node{}, calls: map[core.NodeID][]core.Call{}, fail: map[core.NodeID]error{}}
}

func (g *graph) node(id string, path string, start core.Line) core.Node {
	n := core.Node{ID: core.NodeID(id), Short: id, Package: "p", Kind: core.KindFunction, Path: path, Start: start, End: start + 5, Status: core.NodeContext, Test: strings.HasSuffix(path, "_test.go")}
	g.nodes[n.ID] = n
	return n
}

// call records that caller calls callee at a line inside caller.
func (g *graph) call(caller, callee string, at core.Line) {
	g.calls[core.NodeID(callee)] = append(g.calls[core.NodeID(callee)], core.Call{
		Caller: g.nodes[core.NodeID(caller)],
		At:     at,
		Kind:   core.EdgeCall,
	})
}

func (g *graph) Callers(_ context.Context, fn core.Node) ([]core.Call, error) {
	g.asked = append(g.asked, fn.ID)
	if err := g.fail[fn.ID]; err != nil {
		return nil, err
	}
	return g.calls[fn.ID], nil
}

func changed(n core.Node) core.Node {
	n.Status = core.NodeChanged
	return n
}

type pathShape struct {
	Entries   string
	Changes   string
	Rows      string
	Truncated bool
}

// shape writes a path compactly: rows as "name" indented by depth with dots,
// and "^" after a join.
func shape(p core.Path) pathShape {
	ids := func(list []core.NodeID) string {
		parts := make([]string, len(list))
		for i, id := range list {
			parts[i] = string(id)
		}
		return strings.Join(parts, ",")
	}
	rows := make([]string, len(p.Rows))
	for i, r := range p.Rows {
		rows[i] = strings.Repeat(".", r.Depth) + string(r.Node)
		if r.Join {
			rows[i] += "^"
		}
	}
	return pathShape{Entries: ids(p.Entries), Changes: ids(p.Changes), Rows: strings.Join(rows, " "), Truncated: p.Truncated}
}

func shapes(impact core.Impact) []pathShape {
	out := []pathShape{}
	for _, p := range impact.Paths {
		out = append(out, shape(p))
	}
	return out
}

func TestWalk(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		build   func(g *graph) []core.Node
		opts    core.WalkOptions
		want    []pathShape
		context string
	}{
		{
			name: "a later entry point's tree stops where it joins an earlier one",
			build: func(g *graph) []core.Node {
				g.node("Main", "a/main.go", 1)
				g.node("Cron", "b/cron.go", 1)
				g.node("A", "c/a.go", 1)
				g.node("B", "c/b.go", 1)
				shared := g.node("Shared", "d/s.go", 1)
				g.call("Main", "A", 2)
				g.call("A", "Shared", 3)
				g.call("Cron", "B", 2)
				g.call("B", "A", 3)
				return []core.Node{changed(shared)}
			},
			want:    []pathShape{{Entries: "Main,Cron", Changes: "Shared", Rows: "Main .A ..Shared Cron .B ..A^"}},
			context: "Main,Cron,A,B",
		},
		{
			name: "a function reached twice inside one tree repeats there, without a join",
			build: func(g *graph) []core.Node {
				g.node("Main", "a/main.go", 1)
				g.node("A", "c/a.go", 1)
				g.node("B", "c/b.go", 1)
				shared := g.node("Shared", "d/s.go", 1)
				g.call("Main", "A", 2)
				g.call("Main", "B", 3)
				g.call("A", "Shared", 3)
				g.call("B", "Shared", 3)
				return []core.Node{changed(shared)}
			},
			want:    []pathShape{{Entries: "Main", Changes: "Shared", Rows: "Main .A ..Shared .B ..Shared"}},
			context: "Main,A,B",
		},
		{
			name: "the row limit covers every tree of a path",
			build: func(g *graph) []core.Node {
				g.node("Main", "a/main.go", 1)
				g.node("Cron", "b/cron.go", 1)
				g.node("B", "c/b.go", 1)
				shared := g.node("Shared", "d/s.go", 1)
				g.call("Main", "Shared", 2)
				g.call("Cron", "B", 2)
				g.call("B", "Shared", 3)
				return []core.Node{changed(shared)}
			},
			opts:    core.WalkOptions{Limits: core.Limits{MaxRows: 3}},
			want:    []pathShape{{Entries: "Main,Cron", Changes: "Shared", Rows: "Main .Shared Cron", Truncated: true}},
			context: "Main,Cron",
		},
		{
			name: "a chain from a handler down to a change",
			build: func(g *graph) []core.Node {
				g.node("Handler", "api/h.go", 1)
				g.node("Service", "svc/s.go", 1)
				store := g.node("Store", "store/s.go", 1)
				g.call("Handler", "Service", 3)
				g.call("Service", "Store", 4)
				return []core.Node{changed(store)}
			},
			want:    []pathShape{{Entries: "Handler", Changes: "Store", Rows: "Handler .Service ..Store"}},
			context: "Handler,Service",
		},
		{
			name: "entry points that reach the same changes share a path",
			build: func(g *graph) []core.Node {
				g.node("CreateUser", "api/a.go", 1)
				g.node("AdminCreateUser", "api/b.go", 1)
				create := g.node("Create", "svc/s.go", 1)
				g.call("CreateUser", "Create", 2)
				g.call("AdminCreateUser", "Create", 2)
				return []core.Node{changed(create)}
			},
			want:    []pathShape{{Entries: "CreateUser,AdminCreateUser", Changes: "Create", Rows: "CreateUser .Create AdminCreateUser .Create^"}},
			context: "CreateUser,AdminCreateUser",
		},
		{
			name: "entry points that reach different changes get their own paths, most changes first",
			build: func(g *graph) []core.Node {
				g.node("Sync", "jobs/sync.go", 1)
				g.node("Create", "api/a.go", 1)
				save := g.node("Save", "store/s.go", 1)
				validate := g.node("Validate", "svc/v.go", 1)
				g.call("Create", "Validate", 2)
				g.call("Create", "Save", 3)
				g.call("Sync", "Save", 2)
				return []core.Node{changed(save), changed(validate)}
			},
			want: []pathShape{
				{Entries: "Create", Changes: "Validate,Save", Rows: "Create .Validate .Save"},
				{Entries: "Sync", Changes: "Save", Rows: "Sync .Save"},
			},
		},
		{
			name: "children follow the order the caller's body calls them",
			build: func(g *graph) []core.Node {
				g.node("Main", "main.go", 1)
				late := g.node("Late", "b.go", 1)
				early := g.node("Early", "a.go", 1)
				g.call("Main", "Late", 9)
				g.call("Main", "Early", 2)
				return []core.Node{changed(late), changed(early)}
			},
			want: []pathShape{{Entries: "Main", Changes: "Early,Late", Rows: "Main .Early .Late"}},
		},
		{
			name: "a function reached from two callers appears under each",
			build: func(g *graph) []core.Node {
				g.node("Main", "main.go", 1)
				g.node("A", "a.go", 1)
				g.node("B", "b.go", 1)
				shared := g.node("Shared", "s.go", 1)
				g.call("Main", "A", 2)
				g.call("Main", "B", 3)
				g.call("A", "Shared", 2)
				g.call("B", "Shared", 2)
				return []core.Node{changed(shared)}
			},
			want: []pathShape{{Entries: "Main", Changes: "Shared", Rows: "Main .A ..Shared .B ..Shared"}},
		},
		{
			name: "a changed function that calls another change",
			build: func(g *graph) []core.Node {
				g.node("Main", "main.go", 1)
				outer := g.node("Outer", "o.go", 1)
				inner := g.node("Inner", "i.go", 1)
				g.call("Main", "Outer", 2)
				g.call("Outer", "Inner", 2)
				return []core.Node{changed(inner), changed(outer)}
			},
			want: []pathShape{{Entries: "Main", Changes: "Outer,Inner", Rows: "Main .Outer ..Inner"}},
		},
		{
			name: "a change nothing calls is its own entry point",
			build: func(g *graph) []core.Node {
				return []core.Node{changed(g.node("Handler", "api/h.go", 1))}
			},
			want: []pathShape{{Entries: "Handler", Changes: "Handler", Rows: "Handler"}},
		},
		{
			name: "calls from tests are left out",
			build: func(g *graph) []core.Node {
				g.node("TestCreate", "api/a_test.go", 1)
				create := g.node("Create", "api/a.go", 1)
				g.call("TestCreate", "Create", 2)
				return []core.Node{changed(create)}
			},
			want: []pathShape{{Entries: "Create", Changes: "Create", Rows: "Create"}},
		},
		{
			name: "a change inside a cycle no entry point reaches starts its own path",
			build: func(g *graph) []core.Node {
				ping := g.node("Ping", "p.go", 1)
				g.node("Pong", "q.go", 1)
				g.call("Ping", "Pong", 2)
				g.call("Pong", "Ping", 2)
				return []core.Node{changed(ping)}
			},
			want: []pathShape{{Entries: "Ping", Changes: "Ping", Rows: "Ping .Pong"}},
		},
		{
			name: "recursion doesn't make a function its own caller",
			build: func(g *graph) []core.Node {
				g.node("Main", "main.go", 1)
				walk := g.node("Walk", "w.go", 1)
				g.call("Main", "Walk", 2)
				g.call("Walk", "Walk", 3)
				return []core.Node{changed(walk)}
			},
			want: []pathShape{{Entries: "Main", Changes: "Walk", Rows: "Main .Walk"}},
		},
		{
			name: "deleted functions aren't walked",
			build: func(g *graph) []core.Node {
				gone := g.node("Gone", "g.go", 1)
				gone.Status = core.NodeDeleted
				return []core.Node{gone}
			},
			want: []pathShape{},
		},
		{
			name: "a change the row limit hides from every entry point gets its own path",
			build: func(g *graph) []core.Node {
				g.node("Main", "main.go", 1)
				g.node("A", "a.go", 1)
				deep := g.node("Deep", "d.go", 1)
				g.call("Main", "A", 2)
				g.call("A", "Deep", 2)
				return []core.Node{changed(deep)}
			},
			opts: core.WalkOptions{Limits: core.Limits{MaxRows: 2}},
			want: []pathShape{{Entries: "Deep", Changes: "Deep", Rows: "Deep", Truncated: true}},
		},
		{
			name: "a walk past the node limit marks its paths truncated",
			build: func(g *graph) []core.Node {
				g.node("Far", "f.go", 1)
				g.node("Near", "n.go", 1)
				target := g.node("Target", "t.go", 1)
				g.call("Near", "Target", 2)
				g.call("Far", "Near", 2)
				return []core.Node{changed(target)}
			},
			opts: core.WalkOptions{Limits: core.Limits{MaxNodes: 2}},
			want: []pathShape{{Entries: "Near", Changes: "Target", Rows: "Near .Target", Truncated: true}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := newGraph()
			changes := tt.build(g)

			impact, err := core.Walk(context.Background(), changes, g, tt.opts)

			require.NoError(t, err)
			assert.Equal(t, tt.want, shapes(impact))
			if tt.context != "" {
				var ids []string
				for _, n := range impact.Context {
					assert.Equal(t, core.NodeContext, n.Status)
					ids = append(ids, string(n.ID))
				}
				assert.Equal(t, tt.context, strings.Join(ids, ","))
			}
		})
	}
}

func TestWalk_RowLimitKeepsWhatFitsAndEveryChange(t *testing.T) {
	t.Parallel()
	g := newGraph()
	g.node("Main", "main.go", 1)
	first := g.node("First", "a.go", 1)
	second := g.node("Second", "b.go", 1)
	g.call("Main", "First", 2)
	g.call("Main", "Second", 3)

	impact, err := core.Walk(context.Background(), []core.Node{changed(first), changed(second)}, g, core.WalkOptions{Limits: core.Limits{MaxRows: 2}})

	require.NoError(t, err)
	assert.Equal(t, []pathShape{
		{Entries: "Main", Changes: "First", Rows: "Main .First", Truncated: true},
		{Entries: "Second", Changes: "Second", Rows: "Second", Truncated: true},
	}, shapes(impact))
}

func TestWalk_Edges(t *testing.T) {
	t.Parallel()
	g := newGraph()
	g.node("Main", "main.go", 1)
	g.node("A", "a.go", 1)
	shared := g.node("Shared", "s.go", 1)
	g.call("Main", "A", 2)
	g.calls["Shared"] = append(g.calls["Shared"],
		core.Call{Caller: g.nodes["A"], At: 7, Kind: core.EdgeCall},
		core.Call{Caller: g.nodes["A"], At: 4, Kind: core.EdgeCall},
		core.Call{Caller: g.nodes["A"], At: 7, Kind: core.EdgeCall},
	)

	impact, err := core.Walk(context.Background(), []core.Node{changed(shared)}, g, core.WalkOptions{})

	require.NoError(t, err)
	require.Len(t, impact.Paths, 1)
	assert.Equal(t, []core.Edge{
		{From: "Main", To: "A", Kind: core.EdgeCall, Lines: []core.Line{2}},
		{From: "A", To: "Shared", Kind: core.EdgeCall, Lines: []core.Line{4, 7}},
	}, impact.Paths[0].Edges)
}

func TestWalk_ReportsProgress(t *testing.T) {
	t.Parallel()
	g := newGraph()
	g.node("Main", "main.go", 1)
	leaf := g.node("Leaf", "l.go", 1)
	g.call("Main", "Leaf", 2)
	var reports [][2]int

	_, err := core.Walk(context.Background(), []core.Node{changed(leaf)}, g, core.WalkOptions{
		Progress: func(done, found int) { reports = append(reports, [2]int{done, found}) },
	})

	require.NoError(t, err)
	assert.Equal(t, [][2]int{{1, 2}, {2, 2}}, reports)
}

func TestWalk_Errors(t *testing.T) {
	t.Parallel()
	broken := errors.New("language server went away")

	t.Run("a finder error stops the walk and is wrapped", func(t *testing.T) {
		t.Parallel()
		g := newGraph()
		leaf := g.node("Leaf", "l.go", 1)
		g.fail[leaf.ID] = broken

		_, err := core.Walk(context.Background(), []core.Node{changed(leaf)}, g, core.WalkOptions{})

		require.ErrorIs(t, err, broken)
		assert.Contains(t, err.Error(), "finding callers")
	})
	t.Run("a cancelled context stops before asking", func(t *testing.T) {
		t.Parallel()
		g := newGraph()
		leaf := g.node("Leaf", "l.go", 1)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := core.Walk(ctx, []core.Node{changed(leaf)}, g, core.WalkOptions{})

		require.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, g.asked)
	})
}

func TestWalk_NotInBuild(t *testing.T) {
	t.Parallel()
	g := newGraph()
	built, unbuilt := g.node("set@a.go", "a.go", 1), g.node("set@b.go", "b.go", 1)
	g.node("Use", "use.go", 1)
	g.call("Use", "set@a.go", 2)
	g.fail[unbuilt.ID] = fmt.Errorf("asking: %w", core.ErrNotInBuild)

	impact, err := core.Walk(context.Background(), []core.Node{changed(built), changed(unbuilt)}, g, core.WalkOptions{})

	require.NoError(t, err)
	assert.Equal(t, []core.NodeID{"set@b.go"}, impact.NotInBuild)
	require.Len(t, impact.Paths, 1)
	assert.Equal(t, []core.NodeID{"Use"}, impact.Paths[0].Entries)
	assert.Equal(t, []core.NodeID{"set@a.go"}, impact.Paths[0].Changes)
}

func TestWalk_UsesClimbLikeCalls(t *testing.T) {
	t.Parallel()
	g := newGraph()
	user := g.node("User", "u.go", 1)
	user.Kind = core.KindType
	g.nodes[user.ID] = user
	g.node("Handler", "h.go", 1)
	g.node("Main", "m.go", 1)
	g.calls[user.ID] = []core.Call{{Caller: g.nodes["Handler"], At: 3, Kind: core.EdgeUse}}
	g.call("Main", "Handler", 2)

	impact, err := core.Walk(context.Background(), []core.Node{changed(user)}, g, core.WalkOptions{})

	require.NoError(t, err)
	assert.Equal(t, []pathShape{{Entries: "Main", Changes: "User", Rows: "Main .Handler ..User"}}, shapes(impact))
	require.Len(t, impact.Paths, 1)
	assert.Equal(t, []core.Edge{
		{From: "Main", To: "Handler", Kind: core.EdgeCall, Lines: []core.Line{2}},
		{From: "Handler", To: "User", Kind: core.EdgeUse, Lines: []core.Line{3}},
	}, impact.Paths[0].Edges)
}

func TestWalk_Tests(t *testing.T) {
	t.Parallel()
	g := newGraph()
	g.node("Main", "cmd/main.go", 1)
	g.node("A", "svc/a.go", 1)
	g.node("B", "svc/b.go", 1)
	create := g.node("Create", "svc/create.go", 1)
	update := g.node("Update", "svc/update.go", 1)
	del := g.node("Delete", "svc/delete.go", 1)
	g.node("TestA", "svc/a_test.go", 1)
	g.node("TestCreate", "svc/create_test.go", 1)
	g.call("Main", "A", 2)
	g.call("Main", "B", 3)
	g.call("A", "Create", 2)
	g.call("A", "Delete", 3)
	g.call("B", "Update", 2)
	g.call("TestA", "A", 7)
	g.call("TestA", "A", 5)
	g.call("TestCreate", "Create", 9)

	impact, err := core.Walk(context.Background(), []core.Node{changed(create), changed(update), changed(del)}, g, core.WalkOptions{})

	require.NoError(t, err)
	require.Len(t, impact.Paths, 1)
	path := impact.Paths[0]
	assert.Equal(t, pathShape{Entries: "Main", Changes: "Create,Delete,Update", Rows: "Main .A ..Create ..Delete .B ..Update"}, shape(path),
		"tests don't make a function stop being an entry point")
	assert.Equal(t, []core.TestCall{
		{Test: "TestA", Calls: "A", Lines: []core.Line{5, 7}},
		{Test: "TestCreate", Calls: "Create", Lines: []core.Line{9}},
	}, path.Tests, "every test calling a node of the path, in row order")
	assert.Equal(t, []core.NodeID{"Update"}, path.Untested, "TestA reaches Delete through A; no test reaches Update, even through B")
	var context []string
	tests := map[string]bool{}
	for _, n := range impact.Context {
		context = append(context, string(n.ID))
		assert.Equal(t, core.NodeContext, n.Status, n.ID)
		tests[string(n.ID)] = n.Test
	}
	assert.Equal(t, map[string]bool{"Main": false, "A": false, "B": false, "TestA": true, "TestCreate": true}, tests,
		"context nodes say whether they're tests")
	assert.Equal(t, []string{"Main", "A", "B", "TestA", "TestCreate"}, context, "tests are context nodes, after the rows'")
	assert.NotContains(t, g.asked, core.NodeID("TestA"), "a test's own callers are never asked for")
}

// A changed test is reviewed with the changed tests, not as code: it starts
// no path and is never a change no test reaches.
func TestWalk_ChangedTestsArentPaths(t *testing.T) {
	t.Parallel()
	g := newGraph()
	g.node("Main", "cmd/main.go", 1)
	total := g.node("Total", "billing/invoice.go", 1)
	test := g.node("TestTotal", "billing/invoice_test.go", 1)
	g.call("Main", "Total", 2)
	g.call("TestTotal", "Total", 3)

	impact, err := core.Walk(context.Background(), []core.Node{changed(total), changed(test)}, g, core.WalkOptions{})

	require.NoError(t, err)
	require.Len(t, impact.Paths, 1)
	path := impact.Paths[0]
	assert.Equal(t, pathShape{Entries: "Main", Changes: "Total", Rows: "Main .Total"}, shape(path))
	assert.Equal(t, []core.TestCall{{Test: "TestTotal", Calls: "Total", Lines: []core.Line{3}}}, path.Tests,
		"the changed test still counts as reaching Total")
	assert.Empty(t, path.Untested)
}
