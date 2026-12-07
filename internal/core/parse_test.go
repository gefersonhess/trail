package core_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/core"
)

func lines(text ...string) string {
	return strings.Join(text, "\n") + "\n"
}

type fileShape struct {
	Path    string
	OldPath string
	Status  core.FileStatus
	Binary  bool
	Hunks   [][2]core.Span
}

func shapeOf(files []core.File) []fileShape {
	shapes := []fileShape{}
	for _, f := range files {
		s := fileShape{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Binary: f.Binary}
		for _, h := range f.Hunks {
			s.Hunks = append(s.Hunks, [2]core.Span{h.Old, h.New})
		}
		shapes = append(shapes, s)
	}
	return shapes
}

func span(start core.Line, count int) core.Span {
	return core.Span{Start: start, Count: count}
}

func TestParseDiff(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		diff string
		want []fileShape
	}{
		{
			name: "empty",
			diff: "",
			want: []fileShape{},
		},
		{
			name: "modified with two hunks",
			diff: lines(
				"diff --git a/mod.txt b/mod.txt",
				"index 9405325..91ac79b 100644",
				"--- a/mod.txt",
				"+++ b/mod.txt",
				"@@ -2 +2 @@ a",
				"-b",
				"+B",
				"@@ -5,0 +6 @@ e",
				"+f",
			),
			want: []fileShape{{Path: "mod.txt", OldPath: "mod.txt", Status: core.FileModified, Hunks: [][2]core.Span{
				{span(2, 1), span(2, 1)},
				{span(5, 0), span(6, 1)},
			}}},
		},
		{
			name: "added",
			diff: lines(
				"diff --git a/added.txt b/added.txt",
				"new file mode 100644",
				"index 0000000..3e75765",
				"--- /dev/null",
				"+++ b/added.txt",
				"@@ -0,0 +1 @@",
				"+new",
			),
			want: []fileShape{{Path: "added.txt", Status: core.FileAdded, Hunks: [][2]core.Span{{span(0, 0), span(1, 1)}}}},
		},
		{
			name: "deleted",
			diff: lines(
				"diff --git a/del.txt b/del.txt",
				"deleted file mode 100644",
				"index 286c5f5..0000000",
				"--- a/del.txt",
				"+++ /dev/null",
				"@@ -1 +0,0 @@",
				"-gone",
			),
			want: []fileShape{{Path: "del.txt", OldPath: "del.txt", Status: core.FileDeleted, Hunks: [][2]core.Span{{span(1, 1), span(0, 0)}}}},
		},
		{
			name: "renamed with a change",
			diff: lines(
				"diff --git a/old.txt b/new.txt",
				"similarity index 68%",
				"rename from old.txt",
				"rename to new.txt",
				"index f384549..7cdb995 100644",
				"--- a/old.txt",
				"+++ b/new.txt",
				"@@ -3 +3 @@ two",
				"-three",
				"+THREE",
			),
			want: []fileShape{{Path: "new.txt", OldPath: "old.txt", Status: core.FileRenamed, Hunks: [][2]core.Span{{span(3, 1), span(3, 1)}}}},
		},
		{
			name: "renamed without a change",
			diff: lines(
				"diff --git a/pure.txt b/renamed.txt",
				"similarity index 100%",
				"rename from pure.txt",
				"rename to renamed.txt",
			),
			want: []fileShape{{Path: "renamed.txt", OldPath: "pure.txt", Status: core.FileRenamed}},
		},
		{
			name: "copied",
			diff: lines(
				"diff --git a/a.txt b/b.txt",
				"similarity index 100%",
				"copy from a.txt",
				"copy to b.txt",
			),
			want: []fileShape{{Path: "b.txt", OldPath: "a.txt", Status: core.FileCopied}},
		},
		{
			name: "binary added and deleted",
			diff: lines(
				"diff --git a/bin.dat b/bin.dat",
				"new file mode 100644",
				"index 0000000..8352675",
				"Binary files /dev/null and b/bin.dat differ",
				"diff --git a/gone.bin b/gone.bin",
				"deleted file mode 100644",
				"index bdc955b..0000000",
				"Binary files a/gone.bin and /dev/null differ",
			),
			want: []fileShape{
				{Path: "bin.dat", Status: core.FileAdded, Binary: true},
				{Path: "gone.bin", OldPath: "gone.bin", Status: core.FileDeleted, Binary: true},
			},
		},
		{
			name: "mode change only",
			diff: lines(
				"diff --git a/mode.sh b/mode.sh",
				"old mode 100644",
				"new mode 100755",
			),
			want: []fileShape{{Path: "mode.sh", OldPath: "mode.sh", Status: core.FileModified}},
		},
		{
			name: "quoted non-ASCII path",
			diff: lines(
				`diff --git "a/caf\303\251.txt" "b/caf\303\251.txt"`,
				"index 587be6b..975fbec 100644",
				`--- "a/caf\303\251.txt"`,
				`+++ "b/caf\303\251.txt"`,
				"@@ -1 +1 @@",
				"-x",
				"+y",
			),
			want: []fileShape{{Path: "café.txt", OldPath: "café.txt", Status: core.FileModified, Hunks: [][2]core.Span{{span(1, 1), span(1, 1)}}}},
		},
		{
			name: "quoted path with a space ends in a tab",
			diff: lines(
				`diff --git "a/caf\\xc3 file.txt" "b/caf\\xc3 file.txt"`,
				"index 1275430..a67a12a 100644",
				`--- "a/caf\\xc3 file.txt"`+"\t",
				`+++ "b/caf\\xc3 file.txt"`+"\t",
				"@@ -1,0 +2 @@ same",
				"+more",
			),
			want: []fileShape{{Path: `caf\xc3 file.txt`, OldPath: `caf\xc3 file.txt`, Status: core.FileModified, Hunks: [][2]core.Span{{span(1, 0), span(2, 1)}}}},
		},
		{
			name: "quoted path with a tab",
			diff: lines(
				`diff --git "a/tab\tname.txt" "b/tab\tname.txt"`,
				`--- "a/tab\tname.txt"`,
				`+++ "b/tab\tname.txt"`,
				"@@ -1 +1 @@",
				"-t",
				"+u",
			),
			want: []fileShape{{Path: "tab\tname.txt", OldPath: "tab\tname.txt", Status: core.FileModified, Hunks: [][2]core.Span{{span(1, 1), span(1, 1)}}}},
		},
		{
			name: "no newline at end of file",
			diff: lines(
				"diff --git a/nonl.txt b/nonl.txt",
				"--- a/nonl.txt",
				"+++ b/nonl.txt",
				"@@ -1 +1 @@",
				"-last",
				`\ No newline at end of file`,
				"+last",
			),
			want: []fileShape{{Path: "nonl.txt", OldPath: "nonl.txt", Status: core.FileModified, Hunks: [][2]core.Span{{span(1, 1), span(1, 1)}}}},
		},
		{
			name: "carriage returns are content",
			diff: "diff --git a/crlf.txt b/crlf.txt\n--- a/crlf.txt\n+++ b/crlf.txt\n@@ -2 +2 @@ a\n-b\r\n+B\r\n",
			want: []fileShape{{Path: "crlf.txt", OldPath: "crlf.txt", Status: core.FileModified, Hunks: [][2]core.Span{{span(2, 1), span(2, 1)}}}},
		},
		{
			name: "context lines",
			diff: lines(
				"diff --git a/c.txt b/c.txt",
				"--- a/c.txt",
				"+++ b/c.txt",
				"@@ -1,3 +1,3 @@",
				" a",
				"-b",
				"+B",
				" c",
			),
			want: []fileShape{{Path: "c.txt", OldPath: "c.txt", Status: core.FileModified, Hunks: [][2]core.Span{{span(1, 3), span(1, 3)}}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files, err := core.ParseDiff(strings.NewReader(tt.diff))

			require.NoError(t, err)
			assert.Equal(t, tt.want, shapeOf(files))
		})
	}
}

