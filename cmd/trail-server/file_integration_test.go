//go:build integration

package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func file(id int, params map[string]any) string {
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "review/file", "params": params})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

type fileResult struct {
	Lines []string `json:"lines"`
	First int      `json:"first"`
	Total int      `json:"total"`
}

// fileRepo is diffRepo with a file over review/file's size limit on the
// feature branch.
func fileRepo(t *testing.T) *repo {
	t.Helper()
	r := diffRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "big.txt"), []byte(strings.Repeat("x\n", 9<<20)), 0o644))
	r.commit("a big file")
	return r
}

func TestReviewFile(t *testing.T) {
	t.Parallel()
	r := fileRepo(t)
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "ignore": []string{"vendor/**"}}))
	require.Nil(t, opened.Error, "%+v", opened.Error)
	feature, base := splitLines(usersFeature), splitLines(usersBase)

	tests := []struct {
		name   string
		params map[string]any
		want   fileResult
	}{
		{
			name:   "the whole file at the head",
			params: map[string]any{"side": "head", "path": "api/users.go"},
			want:   fileResult{Lines: feature, First: 1, Total: len(feature)},
		},
		{
			name:   "the base is the merge base, not main as it is now",
			params: map[string]any{"side": "base", "path": "api/users.go"},
			want:   fileResult{Lines: base, First: 1, Total: len(base)},
		},
		{
			name:   "a range",
			params: map[string]any{"side": "head", "path": "api/users.go", "lines": []int{3, 5}},
			want:   fileResult{Lines: feature[2:5], First: 3, Total: len(feature)},
		},
		{
			name:   "a range running past the end",
			params: map[string]any{"side": "head", "path": "api/users.go", "lines": []int{8, 20}},
			want:   fileResult{Lines: feature[7:], First: 8, Total: len(feature)},
		},
		{
			name:   "a range wholly past the end",
			params: map[string]any{"side": "head", "path": "api/users.go", "lines": []int{40, 50}},
			want:   fileResult{Lines: []string{}, First: 40, Total: len(feature)},
		},
		{
			name:   "a file the diff doesn't touch, even an ignored one",
			params: map[string]any{"side": "head", "path": "vendor/lib/lib.go"},
			want:   fileResult{Lines: []string{"package lib", "", "func L() { _ = 2 }"}, First: 1, Total: 3},
		},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.params["review"] = "r1"

			got := c.call(file(i+2, tt.params))

			require.Nil(t, got.Error, "%+v", got.Error)
			var result fileResult
			require.NoError(t, json.Unmarshal(got.Result, &result))
			assert.Equal(t, tt.want, result)
		})
	}
}

func TestReviewFile_Errors(t *testing.T) {
	t.Parallel()
	r := fileRepo(t)
	c := startClient(t)
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)

	tests := []struct {
		name     string
		params   map[string]any
		wantCode int
	}{
		{name: "unknown review", params: map[string]any{"review": "r9", "side": "head", "path": "api/users.go"}, wantCode: 1004},
		{name: "a missing file", params: map[string]any{"review": "r1", "side": "head", "path": "api/nope.go"}, wantCode: 1009},
		{name: "a file only the head has, at the base", params: map[string]any{"review": "r1", "side": "base", "path": "api/new.go"}, wantCode: 1009},
		{name: "a directory", params: map[string]any{"review": "r1", "side": "head", "path": "api"}, wantCode: 1009},
		{name: "a path out of the repository", params: map[string]any{"review": "r1", "side": "head", "path": "../etc/passwd"}, wantCode: 1009},
		{name: "a binary file", params: map[string]any{"review": "r1", "side": "head", "path": "logo.png"}, wantCode: 1008},
		{name: "a file over the size limit", params: map[string]any{"review": "r1", "side": "head", "path": "big.txt"}, wantCode: 1010},
		{name: "an unknown side", params: map[string]any{"review": "r1", "side": "main", "path": "api/users.go"}, wantCode: -32602},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.call(file(i+2, tt.params))

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code, got.Error.Message)
		})
	}
}
