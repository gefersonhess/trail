//go:build integration

package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/server"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
	}
	run("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(dir+"/a.go", []byte("package a\n\nfunc A() {}\n"), 0o644))
	run("add", "-A")
	run("commit", "-q", "-m", "base")
	run("checkout", "-q", "-b", "feature")
	require.NoError(t, os.WriteFile(dir+"/a.go", []byte("package a\n\nfunc A() { _ = 1 }\n"), 0o644))
	run("commit", "-q", "-am", "change")
	return dir
}

type reply struct {
	Method string          `json:"method"`
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func TestReviews_AreLimitedPerSessionEvenWhenOpenedConcurrently(t *testing.T) {
	t.Parallel()
	dir := gitRepo(t)
	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(context.Background(), inReader, outWriter, server.Config{Version: "test", MaxReviews: 3})
	}()
	answers := bufio.NewReader(outReader)
	send := func(line string) {
		_, err := io.WriteString(inWriter, line+"\n")
		require.NoError(t, err)
	}
	next := func() reply {
		for {
			line, err := answers.ReadBytes('\n')
			require.NoError(t, err)
			var r reply
			require.NoError(t, json.Unmarshal(line, &r))
			if r.Method == "" {
				return r
			}
		}
	}
	open := func(id int) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"review/open","params":{"repo":{"path":%q},"base":"main","head":"feature"}}`, id, dir)
	}

	send(initialize)
	require.Nil(t, next().Error)
	for id := 10; id < 16; id++ {
		send(open(id))
	}
	var opened []string
	refused := 0
	for range 6 {
		r := next()
		if r.Error != nil {
			assert.Equal(t, 1006, r.Error.Code)
			refused++
			continue
		}
		var result struct {
			Review string `json:"review"`
		}
		require.NoError(t, json.Unmarshal(r.Result, &result))
		opened = append(opened, result.Review)
	}
	assert.Len(t, opened, 3)
	assert.Equal(t, 3, refused)

	send(fmt.Sprintf(`{"jsonrpc":"2.0","id":20,"method":"review/close","params":{"review":%q}}`, opened[0]))
	require.Nil(t, next().Error)
	send(open(21))
	reopened := next()
	require.Nil(t, reopened.Error)
	var result struct {
		Review string `json:"review"`
	}
	require.NoError(t, json.Unmarshal(reopened.Result, &result))
	assert.Equal(t, "r4", result.Review, "ids are never reused")

	drained := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, answers)
		drained <- err
	}()

	require.NoError(t, inWriter.Close())
	require.NoError(t, <-done)
	require.NoError(t, outWriter.Close())
	require.NoError(t, <-drained)
}

func TestReviewPaths_EachOpenGetsItsAnswerThenItsPaths(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
	}
	run("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(dir+"/README.md", []byte("one\n"), 0o644))
	run("add", "-A")
	run("commit", "-q", "-m", "base")
	run("checkout", "-q", "-b", "feature")
	require.NoError(t, os.WriteFile(dir+"/README.md", []byte("two\n"), 0o644))
	run("commit", "-q", "-am", "docs only, so the walk has nothing to do and answers at once")

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(context.Background(), inReader, outWriter, server.Config{Version: "test"})
	}()
	lines := bufio.NewReader(outReader)
	send := func(line string) {
		_, err := io.WriteString(inWriter, line+"\n")
		require.NoError(t, err)
	}
	next := func() reply {
		line, err := lines.ReadBytes('\n')
		require.NoError(t, err)
		var r reply
		require.NoError(t, json.Unmarshal(line, &r))
		return r
	}
	send(initialize)
	require.Nil(t, next().Error)

	for i := range 100 {
		send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"review/open","params":{"repo":{"path":%q},"base":"main","head":"feature"}}`, 100+i, dir))
		first := next()
		require.Empty(t, first.Method, "open %d: a notification came before the answer", i)
		require.Equal(t, "review/paths", next().Method)
		var result struct {
			Review string `json:"review"`
		}
		require.NoError(t, json.Unmarshal(first.Result, &result))
		send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"review/close","params":{"review":%q}}`, 300+i, result.Review))
		require.Nil(t, next().Error)
	}

	require.NoError(t, inWriter.Close())
	require.NoError(t, <-done)
}
