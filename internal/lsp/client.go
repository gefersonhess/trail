package lsp

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
)

const (
	// loadTimeout bounds how long a server may take to load a workspace
	// before the review falls back to name matching. Five minutes, for every
	// language, as decided for the first engine: gopls and rust-analyzer
	// take minutes on large work repositories, and a review that waits is
	// better than one that guesses by name.
	loadTimeout = 5 * time.Minute
	// settle is how long a server must have no work in progress before it
	// counts as done loading its workspace or changed files. Servers announce
	// loading with progress notifications, but not always at once, and
	// rust-analyzer reloads changed files without any: 2000 of them took it
	// 34 ms.
	settle = time.Second
	// stopTimeout bounds a polite shutdown before the process is killed.
	stopTimeout = 5 * time.Second
	// stderrTail is how much of the server's stderr is kept to explain why
	// it stopped.
	stderrTail = 4 << 10
	// stdoutHead is how much of its stdout is.
	stdoutHead = 4 << 10
)

var (
	errStopped       = errors.New("language server stopped")
	errNoHierarchy   = errors.New("language server can't find callers")
	errOutsideOfRoot = errors.New("file outside the workspace")
)

// Client talks to one language server process. One goroutine owns the
// process and is the only one that writes to it; requests reach it over a
// channel, so callers on any goroutine can use a Client.
//
// turn holds one token while a question about the code is asked. jdtls leaves
// callers out of some answers, without an error, when questions overlap.
//
// open counts who has each file open, held by files: a walk and a lookup can
// both need one, and a server takes a second didOpen as a mistake.
type Client struct {
	root      string
	spec      core.ServerSpec
	utf16     bool
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stderr    *tail
	stdout    *head
	data      string
	keepData  bool
	build     *buildErrors
	outbox    chan outgoing
	quit      chan struct{}
	stopped   chan struct{}
	waiters   chan chan<- struct{}
	turn      chan struct{}
	files     sync.Mutex
	open      map[string]int
	workers   sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// outgoing is a message for the actor to send. A request gets its answer on
// reply; a notification learns on written that it went out, so a caller
// such as Close knows it may close the pipe after it.
type outgoing struct {
	method  string
	params  any
	reply   chan<- response
	written chan<- error
}

type response struct {
	result json.RawMessage
	err    error
}

// ErrNoFunction is the answer for a position the server finds no function at.
var ErrNoFunction = errors.New("no function at that position")

// ErrNotInBuild is the answer for a file the server's build leaves out.
var ErrNotInBuild = errors.New("file not in the build")

// Position is a place in a file: a line, and a column counted in bytes from
// the start of the line, as tree-sitter and Go count them.
type Position struct {
	Line   core.Line
	Column int
}

// Caller is a function that calls the one asked about. File is relative to
// the workspace root. Line is where the server says the caller starts, which
// servers disagree on: gopls gives the line with its name, rust-analyzer the
// first attribute above it. Calls are the lines of each call inside the
// caller, which are what locate it.
type Caller struct {
	File  string
	Name  string
	Line  core.Line
	Calls []core.Line
}

// Reference is a line that mentions the declaration asked about. File is
// relative to the workspace root.
type Reference struct {
	File string
	Line core.Line
}

// Start runs the server spec describes with root as its workspace, and
// returns once the server has loaded it.
func Start(ctx context.Context, spec core.ServerSpec, root string) (*Client, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolving workspace root: %w", err)
	}
	// Servers may answer with resolved paths, as jdtls does, which only match a
	// resolved root.
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolving workspace root: %w", err)
	}
	data := ""
	if spec.DataFlag != "" {
		data, err = os.MkdirTemp("", "trail-language-server-")
		if err != nil {
			return nil, fmt.Errorf("making the server's data folder: %w", err)
		}
	}
	c, err := launch(ctx, spec, root, data)
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(data))
	}
	agent := c.agentFile(ctx)
	if agent == "" {
		return c, nil
	}
	logging.From(ctx).Info("lsp.agent", "file", agent)
	// The second start reads what the first left in its data folder, which
	// takes seconds however long the first one took.
	c.keepData = true
	if err := c.Close(context.WithoutCancel(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("restarting with %s: %w", filepath.Base(agent), err), os.RemoveAll(data))
	}
	spec.Args = append(slices.Clone(spec.Args), spec.Agent.Arg+agent)
	c, err = launch(ctx, spec, root, data)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("restarting with %s: %w", filepath.Base(agent), err), os.RemoveAll(data))
	}
	return c, nil
}

