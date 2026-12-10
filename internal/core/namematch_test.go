package core_test

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/core"
)

func indexedFunction(id, short string, start core.Line) core.Function {
	return core.Function{ID: core.NodeID(id), Short: short, Package: "p", Kind: core.KindFunction, Start: start, End: start + 3}
}

func shopIndex() *core.NameIndex {
	return core.NewNameIndex([]core.IndexedFile{
		{
			Path:      "svc/svc.go",
			Functions: []core.Function{indexedFunction("go:svc.Create", "Create", 3), indexedFunction("go:svc.Service.Save", "Service.Save", 10)},
			Calls: []core.CallSite{
				{Caller: "go:svc.Create", Name: "validate", Line: 4},
				{Caller: "go:svc.Create", Name: "Save", Qualified: true, Line: 5},
			},
		},
		{
			Path:      "svc/validate.go",
			Functions: []core.Function{indexedFunction("go:svc.validate", "validate", 1)},
		},
		{
			Path:      "api/users.go",
			Functions: []core.Function{indexedFunction("go:api.CreateUser", "CreateUser", 5), indexedFunction("go:api.validate", "validate", 9)},
			Calls: []core.CallSite{
				{Caller: "go:api.CreateUser", Name: "Create", Qualified: true, Line: 6},
				{Caller: "go:api.CreateUser", Name: "validate", Line: 7},
				{Caller: "go:api.CreateUser", Name: "Save", Qualified: true, Line: 8},
			},
		},
		{
			Path:      "jobs/sync.go",
			Functions: []core.Function{indexedFunction("go:jobs.Sync", "Sync", 2)},
			Calls:     []core.CallSite{{Caller: "go:jobs.Sync", Name: "Create", Line: 3}},
		},
	})
}

func TestNameIndex_Callers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		fn   core.Node
		want string
	}{
		{
			name: "a function is called qualified from another package",
			fn:   core.Node{ID: "go:svc.Create", Short: "Create", Path: "svc/svc.go"},
			want: "go:api.CreateUser@6",
		},
		{
			name: "a bare call reaches only its own package",
			fn:   core.Node{ID: "go:svc.validate", Short: "validate", Path: "svc/validate.go"},
			want: "go:svc.Create@4",
		},
		{
			name: "a method is reached only through a selector, whatever the receiver",
			fn:   core.Node{ID: "go:svc.Service.Save", Short: "Service.Save", Path: "svc/svc.go"},
			want: "go:api.CreateUser@8,go:svc.Create@5",
		},
		{
			name: "a name nothing calls",
			fn:   core.Node{ID: "go:jobs.Sync", Short: "Sync", Path: "jobs/sync.go"},
			want: "",
		},
	}
	ix := shopIndex()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			calls, err := ix.Callers(context.Background(), tt.fn)

			require.NoError(t, err)
			var got []string
			for _, c := range calls {
				assert.Equal(t, core.EdgeNameMatch, c.Source)
				assert.Equal(t, core.NodeContext, c.Caller.Status)
				got = append(got, string(c.Caller.ID)+"@"+strconv.Itoa(int(c.At)))
			}
			sort.Strings(got)
			assert.Equal(t, tt.want, strings.Join(got, ","))
		})
	}
}

func TestNameIndex_StopsWhenCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := shopIndex().Callers(ctx, core.Node{Short: "Create", Path: "svc/svc.go"})

	require.ErrorIs(t, err, context.Canceled)
}

func TestNameIndex_DrivesTheWalk(t *testing.T) {
	t.Parallel()
	change := core.Node{ID: "go:svc.validate", Short: "validate", Kind: core.KindFunction, Path: "svc/validate.go", Start: 1, Status: core.NodeChanged}

	impact, err := core.Walk(context.Background(), []core.Node{change}, shopIndex(), core.WalkOptions{})

	require.NoError(t, err)
	require.Len(t, impact.Paths, 1)
	assert.Equal(t, []pathShape{{Entries: "go:api.CreateUser", Changes: "go:svc.validate", Rows: "go:api.CreateUser .go:svc.Create ..go:svc.validate"}}, shapes(impact))
	assert.Equal(t, core.EdgeNameMatch, impact.Paths[0].Edges[0].Source)
}
