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
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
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
	tm.Send(runes("]"))
	waitForText(t, tm, "Split settlement batches")
	view := quit(t, tm)

	assert.Contains(t, ansi.Strip(view), "▸ 2 review requested")
	assert.Regexp(t, `#\s+event\s+title\s+repository · host\s+✓\s+age`, ansi.Strip(view), "a header names the columns")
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

// A box that answers a key while another has the focus names that key in
// its bottom edge, where its own keys go once it has the focus.
func TestInbox_HintsInUnfocusedBoxes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		keys    []tea.KeyMsg
		want    []string
		notWant []string
	}{
		{name: "from the pull requests", want: []string{"╰─ [ ] section ─", "╰─ J K repository ─"}},
		{name: "from the sections", keys: []tea.KeyMsg{{Type: tea.KeyTab}},
			want: []string{"┗━ j k section", "╰─ J K repository ─"}, notWant: []string{"[ ] section"}},
		{name: "from the repositories", keys: []tea.KeyMsg{{Type: tea.KeyTab}, {Type: tea.KeyCtrlJ}},
			want: []string{"╰─ [ ] section ─", "┗━ j k repository"}, notWant: []string{"J K repository"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db, _ := inboxStore(t)
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
			waitForText(t, tm, "Store user emails on signup")
			for _, k := range tt.keys {
				tm.Send(k)
			}
			if len(tt.keys) > 0 {
				waitForText(t, tm, tt.want[1])
			}
			view := ansi.Strip(quit(t, tm))

			for _, w := range tt.want {
				assert.Contains(t, view, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, view, w)
			}
		})
	}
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
	waitForText(t, tm, "strat/kms-lite")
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
	assert.Contains(t, view, "datasource", "the end of a long name says the most")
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
		"github.concur.com", "strat", "strat/kms-lite", "strat/kms-stout", "cmk", "cmk/docs",
	} {
		tm.Send(runes("j"))
		waitForText(t, tm, tag+" · leaves when")
	}
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "Docs change")
	for _, other := range []string{"Lite change", "Stout change", "Trail change"} {
		assert.NotContains(t, view, other, "cmk/docs holds only Docs change")
	}
	assert.Less(t, strings.Index(view, "▾ strat"), strings.Index(view, "▾ cmk"), "the busiest owner first")
	for _, line := range []string{"● github.concur.com        3", "    ▾ cmk                  1", "▸     docs                 1", "    ▾ strat                2"} {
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
		{name: "an owner holds its repositories'", steps: 5, tag: "strat", want: []string{"Lite change", "Stout change"}},
		{name: "another owner", steps: 8, tag: "cmk", want: []string{"Docs change"}},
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
	for range 5 {
		tm.Send(runes("j"))
	}
	waitForText(t, tm, "strat · leaves when")
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "▸ strat")
	tm.Send(runes("j"))
	waitForText(t, tm, "  cmk · leaves when")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "    ▸ strat                2", "a folded owner keeps its count")
	assert.NotContains(t, view, "┃       kms-stout", "strat is folded")
	assert.Contains(t, view, "▸   ▾ cmk")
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

// rowOf is the screen line that holds text.
func rowOf(t *testing.T, view, text string) string {
	t.Helper()
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	require.Failf(t, "no line holds the text", "%q in\n%s", text, view)
	return ""
}

// inOrder asserts each of parts shows in line, left to right.
func inOrder(t *testing.T, line string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(line[at:], p)
		if !assert.GreaterOrEqual(t, i, 0, "%q after %d in %q", p, at, line) {
			return
		}
		at += i + len(p)
	}
}

