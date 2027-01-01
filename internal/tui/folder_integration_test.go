//go:build integration

package tui_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// edit replaces old in the shop's code, as an agent would, without a commit.
func edit(t *testing.T, repo, old, now string) {
	t.Helper()
	path := filepath.Join(repo, "shop.go")
	text, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(text), old)
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(text), old, now, 1)), 0o600))
}

func TestFolder_FollowsEditsAndSendsToTheAgent(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	edit(t, repo, "sum/10", "sum/20")
	db := sharedInbox(t)
	s := session{said: make(chan tui.SessionMessage, 4), answers: make(chan error, 4)}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Folder: repo, Shared: true, Discuss: s.discuss,
	})
	waitForAll(t, tm, "uncommitted changes", "1 path through the change")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/20")
	tm.Send(runes("}"))
	tm.Send(runes("c"))
	tm.Send(runes("q"))
	waitForText(t, tm, "question comment")
	tm.Type("why 20")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● your question · line")

	edit(t, repo, "sum/20", "sum/25")
	waitForText(t, tm, "sum + sum/25")

	tm.Send(runes("-"))
	tm.Send(runes("S"))
	waitForText(t, tm, "┏━ comments  1 of 1 comment")
	tm.Send(runes("S"))
	m := s.next(t)
	s.answers <- nil
	waitForText(t, tm, "sent · comment · 1 comment")
	quit(t, tm)

	assert.Zero(t, m.Pull)
	assert.Equal(t, "uncommitted changes", m.Title)
	assert.Contains(t, m.Material, "why 20")
	assert.True(t, m.OthersMayRead, "whoever reads the session reads its folder's changes too")
	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "worktree", "feature"))
	require.NoError(t, err)
	require.Len(t, st.Comments, 1)
	assert.True(t, st.Comments[0].Sent)
}

func TestFolder_GwShowsTheWholeBranch(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	edit(t, repo, "sum/10", "sum/20")
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Folder: repo})
	waitForText(t, tm, "uncommitted changes")

	tm.Type("gw")
	waitForText(t, tm, "feature against main")
	tm.Type("gw")
	waitForText(t, tm, "uncommitted changes")
	quit(t, tm)
}

func TestFolder_AtTheStart(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(t *testing.T) string
		want  string
	}{
		{name: "everything is committed", setup: shopRepo, want: "feature against main"},
		{name: "nothing differs from main", setup: func(t *testing.T) string {
			t.Helper()
			repo := shopRepo(t)
			out, err := exec.Command("git", "-C", repo, "checkout", "-q", "main").CombinedOutput()
			require.NoError(t, err, "%s", out)
			return repo
		}, want: "Nothing here differs from main"},
		{name: "not a repository", setup: func(t *testing.T) string { t.Helper(); return t.TempDir() }, want: "Add tax"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Folder: tt.setup(t), Store: sharedInbox(t),
			})
			waitForText(t, tm, tt.want)
			view := quit(t, tm)
			assert.NotContains(t, view, "couldn't")
		})
	}
}
