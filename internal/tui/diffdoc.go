package tui

import (
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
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
	rows    []protocol.DiffRow
	oldRow  map[int]int
	newRow  map[int]int
	oldText []string
	newText []string
	// noteAt is the line each note's text was found on, by the note's id, or
	// 0 when the file no longer has it: looked up once, not on every draw.
	noteAt map[string]int
}

func newDiffDoc(path string, fd protocol.FileDiffResult) *diffDoc {
	d := &diffDoc{
		path: path, engine: fd.Engine, rows: fd.Rows, oldText: fd.OldLines, newText: fd.NewLines,
		oldRow: map[int]int{}, newRow: map[int]int{}, noteAt: map[string]int{},
	}
	for i, r := range fd.Rows {
		if r.Old != 0 {
			d.oldRow[r.Old] = i
		}
		if r.New != 0 {
			d.newRow[r.New] = i
		}
	}
	kinds := map[reviewing.LineKind]lineKind{reviewing.LineSame: lineSame, reviewing.LineAdded: lineAdd, reviewing.LineDeleted: lineDel}
	for _, l := range reviewing.Lines(fd) {
		d.lines = append(d.lines, diffLine{kind: kinds[l.Kind], old: l.Old, new: l.New, text: l.Text, spans: l.Spans, changed: l.Changed})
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
