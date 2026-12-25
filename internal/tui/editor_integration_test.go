//go:build integration

package tui_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/tui"
)

// editorRun is what the reviewer's editor was asked to open.
type editorRun struct {
	line, path, mode, text string
}

// recordingEditor sets $EDITOR to a script that writes down what it opens,
// and returns a function that waits for it to run.
func recordingEditor(t *testing.T) func() editorRun {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "editor")
	require.NoError(t, os.WriteFile(script, []byte(`#!/bin/sh
cp "$2" "`+dir+`/text"
ls -l "$2" | cut -c1-10 > "`+dir+`/mode"
printf '%s\n%s\n' "$1" "$2" > "`+dir+`/args.new"
mv "`+dir+`/args.new" "`+dir+`/args"
`), 0o700))
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", script)
	read := func(name string) string {
		out, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return ""
		}
		return string(out)
	}
	return func() editorRun {
		t.Helper()
		require.Eventually(t, func() bool { return read("args") != "" }, waitFor, 10*time.Millisecond, "the editor never ran")
		args := strings.Split(strings.TrimSpace(read("args")), "\n")
		require.Len(t, args, 2)
		return editorRun{line: args[0], path: args[1], mode: strings.TrimSpace(read("mode")), text: read("text")}
	}
}

func TestReview_EditorOpensTheVersionUnderReview(t *testing.T) {
	const (
		added   = "sum + sum/10"
		removed = "items up."
	)
	tests := []struct {
		name string
		// place returns the folder to review from, given a checkout of the
		// change's head.
		place  func(t *testing.T, repo string) string
		search string
		// checkout is true when the reviewer's own file should open.
		checkout bool
		line     string
		text     string
	}{
		{
			name:  "a checkout at the change's head opens its own file",
			place: func(_ *testing.T, repo string) string { return repo }, search: added,
			checkout: true, line: "+14", text: "return sum + sum/10",
		},
		{
			name: "a folder inside the checkout finds the file from the root",
			place: func(t *testing.T, repo string) string {
				dir := filepath.Join(repo, "docs")
				require.NoError(t, os.Mkdir(dir, 0o700))
				return dir
			},
			search: added, checkout: true, line: "+14", text: "return sum + sum/10",
		},
		{
			name: "a checkout at another commit opens a copy",
			place: func(t *testing.T, repo string) string {
				out, err := exec.Command("git", "-C", repo, "checkout", "-q", "main").CombinedOutput()
				require.NoError(t, err, "%s", out)
				return repo
			},
			search: added, line: "+14", text: "return sum + sum/10",
		},
		{
			name: "trail watch's bare clone opens a copy",
			place: func(t *testing.T, repo string) string {
				bare := filepath.Join(t.TempDir(), "shop.git")
				out, err := exec.Command("git", "clone", "-q", "--bare", repo, bare).CombinedOutput()
				require.NoError(t, err, "%s", out)
				return bare
			},
			search: added, line: "+14", text: "return sum + sum/10",
		},
		{
			name:  "a removed line opens the old version",
			place: func(_ *testing.T, repo string) string { return repo }, search: removed,
			line: "+8", text: "items up.\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ran := recordingEditor(t)
			repo := shopRepo(t)
			tm := run(t, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test",
				Review: &tui.Review{Repo: tt.place(t, repo), Base: "main", Head: "feature"},
			})
			waitForText(t, tm, "1 path through the change")
			tm.Send(runes("1"))
			waitForText(t, tm, "return sum + sum/10")
			tm.Send(runes("/"))
			tm.Type(tt.search)
			tm.Send(tea.KeyMsg{Type: tea.KeyEnter})

			tm.Send(runes("e"))
			got := ran()

			assert.Equal(t, tt.line, got.line)
			assert.Contains(t, got.text, tt.text)
			if tt.checkout {
				own, err := filepath.EvalSymlinks(filepath.Join(repo, "shop.go"))
				require.NoError(t, err)
				assert.Equal(t, own, got.path)
			} else {
				assert.NotContains(t, got.path, repo)
				assert.Equal(t, "shop.go", filepath.Base(got.path), "the editor needs the name to know the language")
				assert.Equal(t, "-r--------", got.mode)
				assert.Eventually(t, func() bool { _, err := os.Stat(got.path); return os.IsNotExist(err) },
					waitFor, 10*time.Millisecond, "the copy is gone once the editor closes")
			}
			// ctrl+c would go to the editor while it is still closing.
			tm.Send(tea.QuitMsg{})
			tm.WaitFinished(t, teatest.WithFinalTimeout(waitFor))
		})
	}
}

