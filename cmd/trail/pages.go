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
	// pictures are the ids of those the page has.
	pictures map[uint32]bool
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
	err = p.drawPictures(next.Pictures, changed)
	p.mu.Unlock()
	if err != nil {
		return err
	}
	if len(changed) > 0 {
		p.show(changed)
	}
	return nil
}

// forget makes the next draw show every part.
func (p *page) forget() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.parts, p.pictures = nil, nil
}

// drawPictures adds the pictures the page doesn't have to changed, and drops
// those it no longer shows once it holds too many. A picture never changes.
func (p *page) drawPictures(shown map[uint32]tui.PagePicture, changed map[string]json.RawMessage) error {
	if p.pictures == nil {
		p.pictures = map[uint32]bool{}
	}
	for id, pic := range shown {
		if p.pictures[id] {
			continue
		}
		data, err := json.Marshal(pic)
		if err != nil {
			return fmt.Errorf("encoding a picture: %w", err)
		}
		changed[pictureName(id)] = data
		p.pictures[id] = true
	}
	if len(p.pictures) <= maxPagePictures {
		return nil
	}
	for id := range p.pictures {
		if _, ok := shown[id]; !ok {
			changed[pictureName(id)] = json.RawMessage("null")
			delete(p.pictures, id)
		}
	}
	return nil
}

// maxPagePictures bounds what a page keeps to scroll back to.
const maxPagePictures = 32

func pictureName(id uint32) string { return fmt.Sprintf("pic%d", id) }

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