func TestParseDiff_RejectsMalformedInput(t *testing.T) {
	t.Parallel()
	header := lines("diff --git a/x b/x", "--- a/x", "+++ b/x")
	tests := []struct {
		name string
		diff string
	}{
		{name: "text before the first file", diff: lines("hello", "diff --git a/x b/x")},
		{name: "hunk shorter than its header", diff: header + lines("@@ -1,2 +1 @@", "-a", "+b")},
		{name: "hunk shorter than its header, then another file", diff: header + lines("@@ -1,2 +1 @@", "-a", "diff --git a/y b/y")},
		{name: "hunk longer than its header", diff: header + lines("@@ -1 +1 @@", "-a", "+b", "+c")},
		{name: "line that is not part of a hunk", diff: header + lines("@@ -1 +1 @@", "x", "+b")},
		{name: "empty hunk", diff: header + lines("@@ -1,0 +1,0 @@")},
		{name: "combined diff header", diff: header + lines("@@@ -1 -1 +1 @@@")},
		{name: "count that is not a number", diff: header + lines("@@ -1,x +1 @@", "-a", "+b")},
		{name: "unterminated quoted path", diff: lines(`diff --git "a/x b/x`)},
		{name: "file with no path", diff: lines(`diff --git a/x b/y z`, "@@ -1 +1 @@", "-a", "+b")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := core.ParseDiff(strings.NewReader(tt.diff))

			require.Error(t, err)
		})
	}
}

