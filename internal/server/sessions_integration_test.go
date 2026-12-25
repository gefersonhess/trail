//go:build integration

package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/server"
)

// conversation is a client of one session of a shared server.
type conversation struct {
	in      *io.PipeWriter
	out     *io.PipeWriter
	answers *bufio.Reader
	done    chan error
	asked   int
}

func talk(ctx context.Context, t *testing.T, s *server.Server, client server.Client) *conversation {
	t.Helper()
	inReader, in := io.Pipe()
	outReader, out := io.Pipe()
	c := &conversation{in: in, out: out, answers: bufio.NewReader(outReader), done: make(chan error, 1)}
	go func() { c.done <- s.Session(ctx, inReader, out, client) }()
	c.send(t, initialize)
	return c
}

func (c *conversation) send(t *testing.T, line string) {
	t.Helper()
	_, err := io.WriteString(c.in, line+"\n")
	require.NoError(t, err)
}

// ask sends one request and returns its answer's error code, or 0.
func (c *conversation) ask(t *testing.T, method, params string) int {
	t.Helper()
	c.asked++
	id := 100 + c.asked
	c.send(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params))
	for {
		line, err := c.answers.ReadBytes('\n')
		require.NoError(t, err)
		var r reply
		require.NoError(t, json.Unmarshal(line, &r))
		switch {
		case r.ID != id:
			continue
		case r.Error != nil:
			return r.Error.Code
		}
		return 0
	}
}

func (c *conversation) open(t *testing.T, dir string) {
	t.Helper()
	c.send(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"review/open","params":{"repo":{"path":%q},"base":"main","head":"feature"}}`, dir))
}

// paths waits for the walk's one batch and says how many paths it has.
func (c *conversation) paths(t *testing.T) int {
	t.Helper()
	for {
		line, err := c.answers.ReadBytes('\n')
		require.NoError(t, err)
		var r struct {
			reply
			Params struct {
				Paths []json.RawMessage `json:"paths"`
			} `json:"params"`
		}
		require.NoError(t, json.Unmarshal(line, &r))
		require.Nil(t, r.Error, "%s", line)
		require.NotEqual(t, "review/failed", r.Method, "%s", line)
		if r.Method == "review/paths" {
			return len(r.Params.Paths)
		}
	}
}

func (c *conversation) end(t *testing.T) {
	t.Helper()
	drained := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, c.answers)
		drained <- err
	}()
	require.NoError(t, c.in.Close())
	require.NoError(t, <-c.done)
	require.NoError(t, c.out.Close())
	require.NoError(t, <-drained)
}

func TestSessions_ShareLanguageServersAndPaths(t *testing.T) {
	t.Parallel()
	dir := goModule(t)
	var logs syncBuffer
	ctx := logging.With(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
	s := server.New(ctx, server.Config{Version: "test"})
	defer s.Close(ctx)

	ana := talk(ctx, t, s, server.Client{})
	ana.open(t, dir)
	assert.Equal(t, 1, ana.paths(t))
	ana.end(t)

	bruno := talk(ctx, t, s, server.Client{})
	bruno.open(t, dir)
	assert.Equal(t, 1, bruno.paths(t))
	assert.Contains(t, logs.String(), "walk.cached", "the paths Ana's review found")

	push(t, dir)
	bruno.open(t, dir)
	assert.Equal(t, 1, bruno.paths(t))
	assert.Contains(t, logs.String(), "lsp.workspace_moved", "the language server Ana's review started")
	bruno.end(t)
}

func TestSessions_ReviewsAreTheirOwn(t *testing.T) {
	t.Parallel()
	dir := goModule(t)
	ctx := context.Background()
	s := server.New(ctx, server.Config{Version: "test"})
	defer s.Close(ctx)
	ana, bruno := talk(ctx, t, s, server.Client{}), talk(ctx, t, s, server.Client{})
	ana.open(t, dir)
	require.Equal(t, 1, ana.paths(t))

	assert.Equal(t, 1004, bruno.ask(t, "review/commits", `{"review":"r1"}`), "Ana's review isn't found from Bruno's session")
	ana.end(t)
	bruno.end(t)
}
