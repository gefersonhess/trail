package tui_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/tui"
)

// longFileLines is how long the benchmark's file is: as long as the
// longest files a review usually has, pathview.go among them.
const longFileLines = 2000

// longFileServer answers like trail-server for one review of one Go file
// of longFileLines lines with a change every 40 lines, and one path through
// the function in its middle.
func longFileServer(t testing.TB, in io.Reader, out io.WriteCloser) {
	t.Helper()
	defer func() { assert.NoError(t, out.Close()) }()
	var oldLines, newLines []string
	var rows []protocol.DiffRow
	var oldCh, newCh []protocol.LineChange
	for i := 1; i <= longFileLines; i++ {
		line := fmt.Sprintf("\tsum += item%d", i)
		oldLines, newLines = append(oldLines, line), append(newLines, line)
		rows = append(rows, protocol.DiffRow{Old: i, New: i})
		if i%40 == 0 {
			newLines[i-1] = line + " * 2"
			oldCh = append(oldCh, protocol.LineChange{Line: i, Spans: []protocol.ByteRange{{1, 4}}})
			newCh = append(newCh, protocol.LineChange{Line: i, Spans: []protocol.ByteRange{{len(line), len(line) + 4}}})
		}
	}
	diff, err := json.Marshal(protocol.FileDiffResult{Engine: protocol.EngineDifftastic, OldLines: oldLines, NewLines: newLines,
		Rows: rows, OldChanges: oldCh, NewChanges: newCh})
	require.NoError(t, err)
	node := `{"id":"go:big.F","short":"F","package":"big","kind":"function","status":"changed","path":"big.go","lines":[980,1020],"baseLines":[980,1020],"hunks":["h1"],"test":false}`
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
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"review":"r1","commits":{"base":"b","head":"h","mergeBase":"m"},`+
				`"files":[{"path":"big.go","status":"modified","binary":false,"hunks":["h1"],"language":"go","test":false}],`+
				`"hunks":[{"id":"h1","path":"big.go","old":{"start":1000,"count":1},"new":{"start":1000,"count":1}}],"nodes":[%s],"ignored":[]}}`, req.ID, node))
			reply(t, out, `{"jsonrpc":"2.0","method":"review/paths","params":{"review":"r1","final":true,"nodes":[],`+
				`"paths":[{"id":"p1","entries":["go:big.F"],"changes":["go:big.F"],"rows":[{"node":"go:big.F","depth":0,"join":false}],"edges":[],"truncated":false,"tests":[],"untested":[]}]}}`)
		case "review/fileDiff":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, diff))
		default:
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{}}`, req.ID))
		}
	}
}

// openLongFile opens the long file's only path in a real app against
// longFileServer and hands back the app once its diff is drawn.
func openLongFile(b testing.TB, review config.Review, keys ...tea.KeyMsg) tea.Model {
	b.Helper()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		longFileServer(b, toServer, fromServer)
	}()
	app := tui.New(context.Background(), toApp, fromApp, tui.Options{
		Theme: themeNamed(b, "solarized-dark"), Version: "test",
		Config: config.Config{Review: review},
		Review: &tui.Review{Repo: "/src/big", Base: "main", Head: "feature"},
	})
	b.Cleanup(func() {
		assert.NoError(b, app.Close())
		wg.Wait()
	})
	tm := teatest.NewTestModel(b, app, teatest.WithInitialTermSize(160, 50))
	waitForText(b, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(b, tm, "big.go · difftastic")
	for _, k := range keys {
		tm.Send(k)
	}
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	return tm.FinalModel(b, teatest.WithFinalTimeout(waitFor))
}

// A step's changed tokens are red and green, its changed lines tinted only
// when review.line_tint asks for it, and the code outside its function fades
// into the background, as in the Neovim plugin.
func TestPathView_DiffColours(t *testing.T) {
	t.Parallel()
	const (
		addLine = "48;2;15;58;46"   // solarized-dark add-soft
		delLine = "48;2;58;34;40"   // solarized-dark del-soft
		added   = "38;2;65;186;81"  // solarized-dark add-text
		faded   = "38;2;69;100;107" // solarized-dark dim-text
	)
	on := true
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		tests := []struct {
			name   string
			review config.Review
			tinted bool
		}{
			{name: "untinted by default", review: config.Review{Layout: layout}},
			{name: "tinted when asked", review: config.Review{Layout: layout, LineTint: &on}, tinted: true},
		}
		for _, tt := range tests {
			t.Run(string(layout)+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				// The cursor's own colour shows over the line it is on.
				view := openLongFile(t, tt.review, runes("k")).View()

				assert.Contains(t, view, added, "added tokens")
				assert.Contains(t, view, faded, "code outside the function")
				if tt.tinted {
					assert.Contains(t, view, delLine, "deleted lines")
					assert.Contains(t, view, addLine, "added lines")
				} else {
					assert.NotContains(t, view, delLine, "deleted lines")
					assert.NotContains(t, view, addLine, "added lines")
				}
			})
		}
	}
}

// Drawing a step of a long file stays well under a frame in both layouts:
// the side-by-side view once paired every line of the file each frame,
// 32ms here; now about 1.6ms. A wall-clock threshold in a test would
// flake under -race, which is how the tests run, so this stays a benchmark:
// go test -run XXX -bench PathView_LongFile ./internal/tui/
func BenchmarkPathView_LongFile(b *testing.B) {
	for _, layout := range []config.Layout{config.LayoutUnified, config.LayoutSideBySide} {
		b.Run(string(layout), func(b *testing.B) {
			app := openLongFile(b, config.Review{Layout: layout})
			view := app.View()
			require.Contains(b, view, "* 2", "the step's change is on screen")
			for b.Loop() {
				_ = app.View()
			}
		})
	}
}
