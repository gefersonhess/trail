package tui_test

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// The settings screen writes every change to config.toml, where trail watch
// reads it.
func TestSettings_WritesTheConfig(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Config{Hosts: []config.Host{{Name: "github.acme.internal", Repos: []config.Repo{{Name: "accounts/api"}}}}}
	require.NoError(t, config.Save(path, cfg))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg, ConfigPath: path})

	tm.Send(alt("3"))
	waitForText(t, tm, "check every")
	tm.Send(runes("j"))
	tm.Send(runes("j"))
	tm.Send(runes(" "))
	waitForText(t, tm, "ai allowed: OFF · [ON]")
	tm.Send(runes("j"))
	waitForText(t, tm, "w all or only where you're involved")
	tm.Send(runes("w"))
	waitForText(t, tm, "accounts/api  involved")
	tm.Send(runes("d"))
	tm.Send(runes("a"))
	waitForText(t, tm, "repository owner/name")
	tm.Type("platform/hooks")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "platform/hooks")

	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlH})
	waitForText(t, tm, "categories  j k category")
	tm.Send(runes("G"))
	tm.Send(runes("k"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "diff layout: [unified]")
	tm.Send(runes("G"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Type("vendor, *.pb.go")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "vendor, *.pb.go")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	require.Len(t, got.Hosts, 1)
	assert.True(t, got.Hosts[0].AI)
	require.Len(t, got.Hosts[0].Repos, 1, "accounts/api was removed and platform/hooks added")
	assert.Equal(t, "platform/hooks", got.Hosts[0].Repos[0].Name)
	assert.Equal(t, []string{"vendor", "*.pb.go"}, got.Review.Ignore)
}

// Line tint starts off, Markdown rendering and jump hints on, and the
// settings screen switches each in config.toml.
func TestSettings_DiffToggles(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(path, config.Config{}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", ConfigPath: path})

	tm.Send(alt("3"))
	waitForText(t, tm, "no hosts yet")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlH})
	waitForText(t, tm, "categories  j k category")
	tm.Send(runes("G"))
	tm.Send(runes("k"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "tint changed lines")
	for range 3 {
		tm.Send(runes("j"))
	}
	waitForText(t, tm, "tint changed lines: [OFF] · ON")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "tint changed lines: OFF · [ON]")
	tm.Send(runes("j"))
	waitForText(t, tm, "render Markdown: OFF · [ON]")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "render Markdown: [OFF] · ON")
	tm.Send(runes("j"))
	waitForText(t, tm, "jump hints: OFF · [ON]")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "jump hints: [OFF] · ON")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	require.NotNil(t, got.Review.LineTint)
	assert.True(t, *got.Review.LineTint)
	require.NotNil(t, got.Review.RenderMarkdown)
	assert.False(t, *got.Review.RenderMarkdown)
	require.NotNil(t, got.Review.JumpHints)
	assert.False(t, *got.Review.JumpHints)
}

func TestSettings_AddsAHost(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "trail", "config.toml")
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", ConfigPath: path})

	tm.Send(alt("3"))
	waitForText(t, tm, "no hosts yet")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Type("github.example.corp")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sign in: [gh]")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "sign in: gh · [keychain]")
	got, err := config.Load(path)
	require.NoError(t, err)
	require.Len(t, got.Hosts, 1)
	assert.Equal(t, "github.example.corp", got.Hosts[0].Name)
	assert.Equal(t, config.SignInKeychain, got.Hosts[0].SignIn)
}

// The sign in cycles gh, keychain, then an environment variable it asks the
// name of.
func TestSettings_SignInWithAnEnvironmentVariable(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Config{Hosts: []config.Host{{Name: "github.acme.internal"}}}
	require.NoError(t, config.Save(path, cfg))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg, ConfigPath: path})

	tm.Send(alt("3"))
	waitForText(t, tm, "sign in: [gh]")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "environment variable with the token")
	tm.Type("ACME_GITHUB_PAT")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "env $ACME_GITHUB_PAT")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	require.Len(t, got.Hosts, 1)
	assert.Equal(t, config.SignInEnv, got.Hosts[0].SignIn)
	assert.Equal(t, "ACME_GITHUB_PAT", got.Hosts[0].TokenEnv)
}

