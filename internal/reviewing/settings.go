package reviewing

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gefersonhess/trail/internal/config"
)

type (
	// settingsPart are the reviewer's own settings that a page follows.
	settingsPart struct {
		Layout       config.Layout `json:"layout"`
		Tint         bool          `json:"tint"`
		SeenOnScroll bool          `json:"seenOnScroll"`
		Instructions string        `json:"instructions"`
		// Files are the patterns of the files left out of reviews, and the
		// others say which pull requests are left out of the list.
		Files   []string `json:"files"`
		Titles  []string `json:"titles"`
		Labels  []string `json:"labels"`
		Authors []string `json:"authors"`
	}
	// settingsChange has the settings to change; the others stay as they are.
	settingsChange struct {
		Layout       *config.Layout
		Tint         *bool
		SeenOnScroll *bool
		Instructions *string
		Files        *[]string
		Titles       *[]string
		Labels       *[]string
		Authors      *[]string
	}
)

func settingsOf(cfg config.Config) settingsPart {
	r := cfg.Review
	out := settingsPart{
		Layout: config.LayoutUnified, Tint: r.LineTint != nil && *r.LineTint, SeenOnScroll: r.SeenOnScroll == nil || *r.SeenOnScroll,
		Instructions: cfg.AI.Instructions, Files: some(r.Ignore),
		Titles: some(cfg.Inbox.Titles), Labels: some(cfg.Inbox.Labels), Authors: some(cfg.Inbox.Authors),
	}
	if r.Layout != "" {
		out.Layout = r.Layout
	}
	return out
}

func some(list []string) []string {
	return append([]string{}, list...)
}

func (c settingsChange) apply(cfg *config.Config) {
	set(&cfg.Review.Layout, c.Layout)
	if c.Tint != nil {
		cfg.Review.LineTint = c.Tint
	}
	if c.SeenOnScroll != nil {
		cfg.Review.SeenOnScroll = c.SeenOnScroll
	}
	if c.Instructions != nil {
		cfg.AI.Instructions = strings.TrimSpace(*c.Instructions)
	}
	lines(&cfg.Review.Ignore, c.Files)
	lines(&cfg.Inbox.Titles, c.Titles)
	lines(&cfg.Inbox.Labels, c.Labels)
	lines(&cfg.Inbox.Authors, c.Authors)
}

func set[T any](to *T, value *T) {
	if value != nil {
		*to = *value
	}
}

// lines sets to to the lines that say something.
func lines(to, value *[]string) {
	if value == nil {
		return
	}
	*to = nil
	for _, line := range *value {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(*to, line) {
			*to = append(*to, line)
		}
	}
}

// editConfig changes the config.toml at path, and returns what it then says.
// One that would no longer be valid stays as it was.
func editConfig(path string, change func(*config.Config) error) (config.Config, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return config.Config{}, fmt.Errorf("reading your settings: %w", err)
	}
	if err := change(&cfg); err != nil {
		return config.Config{}, err
	}
	if err := config.Save(path, cfg); err != nil {
		return config.Config{}, fmt.Errorf("writing your settings: %w", err)
	}
	return cfg, nil
}

// teller sends each part of a page when it changed.
type teller struct {
	tell func(part string, value json.RawMessage)
	sent map[string]string
}

func (t *teller) say(name string, part any) {
	data, err := json.Marshal(part)
	if err != nil || t.sent[name] == string(data) {
		return
	}
	t.sent[name] = string(data)
	t.tell(name, data)
}
