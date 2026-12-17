package tui_test

import (
	"context"
	"io"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail/internal/tui"
)

// runTypeReview opens typeServer's review on the workbench, at 120 by 40.
func runTypeReview(t *testing.T) *teatest.TestModel {
	t.Helper()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		typeServer(t, toServer, fromServer)
	}()
	app := tui.New(context.Background(), toApp, fromApp, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: "/src/app", Base: "main", Head: "feature"},
	})
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	tm := teatest.NewTestModel(t, app, teatest.WithInitialTermSize(120, 40))
	waitForText(t, tm, "1 path through the change")
	return tm
}

func TestWorkbench_RailListsThreadsCommitsAndSend(t *testing.T) {
	t.Parallel()
	tm := runTypeReview(t)

	view := ansi.Strip(quit(t, tm))

	assert.Regexp(t, `threads +—`, view, "the review has no pull request, so no threads")
	assert.Regexp(t, `commits +1`, view)
	assert.Regexp(t, `send +0 drafts`, view)
}

func TestWorkbench_PaneKeysFocusThePaneAndEscReturnsToTheRail(t *testing.T) {
	t.Parallel()
	tm := runTypeReview(t)
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "step 3/3")

	tm.Send(runes("T"))
	waitForText(t, tm, "› review › threads")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "review  ⏎ open")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "▸ threads", "the rail's cursor stays on threads")
}

func TestWorkbench_HFoldsThePath(t *testing.T) {
	t.Parallel()
	tm := runTypeReview(t)
	for range 4 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("za"))
	waitForText(t, tm, "changed types: Server")

	tm.Send(runes("h"))
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "changed types: Server")
}
