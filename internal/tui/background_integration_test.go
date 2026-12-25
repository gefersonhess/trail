//go:build integration

package tui_test

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/tui"
)

// unpainted are the lines of a screen with a cell drawn on the terminal's
// own background, each with those cells marked.
func unpainted(screen string) []string {
	var out []string
	for _, line := range strings.Split(screen, "\n") {
		var plain strings.Builder
		painted, bare := false, false
		var state byte
		for rest := line; rest != ""; {
			seq, width, n, next := ansi.DecodeSequence(rest, state, nil)
			rest, state = rest[n:], next
			if width > 0 {
				if !painted {
					bare = true
					seq = strings.Repeat("¤", width)
				}
				plain.WriteString(seq)
				continue
			}
			params, ok := strings.CutSuffix(seq, "m")
			if !ok || !strings.HasPrefix(params, "\x1b[") {
				continue
			}
			switch params = strings.TrimPrefix(params, "\x1b["); {
			case params == "" || params == "0" || params == "49":
				painted = false
			case strings.Contains(params, "48;2;"):
				painted = true
			}
		}
		if bare {
			out = append(out, plain.String())
		}
	}
	return out
}

// The theme's background covers every cell of a box, also where a row
// starts with a gutter, an indent or nothing.
func TestApp_PaintsEveryCell(t *testing.T) {
	t.Parallel()
	discussion := func(t *testing.T) *teatest.TestModel {
		t.Helper()
		return runDiagrams(t, &discussionGitHub{body: longBody()}, nil, config.Config{})
	}
	shop := func(t *testing.T) *teatest.TestModel {
		t.Helper()
		tm := run(t, tui.Options{
			Theme: themeNamed(t, "solarized-dark"), Version: "test",
			Config: config.Config{AI: config.AI{Agent: config.AgentClaude}},
			Agent:  func(context.Context, config.AI, string) (string, error) { return "", nil },
			Review: &tui.Review{Repo: shopRepo(t), Base: "main", Head: "feature"},
		})
		tm.Send(tea.WindowSizeMsg{Width: 160, Height: 46})
		waitForText(t, tm, "1 path through the change")
		return tm
	}
	tests := []struct {
		name string
		open func(t *testing.T) *teatest.TestModel
		keys []string
		want string
	}{
		{name: "a discussion", open: discussion, want: "Paragraph 01"},
		{name: "its body", open: discussion, keys: []string{"g", "g", "l"}, want: "j k line"},
		{name: "its body, selecting", open: discussion, keys: []string{"g", "g", "l", "V"}, want: "selected"},
		{name: "a thread", open: discussion, keys: []string{"l"}, want: "▸ alice · Jan 1"},
		{name: "the keys", open: discussion, keys: []string{"?"}, want: "keys · discussion"},
		{name: "a comment being written", open: discussion, keys: []string{"c"}, want: "comment · ¶418"},
		{name: "a review", open: shop, want: "main..feature"},
		{name: "its send pane", open: shop, keys: []string{"S"}, want: "verdict"},
		{name: "asking the ai", open: shop, keys: []string{"i"}, want: "Ask a question"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := tt.open(t)
			for _, k := range tt.keys {
				tm.Send(runes(k))
			}
			if len(tt.keys) > 0 {
				waitForText(t, tm, tt.want)
			}

			screen := quit(t, tm)

			assert.Contains(t, ansi.Strip(screen), tt.want)
			assert.Empty(t, unpainted(screen))
		})
	}
}
