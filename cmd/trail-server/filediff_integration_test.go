//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fileDiffResult struct {
	Engine     string      `json:"engine"`
	OldLines   []string    `json:"oldLines"`
	NewLines   []string    `json:"newLines"`
	Rows       [][2]*int   `json:"rows"`
	OldChanges []lineSpans `json:"oldChanges"`
	NewChanges []lineSpans `json:"newChanges"`
}

type lineSpans struct {
	Line  int      `json:"line"`
	Spans [][2]int `json:"spans"`
}

func fileDiff(id int, review, path string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"review/fileDiff","params":{"review":%q,"path":%q}}`, id, review, path)
}

// diffRepo is forked's repository with a file added, one deleted and a
// binary one changed on the feature branch.
func diffRepo(t *testing.T) *repo {
	t.Helper()
	r, _, _ := forked(t)
	r.git("checkout", "-q", "feature")
	r.write(map[string]string{"api/new.go": "package api\n\nfunc New() {}\n"})
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "logo.png"), []byte{0x89, 'P', 'N', 'G', 0, 1, 2}, 0o644))
	r.git("rm", "-q", "README.md")
	r.commit("add, delete and a binary")
	return r
}

// gitOnlyPath is a PATH with git on it and nothing else, so the server
// can't find difftastic.
func gitOnlyPath(t *testing.T) string {
	t.Helper()
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.Symlink(git, filepath.Join(dir, "git")))
	return "PATH=" + dir
}

func openDiffReview(t *testing.T, env ...string) (*client, *repo) {
	t.Helper()
	r := diffRepo(t)
	c := startClient(t, env...)
	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "ignore": []string{"vendor/**"}}))
	require.Nil(t, got.Error, "%+v", got.Error)
	return c, r
}

func splitLines(text string) []string {
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// assertEveryLineOnce checks the rows show each line of both versions once,
// in order.
func assertEveryLineOnce(t *testing.T, d fileDiffResult) {
	t.Helper()
	var olds, news []int
	for _, r := range d.Rows {
		require.False(t, r[0] == nil && r[1] == nil, "an empty row")
		if r[0] != nil {
			olds = append(olds, *r[0])
		}
		if r[1] != nil {
			news = append(news, *r[1])
		}
	}
	count := func(n int) []int {
		var out []int
		for i := range n {
			out = append(out, i+1)
		}
		return out
	}
	assert.Equal(t, count(len(d.OldLines)), olds)
	assert.Equal(t, count(len(d.NewLines)), news)
}

func TestReviewFileDiff_LinesUpAModifiedFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		env        []string
		wantEngine string
	}{
		{name: "with difftastic", wantEngine: "difftastic"},
		{name: "without difftastic", env: nil, wantEngine: "line"},
	}
	tests[1].env = []string{gitOnlyPath(t)}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, _ := openDiffReview(t, tt.env...)

			got := c.call(fileDiff(2, "r1", "api/users.go"))

			require.Nil(t, got.Error, "%+v", got.Error)
			var d fileDiffResult
			require.NoError(t, json.Unmarshal(got.Result, &d))
			assert.Equal(t, tt.wantEngine, d.Engine)
			assert.Equal(t, splitLines(usersBase), d.OldLines, "the base side is the merge base, not main as it is now")
			assert.Equal(t, splitLines(usersFeature), d.NewLines)
			assertEveryLineOnce(t, d)
			require.NotEmpty(t, d.NewChanges)
			for _, change := range d.NewChanges {
				for _, s := range change.Spans {
					assert.True(t, s[0] >= 0 && s[0] < s[1] && s[1] <= len(d.NewLines[change.Line-1]), "span %v on line %d", s, change.Line)
				}
			}
		})
	}
}

// A file's diff is worked out once per review: asking again answers the
// same without running difftastic again.
func TestReviewFileDiff_RunsDifftasticOncePerFile(t *testing.T) {
	t.Parallel()
	difft, err := exec.LookPath("difft")
	if err != nil {
		t.Skip("needs difftastic's difft on PATH")
	}
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	log := filepath.Join(t.TempDir(), "runs")
	require.NoError(t, os.Symlink(git, filepath.Join(dir, "git")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "difft"),
		[]byte("#!/bin/sh\necho run >> "+log+"\nexec "+difft+" \"$@\"\n"), 0o700))
	c, _ := openDiffReview(t, "PATH="+dir)

	first := c.call(fileDiff(2, "r1", "api/users.go"))
	second := c.call(fileDiff(3, "r1", "api/users.go"))

	require.Nil(t, first.Error, "%+v", first.Error)
	require.Nil(t, second.Error, "%+v", second.Error)
	assert.JSONEq(t, string(first.Result), string(second.Result))
	assert.Contains(t, string(first.Result), `"engine":"difftastic"`)
	runs, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.Equal(t, "run\n", string(runs), "difftastic ran once")
}

func TestReviewFileDiff_AddedAndDeletedFiles(t *testing.T) {
	t.Parallel()
	c, _ := openDiffReview(t)

	added := c.call(fileDiff(2, "r1", "api/new.go"))
	deleted := c.call(fileDiff(3, "r1", "README.md"))

	require.Nil(t, added.Error, "%+v", added.Error)
	assert.JSONEq(t, `{
		"engine": "line",
		"oldLines": [],
		"newLines": ["package api", "", "func New() {}"],
		"rows": [[null, 1], [null, 2], [null, 3]],
		"oldChanges": [],
		"newChanges": [{"line": 1, "spans": [[0, 11]]}, {"line": 2, "spans": []}, {"line": 3, "spans": [[0, 13]]}]
	}`, string(added.Result))
	require.Nil(t, deleted.Error, "%+v", deleted.Error)
	assert.JSONEq(t, `{
		"engine": "line",
		"oldLines": ["hello"],
		"newLines": [],
		"rows": [[1, null]],
		"oldChanges": [{"line": 1, "spans": [[0, 5]]}],
		"newChanges": []
	}`, string(deleted.Result))
}

func TestReviewFileDiff_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		request  string
		wantCode int
	}{
		{name: "unknown review", request: fileDiff(2, "r9", "api/users.go"), wantCode: 1004},
		{name: "a file the review doesn't change", request: fileDiff(2, "r1", "api/nope.go"), wantCode: 1007},
		{name: "an ignored file", request: fileDiff(2, "r1", "vendor/lib/lib.go"), wantCode: 1007},
		{name: "a binary file", request: fileDiff(2, "r1", "logo.png"), wantCode: 1008},
		{name: "missing path", request: `{"jsonrpc":"2.0","id":2,"method":"review/fileDiff","params":{"review":"r1"}}`, wantCode: -32602},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, _ := openDiffReview(t)

			got := c.call(tt.request)

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code, got.Error.Message)
		})
	}
}

func TestReviewFileDiff_FileTooLarge(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x\n", 9<<20)
	r := newRepo(t)
	r.write(map[string]string{"grown.txt": "x\n", "shrunk.txt": big})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"grown.txt": big, "shrunk.txt": "x\n"})
	r.commit("feature")
	c := startClient(t)
	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, got.Error, "%+v", got.Error)

	for i, path := range []string{"grown.txt", "shrunk.txt"} {
		t.Run(path, func(t *testing.T) {
			got := c.call(fileDiff(i+2, "r1", path))

			require.NotNil(t, got.Error)
			assert.Equal(t, 1010, got.Error.Code, got.Error.Message)
			assert.Contains(t, got.Error.Message, path)
		})
	}
}
