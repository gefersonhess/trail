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
)

func TestReview_FunctionsBehindBuildConditions(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	for name, src := range map[string]string{
		"tax.go":     "//go:build !legacy\n\npackage shop\n\nfunc tax(sum int) int {\n\treturn sum / 10\n}\n",
		"tax_old.go": "//go:build legacy\n\npackage shop\n\nfunc tax(sum int) int {\n\treturn sum / 5\n}\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(src), 0o600))
	}
	out, err := exec.Command("git", "-C", repo, "add", ".").CombinedOutput()
	require.NoError(t, err, "%s", out)
	commitShop(t, repo, func(s string) string { return strings.Replace(s, "sum + sum/10", "sum + tax(sum)", 1) })
	m := settled(t, openShop(t, db, repo))
	assert.Regexp(t, `▸ not in this build +1`, m.screen())

	m.click(`▸ 1  `)
	assert.Contains(t, m.treeRow("tax"), "tax (!legacy)")

	m.click(`▸ not in this build`)
	assert.Contains(t, m.screen(), "tax_old.go")
	assert.Contains(t, m.screen(), "sum / 5")
}
