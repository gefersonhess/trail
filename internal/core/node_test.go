package core_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail-server/internal/core"
)

func fn(id string, start, end core.Line) core.Function {
	return core.Function{ID: core.NodeID(id), Short: id, Package: "p", Start: start, End: end}
}

func hunk(oldStart core.Line, oldCount int, newStart core.Line, newCount int) core.Hunk {
	return core.Hunk{Old: span(oldStart, oldCount), New: span(newStart, newCount)}
}

type nodeShape struct {
	ID     core.NodeID
	Path   string
	Start  core.Line
	Status core.NodeStatus
}

func nodeShapes(nodes []core.Node) []nodeShape {
	shapes := []nodeShape{}
	for _, n := range nodes {
		shapes = append(shapes, nodeShape{ID: n.ID, Path: n.Path, Start: n.Start, Status: n.Status})
	}
	return shapes
}

func TestChangedNodes(t *testing.T) {
	t.Parallel()
	modified := func(hunks ...core.Hunk) core.File {
		return core.File{Path: "a.go", OldPath: "a.go", Status: core.FileModified, Hunks: hunks}
	}
	tests := []struct {
		name string
		file core.File
		base []core.Function
		head []core.Function
		want []nodeShape
	}{
		{
			name: "a line changed inside a function",
			file: modified(hunk(5, 1, 5, 1)),
			base: []core.Function{fn("A", 3, 7), fn("B", 9, 12)},
			head: []core.Function{fn("A", 3, 7), fn("B", 9, 12)},
			want: []nodeShape{{ID: "A", Path: "a.go", Start: 3, Status: core.NodeChanged}},
		},
		{
			name: "lines removed from inside a function, nothing added",
			file: modified(hunk(10, 2, 9, 0)),
			base: []core.Function{fn("A", 3, 7), fn("B", 9, 14)},
			head: []core.Function{fn("A", 3, 7), fn("B", 9, 12)},
			want: []nodeShape{{ID: "B", Path: "a.go", Start: 9, Status: core.NodeChanged}},
		},
		{
			name: "a function added",
			file: modified(hunk(7, 0, 8, 4)),
			base: []core.Function{fn("A", 3, 7)},
			head: []core.Function{fn("A", 3, 7), fn("New", 9, 11)},
			want: []nodeShape{{ID: "New", Path: "a.go", Start: 9, Status: core.NodeAdded}},
		},
		{
			name: "a function deleted",
			file: modified(hunk(8, 4, 7, 0)),
			base: []core.Function{fn("A", 3, 7), fn("Old", 9, 11)},
			head: []core.Function{fn("A", 3, 7)},
			want: []nodeShape{{ID: "Old", Path: "a.go", Start: 9, Status: core.NodeDeleted}},
		},
		{
			name: "a change between functions touches none",
			file: modified(hunk(8, 1, 8, 1)),
			base: []core.Function{fn("A", 3, 7), fn("B", 9, 12)},
			head: []core.Function{fn("A", 3, 7), fn("B", 9, 12)},
			want: []nodeShape{},
		},
		{
			name: "one hunk across two functions, and lines shifted by an earlier hunk",
			file: modified(hunk(2, 0, 2, 3), hunk(7, 3, 10, 3)),
			base: []core.Function{fn("A", 3, 7), fn("B", 9, 12)},
			head: []core.Function{fn("A", 6, 10), fn("B", 12, 15)},
			want: []nodeShape{
				{ID: "A", Path: "a.go", Start: 6, Status: core.NodeChanged},
				{ID: "B", Path: "a.go", Start: 12, Status: core.NodeChanged},
			},
		},
		{
			name: "a function renamed is one deleted and one added",
			file: modified(hunk(3, 1, 3, 1)),
			base: []core.Function{fn("Old", 3, 7)},
			head: []core.Function{fn("New", 3, 7)},
			want: []nodeShape{
				{ID: "New", Path: "a.go", Start: 3, Status: core.NodeAdded},
				{ID: "Old", Path: "a.go", Start: 3, Status: core.NodeDeleted},
			},
		},
		{
			name: "an added file adds every function",
			file: core.File{Path: "new.go", Status: core.FileAdded, Hunks: []core.Hunk{hunk(0, 0, 1, 12)}},
			head: []core.Function{fn("B", 9, 12), fn("A", 3, 7)},
			want: []nodeShape{
				{ID: "A", Path: "new.go", Start: 3, Status: core.NodeAdded},
				{ID: "B", Path: "new.go", Start: 9, Status: core.NodeAdded},
			},
		},
		{
			name: "a deleted node keeps its path in the base",
			file: core.File{Path: "new.go", OldPath: "old.go", Status: core.FileRenamed, Hunks: []core.Hunk{hunk(9, 4, 8, 0)}},
			base: []core.Function{fn("A", 3, 7), fn("B", 9, 12)},
			head: []core.Function{fn("A", 3, 7)},
			want: []nodeShape{{ID: "B", Path: "old.go", Start: 9, Status: core.NodeDeleted}},
		},
		{
			name: "no hunks, no nodes",
			file: core.File{Path: "mode.go", OldPath: "mode.go", Status: core.FileModified},
			base: []core.Function{fn("A", 3, 7)},
			head: []core.Function{fn("A", 3, 7)},
			want: []nodeShape{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := core.ChangedNodes(tt.file, tt.base, tt.head)

			assert.Equal(t, tt.want, nodeShapes(got))
		})
	}
}
