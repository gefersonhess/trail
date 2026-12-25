//go:build integration

package lsp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/lsp"
)

// forgetful is the argument that makes the test binary a language server that
// finds nothing the first time it's asked about a line, and never anything on
// line 1.
const forgetful = "forgetful-language-server"

func serveForgetful() {
	in := bufio.NewReader(os.Stdin)
	asked := map[int]bool{}
	for {
		req, ok := readRequest(in)
		if !ok {
			return
		}
		result := "null"
		switch req.Method {
		case "initialize":
			result = `{"capabilities":{"positionEncoding":"utf-8","callHierarchyProvider":true}}`
		case "textDocument/prepareCallHierarchy":
			line := req.Params.Position.Line
			if asked[line] && line > 0 {
				result = `[{"name":"found"}]`
			}
			asked[line] = true
		case "callHierarchy/incomingCalls":
			result = "[]"
		}
		answerRequest(req, result)
	}
}

type fakeRequest struct {
	ID     *int   `json:"id"`
	Method string `json:"method"`
	Params struct {
		Position struct {
			Line int `json:"line"`
		} `json:"position"`
	} `json:"params"`
}

// readRequest skips notifications, and is false once the client has gone.
func readRequest(in *bufio.Reader) (fakeRequest, bool) {
	for {
		length := 0
		for {
			header, err := in.ReadString('\n')
			if err != nil {
				return fakeRequest{}, false
			}
			header = strings.TrimSpace(header)
			if header == "" {
				break
			}
			_, _ = fmt.Sscanf(header, "Content-Length: %d", &length)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(in, body); err != nil {
			return fakeRequest{}, false
		}
		var req fakeRequest
		if json.Unmarshal(body, &req) == nil && req.ID != nil {
			return req, true
		}
	}
}

func answerRequest(req fakeRequest, result string) {
	answer := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, *req.ID, result)
	fmt.Printf("Content-Length: %d\r\n\r\n%s", len(answer), answer)
}

// jdtls has answered, once and on a busy machine, that it knows no function
// where there is one. Believing it would hide a change from the reviewer.
func TestIncomingCalls_AsksAgainBeforeSayingNoFunction(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.x"), []byte("one\ntwo\n"), 0o644))
	client, err := lsp.Start(context.Background(), core.ServerSpec{Command: os.Args[0], Args: []string{forgetful}, BuildFiles: []string{"build"}}, dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close(context.Background())) })

	_, err = client.IncomingCalls(context.Background(), "a.x", lsp.Position{Line: 2})
	require.NoError(t, err)

	_, err = client.IncomingCalls(context.Background(), "a.x", lsp.Position{Line: 1})
	assert.ErrorIs(t, err, lsp.ErrNoFunction, "nothing twice is nothing")
}
