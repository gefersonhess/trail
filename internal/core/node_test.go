package core_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail/internal/core"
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

func TestChangedNodes_ListEachNodesHunks(t *testing.T) {
	t.Parallel()
	first := core.Hunk{ID: "h1", Old: span(4, 1), New: span(4, 1)}
	second := core.Hunk{ID: "h2", Old: span(6, 0), New: span(7, 2)}
	across := core.Hunk{ID: "h3", Old: span(11, 3), New: span(12, 2)}
	file := core.File{Path: "a.go", OldPath: "a.go", Status: core.FileModified, Hunks: []core.Hunk{first, second, across}}
	base := []core.Function{fn("A", 3, 7), fn("B", 10, 12), fn("Old", 13, 15)}
	head := []core.Function{fn("A", 3, 9), fn("B", 11, 13)}

	nodes := core.ChangedNodes(file, base, head)

	hunks := map[core.NodeID][]core.HunkID{}
	for _, n := range nodes {
		hunks[n.ID] = n.Hunks
	}
	assert.Equal(t, map[core.NodeID][]core.HunkID{
		"A":   {"h1", "h2"},
		"B":   {"h3"},
		"Old": {"h3"},
	}, hunks)
}

func TestChangedNodes_KeepWhereEachNodeWasInTheBase(t *testing.T) {
	t.Parallel()
	file := core.File{Path: "a.go", OldPath: "a.go", Status: core.FileModified, Hunks: []core.Hunk{
		{ID: "h1", Old: span(4, 1), New: span(6, 1)},
		{ID: "h2", Old: span(10, 1), New: span(12, 0)},
		{ID: "h3", Old: span(12, 0), New: span(15, 2)},
	}}
	base := []core.Function{fn("Changed", 3, 5), fn("Gone", 9, 11)}
	head := []core.Function{fn("Changed", 5, 8), fn("New", 14, 17)}

	nodes := core.ChangedNodes(file, base, head)

	ranges := map[core.NodeID][4]core.Line{}
	for _, n := range nodes {
		ranges[n.ID] = [4]core.Line{n.Start, n.End, n.BaseStart, n.BaseEnd}
	}
	assert.Equal(t, map[core.NodeID][4]core.Line{
		"Changed": {5, 8, 3, 5},
		"New":     {14, 17, 0, 0},
		"Gone":    {9, 11, 9, 11},
	}, ranges, "a changed node has both ranges, an added one only the head's, a deleted one the base's twice")
}

// A condition is part of a function's id, but gaining, losing or changing one
// doesn't make it another function.
func TestChangedNodes_FollowAChangedCondition(t *testing.T) {
	t.Parallel()
	under := func(condition string) core.Function {
		f := core.Function{ID: "set", Name: "set", Short: "set", Start: 3, End: 5, Condition: condition}
		if condition != "" {
			f.ID = core.NodeID("set@" + condition)
		}
		return f
	}
	tests := []struct {
		name string
		base []core.Function
		head []core.Function
		want []nodeShape
	}{
		{name: "gained", base: []core.Function{under("")}, head: []core.Function{under("linux")}, want: []nodeShape{{ID: "set@linux", Path: "a.go", Start: 3, Status: core.NodeChanged}}},
		{name: "lost", base: []core.Function{under("linux")}, head: []core.Function{under("")}, want: []nodeShape{{ID: "set", Path: "a.go", Start: 3, Status: core.NodeChanged}}},
		{name: "same condition in a renamed file", base: []core.Function{{ID: "set@old_linux.go", Name: "set", Short: "set", Start: 3, End: 5, Condition: "linux"}}, head: []core.Function{{ID: "set@new_linux.go", Name: "set", Short: "set", Start: 3, End: 5, Condition: "linux"}}, want: []nodeShape{{ID: "set@new_linux.go", Path: "a.go", Start: 3, Status: core.NodeChanged}}},
		{name: "two in one file are two changes", base: []core.Function{under("unix"), under("windows")}, head: []core.Function{under("unix"), under("windows")}, want: []nodeShape{
			{ID: "set@unix", Path: "a.go", Start: 3, Status: core.NodeChanged},
			{ID: "set@windows", Path: "a.go", Start: 3, Status: core.NodeChanged},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			file := core.File{Path: "a.go", OldPath: "a.go", Status: core.FileModified, Hunks: []core.Hunk{hunk(4, 1, 4, 1)}}
			assert.Equal(t, tt.want, nodeShapes(core.ChangedNodes(file, tt.base, tt.head)))
		})
	}
}

func TestChangedNodes_FollowChangedParameters(t *testing.T) {
	t.Parallel()
	save := func(params string) core.Function {
		return core.Function{ID: core.NodeID("Store.save" + params), Name: "Store.save", Short: "Store.save", Start: 3, End: 5}
	}
	tests := []struct {
		name string
		base []core.Function
		head []core.Function
		want []nodeShape
	}{
		{name: "a parameter added", base: []core.Function{save("(User)")}, head: []core.Function{save("(User,boolean)")}, want: []nodeShape{
			{ID: "Store.save(User,boolean)", Path: "Store.java", Start: 3, Status: core.NodeChanged},
		}},
		{name: "an overload that stays is not the one that changed", base: []core.Function{save("(User)"), save("(Id)")}, head: []core.Function{save("(User,boolean)"), save("(Id)")}, want: []nodeShape{
			{ID: "Store.save(User,boolean)", Path: "Store.java", Start: 3, Status: core.NodeChanged},
			{ID: "Store.save(Id)", Path: "Store.java", Start: 3, Status: core.NodeChanged},
		}},
		{name: "an overload added", base: []core.Function{save("(User)")}, head: []core.Function{save("(User)"), save("(Id)")}, want: []nodeShape{
			{ID: "Store.save(User)", Path: "Store.java", Start: 3, Status: core.NodeChanged},
			{ID: "Store.save(Id)", Path: "Store.java", Start: 3, Status: core.NodeAdded},
		}},
		{name: "two changed at once can't be told apart", base: []core.Function{save("(A)"), save("(B)")}, head: []core.Function{save("(C)"), save("(D)")}, want: []nodeShape{
			{ID: "Store.save(C)", Path: "Store.java", Start: 3, Status: core.NodeAdded},
			{ID: "Store.save(D)", Path: "Store.java", Start: 3, Status: core.NodeAdded},
			{ID: "Store.save(A)", Path: "Store.java", Start: 3, Status: core.NodeDeleted},
			{ID: "Store.save(B)", Path: "Store.java", Start: 3, Status: core.NodeDeleted},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			file := core.File{Path: "Store.java", OldPath: "Store.java", Status: core.FileModified, Hunks: []core.Hunk{hunk(4, 1, 4, 1)}}
			assert.Equal(t, tt.want, nodeShapes(core.ChangedNodes(file, tt.base, tt.head)))
		})
	}
}
