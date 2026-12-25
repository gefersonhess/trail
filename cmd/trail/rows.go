package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/tui"
)

// drawnApp hands every screen the app draws to show, for a page to draw.
type drawnApp struct {
	*tui.App
	show func(view string)
}

var _ tea.Model = drawnApp{}

func (d drawnApp) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := d.App.Update(msg)
	return d, cmd
}

func (d drawnApp) View() string {
	view := d.App.View()
	d.show(view)
	return view
}

// cells are a stretch of a row in one style: the text, and the parameters of
// the SGR sequences that set the style.
type cells struct {
	text  string
	style string
	// width is how many cells the text takes when a browser's font may not
	// know, or 0 when each character takes one.
	width int
}

func (c cells) MarshalJSON() ([]byte, error) {
	parts := []any{c.text, c.style}
	if c.width > 0 {
		parts = append(parts, c.width)
	}
	data, err := json.Marshal(parts)
	if err != nil {
		return nil, fmt.Errorf("encoding cells: %w", err)
	}
	return data, nil
}

// rowsOf splits a view into its rows' cells. A style lasts until it is reset,
// across rows too, as in a terminal.
func rowsOf(view string) [][]cells {
	lines := strings.Split(view, "\n")
	rows := make([][]cells, len(lines))
	style := ""
	for i, line := range lines {
		row := []cells{}
		for len(line) > 0 {
			seq, width, n, _ := ansi.DecodeSequence(line, ansi.NormalState, nil)
			line = line[n:]
			if width == 0 {
				style = restyled(style, seq)
				continue
			}
			row = extended(row, seq, style, width)
		}
		rows[i] = row
	}
	return rows
}

func extended(row []cells, text, style string, width int) []cells {
	if !monospaced(text) {
		return append(row, cells{text: text, style: style, width: width})
	}
	if n := len(row); n > 0 && row[n-1].width == 0 && row[n-1].style == style {
		row[n-1].text += text
		return row
	}
	return append(row, cells{text: text, style: style})
}

func restyled(style, seq string) string {
	params, ok := strings.CutPrefix(seq, "\x1b[")
	if !ok {
		return style
	}
	params, ok = strings.CutSuffix(params, "m")
	if !ok {
		return style
	}
	if params == "" || params == "0" {
		return ""
	}
	if rest, reset := strings.CutPrefix(params, "0;"); reset {
		return rest
	}
	if style == "" {
		return params
	}
	return style + ";" + params
}

// monospaced reports whether text is a character every monospaced font draws
// one cell wide: ASCII, and the lines and blocks boxes are made of.
func monospaced(text string) bool {
	r, size := utf8.DecodeRuneInString(text)
	return size == len(text) && (r < utf8.RuneSelf || r >= 0x2500 && r <= 0x259f)
}