func launch(ctx context.Context, spec core.ServerSpec, root, data string) (*Client, error) {
	program, err := exec.LookPath(spec.Command)
	if err != nil {
		return nil, fmt.Errorf("finding language server: %w", err)
	}
	cmd := exec.Command(program, spec.Args...) //nolint:gosec // G204: the command is the language's own spec, compiled in.
	cmd.Dir = root
	if data != "" {
		cmd.Args = append(cmd.Args, spec.DataFlag, data)
	}
	stderr, printed := &tail{}, &head{}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("connecting to language server: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("connecting to language server: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting language server: %w", err)
	}

	c := &Client{
		root:    root,
		spec:    spec,
		cmd:     cmd,
		stdin:   stdin,
		stderr:  stderr,
		stdout:  printed,
		data:    data,
		build:   &buildErrors{byFile: map[string][]string{}, byFolder: map[string][]string{}},
		outbox:  make(chan outgoing),
		quit:    make(chan struct{}),
		stopped: make(chan struct{}),
		waiters: make(chan chan<- struct{}),
		turn:    make(chan struct{}, 1),
		open:    map[string]int{},
	}
	background := context.WithoutCancel(ctx)
	incoming := make(chan message)
	guard.Go(background, &c.workers, func() { c.read(bufio.NewReader(io.TeeReader(stdout, printed)), incoming) })
	guard.Go(background, &c.workers, func() { c.serve(background, incoming) })

	if err := c.handshake(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("initializing language server: %w", err), c.abandon(background))
	}
	if err := c.awaitSettled(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("loading workspace: %w", err), c.abandon(background))
	}
	return c, nil
}

func (c *Client) handshake(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	rootURI := fileURI(c.root)
	params := map[string]any{
		"processId":        os.Getpid(),
		"rootUri":          rootURI,
		"workspaceFolders": []map[string]string{{"uri": rootURI, "name": filepath.Base(c.root)}},
		"clientInfo":       map[string]string{"name": "trail-server"},
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-8", "utf-16"}},
			"window":  map[string]any{"workDoneProgress": true},
			"textDocument": map[string]any{
				"callHierarchy": map[string]any{"dynamicRegistration": false},
				"hover":         map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
			},
			// Watched files with dynamic registration make a server, rust-analyzer
			// among them, rely on FilesChanged instead of watching the disk
			// itself, which could still be catching up when a walk asks.
			"workspace": map[string]any{
				"configuration":         true,
				"workspaceFolders":      true,
				"didChangeWatchedFiles": map[string]any{"dynamicRegistration": true},
			},
		},
	}
	if c.spec.InitOptions != nil {
		params["initializationOptions"] = c.spec.InitOptions
	}
	var result struct {
		Capabilities struct {
			PositionEncoding      string          `json:"positionEncoding"`
			CallHierarchyProvider json.RawMessage `json:"callHierarchyProvider"`
		} `json:"capabilities"`
	}
	if err := c.request(ctx, "initialize", params, &result); err != nil {
		return fmt.Errorf("sending initialize: %w", err)
	}
	provider := strings.TrimSpace(string(result.Capabilities.CallHierarchyProvider))
	if provider == "" || provider == "null" || provider == "false" {
		return errNoHierarchy
	}
	c.utf16 = result.Capabilities.PositionEncoding != "utf-8"
	if err := c.notify(ctx, "initialized", map[string]any{}); err != nil {
		return fmt.Errorf("sending initialized: %w", err)
	}
	return nil
}

// awaitSettled returns once the server has had no work in progress for
// settle, counted from the call.
func (c *Client) awaitSettled(ctx context.Context) error {
	timer := time.NewTimer(loadTimeout)
	defer timer.Stop()
	settled := make(chan struct{})
	select {
	case c.waiters <- settled:
	case <-c.stopped:
		return c.exitError()
	case <-ctx.Done():
		return fmt.Errorf("waiting for workspace: %w", ctx.Err())
	}
	select {
	case <-settled:
		return nil
	case <-c.stopped:
		return c.exitError()
	case <-timer.C:
		return fmt.Errorf("workspace not loaded after %s: %w", loadTimeout, context.DeadlineExceeded)
	case <-ctx.Done():
		return fmt.Errorf("waiting for workspace: %w", ctx.Err())
	}
}

