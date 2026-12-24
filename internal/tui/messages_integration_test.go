//go:build integration

package tui_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// A review GitHub refuses says so until the reviewer has read it, and keeps
// the comments as drafts.
func TestMessages_SendingFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo, db := shopRepo(t), notesStore(t)
	key := store.PullKey("h", "o/shop", 7)
	require.NoError(t, db.SaveReviewState(ctx, key, store.ReviewState{
		Comments: []store.Comment{{ID: "c1", Path: "shop.go", Side: store.SideHead, Line: 14, Anchor: "return sum + sum/10", Body: "why"}},
	}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message": "maintenance"}`, http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "token", nil }, srv.Client())
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
		Review: &tui.Review{Repo: repo, Base: "main", Head: "feature", Pull: &tui.PullRef{Host: "h", Repo: "o/shop", Number: 7}},
		Forge:  func(string) *forge.Client { return client },
	})
	waitForText(t, tm, "couldn't read the pull request from GitHub")
	tm.Send(esc)
	waitForText(t, tm, "1 path through the change")

	tm.Send(runes("S"))
	waitForText(t, tm, "shop.go:14")
	tm.Send(runes("S"))
	waitForText(t, tm, "couldn't send the review")
	tm.Send(runes("j"))
	m := settled(t, tm)

	assert.Contains(t, m.screen(), "couldn't send the review")
	assert.Contains(t, m.screen(), "502")
	st, err := db.ReviewState(ctx, key)
	require.NoError(t, err)
	assert.False(t, st.Comments[0].Sent)
}
