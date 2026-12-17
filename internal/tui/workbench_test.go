package tui_test

import (
	"context"
	"io"
	"strings"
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
	return runTypeReviewUntil(t, "1 path through the change")
}

// runTypeReviewUntil is runTypeReview, waiting until the screen has shown
// every one of texts.
func runTypeReviewUntil(t *testing.T, texts ...string) *teatest.TestModel {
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
	waitForAll(t, tm, texts...)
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
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("za"))
	waitForText(t, tm, "changed types: Server")

	tm.Send(runes("h"))
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "changed types: Server")
}

// ctrl+d and ctrl+u scroll the preview from the rail, so the preview says
// so; a diff beside the rail doesn't scroll with them, so it doesn't.
func TestWorkbench_PreviewNamesItsScrollKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		keys    []tea.KeyMsg
		waitFor string
		want    bool
	}{
		{name: "the overview", want: true},
		{name: "a diff", keys: []tea.KeyMsg{runes("G")}, waitFor: "step ", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := runTypeReview(t)
			for _, k := range tt.keys {
				tm.Send(k)
			}
			if tt.waitFor != "" {
				waitForText(t, tm, tt.waitFor)
			}
			view := ansi.Strip(quit(t, tm))

			if tt.want {
				assert.Contains(t, view, "╰─ ctrl+d/u scroll · { } section ─")
			} else {
				assert.NotContains(t, view, "ctrl+d/u scroll")
			}
		})
	}
}

// The overview sets each section apart under a header of its own, the public
// API and dependencies first, and } and { jump between them: the section
// lands on the pane's first row.
func TestWorkbench_OverviewSections(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys string
		top  string
	}{
		{name: "no jump", keys: "", top: "scope  all 1 commit"},
		{name: "} goes to the first section", keys: "}", top: "── ⇄ PUBLIC API"},
		{name: "} twice goes to the second", keys: "}}", top: "── ⧉ DEPENDENCIES"},
		{name: "} past the last stays", keys: "}}}", top: "── ⧉ DEPENDENCIES"},
		{name: "{ goes back", keys: "}}{", top: "── ⇄ PUBLIC API"},
		{name: "{ from the first section goes to the top", keys: "}{", top: "scope  all 1 commit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := runTypeReviewUntil(t, "1 path through the change", "DEPENDENCIES")
			for _, k := range tt.keys {
				tm.Send(runes(string(k)))
			}
			view := ansi.Strip(quit(t, tm))

			lines := strings.Split(view, "\n")
			assert.Contains(t, lines[2], tt.top, "the pane's first row")
			if tt.keys == "" {
				assert.Less(t, strings.Index(view, "⇄ PUBLIC API"), strings.Index(view, "⧉ DEPENDENCIES"))
			}
		})
	}
}
