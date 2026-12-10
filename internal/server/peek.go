package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/logging"
	"github.com/gefersonhess/trail-server/internal/protocol"
)

// maxPeekFiles bounds how many files one peek parses. A common name such as
// New or String is in hundreds of files, and the reader wants the nearest
// few, so the files nearest fromPath are kept.
const maxPeekFiles = 300

var errPeekNoText = errors.New("a definition's file wasn't read")

func (s *session) peek(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParsePeekParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	rv, ok := s.reviews.get(params.Review)
	if !ok {
		return nil, protocol.NewError(protocol.ReviewNotFound, "no open review "+string(params.Review))
	}
	i := slices.IndexFunc(rv.languages, func(l language) bool { return l.Matches(params.FromPath) })
	if i < 0 {
		return nil, protocol.NewError(protocol.InvalidParams, "no language of the review reads "+params.FromPath)
	}
	lang := rv.languages[i]
	at := rv.head
	if params.Side == protocol.SideBase {
		at = rv.mergeBase
	}

	found, err := rv.repo.FilesContaining(ctx, at, params.Name)
	if err != nil {
		return nil, fmt.Errorf("searching for the name: %w", err)
	}
	files := slices.DeleteFunc(found, func(f string) bool { return !lang.Matches(f) })
	slices.SortStableFunc(files, nearest(params.FromPath))
	truncated := len(files) > maxPeekFiles
	files = files[:min(len(files), maxPeekFiles)]

	var defs []core.Definition
	text := map[string][]string{}
	for _, file := range files {
		src, err := rv.repo.ReadFile(ctx, at, file)
		if err != nil {
			return nil, fmt.Errorf("reading a file: %w", err)
		}
		fns, err := lang.Functions(file, src)
		if err != nil {
			logging.From(ctx).Debug("peek.unparsed", "path", file, "error", err)
			continue
		}
		text[file] = core.SplitLines(src)
		for _, fn := range fns {
			defs = append(defs, core.Definition{Function: fn, Path: file})
		}
	}

	ranked := core.RankDefinitions(defs, params.Name, params.Qualifier, params.FromPath)
	result := protocol.PeekResult{Definitions: make([]protocol.Definition, len(ranked)), Truncated: truncated}
	for i, d := range ranked {
		lines, ok := text[d.Path]
		if !ok {
			return nil, fmt.Errorf("finding a definition's text: %w", errPeekNoText)
		}
		start, end := min(int(d.Start)-1, len(lines)), min(int(d.End), len(lines))
		result.Definitions[i] = protocol.Definition{
			ID:      string(d.ID),
			Short:   d.Short,
			Package: d.Package,
			Kind:    nodeKind(d.Kind),
			Path:    d.Path,
			Lines:   [2]int{int(d.Start), int(d.End)},
			Text:    lines[start:max(start, end)],
		}
	}
	return result, nil
}

// nearest orders files: from itself first, then its directory, then the
// rest by path.
func nearest(from string) func(a, b string) int {
	rank := func(f string) int {
		switch {
		case f == from:
			return 0
		case path.Dir(f) == path.Dir(from):
			return 1
		default:
			return 2
		}
	}
	return func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b))
	}
}
