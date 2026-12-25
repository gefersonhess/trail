package tui_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"testing/fstest"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/tui"
)

// The pairs of text and background colors the screens draw, from the design
// canvas. WCAG AA asks 4.5:1 for normal text.
var readablePairs = [][2]string{
	{"text", "bg"}, {"muted", "bg"}, {"accent", "bg"}, {"warn", "bg"}, {"danger", "bg"}, {"ok", "bg"},
	{"info", "bg"}, {"ai-accent", "bg"},
	{"chg-text", "bg"},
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
	for name, colors := range ownColorThemes(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
	for name, colors := range ownColorThemes(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, token := range fadedTokens {
				require.Regexp(t, hexColor, colors[token], "token %s", token)
				assert.LessOrEqual(t, contrast(t, colors[token], colors["bg"]), maxFadedContrast, "%s on bg", token)
			}
		})
	}
}

// A color missing from a theme would be drawn in the terminal's own, and
// themes extending it couldn't set it.
func TestThemes_SetEveryColor(t *testing.T) {
	t.Parallel()
	themes := readThemes(t)
	want := slices.Sorted(maps.Keys(themes[tui.DefaultTheme]))
	for name, colors := range themes {
		assert.Equal(t, want, slices.Sorted(maps.Keys(colors)), "theme %s", name)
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
		{name: "tokyo night", theme: "tokyonight-moon"},
		{name: "catppuccin", theme: "catppuccin-mocha"},
		{name: "gruvbox", theme: "gruvbox-dark"},
		{name: "the terminal's colors", theme: "terminal"},
		{name: "the default", theme: tui.DefaultTheme},
		{name: "unknown", theme: "dracula", wantErr: true},
		{name: "empty", theme: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tui.ThemeNamed(tt.theme, nil)

			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "solarized-dark, solarized-light")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestThemeNamed_OwnFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		file    string
		wantErr string
	}{
		{name: "changes some colors", file: "extends = \"night\"\n[colors]\naccent = \"#FF79C6\"\n"},
		{name: "extends the default when it doesn't say", file: "[colors]\naccent = \"#ff79c6\"\n"},
		{name: "takes the terminal's numbered colors", file: "[colors]\naccent = \"213\"\n"},
		{name: "takes the terminal's own color", file: "[colors]\nbg = \"\"\n"},
		{name: "a color that doesn't exist", file: "[colors]\nacent = \"#FF79C6\"\n", wantErr: `unknown color "acent"`},
		{name: "a color by name", file: "[colors]\naccent = \"pink\"\n", wantErr: `accent = "pink"`},
		{name: "a short hex color", file: "[colors]\naccent = \"#F7C\"\n", wantErr: `accent = "#F7C"`},
		{name: "a number no terminal has", file: "[colors]\naccent = \"256\"\n", wantErr: `accent = "256"`},
		{name: "extends a theme trail doesn't have", file: "extends = \"dracula\"\n", wantErr: `unknown theme "dracula"`},
		{name: "a color outside [colors]", file: "accent = \"#FF79C6\"\n", wantErr: "unknown key accent"},
		{name: "not TOML", file: "accent: pink", wantErr: "toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files := fstest.MapFS{"mine.toml": {Data: []byte(tt.file)}}

			_, err := tui.ThemeNamed("mine", files)

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
			assert.ErrorContains(t, err, "themes/mine.toml")
		})
	}
}

func TestThemeNamed_ListsOwnFiles(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"mine.toml":      {},
		"notes.md":       {},
		"._mine.toml":    {},
		"old/older.toml": {},
	}

	_, err := tui.ThemeNamed("dracula", files)

	require.ErrorContains(t, err, "want one of catppuccin-mocha, gruvbox-dark, mine, night, ")
}

const (
	ownAccent   = "48;2;18;52;86"   // #123456
	nightAccent = "48;2;92;207;230" // #5CCFE6
)

func TestApp_OwnTheme(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		theme string
		file  string
		want  string
	}{
		{name: "draws the file's colors", theme: "mine", file: "extends = \"night\"\n[colors]\naccent = \"#123456\"\n", want: ownAccent},
		{name: "keeps the colors it doesn't change", theme: "mine", file: "extends = \"night\"\n[colors]\nwarn = \"#123456\"\n", want: nightAccent},
		{name: "replaces a built-in theme of the same name", theme: "night", file: "extends = \"night\"\n[colors]\naccent = \"#123456\"\n", want: ownAccent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			theme, err := tui.ThemeNamed(tt.theme, fstest.MapFS{tt.theme + ".toml": {Data: []byte(tt.file)}})
			require.NoError(t, err)
			tm := run(t, tui.Options{Theme: theme, Version: "test"})
			waitForText(t, tm, "trail main..feature")

			view := quit(t, tm)

			assert.Contains(t, view, tt.want)
		})
	}
}

// ⏎ on the theme goes through the reviewer's own files too, passing over one
// that doesn't load and saying why.
func TestSettings_CyclesOwnThemes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.toml")
	files := fstest.MapFS{
		"solarized-dim.toml":  {Data: []byte("[colors]\nacent = \"#123456\"\n")},
		"solarized-ease.toml": {Data: []byte("[colors]\naccent = \"#123456\"\n")},
	}
	tm := run(t, tui.Options{Theme: themeNamed(t, "solarized-dark"), Version: "test", ConfigPath: path, ThemeFiles: files})
	tm.Send(alt("3"))
	waitForText(t, tm, "no hosts yet")
	tm.Send(runes("1"))
	waitForText(t, tm, "[solarized-dark] · solarized-dim · solarized-ease")

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "[solarized-ease]")
	view := quit(t, tm)

	assert.Contains(t, view, ownAccent)
	assert.Contains(t, ansi.Strip(view), "couldn't load the theme solarized-dim")
	got, err := config.Load(path)
	require.NoError(t, err)
	assert.Equal(t, "solarized-ease", got.Theme)
}

// The line under the boxes always shows the current theme, however many come
// before it.
func TestSettings_ShowsTheCurrentThemeInALongList(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{}
	for i := range 20 {
		files[fmt.Sprintf("theme-%02d.toml", i)] = &fstest.MapFile{}
	}
	theme, err := tui.ThemeNamed("theme-19", files)
	require.NoError(t, err)
	tm := run(t, tui.Options{Theme: theme, Version: "test", ThemeFiles: files})
	tm.Send(alt("3"))
	waitForText(t, tm, "no hosts yet")

	tm.Send(runes("1"))

	waitForText(t, tm, "theme: … · theme-")
	assert.Contains(t, ansi.Strip(quit(t, tm)), " · theme-18 · [theme-19] · tokyonight-moon")
}

// ownColorThemes are the built-in themes but terminal, whose colors only the
// reviewer's terminal knows.
func ownColorThemes(t *testing.T) map[string]map[string]string {
	t.Helper()
	themes := readThemes(t)
	delete(themes, "terminal")
	require.NotEmpty(t, themes)
	return themes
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
