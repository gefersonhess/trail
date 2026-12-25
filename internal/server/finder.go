package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/lsp"
)

// lspFinder asks the language server what reaches a node and turns each
// answer, a file and a line, into the function the language finds there:
// callers for a function or method, and the functions mentioning it for a
// type, constant or variable. The walk calls it from one goroutine, so its
// cache needs no lock.
type lspFinder struct {
	client    *lsp.Client
	lang      language
	spec      core.ServerSpec
	head      *os.Root
	functions map[string][]core.Function
	opened    []string
	// outside are files the server has found no function in.
	outside []string
}

var _ core.CallFinder = (*lspFinder)(nil)

// Callers asks again with the file open when the server's build leaves it
// out: a file for another system is in a build gopls loads only then.
func (f *lspFinder) Callers(ctx context.Context, n core.Node) ([]core.Call, error) {
	if slices.Contains(f.outside, n.Path) {
		return nil, core.ErrNotInBuild
	}
	calls, err := f.callers(ctx, n)
	if errors.Is(err, lsp.ErrNotInBuild) && !slices.Contains(f.opened, n.Path) {
		if err := f.client.Open(ctx, n.Path, f.lang.ID()); err != nil {
			return nil, fmt.Errorf("loading another build: %w", err)
		}
		f.opened = append(f.opened, n.Path)
		calls, err = f.callers(ctx, n)
	}
	// jdtls finds nothing in a file outside its project's source folders. The
	// client asks twice before it says so, so the file isn't asked about again.
	if errors.Is(err, lsp.ErrNoFunction) && len(f.spec.BuildFiles) > 0 {
		f.outside = append(f.outside, n.Path)
		return nil, fmt.Errorf("%w: %w", core.ErrNotInBuild, err)
	}
	// rust-analyzer finds nothing at an item whose cfg is off.
	if errors.Is(err, lsp.ErrNotInBuild) || n.Condition != "" && errors.Is(err, lsp.ErrNoFunction) {
		return nil, fmt.Errorf("%w: %w", core.ErrNotInBuild, err)
	}
	return calls, err
}

// close closes the files Callers opened, so the server reads them from disk
// again for the next review.
func (f *lspFinder) close(ctx context.Context) error {
	var errs []error
	for _, file := range f.opened {
		errs = append(errs, f.client.CloseFile(ctx, file))
	}
	return errors.Join(errs...)
}

func (f *lspFinder) callers(ctx context.Context, n core.Node) ([]core.Call, error) {
	// What uses a value a call made isn't what made the call. A changed value
	// still matters to what uses it.
	if n.Runs == core.RunsOnItsOwn && (n.Kind.Callable() || n.Status == core.NodeContext) {
		return nil, nil
	}
	at := lsp.Position{Line: n.NameAt.Line, Column: n.NameAt.Column}
	if !n.Kind.Callable() {
		return f.users(ctx, n, at)
	}
	callers, err := f.client.IncomingCalls(ctx, n.Path, at)
	if err != nil {
		return nil, fmt.Errorf("asking for callers: %w", err)
	}
	calls := make([]core.Call, 0, len(callers))
	for _, c := range callers {
		if !f.lang.Matches(c.File) || len(c.Calls) == 0 {
			continue
		}
		// A call is always inside its caller, while where a server says the
		// caller starts varies: rust-analyzer counts its attributes.
		caller, ok, err := f.declarationAt(c.File, c.Calls[0], func(fn core.Function) bool {
			return fn.Kind.Callable() || fn.Runs != core.RunsWhenCalled
		})
		if err != nil {
			return nil, fmt.Errorf("finding caller: %w", err)
		}
		if !ok {
			logging.From(ctx).Debug("caller.unknown", "path", c.File, "line", c.Line, "name", c.Name)
			continue
		}
		node := contextNode(caller, c.File)
		for _, line := range c.Calls {
			calls = append(calls, core.Call{Caller: node, At: line, Kind: core.EdgeCall})
		}
	}
	return calls, nil
}

// users finds the functions and methods whose code mentions n, one use per
// line. A mention outside any function, such as in another type or a
// package-level var, reaches no code that runs, so it's left out.
func (f *lspFinder) users(ctx context.Context, n core.Node, at lsp.Position) ([]core.Call, error) {
	refs, err := f.client.References(ctx, n.Path, at)
	if err != nil {
		return nil, fmt.Errorf("asking for references: %w", err)
	}
	var uses []core.Call
	for _, r := range refs {
		if !f.lang.Matches(r.File) {
			continue
		}
		user, ok, err := f.declarationAt(r.File, r.Line, func(fn core.Function) bool { return fn.Kind.Callable() })
		if err != nil {
			return nil, fmt.Errorf("finding user: %w", err)
		}
		if !ok {
			logging.From(ctx).Debug("use.outside_functions", "path", r.File, "line", r.Line)
			continue
		}
		uses = append(uses, core.Call{Caller: contextNode(user, r.File), At: r.Line, Kind: core.EdgeUse})
	}
	return uses, nil
}

// declarationAt finds the first of the declarations that runs accepts around
// line in file, reading and parsing each file once.
func (f *lspFinder) declarationAt(file string, line core.Line, runs func(core.Function) bool) (core.Function, bool, error) {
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
		if runs(fn) && fn.Start <= line && line <= fn.End {
			return fn, true, nil
		}
	}
	return core.Function{}, false, nil
}

func contextNode(fn core.Function, path string) core.Node {
	return core.Node{
		ID:        fn.ID,
		Short:     fn.Short,
		Package:   fn.Package,
		Kind:      fn.Kind,
		Path:      path,
		Test:      fn.Test,
		Start:     fn.Start,
		End:       fn.End,
		NameAt:    fn.NameAt,
		Runs:      fn.Runs,
		Condition: fn.Condition,
		Status:    core.NodeContext,
	}
}
