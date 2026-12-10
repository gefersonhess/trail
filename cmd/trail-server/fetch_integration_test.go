//go:build integration

package main_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// forge is a repository playing GitHub: main, and pull request 1's head
// under refs/pull/1/head, which no branch points at.
func forge(t *testing.T) (r *repo, main, pull string) {
	t.Helper()
	r = newRepo(t)
	r.write(map[string]string{"api/users.go": usersBase})
	main = r.commit("base")
	r.git("checkout", "-q", "-b", "topic")
	r.write(map[string]string{"api/users.go": usersFeature})
	pull = r.commit("pull request")
	r.git("update-ref", "refs/pull/1/head", pull)
	r.git("checkout", "-q", "main")
	r.git("branch", "-q", "-D", "topic")
	return r, main, pull
}

// reviewer is a clone of the forge from before the pull request, with the
// forge as origin.
func reviewer(t *testing.T, forge *repo) *repo {
	t.Helper()
	r := newRepo(t)
	r.git("remote", "add", "origin", forge.dir)
	r.git("fetch", "-q", "origin", "main")
	r.git("checkout", "-q", "-B", "main", "FETCH_HEAD")
	return r
}

func TestReviewOpen_FetchesAPullRequest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  []string
	}{
		{name: "without a token"},
		{name: "a token for github.com doesn't get in the way of other remotes", env: []string{"TRAIL_GITHUB_TOKEN=github_pat_test_only"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, main, pull := forge(t)
			r := reviewer(t, f)
			c := startClient(t, tt.env...)
			refs := r.git("for-each-ref", "refs/heads", "refs/remotes", "refs/tags")

			got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "fetch": "origin", "base": "main", "head": "refs/pull/1/head"}))

			require.Nil(t, got.Error, "%+v", got.Error)
			var result openResult
			require.NoError(t, json.Unmarshal(got.Result, &result))
			assert.Equal(t, pull, result.Commits["head"])
			assert.Equal(t, main, result.Commits["mergeBase"])
			require.NotEmpty(t, result.Files)
			assert.Equal(t, "api/users.go", result.Files[0].Path)
			assert.Equal(t,
				pull+" commit\trefs/trail/fetch/origin/pull/1/head\n"+main+" commit\trefs/trail/fetch/origin/main",
				r.git("for-each-ref", "--sort=-refname", "refs/trail/"),
				"fetched into trail's namespace")
			assert.Equal(t, refs, r.git("for-each-ref", "refs/heads", "refs/remotes", "refs/tags"),
				"no branch, remote-tracking ref or tag changes")
		})
	}
}

func TestReviewOpen_FetchErrors(t *testing.T) {
	t.Parallel()
	f, _, _ := forge(t)
	r := reviewer(t, f)
	c := startClient(t)

	tests := []struct {
		name     string
		params   map[string]any
		wantCode int
	}{
		{name: "a remote the repository doesn't have", params: map[string]any{"fetch": "upstream", "base": "main", "head": "refs/pull/1/head"}, wantCode: 1011},
		{name: "a pull request the remote doesn't have", params: map[string]any{"fetch": "origin", "base": "main", "head": "refs/pull/9/head"}, wantCode: 1011},
		{name: "a refspec smuggled into a name", params: map[string]any{"fetch": "origin", "base": "main", "head": "main:refs/heads/main"}, wantCode: 1011},
		{name: "without fetch, a ref the repository doesn't have", params: map[string]any{"base": "main", "head": "refs/pull/1/head"}, wantCode: 1003},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.params["repo"] = map[string]string{"path": r.dir}

			got := c.call(open(i+1, tt.params))

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code, got.Error.Message)
		})
	}
}
