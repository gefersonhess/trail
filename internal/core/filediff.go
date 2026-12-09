package core

import (
	"bytes"
	"strings"
	"unicode"
)

// DiffEngine names what lined up a file's two versions.
type DiffEngine string

const (
	EngineDifftastic DiffEngine = "difftastic"
	EngineLine       DiffEngine = "line"
)

// FileDiff is a file's two versions lined up for a side-by-side view.
type FileDiff struct {
	Engine DiffEngine
	// Old and New are each version's lines without their line endings.
	Old, New []string
	Rows     []AlignedRow
	// OldChanges and NewChanges are the changed lines of each version, in line
	// order. A changed line can have no spans: it changed, but nothing in it
	// is worth marking, such as a blank line.
	OldChanges, NewChanges []LineChange
}

// AlignedRow is one row of a side-by-side view: a line of each version, or 0
// on the side that has no line there.
type AlignedRow struct {
	Old, New Line
}

// LineChange is a changed line and the byte ranges of what changed in it.
type LineChange struct {
	Line  Line
	Spans []ByteSpan
}

// ByteSpan is the bytes [Start, End) of a line.
type ByteSpan struct {
	Start, End int
}

// SplitLines splits text into lines, dropping each "\n" or "\r\n" ending. A
// final line ending doesn't start another line.
func SplitLines(text []byte) []string {
	if len(text) == 0 {
		return []string{}
	}
	lines := strings.Split(string(bytes.TrimSuffix(text, []byte("\n"))), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

// LineDiff lines up a file's versions by its hunks, as git saw them: lines
// outside hunks pair one to one, and inside a hunk the removed and added lines
// pair in order, the shorter side left empty. Every line in a hunk is a
// change, marked from its first non-space byte to its end. It is the diff
// to fall back on when no structural diff is available.
func LineDiff(file File, old, new []byte) FileDiff {
	d := FileDiff{
		Engine:     EngineLine,
		Old:        SplitLines(old),
		New:        SplitLines(new),
		OldChanges: []LineChange{},
		NewChanges: []LineChange{},
	}
	d.Rows = alignByHunks(file.Hunks, len(d.Old), len(d.New))
	oldChanged, newChanged := changedLines(file.Hunks, len(d.Old), len(d.New))
	d.OldChanges = wholeLines(oldChanged, d.Old)
	d.NewChanges = wholeLines(newChanged, d.New)
	return d
}

// alignByHunks gives every line exactly one row, even when the hunks don't
// match the line counts.
func alignByHunks(hunks []Hunk, oldCount, newCount int) []AlignedRow {
	rows := []AlignedRow{}
	o, n := Line(1), Line(1)
	lastOld, lastNew := Line(oldCount), Line(newCount)
	emit := func(old, new Line) {
		if old > lastOld {
			old = 0
		}
		if new > lastNew {
			new = 0
		}
		if old != 0 || new != 0 {
			rows = append(rows, AlignedRow{Old: old, New: new})
		}
	}
	for _, h := range hunks {
		oldFirst, newFirst := firstLine(h.Old), firstLine(h.New)
		for o < oldFirst && n < newFirst {
			emit(o, n)
			o, n = o+1, n+1
		}
		for ; o < oldFirst; o++ {
			emit(o, 0)
		}
		for ; n < newFirst; n++ {
			emit(0, n)
		}
		for i := range max(h.Old.Count, h.New.Count) {
			var old, new Line
			if i < h.Old.Count {
				old = o + Line(i)
			}
			if i < h.New.Count {
				new = n + Line(i)
			}
			emit(old, new)
		}
		o, n = o+Line(h.Old.Count), n+Line(h.New.Count)
	}
	for o <= lastOld || n <= lastNew {
		emit(o, n)
		o, n = o+1, n+1
	}
	return rows
}

// firstLine is the first line a span covers, or the line after it for an
// empty span, whose Start names the line before the change.
func firstLine(s Span) Line {
	if s.Count == 0 {
		return s.Start + 1
	}
	return s.Start
}

func changedLines(hunks []Hunk, oldCount, newCount int) (old, new []Line) {
	for _, h := range hunks {
		for i := range h.Old.Count {
			if l := h.Old.Start + Line(i); l >= 1 && l <= Line(oldCount) {
				old = append(old, l)
			}
		}
		for i := range h.New.Count {
			if l := h.New.Start + Line(i); l >= 1 && l <= Line(newCount) {
				new = append(new, l)
			}
		}
	}
	return old, new
}

func wholeLines(changed []Line, text []string) []LineChange {
	out := make([]LineChange, 0, len(changed))
	for _, l := range changed {
		content := text[l-1]
		start := len(content) - len(strings.TrimLeftFunc(content, unicode.IsSpace))
		spans := []ByteSpan{}
		if start < len(content) {
			spans = append(spans, ByteSpan{Start: start, End: len(content)})
		}
		out = append(out, LineChange{Line: l, Spans: spans})
	}
	return out
}
