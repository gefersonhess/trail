//go:build integration

package tui_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
)

// treeRow is name's row in the rail, up to the rail's edge.
func (m mouse) treeRow(name string) string {
	m.t.Helper()
	row := regexp.MustCompile(`(?m)^[│┃]([^│┃]*[├└ ]+[○●▶] ` + name + `\b[^│┃]*)[│┃]`).FindStringSubmatch(m.screen())
	require.NotNil(m.t, row, "%s", m.screen())
	return strings.TrimSpace(row[1])
}

func TestReview_TreeMarksFunctionsWithFindings(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	commitShop(t, repo, func(s string) string {
		return strings.Replace(s, "sum + sum/10", "sum + tax(sum)", 1) +
			"\nfunc tax(sum int) int {\n\treturn sum / 10\n}\n"
	})
	require.NoError(t, db.SaveReviewState(context.Background(), store.LocalKey(repo, "main", "feature"), store.ReviewState{
		AI: &store.AIAnswer{Findings: []store.Finding{
			{ID: "f1", Severity: store.KindQuestion, Path: "shop.go", Line: 18, Text: "Does it round down?"},
		}},
	}))
	m := settled(t, openShop(t, db, repo))
	m.click(`▸ 1  Total`)

	assert.Contains(t, m.treeRow("tax"), "◆")
	assert.NotContains(t, m.treeRow("Total"), "◆", "only the function the finding is on")

	m.keys(runes("A"), runes("n"))
	m.keys(tea.KeyMsg{Type: tea.KeyEsc})
	assert.NotContains(t, m.treeRow("tax"), "◆", "a dismissed finding needs nothing more")
}
