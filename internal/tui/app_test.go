package tui_test

import (
	"bytes"
	"context"
	"io"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/tui"
)

// waitFor is how long a test waits for a screen to show what it expects. The
// server answers in milliseconds; the slack is for a loaded CI machine.
const waitFor = 10 * time.Second

func TestMain(m *testing.M) {
	// Golden screens record the colors, so they are drawn the same on every
	// machine whatever its terminal.
	lipgloss.SetColorProfile(termenv.TrueColor)
	// teatest waits for SIGINT in a goroutine of its own for the life of the
	// process; every goroutine the app or the server starts must still end.
	goleak.VerifyTestMain(m, goleak.IgnoreTopFunction("github.com/charmbracelet/x/exp/teatest.NewTestModel.func2"))
}

func TestApp_Inbox(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"solarized-dark", "solarized-light", "night", "terminal"} {
		t.Run(theme, func(t *testing.T) {
			t.Parallel()
			tm := run(t, tui.Options{Theme: themeNamed(t, theme), Version: "test"})
			waitForText(t, tm, "trail main..feature")

			view := quit(t, tm)

			golden.RequireEqual(t, []byte(view))
		})
	}
}

func TestApp_Keys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		keys    []tea.KeyMsg
		want    string
		notWant string
	}{
		{name: "tab goes to the review", keys: keys(tea.KeyTab), want: "No review open"},
		{name: "tab twice goes to settings", keys: keys(tea.KeyTab, tea.KeyTab), want: "hosts and repositories"},
		{name: "tab wraps around", keys: keys(tea.KeyTab, tea.KeyTab, tea.KeyTab), want: "pull requests waiting on you"},
		{name: "shift+tab goes back to settings", keys: keys(tea.KeyShiftTab), want: "hosts and repositories"},
		{name: "a number picks a screen", keys: []tea.KeyMsg{runes("2")}, want: "No review open"},
		{name: "? shows the keys", keys: []tea.KeyMsg{runes("?")}, want: "next and previous screen"},
		{
			name: "q closes the keys before it quits", keys: []tea.KeyMsg{runes("?"), runes("q")},
			want: "pull requests waiting on you", notWant: "next and previous screen",
		},
		{
			name: "esc closes the keys", keys: []tea.KeyMsg{runes("?"), {Type: tea.KeyEsc}},
			want: "pull requests waiting on you", notWant: "next and previous screen",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test"})
			waitForText(t, tm, "trail main..feature")

			for _, k := range tt.keys {
				tm.Send(k)
			}
			view := quit(t, tm)

			assert.Contains(t, view, tt.want)
			if tt.notWant != "" {
				assert.NotContains(t, view, tt.notWant)
			}
		})
	}
}

// run starts the app against a real server over in-memory pipes, as
// cmd/trail does, at the size the screens were designed for.
func run(t *testing.T, opts tui.Options) *teatest.TestModel {
	t.Helper()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		assert.NoError(t, server.Serve(context.Background(), toServer, fromServer, server.Config{Version: "test"}))
		assert.NoError(t, fromServer.Close())
	}()
	app := tui.New(context.Background(), toApp, fromApp, opts)
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	return teatest.NewTestModel(t, app, teatest.WithInitialTermSize(120, 40))
}

// waitForText waits until the screen shows text, reading the colours out:
// a styled box can put them between any two letters.
func waitForText(t *testing.T, tm *teatest.TestModel, text string) {
	t.Helper()
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains([]byte(ansi.Strip(string(out))), []byte(text))
	}, teatest.WithDuration(waitFor))
}

// quit presses ctrl+c and returns the last screen the app drew.
func quit(t *testing.T, tm *teatest.TestModel) string {
	t.Helper()
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	return tm.FinalModel(t, teatest.WithFinalTimeout(waitFor)).View()
}

func themeNamed(t *testing.T, name string) tui.Theme {
	t.Helper()
	theme, err := tui.ThemeNamed(name)
	require.NoError(t, err)
	return theme
}

func keys(types ...tea.KeyType) []tea.KeyMsg {
	msgs := make([]tea.KeyMsg, 0, len(types))
	for _, k := range types {
		msgs = append(msgs, tea.KeyMsg{Type: k})
	}
	return msgs
}

func runes(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}
