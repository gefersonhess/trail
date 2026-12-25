// Package vim is a small modal text box: insert, normal and visual modes
// with the everyday Vim keys. It has no registers to name, macros, text
// objects or command line.
package vim

import (
	"slices"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// Mode is what keys do. The zero Mode is no mode, so an unset one shows.
type Mode int

const (
	ModeUnset Mode = iota
	Insert
	Normal
	Visual
	VisualLine
)

func (m Mode) String() string {
	switch m {
	case Insert:
		return "INSERT"
	case Normal:
		return "NORMAL"
	case Visual:
		return "VISUAL"
	case VisualLine:
		return "V-LINE"
	case ModeUnset:
	}
	return ""
}

type pos struct{ row, col int }

func (p pos) before(q pos) bool {
	return p.row < q.row || p.row == q.row && p.col < q.col
}

type state struct {
	text string
	at   pos
}

// register is what the last yank or delete took. Whole lines paste as
// lines.
type register struct {
	text  string
	lines bool
}

// Editor is one text box. Make one with New or NewLine.
type Editor struct {
	// Placeholder shows while the box is empty.
	Placeholder string

	lines  [][]rune
	at     pos
	want   int
	mode   Mode
	anchor pos
	// single boxes hold one line: enter is left to the caller.
	single bool

	cmd        command
	reg        register
	first      string
	change     state
	undo, redo []state

	top, height int
}

// New is a box for text of many lines, in insert mode at its end.
func New(text string) *Editor {
	e := &Editor{mode: Insert}
	e.reset(text)
	return e
}

// NewLine is a box for one line, in insert mode at its end.
func NewLine(text string) *Editor {
	e := &Editor{mode: Insert, single: true}
	e.reset(text)
	return e
}

func (e *Editor) reset(text string) {
	e.setText(e.clean(text))
	e.at = pos{len(e.lines) - 1, len(e.lines[len(e.lines)-1])}
	e.first = e.Value()
	e.change = e.now()
}

// Edit starts the box in normal mode, for text that is already written. An
// empty box stays in insert mode.
func (e *Editor) Edit() {
	if e.Value() != "" {
		e.leaveInsert()
	}
}

func (e *Editor) Mode() Mode { return e.mode }

// Single reports whether the box holds one line.
func (e *Editor) Single() bool { return e.single }

// Changed reports whether the text differs from what the box opened with.
func (e *Editor) Changed() bool { return e.Value() != e.first }

func (e *Editor) Value() string {
	rows := make([]string, len(e.lines))
	for i, l := range e.lines {
		rows[i] = string(l)
	}
	return strings.Join(rows, "\n")
}

// Pending is what has been typed of an unfinished command.
func (e *Editor) Pending() string { return e.cmd.String() }

// Key gives the box a key and reports whether it used it. Keys that mean
// nothing to it are the caller's: esc and q in normal mode, enter in a box
// of one line, j and k there, and most ctrl keys.
func (e *Editor) Key(msg tea.KeyMsg) bool {
	if msg.Paste {
		e.paste(string(msg.Runes))
		return true
	}
	if e.mode == Insert {
		return e.insertKey(msg)
	}
	if msg.Type == tea.KeyRunes && !msg.Alt && len(msg.Runes) > 1 {
		for _, r := range msg.Runes {
			e.Key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		return true
	}
	return e.commandKey(msg.String())
}

// paste puts text from the terminal in at the cursor. It is never read as
// commands, whatever the mode.
func (e *Editor) paste(text string) {
	if e.mode == Insert {
		e.insert(e.clean(text))
		return
	}
	e.cmd = command{}
	e.mode = Normal
	e.begin()
	e.insert(e.clean(text))
	e.commit()
	e.clamp()
}

// clean is text as the box can hold it, without the control characters that
// would break the terminal. Tabs stay, since code has them.
func (e *Editor) clean(text string) string {
	newline := "\n"
	if e.single {
		newline = " "
	}
	text = strings.NewReplacer("\r\n", newline, "\r", newline, "\n", newline).Replace(text)
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, text)
}

func (e *Editor) setText(text string) {
	rows := strings.Split(text, "\n")
	e.lines = make([][]rune, len(rows))
	for i, r := range rows {
		e.lines[i] = []rune(r)
	}
}

func (e *Editor) insertKey(msg tea.KeyMsg) bool {
	line := e.lines[e.at.row]
	switch msg.String() {
	case "esc":
		e.leaveInsert()
	case "enter":
		if e.single {
			return false
		}
		e.insert("\n" + string(line[:min(e.indent(e.at.row).col, e.at.col)]))
	case "ctrl+t":
		if e.single {
			return false
		}
		at := e.at
		e.at.col = 0
		e.insert(e.indentUnit())
		e.at.col += at.col
	case "left", "ctrl+b":
		e.at.col = max(e.at.col-1, 0)
	case "right", "ctrl+f":
		e.at.col = min(e.at.col+1, len(line))
	case "up", "down":
		if e.single {
			return false
		}
		by := 1
		if msg.String() == "up" {
			by = -1
		}
		e.at.row = max(0, min(e.at.row+by, len(e.lines)-1))
		e.at.col = min(e.want, len(e.lines[e.at.row]))
		return true
	case "home", "ctrl+a":
		e.at.col = 0
	case "end", "ctrl+e":
		e.at.col = len(line)
	case "alt+b", "alt+left", "ctrl+left":
		e.at = e.wordBack(e.at)
	case "alt+f", "alt+right", "ctrl+right":
		e.at = e.wordForward(e.at)
	case "backspace", "ctrl+h":
		switch {
		case e.at.col > 0:
			e.remove(pos{e.at.row, e.at.col - 1}, e.at)
		case e.at.row > 0:
			e.remove(pos{e.at.row - 1, len(e.lines[e.at.row-1])}, e.at)
		}
	case "delete", "ctrl+d":
		switch {
		case e.at.col < len(line):
			e.remove(e.at, pos{e.at.row, e.at.col + 1})
		case e.at.row < len(e.lines)-1:
			e.remove(e.at, pos{e.at.row + 1, 0})
		}
	case "ctrl+w", "alt+backspace":
		e.remove(e.wordBack(e.at), e.at)
	case "ctrl+u":
		e.remove(pos{e.at.row, 0}, e.at)
	case "ctrl+k":
		e.remove(e.at, pos{e.at.row, len(line)})
	default:
		if msg.Type != tea.KeyRunes && msg.Type != tea.KeySpace || msg.Alt {
			return false
		}
		e.insert(e.clean(string(msg.Runes)))
	}
	e.want = e.at.col
	return true
}

// AddLines puts text on lines of its own under the cursor's, as one change,
// and leaves the box in normal mode on the row'th of them.
func (e *Editor) AddLines(text string, row int) {
	if e.mode == Insert {
		e.commit()
	}
	e.cmd, e.mode = command{}, Normal
	e.begin()
	first := 0
	if e.Value() != "" {
		first = e.at.row + 1
		e.at.col = len(e.lines[e.at.row])
		text = "\n" + text
	}
	e.insert(e.clean(text))
	e.commit()
	e.at = e.indent(min(first+row, len(e.lines)-1))
	e.want = e.at.col
}

// indentUnit is one level of indent as the text already writes it.
func (e *Editor) indentUnit() string {
	for _, l := range e.lines {
		if len(l) > 0 && l[0] == '\t' {
			return "\t"
		}
	}
	return "    "
}

func (e *Editor) enterInsert() {
	e.begin()
	e.mode = Insert
}

func (e *Editor) leaveInsert() {
	e.commit()
	e.mode = Normal
	e.at.col = max(e.at.col-1, 0)
	e.want = e.at.col
}

// insert puts text in at the cursor and moves the cursor past it.
func (e *Editor) insert(text string) {
	line := e.lines[e.at.row]
	head, tail := line[:e.at.col], line[e.at.col:]
	parts := strings.Split(text, "\n")
	rows := make([][]rune, len(parts))
	for i, p := range parts {
		rows[i] = []rune(p)
	}
	rows[0] = slices.Concat(head, rows[0])
	last := len(rows) - 1
	end := pos{e.at.row + last, len(rows[last])}
	rows[last] = slices.Concat(rows[last], tail)
	e.lines = slices.Replace(e.lines, e.at.row, e.at.row+1, rows...)
	e.at = end
}

// slice is the text from from up to, not including, to.
func (e *Editor) slice(from, to pos) string {
	if from.row == to.row {
		return string(e.lines[from.row][from.col:to.col])
	}
	var b strings.Builder
	b.WriteString(string(e.lines[from.row][from.col:]))
	for _, l := range e.lines[from.row+1 : to.row] {
		b.WriteString("\n" + string(l))
	}
	b.WriteString("\n" + string(e.lines[to.row][:to.col]))
	return b.String()
}

// remove deletes what slice would return and leaves the cursor at from.
func (e *Editor) remove(from, to pos) {
	joined := slices.Concat(e.lines[from.row][:from.col], e.lines[to.row][to.col:])
	e.lines = slices.Replace(e.lines, from.row, to.row+1, joined)
	e.at = from
}

func (e *Editor) removeLines(from, to int) {
	e.lines = slices.Delete(e.lines, from, to+1)
	if len(e.lines) == 0 {
		e.lines = [][]rune{{}}
	}
	e.at = e.indent(min(from, len(e.lines)-1))
}

// indent is the first character of a line that isn't a space.
func (e *Editor) indent(row int) pos {
	for i, r := range e.lines[row] {
		if !unicode.IsSpace(r) {
			return pos{row, i}
		}
	}
	return pos{row, 0}
}

func (e *Editor) now() state { return state{text: e.Value(), at: e.at} }

// begin and commit bracket one change: u takes back everything between
// them at once.
func (e *Editor) begin() { e.change = e.now() }

func (e *Editor) commit() {
	if e.change.text != e.Value() {
		e.undo = append(e.undo, e.change)
		e.redo = nil
	}
}

// step moves one change from one history to the other, for u and ctrl+r.
func (e *Editor) step(from, to *[]state) {
	if len(*from) == 0 {
		return
	}
	last := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	*to = append(*to, state{text: e.Value(), at: last.at})
	e.setText(last.text)
	e.at = last.at
}

// clamp keeps the cursor on a character, as every mode but insert does.
func (e *Editor) clamp() {
	e.at.row = max(0, min(e.at.row, len(e.lines)-1))
	e.at.col = max(0, min(e.at.col, len(e.lines[e.at.row])-1))
}
