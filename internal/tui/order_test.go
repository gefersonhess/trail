package tui_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// A server may send a review's first notifications before the app has read
// the answer that names the review. They must still count.
func TestApp_NotificationsBeforeTheOpenAnswer(t *testing.T) {
	t.Parallel()
	tm := runScripted(t, `"paths":[{"id":"p1"},{"id":"p2"}]`, tui.Options{Review: &tui.Review{Repo: "/src/api", Base: "main", Head: "feature"}})

	waitForText(t, tm, "2 paths through the change")
	quit(t, tm)
}

const javaFailed = `"paths":[{"id":"p1"}],"failed":[{"language":"java","reason":"language server didn't start: no jdtls"}]`

func TestReview_KeepsSayingWhichLanguageFailed(t *testing.T) {
	t.Parallel()
	tm := runScripted(t, javaFailed, tui.Options{Review: &tui.Review{Repo: "/src/api", Base: "main", Head: "feature"}})
	waitForAll(t, tm, "couldn't find the java paths", "language server didn't start: no jdtls")

	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	view := ansi.Strip(quit(t, tm))

	assert.NotContains(t, view, "couldn't find the java paths")
	assert.Contains(t, view, "paths (1)")
	assert.Contains(t, view, "no java paths:", "the list still says what is missing from it")
}

// A size without one language's paths would look like the whole change's.
func TestInbox_DoesntMeasureWithoutALanguage(t *testing.T) {
	t.Parallel()
	clone := t.TempDir()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.PutPulls(context.Background(), "h", "o/shop", []store.Pull{
		{Number: 7, Title: "Tax", BaseRef: "main", HeadSHA: "abc", Section: store.SectionRequested, Badge: "new"},
	}))
	tm := runScripted(t, javaFailed, tui.Options{Store: db, ClonePath: func(string, string) string { return clone }})
	waitForText(t, tm, "review requested")
	tm.Send(runes("2"))
	waitForText(t, tm, "Tax")

	tm.Send(runes("s"))
	waitForAll(t, tm, "couldn't measure #7", "no java paths: language server didn't start: no jdtls")
	quit(t, tm)

	p, err := db.Pull(context.Background(), "h", "o/shop", 7)
	require.NoError(t, err)
	assert.Nil(t, p.Size)
}

// runScripted starts the app against scripted, at 120 by 40.
func runScripted(t *testing.T, paths string, opts tui.Options) *teatest.TestModel {
	t.Helper()
	opts.Theme, opts.Version = themeNamed(t, "solarized-dark"), "test"
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scripted(t, toServer, fromServer, paths)
	}()
	app := tui.New(context.Background(), toApp, fromApp, opts)
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	return teatest.NewTestModel(t, app, teatest.WithInitialTermSize(120, 40))
}

// scripted answers initialize, then sends review/paths for r1 with paths
// before answering review/open with r1, and closes its output when its input
// ends.
func scripted(t *testing.T, in io.Reader, out io.WriteCloser, paths string) {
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
			reply(t, out, `{"jsonrpc":"2.0","method":"review/paths","params":{"review":"r1","final":true,"nodes":[],`+paths+`}}`)
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"review":"r1","commits":{"base":"b","head":"h","mergeBase":"m"},"files":[],"hunks":[],"nodes":[],"ignored":[]}}`, req.ID))
		}
	}
}

func reply(t testing.TB, w io.Writer, line string) {
	t.Helper()
	_, err := io.WriteString(w, line+"\n")
	require.NoError(t, err)
}