func (c *Client) takeTurn(ctx context.Context) error {
	select {
	case c.turn <- struct{}{}:
		return nil
	case <-c.stopped:
		return c.exitError()
	case <-ctx.Done():
		return fmt.Errorf("waiting for the last question's answer: %w", ctx.Err())
	}
}

// IncomingCalls lists the functions that call the function whose name is at
// at in file. Callers outside the workspace, such as in the module cache,
// are left out.
func (c *Client) IncomingCalls(ctx context.Context, file string, at Position) ([]Caller, error) {
	if err := c.takeTurn(ctx); err != nil {
		return nil, fmt.Errorf("taking a turn: %w", err)
	}
	defer func() { <-c.turn }()
	items, err := c.functionsAt(ctx, file, at)
	if err != nil {
		return nil, fmt.Errorf("finding function: %w", err)
	}
	// jdtls has answered this for a function it knew, on a busy machine.
	if len(items) == 0 && len(c.spec.BuildFiles) > 0 {
		if err := c.awaitSettled(ctx); err != nil {
			return nil, fmt.Errorf("waiting to ask again: %w", err)
		}
		items, err = c.functionsAt(ctx, file, at)
		if err != nil {
			return nil, fmt.Errorf("finding function: %w", err)
		}
	}
	if len(items) == 0 {
		return nil, ErrNoFunction
	}
	var calls []struct {
		From struct {
			Name  string   `json:"name"`
			URI   string   `json:"uri"`
			Range lspRange `json:"range"`
		} `json:"from"`
		FromRanges []lspRange `json:"fromRanges"`
	}
	if err := c.request(ctx, "callHierarchy/incomingCalls", map[string]any{"item": items[0]}, &calls); err != nil {
		return nil, fmt.Errorf("asking for incoming calls: %w", err)
	}

	callers := make([]Caller, 0, len(calls))
	for _, call := range calls {
		rel, err := c.relative(call.From.URI)
		if errors.Is(err, errOutsideOfRoot) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("reading caller location: %w", err)
		}
		caller := Caller{
			File: rel,
			Name: call.From.Name,
			Line: call.From.Range.Start.line(),
		}
		for _, r := range call.FromRanges {
			caller.Calls = append(caller.Calls, r.Start.line())
		}
		slices.Sort(caller.Calls)
		caller.Calls = slices.Compact(caller.Calls)
		callers = append(callers, caller)
	}
	return callers, nil
}

// functionsAt asks the server for the function at at, as the item it wants
// back to find callers.
func (c *Client) functionsAt(ctx context.Context, file string, at Position) ([]json.RawMessage, error) {
	path := filepath.Join(c.root, filepath.FromSlash(file))
	column, err := c.column(file, at)
	if err != nil {
		return nil, fmt.Errorf("locating function: %w", err)
	}
	var items []json.RawMessage
	prepare := map[string]any{
		"textDocument": map[string]string{"uri": fileURI(path)},
		"position":     map[string]int{"line": int(at.Line) - 1, "character": column},
	}
	if err := c.request(ctx, "textDocument/prepareCallHierarchy", prepare, &items); err != nil {
		return nil, fmt.Errorf("preparing call hierarchy: %w", c.explain(err))
	}
	return items, nil
}

