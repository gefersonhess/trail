package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/lsp"
	"github.com/gefersonhess/trail/internal/protocol"
)

// lookupTimeout is how long a running server has for one lookup. Until it
// answers, its workspace can't move to another review's head.
const lookupTimeout = 20 * time.Second

func (s *session) hover(ctx context.Context, raw json.RawMessage) (any, error) {
	result := protocol.HoverResult{}
	err := s.lookUp(ctx, raw, func(ctx context.Context, client *lsp.Client, file string, at lsp.Position, _ core.ServerSpec) error {
		text, err := client.Hover(ctx, file, at)
		result.Text = text
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *session) definition(ctx context.Context, raw json.RawMessage) (any, error) {
	result := protocol.DefinitionResult{Places: []protocol.Place{}}
	err := s.lookUp(ctx, raw, func(ctx context.Context, client *lsp.Client, file string, at lsp.Position, spec core.ServerSpec) error {
		found, err := client.Definitions(ctx, file, at)
		for _, d := range found {
			place := protocol.Place{Path: d.File, Outside: d.Outside, Line: int(d.At.Line), Column: d.At.Column}
			if d.Outside {
				place.Path, place.Text = library(spec, d.File)
			}
			result.Places = append(result.Places, place)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// lookUp asks a language server about the place raw names. A file the
// server's build leaves out is opened for the question, as the walk does.
func (s *session) lookUp(ctx context.Context, raw json.RawMessage,
	ask func(ctx context.Context, client *lsp.Client, file string, at lsp.Position, spec core.ServerSpec) error,
) error {
	params, err := protocol.ParseSymbolParams(raw)
	if err != nil {
		return protocol.NewError(protocol.InvalidParams, err.Error())
	}
	rv, err := s.review(ctx, params.Review)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(rv.languages, func(l language) bool { return l.Matches(params.Path) })
	if i < 0 {
		return protocol.NewError(protocol.InvalidParams, "no language of the review reads "+params.Path)
	}
	lang := rv.languages[i]
	if params.Side == protocol.SideBase {
		rv = &review{repo: rv.repo, head: rv.mergeBase, mergeBase: rv.mergeBase, runBuild: rv.runBuild}
	}
	spec := rv.server(lang)
	if spec.Command == "" {
		return protocol.NewError(protocol.LanguageServerFailed,
			"looking up "+lang.ID()+" code needs run_build on, since its language server runs the repository's build")
	}
	at := lsp.Position{Line: core.Line(params.Line), Column: params.Column}
	err = s.server.servers.look(ctx, rv, lang, func(client *lsp.Client) (err error) {
		ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
		defer cancel()
		err = ask(ctx, client, params.Path, at, spec)
		if !errors.Is(err, lsp.ErrNotInBuild) {
			return err
		}
		if err := client.Open(ctx, params.Path, lang.ID()); err != nil {
			return fmt.Errorf("loading another build: %w", err)
		}
		defer func() { err = errors.Join(err, client.CloseFile(context.WithoutCancel(ctx), params.Path)) }()
		return ask(ctx, client, params.Path, at, spec)
	})
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("looking up a name: %w", err)
	case errors.Is(err, lsp.ErrNoFunction), errors.Is(err, os.ErrNotExist):
		return protocol.NewError(protocol.FileNotFound,
			fmt.Sprintf("%s has no such place at the review's %s", params.Path, params.Side))
	}
	reason := err.Error()
	if errors.Is(err, lsp.ErrNotInBuild) {
		reason = fmt.Sprintf("%s doesn't read %s: its build conditions leave it out", spec.Command, params.Path)
	}
	return protocol.NewError(protocol.LanguageServerFailed, reason)
}

// library is what to call a file outside the repository, and its lines. Only
// a library's file is read: a repository can have its language server answer
// with any file of this machine, such as through a replace in go.mod.
func library(spec core.ServerSpec, file string) (name string, text []string) {
	if file == "" {
		return "", nil
	}
	if spec.Libraries == nil {
		return filepath.Base(file), nil
	}
	for _, folder := range spec.Libraries() {
		if rel, err := filepath.Rel(folder, file); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel), linesIn(folder, rel)
		}
	}
	return filepath.Base(file), nil
}

// linesIn reads a file of folder; os.Root refuses a link that leaves it.
func linesIn(folder, file string) []string {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(file)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	src, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil || len(src) > maxFileBytes {
		return nil
	}
	return core.SplitLines(src)
}