// A pull request takes one line: its number, what happened, the title, the
// repository, its size and checks, then its age.
func TestInbox_OneLineRows(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	now := time.Now()
	require.NoError(t, db.PutPulls(context.Background(), "github.com", "accounts/api", []store.Pull{
		{Number: 42, Title: "Fix token refresh", Section: store.SectionWaiting, Badge: "2 replies", Checks: "success",
			HeadSHA: "abc", Reason: "marta answered your thread", UpdatedAt: now.Add(-3 * time.Hour)},
		{Number: 51, Title: "Add retry backoff", Section: store.SectionWaiting, Badge: "again", Checks: "pending",
			UpdatedAt: now.Add(-24 * time.Hour)},
		{Number: 7, Title: "Migrate session store", Section: store.SectionWaiting, Badge: "2 new", Checks: "failure",
			Reason: "2 commits since your review", UpdatedAt: now.Add(-4 * time.Hour)},
	}))
	require.NoError(t, db.SetSize(context.Background(), "github.com", "accounts/api", 42, store.Size{Head: "abc", Paths: 2, Changes: 4, Untested: 1}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Migrate session store")
	view := ansi.Strip(quit(t, tm))

	inOrder(t, rowOf(t, view, "Fix token refresh"), "▌", "#42", "2 replies", "Fix token refresh", "accounts/api", "2p 4c 1u", "✓", "3h")
	inOrder(t, rowOf(t, view, "Add retry backoff"), "▌", "#51", "again", "Add retry backoff", "accounts/api", "●", "24h")
	inOrder(t, rowOf(t, view, "Migrate session store"), "▌", "#7", "2 new", "Migrate session store", "accounts/api", "✗", "4h")
	assert.NotContains(t, view, "marta answered", "the reason sentence is gone")
	assert.NotContains(t, view, "github.com ·", "one host needs no name")
	lines := strings.Split(view, "\n")
	first := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Fix token refresh") })
	assert.Contains(t, lines[first+1], "Add retry backoff", "no line between rows")
	assert.Contains(t, lines[first+2], "Migrate session store", "no line between rows")
}

// Where a pull request is shows only what the inbox doesn't already say:
// nothing when it shows one repository, and the host only when there are
// several.
func TestInbox_RowLocation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		hosts []string
		steps int
		want  string
		not   []string
	}{
		{name: "one host shows the repository alone", hosts: []string{"github.com"}, want: "accounts/api", not: []string{"github.com"}},
		{name: "several hosts show the host too", hosts: []string{"github.com", "ghe.acme.internal"}, want: "accounts/api · github.com"},
		{name: "one repository shows neither", hosts: []string{"github.com"}, steps: 3, not: []string{"accounts/api", "github.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			for i, h := range tc.hosts {
				require.NoError(t, db.PutPulls(context.Background(), h, "accounts/api", []store.Pull{
					{Number: i + 1, Title: []string{"Lite change", "Other change"}[i], Section: store.SectionWaiting, UpdatedAt: time.Now()},
				}))
			}
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
			waitForText(t, tm, "Lite change")
			for range tc.steps {
				tm.Send(runes("J"))
			}
			if tc.steps > 0 {
				waitForText(t, tm, "accounts/api · leaves when")
			}
			row := rowOf(t, ansi.Strip(quit(t, tm)), "Lite change")

			if tc.want != "" {
				assert.Contains(t, row, tc.want)
			}
			for _, n := range tc.not {
				assert.NotContains(t, row, n)
			}
		})
	}
}

