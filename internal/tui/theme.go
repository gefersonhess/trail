package tui

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/charmbracelet/lipgloss"
)

// themes.json holds the named colors from the design canvas. The contrast
// test reads the same file.
//
//go:embed themes.json
var themesJSON []byte

// DefaultTheme is the theme the app starts with when none is chosen.
const DefaultTheme = "solarized-dark"

const themeExt = ".toml"

var errUnknownTheme = errors.New("unknown theme")

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Theme is a set of named colors. An empty color leaves the terminal's own.
type Theme struct {
	name    string
	palette palette
}

type palette struct {
	Bg         lipgloss.Color `json:"bg"`
	Panel      lipgloss.Color `json:"panel"`
	Border     lipgloss.Color `json:"border"`
	Text       lipgloss.Color `json:"text"`
	Muted      lipgloss.Color `json:"muted"`
	Faint      lipgloss.Color `json:"faint"`
	Accent     lipgloss.Color `json:"accent"`
	OnAccent   lipgloss.Color `json:"on-accent"`
	AccentSoft lipgloss.Color `json:"accent-soft"`
	WarnSoft   lipgloss.Color `json:"warn-soft"`
	Warn       lipgloss.Color `json:"warn"`
	DangerSoft lipgloss.Color `json:"danger-soft"`
	Danger     lipgloss.Color `json:"danger"`
	Ok         lipgloss.Color `json:"ok"`
	AIBg       lipgloss.Color `json:"ai-bg"`
	AIText     lipgloss.Color `json:"ai-text"`
	AIMuted    lipgloss.Color `json:"ai-muted"`
	// AIAccent marks everything the AI agent wrote, and nothing else.
	AIAccent lipgloss.Color `json:"ai-accent"`
	// Info marks structure: the change's graph, its paths, the diff.
	Info    lipgloss.Color `json:"info"`
	AddSoft lipgloss.Color `json:"add-soft"`
	DelSoft lipgloss.Color `json:"del-soft"`
	ChgText lipgloss.Color `json:"chg-text"`
	AddText lipgloss.Color `json:"add-text"`
	DelText lipgloss.Color `json:"del-text"`
	// DimText, DimAdd and DimDel draw code outside the function a step is
	// about: text, add-text and del-text faded into the background.
	DimText lipgloss.Color `json:"dim-text"`
	DimAdd  lipgloss.Color `json:"dim-add"`
	DimDel  lipgloss.Color `json:"dim-del"`
}

// ThemeNamed returns a theme from files, the reviewer's own themes as
// <name>.toml, or a built-in one. Their file wins, so a theme trail adds later
// under the same name doesn't replace it. A nil files has none.
func ThemeNamed(name string, files fs.FS) (Theme, error) {
	builtin, err := builtinThemes()
	if err != nil {
		return Theme{}, err
	}
	own, err := ownThemes(files)
	if err != nil {
		return Theme{}, err
	}
	colors, ok := builtin[name]
	switch {
	case slices.Contains(own, name):
		if colors, err = readThemeFile(files, name+themeExt, builtin); err != nil {
			return Theme{}, fmt.Errorf("themes/%s%s: %w", name, themeExt, err)
		}
	case !ok:
		return Theme{}, unknownTheme(name, themeNames(builtin, own))
	}
	p, err := newPalette(colors)
	if err != nil {
		return Theme{}, err
	}
	return Theme{name: name, palette: p}, nil
}

// listThemes is every theme's name, built in or the reviewer's own, in order.
func listThemes(files fs.FS) ([]string, error) {
	builtin, err := builtinThemes()
	if err != nil {
		return nil, err
	}
	own, err := ownThemes(files)
	if err != nil {
		return nil, err
	}
	return themeNames(builtin, own), nil
}

func themeNames(builtin map[string]themeColors, own []string) []string {
	names := slices.AppendSeq(slices.Clone(own), maps.Keys(builtin))
	slices.Sort(names)
	return slices.Compact(names)
}

func unknownTheme(name string, known []string) error {
	return fmt.Errorf("%w %q, want one of %s", errUnknownTheme, name, strings.Join(known, ", "))
}

// themeColors is a theme's colors by token.
type themeColors map[string]string

func builtinThemes() (map[string]themeColors, error) {
	var all map[string]themeColors
	if err := json.Unmarshal(themesJSON, &all); err != nil {
		return nil, fmt.Errorf("decoding themes: %w", err)
	}
	return all, nil
}

func ownThemes(files fs.FS) ([]string, error) {
	if files == nil {
		return nil, nil
	}
	entries, err := fs.ReadDir(files, ".")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing the theme files: %w", err)
	}
	var names []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), themeExt)
		if ok && !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, name)
		}
	}
	return names, nil
}

// readThemeFile reads one of the reviewer's themes: the colors it changes in
// the built-in theme it extends.
func readThemeFile(files fs.FS, path string, builtin map[string]themeColors) (themeColors, error) {
	data, err := fs.ReadFile(files, path)
	if err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}
	f := struct {
		Extends string      `toml:"extends"`
		Colors  themeColors `toml:"colors"`
	}{Extends: DefaultTheme}
	meta, err := toml.Decode(string(data), &f)
	if err != nil {
		return nil, fmt.Errorf("parsing the theme: %w", err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("unknown key %s", undecoded[0])
	}
	base, ok := builtin[f.Extends]
	if !ok {
		return nil, fmt.Errorf("extends: %w", unknownTheme(f.Extends, themeNames(builtin, nil)))
	}
	colors := maps.Clone(base)
	for _, token := range slices.Sorted(maps.Keys(f.Colors)) {
		if _, ok := base[token]; !ok {
			return nil, fmt.Errorf("unknown color %q", token)
		}
		if !isColor(f.Colors[token]) {
			return nil, fmt.Errorf("%s = %q must be #RRGGBB, a terminal color from 0 to 255, or empty for the terminal's own", token, f.Colors[token])
		}
		colors[token] = f.Colors[token]
	}
	return colors, nil
}

// pageColorBase is the first number pageTheme gives a color: the 16 before it
// have escape sequences of their own.
const pageColorBase = 16

// pageThemeName can't be a file's name, so no theme of the reviewer's has it.
const pageThemeName = "/page"

// pageTheme numbers the colors instead of naming them, so a page can read back
// from a drawn line which of them each part has. It draws them its own way.
func pageTheme() Theme {
	var p palette
	v := reflect.ValueOf(&p).Elem()
	for i := range v.NumField() {
		v.Field(i).SetString(strconv.Itoa(pageColorBase + i))
	}
	return Theme{name: pageThemeName, palette: p}
}

// pageColors are the palette's names by the numbers pageTheme gives them.
var pageColors = func() map[string]string {
	names := map[string]string{}
	t := reflect.TypeFor[palette]()
	for i := range t.NumField() {
		names[strconv.Itoa(pageColorBase+i)] = t.Field(i).Tag.Get("json")
	}
	return names
}()

func isColor(value string) bool {
	if value == "" || hexColor.MatchString(value) {
		return true
	}
	_, err := strconv.ParseUint(value, 10, 8)
	return err == nil
}

// newPalette fills the palette through its json tags, so a token missing from
// it is an error.
func newPalette(colors themeColors) (palette, error) {
	raw, err := json.Marshal(colors)
	if err != nil {
		return palette{}, fmt.Errorf("encoding the theme's colors: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var p palette
	if err := dec.Decode(&p); err != nil {
		return palette{}, fmt.Errorf("decoding the theme's colors: %w", err)
	}
	return p, nil
}
