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
	Paths []struct {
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
			Source string `json:"source"`
			Lines  []int  `json:"lines"`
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

func assertShopPaths(t *testing.T, batch pathsBatch, source string) {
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
		assert.Equal(t, source, e.Source, "%s to %s", e.From, e.To)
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
	assertShopPaths(t, lastPaths(t, notes), "lsp")
}

func TestReviewPaths_FallBackToNameMatchingAndSaySo(t *testing.T) {
	t.Parallel()
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.Symlink(git, filepath.Join(bin, "git")))
	r := shop(t)
	c := startClient(t, "PATH="+bin)

	openShop(t, c, r)
	notes := c.until("review/paths")

	assert.Equal(t, []string{"review/progress", "review/degraded", "review/progress", "review/paths"}, methods(notes))
	var degraded struct {
		Review   string `json:"review"`
		Language string `json:"language"`
		Reason   string `json:"reason"`
	}
	for _, n := range notes {
		if n.Method == "review/degraded" {
			require.NoError(t, json.Unmarshal(n.Params, &degraded))
		}
	}
	assert.Equal(t, "r1", degraded.Review)
	assert.Equal(t, "go", degraded.Language)
	assert.Contains(t, degraded.Reason, "gopls")
	assertShopPaths(t, lastPaths(t, notes), "name_match")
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

func TestReviewPaths_NameMatchingOnRequest(t *testing.T) {
	t.Parallel()
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.Symlink(git, filepath.Join(bin, "git")))
	started := filepath.Join(t.TempDir(), "gopls-started")
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gopls"), []byte("#!/bin/sh\ntouch "+started+"\nexit 1\n"), 0o755))
	r := shop(t)
	c := startClient(t, "PATH="+bin)

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "languageServer": false}))
	require.Nil(t, got.Error, "%+v", got.Error)
	notes := c.until("review/paths")

	assert.Equal(t, []string{"review/progress", "review/paths"}, methods(notes), "asked for, so nothing is degraded")
	assertShopPaths(t, lastPaths(t, notes), "name_match")
	assert.NoFileExists(t, started, "the language server never starts")
}
