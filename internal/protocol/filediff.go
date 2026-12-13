package protocol

import (
	"encoding/json"
	"fmt"
)

const MethodReviewFileDiff = "review/fileDiff"

type FileDiffParams struct {
	Review ReviewID
	Path   string
}

func ParseFileDiffParams(raw json.RawMessage) (FileDiffParams, error) {
	var wire struct {
		Review *ReviewID `json:"review"`
		Path   *string   `json:"path"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return FileDiffParams{}, fmt.Errorf("decoding review/fileDiff params: %w", err)
		}
	}
	if wire.Review == nil {
		return FileDiffParams{}, fmt.Errorf("%w: review", errMissingField)
	}
	if wire.Path == nil {
		return FileDiffParams{}, fmt.Errorf("%w: path", errMissingField)
	}
	return FileDiffParams{Review: *wire.Review, Path: *wire.Path}, nil
}

// DiffEngine is what lined up the two versions: difftastic, or git's line
// diff when difftastic isn't installed or can't read the file.
type DiffEngine string

const (
	EngineDifftastic DiffEngine = "difftastic"
	EngineLine       DiffEngine = "line"
)

type FileDiffResult struct {
	Engine     DiffEngine   `json:"engine"`
	OldLines   []string     `json:"oldLines"`
	NewLines   []string     `json:"newLines"`
	Rows       []DiffRow    `json:"rows"`
	OldChanges []LineChange `json:"oldChanges"`
	NewChanges []LineChange `json:"newChanges"`
}

// DiffRow is one row of the side-by-side view: a 1-based line of each
// version, 0 where that side has no line. It goes on the wire as a pair,
// [old, new], with null for 0.
type DiffRow struct {
	Old, New int
}

var (
	_ json.Marshaler   = DiffRow{}
	_ json.Unmarshaler = (*DiffRow)(nil)
)

func (r DiffRow) MarshalJSON() ([]byte, error) {
	side := func(line int) *int {
		if line == 0 {
			return nil
		}
		return &line
	}
	out, err := json.Marshal([2]*int{side(r.Old), side(r.New)})
	if err != nil {
		return nil, fmt.Errorf("encoding diff row: %w", err)
	}
	return out, nil
}

func (r *DiffRow) UnmarshalJSON(data []byte) error {
	var pair [2]*int
	if err := json.Unmarshal(data, &pair); err != nil {
		return fmt.Errorf("decoding diff row: %w", err)
	}
	*r = DiffRow{}
	if pair[0] != nil {
		r.Old = *pair[0]
	}
	if pair[1] != nil {
		r.New = *pair[1]
	}
	return nil
}

// LineChange is a changed line and the byte ranges [start, end) of what
// changed in it.
type LineChange struct {
	Line  int         `json:"line"`
	Spans []ByteRange `json:"spans"`
}

type ByteRange [2]int
