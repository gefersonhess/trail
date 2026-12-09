package core_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/core"
)

func row(old, new core.Line) core.AlignedRow {
	return core.AlignedRow{Old: old, New: new}
}

func whole(line core.Line, start, end int) core.LineChange {
	return core.LineChange{Line: line, Spans: []core.ByteSpan{{Start: start, End: end}}}
}

func TestLineDiff(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		file     core.File
		old, new string
		want     core.FileDiff
	}{
		{
			name: "a changed line pairs with its replacement",
			file: core.File{Status: core.FileModified, Hunks: []core.Hunk{{Old: span(2, 1), New: span(2, 1)}}},
			old:  "a\nb\nc\n",
			new:  "a\nB\nc\n",
			want: core.FileDiff{
				Engine:     core.EngineLine,
				Old:        []string{"a", "b", "c"},
				New:        []string{"a", "B", "c"},
				Rows:       []core.AlignedRow{row(1, 1), row(2, 2), row(3, 3)},
				OldChanges: []core.LineChange{whole(2, 0, 1)},
				NewChanges: []core.LineChange{whole(2, 0, 1)},
			},
		},
		{
			name: "the shorter side of a hunk gets empty rows",
			file: core.File{Status: core.FileModified, Hunks: []core.Hunk{{Old: span(2, 1), New: span(2, 3)}}},
			old:  "a\nb\nc\n",
			new:  "a\nx\ny\nz\nc\n",
			want: core.FileDiff{
				Engine:     core.EngineLine,
				Old:        []string{"a", "b", "c"},
				New:        []string{"a", "x", "y", "z", "c"},
				Rows:       []core.AlignedRow{row(1, 1), row(2, 2), row(0, 3), row(0, 4), row(3, 5)},
				OldChanges: []core.LineChange{whole(2, 0, 1)},
				NewChanges: []core.LineChange{whole(2, 0, 1), whole(3, 0, 1), whole(4, 0, 1)},
			},
		},
		{
			name: "a pure addition starts after the line its old span names",
			file: core.File{Status: core.FileModified, Hunks: []core.Hunk{
				{Old: span(1, 0), New: span(2, 1)},
				{Old: span(3, 1), New: span(3, 0)},
			}},
			old: "a\nb\nc\nd\n",
			new: "a\nnew\nb\nd\n",
			want: core.FileDiff{
				Engine:     core.EngineLine,
				Old:        []string{"a", "b", "c", "d"},
				New:        []string{"a", "new", "b", "d"},
				Rows:       []core.AlignedRow{row(1, 1), row(0, 2), row(2, 3), row(3, 0), row(4, 4)},
				OldChanges: []core.LineChange{whole(3, 0, 1)},
				NewChanges: []core.LineChange{whole(2, 0, 3)},
			},
		},
		{
			name: "spans skip leading whitespace, and a blank changed line has none",
			file: core.File{Status: core.FileModified, Hunks: []core.Hunk{{Old: span(1, 1), New: span(1, 2)}}},
			old:  "\treturn 1\r\n",
			new:  "\treturn 2\r\n  \r\n",
			want: core.FileDiff{
				Engine:     core.EngineLine,
				Old:        []string{"\treturn 1"},
				New:        []string{"\treturn 2", "  "},
				Rows:       []core.AlignedRow{row(1, 1), row(0, 2)},
				OldChanges: []core.LineChange{whole(1, 1, 9)},
				NewChanges: []core.LineChange{whole(1, 1, 9), {Line: 2, Spans: []core.ByteSpan{}}},
			},
		},
		{
			name: "an added file has only new rows",
			file: core.File{Status: core.FileAdded, Hunks: []core.Hunk{{Old: span(0, 0), New: span(1, 2)}}},
			new:  "x\ny",
			want: core.FileDiff{
				Engine:     core.EngineLine,
				Old:        []string{},
				New:        []string{"x", "y"},
				Rows:       []core.AlignedRow{row(0, 1), row(0, 2)},
				OldChanges: []core.LineChange{},
				NewChanges: []core.LineChange{whole(1, 0, 1), whole(2, 0, 1)},
			},
		},
		{
			name: "a rename without changes lines up every row",
			file: core.File{Status: core.FileRenamed},
			old:  "a\nb\n",
			new:  "a\nb\n",
			want: core.FileDiff{
				Engine:     core.EngineLine,
				Old:        []string{"a", "b"},
				New:        []string{"a", "b"},
				Rows:       []core.AlignedRow{row(1, 1), row(2, 2)},
				OldChanges: []core.LineChange{},
				NewChanges: []core.LineChange{},
			},
		},
		{
			name: "hunks past the end of the text still give every line a row",
			file: core.File{Status: core.FileModified, Hunks: []core.Hunk{{Old: span(5, 1), New: span(5, 1)}}},
			old:  "a\n",
			new:  "a\nb\n",
			want: core.FileDiff{
				Engine:     core.EngineLine,
				Old:        []string{"a"},
				New:        []string{"a", "b"},
				Rows:       []core.AlignedRow{row(1, 1), row(0, 2)},
				OldChanges: []core.LineChange{},
				NewChanges: []core.LineChange{},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, core.LineDiff(tt.file, []byte(tt.old), []byte(tt.new)))
		})
	}
}

