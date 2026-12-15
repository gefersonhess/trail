package tui_test

import (
	"encoding/json"
	"math"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/tui"
)

// The pairs of text and background colors the screens draw, from the design
// canvas. WCAG AA asks 4.5:1 for normal text.
var readablePairs = [][2]string{
	{"text", "bg"}, {"muted", "bg"}, {"accent", "bg"}, {"warn", "bg"}, {"danger", "bg"}, {"ok", "bg"},
	{"info", "bg"}, {"ai-accent", "bg"},
	{"same-text", "bg"}, {"chg-text", "bg"}, {"brk-text", "bg"},
	{"text", "panel"}, {"muted", "panel"}, {"accent", "panel"}, {"warn", "panel"}, {"danger", "panel"}, {"ok", "panel"},
	{"on-accent", "accent"}, {"accent", "accent-soft"},
	{"warn", "warn-soft"}, {"text", "warn-soft"}, {"danger", "danger-soft"},
	{"ai-text", "ai-bg"}, {"ai-muted", "ai-bg"},
	{"add-text", "add-soft"}, {"del-text", "del-soft"},
	{"text", "add-soft"}, {"text", "del-soft"}, {"ok", "add-soft"}, {"danger", "del-soft"},
	{"add-text", "panel"}, {"del-text", "panel"}, {"add-text", "accent-soft"}, {"del-text", "accent-soft"},
}

const minContrast = 4.5

// The colours of code outside the step's function, each faded so far into
// the background that the step's own code stands out, as in the Neovim plugin.
var fadedTokens = []string{"dim-text", "dim-add", "dim-del"}

const maxFadedContrast = 3.5

var hexColor = regexp.MustCompile(`^#[0-9A-F]{6}$`)

func TestThemes_TextIsReadable(t *testing.T) {
	t.Parallel()
	themes := readThemes(t)
	for _, name := range []string{"solarized-dark", "solarized-light", "night"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			colors, ok := themes[name]
			require.True(t, ok, "theme %s is missing", name)
			for token, c := range colors {
				assert.Regexp(t, hexColor, c, "token %s", token)
			}
			for _, pair := range readablePairs {
				fg, bg := colors[pair[0]], colors[pair[1]]
				require.Regexp(t, hexColor, fg, "token %s", pair[0])
				require.Regexp(t, hexColor, bg, "token %s", pair[1])
				assert.GreaterOrEqual(t, contrast(t, fg, bg), minContrast, "%s on %s", pair[0], pair[1])
			}
		})
	}
}

func TestThemes_FadedCodeRecedes(t *testing.T) {
	t.Parallel()
	themes := readThemes(t)
	for _, name := range []string{"solarized-dark", "solarized-light", "night"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			colors := themes[name]
			for _, token := range fadedTokens {
				require.Regexp(t, hexColor, colors[token], "token %s", token)
				assert.LessOrEqual(t, contrast(t, colors[token], colors["bg"]), maxFadedContrast, "%s on bg", token)
			}
		})
	}
}

func TestThemeNamed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		theme   string
		wantErr bool
	}{
		{name: "solarized dark", theme: "solarized-dark"},
		{name: "solarized light", theme: "solarized-light"},
		{name: "night", theme: "night"},
		{name: "the terminal's colors", theme: "terminal"},
		{name: "the default", theme: tui.DefaultTheme},
		{name: "unknown", theme: "dracula", wantErr: true},
		{name: "empty", theme: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tui.ThemeNamed(tt.theme)

			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "solarized-dark, solarized-light")
				return
			}
			require.NoError(t, err)
		})
	}
}

func readThemes(t *testing.T) map[string]map[string]string {
	t.Helper()
	raw, err := os.ReadFile("themes.json")
	require.NoError(t, err)
	var themes map[string]map[string]string
	require.NoError(t, json.Unmarshal(raw, &themes))
	return themes
}

// contrast is the WCAG 2 contrast ratio of two #RRGGBB colors.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := luminance(t, a), luminance(t, b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	weights := []float64{0.2126, 0.7152, 0.0722}
	var l float64
	for i, w := range weights {
		v, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		require.NoError(t, err)
		c := float64(v) / 255
		if c <= 0.03928 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		l += w * c
	}
	return l
}
