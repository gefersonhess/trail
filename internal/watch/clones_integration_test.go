//go:build integration

package watch_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/watch"
)

func TestClones_Update(t *testing.T) {
	t.Parallel()
	remote := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", remote, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(remote, "a"), []byte("1\n"), 0o600))
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	git("update-ref", "refs/pull/7/head", "HEAD")
	clones := watch.Clones{Root: t.TempDir(), Remote: func(string, string) string { return remote }}

	require.NoError(t, clones.Update(context.Background(), "github.acme.internal", "accounts/api", "secret"))
	require.NoError(t, os.WriteFile(filepath.Join(remote, "a"), []byte("2\n"), 0o600))
	git("commit", "-q", "-am", "two")
	head := git("rev-parse", "HEAD")
	require.NoError(t, clones.Update(context.Background(), "github.acme.internal", "accounts/api", "secret"))

	dir := clones.Path("github.acme.internal", "accounts/api")
	assert.Equal(t, filepath.Join(clones.Root, "github.acme.internal", "accounts", "api.git"), dir)
	out, err := exec.Command("git", "-C", dir, "rev-parse", "main", "refs/pull/7/head").Output()
	require.NoError(t, err)
	lines := strings.Fields(string(out))
	require.Len(t, lines, 2)
	assert.Equal(t, head, lines[0], "a new push is fetched")
	config, err := os.ReadFile(filepath.Join(dir, "config"))
	require.NoError(t, err)
	assert.NotContains(t, string(config), "secret", "the token is never written down")
}

func TestClones_UpdateFails(t *testing.T) {
	t.Parallel()
	clones := watch.Clones{Root: t.TempDir(), Remote: func(string, string) string { return filepath.Join(os.TempDir(), "no-such-repo-secret") }}

	err := clones.Update(context.Background(), "h", "o/r", "no-such-repo-secret")

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "no-such-repo-secret", "the token is masked even where git repeats it")
}
