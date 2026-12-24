//go:build integration

package tui_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/tui"
)

func TestApp_Review(t *testing.T) {
	t.Parallel()
	repo := forkedRepo(t)
	tm := run(t, tui.Options{
		Theme:   themeNamed(t, "solarized-dark"),
		Version: "test",
		Review:  &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForAll(t, tm, "0 paths through the change", "commits                  1")

	view := quit(t, tm)

	golden.RequireEqual(t, []byte(view))
}

func TestApp_ReviewErrors(t *testing.T) {
	t.Parallel()
	repo := forkedRepo(t)
	tests := []struct {
		name   string
		review tui.Review
		want   string
	}{
		{name: "unknown head", review: tui.Review{Repo: repo, Base: "main", Head: "nothing"}, want: "head not found: nothing"},
		{name: "not a repository", review: tui.Review{Repo: t.TempDir(), Base: "main", Head: "feature"}, want: "not a git repository"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Review: &tt.review})
			waitForText(t, tm, tt.want)

			view := quit(t, tm)

			assert.Contains(t, view, tt.want)
			assert.Contains(t, view, "couldn't open the review")
			assert.NotContains(t, view, "opening")
		})
	}
}

// forkedRepo is a repository whose feature branch changes one line of a
// README. Fixed names and dates make the commit ids the same on every run.
func forkedRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_DATE=2026-12-01T10:00:00Z", "GIT_COMMITTER_DATE=2026-12-01T10:00:00Z")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	}
	write := func(text string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte(text), 0o600))
	}
	git("init", "-q", "-b", "main")
	write("one\n")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write("two\n")
	git("commit", "-q", "-am", "feature")
	return dir
}
