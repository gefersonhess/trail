//go:build integration

package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const setOne = "package dup\n\nfunc set(x int) int { return x }\n"

func conditionsRepo(t *testing.T, base, head map[string]string) *repo {
	t.Helper()
	r := newRepo(t)
	base["go.mod"] = "module example.com/dup\n\ngo 1.22\n"
	base["use.go"] = "package dup\n\nfunc Use() int { return set(1) }\n"
	r.write(base)
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(head)
	r.commit("feature")
	return r
}

// Two files can define one function behind opposite build conditions. Each is
// a change of its own, and the path goes to the one the build has.
func TestReviewPaths_FunctionDefinedTwice(t *testing.T) {
	t.Parallel()
	const changed = "package dup\n\nfunc set(x int) int { return x + 1 }\n"
	r := conditionsRepo(t,
		map[string]string{"a.go": "//go:build !legacy\n\n" + setOne, "b.go": "//go:build legacy\n\n" + setOne},
		map[string]string{"a.go": "//go:build !legacy\n\n" + changed, "b.go": "//go:build legacy\n\n" + changed})
	c := startClient(t)
	openShop(t, c, r)

	batch := lastPaths(t, c.until("review/paths"))

	require.Len(t, batch.Paths, 1)
	assert.Equal(t, []string{"go:dup.Use"}, batch.Paths[0].Entries)
	assert.Equal(t, []string{"go:dup.set@a.go"}, batch.Paths[0].Changes)
	assert.Equal(t, []string{"go:dup.set@b.go"}, batch.NotInBuild)
}

// A change to nothing but code the build leaves out still finishes.
func TestReviewPaths_OnlyOutsideTheBuild(t *testing.T) {
	t.Parallel()
	r := conditionsRepo(t,
		map[string]string{"a.go": setOne, "old.go": "//go:build legacy\n\npackage dup\n\ntype Old int\n\nfunc old() {}\n"},
		map[string]string{"old.go": "//go:build legacy\n\npackage dup\n\ntype Old int64\n\nfunc old() { old() }\n"})
	c := startClient(t)
	openShop(t, c, r)

	batch := lastPaths(t, c.until("review/paths"))

	assert.Empty(t, batch.Paths)
	assert.ElementsMatch(t, []string{"go:dup.Old@old.go", "go:dup.old@old.go"}, batch.NotInBuild)
}

// The same function for two systems is called in the build of each.
func TestReviewPaths_FunctionForEachSystem(t *testing.T) {
	t.Parallel()
	const changed = "package dup\n\nfunc set(x int) int { return x + 1 }\n"
	r := conditionsRepo(t,
		map[string]string{"set_linux.go": setOne, "set_darwin.go": setOne, "set_windows.go": setOne},
		map[string]string{"set_linux.go": changed, "set_windows.go": changed})
	c := startClient(t)
	openShop(t, c, r)

	batch := lastPaths(t, c.until("review/paths"))

	require.Len(t, batch.Paths, 1)
	assert.Equal(t, []string{"go:dup.Use"}, batch.Paths[0].Entries)
	assert.ElementsMatch(t, []string{"go:dup.set@set_linux.go", "go:dup.set@set_windows.go"}, batch.Paths[0].Changes)
	assert.Empty(t, batch.NotInBuild)
}
