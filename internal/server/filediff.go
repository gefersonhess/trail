package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/difftastic"
	"github.com/gefersonhess/trail-server/internal/logging"
	"github.com/gefersonhess/trail-server/internal/protocol"
)

func (s *session) fileDiff(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseFileDiffParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	rv, ok := s.reviews.get(params.Review)
	if !ok {
		return nil, protocol.NewError(protocol.ReviewNotFound, "no open review "+string(params.Review))
	}
	i := slices.IndexFunc(rv.files, func(f core.File) bool { return f.Path == params.Path })
	if i < 0 {
		return nil, protocol.NewError(protocol.FileNotInReview,
			fmt.Sprintf("review %s has no file %s", params.Review, params.Path))
	}
	file := rv.files[i]
	if file.Binary {
		return nil, protocol.NewError(protocol.BinaryFile, file.Path+" is binary")
	}
	old, new, err := versions(ctx, rv, file)
	if err != nil {
		return nil, err
	}
	return toFileDiff(diffFile(ctx, file, old, new)), nil
}

func versions(ctx context.Context, rv *review, file core.File) (old, new []byte, err error) {
	if file.Status != core.FileAdded {
		if old, err = rv.repo.ReadFile(ctx, rv.mergeBase, file.OldPath); err != nil {
			return nil, nil, fmt.Errorf("reading the base version: %w", err)
		}
	}
	if file.Status != core.FileDeleted {
		if new, err = rv.repo.ReadFile(ctx, rv.head, file.Path); err != nil {
			return nil, nil, fmt.Errorf("reading the head version: %w", err)
		}
	}
	return old, new, nil
}

// diffFile uses difftastic when the file exists on both sides, and falls back
// to git's line diff when difftastic is missing or can't read the file. An
// added or deleted file has nothing to compare, so the line diff is the whole
// story.
func diffFile(ctx context.Context, file core.File, old, new []byte) core.FileDiff {
	if file.Status == core.FileAdded || file.Status == core.FileDeleted {
		return core.LineDiff(file, old, new)
	}
	d, err := difftastic.Diff(ctx, file, old, new)
	if err != nil {
		logging.From(ctx).Info("diff.line_fallback", "path", file.Path, "reason", err)
		return core.LineDiff(file, old, new)
	}
	return d
}

func toFileDiff(d core.FileDiff) protocol.FileDiffResult {
	rows := make([]protocol.DiffRow, len(d.Rows))
	for i, r := range d.Rows {
		rows[i] = protocol.DiffRow{Old: int(r.Old), New: int(r.New)}
	}
	return protocol.FileDiffResult{
		Engine:     protocol.DiffEngine(d.Engine),
		OldLines:   d.Old,
		NewLines:   d.New,
		Rows:       rows,
		OldChanges: toLineChanges(d.OldChanges),
		NewChanges: toLineChanges(d.NewChanges),
	}
}

func toLineChanges(changes []core.LineChange) []protocol.LineChange {
	out := make([]protocol.LineChange, len(changes))
	for i, c := range changes {
		spans := make([]protocol.ByteRange, len(c.Spans))
		for j, s := range c.Spans {
			spans[j] = protocol.ByteRange{s.Start, s.End}
		}
		out[i] = protocol.LineChange{Line: int(c.Line), Spans: spans}
	}
	return out
}
