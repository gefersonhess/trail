package tui_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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
// it; J limits the inbox to a host, an owner or one repository.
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
	// github.acme.internal, accounts, accounts/api, github.com, infra, then
	// infra/gateway.
	for range 6 {
		tm.Send(runes("j"))
	}
	waitForText(t, tm, "infra/gateway · leaves when")
	view := quit(t, tm)

	assert.Contains(t, view, "Bump gRPC to 1.71")
	assert.NotContains(t, view, "Store user emails on signup", "accounts/api is filtered out")
}

// A pull request's age ends in the same column whatever its repository's
// name, and the screen never draws past the window.
func TestInbox_LongRepositoryNames(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	now := time.Now()
	require.NoError(t, db.PutPulls(context.Background(), "github.concur.com", "strat/go-tenant-routing-datasource", []store.Pull{
		{Number: 1042, Title: "Route tenants by region with a fallback to the default datasource", Section: store.SectionWaiting,
			Badge: "new", Reason: "requested by marta", UpdatedAt: now.Add(-5 * time.Minute)},
	}))
	require.NoError(t, db.PutPulls(context.Background(), "github.concur.com", "strat/kms-lite", []store.Pull{
		{Number: 7, Title: "Fix", Section: store.SectionWaiting, Badge: "new", Reason: "requested by jonas", UpdatedAt: now.Add(-3 * time.Hour)},
	}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "requested by jonas")
	view := ansi.Strip(quit(t, tm))

	ends := map[string]int{}
	for _, line := range strings.Split(view, "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), 120, "%q", line)
		for _, age := range []string{"5m", "3h"} {
			if i := strings.Index(line, " "+age+" "); i >= 0 && strings.Contains(line, "#") {
				ends[age] = lipgloss.Width(line[:i+1+len(age)])
			}
		}
	}
	require.Len(t, ends, 2, view)
	assert.Equal(t, ends["5m"], ends["3h"], view)
	assert.Contains(t, view, "datasource #1042", "the end of a long name says the most")
}

// The repositories box groups repositories by host, then owner. j and k
// stop on each line, and each narrows the inbox to what it holds; za folds
// an owner.
func TestInbox_RepositoriesByHostAndOwner(t *testing.T) {
	t.Parallel()
	db := ownersStore(t)
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Trail change")

	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlJ})
	waitForText(t, tm, "repositories  j k repository")
	for _, tag := range []string{
		"github.com", "gefersonhess", "gefersonhess/trail",
		"github.concur.com", "cmk", "cmk/docs", "strat", "strat/kms-lite",
	} {
		tm.Send(runes("j"))
		waitForText(t, tm, tag+" · leaves when")
	}
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "Lite change")
	for _, other := range []string{"Stout change", "Docs change", "Trail change"} {
		assert.NotContains(t, view, other, "strat/kms-lite holds only Lite change")
	}
	for _, line := range []string{"● github.concur.com        3", "    ▾ cmk                  1", "      docs                 1", "    ▾ strat                2"} {
		assert.Contains(t, view, line, "hosts add up their owners, and repositories show without their owner")
	}
}

// Each line of the repositories box narrows the inbox to what it holds.
func TestInbox_RepositoryLinesFilter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		steps int
		tag   string
		want  []string
	}{
		{name: "a host holds its owners' pull requests", steps: 4, tag: "github.concur.com", want: []string{"Lite change", "Stout change", "Docs change"}},
		{name: "an owner holds its repositories'", steps: 5, tag: "cmk", want: []string{"Docs change"}},
		{name: "another owner", steps: 7, tag: "strat", want: []string{"Lite change", "Stout change"}},
		{name: "past the last line comes all of them", steps: 11, tag: "github.com", want: []string{"Trail change"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: ownersStore(t)})
			waitForText(t, tm, "Trail change")
			for range tc.steps {
				tm.Send(runes("J"))
			}
			waitForText(t, tm, "  "+tc.tag+" · leaves when")
			view := ansi.Strip(quit(t, tm))

			for _, title := range []string{"Lite change", "Stout change", "Docs change", "Trail change"} {
				if slices.Contains(tc.want, title) {
					assert.Contains(t, view, title)
				} else {
					assert.NotContains(t, view, title)
				}
			}
		})
	}
}

// za folds an owner: its repositories leave the box, and j goes past them.
func TestInbox_FoldAnOwner(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: ownersStore(t)})
	waitForText(t, tm, "Trail change")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlJ})
	waitForText(t, tm, "repositories  j k repository")
	for range 7 {
		tm.Send(runes("j"))
	}
	waitForText(t, tm, "strat · leaves when")
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "▸ strat")
	tm.Send(runes("j"))
	waitForText(t, tm, "  all repositories · leaves when")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "    ▸ strat                2", "a folded owner keeps its count")
	assert.NotContains(t, view, "┃       kms-stout", "strat is folded")
	assert.Contains(t, view, "    ▾ cmk")
}

func ownersStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	now := time.Now()
	for _, p := range []struct {
		host, repo string
		number     int
		title      string
	}{
		{"github.concur.com", "strat/kms-lite", 1, "Lite change"},
		{"github.concur.com", "strat/kms-stout", 2, "Stout change"},
		{"github.concur.com", "cmk/docs", 3, "Docs change"},
		{"github.com", "gefersonhess/trail", 4, "Trail change"},
	} {
		require.NoError(t, db.PutPulls(context.Background(), p.host, p.repo, []store.Pull{
			{Number: p.number, Title: p.title, Section: store.SectionWaiting, UpdatedAt: now},
		}))
	}
	return db
}

// za on a repository folds its owner and selects it.
func TestInbox_FoldFromARepository(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "github.concur.com", "strat/kms-lite", []store.Pull{
		{Number: 1, Title: "Lite change", Section: store.SectionWaiting, UpdatedAt: time.Now()},
	}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Lite change")

	tm.Send(runes("J"))
	tm.Send(runes("J"))
	tm.Send(runes("J"))
	waitForText(t, tm, "strat/kms-lite · leaves when")
	tm.Send(tea.KeyMsg{Type: tea.KeyTab})
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlJ})
	waitForText(t, tm, "repositories  j k repository")
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "strat · leaves when")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "▸   ▸ strat", "the selected owner, folded")
	assert.NotContains(t, view, "┃     kms-lite", "its repositories are hidden")
}