// A section lists its pull requests by what happened, most pressing first,
// and the newest first among the same.
func TestInbox_SortedByEvent(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		name  string
		steps int
		pulls []store.Pull
		want  []string
	}{
		{
			name: "waiting on you: replies, again, then new commits",
			pulls: []store.Pull{
				{Number: 1, Title: "New commits", Section: store.SectionWaiting, Badge: "2 new", UpdatedAt: now.Add(-time.Minute)},
				{Number: 2, Title: "Asked again", Section: store.SectionWaiting, Badge: "again", UpdatedAt: now.Add(-2 * time.Minute)},
				{Number: 3, Title: "Older reply", Section: store.SectionWaiting, Badge: "1 reply", UpdatedAt: now.Add(-4 * time.Minute)},
				{Number: 4, Title: "Newer replies", Section: store.SectionWaiting, Badge: "2 replies", UpdatedAt: now.Add(-3 * time.Minute)},
			},
			want: []string{"Newer replies", "Older reply", "Asked again", "New commits"},
		},
		{
			name:  "your pull requests: changes, failing, comments, then waiting",
			steps: 2,
			pulls: []store.Pull{
				{Number: 1, Title: "Waiting one", Section: store.SectionYours, UpdatedAt: now.Add(-time.Minute)},
				{Number: 2, Title: "Commented one", Section: store.SectionYours, Badge: "2 comments", UpdatedAt: now.Add(-2 * time.Minute)},
				{Number: 3, Title: "Failing one", Section: store.SectionYours, Badge: "failing", UpdatedAt: now.Add(-3 * time.Minute)},
				{Number: 4, Title: "Changes one", Section: store.SectionYours, Badge: "changes", UpdatedAt: now.Add(-4 * time.Minute)},
			},
			want: []string{"Changes one", "Failing one", "Commented one", "Waiting one"},
		},
		{
			name:  "watching: updated, draft, then rest",
			steps: 3,
			pulls: []store.Pull{
				{Number: 1, Title: "Quiet one", Section: store.SectionWatching, Author: "marta", UpdatedAt: now.Add(-time.Minute)},
				{Number: 2, Title: "Draft one", Section: store.SectionWatching, Author: "jonas", Draft: true, UpdatedAt: now.Add(-2 * time.Minute)},
				{Number: 3, Title: "Updated one", Section: store.SectionWatching, Author: "sara", Badge: "updated", UpdatedAt: now.Add(-3 * time.Minute)},
			},
			want: []string{"Updated one", "Draft one", "Quiet one"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			require.NoError(t, db.PutPulls(context.Background(), "github.com", "accounts/api", tc.pulls))
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
			if tc.steps > 0 {
				waitForText(t, tm, "waiting on you")
				for range tc.steps {
					tm.Send(runes("]"))
				}
			}
			waitForText(t, tm, tc.want[0])
			view := ansi.Strip(quit(t, tm))

			var got []string
			for _, line := range strings.Split(view, "\n") {
				for _, title := range tc.want {
					if strings.Contains(line, title) {
						got = append(got, title)
					}
				}
			}
			assert.Equal(t, tc.want, got, view)
		})
	}
}

// The repositories box hides what has no open pull requests; a shows it, and
// a again hides it.
func TestInbox_EmptyRepositoriesHidden(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		presses int
		shown   bool
	}{
		{name: "hidden at first", presses: 0},
		{name: "a shows them", presses: 1, shown: true},
		{name: "a again hides them", presses: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := config.Config{Hosts: []config.Host{{Name: "github.concur.com", Repos: []config.Repo{
				{Name: "strat/kms-lite"}, {Name: "quiet/idle"},
			}}}}
			db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			require.NoError(t, db.PutPulls(context.Background(), "github.concur.com", "strat/kms-lite", []store.Pull{
				{Number: 1, Title: "Lite change", Section: store.SectionWaiting, UpdatedAt: time.Now()},
			}))
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Config: cfg})
			waitForText(t, tm, "Lite change")
			tm.Send(tea.KeyMsg{Type: tea.KeyTab})
			tm.Send(tea.KeyMsg{Type: tea.KeyCtrlJ})
			waitForText(t, tm, "repositories  j k repository")
			for range tc.presses {
				tm.Send(runes("a"))
			}
			if tc.shown {
				waitForText(t, tm, "idle")
			}
			view := ansi.Strip(quit(t, tm))

			assert.Contains(t, view, "      kms-lite             1")
			if tc.shown {
				assert.Contains(t, view, "    ▾ quiet                0")
				assert.Contains(t, view, "      idle                 0")
			} else {
				assert.NotContains(t, view, "quiet", "an owner with nothing open is hidden")
				assert.NotContains(t, view, "idle", "a repository with nothing open is hidden")
			}
		})
	}
}

