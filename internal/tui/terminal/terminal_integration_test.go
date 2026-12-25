//go:build integration

package terminal_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/tui/terminal"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

const waitFor = 10 * time.Second

// echo shows every byte it reads, control characters written as ^X.
const echo = "stty raw -echo; printf 'ready '; exec cat -v"

type session struct {
	*terminal.Terminal
	hangUp context.CancelFunc
}

func start(t *testing.T, script string) session {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	term, err := terminal.Start(ctx, &wg, []string{"sh", "-c", script}, terminal.Options{Width: 40, Height: 5})
	require.NoError(t, err)
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
	return session{Terminal: term, hangUp: cancel}
}

func (s session) text() string { return ansi.Strip(strings.Join(s.Rows(""), "\n")) }

func (s session) waitForText(t *testing.T, want string) {
	t.Helper()
	require.Eventually(t, func() bool { return strings.Contains(s.text(), want) }, waitFor, 5*time.Millisecond, "want %q", want)
}

// end waits for the program to end and returns why it did.
func (s session) end(t *testing.T) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), waitFor)
	defer cancel()
	for {
		ended, err := s.Next(ctx)
		if ended {
			return err
		}
		require.NoError(t, err)
	}
}

func TestTerminal_Key(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		key  tea.KeyMsg
		want string
	}{
		{name: "text", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("dd")}, want: "dd"},
		{name: "space", key: tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}, want: "ready  |"},
		{name: "esc", key: tea.KeyMsg{Type: tea.KeyEsc}, want: "^[|"},
		{name: "enter", key: tea.KeyMsg{Type: tea.KeyEnter}, want: "^M"},
		{name: "backspace", key: tea.KeyMsg{Type: tea.KeyBackspace}, want: "^?"},
		{name: "ctrl+c", key: tea.KeyMsg{Type: tea.KeyCtrlC}, want: "^C"},
		{name: "ctrl+w", key: tea.KeyMsg{Type: tea.KeyCtrlW}, want: "^W"},
		{name: "ctrl+]", key: tea.KeyMsg{Type: tea.KeyCtrlCloseBracket}, want: "^]"},
		{name: "ctrl+^", key: tea.KeyMsg{Type: tea.KeyCtrlCaret}, want: "^^"},
		{name: "alt and a letter", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j"), Alt: true}, want: "^[j"},
		{name: "an arrow", key: tea.KeyMsg{Type: tea.KeyUp}, want: "^[[A"},
		{name: "ctrl and an arrow", key: tea.KeyMsg{Type: tea.KeyCtrlRight}, want: "^[[1;5C"},
		{name: "shift+tab", key: tea.KeyMsg{Type: tea.KeyShiftTab}, want: "^[[Z"},
		{name: "a function key", key: tea.KeyMsg{Type: tea.KeyF5}, want: "^[[15~"},
		{name: "a paste", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a b"), Paste: true}, want: "a b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := start(t, echo)
			s.waitForText(t, "ready ")

			s.Key(tt.key)
			s.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("|")})

			s.waitForText(t, tt.want)
		})
	}
}

func TestTerminal_MouseIsForProgramsThatAsk(t *testing.T) {
	t.Parallel()
	click := tea.MouseMsg{X: 4, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	t.Run("asked", func(t *testing.T) {
		t.Parallel()
		s := start(t, `printf '\033[?1000h\033[?1006h';`+echo)
		s.waitForText(t, "ready ")
		s.Mouse(click)
		s.waitForText(t, "^[[<0;5;3M")
	})
	t.Run("didn't ask", func(t *testing.T) {
		t.Parallel()
		s := start(t, echo)
		s.waitForText(t, "ready ")
		s.Mouse(click)
		s.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("|")})
		s.waitForText(t, "ready |")
	})
}

// An editor that hangs must not take the app with it: typing and drawing go
// on, even when the program also asks the terminal something.
func TestTerminal_UnreadInputNeverBlocks(t *testing.T) {
	t.Parallel()
	s := start(t, `stty raw -echo; printf ready; sleep 1; printf '\033[6n\033[6nstill here'; exec sleep 60`)
	s.waitForText(t, "ready")

	typed := make(chan struct{})
	go func() {
		defer close(typed)
		s.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("x", 1<<20)), Paste: true})
	}()

	select {
	case <-typed:
	case <-time.After(waitFor):
		require.Fail(t, "typing blocked on a program that doesn't read")
	}
	s.waitForText(t, "still here")
}

func TestTerminal_Rows(t *testing.T) {
	t.Parallel()
	s := start(t, `printf 'a\033[31mb\033[m\r\n世界'; exec sleep 60`)
	s.waitForText(t, "世界")

	rows := s.Rows("\x1b[44m")

	require.Len(t, rows, 5)
	for _, r := range rows {
		assert.Equal(t, 40, ansi.StringWidth(r), "%q", r)
	}
	assert.Contains(t, rows[0], "\x1b[44ma", "a cell without colors takes the base ones")
	assert.Contains(t, rows[0], "\x1b[44m\x1b[31mb", "a colored cell keeps the base's background")
	assert.Contains(t, rows[1], "\x1b[7m ", "the cursor is drawn after the text")
	assert.NotContains(t, rows[0], "\x1b[7m")
}

func TestTerminal_Resize(t *testing.T) {
	t.Parallel()
	s := start(t, `trap 'stty size' WINCH; printf ready; while :; do sleep 0.05; done`)
	s.waitForText(t, "ready")

	require.NoError(t, s.Resize(30, 4))

	s.waitForText(t, "4 30")
	assert.Len(t, s.Rows(""), 4)
}

func TestTerminal_End(t *testing.T) {
	t.Parallel()
	t.Run("a clean exit", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, start(t, "exit 0").end(t))
	})
	t.Run("a resize that comes late is no error", func(t *testing.T) {
		t.Parallel()
		s := start(t, "exit 0")
		require.NoError(t, s.end(t))
		require.NoError(t, s.Resize(30, 4))
	})
	t.Run("a failure says so", func(t *testing.T) {
		t.Parallel()
		require.ErrorContains(t, start(t, "exit 3").end(t), "exit status 3")
	})
	t.Run("a program that ignores the hang up is killed", func(t *testing.T) {
		t.Parallel()
		s := start(t, `trap '' HUP; printf ready; while :; do sleep 0.05; done`)
		s.waitForText(t, "ready")
		s.hangUp()
		require.Error(t, s.end(t))
	})
	t.Run("a program that isn't there", func(t *testing.T) {
		t.Parallel()
		var wg sync.WaitGroup
		_, err := terminal.Start(context.Background(), &wg, []string{"trail-no-such-editor"}, terminal.Options{Width: 40, Height: 5})
		require.ErrorContains(t, err, "trail-no-such-editor")
	})
}
