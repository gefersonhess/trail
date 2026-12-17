package tui_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/tui"
)

// Every screen and pane, drawn at a narrow, the designed and a wide window,
// keeps every line inside the window, under the header and over the status
// line.
func TestApp_EveryScreenAtThreeWidths(t *testing.T) {
	t.Parallel()
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	screens := []struct {
		name string
		opts func(t *testing.T) tui.Options
		// ready is on screen once the app has what it draws.
		ready string
		keys  []tea.KeyMsg
	}{
		{name: "inbox without trail watch", ready: "trail main..feature"},
		{name: "inbox", opts: inboxOpts, ready: "pull requests"},
		{name: "inbox, sections focused", opts: inboxOpts, ready: "pull requests", keys: []tea.KeyMsg{runes("h")}},
		{name: "inbox keys", opts: inboxOpts, ready: "pull requests", keys: []tea.KeyMsg{runes("?")}},
		{name: "no review open", ready: "trail main..feature", keys: []tea.KeyMsg{alt("2")}},
		{name: "settings", opts: settingsOpts, ready: "trail main..feature", keys: []tea.KeyMsg{alt("3")}},
		{name: "settings categories", opts: settingsOpts, ready: "trail main..feature", keys: []tea.KeyMsg{alt("3"), runes("h")}},
		{name: "review rail", opts: reviewOpts, ready: "Server.setupBackup"},
		{name: "review diff", opts: reviewOpts, ready: "Server.setupBackup", keys: []tea.KeyMsg{enter}},
		{name: "review diff, rail hidden", opts: reviewOpts, ready: "Server.setupBackup", keys: []tea.KeyMsg{enter, runes("\\")}},
		{name: "review threads", opts: reviewOpts, ready: "Server.setupBackup", keys: []tea.KeyMsg{runes("T")}},
		{name: "review commits", opts: reviewOpts, ready: "Server.setupBackup", keys: []tea.KeyMsg{runes("C")}},
		{name: "review send", opts: reviewOpts, ready: "Server.setupBackup", keys: []tea.KeyMsg{runes("S")}},
		{name: "review keys", opts: reviewOpts, ready: "Server.setupBackup", keys: []tea.KeyMsg{enter, runes("?")}},
		{name: "review find", opts: reviewOpts, ready: "Server.setupBackup", keys: []tea.KeyMsg{{Type: tea.KeyCtrlP}}},
	}
	for _, sc := range screens {
		for _, width := range []int{70, 120, 200} {
			t.Run(fmt.Sprintf("%s at %d", sc.name, width), func(t *testing.T) {
				t.Parallel()
				opts := tui.Options{}
				if sc.opts != nil {
					opts = sc.opts(t)
				}
				opts.Theme, opts.Version = themeNamed(t, "solarized-dark"), "test"
				const height = 40
				tm := runSized(t, opts, width, height)
				waitForText(t, tm, sc.ready)
				for _, k := range sc.keys {
					tm.Send(k)
				}
				lines := strings.Split(quit(t, tm), "\n")

				require.Len(t, lines, height)
				for i, l := range lines {
					assert.LessOrEqual(t, lipgloss.Width(l), width, "line %d: %q", i, ansi.Strip(l))
				}
				assert.True(t, strings.HasPrefix(ansi.Strip(lines[0]), " trail "), "the header: %q", ansi.Strip(lines[0]))
				assert.Contains(t, ansi.Strip(lines[height-1]), "? keys", "the status line")
			})
		}
	}
}

// runSized is run at a window of width by height.
func runSized(t *testing.T, opts tui.Options, width, height int) *teatest.TestModel {
	t.Helper()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if opts.Review != nil && opts.Review.Repo == "/src/app" {
			typeServer(t, toServer, fromServer)
			return
		}
		longFileServer(t, toServer, fromServer)
	}()
	app := tui.New(context.Background(), toApp, fromApp, opts)
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	return teatest.NewTestModel(t, app, teatest.WithInitialTermSize(width, height))
}

func inboxOpts(t *testing.T) tui.Options {
	db, _ := inboxStore(t)
	return tui.Options{Store: db}
}

func settingsOpts(*testing.T) tui.Options {
	return tui.Options{Config: config.Config{Hosts: []config.Host{{Name: "github.acme.internal", Repos: []config.Repo{{Name: "accounts/api"}}}}}}
}

func reviewOpts(*testing.T) tui.Options {
	return tui.Options{Review: &tui.Review{Repo: "/src/app", Base: "main", Head: "feature"}}
}
