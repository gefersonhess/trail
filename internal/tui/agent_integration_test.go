//go:build integration

package tui_test

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/tui"
)

// agentAsks is what the session's agent asks, and the answer it gets.
func agentAsks(t *testing.T, tm *teatest.TestModel, ask tui.AgentAsk) tui.AgentAnswer {
	t.Helper()
	got := make(chan tui.AgentAnswer, 1)
	ask.ID, ask.Answer = "1", func(a tui.AgentAnswer) { got <- a }
	tm.Send(ask)
	select {
	case a := <-got:
		assert.Equal(t, "1", a.ID)
		return a
	case <-time.After(waitFor):
		t.Fatal("the agent got no answer")
		return tui.AgentAnswer{}
	}
}

func suggestion(c ...tui.Suggestion) tui.AgentAsk {
	return tui.AgentAsk{Suggest: &tui.Suggestions{Review: "acme/shop#7", Comments: c}}
}

func TestAgent_ReadsTheReview(t *testing.T) {
	t.Parallel()
	tm, _ := runInSession(t, true)
	read := agentAsks(t, tm, tui.AgentAsk{Read: true})
	diff := agentAsks(t, tm, tui.AgentAsk{Diff: "shop.go"})
	quit(t, tm)

	assert.Empty(t, read.Error)
	for _, want := range []string{"Review name: acme/shop#7", "Checkout", "- shop.go", "does the tax round down?"} {
		assert.Contains(t, read.Text, want)
	}
	assert.Contains(t, diff.Text, "return sum + sum/10")
}

func TestAgent_GetsNoCodeItMayNotRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		aiAllowed bool
		ask       tui.AgentAsk
		want      string
	}{
		{name: "the host doesn't allow it", ask: tui.AgentAsk{Read: true}, want: "doesn't allow its code"},
		{name: "others can read the session", aiAllowed: true, ask: tui.AgentAsk{Diff: "shop.go", OthersCanRead: true}, want: "other people can read"},
		{
			name: "another review", aiAllowed: true, want: `Trail shows "acme/shop#7" now`,
			ask: tui.AgentAsk{Suggest: &tui.Suggestions{Review: "acme/shop#8"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm, _ := runInSession(t, tt.aiAllowed)
			got := agentAsks(t, tm, tt.ask)
			quit(t, tm)
			assert.Contains(t, got.Error, tt.want)
			assert.Empty(t, got.Text)
		})
	}
}

func TestAgent_SuggestionsWaitForTheReviewer(t *testing.T) {
	t.Parallel()
	const text = "This rounds down: is that what finance wants?"
	tests := []struct {
		name string
		key  tea.KeyMsg
		// then follows key once the screen shows until.
		until, says string
	}{
		{name: "keep", key: runes("y"), until: "kept as a draft", says: "● your question · line 14 · not sent"},
		{name: "edit", key: runes("e"), until: "question comment · shop.go:14"},
		{name: "discard", key: runes("n"), until: "no open findings"},
		{name: "keep talking", key: runes("i"), until: "about  "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm, _ := runInSession(t, true)
			got := agentAsks(t, tm, suggestion(
				tui.Suggestion{Path: "shop.go", Line: 14, Severity: "question", Text: text, Checked: "ran go test"},
				tui.Suggestion{Path: "shop.go", Line: 9000, Text: "beyond the end"},
				tui.Suggestion{Path: "nowhere.go", Line: 1, Text: "not in the change"},
			))
			require.Empty(t, got.Error)
			assert.Contains(t, got.Text, "1 comment shown to the reviewer")
			assert.Contains(t, got.Text, "Comment 2: shop.go has lines")
			assert.Contains(t, got.Text, `Comment 3: "nowhere.go" isn't a file of the change`)

			waitForText(t, tm, "1 suggestion from the agent")
			tm.Send(runes("A"))
			waitForAll(t, tm, text, "checked: ran go test")
			tm.Send(tt.key)
			waitForText(t, tm, tt.until)
			if tt.says != "" {
				tm.Send(enter)
				waitForText(t, tm, tt.says)
			}
			_ = tm.Quit()
		})
	}
}

func TestAgent_ADiscardedSuggestionDoesntComeBack(t *testing.T) {
	t.Parallel()
	tm, _ := runInSession(t, true)
	again := suggestion(tui.Suggestion{Path: "shop.go", Line: 14, Text: "Round up?"})
	agentAsks(t, tm, again)
	waitForText(t, tm, "1 suggestion from the agent")
	tm.Send(runes("A"))
	waitForText(t, tm, "Round up?")
	tm.Send(runes("n"))
	waitForText(t, tm, "no open findings")
	agentAsks(t, tm, again)
	tm.Send(tea.WindowSizeMsg{Width: 150, Height: 44})
	waitForText(t, tm, "no open findings")
	quit(t, tm)
}

func TestAgent_SuggestsAReply(t *testing.T) {
	t.Parallel()
	tm, _ := runInSession(t, true)
	bad := agentAsks(t, tm, suggestion(tui.Suggestion{Thread: "none", Text: "Yes."}))
	assert.Contains(t, bad.Text, `no thread "none"`)
	quit(t, tm)
}
