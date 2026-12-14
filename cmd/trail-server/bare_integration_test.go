//go:build integration

package main_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// trail watch keeps bare clones; a review there must see what it sees in the
// working copy, paths included.
func TestReviewOpen_BareClone(t *testing.T) {
	t.Parallel()
	r, _, _ := forked(t)
	bare := filepath.Join(t.TempDir(), "api.git")
	out, err := exec.Command("git", "clone", "-q", "--bare", r.dir, bare).CombinedOutput()
	require.NoError(t, err, "%s", out)

	open := func(dir string) (json.RawMessage, pathsBatch) {
		t.Helper()
		c := startClient(t)
		got := c.call(open(1, map[string]any{"repo": map[string]string{"path": dir}, "base": "main", "head": "feature"}))
		require.Nil(t, got.Error, "%+v", got.Error)
		return got.Result, lastPaths(t, c.until("review/paths"))
	}
	work, workPaths := open(r.dir)
	clone, clonePaths := open(bare)

	assert.JSONEq(t, string(work), string(clone))
	assert.Equal(t, workPaths, clonePaths)
	assert.NotEmpty(t, clonePaths.Paths, "gopls found the paths in the bare clone's export")
}

func TestReviewOpen_InsideABareClone(t *testing.T) {
	t.Parallel()
	r, _, _ := forked(t)
	bare := filepath.Join(t.TempDir(), "api.git")
	out, err := exec.Command("git", "clone", "-q", "--bare", r.dir, bare).CombinedOutput()
	require.NoError(t, err, "%s", out)

	got := startClient(t).call(open(1, map[string]any{"repo": map[string]string{"path": filepath.Join(bare, "refs")}, "base": "main", "head": "feature"}))

	require.Nil(t, got.Error, "a directory inside the bare repository finds it too: %+v", got.Error)
}
