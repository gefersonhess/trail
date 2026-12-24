package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/tui/vim"
)

// textBox is a place to type, with Vim's modes. Every one in the app is a
// textBox, so they all answer the same keys (ADR 0028).
type textBox struct {
	*vim.Editor
	// warned is the text q was refused for, so a second q drops it.
	warned *string
}

func newText(text string) *textBox { return &textBox{Editor: vim.New(text)} }

func newTextLine(text string) *textBox { return &textBox{Editor: vim.NewLine(text)} }

// textDid is what a key did in a text box.
type textDid int

const (
	// textLeft means the key is the caller's to answer.
	textLeft textDid = iota
	textUsed
	textClosed
)

// key gives the box a key. In normal mode q and esc close it, but text of
// several lines that isn't saved takes a second q.
func (t *textBox) key(a *App, msg tea.KeyMsg) textDid {
	if t.Key(msg) {
		return textUsed
	}
	k := msg.String()
	if k != "esc" && k != "q" {
		return textLeft
	}
	if t.Single() || !t.Changed() {
		return textClosed
	}
	text := t.Value()
	if k == "q" && t.warned != nil && *t.warned == text {
		return textClosed
	}
	if k == "q" {
		t.warned = &text
	}
	a.notice = "not saved: ctrl+s saves, q again drops it"
	if k == "esc" {
		a.notice = "not saved: ctrl+s saves, q drops it"
	}
	return textUsed
}

// keys are how to leave the box from its mode, for a box's bottom edge;
// leave is what closing it does.
func (t *textBox) keys(leave string) [][2]string {
	if t.Mode() == vim.Normal {
		return [][2]string{{"q", leave}}
	}
	return [][2]string{{"esc", "normal"}}
}

func (t *textBox) hint(leave string) string {
	k := t.keys(leave)[0]
	return k[0] + " " + k[1]
}

// modeKeys are a few of the mode's keys, for the status line.
func (t *textBox) modeKeys() [][2]string {
	switch t.Mode() {
	case vim.Normal:
		return [][2]string{{"i a o", "type"}, {"dd yy p", "cut copy paste"}, {"v V", "select"}, {"u", "undo"}}
	case vim.Visual, vim.VisualLine:
		return [][2]string{{"y", "copy"}, {"d", "cut"}, {"c", "change"}}
	case vim.Insert, vim.ModeUnset:
	}
	return [][2]string{{"esc", "normal"}}
}

func (t *textBox) rows(s styles, w, h int) []string {
	return t.View(w, h, vim.Styles{
		Text: s.body, Muted: s.muted, Insert: s.body.Underline(true).Foreground(s.p.Accent),
		Block: s.body.Reverse(true), Selected: s.selected,
	})
}

// line draws a box of one line.
func (t *textBox) line(s styles, w int) string {
	return t.rows(s, w, 1)[0]
}
