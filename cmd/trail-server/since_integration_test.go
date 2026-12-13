//go:build integration

package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sinceBase = `package shop

func A() int { return 1 }

func B() int { return 2 }
`

// The branch is reviewed at its first head, then rebased onto a newer main
// while B changes again and C is added. Since the first review, only B and C
// are news, whatever main gained in between.
func TestReviewOpen_SinceAPreviousReview(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{"shop.go": sinceBase, "notes.md": "one\n"})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"shop.go": "package shop\n\nfunc A() int { return 10 }\n\nfunc B() int { return 20 }\n"})
	reviewed := r.commit("first")
	r.git("checkout", "-q", "main")
	r.write(map[string]string{"main.go": "package shop\n\nfunc M() {}\n"})
	r.commit("main moves on")
	r.git("checkout", "-q", "feature")
	r.git("rebase", "-q", "main")
	r.write(map[string]string{
		"shop.go":  "package shop\n\nfunc A() int { return 10 }\n\nfunc B() int { return 200 }\n\nfunc C() int { return 3 }\n",
		"notes.md": "two\n",
	})
	r.commit("second")

	got := startClient(t).call(open(1, map[string]any{
		"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "previous": map[string]string{"head": reviewed},
	}))

	require.Nil(t, got.Error, "%+v", got.Error)
	var result struct {
		Files []struct {
			Path  string `json:"path"`
			Since string `json:"since"`
		} `json:"files"`
		Nodes []struct {
			Short string `json:"short"`
			Since string `json:"since"`
		} `json:"nodes"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &result))
	nodes := map[string]string{}
	for _, n := range result.Nodes {
		nodes[n.Short] = n.Since
	}
	files := map[string]string{}
	for _, f := range result.Files {
		files[f.Path] = f.Since
	}
	assert.Equal(t, map[string]string{"A": "unchanged", "B": "changed", "C": "new"}, nodes)
	assert.Equal(t, map[string]string{"shop.go": "changed", "notes.md": "changed"}, files)
}

func TestReviewOpen_SinceErrors(t *testing.T) {
	t.Parallel()
	r, _, _ := forked(t)
	tests := []struct {
		name     string
		previous any
		code     int
	}{
		{name: "unknown previous head", previous: map[string]string{"head": "nothing"}, code: 1003},
		{name: "previous without a head", previous: map[string]string{}, code: -32602},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := startClient(t).call(open(1, map[string]any{
				"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "previous": tt.previous,
			}))

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.code, got.Error.Code)
		})
	}
}

func TestReviewOpen_NoSinceWithoutAPrevious(t *testing.T) {
	t.Parallel()
	r, _, _ := forked(t)

	got := startClient(t).call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))

	require.Nil(t, got.Error)
	assert.NotContains(t, string(got.Result), `"since"`)
}
