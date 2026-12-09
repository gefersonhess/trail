package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/git"
	"github.com/gefersonhess/trail-server/internal/protocol"
)

const (
	// maxFileBytes bounds what review/file reads and sends in one message.
	// Source a reviewer reads is far smaller; past this it's data or
	// generated code, and a client would stall rendering it.
	maxFileBytes = 16 << 20
	// binarySniff is how much of a file is searched for a NUL byte to call it
	// binary, the same heuristic and length git uses.
	binarySniff = 8000
)

func (s *session) file(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseFileParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	rv, ok := s.reviews.get(params.Review)
	if !ok {
		return nil, protocol.NewError(protocol.ReviewNotFound, "no open review "+string(params.Review))
	}
	at := rv.head
	if params.Side == protocol.SideBase {
		at = rv.mergeBase
	}
	size, err := rv.repo.Stat(ctx, at, params.Path)
	if errors.Is(err, git.ErrFileNotFound) {
		return nil, protocol.NewError(protocol.FileNotFound,
			fmt.Sprintf("no file %s at the review's %s", params.Path, params.Side))
	}
	if err != nil {
		return nil, fmt.Errorf("checking the file: %w", err)
	}
	if size > maxFileBytes {
		return nil, protocol.NewError(protocol.FileTooLarge,
			fmt.Sprintf("%s is %d bytes, over the %d a file may have", params.Path, size, maxFileBytes))
	}
	content, err := rv.repo.ReadFile(ctx, at, params.Path)
	if err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}
	if bytes.IndexByte(content[:min(len(content), binarySniff)], 0) >= 0 {
		return nil, protocol.NewError(protocol.BinaryFile, params.Path+" is binary")
	}
	return window(core.SplitLines(content), params.Lines), nil
}

// window cuts lines to the 1-based, inclusive range asked for. A range past
// the end returns what the file has of it, maybe nothing.
func window(lines []string, want *[2]int) protocol.FileResult {
	if want == nil {
		return protocol.FileResult{Lines: lines, First: 1, Total: len(lines)}
	}
	start := min(want[0]-1, len(lines))
	end := max(start, min(want[1], len(lines)))
	return protocol.FileResult{Lines: lines[start:end], First: want[0], Total: len(lines)}
}
