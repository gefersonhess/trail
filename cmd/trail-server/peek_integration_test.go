//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	peekStoreBase      = "package store\n\ntype DB struct{}\n\nfunc (d *DB) Save() error {\n\treturn nil\n}\n"
	peekStoreHead      = "package store\n\ntype DB struct{}\n\nfunc (d *DB) Save() error {\n\tif d == nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	peekStoreMainLater = "package store\n\ntype DB struct{}\n\n// Save stores nothing yet.\nfunc (d *DB) Save() error { return nil }\n"
	peekCache          = "package cache\n\nfunc Save() {}\n"
	peekAPI            = "package api\n\nimport \"example.com/peek/store\"\n\nfunc Create() {\n\tvar d store.DB\n\t_ = d.Save()\n}\n\nfunc Save() {}\n"
)

func peekRepo(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	r.write(map[string]string{
		"go.mod":         "module example.com/peek\n\ngo 1.24\n",
		"store/db.go":    peekStoreBase,
		"cache/cache.go": peekCache,
		"api/users.go":   peekAPI,
		"README.md":      "Save the world\n",
	})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"store/db.go": peekStoreHead})
	r.commit("feature")
	r.git("checkout", "-q", "main")
	r.write(map[string]string{"store/db.go": peekStoreMainLater})
	r.commit("main moves on")
	return r
}

func peek(id int, params map[string]any) string {
	if _, ok := params["review"]; !ok {
		params["review"] = "r1"
	}
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "review/peek", "params": params})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

type definition struct {
	ID      string   `json:"id"`
	Short   string   `json:"short"`
	Package string   `json:"package"`
	Path    string   `json:"path"`
	Lines   [2]int   `json:"lines"`
	Text    []string `json:"text"`
}

func TestReviewPeek(t *testing.T) {
	t.Parallel()
	r := peekRepo(t)
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	tests := []struct {
		name   string
		params map[string]any
		want   []string
	}{
		{
			name:   "the reader's own file first, then by path",
			params: map[string]any{"side": "head", "name": "Save", "fromPath": "api/users.go"},
			want:   []string{"go:api.Save", "go:cache.Save", "go:store.DB.Save"},
		},
		{
			name:   "a package qualifier first",
			params: map[string]any{"side": "head", "name": "Save", "qualifier": "store", "fromPath": "api/users.go"},
			want:   []string{"go:store.DB.Save", "go:api.Save", "go:cache.Save"},
		},
		{
			name:   "a qualifier naming nothing changes nothing",
			params: map[string]any{"side": "head", "name": "Save", "qualifier": "d", "fromPath": "api/users.go"},
			want:   []string{"go:api.Save", "go:cache.Save", "go:store.DB.Save"},
		},
		{
			name:   "no function has the name",
			params: map[string]any{"side": "head", "name": "Load", "fromPath": "api/users.go"},
			want:   []string{},
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.call(peek(i+2, tt.params))

			require.Nil(t, got.Error, "%+v", got.Error)
			var result struct {
				Definitions []definition `json:"definitions"`
				Truncated   bool         `json:"truncated"`
			}
			require.NoError(t, json.Unmarshal(got.Result, &result))
			ids := []string{}
			for _, d := range result.Definitions {
				ids = append(ids, d.ID)
			}
			assert.Equal(t, tt.want, ids)
			assert.False(t, result.Truncated)
		})
	}
}

func TestReviewPeek_TextAtEachSide(t *testing.T) {
	t.Parallel()
	r := peekRepo(t)
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	tests := []struct {
		name string
		side string
		want definition
	}{
		{name: "head", side: "head", want: definition{
			ID: "go:store.DB.Save", Short: "DB.Save", Package: "store", Path: "store/db.go", Lines: [2]int{5, 10},
			Text: splitLines(peekStoreHead)[4:10],
		}},
		{name: "base, the merge base", side: "base", want: definition{
			ID: "go:store.DB.Save", Short: "DB.Save", Package: "store", Path: "store/db.go", Lines: [2]int{5, 7},
			Text: splitLines(peekStoreBase)[4:7],
		}},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.call(peek(i+2, map[string]any{"side": tt.side, "name": "Save", "qualifier": "DB", "fromPath": "api/users.go"}))

			require.Nil(t, got.Error, "%+v", got.Error)
			var result struct {
				Definitions []definition `json:"definitions"`
			}
			require.NoError(t, json.Unmarshal(got.Result, &result))
			require.NotEmpty(t, result.Definitions)
			assert.Equal(t, tt.want, result.Definitions[0])
		})
	}
}

func TestReviewPeek_Errors(t *testing.T) {
	t.Parallel()
	r := peekRepo(t)
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	tests := []struct {
		name     string
		params   map[string]any
		wantCode int
	}{
		{name: "unknown review", params: map[string]any{"review": "r9", "side": "head", "name": "Save", "fromPath": "api/users.go"}, wantCode: 1004},
		{name: "a fromPath no language reads", params: map[string]any{"side": "head", "name": "Save", "fromPath": "README.md"}, wantCode: -32602},
		{name: "a name that isn't an identifier", params: map[string]any{"side": "head", "name": "d.Save", "fromPath": "api/users.go"}, wantCode: -32602},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.call(peek(i+2, tt.params))

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code, got.Error.Message)
		})
	}
}

func TestReviewPeek_SearchesTheNearestFilesFirst(t *testing.T) {
	t.Parallel()
	r := peekRepo(t)
	r.git("checkout", "-q", "feature")
	many := map[string]string{}
	for i := range 305 {
		many[fmt.Sprintf("aaa/f%03d.go", i)] = "package aaa\n\n// Save is mentioned here.\n"
	}
	r.write(many)
	r.commit("many files mention Save")
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	got := c.call(peek(2, map[string]any{"side": "head", "name": "Save", "fromPath": "api/users.go"}))

	require.Nil(t, got.Error, "%+v", got.Error)
	var result struct {
		Definitions []definition `json:"definitions"`
		Truncated   bool         `json:"truncated"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &result))
	assert.True(t, result.Truncated, "more files mention Save than a peek searches")
	require.NotEmpty(t, result.Definitions)
	assert.Equal(t, "go:api.Save", result.Definitions[0].ID, "the reader's own file is searched even when others sort first")
}
