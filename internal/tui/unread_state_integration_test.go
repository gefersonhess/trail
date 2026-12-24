//go:build integration

package tui_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// What a review can't read of its saved state, it must not replace.
func TestReview_UnreadStateIsKept(t *testing.T) {
	t.Parallel()
	const unread = `{"comments": "from another version"}`
	repo := shopRepo(t)
	tests := []struct {
		name   string
		key    store.Key
		review tui.Review
		shows  string
	}{
		{
			name:   "review",
			key:    store.LocalKey(repo, "main", "feature"),
			review: tui.Review{Repo: repo, Base: "main", Head: "feature"},
			shows:  "Total · 1 change",
		},
		{
			name:   "discussion",
			key:    store.DiscussionKey("h", "o/shop", 418),
			review: tui.Review{Discussion: &tui.DiscussionRef{Host: "h", Repo: "o/shop", Number: 418}},
			shows:  "Do we cut on Friday?",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "trail.db")
			db, err := store.Open(ctx, path)
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			raw, err := sql.Open("sqlite3", path)
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, raw.Close()) })
			_, err = raw.ExecContext(ctx, "INSERT INTO review_state (key, data, updated_at) VALUES (?, ?, 0)", string(tt.key), unread)
			require.NoError(t, err)
			client := (&discussionGitHub{}).serve(t)
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Review: &tt.review,
				Forge: func(string) *forge.Client { return client },
			})
			waitForText(t, tm, "couldn't load your saved drafts")
			tm.Send(esc)
			waitForText(t, tm, tt.shows)
			for _, k := range []string{"l", "j", "j", "h"} {
				tm.Send(runes(k))
			}
			quit(t, tm)

			var data string
			require.NoError(t, raw.QueryRowContext(ctx, "SELECT data FROM review_state WHERE key = ?", string(tt.key)).Scan(&data))
			assert.Equal(t, unread, data)
		})
	}
}
