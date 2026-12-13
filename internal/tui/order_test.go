package tui_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"testing"

	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/tui"
)

// A server may send a review's first notifications before the app has read
// the answer that names the review. They must still count.
func TestApp_NotificationsBeforeTheOpenAnswer(t *testing.T) {
	t.Parallel()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scripted(t, toServer, fromServer)
	}()
	app := tui.New(context.Background(), toApp, fromApp, tui.Options{
		Theme:   themeNamed(t, "solarized-dark"),
		Version: "test",
		Review:  &tui.Review{Repo: "/src/api", Base: "main", Head: "feature"},
	})
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	tm := teatest.NewTestModel(t, app, teatest.WithInitialTermSize(120, 40))

	waitForText(t, tm, "2 paths through the change")
	quit(t, tm)
}

// scripted answers initialize, then sends review/paths for r1 before
// answering review/open with r1, and closes its output when its input ends.
func scripted(t *testing.T, in io.Reader, out io.WriteCloser) {
	t.Helper()
	defer func() { assert.NoError(t, out.Close()) }()
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		var req struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
		}
		if !assert.NoError(t, json.Unmarshal(lines.Bytes(), &req)) {
			return
		}
		switch req.Method {
		case "initialize":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"1.0","server":{"name":"fake","version":"0"},"languages":[]}}`, req.ID))
		case "review/open":
			reply(t, out, `{"jsonrpc":"2.0","method":"review/paths","params":{"review":"r1","final":true,"nodes":[],"paths":[{"id":"p1"},{"id":"p2"}]}}`)
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"review":"r1","commits":{"base":"b","head":"h","mergeBase":"m"},"files":[],"hunks":[],"nodes":[],"ignored":[]}}`, req.ID))
		}
	}
}

func reply(t *testing.T, w io.Writer, line string) {
	t.Helper()
	_, err := io.WriteString(w, line+"\n")
	require.NoError(t, err)
}
