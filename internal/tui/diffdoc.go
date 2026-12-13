package tui

import (
	"github.com/gefersonhess/trail/internal/protocol"
)

type lineKind int

const (
	lineUnset lineKind = iota
	lineSame
	lineAdd
	lineDel
	// lineFold stands for unchanged lines left out of view.
	lineFold
)

// diffLine is one line of the unified view. Old and New are 1-based line
// numbers, 0 on the side that has no line. Spans are the byte ranges that
// changed in it.
type diffLine struct {
	kind  lineKind
	old   int
	new   int
	text  string
	spans []protocol.ByteRange
	// folded is how many lines a lineFold stands for.
	folded int
}

// diffDoc is a file's diff as the app draws it.
type diffDoc struct {
	path   string
	engine protocol.DiffEngine
	lines  []diffLine
	// rows are the side-by-side pairs, as the server lined them up.
	rows     []protocol.DiffRow
	oldText  []string
	newText  []string
	oldSpans map[int][]protocol.ByteRange
	newSpans map[int][]protocol.ByteRange
}

// newDiffDoc turns the server's two lined-up versions into unified lines: a
// row whose two sides are the same text is unchanged; otherwise the old line
// is deleted and the new one added.
func newDiffDoc(path string, fd protocol.FileDiffResult) *diffDoc {
	d := &diffDoc{
		path: path, engine: fd.Engine, rows: fd.Rows, oldText: fd.OldLines, newText: fd.NewLines,
		oldSpans: spansByLine(fd.OldChanges), newSpans: spansByLine(fd.NewChanges),
	}
	var adds []diffLine
	flush := func() {
		d.lines = append(d.lines, adds...)
		adds = nil
	}
	for _, r := range fd.Rows {
		_, oldChanged := d.oldSpans[r.Old]
		_, newChanged := d.newSpans[r.New]
		switch {
		case r.Old != 0 && r.New != 0 && !oldChanged && !newChanged:
			flush()
			d.lines = append(d.lines, diffLine{kind: lineSame, old: r.Old, new: r.New, text: at(fd.NewLines, r.New)})
		default:
			if r.Old != 0 {
				d.lines = append(d.lines, diffLine{kind: lineDel, old: r.Old, text: at(fd.OldLines, r.Old), spans: d.oldSpans[r.Old]})
			}
			if r.New != 0 {
				adds = append(adds, diffLine{kind: lineAdd, new: r.New, text: at(fd.NewLines, r.New), spans: d.newSpans[r.New]})
			}
		}
	}
	flush()
	return d
}

func spansByLine(changes []protocol.LineChange) map[int][]protocol.ByteRange {
	m := make(map[int][]protocol.ByteRange, len(changes))
	for _, c := range changes {
		m[c.Line] = c.Spans
	}
	return m
}

func at(lines []string, n int) string {
	if n < 1 || n > len(lines) {
		return ""
	}
	return lines[n-1]
}

// within keeps the lines of one declaration: those of its head lines, and
// the deleted lines of its base lines. Unchanged runs longer than context
// lines become one fold line when foldUnchanged is set.
func (d *diffDoc) within(head [2]int, base *[2]int, foldUnchanged bool) []diffLine {
	out := []diffLine{}
	for _, l := range d.lines {
		switch {
		case l.new != 0 && l.new >= head[0] && l.new <= head[1]:
			out = append(out, l)
		case l.new == 0 && base != nil && l.old >= base[0] && l.old <= base[1]:
			out = append(out, l)
		}
	}
	if !foldUnchanged {
		return out
	}
	return fold(out)
}

// foldContext is how many unchanged lines stay in view on each side of a
// change when the rest are folded away.
const foldContext = 3

func fold(lines []diffLine) []diffLine {
	near := make([]bool, len(lines))
	for i, l := range lines {
		if l.kind == lineAdd || l.kind == lineDel {
			for j := max(0, i-foldContext); j <= min(len(lines)-1, i+foldContext); j++ {
				near[j] = true
			}
		}
	}
	out := make([]diffLine, 0, len(lines))
	for i := 0; i < len(lines); {
		if near[i] {
			out = append(out, lines[i])
			i++
			continue
		}
		j := i
		for j < len(lines) && !near[j] {
			j++
		}
		if j-i <= 1 {
			out = append(out, lines[i:j]...)
		} else {
			out = append(out, diffLine{kind: lineFold, old: lines[i].old, new: lines[i].new, folded: j - i})
		}
		i = j
	}
	return out
}
