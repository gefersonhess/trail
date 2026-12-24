//go:build integration

package tui_test

import (
	"context"
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
)

func TestMouse_Threads(t *testing.T) {
	t.Parallel()
	tm, gh := runThreads(t)
	m := settled(t, tm)

	m.click(`does the tax round`)
	m.keys(runes("y"))
	assert.Equal(t, []string{"**question**: does the tax round down?"}, gh.clipboard(), "y copies the comment clicked")

	m.drag(`alice · Jan`, `yes, on purpose`)
	assert.Contains(t, m.screen(), "lines selected")

	m.click(`shop\.go:14 +alice`)
	assert.NotContains(t, m.screen(), "lines selected", "the list takes the focus back")
	m.doubleClick(`shop\.go:14 +alice`)
	assert.Contains(t, statusLine(m.m.View()), " diff", "two clicks open the line")
}

func TestMouse_SendChecksTheBox(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	key := store.LocalKey(repo, "main", "feature")
	var comments []store.Comment
	for i := range 3 {
		comments = append(comments, store.Comment{ID: fmt.Sprint(i), Path: "shop.go", Side: store.SideHead, Line: 14, Kind: store.KindNit, Body: fmt.Sprintf("nit %d", i)})
	}
	require.NoError(t, db.SaveReviewState(context.Background(), key, store.ReviewState{Comments: comments}))
	tm := openShop(t, db, repo)
	tm.Send(runes("S"))
	waitForText(t, tm, "3 of 3 comments")
	m := settled(t, tm)

	m.click(`☑ nit .*nit 1`)
	assert.Contains(t, m.screen(), "2 of 3 comments")
	assert.Regexp(t, `☐ nit .*nit 1`, m.screen())
	m.click(`nit 2`)
	assert.Contains(t, m.screen(), "2 of 3 comments", "elsewhere on the row only selects")
	m.keys(runes("d"), runes("y"))
	assert.NotContains(t, m.screen(), "nit 2")
	assert.Contains(t, m.screen(), "nit 1")

	m.click(`overview`)
	m.keys(tea.KeyMsg{Type: tea.KeyDown})
	assert.Contains(t, statusLine(m.m.View()), " review")
}

func TestMouse_Discussion(t *testing.T) {
	t.Parallel()
	tm, _ := runDiscussion(t, &discussionGitHub{})
	m := settled(t, tm)

	m.click(`● erin`)
	assert.Contains(t, m.screen(), "Who writes the changelog?")
	assert.Contains(t, statusLine(m.m.View()), " discussion")
	m.click(`○ alice`)
	assert.Contains(t, m.screen(), "Thursday works.")

	m.drag(`bo · Jan`, `Thursday works`)
	assert.Contains(t, statusLine(m.m.View()), " thread")
	m.keys(runes("c"))
	assert.Contains(t, m.screen(), "> Thursday works.", "c quotes what was dragged over")
	m.keys(tea.KeyMsg{Type: tea.KeyEsc}, runes("q"))

	m.click(`overview`)
	m.click(`We want 4\.2 out`)
	assert.Contains(t, statusLine(m.m.View()), " body")
}
