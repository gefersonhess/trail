package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/git"
	"github.com/gefersonhess/trail/internal/protocol"
)

// markSince says, for each file and node of a review, what changed since the
// previous head: a file by its content, a node by its declaration's text, so
// a rebase in between doesn't count (ADR 0018).
func markSince(ctx context.Context, rv *review, prev core.Commit, languages []language, result *protocol.OpenResult) error {
	byFile := map[string][]int{}
	for i, n := range result.Nodes {
		byFile[n.Path] = append(byFile[n.Path], i)
	}
	for i, f := range result.Files {
		path := f.Path
		if f.Status == protocol.FileDeleted && f.OldPath != "" {
			path = f.OldPath
		}
		before, err := readAt(ctx, rv, prev, path)
		if err != nil {
			return err
		}
		var after []byte
		if f.Status != protocol.FileDeleted {
			if after, err = readAt(ctx, rv, rv.head, f.Path); err != nil {
				return err
			}
		}
		switch {
		case before == nil:
			result.Files[i].Since = protocol.SinceNew
		case f.Status != protocol.FileDeleted && bytes.Equal(before, after):
			result.Files[i].Since = protocol.SinceUnchanged
		default:
			result.Files[i].Since = protocol.SinceChanged
		}
		var lang language
		for _, l := range languages {
			if l.Matches(path) {
				lang = l
				break
			}
		}
		var prevFns map[core.NodeID][]byte
		if lang != nil && before != nil {
			fns, err := lang.Functions(path, before)
			if err == nil {
				prevFns = texts(before, fns)
			}
		}
		for _, idx := range byFile[f.Path] {
			n := &result.Nodes[idx]
			old, existed := prevFns[core.NodeID(n.ID)]
			switch {
			case n.Status == protocol.NodeDeleted && existed:
				n.Since = protocol.SinceChanged
			case n.Status == protocol.NodeDeleted:
				n.Since = protocol.SinceUnchanged
			case !existed:
				n.Since = protocol.SinceNew
			case bytes.Equal(old, lineRange(after, n.Lines[0], n.Lines[1])):
				n.Since = protocol.SinceUnchanged
			default:
				n.Since = protocol.SinceChanged
			}
		}
	}
	return nil
}

// readAt reads a file at a commit, or nil when it isn't there.
func readAt(ctx context.Context, rv *review, at core.Commit, path string) ([]byte, error) {
	if _, err := rv.repo.Stat(ctx, at, path); errors.Is(err, git.ErrFileNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("checking a file since the previous review: %w", err)
	}
	src, err := rv.repo.ReadFile(ctx, at, path)
	if err != nil {
		return nil, fmt.Errorf("reading a file since the previous review: %w", err)
	}
	return src, nil
}

func texts(src []byte, fns []core.Function) map[core.NodeID][]byte {
	out := make(map[core.NodeID][]byte, len(fns))
	for _, f := range fns {
		out[f.ID] = lineRange(src, int(f.Start), int(f.End))
	}
	return out
}

// lineRange is the 1-based, inclusive run of lines of src.
func lineRange(src []byte, first, last int) []byte {
	all := strings.SplitAfter(string(src), "\n")
	if first < 1 || first > len(all) {
		return nil
	}
	return []byte(strings.Join(all[first-1:min(last, len(all))], ""))
}
