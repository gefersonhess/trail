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
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

// A pull request's build runs for the repositories the config lists, whether
// the reviewer opens it or measures it, except where run_build is off.
func TestInbox_RunBuildFollowsTheConfig(t *testing.T) {
	t.Parallel()
	on, off := true, false
	tests := []struct {
		name  string
		repos []config.Repo
		key   tea.KeyMsg
		want  bool
	}{
		{name: "opened, turned on", repos: []config.Repo{{Name: "O/Shop", RunBuild: &on}}, key: enter, want: true},
		{name: "opened, turned off", repos: []config.Repo{{Name: "o/shop", RunBuild: &off}}, key: enter},
		{name: "opened, not said", repos: []config.Repo{{Name: "o/shop"}}, key: enter, want: true},
		{name: "opened, not listed", repos: []config.Repo{{Name: "o/other", RunBuild: &on}}, key: enter},
		{name: "measured, turned on", repos: []config.Repo{{Name: "o/shop", RunBuild: &on}}, key: runes("s"), want: true},
		{name: "measured, turned off", repos: []config.Repo{{Name: "o/shop", RunBuild: &off}}, key: runes("s")},
		{name: "measured, not said", repos: []config.Repo{{Name: "o/shop"}}, key: runes("s"), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			require.NoError(t, db.PutPulls(context.Background(), "ghe.test", "o/shop", []store.Pull{
				{Number: 7, Title: "Fix totals", Section: store.SectionWaiting, UpdatedAt: time.Now(), BaseSHA: "b", HeadSHA: "h"},
			}))
			clone := t.TempDir()
			toServer, fromApp := io.Pipe()
			toApp, fromServer := io.Pipe()
			opened := make(chan json.RawMessage, 1)
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				recordOpen(t, toServer, fromServer, opened)
			}()
			app := tui.New(context.Background(), toApp, fromApp, tui.Options{
				Theme: themeNamed(t, "solarized-dark"), Version: "test", Store: db,
				Config:    config.Config{Hosts: []config.Host{{Name: "ghe.test", Repos: tt.repos}}},
				ClonePath: func(string, string) string { return clone },
			})
			t.Cleanup(func() {
				assert.NoError(t, app.Close())
				wg.Wait()
			})
			tm := teatest.NewTestModel(t, app, teatest.WithInitialTermSize(120, 40))
			waitForText(t, tm, "Fix totals")

			tm.Send(tt.key)

			var params struct {
				RunBuild bool `json:"runBuild"`
			}
			select {
			case raw := <-opened:
				require.NoError(t, json.Unmarshal(raw, &params))
			case <-time.After(10 * time.Second):
				require.Fail(t, "the review wasn't opened")
			}
			assert.Equal(t, tt.want, params.RunBuild)
			quit(t, tm)
		})
	}
}

// recordOpen answers every request, and passes on what the first review/open
// asked for.
func recordOpen(t *testing.T, in io.Reader, out io.WriteCloser, opened chan<- json.RawMessage) {
	t.Helper()
	defer func() { assert.NoError(t, out.Close()) }()
	lines := bufio.NewScanner(in)
	for lines.Scan() {
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if !assert.NoError(t, json.Unmarshal(lines.Bytes(), &req)) {
			return
		}
		switch req.Method {
		case "initialize":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"1.0","server":{"name":"fake","version":"0"},"languages":[]}}`, req.ID))
		case "review/open":
			select {
			case opened <- req.Params:
			default:
			}
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"review":"r1","commits":{"base":"b","head":"h","mergeBase":"m"},"files":[],"hunks":[],"nodes":[],"ignored":[]}}`, req.ID))
		default:
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{}}`, req.ID))
		}
	}
}