func hunkIDs(t *testing.T, diff string) []core.HunkID {
	t.Helper()
	files, err := core.ParseDiff(strings.NewReader(diff))
	require.NoError(t, err)
	var ids []core.HunkID
	for _, f := range files {
		for _, h := range f.Hunks {
			ids = append(ids, h.ID)
		}
	}
	return ids
}

func TestHunkIDs(t *testing.T) {
	t.Parallel()
	change := func(path string, at int, removed, added string) string {
		return lines(
			"diff --git a/"+path+" b/"+path,
			"--- a/"+path,
			"+++ b/"+path,
			"@@ -"+strconv.Itoa(at)+" +"+strconv.Itoa(at)+" @@",
			"-"+removed,
			"+"+added,
		)
	}

	t.Run("the same change keeps its id when it moves", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, hunkIDs(t, change("a.go", 3, "x", "y")), hunkIDs(t, change("a.go", 40, "x", "y")))
	})
	t.Run("a different file gives a different id", func(t *testing.T) {
		t.Parallel()
		assert.NotEqual(t, hunkIDs(t, change("a.go", 3, "x", "y")), hunkIDs(t, change("b.go", 3, "x", "y")))
	})
	t.Run("different lines give a different id", func(t *testing.T) {
		t.Parallel()
		assert.NotEqual(t, hunkIDs(t, change("a.go", 3, "x", "y")), hunkIDs(t, change("a.go", 3, "x", "z")))
	})
	t.Run("identical changes in one file get distinct ids", func(t *testing.T) {
		t.Parallel()
		diff := change("a.go", 3, "x", "y") + strings.Join([]string{"@@ -9 +9 @@", "-x", "+y"}, "\n") + "\n"

		ids := hunkIDs(t, diff)

		require.Len(t, ids, 2)
		assert.NotEqual(t, ids[0], ids[1])
		assert.Equal(t, ids[0]+"-2", ids[1])
	})
}

func FuzzParseDiff(f *testing.F) {
	f.Add(lines("diff --git a/mod.txt b/mod.txt", "--- a/mod.txt", "+++ b/mod.txt", "@@ -2 +2 @@ a", "-b", "+B", "@@ -5,0 +6 @@ e", "+f"))
	f.Add(lines(`diff --git "a/caf\303\251.txt" "b/caf\303\251.txt"`, `--- "a/caf\303\251.txt"`, `+++ "b/caf\303\251.txt"`, "@@ -1 +1 @@", "-x", "+y"))
	f.Add(lines("diff --git a/pure.txt b/renamed.txt", "rename from pure.txt", "rename to renamed.txt"))
	f.Add(lines("diff --git a/bin.dat b/bin.dat", "new file mode 100644", "Binary files /dev/null and b/bin.dat differ"))
	f.Fuzz(func(t *testing.T, diff string) {
		files, err := core.ParseDiff(strings.NewReader(diff))
		if err != nil {
			return
		}
		seen := map[core.HunkID]bool{}
		for _, file := range files {
			require.NotEmpty(t, file.Path)
			assert.NotEqual(t, core.FileStatusUnknown, file.Status)
			for _, h := range file.Hunks {
				require.False(t, seen[h.ID], "hunk id %s repeats", h.ID)
				seen[h.ID] = true
				assert.True(t, h.Old.Count > 0 || h.New.Count > 0)
			}
		}
	})
}
