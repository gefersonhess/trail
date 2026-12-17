package tui_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"

	"github.com/gefersonhess/trail/internal/tui"
)

// typeServer answers for a review like strat/kms-lite#2009's: the Server
// struct gained a field, so every method that mentions it reaches it through
// a use, and setupBackup, the one function that changed, sits among them.
func typeServer(t testing.TB, in io.Reader, out io.WriteCloser) {
	t.Helper()
	defer func() { assert.NoError(t, out.Close()) }()
	node := func(id, short, kind, status string, line int) string {
		return fmt.Sprintf(`{"id":%q,"short":%q,"package":"app","kind":%q,"status":%q,"path":"app/server.go","lines":[%d,%d],"hunks":[],"test":false}`,
			id, short, kind, status, line, line+3)
	}
	changed := []string{
		node("go:app.Server", "Server", "type", "changed", 10),
		node("go:app.Server.setupBackup", "Server.setupBackup", "method", "changed", 40),
	}
	context := []string{
		node("go:app.main", "main", "function", "context", 1),
		node("go:app.New", "New", "function", "context", 20),
		node("go:app.Server.setupPostgres", "Server.setupPostgres", "method", "context", 30),
		node("go:app.Server.vaultConfig", "Server.vaultConfig", "method", "context", 50),
	}
	row := func(id string, depth int) string {
		return fmt.Sprintf(`{"node":%q,"depth":%d,"join":false}`, id, depth)
	}
	rows := strings.Join([]string{
		row("go:app.main", 0),
		row("go:app.New", 1),
		row("go:app.Server", 2),
		row("go:app.Server.setupPostgres", 2),
		row("go:app.Server", 3),
		row("go:app.Server.vaultConfig", 3),
		row("go:app.Server", 4),
		row("go:app.Server.setupBackup", 2),
		row("go:app.Server", 3),
	}, ",")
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
		case "review/commits":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"commits":[{"id":"h","short":"h","author":"ana","subject":"add the backup"}]}}`, req.ID))
		case "review/open":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"review":"r1","commits":{"base":"b","head":"h","mergeBase":"m"},`+
				`"files":[{"path":"app/server.go","status":"modified","binary":false,"hunks":[],"language":"go","test":false}],`+
				`"hunks":[],"nodes":[%s],"ignored":[]}}`, req.ID, strings.Join(changed, ",")))
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","method":"review/paths","params":{"review":"r1","final":true,"nodes":[%s],`+
				`"paths":[{"id":"p1","entries":["go:app.main"],"changes":["go:app.Server","go:app.Server.setupBackup"],"rows":[%s],`+
				`"edges":[],"truncated":false,"tests":[],"untested":[]}]}}`, strings.Join(context, ","), rows))
		case "review/projections":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"kinds":[`+
				`{"kind":"api","entries":[{"change":"added","subject":"Server.Backup","detail":"func (s *Server) Backup() error","path":"app/server.go","line":40}]},`+
				`{"kind":"dependencies","entries":[{"change":"added","subject":"golang.org/x/time","detail":"v0.5.0","path":"go.mod"}]}]}}`, req.ID))
		default:
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{}}`, req.ID))
		}
	}
}

// The graph leaves a changed type out of the tree, and with it the methods
// that only mention it: setupBackup is on the path, setupPostgres and
// vaultConfig aren't, and Server is named once, as a changed type.
func TestGraph_TypesAreNotRows(t *testing.T) {
	t.Parallel()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		typeServer(t, toServer, fromServer)
	}()
	app := tui.New(context.Background(), toApp, fromApp, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: "/src/app", Base: "main", Head: "feature"},
	})
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	tm := teatest.NewTestModel(t, app, teatest.WithInitialTermSize(120, 40))
	waitForText(t, tm, "1 path through the change")
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "changed types: Server")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "Server.setupBackup", "the changed method stays")
	assert.Contains(t, view, "◇ New", "the way in to it stays")
	assert.NotContains(t, view, "setupPostgres", "a method that only mentions the type isn't on the path")
	assert.NotContains(t, view, "vaultConfig")
	assert.NotContains(t, view, "○ Server\n", "the type isn't a row")
	assert.Equal(t, 1, strings.Count(view, "changed types: Server"))
}

// Inside the path, the steps are the graph's rows: ]s goes from New to
// setupBackup, never to setupPostgres, which only mentions the type.
func TestGraph_StepsSkipTypeUses(t *testing.T) {
	t.Parallel()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		typeServer(t, toServer, fromServer)
	}()
	app := tui.New(context.Background(), toApp, fromApp, tui.Options{
		Theme: themeNamed(t, "solarized-dark"), Version: "test",
		Review: &tui.Review{Repo: "/src/app", Base: "main", Head: "feature"},
	})
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	tm := teatest.NewTestModel(t, app, teatest.WithInitialTermSize(120, 40))
	waitForText(t, tm, "1 path through the change")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "step 3/3")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "main › New › Server.setupBackup", "the path opens on the change, under its callers")
	assert.NotContains(t, view, "setupPostgres")
}
