package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
)

const MethodReviewFile = "review/file"

// Side is a version of the review: the base is the merge base, as in every
// method, not base as it is now.
type Side string

const (
	SideBase Side = "base"
	SideHead Side = "head"
)

type FileParams struct {
	Review ReviewID
	Side   Side
	Path   string
	// Lines is the 1-based, inclusive range to return, or nil for the whole
	// file.
	Lines *[2]int
}

var errBadLines = errors.New("lines must be [first, last] with 1 <= first <= last")

func ParseFileParams(raw json.RawMessage) (FileParams, error) {
	var wire struct {
		Review *ReviewID `json:"review"`
		Side   *Side     `json:"side"`
		Path   *string   `json:"path"`
		Lines  *[2]int   `json:"lines"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return FileParams{}, fmt.Errorf("decoding review/file params: %w", err)
		}
	}
	switch {
	case wire.Review == nil:
		return FileParams{}, fmt.Errorf("%w: review", errMissingField)
	case wire.Side == nil:
		return FileParams{}, fmt.Errorf("%w: side", errMissingField)
	case wire.Path == nil:
		return FileParams{}, fmt.Errorf("%w: path", errMissingField)
	}
	if *wire.Side != SideBase && *wire.Side != SideHead {
		return FileParams{}, fmt.Errorf("side must be %q or %q, not %q", SideBase, SideHead, *wire.Side)
	}
	if l := wire.Lines; l != nil && (l[0] < 1 || l[1] < l[0]) {
		return FileParams{}, errBadLines
	}
	return FileParams{Review: *wire.Review, Side: *wire.Side, Path: *wire.Path, Lines: wire.Lines}, nil
}

// FileResult is a file's lines, or the range of them asked for. First is the
// number of the first line returned; Total is how many lines the file has.
type FileResult struct {
	Lines []string `json:"lines"`
	First int      `json:"first"`
	Total int      `json:"total"`
}
