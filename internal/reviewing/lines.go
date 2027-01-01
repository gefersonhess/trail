package reviewing

import "github.com/gefersonhess/trail/internal/protocol"

// LineKind is what a line of a unified diff is.
type LineKind string

const (
	LineSame    LineKind = "same"
	LineAdded   LineKind = "add"
	LineDeleted LineKind = "del"
)

// Line is one line of a file's diff read from top to bottom.
type Line struct {
	Kind LineKind
	// Old and New are its numbers, 0 on the side it isn't on.
	Old, New int
	Text     string
	// Row is the pair it belongs to side by side: lines of one row sit next to
	// each other.
	Row int
	// Changed says the line has marked words; Spans are their byte ranges. A
	// line of a changed run can have none, such as one only moved.
	Changed bool
	Spans   []protocol.ByteRange
}

// Lines turns the server's two lined-up versions into unified lines: a row with
// both sides and nothing marked is unchanged. A run of other rows with nothing
// marked in it is only formatting, which difftastic doesn't count as a change,
// so it shows as its new lines unchanged; any other run shows its old lines
// deleted, then its new lines added.
func Lines(fd protocol.FileDiffResult) []Line {
	oldSpans, newSpans := spansByLine(fd.OldChanges), spansByLine(fd.NewChanges)
	marked := func(r protocol.DiffRow) bool {
		_, o := oldSpans[r.Old]
		_, n := newSpans[r.New]
		return (r.Old != 0 && o) || (r.New != 0 && n)
	}
	same := func(r protocol.DiffRow) bool { return r.Old != 0 && r.New != 0 && !marked(r) }
	out := make([]Line, 0, len(fd.Rows))
	for i := 0; i < len(fd.Rows); {
		r := fd.Rows[i]
		if same(r) {
			out = append(out, Line{Kind: LineSame, Old: r.Old, New: r.New, Text: lineAt(fd.NewLines, r.New), Row: i})
			i++
			continue
		}
		start, end, real := i, i+1, marked(r)
		for end < len(fd.Rows) && !same(fd.Rows[end]) {
			real = real || marked(fd.Rows[end])
			end++
		}
		i = end
		if !real {
			for k := start; k < end; k++ {
				if r := fd.Rows[k]; r.New != 0 {
					out = append(out, Line{Kind: LineSame, Old: r.Old, New: r.New, Text: lineAt(fd.NewLines, r.New), Row: k})
				}
			}
			continue
		}
		for k := start; k < end; k++ {
			if n := fd.Rows[k].Old; n != 0 {
				spans, ok := oldSpans[n]
				out = append(out, Line{Kind: LineDeleted, Old: n, Text: lineAt(fd.OldLines, n), Row: k, Changed: ok, Spans: spans})
			}
		}
		for k := start; k < end; k++ {
			if n := fd.Rows[k].New; n != 0 {
				spans, ok := newSpans[n]
				out = append(out, Line{Kind: LineAdded, New: n, Text: lineAt(fd.NewLines, n), Row: k, Changed: ok, Spans: spans})
			}
		}
	}
	return out
}

// Unchanged is a file's lines as a diff with nothing in it.
func Unchanged(lines []string) protocol.FileDiffResult {
	rows := make([]protocol.DiffRow, len(lines))
	for i := range lines {
		rows[i] = protocol.DiffRow{Old: i + 1, New: i + 1}
	}
	return protocol.FileDiffResult{Engine: protocol.EngineLine, OldLines: lines, NewLines: lines, Rows: rows}
}

func spansByLine(changes []protocol.LineChange) map[int][]protocol.ByteRange {
	m := make(map[int][]protocol.ByteRange, len(changes))
	for _, c := range changes {
		m[c.Line] = c.Spans
	}
	return m
}

func lineAt(lines []string, n int) string {
	if n < 1 || n > len(lines) {
		return ""
	}
	return lines[n-1]
}
