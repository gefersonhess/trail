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
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

func notesStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	return db
}

func openShop(t *testing.T, db *store.Store, repo string) *teatest.TestModel {
	t.Helper()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	return tm
}

func savedState(t *testing.T, db *store.Store, repo string) store.ReviewState {
	t.Helper()
	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "main", "feature"))
	require.NoError(t, err)
	return st
}

func keys(tm *teatest.TestModel, ks ...string) {
	for _, k := range ks {
		tm.Send(runes(k))
	}
}

// commitShop rewrites shop.go on the feature branch, as a push would.
func commitShop(t *testing.T, repo string, edit func(string) string) {
	t.Helper()
	path := filepath.Join(repo, "shop.go")
	old, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(edit(string(old))), 0o600))
	cmd := exec.Command("git", "-C", repo, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-qam", "again")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}

func TestReview_NoteIsKeptAndNeverSent(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	tm := openShop(t, db, repo)
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	keys(tm, "g", "n")
	waitForText(t, tm, "only you see it")
	tm.Type("ask about rounding")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlY})
	waitForText(t, tm, "a note is never posted")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "✎ note · line 14")
	keys(tm, "-", "S")
	waitForText(t, tm, "no comments")
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "ask about rounding", "the send pane doesn't offer notes")
	st := savedState(t, db, repo)
	assert.Empty(t, st.Comments)
	require.Len(t, st.Notes, 1)
	assert.Equal(t, "ask about rounding", st.Notes[0].Body)
	assert.Equal(t, "shop.go", st.Notes[0].Path)

	tm = openShop(t, db, repo)
	view = ansi.Strip(quit(t, tm))
	assert.Contains(t, view, "✎ NOTES", "the overview lists it")
	assert.Contains(t, view, "shop.go · line")
	assert.Contains(t, view, "ask about rounding")
}

func TestReview_NoteIsEditedAndDeleted(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	tm := openShop(t, db, repo)
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	keys(tm, "g", "n")
	waitForText(t, tm, "only you see it")
	tm.Type("first")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "✎ note · line 14")
	keys(tm, "g", "n")
	waitForText(t, tm, "only you see it")
	tm.Type(" second")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "first second")
	keys(tm, "g", "n")
	waitForText(t, tm, "only you see it")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlU})
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "note deleted")
	quit(t, tm)

	assert.Empty(t, savedState(t, db, repo).Notes)
}

func TestReview_NoteFollowsItsLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(string) string
		want string
	}{
		{
			name: "lines added above move it",
			edit: func(s string) string {
				return strings.Replace(s, "package shop\n", "package shop\n\n// One.\n// Two.\n", 1)
			},
			want: "✎ note · lines 16-17 ",
		},
		{
			name: "a rewritten line leaves it where it was",
			edit: func(s string) string { return strings.Replace(s, "sum + sum/10", "sum * 11 / 10", 1) },
			want: "✎ note · lines 13-14 · its line changed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo, db := shopRepo(t), notesStore(t)
			require.NoError(t, db.SaveReviewState(context.Background(), store.LocalKey(repo, "main", "feature"), store.ReviewState{
				Notes: []store.Note{{
					ID: "n1", Path: "shop.go", Side: store.SideHead, Line: 13, EndLine: 14,
					Anchor: "return sum + sum/10", Body: "ask about rounding",
				}},
			}))
			commitShop(t, repo, tt.edit)
			tm := openShop(t, db, repo)
			tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
			waitForText(t, tm, tt.want)
			quit(t, tm)
		})
	}
}

func TestReview_NoteOnASelection(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	tm := openShop(t, db, repo)
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	keys(tm, "k", "V", "k", "g", "n")
	waitForText(t, tm, "only you see it")
	tm.Type("the loop")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "✎ note · lines 12-13")
	quit(t, tm)

	st := savedState(t, db, repo)
	require.Len(t, st.Notes, 1)
	assert.Equal(t, 12, st.Notes[0].Line)
	assert.Equal(t, 13, st.Notes[0].EndLine)
	assert.Equal(t, "}", st.Notes[0].Anchor)
}
