//go:build integration

package lsp_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/lsp"
)

func TestMain(m *testing.M) {
	if slices.Contains(os.Args, forgetful) {
		serveForgetful()
		return
	}
	if slices.Contains(os.Args, confused) {
		serveConfused()
		return
	}
	goleak.VerifyTestMain(m)
}

var gopls = core.ServerSpec{Command: "gopls"}

func module(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/shop\n\ngo 1.24\n"
	for name, content := range files {
		full := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}
	return dir
}

// at finds the position of name's first occurrence after "func " in src.
func at(t *testing.T, src, name string) lsp.Position {
	t.Helper()
	for i, line := range strings.Split(src, "\n") {
		if !strings.HasPrefix(line, "func ") {
			continue
		}
		if col := strings.Index(line, name+"("); col >= 0 {
			return lsp.Position{Line: core.Line(i + 1), Column: col}
		}
	}
	require.FailNow(t, "no such function", name)
	return lsp.Position{}
}

const svcSource = `package svc

func Create() {
	validate()
	validate()
}

func validate() {}
`

const apiSource = `package api

import "example.com/shop/svc"

func CreateUser() { svc.Create() }

func AdminCreateUser() {
	_ = 1
	svc.Create()
}
`

const testSource = `package svc

import "testing"

func TestCreate(t *testing.T) { Create() }
`

const unicodeSource = `package svc

type Café struct{}

func (café *Café) Brew() {}

func Order() { (&Café{}).Brew() }
`

const storeSource = `package svc

type Saver interface {
	Save() error
}

type Store struct{}

func (s *Store) Save() error { return nil }

func Handle(s Saver) error { return s.Save() }
`

