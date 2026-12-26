package main

import (
	"encoding/json"
	"fmt"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/tui"
)

// drawnApp hands every page the app draws to show.
type drawnApp struct {
	*tui.App
	show func(tui.Page)
}

var _ tea.Model = drawnApp{}

func (d drawnApp) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := d.App.Update(msg)
	return d, cmd
}

// View draws nothing: the program has no terminal.
func (d drawnApp) View() string {
	d.show(d.Page())
	return ""
}

// page is what a screen's page has drawn.
type page struct {
	show func(parts map[string]json.RawMessage)

	mu    sync.Mutex
	parts map[string]string
}

// draw shows the parts of next that differ from what the page has.
func (p *page) draw(next tui.Page) error {
	parts, err := partsOf(next)
	if err != nil {
		return err
	}
	p.mu.Lock()
	changed := map[string]json.RawMessage{}
	for name, data := range parts {
		if was, ok := p.parts[name]; !ok || was != data {
			changed[name] = json.RawMessage(data)
		}
	}
	p.parts = parts
	p.mu.Unlock()
	if len(changed) > 0 {
		p.show(changed)
	}
	return nil
}

// forget makes the next draw show every part.
func (p *page) forget() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.parts = nil
}

// partsOf splits a page into what changes on its own: a key that moves one
// box's cursor sends that box and not the others.
func partsOf(p tui.Page) (map[string]string, error) {
	layout := make([]column, len(p.Columns))
	parts := map[string]any{"head": p.Head, "popup": p.Popup, "notes": p.Notes, "foot": p.Foot, "suggestions": p.Suggestions, "columns": layout}
	at := 0
	for i, c := range p.Columns {
		layout[i] = column{W: c.W, Boxes: len(c.Boxes)}
		for _, b := range c.Boxes {
			parts[fmt.Sprintf("box%d", at)] = b
			at++
		}
	}
	out := map[string]string{}
	for name, part := range parts {
		data, err := json.Marshal(part)
		if err != nil {
			return nil, fmt.Errorf("encoding the page's %s: %w", name, err)
		}
		out[name] = string(data)
	}
	return out, nil
}

type column struct {
	W     int `json:"w"`
	Boxes int `json:"boxes"`
}
