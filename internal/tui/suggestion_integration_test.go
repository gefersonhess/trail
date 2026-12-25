//go:build integration

package tui_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

var (
	ctrlG = tea.KeyMsg{Type: tea.KeyCtrlG}
	ctrlS = tea.KeyMsg{Type: tea.KeyCtrlS}
)

type sentReview struct {
	Body     string `json:"body"`
	Comments []struct {
		Line      int    `json:"line"`
		StartLine int    `json:"start_line"`
		Side      string `json:"side"`
		Body      string `json:"body"`
	} `json:"comments"`
}

func typed(text string) []tea.KeyMsg {
	var out []tea.KeyMsg
	for _, r := range text {
		out = append(out, runes(string(r)))
	}
	return out
}

// shopPull opens the shop's change as a pull request, on the line that
// returns the total.
func shopPull(t *testing.T, repo string, db *store.Store, gh *fakeGitHub) mouse {
	t.Helper()
	srv := gh.serve(t)
	client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "token", nil }, srv.Client())
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Clipboard: gh.copy,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature", Pull: &tui.PullRef{Host: "h", Repo: "o/shop", Number: 7}},
		Forge:  func(string) *forge.Client { return client },
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("1"))
	waitForText(t, tm, "return sum + sum/10")
	return settled(t, tm)
}

func (g *fakeGitHub) sent(t *testing.T) sentReview {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	require.Len(t, g.reviews, 1)
	var out sentReview
	require.NoError(t, json.Unmarshal([]byte(g.reviews[0]), &out))
	return out
}

func TestSuggestion_SentAsWritten(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{}
	m := shopPull(t, shopRepo(t), notesStore(t), gh)
	m.click(`return sum \+ sum/10`)
	m.keys(runes("V"), runes("k"), runes("k"), runes("c"), runes("q"))
	m.keys(typed("round up?")...)

	m.keys(ctrlG)
	assert.Contains(t, m.screen(), "```suggestion")
	m.keys(runes("j"))
	m.keys(typed("A + 1")...)
	m.keys(ctrlS)
	assert.Regexp(t, `│ suggestion +│`, m.screen(), "the comment under its line")
	m.keys(runes("S"), runes("y"), runes("S"))

	want := "**question**: round up?\n```suggestion\n\t}\n\treturn sum + sum/10 + 1\n```"
	sent := gh.sent(t)
	require.Len(t, sent.Comments, 1)
	assert.Equal(t, want, sent.Comments[0].Body)
	assert.Equal(t, 13, sent.Comments[0].StartLine)
	assert.Equal(t, 14, sent.Comments[0].Line)
	assert.Equal(t, "RIGHT", sent.Comments[0].Side)
	require.NotEmpty(t, gh.clipboard())
	assert.Contains(t, gh.clipboard()[len(gh.clipboard())-1], want, "y copies the block as it is")
}

// GitHub reads a suggestion only from a fence that starts its line.
func TestSuggestion_AloneInAComment(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{}
	m := shopPull(t, shopRepo(t), notesStore(t), gh)
	m.click(`return sum \+ sum/10`)
	m.keys(runes("c"), runes("n"), ctrlG, ctrlS, runes("S"))
	assert.Contains(t, m.screen(), "suggestion: return sum + sum/10")
	m.keys(runes("S"))

	assert.Equal(t, "**nit**:\n\n```suggestion\n\treturn sum + sum/10\n```", gh.sent(t).Comments[0].Body)
}

// The lines a selection covers are the ones on the side it ends on: a
// removed line has another file's number.
func TestSuggestion_OverARemovedLine(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{}
	repo := shopRepo(t)
	commitShop(t, repo, func(s string) string { return strings.Replace(s, "\tsum := 0\n", "\tsum := 0\n\tsum += 0\n", 1) })
	m := shopPull(t, repo, notesStore(t), gh)
	m.click(`return sum \+ sum/10`)
	m.keys(runes("V"), runes("k"), runes("c"), runes("n"), ctrlG, ctrlS, runes("S"), runes("S"))

	sent := gh.sent(t).Comments[0]
	assert.Zero(t, sent.StartLine)
	assert.Equal(t, 15, sent.Line)
	assert.Contains(t, sent.Body, "```suggestion\n\treturn sum + sum/10\n```")
}

func TestSuggestion_NeedsALineOfTheNewVersion(t *testing.T) {
	t.Parallel()
	m := shopPull(t, shopRepo(t), notesStore(t), &fakeGitHub{})
	m.click(`return sum *$|return sum +┃`)
	m.keys(runes("c"), runes("n"), ctrlG)

	m.cornerRow("⚠ only lines of the new version take a suggestion")
	assert.NotContains(t, m.screen(), "```suggestion")
}

func TestSuggestion_OnlyOnePerComment(t *testing.T) {
	t.Parallel()
	m := shopPull(t, shopRepo(t), notesStore(t), &fakeGitHub{})
	m.click(`return sum \+ sum/10`)
	m.keys(runes("c"), runes("n"), ctrlG, ctrlG)

	m.cornerRow("⚠ this comment already has a suggestion")
	assert.Equal(t, 1, strings.Count(m.screen(), "```suggestion"))
}

// Applying a suggestion replaces lines, so after new commits it goes only on
// the lines it was written for.
func TestSuggestion_AfterNewCommits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(string) string
		line int
	}{
		{
			name: "moves with its lines",
			edit: func(s string) string { return strings.Replace(s, "package shop\n", "package shop\n\n// One.\n", 1) },
			line: 16,
		},
		{
			name: "one of its lines changed",
			edit: func(s string) string {
				return strings.Replace(s, "\t}\n\treturn sum + sum/10", "\t} // done\n\treturn sum + sum/10", 1)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gh, repo, db := &fakeGitHub{}, shopRepo(t), notesStore(t)
			m := shopPull(t, repo, db, gh)
			m.click(`return sum \+ sum/10`)
			m.keys(runes("V"), runes("k"), runes("k"), runes("c"), runes("n"), ctrlG, ctrlS)
			commitShop(t, repo, tt.edit)

			m = shopPull(t, repo, db, gh)
			m.keys(runes("S"), runes("S"))

			sent := gh.sent(t)
			if tt.line == 0 {
				assert.Empty(t, sent.Comments)
				assert.Contains(t, sent.Body, "`shop.go:14` **nit**:\n\n```suggestion")
				return
			}
			require.Len(t, sent.Comments, 1)
			assert.Equal(t, tt.line-1, sent.Comments[0].StartLine)
			assert.Equal(t, tt.line, sent.Comments[0].Line)
		})
	}
}
