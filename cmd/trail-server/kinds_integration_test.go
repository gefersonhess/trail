//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const kindsStore = `package store

type User struct {
	Name string
}

const maxName = 64

type Store struct{}

func (s *Store) Save(u User) bool { return len(u.Name) <= maxName }
`

const kindsStoreChanged = `package store

type User struct {
	Name  string
	Email string
}

const maxName = 128

type Store struct{}

func (s *Store) Save(u User) bool { return len(u.Name) < maxName }
`

const kindsAPI = `package api

import "example.com/kinds/store"

func CreateUser(name string) bool {
	return (&store.Store{}).Save(store.User{Name: name})
}
`

func TestReview_TypesAndConstantsAreNodes(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{"go.mod": "module example.com/kinds\n\ngo 1.22\n", "store/store.go": kindsStore, "api/users.go": kindsAPI})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"store/store.go": kindsStoreChanged})
	r.commit("feature")
	c := startClient(t)

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, got.Error, "%+v", got.Error)
	type node struct {
		ID     string `json:"id"`
		Kind   string `json:"kind"`
		Status string `json:"status"`
	}
	var opened struct {
		Nodes []node `json:"nodes"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &opened))
	assert.Equal(t, []node{
		{ID: "go:store.User", Kind: "type", Status: "changed"},
		{ID: "go:store.maxName", Kind: "const", Status: "changed"},
		{ID: "go:store.Store.Save", Kind: "method", Status: "changed"},
	}, opened.Nodes)

	notes := c.until("review/paths")
	assert.Equal(t, []string{"review/progress", "review/paths"}, methods(notes))
	batch := lastPaths(t, notes)
	require.Len(t, batch.Paths, 1, "the type and the constant sit under the code using them")
	path := batch.Paths[0]
	assert.Equal(t, []string{"go:api.CreateUser"}, path.Entries, "the walk climbs on from a use, through callers in another package")
	assert.ElementsMatch(t, []string{"go:store.Store.Save", "go:store.User", "go:store.maxName"}, path.Changes)
	var rows, edges []string
	for _, row := range path.Rows {
		rows = append(rows, fmt.Sprintf("%d %s", row.Depth, row.Node))
	}
	for _, e := range path.Edges {
		edges = append(edges, fmt.Sprintf("%s>%s %s%v", e.From, e.To, e.Kind, e.Lines))
	}
	assert.Equal(t, []string{
		"0 go:api.CreateUser",
		"1 go:store.Store.Save",
		"2 go:store.User",
		"2 go:store.maxName",
		"1 go:store.User",
	}, rows)
	assert.Equal(t, []string{
		"go:api.CreateUser>go:store.Store.Save call[6]",
		"go:store.Store.Save>go:store.User use[12]",
		"go:store.Store.Save>go:store.maxName use[12]",
		"go:api.CreateUser>go:store.User use[6]",
	}, edges, "a use is an edge too, on the line that mentions it")

	got = c.call(peek(2, map[string]any{"side": "head", "name": "User", "fromPath": "store/store.go"}))
	require.Nil(t, got.Error, "%+v", got.Error)
	var peeked struct {
		Definitions []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"definitions"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &peeked))
	require.Len(t, peeked.Definitions, 1)
	assert.Equal(t, "go:store.User", peeked.Definitions[0].ID)
	assert.Equal(t, "type", peeked.Definitions[0].Kind)
}
