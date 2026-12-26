//go:build integration

package tui_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// pageOf quits the app and returns the last page it draws.
func pageOf(t *testing.T, tm *teatest.TestModel) tui.Page {
	t.Helper()
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	page, ok := tm.FinalModel(t, teatest.WithFinalTimeout(waitFor)).(webPage)
	require.True(t, ok)
	return page.Page()
}

func boxNamed(t *testing.T, p tui.Page, name string) tui.PageBox {
	t.Helper()
	for _, c := range p.Columns {
		for _, b := range c.Boxes {
			if b.Name == name {
				return b
			}
		}
	}
	require.Fail(t, "no such box", name)
	return tui.PageBox{}
}

// rowWith is the box's row that contains text in either half.
func rowWith(t *testing.T, b tui.PageBox, text string) (int, tui.PageRow) {
	t.Helper()
	var all []string
	for i, r := range b.Rows {
		line := spansText(r.Spans) + " " + spansText(r.Other)
		if strings.Contains(line, text) {
			return i, r
		}
		all = append(all, line)
	}
	require.Failf(t, "no such row", "%q in\n%s", text, strings.Join(all, "\n"))
	return 0, tui.PageRow{}
}

func pageShop(t *testing.T, opts tui.Options) *teatest.TestModel {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	agent := func(context.Context, config.AI, string) (string, error) {
		return `{"overview": "Total adds tax.", "findings": [{"severity": "question", "path": "shop.go", "line": 14, "text": "Should tax round down?"}]}`, nil
	}
	opts.Version, opts.Page, opts.Store, opts.Agent = "test", true, db, agent
	opts.Config = config.Config{AI: config.AI{Agent: config.AgentClaude}}
	opts.Review = &tui.Review{Repo: shopRepo(t), Base: "main", Head: "feature"}
	tm := run(t, opts)
	waitForText(t, tm, "1 path through the change")
	return tm
}

func TestPage_ReviewKeepsTheTreeBesideTheDiff(t *testing.T) {
	t.Parallel()
	tm := pageShop(t, tui.Options{})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")

	p := pageOf(t, tm)

	require.Len(t, p.Columns, 2)
	assert.Equal(t, []string{"inbox", "review", "settings"}, p.Head.Tabs)
	rowWith(t, boxNamed(t, p, "review"), "Total")
	diff := boxNamed(t, p, "diff")
	assert.True(t, diff.Focused)
	assert.Contains(t, diff.Title, "Total")
	assert.Equal(t, -1, diff.Selected)
	_, added := rowWith(t, diff, "sum + sum/10")
	assert.NotContains(t, spansText(added.Spans), "│", "the page draws its own edges")
	for _, b := range []tui.PageBox{boxNamed(t, p, "review"), diff} {
		for _, r := range b.Rows {
			assert.NotContains(t, spansText(r.Spans), "\x1b", "a row holds text, not a terminal's sequences")
		}
	}
}

func TestPage_ANarrowPageKeepsTheTreeAboveTheDiff(t *testing.T) {
	t.Parallel()
	tm := pageShop(t, tui.Options{})
	tm.Send(tea.WindowSizeMsg{Width: 72, Height: 44})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")

	p := pageOf(t, tm)

	require.Len(t, p.Columns, 1)
	rowWith(t, boxNamed(t, p, "review"), "files no path reaches")
	rowWith(t, boxNamed(t, p, "diff"), "sum + sum/10")
}

func TestPage_SideBySideHasTwoHalves(t *testing.T) {
	t.Parallel()
	tm := pageShop(t, tui.Options{})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(runes("t"))

	p := pageOf(t, tm)

	rowWith(t, boxNamed(t, p, "review"), "Total")
	_, row := rowWith(t, boxNamed(t, p, "diff"), "sum + sum/10")
	assert.Contains(t, spansText(row.Spans), "return sum")
	assert.NotContains(t, spansText(row.Spans), "sum/10")
	assert.Contains(t, spansText(row.Other), "return sum + sum/10")
}

func TestPage_CommentsSitUnderTheirLine(t *testing.T) {
	t.Parallel()
	tm := pageShop(t, tui.Options{})
	tm.Send(runes("a"))
	waitForText(t, tm, "1 open finding (?1)")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "Should tax round down?")
	tm.Send(runes("c"))
	tm.Send(runes("q"))
	waitForText(t, tm, "question comment")
	tm.Type("why a tenth")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "why a tenth")

	diff := boxNamed(t, pageOf(t, tm), "diff")

	deleted, _ := rowWith(t, diff, "return sum")
	mine, own := rowWith(t, diff, "why a tenth")
	ai, finding := rowWith(t, diff, "Should tax round down?")
	assert.Equal(t, "inline you", own.Kind)
	assert.Equal(t, "inline ai", finding.Kind)
	assert.Less(t, deleted, mine)
	assert.Less(t, mine, ai, "the finding is on the added line, after the deleted one")
}

func TestPage_AQuestionOpensUnderTheSelectedLines(t *testing.T) {
	t.Parallel()
	tm := pageShop(t, tui.Options{})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(runes("V"))
	tm.Send(runes("j"))
	tm.Send(runes("c"))
	tm.Send(runes("c"))
	waitForText(t, tm, "blocking comment")

	p := pageOf(t, tm)

	require.NotNil(t, p.Popup)
	line, _ := rowWith(t, boxNamed(t, p, "diff"), "sum + sum/10")
	assert.Equal(t, line, p.Popup.Under)
	assert.Contains(t, p.Popup.Title, "blocking comment")
}

func TestPage_TheMouseSelectsLines(t *testing.T) {
	t.Parallel()
	tm := pageShop(t, tui.Options{})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(tui.PageMouse{Did: "press", Box: 1, Row: 1, Cell: 12})
	tm.Send(tui.PageMouse{Did: "drag", Box: 1, Row: 3, Cell: 12})

	diff := boxNamed(t, pageOf(t, tm), "diff")

	assert.Equal(t, 3, diff.Selected)
}

func TestPage_CopiesTheSelectedLines(t *testing.T) {
	t.Parallel()
	copied := make(chan string, 1)
	tm := pageShop(t, tui.Options{Clipboard: func(_ context.Context, text string) error {
		copied <- text
		return nil
	}})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(runes("V"))
	tm.Send(runes("j"))
	tm.Send(runes("y"))

	diff := boxNamed(t, pageOf(t, tm), "diff")

	assert.Equal(t, "\treturn sum\n\treturn sum + sum/10", <-copied)
	assert.Equal(t, -1, diff.Selected, "copying ends the selection")
}

func TestPage_SendListsWhatIsLeft(t *testing.T) {
	t.Parallel()
	tm := pageShop(t, tui.Options{})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sum + sum/10")
	tm.Send(runes("c"))
	tm.Send(runes("q"))
	waitForText(t, tm, "question comment")
	tm.Type("why a tenth")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "why a tenth")
	tm.Send(runes("-"))
	tm.Send(runes("S"))
	waitForText(t, tm, "before you send")

	send := boxNamed(t, pageOf(t, tm), "send")

	comment, _ := rowWith(t, send, "why a tenth")
	code, _ := rowWith(t, send, "return sum")
	assert.Less(t, code, comment+3, "a comment shows the line it is on")
	rowWith(t, send, "before you send")
}
