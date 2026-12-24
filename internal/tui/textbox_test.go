package tui_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/tui"
)

func statusLine(view string) string {
	lines := strings.Split(ansi.Strip(view), "\n")
	return lines[len(lines)-1]
}

// Every box over a review answers Vim's keys: typing, then dw in normal
// mode, then closing.
func TestTextBox_InAReview(t *testing.T) {
	t.Parallel()
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	tests := []struct {
		name string
		open []tea.KeyMsg
	}{
		{name: "search", open: []tea.KeyMsg{runes("/")}},
		{name: "finder", open: []tea.KeyMsg{{Type: tea.KeyCtrlP}}},
		{name: "comment", open: []tea.KeyMsg{runes("c"), runes("c")}},
		{name: "note", open: []tea.KeyMsg{runes("g"), runes("n")}},
		{name: "keys filter", open: []tea.KeyMsg{runes("?"), runes("/")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			view := func(more ...tea.KeyMsg) string {
				return openLongFile(t, config.Review{}, append(tt.open[:len(tt.open):len(tt.open)], more...)...).View()
			}

			typed := view(runes("zebra"), runes(" "), runes("quark"))
			assert.Contains(t, statusLine(typed), "INSERT")
			assert.Contains(t, ansi.Strip(typed), "zebra quark")

			edited := view(runes("zebra quark"), esc, runes("0"), runes("d"), runes("w"))
			assert.Contains(t, statusLine(edited), "NORMAL")
			assert.NotContains(t, ansi.Strip(edited), "zebra")
			assert.Contains(t, ansi.Strip(edited), "quark")

			assert.Contains(t, statusLine(view(runes("ab"), esc, runes("v"))), "VISUAL")

			closed := view(runes("zebra"), esc, runes("q"), runes("q"))
			assert.NotContains(t, statusLine(closed), "NORMAL")
			assert.NotContains(t, ansi.Strip(closed), "zebra")
		})
	}
}

func TestTextBox_KeepsUnsavedText(t *testing.T) {
	t.Parallel()
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	view := func(keys ...tea.KeyMsg) string {
		return ansi.Strip(openLongFile(t, config.Review{}, append([]tea.KeyMsg{runes("c"), runes("c"), runes("zebra")}, keys...)...).View())
	}

	assert.Contains(t, view(esc, esc, esc, esc), "zebra", "esc never drops text")
	once := view(esc, runes("q"))
	assert.Contains(t, once, "zebra")
	assert.Contains(t, once, "q again drops it")
	assert.Contains(t, view(esc, runes("q"), runes("x"), runes("q")), "zebr", "a change after the warning asks again")
	assert.NotContains(t, view(esc, runes("q"), runes("q")), "zebra")
}

func TestTextBox_InSettings(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(path, config.Config{}))
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", ConfigPath: path})
	tm.Send(alt("3"))
	waitForText(t, tm, "no hosts yet")
	tm.Send(runes("a"))
	waitForText(t, tm, "INSERT")
	tm.Type("old.example.com")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "NORMAL")
	tm.Type("0cwgithub")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "saved")
	quit(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	require.Len(t, got.Hosts, 1)
	assert.Equal(t, "github.example.com", got.Hosts[0].Name)
}

func TestTextBox_InTheInbox(t *testing.T) {
	t.Parallel()
	db, _ := inboxStore(t)
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db})
	waitForText(t, tm, "Store user emails on signup")
	tm.Send(runes("/"))
	tm.Type("zebra")
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	waitForText(t, tm, "NORMAL")
	tm.Type("ccstore")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "/store")
	quit(t, tm)
}

func TestTextBox_AskingTheAI(t *testing.T) {
	t.Parallel()
	opts := tui.Options{
		Config: config.Config{AI: config.AI{Agent: config.AgentClaude}},
		Agent:  func(context.Context, config.AI, string) (string, error) { return "", nil },
	}
	view := func(keys ...tea.KeyMsg) string {
		return openLongFileUntil(t, opts, "", append([]tea.KeyMsg{runes("i"), runes("zebra quark")}, keys...)...).View()
	}
	esc := tea.KeyMsg{Type: tea.KeyEsc}

	assert.Contains(t, statusLine(view()), "INSERT")
	edited := view(esc, runes("0"), runes("d"), runes("w"))
	assert.Contains(t, statusLine(edited), "NORMAL")
	assert.NotContains(t, ansi.Strip(edited), "zebra")
	assert.Contains(t, ansi.Strip(edited), "quark")
	assert.NotContains(t, ansi.Strip(view(esc, esc)), "quark")
}
