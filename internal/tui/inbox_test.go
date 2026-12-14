package tui_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

func inboxStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "trail.db")
	db, err := store.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	now := time.Now()
	require.NoError(t, db.PutPulls(context.Background(), "github.acme.internal", "accounts/api", []store.Pull{
		{Number: 412, Title: "Store user emails on signup", Section: store.SectionWaiting, Badge: "2 replies",
			Reason: "marta answered your blocking thread on users/store.go:31", UpdatedAt: now.Add(-18 * time.Minute)},
		{Number: 1215, Title: "Split settlement batches", Section: store.SectionRequested, Badge: "new",
			Reason: "requested by jonas", UpdatedAt: now.Add(-2 * time.Hour)},
	}))
	return db, path
}

func TestInbox(t *testing.T) {
	t.Parallel()
	db, path := inboxStore(t)
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Store user emails on signup")

	// trail watch, another connection to the same file, finds a new one.
	other, err := store.Open(context.Background(), path)
	require.NoError(t, err)
	require.NoError(t, other.PutPulls(context.Background(), "github.com", "infra/gateway", []store.Pull{
		{Number: 3301, Title: "Bump gRPC to 1.71", Section: store.SectionWaiting, Badge: "1 new", Reason: "1 commit since your review"},
	}))
	require.NoError(t, other.Close())
	waitForText(t, tm, "Bump gRPC to 1.71")

	tm.Send(runes("d"))
	tm.Send(runes("l"))
	waitForText(t, tm, "requested by jonas")
	view := quit(t, tm)

	assert.Contains(t, view, "▸ review requested")
	pulls, err := db.Pulls(context.Background())
	require.NoError(t, err)
	done := map[int]bool{}
	for _, p := range pulls {
		done[p.Number] = p.Done
	}
	assert.Equal(t, map[int]bool{412: true, 1215: false, 3301: false}, done, "d marks the one at the cursor, the most recently updated, done")
}

func TestInbox_Filter(t *testing.T) {
	t.Parallel()
	db, _ := inboxStore(t)
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Store user emails on signup")

	tm.Send(runes("/"))
	tm.Type("zzz")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "nothing here")
	view := quit(t, tm)

	assert.Contains(t, view, "filtered: zzz")
	assert.NotContains(t, view, "Store user emails")
}

func TestInbox_Empty(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})

	waitForText(t, tm, "trail watch install")
	quit(t, tm)
}

// o hands the browser only a web address, never something it could read as
// an option.
func TestInbox_OpensOnlyWebAddresses(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/r", []store.Pull{
		{Number: 1, Title: "Odd link", URL: "--help", Section: store.SectionWaiting, UpdatedAt: time.Now()},
	}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Odd link")

	tm.Send(runes("o"))
	waitForText(t, tm, "not a web page: --help")
	quit(t, tm)
}

// tab moves the focus between the inbox's boxes, and the status line follows
// it; J limits the inbox to one repository.
func TestInbox_BoxesAndRepositories(t *testing.T) {
	t.Parallel()
	db, _ := inboxStore(t)
	require.NoError(t, db.PutPulls(context.Background(), "github.com", "infra/gateway", []store.Pull{
		{Number: 3301, Title: "Bump gRPC to 1.71", Section: store.SectionWaiting, Badge: "1 new", UpdatedAt: time.Now()},
	}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Bump gRPC to 1.71")

	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	waitForText(t, tm, "inbox  j k section")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlJ})
	waitForText(t, tm, "repositories  j k repository")
	tm.Send(runes("j"))
	tm.Send(runes("j"))
	waitForText(t, tm, "infra/gateway · leaves when")
	view := quit(t, tm)

	assert.Contains(t, view, "Bump gRPC to 1.71")
	assert.NotContains(t, view, "Store user emails on signup", "accounts/api is filtered out")
}
