//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const shopMod = "module example.com/shop\n\ngo 1.24\n"

const shopAPI = `package api

import "example.com/shop/svc"

func CreateUser() { svc.Create() }

func AdminCreateUser() {
	svc.Create()
}
`

const shopSvc = `package svc

func Create() {
	validate()
	validate()
}

func validate() {}
`

const shopSvcChanged = `package svc

func Create() {
	validate()
	validate()
}

func validate() { _ = 1 }
`

const shopTest = `package svc

import "testing"

func TestCreate(t *testing.T) { Create() }
`

// shop is a Go module whose feature branch changes svc.validate, which two
// handlers reach through svc.Create, and a test calls too.
func shop(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	r.write(map[string]string{"go.mod": shopMod, "api/users.go": shopAPI, "svc/svc.go": shopSvc, "svc/svc_test.go": shopTest, "README.md": "shop\n"})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"svc/svc.go": shopSvcChanged})
	r.commit("feature")
	return r
}

type pathsBatch struct {
	Review string `json:"review"`
	Final  bool   `json:"final"`
	Nodes  []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"nodes"`
	NotInBuild []string `json:"notInBuild"`
	Paths      []struct {
		ID      string   `json:"id"`
		Entries []string `json:"entries"`
		Changes []string `json:"changes"`
		Rows    []struct {
			Node  string `json:"node"`
			Depth int    `json:"depth"`
			Join  bool   `json:"join"`
		} `json:"rows"`
		Edges []struct {
			From   string `json:"from"`
			To     string `json:"to"`
			Kind   string `json:"kind"`
			Lines  []int  `json:"lines"`
			Status string `json:"status"`
		} `json:"edges"`
		Truncated bool `json:"truncated"`
		Tests     []struct {
			Test  string `json:"test"`
			Calls string `json:"calls"`
			Lines []int  `json:"lines"`
		} `json:"tests"`
		Untested []string `json:"untested"`
	} `json:"paths"`
}

func openShop(t *testing.T, c *client, r *repo) {
	t.Helper()
	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, got.Error, "%+v", got.Error)
}

func lastPaths(t *testing.T, notes []notification) pathsBatch {
	t.Helper()
	var batch pathsBatch
	require.NoError(t, json.Unmarshal(notes[len(notes)-1].Params, &batch))
	return batch
}

func methods(notes []notification) []string {
	var out []string
	for _, n := range notes {
		if len(out) == 0 || out[len(out)-1] != n.Method {
			out = append(out, n.Method)
		}
	}
	return out
}

func assertShopPaths(t *testing.T, batch pathsBatch) {
	t.Helper()
	assert.Equal(t, "r1", batch.Review)
	assert.True(t, batch.Final)
	require.Len(t, batch.Paths, 1)
	path := batch.Paths[0]
	assert.Equal(t, "p1", path.ID)
	assert.Equal(t, []string{"go:api.CreateUser", "go:api.AdminCreateUser"}, path.Entries)
	assert.Equal(t, []string{"go:svc.validate"}, path.Changes)
	var rows []string
	for _, row := range path.Rows {
		rows = append(rows, fmt.Sprintf("%d %s join=%t", row.Depth, row.Node, row.Join))
	}
	assert.Equal(t, []string{
		"0 go:api.CreateUser join=false",
		"1 go:svc.Create join=false",
		"2 go:svc.validate join=false",
		"0 go:api.AdminCreateUser join=false",
		"1 go:svc.Create join=true",
	}, rows, "the second handler's tree stops where it joins the first")
	var edges []string
	for _, e := range path.Edges {
		assert.Equal(t, "call", e.Kind, "%s to %s", e.From, e.To)
		edges = append(edges, fmt.Sprintf("%s>%s%v", e.From, e.To, e.Lines))
	}
	assert.Equal(t, []string{
		"go:api.CreateUser>go:svc.Create[5]",
		"go:svc.Create>go:svc.validate[4 5]",
		"go:api.AdminCreateUser>go:svc.Create[8]",
	}, edges, "every line where the caller makes the call, and the call into the join")
	nodes := map[string]string{}
	for _, n := range batch.Nodes {
		nodes[n.ID] = n.Status
	}
	assert.Equal(t, map[string]string{
		"go:api.CreateUser":      "context",
		"go:api.AdminCreateUser": "context",
		"go:svc.Create":          "context",
		"go:svc.TestCreate":      "context",
	}, nodes, "the test is a node, so a client can name it")
	var tests []string
	for _, c := range path.Tests {
		tests = append(tests, fmt.Sprintf("%s>%s%v", c.Test, c.Calls, c.Lines))
	}
	assert.Equal(t, []string{"go:svc.TestCreate>go:svc.Create[5]"}, tests, "the test calling into the path, not an entry point")
	assert.Empty(t, path.Untested, "TestCreate reaches validate through Create")
	assert.NotNil(t, path.Untested, "an empty list, not null")
}

func TestReviewPaths_FromTheLanguageServer(t *testing.T) {
	t.Parallel()
	_, err := exec.LookPath("gopls")
	require.NoError(t, err, "the integration tests need gopls on PATH")
	r := shop(t)
	c := startClient(t)

	openShop(t, c, r)
	notes := c.until("review/paths")

	assert.Equal(t, []string{"review/progress", "review/paths"}, methods(notes))
	assertShopPaths(t, lastPaths(t, notes))
}

func TestReviewPaths_FailWithoutTheLanguageServer(t *testing.T) {
	t.Parallel()
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.Symlink(git, filepath.Join(bin, "git")))
	r := shop(t)
	c := startClient(t, "PATH="+bin)

	openShop(t, c, r)
	notes := c.until("review/failed")

	assert.Equal(t, []string{"review/progress", "review/failed"}, methods(notes), "no paths, and no guess at them")
	var failed struct {
		Review string `json:"review"`
		Error  struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(notes[len(notes)-1].Params, &failed))
	assert.Equal(t, "r1", failed.Review)
	assert.Equal(t, 1012, failed.Error.Code)
	assert.Contains(t, failed.Error.Message, "gopls")

	got := c.call(fileDiff(2, "r1", "svc/svc.go"))
	assert.Nil(t, got.Error, "the review stays open for everything but paths")
}

func TestReviewPaths_NothingToWalk(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.write(map[string]string{"README.md": "one\n"})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"README.md": "two\n"})
	r.commit("feature")
	c := startClient(t)

	openShop(t, c, r)
	notes := c.until("review/paths")

	assert.Equal(t, []string{"review/paths"}, methods(notes))
	batch := lastPaths(t, notes)
	assert.True(t, batch.Final)
	assert.Empty(t, batch.Paths)
	assert.NotNil(t, batch.Paths)
}

// pathsOf waits for review's review/paths and returns the notifications
// about review that came before it, and that batch.
func pathsOf(t *testing.T, c *client, review string) ([]string, pathsBatch) {
	t.Helper()
	var seen []string
	for i := 0; ; i++ {
		if i == len(c.notes) {
			n, ok := asNotification(c.read())
			require.True(t, ok, "an answer arrived while waiting for %s's paths", review)
			c.notes = append(c.notes, n)
		}
		n := c.notes[i]
		var about struct {
			Review string `json:"review"`
		}
		require.NoError(t, json.Unmarshal(n.Params, &about))
		if about.Review != review {
			continue
		}
		seen = append(seen, n.Method)
		require.NotEqual(t, "review/failed", n.Method, "%s", n.Params)
		if n.Method == "review/paths" {
			var batch pathsBatch
			require.NoError(t, json.Unmarshal(n.Params, &batch))
			return seen, batch
		}
	}
}

func TestReviewPaths_ReopenedFromTheCache(t *testing.T) {
	t.Parallel()
	r := shop(t)
	c := startClient(t)
	params := map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}

	require.Nil(t, c.call(open(1, params)).Error)
	_, first := pathsOf(t, c, "r1")
	require.Nil(t, c.call(open(2, params)).Error)
	seen, again := pathsOf(t, c, "r2")

	assert.Equal(t, []string{"review/paths"}, seen, "no walk, so no progress")
	assert.Equal(t, first.Paths, again.Paths)
	assert.Equal(t, first.Nodes, again.Nodes)

	params["ignore"] = []string{"README.md"}
	require.Nil(t, c.call(open(3, params)).Error)
	seen, _ = pathsOf(t, c, "r3")
	assert.Contains(t, seen, "review/progress", "other ignore patterns can change the nodes, so they walk again")
}

func TestReviewPaths_LanguageServerKeptBetweenReviews(t *testing.T) {
	t.Parallel()
	gopls, err := exec.LookPath("gopls")
	require.NoError(t, err)
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	starts := filepath.Join(t.TempDir(), "starts")
	goTool, err := exec.LookPath("go")
	require.NoError(t, err)
	require.NoError(t, os.Symlink(git, filepath.Join(bin, "git")))
	require.NoError(t, os.Symlink(goTool, filepath.Join(bin, "go")))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gopls"), []byte("#!/bin/sh\necho start >> "+starts+"\nexec "+gopls+" \"$@\"\n"), 0o755))
	r := shop(t)
	r.write(map[string]string{
		"api/users.go": "package api\n\nimport \"example.com/shop/svc\"\n\nfunc CreateUser() { svc.Create() }\n",
		"api/new.go":   "package api\n\nimport \"example.com/shop/svc\"\n\nfunc NewUser() { svc.Create() }\n",
	})
	r.commit("pushed again")
	c := startClient(t, "PATH="+bin)
	entries := func(review string) []string {
		_, batch := pathsOf(t, c, review)
		var all []string
		for _, p := range batch.Paths {
			all = append(all, p.Entries...)
		}
		return all
	}
	params := func(head string, ignore []string) map[string]any {
		return map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": head, "ignore": ignore}
	}

	require.Nil(t, c.call(open(1, params("feature~1", nil))).Error)
	assert.ElementsMatch(t, []string{"go:api.CreateUser", "go:api.AdminCreateUser"}, entries("r1"))
	require.Nil(t, c.call(open(2, params("feature", nil))).Error)
	assert.ElementsMatch(t, []string{"go:api.CreateUser", "go:api.NewUser"}, entries("r2"), "the workspace moved: a caller added, one deleted")
	require.Nil(t, c.call(open(3, params("feature~1", []string{"README.md"}))).Error)
	assert.ElementsMatch(t, []string{"go:api.CreateUser", "go:api.AdminCreateUser"}, entries("r3"), "and back")

	started, err := os.ReadFile(starts)
	require.NoError(t, err)
	assert.Equal(t, "start\n", string(started), "one gopls for all three reviews")
}