// The ai category edits the review prompt's instructions in a text area,
// starting from trail's own, and d goes back to them.
func TestSettings_AIInstructions(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(path, config.Config{}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", ConfigPath: path})

	tm.Send(alt("3"))
	waitForText(t, tm, "no hosts yet")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlH})
	waitForText(t, tm, "categories  j k category")
	tm.Send(runes("G"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Send(runes("G"))
	waitForText(t, tm, "instructions  default")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "ctrl+s save")
	tm.Type("Go")
	tm.Type("Look hard at rounding.")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
	waitForText(t, tm, "instructions  custom")

	got, err := config.Load(path)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(got.AI.Instructions, "You help a person review a change."), got.AI.Instructions)
	assert.True(t, strings.HasSuffix(got.AI.Instructions, "\nLook hard at rounding."), got.AI.Instructions)

	tm.Send(runes("d"))
	waitForText(t, tm, "instructions  default")
	quit(t, tm)

	got, err = config.Load(path)
	require.NoError(t, err)
	assert.Empty(t, got.AI.Instructions)
}

// The ai category sets and resets model and thinking in config.toml.
func TestSettings_AIModelAndThinking(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(path, config.Config{}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", ConfigPath: path})

	tm.Send(alt("3"))
	waitForText(t, tm, "no hosts yet")
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlH})
	waitForText(t, tm, "categories  j k category")
	tm.Send(runes("G"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Send(runes("j"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Type("gateway/heavy-1")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "model         gateway/heavy-1")

	tm.Send(runes("j"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "thinking      off")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	assert.Equal(t, "gateway/heavy-1", got.AI.Model)
	assert.Equal(t, config.ThinkingOff, got.AI.Thinking)
}

// A host's settings and repositories line up in columns whatever the
// repositories are called, and no line passes the window.
func TestSettings_ValuesLineUp(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Hosts: []config.Host{{Name: "github.concur.com", Repos: []config.Repo{
		{Name: "strat/kms-lite"},
		{Name: "strat/go-tenant-routing-datasource", Watch: config.WatchInvolved},
		{Name: "plz/cmk"},
	}}}}
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg})
	tm.Send(alt("3"))
	waitForText(t, tm, "plz/cmk")
	view := ansi.Strip(quit(t, tm))

	value := map[string]int{}
	watch := map[string]int{}
	for _, line := range strings.Split(view, "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), 120, "%q", line)
		for _, label := range []string{"sign in", "check every", "ai allowed"} {
			if i := strings.Index(line, label); i >= 0 && strings.Contains(line, "┃") {
				rest := line[i+len(label):]
				value[label] = lipgloss.Width(line[:i+len(label)]) + len(rest) - len(strings.TrimLeft(rest, " "))
			}
		}
		for _, repo := range []string{"strat/kms-lite", "datasource", "plz/cmk"} {
			if i := strings.Index(line, repo); i >= 0 {
				after := line[i+len(repo):]
				for _, w := range []string{" all ", " involved "} {
					if j := strings.Index(after, w); j >= 0 {
						watch[repo] = lipgloss.Width(line[:i+len(repo)]) + lipgloss.Width(after[:j])
					}
				}
			}
		}
	}
	require.Len(t, value, 3, view)
	assert.Equal(t, value["sign in"], value["check every"], view)
	assert.Equal(t, value["sign in"], value["ai allowed"], view)
	require.Len(t, watch, 3, view)
	assert.Equal(t, watch["strat/kms-lite"], watch["datasource"], view)
	assert.Equal(t, watch["strat/kms-lite"], watch["plz/cmk"], view)
	assert.NotContains(t, view, "N notify", "keys go in the box's edge, not in the rows")
}

