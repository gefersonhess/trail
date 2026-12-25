//go:build integration

package tui_test

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
)

var ctrlY = tea.KeyMsg{Type: tea.KeyCtrlY}

// drafts are the stored comments GitHub doesn't have, and sent the ones it
// does, by their text.
func drafts(t *testing.T, db *store.Store) (unsent, sent []string) {
	t.Helper()
	st, err := db.ReviewState(context.Background(), store.PullKey("h", "o/shop", 7))
	require.NoError(t, err)
	for _, c := range st.Comments {
		if c.Sent {
			sent = append(sent, c.Body)
		} else {
			unsent = append(unsent, c.Body)
		}
	}
	return unsent, sent
}

func TestPost_AnEditedDraftOnce(t *testing.T) {
	t.Parallel()
	gh, db := &fakeGitHub{}, notesStore(t)
	m := shopPull(t, shopRepo(t), db, gh)
	m.click(`return sum \+ sum/10`)
	m.keys(runes("c"), runes("n"))
	m.keys(typed("why")...)
	m.keys(ctrlS, runes("c"), runes("e"), runes("A"), runes("?"), ctrlY)

	require.Len(t, gh.comments, 1)
	assert.Contains(t, gh.comments[0], "why?")
	unsent, sent := drafts(t, db)
	assert.Empty(t, unsent)
	assert.Equal(t, []string{"why?"}, sent)

	m.keys(runes("S"))
	assert.Contains(t, m.screen(), "no comments waiting to be sent")
}

func TestPost_ARefusedCommentStaysADraft(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys []tea.KeyMsg
	}{
		{name: "a comment", keys: append([]tea.KeyMsg{runes("c"), runes("n")}, typed("why")...)},
		{name: "a reply", keys: append([]tea.KeyMsg{runes("r")}, typed("why")...)},
		{name: "a reply that resolves", keys: append([]tea.KeyMsg{runes("r"), {Type: tea.KeyTab}}, typed("why")...)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gh, db := &fakeGitHub{}, notesStore(t)
			m := shopPull(t, shopRepo(t), db, gh)
			gh.refuses(func(path, _ string) bool { return strings.Contains(path, "/comments") })
			m.click(`return sum \+ sum/10`)
			m.keys(tt.keys...)
			m.keys(ctrlY)

			assert.Contains(t, m.corner(), "✗ couldn't")
			unsent, sent := drafts(t, db)
			assert.Equal(t, []string{"why"}, unsent)
			assert.Empty(t, sent)
		})
	}
}

// The reply went out even though resolving failed, so it isn't a draft.
func TestPost_AReplyWhoseResolveFails(t *testing.T) {
	t.Parallel()
	gh, db := &fakeGitHub{}, notesStore(t)
	m := shopPull(t, shopRepo(t), db, gh)
	gh.refuses(func(_, body string) bool { return strings.Contains(body, "resolveReviewThread") })
	m.click(`return sum \+ sum/10`)
	m.keys(runes("r"), tea.KeyMsg{Type: tea.KeyTab})
	m.keys(typed("done")...)
	m.keys(ctrlY)

	replies, _ := gh.posted()
	assert.Len(t, replies, 1)
	unsent, sent := drafts(t, db)
	assert.Empty(t, unsent)
	assert.Equal(t, []string{"done"}, sent)
}

// Sending again after a failure sends only what GitHub doesn't have.
func TestSend_AgainAfterAReplyFails(t *testing.T) {
	t.Parallel()
	gh, db := &fakeGitHub{}, notesStore(t)
	require.NoError(t, db.SaveReviewState(context.Background(), store.PullKey("h", "o/shop", 7), store.ReviewState{
		Body: "Close.",
		Comments: []store.Comment{
			{ID: "c1", Path: "shop.go", Side: store.SideHead, Line: 14, Anchor: "return sum + sum/10", Kind: store.KindNit, Body: "round"},
			{ID: "c2", Path: "shop.go", Side: store.SideHead, Line: 14, Kind: store.KindNote, ReplyTo: "T2:21", Body: "first"},
			{ID: "c3", Path: "old.go", Side: store.SideHead, Kind: store.KindNote, ReplyTo: "T3:31", Body: "second"},
		},
	}))
	m := shopPull(t, shopRepo(t), db, gh)
	gh.refuses(func(path, _ string) bool { return strings.HasSuffix(path, "/31/replies") })
	m.keys(runes("S"), runes("S"))

	assert.Contains(t, m.corner(), "✗ couldn't send the review")
	unsent, sent := drafts(t, db)
	assert.Equal(t, []string{"round", "second"}, unsent)
	assert.Equal(t, []string{"first"}, sent)

	gh.refuses(nil)
	m.keys(runes("S"))

	replies, _ := gh.posted()
	require.Len(t, replies, 2)
	assert.Contains(t, replies[0], "first")
	assert.Contains(t, replies[1], "second")
	assert.Len(t, gh.sent(t).Comments, 1, "one review, once")
	unsent, _ = drafts(t, db)
	assert.Empty(t, unsent)
}
