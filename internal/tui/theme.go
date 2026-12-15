package tui

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// themes.json holds the named colors from the design canvas. The contrast
// test reads the same file.
//
//go:embed themes.json
var themesJSON []byte

// DefaultTheme is the theme the app starts with when none is chosen.
const DefaultTheme = "solarized-dark"

var errUnknownTheme = errors.New("unknown theme")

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
	AIBorder   lipgloss.Color `json:"ai-border"`
	AIText     lipgloss.Color `json:"ai-text"`
	AIMuted    lipgloss.Color `json:"ai-muted"`
	// AIAccent marks everything the AI agent wrote, and nothing else.
	AIAccent lipgloss.Color `json:"ai-accent"`
	// Info marks structure: the change's graph, its paths, the diff.
	Info     lipgloss.Color `json:"info"`
	AddSoft  lipgloss.Color `json:"add-soft"`
	DelSoft  lipgloss.Color `json:"del-soft"`
	SameText lipgloss.Color `json:"same-text"`
	ChgText  lipgloss.Color `json:"chg-text"`
	BrkText  lipgloss.Color `json:"brk-text"`
	AddText  lipgloss.Color `json:"add-text"`
	DelText  lipgloss.Color `json:"del-text"`
	// DimText, DimAdd and DimDel draw code outside the function a step is
	// about: text, add-text and del-text faded into the background.
	DimText lipgloss.Color `json:"dim-text"`
	DimAdd  lipgloss.Color `json:"dim-add"`
	DimDel  lipgloss.Color `json:"dim-del"`
}

// ThemeNamed returns a built-in theme.
func ThemeNamed(name string) (Theme, error) {
	all, err := loadThemes()
	if err != nil {
		return Theme{}, err
	}
	p, ok := all[name]
	if !ok {
		return Theme{}, fmt.Errorf("%w %q, want one of %s", errUnknownTheme, name, strings.Join(sortedKeys(all), ", "))
	}
	return Theme{name: name, palette: p}, nil
}

func loadThemes() (map[string]palette, error) {
	dec := json.NewDecoder(bytes.NewReader(themesJSON))
	dec.DisallowUnknownFields()
	var all map[string]palette
	if err := dec.Decode(&all); err != nil {
		return nil, fmt.Errorf("decoding themes: %w", err)
	}
	return all, nil
}

func sortedKeys(m map[string]palette) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
