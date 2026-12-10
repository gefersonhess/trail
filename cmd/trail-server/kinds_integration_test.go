//go:build integration

package main_test

import (
	"encoding/json"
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

func TestReview_TypesAndConstantsAreNodes(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{"go.mod": "module example.com/kinds\n\ngo 1.22\n", "store/store.go": kindsStore})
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
	assert.Equal(t, []string{"review/progress", "review/paths"}, methods(notes), "gopls is never asked for a type's callers")
	entries := map[string][]string{}
	for _, p := range lastPaths(t, notes).Paths {
		for _, e := range p.Entries {
			entries[e] = p.Changes
		}
	}
	assert.Equal(t, []string{"go:store.User"}, entries["go:store.User"], "a changed type is its own entry, until its users are walked")
	assert.Equal(t, []string{"go:store.maxName"}, entries["go:store.maxName"])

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
