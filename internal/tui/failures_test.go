package tui_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

const errorBox = "┏━ error"

var (
	esc   = tea.KeyMsg{Type: tea.KeyEsc}
	enter = tea.KeyMsg{Type: tea.KeyEnter}
)

// brokenInbox is the inbox with one pull request trail watch has no clone of,
// on a host whose last poll failed.
func brokenInbox(t *testing.T, clipboard func(context.Context, string) error) mouse {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(ctx, "ghe.broken", "o/shop", []store.Pull{
		{Number: 7, Title: "Fix totals", Section: store.SectionWaiting, UpdatedAt: time.Now()},
	}))
	require.NoError(t, db.RecordPoll(ctx, store.Poll{Host: "ghe.broken", At: time.Now(), Error: "401 bad token", Remaining: -1}))
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Clipboard: clipboard,
		ClonePath: func(string, string) string { return filepath.Join(t.TempDir(), "none") },
	})
	waitForText(t, tm, "Fix totals")
	return settled(t, tm)
}

func TestErrors_StayUntilClosed(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, nil)
	assert.Contains(t, m.screen(), errorBox)
	assert.Contains(t, m.screen(), "couldn't poll ghe.broken")

	m.keys(runes("j"), runes("2"))
	assert.Contains(t, m.screen(), errorBox, "other keys don't lose it")

	for name, closing := range map[string]tea.KeyMsg{"esc": esc, "enter": enter, "q": runes("q")} {
		m.keys(closing)
		assert.NotContains(t, m.screen(), errorBox, name)
		m.keys(enter)
		assert.Contains(t, m.screen(), errorBox, name)
		assert.Contains(t, m.screen(), "no clone of o/shop yet", name)
	}

	m.click("no clone of")
	assert.NotContains(t, m.screen(), errorBox, "a click closes it")
}

func TestErrors_TypingGoesOn(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, nil)
	m.keys(esc)
	opening := m.update(runes("o"))
	m.keys(runes("/"))
	m.run(opening)
	assert.Contains(t, m.screen(), errorBox)

	m.keys(runes("q"), runes("y"))
	assert.Contains(t, m.screen(), "qy", "the text box still has the keys")
	assert.Contains(t, m.screen(), errorBox)

	m.keys(esc)
	assert.NotContains(t, m.screen(), errorBox)
	assert.Contains(t, m.screen(), "qy", "esc closed the error, not the filter")
}

func TestErrors_Copy(t *testing.T) {
	t.Parallel()
	var copied string
	m := brokenInbox(t, func(_ context.Context, text string) error {
		copied = text
		return nil
	})

	m.keys(runes("y"))

	assert.Equal(t, "couldn't poll ghe.broken: 401 bad token", strings.TrimSpace(copied))
	assert.NotContains(t, m.screen(), errorBox)
	assert.Contains(t, m.screen(), "copied the error")
}

func TestErrors_CopyingFails(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, func(context.Context, string) error { return errors.New("no clipboard here") })

	m.keys(runes("y"))

	assert.Contains(t, m.screen(), "couldn't copy the error")
	assert.Contains(t, m.screen(), "no clipboard here")
}

// Polls run every few minutes: one that keeps failing interrupts once.
func TestErrors_AHostThatKeepsFailing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	poll := func(reason string) {
		require.NoError(t, db.RecordPoll(ctx, store.Poll{Host: "ghe.broken", At: time.Now(), Error: reason, Remaining: -1}))
	}
	poll("dial: port 1")
	cfg := config.Config{Hosts: []config.Host{{Name: "ghe.broken"}}}
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Config: cfg})
	waitForText(t, tm, "couldn't poll ghe.broken")
	tm.Send(esc)
	poll("dial: port 2")
	waitForText(t, tm, "dial: port 2")

	m := settled(t, tm)

	assert.NotContains(t, m.screen(), errorBox)
}