// A host with nothing open still shows when its last poll failed, so its
// error stays in sight; a quiet host without one is hidden.
func TestInbox_FailedHostStays(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Hosts: []config.Host{{Name: "ghe.broken"}, {Name: "ghe.quiet"}, {Name: "github.com"}}}
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "github.com", "accounts/api", []store.Pull{
		{Number: 1, Title: "Lite change", Section: store.SectionWaiting, UpdatedAt: time.Now()},
	}))
	require.NoError(t, db.RecordPoll(context.Background(), store.Poll{Host: "ghe.broken", At: time.Now(), Error: "401 bad token", Remaining: -1}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Config: cfg})
	waitForText(t, tm, "401 bad token")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "ghe.broken")
	assert.NotContains(t, view, "ghe.quiet")
}

// The selected repository stays in the box after its last pull request is
// marked done.
func TestInbox_SelectionStays(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "github.com", "accounts/api", []store.Pull{
		{Number: 1, Title: "Lite change", Section: store.SectionWaiting, UpdatedAt: time.Now()},
	}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Lite change")
	for range 3 {
		tm.Send(runes("J"))
	}
	waitForText(t, tm, "accounts/api · leaves when")
	tm.Send(runes("d"))
	waitForText(t, tm, "nothing here")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "▸     api                  0", "the selection keeps its line")
	assert.Contains(t, view, "accounts/api · leaves when")
}

func TestInbox_NumberedSections(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		keys    []tea.KeyMsg
		want    []string
		notWant string
	}{
		{
			name: "a digit picks a section and the list keeps the focus", keys: []tea.KeyMsg{runes("2")},
			want: []string{"▸ 2 review requested", "Split settlement batches", " pull requests  ⏎ open"},
		},
		{name: "the sections are numbered", want: []string{"▸ 1 waiting on you", "  5 done"}},
		{name: "] from done wraps to waiting", keys: []tea.KeyMsg{runes("5"), runes("]")}, want: []string{"▸ 1 waiting on you"}},
		{name: "[ from waiting wraps to done", keys: []tea.KeyMsg{runes("[")}, want: []string{"▸ 5 done"}},
		{name: "h focuses the sections", keys: []tea.KeyMsg{runes("h")}, want: []string{" inbox  "}, notWant: " pull requests  ⏎ open"},
		{name: "l from the sections focuses the list", keys: []tea.KeyMsg{runes("h"), runes("l")}, want: []string{" pull requests  ⏎ open"}},
		{
			name: "j in the sections moves to the next one", keys: []tea.KeyMsg{runes("h"), runes("j")},
			want: []string{"▸ 2 review requested", " inbox  "},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db, _ := inboxStore(t)
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
			waitForText(t, tm, "Store user emails on signup")

			for _, k := range tt.keys {
				tm.Send(k)
			}
			view := ansi.Strip(quit(t, tm))

			for _, w := range tt.want {
				assert.Contains(t, view, w)
			}
			if tt.notWant != "" {
				assert.NotContains(t, view, tt.notWant)
			}
		})
	}
}

// esc peels one layer at a time, so q never quits while a filter or a
// repository narrows the list.
func TestInbox_EscPeelsTheFilterThenTheRepository(t *testing.T) {
	t.Parallel()
	db, _ := inboxStore(t)
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Store user emails on signup")
	tm.Send(runes("J"))
	tm.Send(runes("/"))
	tm.Type("store")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "waiting on you › github.acme.internal › /store")

	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "waiting on you › github.acme.internal ")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.Send(runes("q"))

	view := ansi.Strip(tm.FinalModel(t, teatest.WithFinalTimeout(waitFor)).View())
	assert.Regexp(t, `│ waiting on you *\n`, view, "the second esc clears the repository, then q quits")
}