func TestSplitLines(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		text string
		want []string
	}{
		{name: "empty", text: "", want: []string{}},
		{name: "one newline is one empty line", text: "\n", want: []string{""}},
		{name: "no final newline", text: "a\nb", want: []string{"a", "b"}},
		{name: "crlf", text: "a\r\nb\r\n", want: []string{"a", "b"}},
		{name: "a lone carriage return stays", text: "a\rb\n", want: []string{"a\rb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, core.SplitLines([]byte(tt.text)))
		})
	}
}

func FuzzLineDiff(f *testing.F) {
	f.Add("a\nb\nc\n", "a\nB\nc\n", 2, 1, 2, 1, 0, 0, 0, 0)
	f.Add("a\nb\nc\nd\n", "a\nnew\nb\nd\n", 1, 0, 2, 1, 3, 1, 3, 0)
	f.Add("", "x\ny", 0, 0, 1, 2, 0, 0, 0, 0)
	f.Add("a\n", "a\nb\n", 5, 1, 5, 1, -1, 3, 0, 9)
	f.Fuzz(func(t *testing.T, old, new string, os1, oc1, ns1, nc1, os2, oc2, ns2, nc2 int) {
		clamp := func(v int) int { return min(max(v, -2), 64) }
		hunk := func(os, oc, ns, nc int) core.Hunk {
			return core.Hunk{
				Old: core.Span{Start: core.Line(clamp(os)), Count: max(clamp(oc), 0)},
				New: core.Span{Start: core.Line(clamp(ns)), Count: max(clamp(nc), 0)},
			}
		}
		file := core.File{Status: core.FileModified, Hunks: []core.Hunk{hunk(os1, oc1, ns1, nc1), hunk(os2, oc2, ns2, nc2)}}

		d := core.LineDiff(file, []byte(old), []byte(new))

		var olds, news []core.Line
		for _, r := range d.Rows {
			require.False(t, r.Old == 0 && r.New == 0, "an empty row")
			if r.Old != 0 {
				olds = append(olds, r.Old)
			}
			if r.New != 0 {
				news = append(news, r.New)
			}
		}
		assert.Equal(t, firstLines(len(d.Old)), olds, "each old line once, in order")
		assert.Equal(t, firstLines(len(d.New)), news, "each new line once, in order")
		for _, c := range d.OldChanges {
			require.True(t, c.Line >= 1 && int(c.Line) <= len(d.Old), "old change on line %d", c.Line)
		}
		for _, c := range d.NewChanges {
			require.True(t, c.Line >= 1 && int(c.Line) <= len(d.New), "new change on line %d", c.Line)
		}
	})
}

func firstLines(n int) []core.Line {
	var out []core.Line
	for i := range n {
		out = append(out, core.Line(i+1))
	}
	return out
}