// askingEditor sets $EDITOR to a script that shows it is open and the keys it
// is given, until ctrl+x closes it. Off a terminal, where a test's full screen
// is, it only leaves a file behind.
func askingEditor(t *testing.T) (full string) {
	t.Helper()
	full = filepath.Join(t.TempDir(), "full")
	script := filepath.Join(t.TempDir(), "editor")
	require.NoError(t, os.WriteFile(script, []byte(`#!/bin/sh
[ -t 1 ] || { touch "`+full+`"; exit; }
[ -n "$EDITOR_PID" ] && echo $$ > "$EDITOR_PID"
stty raw -echo
printf 'editing line %s\r\n' "$1"
while key=$(dd bs=1 count=1 2>/dev/null | od -An -tx1 | tr -d ' '); do
	[ "$key" = 18 ] && exit "${EDITOR_STATUS:-0}"
	printf '<%s>' "$key"
done
`), 0o700))
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", script)
	return full
}

func shopOnTheTotal(t *testing.T) *teatest.TestModel {
	t.Helper()
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: shopRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("1"))
	waitForText(t, tm, "return sum + sum/10")
	tm.Send(runes("/"))
	tm.Type("sum/10")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	return tm
}

func TestReview_FloatingEditor(t *testing.T) {
	askingEditor(t)
	ctrlX := tea.KeyMsg{Type: tea.KeyCtrlX}

	t.Run("floats over the diff and has every key", func(t *testing.T) {
		tm := shopOnTheTotal(t)
		tm.Send(runes("e"))
		waitForText(t, tm, "editing line +14")

		tm.Send(runes("q"))
		tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
		tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
		waitForText(t, tm, "<71><1b><03>")
		tm.Send(tea.WindowSizeMsg{Width: 100, Height: 30})
		waitForAll(t, tm, "shop.go  your file", "╭─ review", "quit your editor to close it")
		tm.Send(ctrlX)
		waitForText(t, tm, "tab box")
		view := ansi.Strip(quit(t, tm))

		assert.NotContains(t, view, "editing line", "the float is gone")
		assert.Contains(t, view, "return sum + sum/10")
	})
	t.Run("an editor that fails says so", func(t *testing.T) {
		t.Setenv("EDITOR_STATUS", "3")
		tm := shopOnTheTotal(t)
		tm.Send(runes("e"))
		waitForText(t, tm, "editing line +14")

		tm.Send(ctrlX)
		waitForAll(t, tm, "couldn't run your editor", "exit status 3")
		quit(t, tm)
	})
	t.Run("an editor that isn't there says so", func(t *testing.T) {
		t.Setenv("EDITOR", "trail-no-such-editor")
		tm := shopOnTheTotal(t)
		tm.Send(runes("e"))
		waitForText(t, tm, "couldn't run your editor")
		quit(t, tm)
	})
	t.Run("the app takes it along when it stops", func(t *testing.T) {
		tm := shopOnTheTotal(t)
		tm.Send(runes("e"))
		waitForText(t, tm, "editing line +14")

		tm.Send(tea.QuitMsg{})
		tm.WaitFinished(t, teatest.WithFinalTimeout(waitFor))
	})
}

func TestReview_EditorFullScreen(t *testing.T) {
	full := askingEditor(t)
	tm := shopOnTheTotal(t)

	tm.Send(runes("E"))

	require.Eventually(t, func() bool { _, err := os.Stat(full); return err == nil }, waitFor, 10*time.Millisecond)
	view := ansi.Strip(quit(t, tm))
	assert.NotContains(t, view, "until you quit it")
}

// stopped ends the app from outside, as a signal does, and returns the last
// screen it drew.
func stopped(t *testing.T, tm *teatest.TestModel) string {
	t.Helper()
	tm.Send(tea.QuitMsg{})
	return ansi.Strip(tm.FinalModel(t, teatest.WithFinalTimeout(waitFor)).View())
}

