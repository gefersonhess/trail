package tui_test

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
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

	tm.Send(runes("3"))
	waitForText(t, tm, "hosts and repositories")
	for _, k := range []string{"j", "j", "j"} {
		tm.Send(runes(k))
	}
	tm.Send(runes(" "))
	waitForText(t, tm, "ai allowed   yes")
	tm.Send(runes("j"))
	tm.Send(runes("w"))
	waitForText(t, tm, "only where I'm involved")
	tm.Send(runes("d"))
	tm.Send(runes("a"))
	waitForText(t, tm, "repository owner/name")
	tm.Type("platform/hooks")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "platform/hooks")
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

func TestSettings_AddsAHost(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "trail", "config.toml")
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", ConfigPath: path})

	tm.Send(runes("3"))
	waitForText(t, tm, "no hosts yet")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Type("github.example.corp")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "sign in      my gh login")
	tm.Send(runes("j"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	view := quit(t, tm)

	assert.True(t, strings.Contains(view, "a token in the system keychain"), view)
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

	tm.Send(runes("3"))
	waitForText(t, tm, "my gh login")
	tm.Send(runes("j"))
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "environment variable with the token")
	tm.Type("ACME_GITHUB_PAT")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "$ACME_GITHUB_PAT")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	require.Len(t, got.Hosts, 1)
	assert.Equal(t, config.SignInEnv, got.Hosts[0].SignIn)
	assert.Equal(t, "ACME_GITHUB_PAT", got.Hosts[0].TokenEnv)
}
