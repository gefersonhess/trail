//go:build integration

package main_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// client is a session kept open while it waits for each answer, as a real
// client does: closing stdin ends the session and cancels running requests.
type client struct {
	t      *testing.T
	stdin  io.WriteCloser
	stdout *bufio.Reader
	notes  []notification
}

// notification is a message the server sent without being asked.
type notification struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func startClient(t *testing.T, env ...string) *client {
	t.Helper()
	server := command(env...)
	stdin, err := server.StdinPipe()
	require.NoError(t, err)
	stdout, err := server.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, server.Start())
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = server.Wait()
	})
	c := &client{t: t, stdin: stdin, stdout: bufio.NewReader(stdout)}
	require.Nil(t, c.call(initialize(0, "1.0")).Error)
	return c
}

// call sends a request and returns its answer. Notifications that arrive
// first are kept for until.
func (c *client) call(line string) answer {
	c.t.Helper()
	_, err := io.WriteString(c.stdin, line+"\n")
	require.NoError(c.t, err)
	for {
		raw := c.read()
		if n, ok := asNotification(raw); ok {
			c.notes = append(c.notes, n)
			continue
		}
		return parse(c.t, raw)
	}
}

// until returns the notifications received up to and including the first
// with method, reading more as needed.
func (c *client) until(method string) []notification {
	c.t.Helper()
	for i, n := range c.notes {
		if n.Method == method {
			return c.notes[:i+1]
		}
	}
	for {
		n, ok := asNotification(c.read())
		require.True(c.t, ok, "an answer arrived while waiting for %s", method)
		c.notes = append(c.notes, n)
		if n.Method == method {
			return c.notes
		}
	}
}

func (c *client) read() []byte {
	c.t.Helper()
	line, err := c.stdout.ReadBytes('\n')
	require.NoError(c.t, err)
	return line
}

func asNotification(line []byte) (notification, bool) {
	var n notification
	if json.Unmarshal(line, &n) != nil || n.Method == "" {
		return notification{}, false
	}
	return n, true
}

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(r.t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func (r *repo) write(files map[string]string) {
	r.t.Helper()
	for name, content := range files {
		full := filepath.Join(r.dir, name)
		require.NoError(r.t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(r.t, os.WriteFile(full, []byte(content), 0o644))
	}
}

func (r *repo) commit(message string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", message)
	return r.git("rev-parse", "HEAD")
}

const usersBase = `package api

func CreateUser() error {
	return nil
}

func DeleteUser() {}

func Keep() {}
`

const usersFeature = `package api

func CreateUser() error {
	return validate()
}

func NewUser() {}

func Keep() {}
`

const usersMainLater = `package api

func CreateUser() error {
	return nil
}

func DeleteUser() {}

func Keep() { _ = 1 }
`

// forked builds main and a feature branch from it, then moves main on, so a
// review that diffed against main instead of the merge base would show Keep.
func forked(t *testing.T) (r *repo, fork, feature string) {
	t.Helper()
	r = newRepo(t)
	r.write(map[string]string{"api/users.go": usersBase, "README.md": "hello\n", "vendor/lib/lib.go": "package lib\n\nfunc L() {}\n"})
	fork = r.commit("fork point")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"api/users.go": usersFeature, "README.md": "hello, reviewer\n", "vendor/lib/lib.go": "package lib\n\nfunc L() { _ = 2 }\n"})
	feature = r.commit("feature")
	r.git("checkout", "-q", "main")
	r.write(map[string]string{"api/users.go": usersMainLater})
	r.commit("main moves on")
	return r, fork, feature
}