// References lists the lines that mention the declaration whose name is at
// at in file, in file and line order, once each. The declaration itself and
// references outside the workspace are left out.
func (c *Client) References(ctx context.Context, file string, at Position) ([]Reference, error) {
	if err := c.takeTurn(ctx); err != nil {
		return nil, fmt.Errorf("taking a turn: %w", err)
	}
	defer func() { <-c.turn }()
	path := filepath.Join(c.root, filepath.FromSlash(file))
	column, err := c.column(file, at)
	if err != nil {
		return nil, fmt.Errorf("locating declaration: %w", err)
	}
	params := map[string]any{
		"textDocument": map[string]string{"uri": fileURI(path)},
		"position":     map[string]int{"line": int(at.Line) - 1, "character": column},
		"context":      map[string]bool{"includeDeclaration": false},
	}
	var locations []struct {
		URI   string   `json:"uri"`
		Range lspRange `json:"range"`
	}
	if err := c.request(ctx, "textDocument/references", params, &locations); err != nil {
		return nil, fmt.Errorf("asking for references: %w", c.explain(err))
	}
	refs := make([]Reference, 0, len(locations))
	for _, l := range locations {
		rel, err := c.relative(l.URI)
		if errors.Is(err, errOutsideOfRoot) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("reading reference location: %w", err)
		}
		refs = append(refs, Reference{File: rel, Line: l.Range.Start.line()})
	}
	slices.SortFunc(refs, func(a, b Reference) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	return slices.Compact(refs), nil
}

// explain names a server's error for a file outside its build.
func (c *Client) explain(err error) error {
	var answer *ResponseError
	if c.spec.NotInBuild != "" && errors.As(err, &answer) && strings.Contains(answer.Message, c.spec.NotInBuild) {
		return fmt.Errorf("%w: %w", ErrNotInBuild, err)
	}
	return err
}

// Open shows the server a file as an editor would, which has gopls load the
// build of the system a file is for. Pair it with CloseFile: while a file is
// open, the server ignores what changes on disk.
func (c *Client) Open(ctx context.Context, file, language string) error {
	c.files.Lock()
	defer c.files.Unlock()
	if c.open[file] > 0 {
		c.open[file]++
		return nil
	}
	path := filepath.Join(c.root, filepath.FromSlash(file))
	src, err := c.readFile(file)
	if err != nil {
		return fmt.Errorf("reading file to open: %w", err)
	}
	params := map[string]any{"textDocument": map[string]any{
		"uri": fileURI(path), "languageId": language, "version": 1, "text": string(src),
	}}
	if err := c.notify(ctx, "textDocument/didOpen", params); err != nil {
		return fmt.Errorf("opening file: %w", err)
	}
	c.open[file]++
	return nil
}

func (c *Client) CloseFile(ctx context.Context, file string) error {
	c.files.Lock()
	defer c.files.Unlock()
	if c.open[file] > 1 {
		c.open[file]--
		return nil
	}
	delete(c.open, file)
	path := filepath.Join(c.root, filepath.FromSlash(file))
	params := map[string]any{"textDocument": map[string]any{"uri": fileURI(path)}}
	if err := c.notify(ctx, "textDocument/didClose", params); err != nil {
		return fmt.Errorf("closing file: %w", err)
	}
	return nil
}

// FilesChanged tells the server that files in its workspace changed on disk,
// and returns once it has reloaded them: a server may do that in the
// background and answer the next request from the old files.
func (c *Client) FilesChanged(ctx context.Context, changes []core.PathChange) error {
	events := make([]map[string]any, 0, len(changes))
	for _, change := range changes {
		kind, ok := fileChangeType(change.Kind)
		if !ok {
			continue
		}
		path := filepath.Join(c.root, filepath.FromSlash(change.Path))
		events = append(events, map[string]any{"uri": fileURI(path), "type": kind})
	}
	if len(events) == 0 {
		return nil
	}
	if err := c.notify(ctx, "workspace/didChangeWatchedFiles", map[string]any{"changes": events}); err != nil {
		return fmt.Errorf("reporting changed files: %w", err)
	}
	if err := c.awaitSettled(ctx); err != nil {
		return fmt.Errorf("reloading changed files: %w", err)
	}
	return nil
}

// BuildErrors lists the errors the server found in the workspace's build
// files, each after its file's path. An error about a project as a whole comes
// after its folder's, unless a build file there has one too. With any, such as a dependency it
// couldn't download, its answers can leave callers out without saying so.
func (c *Client) BuildErrors() []string {
	return c.build.list()
}

