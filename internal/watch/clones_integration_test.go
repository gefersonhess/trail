//go:build integration

package watch_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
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

// A push that changes nothing of a pull request leaves it done; one that does
// brings it back.
func TestPoll_AQuietPushStaysDone(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	remote := t.TempDir()
	out, err := exec.Command("git", "init", "-q", "--bare", remote).CombinedOutput()
	require.NoError(t, err, "%s", out)
	const answered = `{"data": {"viewer": {"login": "me"}, "rateLimit": {"remaining": 4000, "resetAt": "2026-12-12T10:00:00Z"},
		"repository": {"pullRequests": {"nodes": [{"number": 1, "title": "Tax", "author": {"login": "marta"}, "headRefOid": %q, "updatedAt": %q,
		"reviewRequests": {"nodes": []}, "reviews": {"nodes": []}, "reviewThreads": {"nodes": []}, "commits": {"nodes": []},
		"closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}}]}}}}`
	poll := func(head string, updated time.Time) store.Pull {
		t.Helper()
		w := &watch.Watcher{
			Store: db, Forge: fakeGitHub(t, 200, fmt.Sprintf(answered, head, updated.Format(time.RFC3339))),
			Token:  func(string) forge.Token { return func(context.Context) (string, error) { return "t", nil } },
			Clones: &watch.Clones{Root: t.TempDir(), Remote: func(string, string) string { return remote }},
			SameChange: func(_ context.Context, _, _, before, after string) (bool, error) {
				return before == "a1" && after == "a2", nil
			},
		}
		_, err := w.Poll(ctx, config.Inbox{}, config.Host{Name: "h", Repos: []config.Repo{{Name: "o/r"}}})
		require.NoError(t, err)
		pulls, err := db.Pulls(ctx)
		require.NoError(t, err)
		require.Len(t, pulls, 1)
		return pulls[0]
	}
	soon := time.Now().Add(time.Hour)

	poll("a1", time.Now().Add(-time.Hour))
	require.NoError(t, db.MarkSeen(ctx, "h", "o/r", 1, "a1"))
	poll("a1", time.Now().Add(-time.Hour))
	require.NoError(t, db.MarkDone(ctx, "h", "o/r", 1, true))
	assert.True(t, poll("a2", soon).Done, "it merged main")
	assert.True(t, poll("a2", soon).Done, "and nothing happened since")
	assert.False(t, poll("a2", soon.Add(time.Hour)).Done, "someone said something")
	assert.False(t, poll("a3", soon.Add(2*time.Hour)).Done, "a real change")
}
