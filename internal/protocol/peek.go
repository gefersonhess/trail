package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"unicode"
)

const MethodReviewPeek = "review/peek"

type PeekParams struct {
	Review ReviewID
	Side   Side
	// Name is the function's name as written, without its qualifier.
	Name string
	// Qualifier is what was written before the name, a package or a type, if
	// anything.
	Qualifier string
	// FromPath is the file the name was read in: it picks the language and
	// ranks nearer definitions first.
	FromPath string
}

var errBadName = errors.New("name must be an identifier: letters, digits and underscores")

func ParsePeekParams(raw json.RawMessage) (PeekParams, error) {
	var wire struct {
		Review    *ReviewID `json:"review"`
		Side      *Side     `json:"side"`
		Name      *string   `json:"name"`
		Qualifier string    `json:"qualifier"`
		FromPath  *string   `json:"fromPath"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return PeekParams{}, fmt.Errorf("decoding review/peek params: %w", err)
		}
	}
	switch {
	case wire.Review == nil:
		return PeekParams{}, fmt.Errorf("%w: review", errMissingField)
	case wire.Side == nil:
		return PeekParams{}, fmt.Errorf("%w: side", errMissingField)
	case wire.Name == nil:
		return PeekParams{}, fmt.Errorf("%w: name", errMissingField)
	case wire.FromPath == nil:
		return PeekParams{}, fmt.Errorf("%w: fromPath", errMissingField)
	}
	if *wire.Side != SideBase && *wire.Side != SideHead {
		return PeekParams{}, fmt.Errorf("side must be %q or %q, not %q", SideBase, SideHead, *wire.Side)
	}
	if !identifier(*wire.Name) {
		return PeekParams{}, errBadName
	}
	return PeekParams{Review: *wire.Review, Side: *wire.Side, Name: *wire.Name, Qualifier: wire.Qualifier, FromPath: *wire.FromPath}, nil
}

func identifier(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// PeekResult is the definitions found, best first. Truncated is true when
// more files held the name than were searched.
type PeekResult struct {
	Definitions []Definition `json:"definitions"`
	Truncated   bool         `json:"truncated"`
}

// Definition is a function and its text. Lines are 1-based and inclusive.
type Definition struct {
	ID      string   `json:"id"`
	Short   string   `json:"short"`
	Package string   `json:"package"`
	Kind    NodeKind `json:"kind"`
	Path    string   `json:"path"`
	Lines   [2]int   `json:"lines"`
	Text    []string `json:"text"`
}
