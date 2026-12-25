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
// changed in it; changed says the server marked the line at all, which a
// deleted blank line difftastic sees no syntax in isn't. dim marks a line
// outside the function a step is about.
type diffLine struct {
	kind    lineKind
	old     int
	new     int
	text    string
	spans   []protocol.ByteRange
	changed bool
	dim     bool
	// folded is how many lines a lineFold stands for.
	folded int
	// md is a rendered Markdown row, drawn in place of text. Its rows share
	// a source line: cont marks every row but the first, which alone shows
	// the line numbers, and more every row but the last, under which the
	// line's comments go. hunks are the hunks the row's block touches.
	md    *mdRow
	cont  bool
	more  bool
	hunks []string
}

// diffDoc is a file's diff as the app draws it.
type diffDoc struct {
	path   string
	engine protocol.DiffEngine
	lines  []diffLine
	// rows are the side-by-side pairs, as the server lined them up, and
	// oldRow and newRow the row each line is in.
	rows     []protocol.DiffRow
	oldRow   map[int]int
	newRow   map[int]int
	oldText  []string
	newText  []string
	oldSpans map[int][]protocol.ByteRange
	newSpans map[int][]protocol.ByteRange
	// noteAt is the line each note's text was found on, by the note's id, or
	// 0 when the file no longer has it: looked up once, not on every draw.
	noteAt map[string]int
}

// newDiffDoc turns the server's two lined-up versions into unified lines,
// as the Neovim plugin did: a row with both sides and nothing marked is
// unchanged. A run of other rows with nothing marked in it is only
// formatting, which difftastic doesn't count as a change, so it shows as its
// new lines unchanged; any other run shows its old lines deleted, then its
// new lines added.
func newDiffDoc(path string, fd protocol.FileDiffResult) *diffDoc {
	d := &diffDoc{
		path: path, engine: fd.Engine, rows: fd.Rows, oldText: fd.OldLines, newText: fd.NewLines,
		oldRow: map[int]int{}, newRow: map[int]int{},
		oldSpans: spansByLine(fd.OldChanges), newSpans: spansByLine(fd.NewChanges),
		noteAt: map[string]int{},
	}
	for i, r := range fd.Rows {
		if r.Old != 0 {
			d.oldRow[r.Old] = i
		}
		if r.New != 0 {
			d.newRow[r.New] = i
		}
	}
	marked := func(r protocol.DiffRow) bool {
		_, o := d.oldSpans[r.Old]
		_, n := d.newSpans[r.New]
		return (r.Old != 0 && o) || (r.New != 0 && n)
	}
	same := func(r protocol.DiffRow) bool { return r.Old != 0 && r.New != 0 && !marked(r) }
	for i := 0; i < len(fd.Rows); {
		r := fd.Rows[i]
		if same(r) {
			d.lines = append(d.lines, diffLine{kind: lineSame, old: r.Old, new: r.New, text: at(fd.NewLines, r.New)})
			i++
			continue
		}
		j, real := i, marked(r)
		for j+1 < len(fd.Rows) && !same(fd.Rows[j+1]) {
			j++
			real = real || marked(fd.Rows[j])
		}
		run := fd.Rows[i : j+1]
		i = j + 1
		if !real {
			for _, k := range run {
				if k.New != 0 {
					d.lines = append(d.lines, diffLine{kind: lineSame, old: k.Old, new: k.New, text: at(fd.NewLines, k.New)})
				}
			}
			continue
		}
		for _, k := range run {
			if k.Old != 0 {
				spans, ok := d.oldSpans[k.Old]
				d.lines = append(d.lines, diffLine{kind: lineDel, old: k.Old, text: at(fd.OldLines, k.Old), spans: spans, changed: ok})
			}
		}
		for _, k := range run {
			if k.New != 0 {
				spans, ok := d.newSpans[k.New]
				d.lines = append(d.lines, diffLine{kind: lineAdd, new: k.New, text: at(fd.NewLines, k.New), spans: spans, changed: ok})
			}
		}
	}
	return d
}

// rowOf is the server's row a line is in.
func (d *diffDoc) rowOf(l diffLine) int {
	if l.kind == lineDel {
		return d.oldRow[l.old]
	}
	return d.newRow[l.new]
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

// zen is the whole file with every line outside n dimmed, as the Neovim
// plugin showed a step: n's own lines all show, and with foldOutside the
// dimmed lines fold away, foldContext of them kept beside n.
func (d *diffDoc) zen(n *protocol.Node, foldOutside bool) []diffLine {
	out := make([]diffLine, 0, len(d.lines))
	for _, l := range d.lines {
		l.dim = !inside(l, n)
		out = append(out, l)
	}
	if !foldOutside {
		return out
	}
	return foldWith(out, func(l diffLine) bool { return !l.dim })
}

// inside reports whether l is a line of n: in its head lines, or a deleted
// line in its base lines.
func inside(l diffLine, n *protocol.Node) bool {
	if l.new != 0 {
		return l.new >= n.Lines[0] && l.new <= n.Lines[1]
	}
	return n.BaseLines != nil && l.old >= n.BaseLines[0] && l.old <= n.BaseLines[1]
}

// foldContext is how many unchanged lines stay in view on each side of a
// change when the rest are folded away.
const foldContext = 3

func fold(lines []diffLine) []diffLine {
	return foldWith(lines, func(l diffLine) bool { return l.kind == lineAdd || l.kind == lineDel })
}

// foldWith keeps the lines keep says to, with foldContext lines on each
// side of them, and folds every longer run of the rest into one line. A
// fold line is dimmed when the lines it stands for were.
func foldWith(lines []diffLine, keep func(diffLine) bool) []diffLine {
	near := make([]bool, len(lines))
	for i, l := range lines {
		if keep(l) {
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
		for j < len(lines) && !near[j] && lines[j].dim == lines[i].dim {
			j++
		}
		if j-i <= 1 {
			out = append(out, lines[i:j]...)
		} else {
			out = append(out, diffLine{kind: lineFold, old: lines[i].old, new: lines[i].new, folded: j - i, dim: lines[i].dim})
		}
		i = j
	}
	return out
}
