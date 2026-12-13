//go:build integration

package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/server"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

// push commits another change to feature.
func push(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\nfunc A() int { return B() }\n\nfunc B() int { return 3 }\n"), 0o600))
	git(t, dir, "commit", "-q", "-am", "again")
}

func goModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) { git(t, dir, args...) }
	write := func(text string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(text), 0o600))
	}
	run("init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/a\n\ngo 1.22\n"), 0o600))
	write("package a\n\nfunc A() int { return B() }\n\nfunc B() int { return 1 }\n")
	run("add", "-A")
	run("commit", "-q", "-m", "base")
	run("checkout", "-q", "-b", "feature")
	write("package a\n\nfunc A() int { return B() }\n\nfunc B() int { return 2 }\n")
	run("commit", "-q", "-am", "change")
	return dir
}

// Past the limit, the least recently used language server stops.
func TestLanguageServers_LeastRecentlyUsedStopsPastTheLimit(t *testing.T) {
	t.Parallel()
	first, second, third := goModule(t), goModule(t), goModule(t)
	var logs syncBuffer
	ctx := logging.With(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(ctx, inReader, outWriter, server.Config{Version: "test", MaxLanguageServers: 2})
	}()
	answers := bufio.NewReader(outReader)
	send := func(line string) {
		_, err := io.WriteString(inWriter, line+"\n")
		require.NoError(t, err)
	}
	walked := func() {
		for {
			line, err := answers.ReadBytes('\n')
			require.NoError(t, err)
			var r reply
			require.NoError(t, json.Unmarshal(line, &r))
			require.Nil(t, r.Error)
			if r.Method == "review/paths" {
				return
			}
			require.NotEqual(t, "review/failed", r.Method, "%s", line)
		}
	}
	open := func(id int, dir string) {
		send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"review/open","params":{"repo":{"path":%q},"base":"main","head":"feature"}}`, id, dir))
		walked()
	}
	send(initialize)
	open(10, first)
	open(11, second)
	push(t, first)
	open(12, first)
	open(13, third)

	evicted := ""
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "lsp.evicted") {
			evicted += line + "\n"
		}
	}
	assert.Contains(t, evicted, second, "the second repository's server was the least recently used")
	assert.NotContains(t, evicted, first+" ", "the first was used again after the second, at a new head; the same head is answered from the walk cache")
	assert.Equal(t, 1, strings.Count(evicted, "lsp.evicted"))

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
