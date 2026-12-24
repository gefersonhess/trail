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

// cornerRow is the row of the screen that says text, up to the window's edge.
func (m mouse) cornerRow(text string) string {
	m.t.Helper()
	for _, row := range m.rows() {
		if _, after, ok := strings.Cut(row, "▌ "); ok && strings.Contains(after, text) {
			return row
		}
	}
	require.Failf(m.t, "not in the corner", "%s\n%s", text, m.screen())
	return ""
}

func (m mouse) corner() string {
	var said []string
	for _, row := range m.rows() {
		if _, after, ok := strings.Cut(row, "▌ "); ok && strings.ContainsAny(after, "✗⚠✓") {
			said = append(said, after)
		}
	}
	return strings.Join(said, "\n")
}

func TestMessages_ErrorsStayInTheCorner(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, nil)
	row := m.cornerRow("✗ couldn't poll ghe.broken")
	assert.Regexp(t, `▌ ✗ .{0,60}┃\s*$`, row, "at the right edge")
	m.cornerRow("401 bad token")

	m.keys(runes("2"))
	assert.Contains(t, m.screen(), "┏━ review requested", "it takes no keys")
	m.cornerRow("couldn't poll ghe.broken")

	m.keys(esc)
	assert.Empty(t, m.corner())
}

func TestMessages_WarningsGoWithTheNextKey(t *testing.T) {
	t.Parallel()
	m := longFile(t, config.Review{}, runes("S"))
	m.keys(runes("D"))
	m.cornerRow("⚠ no comment is left out")

	m.keys(runes("j"))
	assert.Empty(t, m.corner())

	m.keys(runes("g"), runes("m"))
	assert.Contains(t, m.screen(), "no comment is left out", "the list keeps it")
}

func TestMessages_TypingKeepsEveryKey(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, nil)

	m.keys(runes("/"), runes("q"), runes("g"), runes("m"), esc)

	assert.Contains(t, m.screen(), "qgm")
	m.cornerRow("couldn't poll ghe.broken")
	assert.NotContains(t, m.screen(), "┏━ messages")
}

func TestMessages_PickAndCopy(t *testing.T) {
	t.Parallel()
	var copied string
	m := brokenInbox(t, func(_ context.Context, text string) error {
		copied = text
		return nil
	})
	m.keys(enter)
	m.cornerRow("no clone of o/shop yet")

	m.keys(runes("g"), runes("m"))
	assert.Contains(t, m.screen(), "┏━ messages  2 messages")
	assert.Empty(t, m.corner(), "the box shows them now")
	first, second := strings.Index(m.screen(), "couldn't open #7"), strings.Index(m.screen(), "couldn't poll ghe.broken")
	assert.Less(t, first, second, "the newest first")

	m.keys(runes("y"))
	assert.Equal(t, "couldn't open #7: no clone of o/shop yet: trail watch makes it on its next poll", copied)
	m.cornerRow("✓ copied the error")

	m.keys(runes("j"), runes("y"))
	assert.Equal(t, "couldn't poll ghe.broken: 401 bad token", copied)

	m.click("couldn't open #7")
	m.keys(runes("y"))
	assert.Contains(t, copied, "couldn't open #7", "a click picks one")

	m.keys(esc)
	assert.NotContains(t, m.screen(), "┏━ messages")
	assert.Contains(t, m.screen(), "Fix totals")
}

func TestMessages_SameOneIsListedOnce(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, nil)
	m.keys(enter, enter, enter, runes("g"), runes("m"))
	assert.Contains(t, m.screen(), "2 messages")
}

func TestMessages_ClickOnAnErrorOpensTheList(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, nil)
	m.click("couldn't poll ghe.broken")
	assert.Contains(t, m.screen(), "┏━ messages  1 message")
}

func TestMessages_CopyingFails(t *testing.T) {
	t.Parallel()
	m := brokenInbox(t, func(context.Context, string) error { return errors.New("no clipboard here") })

	m.keys(runes("g"), runes("m"), runes("y"))

	m.cornerRow("couldn't copy the error")
	m.cornerRow("no clipboard here")
}

// A long reason is cut in the corner and whole in the list.
func TestMessages_LongReason(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("the agent printed a lot ", 40) + "and then the cause"
	m := brokenInbox(t, func(context.Context, string) error { return errors.New(long) })
	m.keys(esc, runes("g"), runes("m"), runes("y"), esc)
	assert.NotContains(t, m.screen(), "and then the cause")

	m.keys(runes("g"), runes("m"))
	assert.Contains(t, m.screen(), "and then the cause")
}

// Polls run every few minutes: one that keeps failing interrupts once.
func TestMessages_AHostThatKeepsFailing(t *testing.T) {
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

	assert.Empty(t, m.corner())
}
