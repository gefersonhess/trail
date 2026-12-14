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

// shopRepo is a Go module whose feature branch changes Total, which Checkout
// calls, so gopls finds one path: Checkout to Total.
func shopRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	}
	write := func(name, text string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	git("init", "-q", "-b", "main")
	write("go.mod", "module example.com/shop\n\ngo 1.22\n")
	write("shop.go", `package shop

// Checkout charges for the items.
func Checkout(items []int) int {
	return Total(items)
}

// Total adds the items up.
func Total(items []int) int {
	sum := 0
	for _, i := range items {
		sum += i
	}
	return sum
}
`)
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "feature")
	write("shop.go", `package shop

// Checkout charges for the items.
func Checkout(items []int) int {
	return Total(items)
}

// Total adds the items up, with tax.
func Total(items []int) int {
	sum := 0
	for _, i := range items {
		sum += i
	}
	return sum + sum/10
}
`)
	git("commit", "-q", "-am", "feature")
	return dir
}

func TestReview_CommentAndSend(t *testing.T) {
	t.Parallel()
	repo := shopRepo(t)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(runes("K"))
	waitForText(t, tm, "j k scroll")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.Send(runes("c"))
	tm.Send(runes("q"))
	waitForText(t, tm, "question comment")
	tm.Type("does the tax round down")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "● question")
	tm.Send(runes("-"))
	tm.Send(runes("S"))
	waitForText(t, tm, "send the review")
	view := quit(t, tm)

	assert.Contains(t, view, "☑ question")
	assert.Contains(t, view, "does the tax round down")
	st, err := db.ReviewState(context.Background(), store.LocalKey(repo, "main", "feature"))
	require.NoError(t, err)
	require.Len(t, st.Comments, 1)
	assert.Equal(t, store.KindQuestion, st.Comments[0].Kind)
	assert.Equal(t, "shop.go", st.Comments[0].Path)
	assert.Equal(t, store.SideBase, st.Comments[0].Side, "the first change is the deleted line")
	assert.Equal(t, 14, st.Comments[0].Line)
	assert.NotEmpty(t, st.Seen, "the change was on screen, so its hunk is seen")
}
