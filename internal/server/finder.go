package server

import (
	"context"
	"fmt"
	"io/fs"
	"os"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/logging"
	"github.com/gefersonhess/trail-server/internal/lsp"
)

// lspFinder asks the language server for callers and turns each answer, a
// file and a line, into the node the language finds there. The walk calls it
// from one goroutine, so its cache needs no lock.
type lspFinder struct {
	client    *lsp.Client
	lang      language
	head      *os.Root
	functions map[string][]core.Function
}

var _ core.CallFinder = (*lspFinder)(nil)

func (f *lspFinder) Callers(ctx context.Context, fn core.Node) ([]core.Call, error) {
	callers, err := f.client.IncomingCalls(ctx, fn.Path, lsp.Position{Line: fn.NameAt.Line, Column: fn.NameAt.Column})
	if err != nil {
		return nil, fmt.Errorf("asking for callers: %w", err)
	}
	calls := make([]core.Call, 0, len(callers))
	for _, c := range callers {
		if !f.lang.Matches(c.File) || len(c.Calls) == 0 {
			continue
		}
		caller, ok, err := f.functionAt(c.File, c.Line)
		if err != nil {
			return nil, fmt.Errorf("finding caller: %w", err)
		}
		if !ok {
			logging.From(ctx).Debug("caller.unknown", "path", c.File, "line", c.Line, "name", c.Name)
			continue
		}
		node := contextNode(caller, c.File)
		for _, at := range c.Calls {
			calls = append(calls, core.Call{Caller: node, At: at, Source: core.EdgeLSP})
		}
	}
	return calls, nil
}

// functionAt finds the function declared around line in file, reading and
// parsing each file once.
func (f *lspFinder) functionAt(file string, line core.Line) (core.Function, bool, error) {
	if f.functions == nil {
		f.functions = map[string][]core.Function{}
	}
	functions, ok := f.functions[file]
	if !ok {
		src, err := fs.ReadFile(f.head.FS(), file)
		if err != nil {
			return core.Function{}, false, fmt.Errorf("reading caller's file: %w", err)
		}
		functions, err = f.lang.Functions(file, src)
		if err != nil {
			return core.Function{}, false, fmt.Errorf("parsing caller's file: %w", err)
		}
		f.functions[file] = functions
	}
	for _, fn := range functions {
		if fn.Kind.Callable() && fn.Start <= line && line <= fn.End {
			return fn, true, nil
		}
	}
	return core.Function{}, false, nil
}

// nameIndex reads every file of the language in the head into a name index.
func nameIndex(ctx context.Context, lang language, head fs.FS) (*core.NameIndex, error) {
	var files []core.IndexedFile
	err := fs.WalkDir(head, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walking the head: %w", err)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("indexing stopped: %w", ctxErr)
		}
		if entry.IsDir() || !lang.Matches(file) {
			return nil
		}
		src, err := fs.ReadFile(head, file)
		if err != nil {
			return fmt.Errorf("reading file: %w", err)
		}
		functions, err := lang.Functions(file, src)
		if err != nil {
			return fmt.Errorf("parsing file: %w", err)
		}
		sites, err := lang.CallSites(file, src)
		if err != nil {
			return fmt.Errorf("reading calls: %w", err)
		}
		files = append(files, core.IndexedFile{Path: file, Functions: functions, Calls: sites})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("indexing names: %w", err)
	}
	return core.NewNameIndex(files), nil
}

func contextNode(fn core.Function, path string) core.Node {
	return core.Node{
		ID:      fn.ID,
		Short:   fn.Short,
		Package: fn.Package,
		Kind:    fn.Kind,
		Path:    path,
		Start:   fn.Start,
		End:     fn.End,
		NameAt:  fn.NameAt,
		Status:  core.NodeContext,
	}
}
