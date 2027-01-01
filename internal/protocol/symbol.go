package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
)

const (
	MethodReviewHover      = "review/hover"
	MethodReviewDefinition = "review/definition"
)

// SymbolParams name a place in the code: a 1-based line, and a column in
// bytes from its start.
type SymbolParams struct {
	Review ReviewID
	Side   Side
	Path   string
	Line   int
	Column int
}

var errBadPlace = errors.New("line must be 1 or more, and column 0 or more")

// ParseSymbolParams reads the params review/hover and review/definition share.
func ParseSymbolParams(raw json.RawMessage) (SymbolParams, error) {
	var wire struct {
		Review *ReviewID `json:"review"`
		Side   *Side     `json:"side"`
		Path   *string   `json:"path"`
		Line   *int      `json:"line"`
		Column *int      `json:"column"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return SymbolParams{}, fmt.Errorf("decoding the params: %w", err)
		}
	}
	switch {
	case wire.Review == nil:
		return SymbolParams{}, fmt.Errorf("%w: review", errMissingField)
	case wire.Side == nil:
		return SymbolParams{}, fmt.Errorf("%w: side", errMissingField)
	case wire.Path == nil:
		return SymbolParams{}, fmt.Errorf("%w: path", errMissingField)
	case wire.Line == nil:
		return SymbolParams{}, fmt.Errorf("%w: line", errMissingField)
	case wire.Column == nil:
		return SymbolParams{}, fmt.Errorf("%w: column", errMissingField)
	}
	if *wire.Side != SideBase && *wire.Side != SideHead {
		return SymbolParams{}, fmt.Errorf("side must be %q or %q, not %q", SideBase, SideHead, *wire.Side)
	}
	if *wire.Line < 1 || *wire.Column < 0 {
		return SymbolParams{}, errBadPlace
	}
	return SymbolParams{Review: *wire.Review, Side: *wire.Side, Path: *wire.Path, Line: *wire.Line, Column: *wire.Column}, nil
}

// HoverResult is what the language server says about a name, as markdown.
// Text is empty when it says nothing.
type HoverResult struct {
	Text string `json:"text"`
}

type DefinitionResult struct {
	Places []Place `json:"places"`
}

// Place is where a name is declared. Path is a file at the side asked about.
// With Outside it's in a library instead: Path is for showing, and Text is
// the whole file, or null when trail doesn't read it.
type Place struct {
	Path    string   `json:"path"`
	Outside bool     `json:"outside"`
	Line    int      `json:"line"`
	Column  int      `json:"column"`
	Text    []string `json:"text"`
}