// agentFile is the library a project in the workspace needs the server
// started with, or empty when none does. Without an answer the server is
// used as it is.
func (c *Client) agentFile(ctx context.Context) string {
	if c.spec.Agent == nil {
		return ""
	}
	projects, _, err := c.Projects(ctx)
	if err != nil {
		logging.From(ctx).Warn("lsp.agent_unknown", "error", err)
		return ""
	}
	for _, project := range projects {
		var result struct {
			Classpaths []string `json:"classpaths"`
		}
		params := map[string]any{"command": c.spec.Agent.ListClasspath, "arguments": []any{
			fileURI(filepath.Join(c.root, filepath.FromSlash(project))), `{"scope":"test"}`,
		}}
		if err := c.request(ctx, "workspace/executeCommand", params, &result); err != nil {
			logging.From(ctx).Warn("lsp.agent_unknown", "project", project, "error", err)
			continue
		}
		for _, file := range result.Classpaths {
			if ok, err := filepath.Match(c.spec.Agent.Jar, filepath.Base(file)); err != nil || !ok {
				continue
			}
			if _, err := os.Stat(file); err == nil {
				return file
			}
		}
	}
	return ""
}

// Projects lists the folders of the projects the server has read, relative to
// the workspace root, or reports false for a server that can't list them.
func (c *Client) Projects(ctx context.Context) (folders []string, ok bool, err error) {
	if c.spec.ListProjects == "" {
		return nil, false, nil
	}
	if err := c.takeTurn(ctx); err != nil {
		return nil, false, fmt.Errorf("taking a turn: %w", err)
	}
	defer func() { <-c.turn }()
	var uris []string
	params := map[string]any{"command": c.spec.ListProjects, "arguments": []any{}}
	if err := c.request(ctx, "workspace/executeCommand", params, &uris); err != nil {
		return nil, false, fmt.Errorf("asking for projects: %w", err)
	}
	for _, uri := range uris {
		folder, err := c.relative(uri)
		if errors.Is(err, errOutsideOfRoot) {
			continue
		}
		if err != nil {
			return nil, false, fmt.Errorf("reading project location: %w", err)
		}
		folders = append(folders, folder)
	}
	return folders, true, nil
}

