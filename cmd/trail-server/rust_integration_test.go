//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const crateToml = `[package]
name = "shop"
version = "0.1.0"
edition = "2021"
`

const crateLib = `pub mod store;

pub fn create(name: &str) -> bool {
    store::save(store::User { name: name.to_string() })
}

#[cfg(test)]
mod tests {
    #[test]
    fn creates() {
        let ok = super::create("a");
        assert!(ok);
    }
}
`

const crateStore = `pub struct User {
    pub name: String,
}

pub fn save(user: User) -> bool {
    !user.name.is_empty()
}
`

const crateStoreChanged = `pub struct User {
    pub name: String, // never empty
}

pub fn save(user: User) -> bool {
    user.name.len() < 64
}
`

func TestReviewPaths_Rust(t *testing.T) {
	t.Parallel()
	_, err := exec.LookPath("rust-analyzer")
	require.NoError(t, err, "the integration tests need rust-analyzer on PATH")
	r := newRepo(t)
	r.write(map[string]string{"Cargo.toml": crateToml, "src/lib.rs": crateLib, "src/store.rs": crateStore})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"src/store.rs": crateStoreChanged})
	r.commit("feature")
	c := startClient(t)

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, got.Error, "%+v", got.Error)
	type node struct {
		ID     string `json:"id"`
		Short  string `json:"short"`
		Kind   string `json:"kind"`
		Status string `json:"status"`
	}
	var opened struct {
		Files []struct {
			Path     string `json:"path"`
			Language string `json:"language"`
		} `json:"files"`
		Nodes []node `json:"nodes"`
	}
	require.NoError(t, json.Unmarshal(got.Result, &opened))
	require.Len(t, opened.Files, 1)
	assert.Equal(t, "rust", opened.Files[0].Language)
	assert.Equal(t, []node{
		{ID: "rust:src/store.User", Short: "User", Kind: "type", Status: "changed"},
		{ID: "rust:src/store.save", Short: "save", Kind: "function", Status: "changed"},
	}, opened.Nodes)

	notes := c.until("review/paths")
	assert.Equal(t, []string{"review/progress", "review/paths"}, methods(notes))
	batch := lastPaths(t, notes)
	require.Len(t, batch.Paths, 1)
	path := batch.Paths[0]
	assert.Equal(t, []string{"rust:src/lib.create"}, path.Entries, "the in-file test calling create is no entry point")
	assert.ElementsMatch(t, []string{"rust:src/store.save", "rust:src/store.User"}, path.Changes)
	var edges, tests []string
	for _, e := range path.Edges {
		edges = append(edges, fmt.Sprintf("%s>%s %s%v", e.From, e.To, e.Kind, e.Lines))
	}
	for _, tc := range path.Tests {
		tests = append(tests, fmt.Sprintf("%s>%s%v", tc.Test, tc.Calls, tc.Lines))
	}
	assert.ElementsMatch(t, []string{
		"rust:src/lib.create>rust:src/store.save call[4]",
		"rust:src/store.save>rust:src/store.User use[5]",
		"rust:src/lib.create>rust:src/store.User use[4]",
	}, edges)
	assert.Equal(t, []string{"rust:src/lib.tests.creates>rust:src/lib.create[11]"}, tests)
}

// One file can define a function once for each cfg. rust-analyzer knows the
// one that is on.
func TestReviewPaths_RustFunctionDefinedTwice(t *testing.T) {
	t.Parallel()
	const lib = `#[cfg(not(windows))]
fn set(x: i32) -> i32 { x }

#[cfg(windows)]
fn set(x: i32) -> i32 { x }

pub fn using() -> i32 { set(1) }
`
	r := newRepo(t)
	r.write(map[string]string{"Cargo.toml": crateToml, "src/lib.rs": lib})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"src/lib.rs": strings.ReplaceAll(lib, "{ x }", "{ x + 1 }")})
	r.commit("feature")
	c := startClient(t)
	openShop(t, c, r)

	batch := lastPaths(t, c.until("review/paths"))

	require.Len(t, batch.Paths, 1)
	assert.Equal(t, []string{"rust:src/lib.using"}, batch.Paths[0].Entries)
	assert.Equal(t, []string{"rust:src/lib.set@cfg(not(windows))"}, batch.Paths[0].Changes)
	assert.Equal(t, []string{"rust:src/lib.set@cfg(windows)"}, batch.NotInBuild)
}