func TestReview_HiddenEditor(t *testing.T) {
	askingEditor(t)
	ctrlZ := tea.KeyMsg{Type: tea.KeyCtrlZ}
	hidden := func(t *testing.T) *teatest.TestModel {
		t.Helper()
		tm := shopOnTheTotal(t)
		tm.Send(runes("e"))
		waitForText(t, tm, "editing line +14")
		tm.Send(runes("a"))
		waitForText(t, tm, "<61>")
		tm.Send(ctrlZ)
		waitForText(t, tm, "shop.go · ctrl+z")
		return tm
	}

	t.Run("gives the keys back to the review", func(t *testing.T) {
		tm := hidden(t)
		tm.Send(runes("?"))
		waitForText(t, tm, "next and previous change, across steps")
		tm.Send(runes("?"))
		view := stopped(t, tm)

		assert.NotContains(t, view, "editing line")
		assert.Contains(t, view, "return sum + sum/10")
	})
	t.Run("comes back as it was, from any screen", func(t *testing.T) {
		tm := hidden(t)
		tm.Send(alt("3"))
		waitForText(t, tm, "+ add a host")
		tm.Send(ctrlZ)
		waitForAll(t, tm, "editing line +14", "<61>")
		tm.Send(runes("b"))
		waitForText(t, tm, "<62>")
		view := stopped(t, tm)

		assert.Contains(t, view, "<61><62>", "the editor saw neither ctrl+z nor what was typed meanwhile")
	})
	t.Run("e brings it back rather than open another", func(t *testing.T) {
		tm := hidden(t)
		tm.Send(runes("g"))
		tm.Send(runes("g"))
		tm.Send(runes("e"))
		waitForAll(t, tm, "editing line +14", "<61>", "quit it to open another file")
		stopped(t, tm)
	})
	t.Run("quitting asks first", func(t *testing.T) {
		ctrlC := tea.KeyMsg{Type: tea.KeyCtrlC}
		tm := hidden(t)
		tm.Send(ctrlC)
		waitForText(t, tm, "shop.go is still open in your editor")
		tm.Send(runes("?"))
		waitForText(t, tm, "next and previous change, across steps")
		tm.Send(runes("?"))
		tm.Send(ctrlC)
		waitForText(t, tm, "shop.go is still open in your editor")
		tm.Send(ctrlC)
		tm.WaitFinished(t, teatest.WithFinalTimeout(waitFor))
	})
	t.Run("one that dies while hidden says so", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "pid")
		t.Setenv("EDITOR_PID", file)
		tm := hidden(t)
		out, err := os.ReadFile(file)
		require.NoError(t, err)
		require.NoError(t, exec.Command("kill", "-9", strings.TrimSpace(string(out))).Run())
		waitForText(t, tm, "couldn't run your editor")
		view := stopped(t, tm)

		assert.NotContains(t, view, "shop.go · ctrl+z")
	})
}

func TestReview_EditorSize(t *testing.T) {
	askingEditor(t)
	ctrlZ := tea.KeyMsg{Type: tea.KeyCtrlZ}
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Config{Editor: config.Editor{Size: 60}}
	edge := func(width int) string {
		return "quit your editor to close it " + strings.Repeat("━", width-47) + "┛"
	}
	tm := run(t, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test", Config: cfg, ConfigPath: path,
		Review: &tui.Review{Repo: shopRepo(t), Base: "main", Head: "feature"},
	})
	waitForText(t, tm, "1 path through the change")
	tm.Send(runes("1"))
	waitForText(t, tm, "return sum + sum/10")
	tm.Send(runes("e"))
	waitForAll(t, tm, "editing line", edge(120*60/100))

	tm.Send(ctrlZ)
	tm.Send(alt("3"))
	waitForText(t, tm, "+ add a host")
	tm.Send(runes("]"))
	waitForText(t, tm, "editor window")
	tm.Send(runes("G"))
	waitForText(t, tm, "editor window: [60%] · 70% · 80% · 90% · 100%")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "editor window: 60% · [70%] · 80% · 90% · 100%")
	tm.Send(ctrlZ)
	waitForAll(t, tm, "editing line", edge(120*70/100))
	stopped(t, tm)

	got, err := config.Load(path)
	require.NoError(t, err)
	assert.Equal(t, 70, got.Editor.Size)
}