func (c *Client) recordBuildErrors(raw json.RawMessage) {
	const severityError = 1
	var params struct {
		URI         string `json:"uri"`
		Diagnostics []struct {
			Severity int    `json:"severity"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	if json.Unmarshal(raw, &params) != nil {
		return
	}
	file, err := c.relative(params.URI)
	if err != nil || len(c.spec.BuildFiles) == 0 {
		return
	}
	set := c.build.setFile
	if !slices.Contains(c.spec.BuildFiles, path.Base(file)) {
		info, err := os.Stat(filepath.Join(c.root, filepath.FromSlash(file)))
		if err != nil || !info.IsDir() {
			return
		}
		set = c.build.setFolder
	}
	var found []string
	for _, d := range params.Diagnostics {
		if d.Severity == severityError && !slices.Contains(found, d.Message) {
			found = append(found, d.Message)
		}
	}
	set(file, found)
}

// fileChangeType is LSP's FileChangeType for a change.
func fileChangeType(kind core.PathChangeKind) (int, bool) {
	switch kind {
	case core.PathCreated:
		return 1, true
	case core.PathChanged:
		return 2, true
	case core.PathDeleted:
		return 3, true
	case core.PathChangeUnknown:
	}
	return 0, false
}

// Close shuts the server down, politely first, and waits for it and the
// client's goroutines to end. It's safe to call more than once.
func (c *Client) Close(ctx context.Context) error {
	c.closeOnce.Do(func() { c.closeErr = c.stop(ctx, true) })
	return c.closeErr
}

// abandon stops a server that never got ready: one that didn't answer
// initialize won't answer shutdown either, so it's killed at once.
func (c *Client) abandon(ctx context.Context) error {
	c.closeOnce.Do(func() { c.closeErr = c.stop(ctx, false) })
	return c.closeErr
}

func (c *Client) stop(ctx context.Context, polite bool) error {
	ctx, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	if polite {
		if err := c.request(ctx, "shutdown", nil, nil); err == nil {
			_ = c.notify(ctx, "exit", nil)
		}
	} else {
		cancel()
	}
	close(c.quit)
	closeErr := c.stdin.Close()

	var waiter sync.WaitGroup
	waited := make(chan struct{})
	guard.Go(ctx, &waiter, func() {
		_ = c.cmd.Wait()
		close(waited)
	})
	select {
	case <-waited:
	case <-ctx.Done():
		if err := c.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			closeErr = errors.Join(closeErr, fmt.Errorf("killing language server: %w", err))
		}
		<-waited
	}
	waiter.Wait()
	c.workers.Wait()
	if !c.keepData {
		if err := os.RemoveAll(c.data); err != nil {
			logging.From(ctx).Warn("lsp.data_not_removed", "dir", c.data, "error", err)
		}
	}
	if closeErr != nil && !errors.Is(closeErr, os.ErrClosed) {
		return fmt.Errorf("closing language server: %w", closeErr)
	}
	return nil
}

func (c *Client) request(ctx context.Context, method string, params, result any) error {
	reply := make(chan response, 1)
	select {
	case c.outbox <- outgoing{method: method, params: params, reply: reply}:
	case <-c.stopped:
		return c.exitError()
	case <-ctx.Done():
		return fmt.Errorf("sending %s: %w", method, ctx.Err())
	}
	select {
	case r := <-reply:
		if r.err != nil {
			return fmt.Errorf("answering %s: %w", method, r.err)
		}
		if result == nil || len(r.result) == 0 || string(r.result) == "null" {
			return nil
		}
		if err := json.Unmarshal(r.result, result); err != nil {
			return fmt.Errorf("decoding %s answer: %w", method, err)
		}
		return nil
	case <-c.stopped:
		return c.exitError()
	case <-ctx.Done():
		return fmt.Errorf("waiting for %s: %w", method, ctx.Err())
	}
}

func (c *Client) notify(ctx context.Context, method string, params any) error {
	written := make(chan error, 1)
	select {
	case c.outbox <- outgoing{method: method, params: params, written: written}:
	case <-c.stopped:
		return c.exitError()
	case <-ctx.Done():
		return fmt.Errorf("sending %s: %w", method, ctx.Err())
	}
	select {
	case err := <-written:
		if err != nil {
			return fmt.Errorf("sending %s: %w", method, err)
		}
		return nil
	case <-c.stopped:
		return c.exitError()
	case <-ctx.Done():
		return fmt.Errorf("sending %s: %w", method, ctx.Err())
	}
}

// read passes every message from the server to the actor until the server
// closes its output or the client stops.
func (c *Client) read(r *bufio.Reader, incoming chan<- message) {
	defer close(incoming)
	for {
		msg, err := readMessage(r)
		if err != nil {
			return
		}
		select {
		case incoming <- msg:
		case <-c.quit:
			return
		}
	}
}

// serve is the actor: the only goroutine that writes to the server. It
// matches answers to the requests waiting for them, answers the server's own
// requests, and tracks the server's work in progress to tell waiters when it
// has settled.
func (c *Client) serve(ctx context.Context, incoming <-chan message) {
	defer close(c.stopped)
	log := logging.From(ctx)
	pending := map[int64]chan<- response{}
	var next int64
	working := map[string]bool{}
	quiet := time.NewTimer(settle)
	quiet.Stop()
	defer quiet.Stop()
	var waiting []chan<- struct{}
	failAll := func(err error) {
		for id, reply := range pending {
			reply <- response{err: err}
			delete(pending, id)
		}
	}

	for {
		select {
		case <-c.quit:
			failAll(errStopped)
			return
		case msg, ok := <-incoming:
			if !ok {
				failAll(c.exitError())
				return
			}
			log.Debug("lsp.received", "method", msg.Method, "id", rawID(msg.ID), "params", summary(msg.Params))
			switch {
			case msg.Method != "" && msg.ID != nil:
				c.answer(ctx, msg)
			case msg.Method == "$/progress":
				if progressing(msg, working) {
					quiet.Stop()
				} else if len(waiting) > 0 {
					quiet.Reset(settle)
				}
			case msg.Method == "textDocument/publishDiagnostics":
				c.recordBuildErrors(msg.Params)
			case msg.Method != "":
			default:
				var id int64
				if msg.ID == nil || json.Unmarshal(*msg.ID, &id) != nil {
					continue
				}
				reply, ok := pending[id]
				if !ok {
					continue
				}
				delete(pending, id)
				if msg.Error != nil {
					reply <- response{err: msg.Error}
					continue
				}
				reply <- response{result: msg.Result}
			}
		case waiter := <-c.waiters:
			waiting = append(waiting, waiter)
			if len(working) == 0 {
				quiet.Reset(settle)
			}
		case out := <-c.outbox:
			msg := message{Method: out.method}
			if out.params != nil {
				params, err := json.Marshal(out.params)
				if err != nil {
					out.done(fmt.Errorf("encoding params: %w", err))
					continue
				}
				msg.Params = params
			}
			if out.reply != nil {
				next++
				id := json.RawMessage(fmt.Sprint(next))
				msg.ID = &id
				pending[next] = out.reply
			}
			if err := writeMessage(c.stdin, msg); err != nil {
				log.Warn("lsp.write_failed", "method", out.method, "error", err)
				// A server that is gone has said why, or is about to: the request
				// fails with that once its output ends.
				if out.reply != nil && errors.Is(err, syscall.EPIPE) {
					continue
				}
				if out.reply != nil {
					delete(pending, next)
				}
				out.done(fmt.Errorf("%w: %w", errStopped, err))
				continue
			}
			log.Debug("lsp.sent", "method", out.method, "id", rawID(msg.ID))
			if out.written != nil {
				out.written <- nil
			}
		case <-quiet.C:
			for _, waiter := range waiting {
				close(waiter)
			}
			waiting = nil
			log.Debug("lsp.settled")
		}
	}
}

// done reports a failure to send out to whoever waits for it.
func (out outgoing) done(err error) {
	switch {
	case out.reply != nil:
		out.reply <- response{err: err}
	case out.written != nil:
		out.written <- err
	}
}

// progressing records a $/progress notification and reports whether work
// is still in progress afterwards.
func progressing(msg message, working map[string]bool) bool {
	var p struct {
		Token json.RawMessage `json:"token"`
		Value struct {
			Kind string `json:"kind"`
		} `json:"value"`
	}
	if json.Unmarshal(msg.Params, &p) != nil {
		return len(working) > 0
	}
	token := string(p.Token)
	switch p.Value.Kind {
	case "begin":
		working[token] = true
	case "end":
		delete(working, token)
	}
	return len(working) > 0
}

// answer replies to a request from the server. Servers wait for these
// answers, so leaving one unanswered can stall the server.
func (c *Client) answer(ctx context.Context, msg message) {
	reply := message{ID: msg.ID}
	switch msg.Method {
	case "workspace/configuration":
		var params struct {
			Items []json.RawMessage `json:"items"`
		}
		_ = json.Unmarshal(msg.Params, &params)
		reply.Result = json.RawMessage("[" + strings.TrimSuffix(strings.Repeat("null,", len(params.Items)), ",") + "]")
	case "workspace/workspaceFolders":
		folders, err := json.Marshal([]map[string]string{{"uri": fileURI(c.root), "name": filepath.Base(c.root)}})
		if err != nil {
			reply.Error = &ResponseError{Code: -32603, Message: err.Error()}
			break
		}
		reply.Result = folders
	case "window/workDoneProgress/create", "client/registerCapability", "client/unregisterCapability", "window/showMessageRequest":
		reply.Result = json.RawMessage("null")
	default:
		reply.Error = &ResponseError{Code: -32601, Message: "method not supported by trail-server"}
	}
	if err := writeMessage(c.stdin, reply); err != nil {
		logging.From(ctx).Warn("lsp.answer_failed", "method", msg.Method, "error", err)
	}
}

func (c *Client) exitError() error {
	if reason := c.exitReason(); reason != "" {
		return fmt.Errorf("%w: %s", errStopped, reason)
	}
	if text := strings.TrimSpace(c.stderr.String()); text != "" {
		return fmt.Errorf("%w: %s", errStopped, lastLine(text))
	}
	return errStopped
}

// exitReason is why a server that keeps it in a log stopped: what its spec
// recognises there, or else what it printed, which names the log.
func (c *Client) exitReason() string {
	exit := c.spec.Exit
	if exit == nil {
		return ""
	}
	printed := c.stdout.String()
	named := exit.Log.FindStringSubmatchIndex(printed)
	if named == nil {
		return ""
	}
	if text, err := os.ReadFile(printed[named[2]:named[3]]); err == nil {
		if cause := exit.Cause.FindSubmatchIndex(text); cause != nil {
			return string(exit.Cause.Expand(nil, []byte(exit.Reason), text, cause))
		}
	}
	return strings.Join(strings.Fields(printed), " ")
}

// column converts at's byte column to the unit the server counts in. Most
// servers count UTF-16 code units unless the client and server agree on
// UTF-8.
func (c *Client) column(file string, at Position) (int, error) {
	if !c.utf16 {
		return at.Column, nil
	}
	src, err := c.readFile(file)
	if err != nil {
		return 0, fmt.Errorf("reading file: %w", err)
	}
	lines := bytes.Split(src, []byte("\n"))
	index := int(at.Line) - 1
	if index < 0 || index >= len(lines) {
		return 0, ErrNoFunction
	}
	line := lines[index]
	if at.Column > len(line) {
		return 0, ErrNoFunction
	}
	units := 0
	for prefix := line[:at.Column]; len(prefix) > 0; {
		r, size := utf8.DecodeRune(prefix)
		units += len(utf16.Encode([]rune{r}))
		prefix = prefix[size:]
	}
	return units, nil
}

// readFile reads a file inside the workspace; os.Root refuses a path that
// would leave it.
func (c *Client) readFile(file string) ([]byte, error) {
	root, err := os.OpenRoot(c.root)
	if err != nil {
		return nil, fmt.Errorf("opening workspace: %w", err)
	}
	f, err := root.Open(filepath.FromSlash(file))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("opening file: %w", err), root.Close())
	}
	src, readErr := io.ReadAll(f)
	if err := errors.Join(readErr, f.Close(), root.Close()); err != nil {
		return nil, fmt.Errorf("reading file: %w", err)
	}
	return src, nil
}

func (c *Client) relative(uri string) (string, error) {
	parsed, err := url.Parse(uri)
	if err != nil {
		return "", fmt.Errorf("parsing uri: %w", err)
	}
	rel, err := filepath.Rel(c.root, filepath.FromSlash(parsed.Path))
	if err != nil {
		return "", fmt.Errorf("relating path to workspace: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errOutsideOfRoot
	}
	return filepath.ToSlash(rel), nil
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

func (p lspPosition) line() core.Line {
	return core.Line(p.Line + 1)
}

func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func rawID(id *json.RawMessage) string {
	if id == nil {
		return ""
	}
	return string(*id)
}

// summary keeps log lines short: progress and logs from a server can be long.
func summary(params json.RawMessage) string {
	const keep = 120
	if len(params) <= keep {
		return string(params)
	}
	return string(params[:keep]) + "..."
}

func lastLine(text string) string {
	lines := strings.Split(text, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// tail keeps the end of what a server writes to stderr.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - stderrTail; over > 0 {
		t.buf = slices.Clone(t.buf[over:])
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// head keeps the start of what a server writes to stdout, which is protocol
// messages unless it failed to start.
type head struct {
	mu  sync.Mutex
	buf []byte
}

func (h *head) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.buf = append(h.buf, p[:min(len(p), stdoutHead-len(h.buf))]...)
	return len(p), nil
}

func (h *head) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return string(h.buf)
}

// buildErrors holds the latest errors reported on each build file, and on the
// folder of each project.
type buildErrors struct {
	mu       sync.Mutex
	byFile   map[string][]string
	byFolder map[string][]string
}

func (b *buildErrors) setFile(file string, found []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.byFile[file] = found
}

func (b *buildErrors) setFolder(folder string, found []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.byFolder[folder] = found
}

func (b *buildErrors) list() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	explained := map[string]bool{}
	for _, file := range slices.Sorted(maps.Keys(b.byFile)) {
		for _, text := range b.byFile[file] {
			out = append(out, file+": "+text)
			explained[path.Dir(file)] = true
		}
	}
	for _, folder := range slices.Sorted(maps.Keys(b.byFolder)) {
		if explained[folder] {
			continue
		}
		for _, text := range b.byFolder[folder] {
			if folder != "." {
				text = folder + ": " + text
			}
			out = append(out, text)
		}
	}
	return out
}
