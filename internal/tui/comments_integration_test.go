//go:build integration

package tui_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// A draft comment stays on the code it is about when new commits move that
// code, and is sent on the line it is on now.
func TestReview_CommentFollowsItsLine(t *testing.T) {
	t.Parallel()
	type sentComment struct {
		Line      int    `json:"line"`
		StartLine int    `json:"start_line"`
		Body      string `json:"body"`
	}
	tests := []struct {
		name     string
		edit     func(string) string
		pane     string
		line     int
		comments []sentComment
		body     string
	}{
		{
			name: "lines added above move it",
			edit: func(s string) string {
				return strings.Replace(s, "package shop\n", "package shop\n\n// One.\n// Two.\n", 1)
			},
			pane:     "shop.go:16  does it round",
			line:     16,
			comments: []sentComment{{Line: 17, StartLine: 16, Body: "**question**: does it round"}},
		},
		{
			name: "without its line it goes in the overall comment",
			edit: func(s string) string { return strings.Replace(s, "sum + sum/10", "sum * 11 / 10", 1) },
			pane: "its line changed · does it round",
			line: 13,
			body: "Looks close.\n\n`shop.go:14` **question**: does it round",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			repo, db, gh := shopRepo(t), notesStore(t), &fakeGitHub{}
			key := store.PullKey("h", "o/shop", 7)
			require.NoError(t, db.SaveReviewState(ctx, key, store.ReviewState{
				Body: "Looks close.",
				Comments: []store.Comment{{
					ID: "c1", Path: "shop.go", Side: store.SideHead, Line: 13, EndLine: 14,
					Anchor: "return sum + sum/10", Kind: store.KindQuestion, Body: "does it round",
				}},
			}))
			commitShop(t, repo, tt.edit)
			srv := gh.serve(t)
			client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
				func(context.Context) (string, error) { return "token", nil }, srv.Client())
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
				Review: &tui.Review{Repo: repo, Base: "main", Head: "feature", Pull: &tui.PullRef{Host: "h", Repo: "o/shop", Number: 7}},
				Forge:  func(string) *forge.Client { return client },
			})
			waitForText(t, tm, "1 path through the change")
			tm.Send(runes("S"))
			waitForText(t, tm, tt.pane)
			tm.Send(runes("S"))
			waitForText(t, tm, "sent · comment · 1 comment")
			quit(t, tm)

			st, err := db.ReviewState(ctx, key)
			require.NoError(t, err)
			require.Len(t, st.Comments, 1)
			assert.Equal(t, tt.line, st.Comments[0].Line)
			require.Len(t, gh.reviews, 1)
			var sent struct {
				Body     string        `json:"body"`
				Comments []sentComment `json:"comments"`
			}
			require.NoError(t, json.Unmarshal([]byte(gh.reviews[0]), &sent))
			assert.ElementsMatch(t, tt.comments, sent.Comments)
			if tt.body != "" {
				assert.Equal(t, tt.body, sent.Body)
			}
		})
	}
}

func TestReview_CommentShowsAtItsLineAfterCommits(t *testing.T) {
	t.Parallel()
	repo, db := shopRepo(t), notesStore(t)
	require.NoError(t, db.SaveReviewState(context.Background(), store.LocalKey(repo, "main", "feature"), store.ReviewState{
		Comments: []store.Comment{{
			ID: "c1", Path: "shop.go", Side: store.SideHead, Line: 14,
			Anchor: "return sum + sum/10", Kind: store.KindQuestion, Body: "does it round",
		}},
	}))
	commitShop(t, repo, func(s string) string {
		return strings.Replace(s, "package shop\n", "package shop\n\n// One.\n", 1)
	})
	tm := openShop(t, db, repo)
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "your question · line 16")
	assert.Contains(t, ansi.Strip(quit(t, tm)), "does it round")
}
