//go:build integration

package lsp_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/lsp"
)

// confused is the argument that makes the test binary a language server that
// leaves out every caller and reference when a question reaches it before it
// has answered the last one, as jdtls sometimes does.
const confused = "confused-language-server"

// overlapWindow is how long the confused server holds an answer to see whether
// another question comes.
const overlapWindow = 50 * time.Millisecond

func serveConfused() {
	here, err := os.Getwd()
	if err != nil {
		return
	}
	requests := make(chan fakeRequest)
	go func() {
		defer close(requests)
		in := bufio.NewReader(os.Stdin)
		for {
			req, ok := readRequest(in)
			if !ok {
				return
			}
			requests <- req
		}
	}()
	for req := range requests {
		together := []fakeRequest{req}
		for window := time.After(overlapWindow); window != nil; {
			select {
			case next, ok := <-requests:
				if !ok {
					return
				}
				together = append(together, next)
			case <-window:
				window = nil
			}
		}
		for _, r := range together {
			answerRequest(r, confusedAnswer(r.Method, here, len(together) > 1))
		}
	}
}

func confusedAnswer(method, dir string, overlapped bool) string {
	switch method {
	case "initialize":
		return `{"capabilities":{"positionEncoding":"utf-8","callHierarchyProvider":true}}`
	case "textDocument/prepareCallHierarchy":
		return `[{"name":"found"}]`
	case "callHierarchy/incomingCalls":
		if !overlapped {
			return fmt.Sprintf(`[{"from":{"name":"caller","uri":"file://%s/a.x"},"fromRanges":[{}]}]`, dir)
		}
	case "textDocument/references":
		if !overlapped {
			return fmt.Sprintf(`[{"uri":"file://%s/a.x"}]`, dir)
		}
	default:
		return "null"
	}
	return "[]"
}

// jdtls sometimes leaves callers out, without an error, when questions
// overlap. Believing it would show a function as an entry point.
func TestClient_AsksOneQuestionAtATime(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.x"), []byte("one\n"), 0o644))
	client, err := lsp.Start(context.Background(), core.ServerSpec{Command: os.Args[0], Args: []string{confused}}, dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close(context.Background())) })

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			callers, err := client.IncomingCalls(context.Background(), "a.x", lsp.Position{Line: 1})
			assert.NoError(t, err)
			assert.Len(t, callers, 1)
		}()
		go func() {
			defer wg.Done()
			refs, err := client.References(context.Background(), "a.x", lsp.Position{Line: 1})
			assert.NoError(t, err)
			assert.Len(t, refs, 1)
		}()
	}
	wg.Wait()
}