func open(id int, params map[string]any) string {
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "review/open", "params": params})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func closeReview(id int, review string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"review/close","params":{"review":%q}}`, id, review)
}

type openResult struct {
	Review  string            `json:"review"`
	Commits map[string]string `json:"commits"`
	Files   []struct {
		Path     string   `json:"path"`
		Status   string   `json:"status"`
		Language string   `json:"language"`
		Hunks    []string `json:"hunks"`
	} `json:"files"`
	Hunks []struct {
		ID   string `json:"id"`
		Path string `json:"path"`
	} `json:"hunks"`
	Nodes []struct {
		ID     string   `json:"id"`
		Short  string   `json:"short"`
		Status string   `json:"status"`
		Path   string   `json:"path"`
		Lines  [2]int   `json:"lines"`
		Hunks  []string `json:"hunks"`
	} `json:"nodes"`
	Ignored []string `json:"ignored"`
}

func TestReviewOpen_ReturnsTheChangeSinceTheMergeBase(t *testing.T) {
	t.Parallel()
	r, fork, feature := forked(t)

	got := startClient(t).call(open(2, map[string]any{
		"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "ignore": []string{"vendor/**"},
	}))

	require.Nil(t, got.Error, "%+v", got.Error)
	var result openResult
	require.NoError(t, json.Unmarshal(got.Result, &result))
	assert.Equal(t, "r1", result.Review)
	assert.Equal(t, fork, result.Commits["mergeBase"])
	assert.Equal(t, feature, result.Commits["head"])
	assert.Equal(t, []string{"vendor/lib/lib.go"}, result.Ignored)

	files := map[string]string{}
	hunkCount := 0
	for _, f := range result.Files {
		files[f.Path] = f.Status + " " + f.Language
		hunkCount += len(f.Hunks)
	}
	assert.Equal(t, map[string]string{"README.md": "modified ", "api/users.go": "modified go"}, files)
	assert.Len(t, result.Hunks, hunkCount)

	nodes := map[string]string{}
	fileHunks := map[string]bool{}
	for _, f := range result.Files {
		if f.Path == "api/users.go" {
			for _, h := range f.Hunks {
				fileHunks[h] = true
			}
		}
	}
	for _, n := range result.Nodes {
		nodes[n.ID] = n.Status
		require.NotEmpty(t, n.Hunks, "node %s has no hunks", n.ID)
		for _, h := range n.Hunks {
			assert.True(t, fileHunks[h], "node %s lists hunk %s, which isn't one of its file's", n.ID, h)
		}
	}
	assert.Equal(t, map[string]string{
		"go:api.CreateUser": "changed",
		"go:api.NewUser":    "added",
		"go:api.DeleteUser": "deleted",
	}, nodes)
}

// Generated files are left out like ignored ones: those .gitattributes at the
// head marks linguist-generated, and Go files that say they're generated, as
// a deleted one does at the merge base.
func TestReviewOpen_LeavesOutGeneratedFiles(t *testing.T) {
	t.Parallel()
	const sqlc = "// Code generated by sqlc. DO NOT EDIT.\n\npackage dbgen\n\nfunc Q() {}\n"
	r := newRepo(t)
	r.write(map[string]string{"api/old.go": "// Code generated by stringer; DO NOT EDIT.\n\npackage api\n\nfunc Old() {}\n", "api/users.go": usersBase})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.git("rm", "-q", "api/old.go")
	r.write(map[string]string{
		".gitattributes":     "db/gen/** linguist-generated=true\n",
		"db/gen/tag.sql.go":  "package gen\n\nfunc Tag() {}\n",
		"db/queries/tag.sql": "-- name: Tag :one\nSELECT 1;\n",
		"api/q.sql.go":       sqlc,
		"api/users.go":       usersFeature,
	})
	r.commit("feature")
	c := startClient(t)

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))

	require.Nil(t, got.Error, "%+v", got.Error)
	var result openResult
	require.NoError(t, json.Unmarshal(got.Result, &result))
	var files []string
	for _, f := range result.Files {
		files = append(files, f.Path)
	}
	assert.ElementsMatch(t, []string{".gitattributes", "api/users.go", "db/queries/tag.sql"}, files)
	assert.ElementsMatch(t, []string{"api/old.go", "api/q.sql.go", "db/gen/tag.sql.go"}, result.Ignored)
	for _, n := range result.Nodes {
		assert.Equal(t, "api/users.go", n.Path, "node %s", n.ID)
	}
	diff := c.call(fileDiff(2, result.Review, "db/gen/tag.sql.go"))
	require.NotNil(t, diff.Error)
	assert.Equal(t, 1007, diff.Error.Code)
}

func TestReviewOpen_Errors(t *testing.T) {
	t.Parallel()
	r, _, _ := forked(t)
	r.git("checkout", "-q", "--orphan", "unrelated")
	r.commit("no shared history")
	path := map[string]string{"path": r.dir}

	tests := []struct {
		name     string
		params   map[string]any
		wantCode int
	}{
		{name: "not a repository", params: map[string]any{"repo": map[string]string{"path": t.TempDir()}, "base": "main", "head": "feature"}, wantCode: 1001},
		{name: "a repo kind this server can't handle", params: map[string]any{"repo": map[string]string{"url": "https://example.com/r.git"}, "base": "main", "head": "feature"}, wantCode: 1002},
		{name: "unknown base", params: map[string]any{"repo": path, "base": "nope", "head": "feature"}, wantCode: 1003},
		{name: "unknown head", params: map[string]any{"repo": path, "base": "main", "head": "nope"}, wantCode: 1003},
		{name: "no shared history", params: map[string]any{"repo": path, "base": "main", "head": "unrelated"}, wantCode: 1003},
		{name: "missing head", params: map[string]any{"repo": path, "base": "main"}, wantCode: -32602},
		{name: "unknown language", params: map[string]any{"repo": path, "base": "main", "head": "feature", "languages": []string{"cobol"}}, wantCode: -32602},
		{name: "bad ignore pattern", params: map[string]any{"repo": path, "base": "main", "head": "feature", "ignore": []string{"[x"}}, wantCode: -32602},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := startClient(t).call(open(2, tt.params))

			require.NotNil(t, got.Error)
			assert.Equal(t, tt.wantCode, got.Error.Code, got.Error.Message)
		})
	}
}

func TestReviewClose(t *testing.T) {
	t.Parallel()
	r, _, _ := forked(t)
	params := map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}

	c := startClient(t)
	require.Nil(t, c.call(open(2, params)).Error)

	closed := c.call(closeReview(3, "r1"))
	again := c.call(closeReview(4, "r1"))
	unknown := c.call(closeReview(5, "r9"))

	assert.Nil(t, closed.Error)
	assert.JSONEq(t, "null", string(closed.Result))
	for _, got := range []answer{again, unknown} {
		require.NotNil(t, got.Error)
		assert.Equal(t, 1004, got.Error.Code)
	}
}