func TestClient_WithGopls(t *testing.T) {
	t.Parallel()
	dir := module(t, map[string]string{
		"svc/svc.go":      svcSource,
		"svc/svc_test.go": testSource,
		"api/users.go":    apiSource,
		"svc/cafe.go":     unicodeSource,
		"svc/store.go":    storeSource,
	})
	ctx := context.Background()
	client, err := lsp.Start(ctx, gopls, dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close(context.Background())) })

	type caller struct {
		File  string
		Name  string
		Line  core.Line
		Calls []core.Line
	}
	summarize := func(callers []lsp.Caller) []caller {
		out := []caller{}
		for _, c := range callers {
			out = append(out, caller{File: c.File, Name: c.Name, Line: c.Line, Calls: c.Calls})
		}
		return out
	}

	tests := []struct {
		name string
		file string
		at   lsp.Position
		want []caller
	}{
		{
			name: "callers across packages, tests included",
			file: "svc/svc.go",
			at:   at(t, svcSource, "Create"),
			want: []caller{
				{File: "api/users.go", Name: "CreateUser", Line: 5, Calls: []core.Line{5}},
				{File: "api/users.go", Name: "AdminCreateUser", Line: 7, Calls: []core.Line{9}},
				{File: "svc/svc_test.go", Name: "TestCreate", Line: 5, Calls: []core.Line{5}},
			},
		},
		{
			name: "two calls from one caller",
			file: "svc/svc.go",
			at:   at(t, svcSource, "validate"),
			want: []caller{{File: "svc/svc.go", Name: "Create", Line: 3, Calls: []core.Line{4, 5}}},
		},
		{
			name: "a method after non-ASCII text on its line",
			file: "svc/cafe.go",
			at:   at(t, unicodeSource, "Brew"),
			want: []caller{{File: "svc/cafe.go", Name: "Order", Line: 7, Calls: []core.Line{7}}},
		},
		{
			name: "nothing calls an entry point",
			file: "api/users.go",
			at:   at(t, apiSource, "CreateUser"),
			want: []caller{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			callers, err := client.IncomingCalls(ctx, tt.file, tt.at)

			require.NoError(t, err)
			assert.ElementsMatch(t, tt.want, summarize(callers))
		})
	}

	t.Run("references to a type, without its declaration", func(t *testing.T) {
		t.Parallel()

		refs, err := client.References(ctx, "svc/cafe.go", lsp.Position{Line: 3, Column: len("type ")})

		require.NoError(t, err)
		assert.Equal(t, []lsp.Reference{{File: "svc/cafe.go", Line: 5}, {File: "svc/cafe.go", Line: 7}}, refs)
	})
	t.Run("references to a function name the lines that call it", func(t *testing.T) {
		t.Parallel()

		refs, err := client.References(ctx, "svc/svc.go", at(t, svcSource, "validate"))

		require.NoError(t, err)
		assert.Equal(t, []lsp.Reference{{File: "svc/svc.go", Line: 4}, {File: "svc/svc.go", Line: 5}}, refs)
	})
	t.Run("a call through an interface is an incoming call of the method behind it", func(t *testing.T) {
		t.Parallel()

		callers, err := client.IncomingCalls(ctx, "svc/store.go", at(t, storeSource, "Save"))

		require.NoError(t, err)
		assert.Equal(t, []caller{{File: "svc/store.go", Name: "Handle", Line: 11, Calls: []core.Line{11}}}, summarize(callers))
	})
	t.Run("what a name is, and where it's declared", func(t *testing.T) {
		t.Parallel()
		call := strings.Index(unicodeSource, "Brew() }")
		line := unicodeSource[strings.LastIndex(unicodeSource[:call], "\n")+1:]
		brew := lsp.Position{Line: 7, Column: strings.Index(line, "Brew")}

		text, err := client.Hover(ctx, "svc/cafe.go", brew)
		require.NoError(t, err)
		found, err := client.Definitions(ctx, "svc/cafe.go", brew)
		require.NoError(t, err)

		assert.Contains(t, text, "func (café *Café) Brew()")
		assert.Equal(t, []lsp.Definition{{File: "svc/cafe.go", At: at(t, unicodeSource, "Brew")}}, found)
	})
	t.Run("a declaration in the standard library", func(t *testing.T) {
		t.Parallel()
		line := "import \"testing\""
		src := testSource[:strings.Index(testSource, "testing.T")]
		require.Contains(t, testSource, line)

		found, err := client.Definitions(ctx, "svc/svc_test.go", lsp.Position{
			Line:   core.Line(strings.Count(src, "\n") + 1),
			Column: len(src) - strings.LastIndex(src, "\n") - 1 + len("testing."),
		})

		require.NoError(t, err)
		require.Len(t, found, 1)
		assert.True(t, found[0].Outside)
		assert.True(t, strings.HasSuffix(found[0].File, "src/testing/testing.go"), found[0].File)
	})
	t.Run("nothing is known about a keyword", func(t *testing.T) {
		t.Parallel()

		text, err := client.Hover(ctx, "svc/svc.go", lsp.Position{Line: 1, Column: 1})
		require.NoError(t, err)
		assert.Empty(t, text)
	})
	t.Run("a position that isn't on a function", func(t *testing.T) {
		t.Parallel()

		_, err := client.IncomingCalls(ctx, "svc/svc.go", lsp.Position{Line: 1, Column: 0})

		require.Error(t, err)
	})
	t.Run("a cancelled request", func(t *testing.T) {
		t.Parallel()
		cancelled, cancel := context.WithCancel(ctx)
		cancel()

		_, err := client.IncomingCalls(cancelled, "svc/svc.go", at(t, svcSource, "Create"))

		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestStart_Failures(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	t.Run("a server that isn't installed", func(t *testing.T) {
		t.Parallel()

		_, err := lsp.Start(context.Background(), core.ServerSpec{Command: "no-such-language-server"}, dir)

		require.ErrorContains(t, err, "finding language server")
	})
	t.Run("a server that exits at once", func(t *testing.T) {
		t.Parallel()

		_, err := lsp.Start(context.Background(), core.ServerSpec{Command: "false"}, dir)

		require.ErrorContains(t, err, "language server stopped")
	})
	t.Run("a server that never answers", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()

		_, err := lsp.Start(ctx, core.ServerSpec{Command: "sleep", Args: []string{"60"}}, dir)

		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

func TestClose_StopsTheServerPolitelyAndIsSafeTwice(t *testing.T) {
	t.Parallel()
	var logs syncBuffer
	ctx := logging.With(context.Background(), slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	client, err := lsp.Start(ctx, gopls, module(t, map[string]string{"a/a.go": "package a\n\nfunc A() {}\n"}))
	require.NoError(t, err)

	started := time.Now()
	require.NoError(t, client.Close(ctx))
	assert.Less(t, time.Since(started), 3*time.Second, "the server should exit on shutdown and exit, not wait to be killed")
	assert.Contains(t, logs.String(), "msg=lsp.sent method=exit")
	assert.NotContains(t, logs.String(), "write_failed")
	require.NoError(t, client.Close(ctx))

	_, err = client.IncomingCalls(context.Background(), "a/a.go", lsp.Position{Line: 3, Column: 5})
	require.ErrorContains(t, err, "language server stopped")
}

// syncBuffer collects log lines written from the client's goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.buf.Write(p)
	if err != nil {
		return n, fmt.Errorf("buffering log: %w", err)
	}
	return n, nil
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestFilesChanged_ReloadsWhatChangedOnDisk(t *testing.T) {
	t.Parallel()
	dir := module(t, map[string]string{"svc/svc.go": svcSource, "api/users.go": apiSource, "api/old.go": "package api\n\nimport \"example.com/shop/svc\"\n\nfunc Old() { svc.Create() }\n"})
	ctx := context.Background()
	client, err := lsp.Start(ctx, gopls, dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close(context.Background())) })
	callers := func() []string {
		t.Helper()
		found, err := client.IncomingCalls(ctx, "svc/svc.go", at(t, svcSource, "Create"))
		require.NoError(t, err)
		names := []string{}
		for _, c := range found {
			names = append(names, c.Name)
		}
		return names
	}
	require.ElementsMatch(t, []string{"CreateUser", "AdminCreateUser", "Old"}, callers())

	require.NoError(t, os.WriteFile(filepath.Join(dir, "api", "new.go"), []byte("package api\n\nimport \"example.com/shop/svc\"\n\nfunc New() { svc.Create() }\n"), 0o644))
	require.NoError(t, os.Remove(filepath.Join(dir, "api", "old.go")))
	require.NoError(t, client.FilesChanged(ctx, []core.PathChange{
		{Path: "api/new.go", Kind: core.PathCreated},
		{Path: "api/old.go", Kind: core.PathDeleted},
	}))

	assert.ElementsMatch(t, []string{"CreateUser", "AdminCreateUser", "New"}, callers())
}

// rust-analyzer applies changed files in the background, so a request sent
// too early only sometimes fails. Moving back and forth several times makes an
// early one all but certain to show.
func TestFilesChanged_WaitsForAServerThatReloadsInTheBackground(t *testing.T) {
	t.Parallel()
	const jobs, moves = 40, 6
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "src"), 0o755))
	write := func(file, content string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.FromSlash(file)), []byte(content), 0o644))
	}
	jobFile := func(i int) string { return fmt.Sprintf("src/job%d.rs", i) }
	// At each move create is one line lower, and the other half of the jobs
	// call it.
	moveTo := func(move int) (changes []core.PathChange, callers []string) {
		t.Helper()
		var lib strings.Builder
		lib.WriteString(strings.Repeat("// moved\n", move) + "pub fn create() {}\n")
		for i := range jobs {
			fmt.Fprintf(&lib, "mod job%d;\n", i)
			body := ""
			if i%2 == move%2 {
				body = "crate::create()"
				callers = append(callers, jobFile(i))
			}
			write(jobFile(i), "pub fn run() { "+body+" }\n")
			changes = append(changes, core.PathChange{Path: jobFile(i), Kind: core.PathChanged})
		}
		write("src/lib.rs", lib.String())
		return append(changes, core.PathChange{Path: "src/lib.rs", Kind: core.PathChanged}), callers
	}
	write("Cargo.toml", "[package]\nname = \"shop\"\nversion = \"0.1.0\"\nedition = \"2021\"\n")
	moveTo(0)
	ctx := context.Background()
	client, err := lsp.Start(ctx, core.ServerSpec{Command: "rust-analyzer"}, dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close(context.Background())) })

	for move := 1; move <= moves; move++ {
		changes, want := moveTo(move)
		require.NoError(t, client.FilesChanged(ctx, changes))

		found, err := client.IncomingCalls(ctx, "src/lib.rs", lsp.Position{Line: core.Line(move + 1), Column: len("pub fn ")})

		require.NoError(t, err, "move %d", move)
		got := []string{}
		for _, c := range found {
			got = append(got, c.File)
		}
		require.ElementsMatch(t, want, got, "move %d", move)
	}
}
