//go:build integration

package difftastic_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/difftastic"
)

func TestDiff(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		file     core.File
		old, new string
		want     core.FileDiff
	}{
		{
			name: "marks the changed syntax, not the whole line",
			file: core.File{Path: "api/a.go", Status: core.FileModified, Hunks: []core.Hunk{
				{Old: core.Span{Start: 2, Count: 0}, New: core.Span{Start: 3, Count: 1}},
				{Old: core.Span{Start: 4, Count: 1}, New: core.Span{Start: 5, Count: 1}},
				{Old: core.Span{Start: 6, Count: 2}, New: core.Span{Start: 6, Count: 0}},
			}},
			old: "package a\n\nfunc A() int {\n\treturn 1\n}\n\nfunc Gone() {}\n",
			new: "package a\n\n// é\nfunc A() int {\n\treturn 2 + 1\n}\n",
			want: core.FileDiff{
				Engine: core.EngineDifftastic,
				Old:    []string{"package a", "", "func A() int {", "\treturn 1", "}", "", "func Gone() {}"},
				New:    []string{"package a", "", "// é", "func A() int {", "\treturn 2 + 1", "}"},
				Rows: []core.AlignedRow{
					{Old: 1, New: 1}, {Old: 2, New: 2}, {Old: 0, New: 3}, {Old: 3, New: 4},
					{Old: 4, New: 5}, {Old: 5, New: 6}, {Old: 6, New: 0}, {Old: 7, New: 0},
				},
				OldChanges: []core.LineChange{
					{Line: 4, Spans: []core.ByteSpan{}},
					{Line: 7, Spans: []core.ByteSpan{{Start: 0, End: 4}, {Start: 5, End: 9}, {Start: 9, End: 10}, {Start: 10, End: 11}, {Start: 12, End: 13}, {Start: 13, End: 14}}},
				},
				NewChanges: []core.LineChange{
					{Line: 3, Spans: []core.ByteSpan{{Start: 0, End: 5}}},
					{Line: 5, Spans: []core.ByteSpan{{Start: 8, End: 9}, {Start: 10, End: 11}}},
				},
			},
		},
		{
			name: "a reformat lines up by hunks and marks nothing",
			file: core.File{Path: "a.go", Status: core.FileModified, Hunks: []core.Hunk{
				{Old: core.Span{Start: 3, Count: 1}, New: core.Span{Start: 3, Count: 3}},
			}},
			old: "package a\n\nfunc A() int { return 1 }\n",
			new: "package a\n\nfunc A() int {\n\treturn 1\n}\n",
			want: core.FileDiff{
				Engine:     core.EngineDifftastic,
				Old:        []string{"package a", "", "func A() int { return 1 }"},
				New:        []string{"package a", "", "func A() int {", "\treturn 1", "}"},
				Rows:       []core.AlignedRow{{Old: 1, New: 1}, {Old: 2, New: 2}, {Old: 3, New: 3}, {Old: 0, New: 4}, {Old: 0, New: 5}},
				OldChanges: []core.LineChange{},
				NewChanges: []core.LineChange{},
			},
		},
		{
			name: "a file difftastic has no grammar for is marked line by line",
			file: core.File{Path: "notes", Status: core.FileModified, Hunks: []core.Hunk{
				{Old: core.Span{Start: 1, Count: 1}, New: core.Span{Start: 1, Count: 1}},
			}},
			old: "old words\n",
			new: "new words\n",
			want: core.FileDiff{
				Engine:     core.EngineDifftastic,
				Old:        []string{"old words"},
				New:        []string{"new words"},
				Rows:       []core.AlignedRow{{Old: 1, New: 1}},
				OldChanges: []core.LineChange{{Line: 1, Spans: []core.ByteSpan{{Start: 0, End: 3}, {Start: 3, End: 4}, {Start: 4, End: 9}}}},
				NewChanges: []core.LineChange{{Line: 1, Spans: []core.ByteSpan{{Start: 0, End: 3}, {Start: 3, End: 4}, {Start: 4, End: 9}}}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := difftastic.Diff(context.Background(), tt.file, []byte(tt.old), []byte(tt.new))
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDiff_RefusesTextThatIsNotUTF8(t *testing.T) {
	t.Parallel()
	file := core.File{Path: "a.go", Status: core.FileModified}

	_, err := difftastic.Diff(context.Background(), file, []byte("\xff\xfe not text\n"), []byte("x\n"))

	require.Error(t, err)
}
