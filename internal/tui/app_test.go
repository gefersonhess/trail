package tui_test

import (
	"bytes"
	"context"
	"io"
	"strings"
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
	// Times show in the reviewer's zone; three hours behind UTC, every
	// machine draws them the same and none mistakes UTC for local.
	time.Local = time.FixedZone("UTC-3", -3*60*60)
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
		{name: "gt goes to the review", keys: []tea.KeyMsg{runes("g"), runes("t")}, want: "No review open"},
		{name: "gt twice goes to settings", keys: []tea.KeyMsg{runes("g"), runes("t"), runes("g"), runes("t")}, want: "+ add a host"},
		{name: "gt wraps around", keys: []tea.KeyMsg{runes("g"), runes("t"), runes("g"), runes("t"), runes("g"), runes("t")}, want: "pull requests waiting on you"},
		{name: "gT goes back to settings", keys: []tea.KeyMsg{runes("g"), runes("T")}, want: "+ add a host"},
		{name: "alt and a number picks a screen", keys: []tea.KeyMsg{alt("2")}, want: "No review open"},
		{name: "alt+3 opens settings", keys: []tea.KeyMsg{alt("3")}, want: "+ add a host"},
		{name: "a bare number stays on the screen", keys: []tea.KeyMsg{runes("2")}, want: "pull requests waiting on you", notWant: "No review open"},
		{name: "esc goes back to the screen before", keys: []tea.KeyMsg{alt("3"), {Type: tea.KeyEsc}, {Type: tea.KeyEsc}}, want: "pull requests waiting on you", notWant: "+ add a host"},
		{name: "q in a category goes to the categories first", keys: []tea.KeyMsg{alt("3"), runes("q")}, want: "categories  j k category"},
		{name: "q goes back before it quits", keys: []tea.KeyMsg{alt("2"), alt("3"), runes("q"), runes("q")}, want: "No review open"},
		{name: "back visits each screen once", keys: []tea.KeyMsg{alt("2"), alt("3"), alt("2"), runes("q"), runes("q"), runes("q")}, want: "pull requests waiting on you"},
		{name: "the header names the screen", keys: []tea.KeyMsg{alt("3")}, want: "settings  │ + add a host"},
		{name: "the status line names the box and the global keys", keys: []tea.KeyMsg{alt("3")}, want: "tab box  ? keys"},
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
			view := ansi.Strip(quit(t, tm))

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
	return runOn(t, opts, func(in io.Reader, out io.Writer) error {
		return server.Serve(context.Background(), in, out, server.Config{Version: "test"})
	})
}

func runOn(t *testing.T, opts tui.Options, serve func(in io.Reader, out io.Writer) error) *teatest.TestModel {
	t.Helper()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		assert.NoError(t, serve(toServer, fromServer))
		assert.NoError(t, fromServer.Close())
	}()
	app := tui.New(context.Background(), toApp, fromApp, opts)
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	var model tea.Model = app
	if opts.Page {
		model = webPage{app}
	}
	return teatest.NewTestModel(t, model, teatest.WithInitialTermSize(120, 40))
}

// webPage shows the text of the app's pages, one row a line, as the program
// behind a web page draws them in place of the terminal's screen.
type webPage struct{ *tui.App }

func (w webPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := w.App.Update(msg)
	return w, cmd
}

func (w webPage) View() string {
	p := w.Page()
	var out strings.Builder
	write := func(b tui.PageBox) {
		out.WriteString(b.Title + " " + b.Tag + "\n")
		for _, r := range b.Rows {
			out.WriteString(spansText(r.Spans) + "  " + spansText(r.Other) + "\n")
		}
	}
	if p.Popup != nil {
		write(p.Popup.PageBox)
	}
	for _, c := range p.Columns {
		for _, b := range c.Boxes {
			write(b)
		}
	}
	return out.String()
}

// imageOnPage stands for the cells a page draws a picture over.
const imageOnPage = "[picture]"

func spansText(spans []tui.PageSpan) string {
	var out strings.Builder
	for _, s := range spans {
		if s.Picture != nil {
			out.WriteString(imageOnPage)
		}
		out.WriteString(s.Text)
	}
	return out.String()
}

// waitForText waits until the screen shows text, reading the colours out:
// a styled box can put them between any two letters.
func waitForText(t testing.TB, tm *teatest.TestModel, text string) {
	t.Helper()
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		return bytes.Contains([]byte(ansi.Strip(string(out))), []byte(text))
	}, teatest.WithDuration(waitFor))
}

// waitForAll waits until the screen has shown every one of texts, in any
// order and on any frame.
func waitForAll(t testing.TB, tm *teatest.TestModel, texts ...string) {
	t.Helper()
	teatest.WaitFor(t, tm.Output(), func(out []byte) bool {
		seen := ansi.Strip(string(out))
		for _, text := range texts {
			if !strings.Contains(seen, text) {
				return false
			}
		}
		return true
	}, teatest.WithDuration(waitFor))
}

// quit presses ctrl+c and returns the last screen the app drew.
func quit(t testing.TB, tm *teatest.TestModel) string {
	t.Helper()
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	return tm.FinalModel(t, teatest.WithFinalTimeout(waitFor)).View()
}

func themeNamed(t testing.TB, name string) tui.Theme {
	t.Helper()
	theme, err := tui.ThemeNamed(name, nil)
	require.NoError(t, err)
	return theme
}

func runes(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func alt(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Alt: true}
}

// TestApp_QuitsAtTheTop checks that q leaves the app only once there is no
// level or screen left to go back to.
func TestApp_QuitsAtTheTop(t *testing.T) {
	t.Parallel()
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test"})
	waitForText(t, tm, "trail main..feature")

	tm.Send(alt("3"))
	waitForText(t, tm, "+ add a host")
	tm.Send(runes("q"))
	tm.Send(runes("q"))
	tm.Send(runes("q"))

	view := ansi.Strip(tm.FinalModel(t, teatest.WithFinalTimeout(waitFor)).View())
	assert.Contains(t, view, "pull requests waiting on you", "the second q goes back to the inbox, the third quits")
}

// An empty or loading screen is a box holding a muted message.
func TestApp_EmptyStatesAreBoxes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		keys []tea.KeyMsg
		want string
	}{
		{name: "the inbox without trail watch", want: "╭─ inbox ─"},
		{name: "no review open", keys: []tea.KeyMsg{alt("2")}, want: "╭─ review ─"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test"})
			waitForText(t, tm, "trail main..feature")
			for _, k := range tt.keys {
				tm.Send(k)
			}
			view := ansi.Strip(quit(t, tm))

			assert.Contains(t, view, tt.want)
			assert.Contains(t, view, "trail main..feature")
		})
	}
}
