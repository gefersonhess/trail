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
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/protocol"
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
// vaultConfig aren't, and Server is listed once, after the tree.
func TestGraph_TypesFollowTheTree(t *testing.T) {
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
	waitForText(t, tm, "changed types")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "Server.setupBackup", "the changed method stays")
	assert.Contains(t, view, "◇ New", "the way in to it stays")
	assert.NotContains(t, view, "setupPostgres", "a method that only mentions the type isn't on the path")
	assert.NotContains(t, view, "vaultConfig")
	assert.Equal(t, 1, strings.Count(view, "○ Server "), "the type is one row")
	assert.Less(t, strings.Index(view, "Server.setupBackup"), strings.Index(view, "changed types"), "after the tree")
}

// Inside the path, the steps are the graph's rows: ]s goes from New to
// setupBackup, never to setupPostgres, which only mentions the type, and
// the changed type is the last step.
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
	waitForText(t, tm, "change 1/2")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "main › New › Server.setupBackup", "the path opens on the change, under its callers")
	assert.NotContains(t, view, "setupPostgres")
}

type graphFixture struct {
	changed []protocol.Node
	context []protocol.Node
	hunks   []protocol.Hunk
	rows    []protocol.Row
	edges   []protocol.Edge
	changes []string
	entry   string
}

