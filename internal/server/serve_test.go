package server_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail-server/internal/server"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1.0","client":{"name":"t","version":"0"}}}`

func TestServe_AnswersEveryRequestAndReturnsAtEndOfInput(t *testing.T) {
	t.Parallel()
	in := strings.NewReader(initialize + "\n" + `{"jsonrpc":"2.0","id":2,"method":"shutdown"}` + "\n")
	var out bytes.Buffer

	err := server.Serve(context.Background(), in, &out, server.Config{Version: "test"})

	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	assert.Contains(t, lines[0], `"id":1,"result"`)
	assert.Equal(t, `{"jsonrpc":"2.0","id":2,"result":null}`, lines[1])
}

func TestServe_StopsWhenTheContextIsCancelled(t *testing.T) {
	t.Parallel()
	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, inReader, outWriter, server.Config{Version: "test"}) }()

	_, err := io.WriteString(inWriter, initialize+"\n")
	require.NoError(t, err)
	answer, err := bufio.NewReader(outReader).ReadString('\n')
	require.NoError(t, err)
	assert.Contains(t, answer, `"id":1,"result"`)
	cancel()

	require.ErrorIs(t, <-done, context.Canceled)
	require.NoError(t, inWriter.Close())
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) {
	return 0, errors.New("client went away")
}

func TestServe_ReturnsTheWriteErrorAndDoesNotHang(t *testing.T) {
	t.Parallel()
	var in strings.Builder
	in.WriteString(initialize + "\n")
	for range 100 {
		in.WriteString(`{"jsonrpc":"2.0","id":2,"method":"shutdown"}` + "\n")
	}

	err := server.Serve(context.Background(), strings.NewReader(in.String()), brokenWriter{}, server.Config{Version: "test"})

	require.ErrorContains(t, err, "client went away")
}