// D on a repository leaves its draft pull requests out, and again lists
// them.
func TestSettings_Drafts(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Config{Hosts: []config.Host{{Name: "github.acme.internal", Repos: []config.Repo{{Name: "accounts/api"}}}}}
	require.NoError(t, config.Save(path, cfg))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg, ConfigPath: path})

	tm.Send(alt("3"))
	waitForText(t, tm, "check every")
	tm.Send(runes("G"))
	tm.Send(runes("k"))
	waitForText(t, tm, "D drafts listed or left out")
	tm.Send(runes("D"))
	waitForText(t, tm, "accounts/api  all    no")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	require.Len(t, got.Hosts, 1)
	require.Len(t, got.Hosts[0].Repos, 1)
	assert.False(t, got.Hosts[0].Repos[0].ListsDrafts())
}

func TestSettings_NumberedCategories(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Hosts: []config.Host{{Name: "github.acme.internal", Repos: []config.Repo{{Name: "accounts/api"}}}}}
	tests := []struct {
		name string
		keys []tea.KeyMsg
		want []string
	}{
		{name: "the categories are numbered, + add a host isn't", want: []string{"1 github.acme.internal", "  + add a host", "2 appearance", "4 ai"}},
		{name: "a digit opens a category", keys: []tea.KeyMsg{runes("3")}, want: []string{"diff layout", " settings  "}},
		{name: "a digit works from the categories too", keys: []tea.KeyMsg{runes("h"), runes("2")}, want: []string{"theme", " settings  "}},
		{name: "? lists D", keys: []tea.KeyMsg{runes("?")}, want: []string{"D", "on a repository: whether draft pull requests are listed"}},
		{name: "] goes to the next category", keys: []tea.KeyMsg{runes("]")}, want: []string{"▸ 2 appearance"}},
		{name: "[ wraps to the last", keys: []tea.KeyMsg{runes("[")}, want: []string{"▸ 4 ai"}},
		{name: "the header names a repository row", keys: []tea.KeyMsg{runes("G"), runes("k")}, want: []string{"│ github.acme.internal › accounts/api"}},
		{name: "the categories name [ ] while a category has the focus", want: []string{"╰─ [ ] category ─"}},
		{name: "and their own keys once they have it", keys: []tea.KeyMsg{runes("h")}, want: []string{"┗━ j k category"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg})
			tm.Send(alt("3"))
			waitForText(t, tm, "check every")

			for _, k := range tt.keys {
				tm.Send(k)
			}
			view := ansi.Strip(quit(t, tm))

			for _, w := range tt.want {
				assert.Contains(t, view, w)
			}
		})
	}
}

// A change made on the page in Pi Roam shows here, and a later change here
// keeps it.
func TestSettings_TakesOverWhatWasChangedElsewhere(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Config{Hosts: []config.Host{{Name: "github.acme.internal", Repos: []config.Repo{{Name: "accounts/api"}}}}}
	require.NoError(t, config.Save(path, cfg))
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db, Config: cfg, ConfigPath: path})
	tm.Send(alt("3"))
	waitForText(t, tm, "accounts/api")

	require.NoError(t, config.Save(path, config.Config{Hosts: []config.Host{
		{Name: "github.acme.internal", Repos: []config.Repo{{Name: "accounts/api"}, {Name: "platform/hooks"}}},
	}}))
	waitForText(t, tm, "platform/hooks")
	tm.Send(runes("j"))
	tm.Send(runes("j"))
	tm.Send(runes("j"))
	waitForText(t, tm, "C discussions")
	tm.Send(runes("C"))
	waitForText(t, tm, "saved")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	require.Len(t, got.Hosts[0].Repos, 2)
	assert.True(t, got.Hosts[0].Repos[0].FollowsDiscussions())
}
