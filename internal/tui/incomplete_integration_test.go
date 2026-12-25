//go:build integration

package tui_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/tui"
)

func TestReview_SaysWhenCallersMayBeMissing(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	require.NoError(t, os.Mkdir(filepath.Join(repo, "tools"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "tools", "Tool.java"), []byte("class Tool {\n    void run() {}\n}\n"), 0o600))
	out, err := exec.Command("git", "-C", repo, "add", ".").CombinedOutput()
	require.NoError(t, err, "%s", out)
	commitShop(t, repo, func(s string) string { return strings.Replace(s, "sum + sum/10", "sum + sum/20", 1) })

	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "couldn't find every caller")
	m := settled(t, tm)

	assert.Contains(t, m.screen(), "no build file for tools/Tool.java")
	assert.Regexp(t, `▸ not in this build +1`, m.screen())
}