func serveGraphFixture(t testing.TB, f graphFixture, in io.Reader, out io.WriteCloser) {
	t.Helper()
	defer func() { assert.NoError(t, out.Close()) }()

	hunkIDs := make([]string, len(f.hunks))
	for i, h := range f.hunks {
		hunkIDs[i] = h.ID
	}
	var oldLines, newLines []string
	var diffRows []protocol.DiffRow
	var newCh []protocol.LineChange
	changedLines := map[int]bool{}
	for _, h := range f.hunks {
		for ln := h.New.Start; ln < h.New.Start+max(h.New.Count, 1); ln++ {
			changedLines[ln] = true
		}
	}
	for i := 1; i <= 120; i++ {
		line := fmt.Sprintf("\tline%d()", i)
		oldLines = append(oldLines, line)
		if changedLines[i] {
			newLines = append(newLines, line+" // changed")
			newCh = append(newCh, protocol.LineChange{Line: i, Spans: []protocol.ByteRange{{len(line), len(line) + 11}}})
		} else {
			newLines = append(newLines, line)
		}
		diffRows = append(diffRows, protocol.DiffRow{Old: i, New: i})
	}
	diffJSON, err := json.Marshal(protocol.FileDiffResult{
		Engine:     protocol.EngineDifftastic,
		OldLines:   oldLines,
		NewLines:   newLines,
		Rows:       diffRows,
		NewChanges: newCh,
	})
	require.NoError(t, err)

	openJSON, err := json.Marshal(protocol.OpenResult{
		Review:  "r1",
		Commits: protocol.Commits{Base: "b", Head: "h", MergeBase: "m"},
		Files: []protocol.File{{
			Path: "app/backup.go", Status: protocol.FileModified, Hunks: hunkIDs, Language: "go",
		}},
		Hunks:   f.hunks,
		Nodes:   f.changed,
		Ignored: []string{},
	})
	require.NoError(t, err)

	pathsJSON, err := json.Marshal(protocol.Paths{
		Review: "r1",
		Final:  true,
		Nodes:  f.context,
		Paths: []protocol.Path{{
			ID:       "p1",
			Entries:  []string{f.entry},
			Changes:  f.changes,
			Rows:     f.rows,
			Edges:    append([]protocol.Edge{}, f.edges...),
			Tests:    []protocol.TestCall{},
			Untested: []string{},
		}},
	})
	require.NoError(t, err)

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
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"commits":[{"id":"h","short":"h","author":"ana","subject":"backup changes"}]}}`, req.ID))
		case "review/open":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, openJSON))
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","method":"review/paths","params":%s}`, pathsJSON))
		case "review/fileDiff":
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, diffJSON))
		default:
			reply(t, out, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{}}`, req.ID))
		}
	}
	assert.NoError(t, lines.Err())
}

func startGraphApp(t *testing.T, f graphFixture, cfg config.Config) *teatest.TestModel {
	t.Helper()
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		serveGraphFixture(t, f, toServer, fromServer)
	}()
	app := tui.New(context.Background(), toApp, fromApp, tui.Options{
		Theme:   themeNamed(t, "solarized-dark"),
		Config:  cfg,
		Version: "test",
		Review:  &tui.Review{Repo: "/src/app", Base: "main", Head: "feature"},
	})
	t.Cleanup(func() {
		assert.NoError(t, app.Close())
		wg.Wait()
	})
	tm := teatest.NewTestModel(t, app, teatest.WithInitialTermSize(140, 45))
	waitForText(t, tm, "1 path through the change")
	return tm
}

func fnNode(id, short string, status protocol.NodeStatus, line int, hunk string) protocol.Node {
	var hunks []string
	if hunk != "" {
		hunks = []string{hunk}
	}
	return protocol.Node{
		ID: id, Short: short, Package: "app", Kind: protocol.NodeFunction,
		Status: status, Path: "app/backup.go", Lines: [2]int{line, line + 4}, Hunks: hunks,
	}
}

func fnHunk(id string, line int) protocol.Hunk {
	return protocol.Hunk{
		ID: id, Path: "app/backup.go",
		Old: protocol.Span{Start: line, Count: 1},
		New: protocol.Span{Start: line, Count: 1},
	}
}

// Hitting graph.limit must prune the skipped node's entire subtree rather than
// leaking already-drawn descendants (like backupKeyAAD) at their original deep
// depths with floating connectors.
func TestGraph_LimitPrunesSubtree(t *testing.T) {
	t.Parallel()
	f := graphFixture{
		entry: "go:app.main",
		changed: []protocol.Node{
			fnNode("go:app.backupKeyAAD", "backupKeyAAD", protocol.NodeChanged, 10, "h1"),
			fnNode("go:app.restoreTenant", "Restorer.RestoreTenant", protocol.NodeChanged, 20, "h2"),
			fnNode("go:app.unsealKey", "Store.UnsealBackupKey", protocol.NodeChanged, 30, "h3"),
			fnNode("go:app.deepHelper", "Store.deepHelper", protocol.NodeChanged, 40, "h4"),
		},
		context: []protocol.Node{
			fnNode("go:app.main", "main", protocol.NodeContext, 1, ""),
			fnNode("go:app.setupRoutes", "Server.setupRoutes", protocol.NodeContext, 50, ""),
			fnNode("go:app.backupTenant", "Server.backupTenant", protocol.NodeContext, 60, ""),
		},
		hunks:   []protocol.Hunk{fnHunk("h1", 10), fnHunk("h2", 20), fnHunk("h3", 30), fnHunk("h4", 40)},
		changes: []string{"go:app.backupKeyAAD", "go:app.restoreTenant", "go:app.unsealKey", "go:app.deepHelper"},
		rows: []protocol.Row{
			{Node: "go:app.main", Depth: 0},
			{Node: "go:app.setupRoutes", Depth: 1},
			{Node: "go:app.backupTenant", Depth: 2},
			{Node: "go:app.backupKeyAAD", Depth: 3},
			{Node: "go:app.restoreTenant", Depth: 2},
			{Node: "go:app.unsealKey", Depth: 3},
			{Node: "go:app.deepHelper", Depth: 4},
			{Node: "go:app.backupKeyAAD", Depth: 5},
		},
	}
	tm := startGraphApp(t, f, config.Config{Graph: config.Graph{Limit: 5}})
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "+2 more functions")
	// Stepping to the bottom of the rail must stay on a visible row (no ghost rows).
	tm.Send(runes("G"))
	rail := railText(ansi.Strip(quit(t, tm)))

	assert.Equal(t, 1, strings.Count(rail, "○ backupKeyAAD")+strings.Count(rail, "● backupKeyAAD"), "already-drawn leaf under a pruned parent must not leak")
	assert.NotContains(t, rail, "┆", "pruned subtree must not emit a floating join")
	assert.Contains(t, rail, "RestoreTenant")
	assert.NotContains(t, rail, "UnsealBackupKey")
	assert.Contains(t, rail, "+2 more functions")
}

// railText returns only the left rail column of a rendered workbench view.
func railText(view string) string {
	lines := strings.Split(view, "\n")
	if len(lines) < 2 {
		return view
	}
	// The box header line starts with the rail's top edge (╭…╮ or ┏…┓)
	// followed by a space and the right pane's top corner (╭ or ┏).
	header := lines[1]
	split := strings.Index(header, "╮ ")
	if split < 0 {
		split = strings.Index(header, "┓ ")
	}
	if split < 0 {
		return view
	}
	cols := len([]rune(header[:split]))
	var out []string
	for _, line := range lines[1:] {
		r := []rune(line)
		if len(r) > cols {
			out = append(out, string(r[:cols]))
		} else {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// A shared helper reached twice within one entry point's tree expands once and
// collapses to a ┆ join on the second occurrence, without repeating its children.
func TestGraph_InTreeJoins(t *testing.T) {
	t.Parallel()
	f := graphFixture{
		entry: "go:app.main",
		changed: []protocol.Node{
			fnNode("go:app.BackupTenant", "BackupTenant", protocol.NodeChanged, 10, "h1"),
			fnNode("go:app.BackupDEK", "BackupDEK", protocol.NodeChanged, 20, "h2"),
			fnNode("go:app.resolveKey", "resolveKey", protocol.NodeChanged, 30, "h3"),
			fnNode("go:app.backupKeyAAD", "backupKeyAAD", protocol.NodeChanged, 40, "h4"),
		},
		context: []protocol.Node{
			fnNode("go:app.main", "main", protocol.NodeContext, 1, ""),
		},
		hunks:   []protocol.Hunk{fnHunk("h1", 10), fnHunk("h2", 20), fnHunk("h3", 30), fnHunk("h4", 40)},
		changes: []string{"go:app.BackupTenant", "go:app.BackupDEK", "go:app.resolveKey", "go:app.backupKeyAAD"},
		rows: []protocol.Row{
			{Node: "go:app.main", Depth: 0},
			{Node: "go:app.BackupTenant", Depth: 1},
			{Node: "go:app.resolveKey", Depth: 2},
			{Node: "go:app.backupKeyAAD", Depth: 3},
			{Node: "go:app.BackupDEK", Depth: 1},
			{Node: "go:app.resolveKey", Depth: 2},
			{Node: "go:app.backupKeyAAD", Depth: 3},
		},
	}
	tm := startGraphApp(t, f, config.Config{})
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "┆○ resolveKey")
	rail := railText(ansi.Strip(quit(t, tm)))

	assert.Equal(t, 1, strings.Count(rail, "backupKeyAAD"), "child under a ┆ join must not repeat")
	assert.Equal(t, 2, strings.Count(rail, "resolveKey"))
}

// A field whose value calls code is part of the way to a change, and a changed
// one is reviewed there. A field that calls nothing stays after the tree.
func TestGraph_FieldsThatCallAreInTheTree(t *testing.T) {
	t.Parallel()
	field := func(id, short string, status protocol.NodeStatus, line int, hunk string) protocol.Node {
		n := fnNode(id, short, status, line, hunk)
		n.Kind = protocol.NodeVar
		return n
	}
	f := graphFixture{
		entry: "java:Wiring.save()",
		changed: []protocol.Node{
			field("java:Wiring.onSave", "Wiring.onSave", protocol.NodeChanged, 10, "h1"),
			fnNode("java:Service.create()", "Service.create", protocol.NodeChanged, 20, "h2"),
			field("java:Service.limit", "Service.limit", protocol.NodeChanged, 30, "h3"),
		},
		context: []protocol.Node{fnNode("java:Wiring.save()", "Wiring.save", protocol.NodeContext, 1, "")},
		hunks:   []protocol.Hunk{fnHunk("h1", 10), fnHunk("h2", 20), fnHunk("h3", 30)},
		changes: []string{"java:Wiring.onSave", "java:Service.create()", "java:Service.limit"},
		rows: []protocol.Row{
			{Node: "java:Wiring.save()", Depth: 0},
			{Node: "java:Wiring.onSave", Depth: 1},
			{Node: "java:Service.create()", Depth: 2},
			{Node: "java:Service.limit", Depth: 3},
		},
		edges: []protocol.Edge{
			{From: "java:Wiring.save()", To: "java:Wiring.onSave", Kind: protocol.EdgeUse},
			{From: "java:Wiring.onSave", To: "java:Service.create()", Kind: protocol.EdgeCall},
			{From: "java:Service.create()", To: "java:Service.limit", Kind: protocol.EdgeUse},
		},
	}
	tm := startGraphApp(t, f, config.Config{})
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "changed types")
	rail := railText(ansi.Strip(quit(t, tm)))

	tree, after, _ := strings.Cut(rail, "changed types")
	assert.Contains(t, tree, "Wiring.onSave")
	assert.Less(t, strings.Index(tree, "Wiring.onSave"), strings.LastIndex(tree, "Service.create"))
	assert.NotContains(t, after, "Wiring.onSave")
	assert.Contains(t, after, "Service.limit")
}

func convergingFixture() graphFixture {
	return graphFixture{
		entry: "go:app.setupRoutes",
		changed: []protocol.Node{
			fnNode("go:app.BackupTenant", "BackupTenant", protocol.NodeChanged, 10, "h1"),
			fnNode("go:app.BackupDEK", "BackupDEK", protocol.NodeChanged, 20, "h2"),
			fnNode("go:app.resolveKey", "resolveKey", protocol.NodeChanged, 30, "h3"),
			fnNode("go:app.backupKeyAAD", "backupKeyAAD", protocol.NodeChanged, 40, "h4"),
			fnNode("go:app.RestoreTenant", "RestoreTenant", protocol.NodeChanged, 50, "h5"),
		},
		context: []protocol.Node{
			fnNode("go:app.setupRoutes", "setupRoutes", protocol.NodeContext, 1, ""),
			fnNode("go:app.backupHandler", "backupHandler", protocol.NodeContext, 60, ""),
			fnNode("go:app.genDEK", "genDEK", protocol.NodeContext, 70, ""),
			fnNode("go:app.createDEK", "createDEK", protocol.NodeContext, 75, ""),
			fnNode("go:app.verDEK", "verDEK", protocol.NodeContext, 80, ""),
			fnNode("go:app.versionDEK", "versionDEK", protocol.NodeContext, 85, ""),
			fnNode("go:app.thumb", "thumb", protocol.NodeContext, 90, ""),
			fnNode("go:app.thumbLocked", "thumbLocked", protocol.NodeContext, 95, ""),
			fnNode("go:app.restoreHandler", "restoreHandler", protocol.NodeContext, 100, ""),
		},
		hunks: []protocol.Hunk{
			fnHunk("h1", 10), fnHunk("h2", 20), fnHunk("h3", 30), fnHunk("h4", 40), fnHunk("h5", 50),
		},
		changes: []string{
			"go:app.BackupTenant", "go:app.BackupDEK", "go:app.resolveKey",
			"go:app.backupKeyAAD", "go:app.RestoreTenant",
		},
		rows: []protocol.Row{
			{Node: "go:app.setupRoutes", Depth: 0},
			{Node: "go:app.backupHandler", Depth: 1},
			{Node: "go:app.BackupTenant", Depth: 2},
			{Node: "go:app.resolveKey", Depth: 3},
			{Node: "go:app.backupKeyAAD", Depth: 4},
			{Node: "go:app.genDEK", Depth: 1},
			{Node: "go:app.createDEK", Depth: 2},
			{Node: "go:app.BackupDEK", Depth: 3},
			{Node: "go:app.resolveKey", Depth: 4},
			{Node: "go:app.backupKeyAAD", Depth: 5},
			{Node: "go:app.verDEK", Depth: 1},
			{Node: "go:app.versionDEK", Depth: 2},
			{Node: "go:app.BackupDEK", Depth: 3},
			{Node: "go:app.resolveKey", Depth: 4},
			{Node: "go:app.backupKeyAAD", Depth: 5},
			{Node: "go:app.thumb", Depth: 1},
			{Node: "go:app.thumbLocked", Depth: 2},
			{Node: "go:app.BackupDEK", Depth: 3},
			{Node: "go:app.resolveKey", Depth: 4},
			{Node: "go:app.backupKeyAAD", Depth: 5},
			{Node: "go:app.restoreHandler", Depth: 1},
			{Node: "go:app.RestoreTenant", Depth: 2},
			{Node: "go:app.backupKeyAAD", Depth: 3},
		},
	}
}

// Sibling unchanged caller chains that converge on the same target fold into
// one top-down group above a single copy of that target, while non-converging
// siblings stay separate and cross-branch repeats become ┆ joins.
func TestGraph_FoldConvergingCallers(t *testing.T) {
	t.Parallel()
	tm := startGraphApp(t, convergingFixture(), config.Config{})
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "3 callers → BackupDEK")
	rail := railText(ansi.Strip(quit(t, tm)))

	assert.Contains(t, rail, "3 callers → BackupDEK")
	assert.Regexp(t, `◇ genDEK *\n┃[ │]+createDEK *\n`, rail, "a caller chain puts each function on its own line")
	assert.Regexp(t, `◇ verDEK *\n┃[ │]+versionDEK *\n`, rail)
	assert.Regexp(t, `◇ thumb *\n┃[ │]+thumbLocked *\n`, rail)
	assert.NotContains(t, rail, "›", "no chain is joined on one line")
	assert.Contains(t, rail, "backupHandler")
	assert.Contains(t, rail, "┆○ resolveKey")
	assert.Contains(t, rail, "┆○ backupKeyAAD")
	// backupKeyAAD appears once expanded under resolveKey and once as a ┆ join under RestoreTenant.
	assert.Equal(t, 2, strings.Count(rail, "backupKeyAAD"))
}

// ]s and [s go by the numbers of the changes, the same both ways whatever was
// seen: never to a ┆ join, a folded caller chain or a caller that didn't change.
func TestPathView_ChangesInTheirOrder(t *testing.T) {
	t.Parallel()
	ctrlO := tea.KeyMsg{Type: tea.KeyCtrlO}
	tests := []struct {
		name    string
		keys    []tea.KeyMsg
		waitFor string
		want    []string
		notWant []string
	}{
		{
			name: "]s skips joins and folded caller chains",
			keys: []tea.KeyMsg{
				{Type: tea.KeyEnter},
				runes("]"), runes("s"),
				runes("]"), runes("s"),
				runes("]"), runes("s"),
			},
			waitFor: "setupRoutes › BackupDEK",
			want:    []string{"change 4/5", "]s → RestoreTenant, another", "another branch: createDEK calls BackupDEK"},
		},
		{
			name:    "[s undoes ]s though it was seen",
			keys:    []tea.KeyMsg{{Type: tea.KeyEnter}, runes("2"), runes("]"), runes("s"), runes("["), runes("s")},
			waitFor: "change 2/5",
			want:    []string{"change 2/5"},
		},
		{
			name:    "]s says when it was the last",
			keys:    []tea.KeyMsg{{Type: tea.KeyEnter}, runes("9"), runes("]"), runes("s"), runes("]"), runes("s")},
			waitFor: "that was the last change",
			want:    []string{"change 5/5"},
		},
		{
			name:    "ctrl+o undoes the last jump",
			keys:    []tea.KeyMsg{{Type: tea.KeyEnter}, runes("]"), runes("s"), runes("3"), runes("]"), runes("s"), ctrlO},
			waitFor: "change 2/5",
			want:    []string{"change 2/5"},
		},
		{
			name:    "]o goes forward again",
			keys:    []tea.KeyMsg{{Type: tea.KeyEnter}, runes("]"), runes("s"), runes("3"), runes("]"), runes("s"), ctrlO, runes("["), runes("o"), runes("]"), runes("o")},
			waitFor: "change 2/5",
			want:    []string{"change 2/5"},
		},
		{
			name: "]c crosses directly to next unseen changed step, skipping ◇ caller",
			keys: []tea.KeyMsg{
				{Type: tea.KeyEnter},
				runes("]"), runes("s"),
				runes("]"), runes("s"),
				runes("]"), runes("s"),
				runes("]"), runes("c"),
			},
			waitFor: "setupRoutes › restoreHandler › RestoreTenant",
			want:    []string{"setupRoutes › restoreHandler › RestoreTenant"},
		},
		{
			name: "completed path still steppable with ]s",
			keys: []tea.KeyMsg{
				runes("j"), runes("j"), runes("j"), runes("j"), runes("j"),
				runes("m"), runes("r"),
				{Type: tea.KeyEnter},
				runes("]"), runes("s"),
			},
			waitFor: "setupRoutes › backupHandler › BackupTenant › resolveKey",
			want:    []string{"setupRoutes › backupHandler › BackupTenant › resolveKey"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm := startGraphApp(t, convergingFixture(), config.Config{})
			for _, k := range tt.keys {
				tm.Send(k)
			}
			waitForText(t, tm, tt.waitFor)
			view := ansi.Strip(quit(t, tm))
			for _, w := range tt.want {
				assert.Contains(t, view, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, view, w)
			}
		})
	}
}

// A path whose only change is a type, like keyBackuper used by nothing else
// that changed, has its type as a step: it counts toward the path and ⏎
// opens its diff, so its hunks can be seen.
func TestGraph_TypeOnlyPathOpensTheType(t *testing.T) {
	t.Parallel()
	typ := fnNode("go:app.keyBackuper", "keyBackuper", protocol.NodeChanged, 10, "h1")
	typ.Kind = protocol.NodeType
	tm := startGraphApp(t, graphFixture{
		changed: []protocol.Node{typ},
		context: []protocol.Node{fnNode("go:app.main", "main", protocol.NodeContext, 1, "")},
		hunks:   []protocol.Hunk{fnHunk("h1", 11)},
		rows: []protocol.Row{
			{Node: "go:app.main", Depth: 0},
			{Node: "go:app.keyBackuper", Depth: 1},
		},
		changes: []string{"go:app.keyBackuper"},
		entry:   "go:app.main",
	}, config.Config{})
	for range 5 {
		tm.Send(runes("j"))
	}
	tm.Send(runes("z"))
	tm.Send(runes("a"))
	waitForText(t, tm, "○ keyBackuper")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForText(t, tm, "change 1/1")
	view := ansi.Strip(quit(t, tm))

	assert.Contains(t, view, "line11() // changed", "the type's hunk is on screen")
	assert.Contains(t, view, "keyBackuper              1/1", "seeing it completes the path")
}
