package reviewing

import (
	"context"
	"errors"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// Spot is a place in a file of the review. Column counts bytes from the start
// of the line.
type Spot struct {
	Path   string
	Side   store.Side
	Line   int
	Column int
}

// Declared is where a name is declared. A Library's Path only says what to
// call the file, and Text is all of it, or nil when trail doesn't read it.
type Declared struct {
	Spot

	Library bool
	Text    []string
}

// Hover is what the language server says about the name at at, as markdown, or
// empty.
func (r *Review) Hover(ctx context.Context, conn *Conn, at Spot) (string, error) {
	var out protocol.HoverResult
	err := r.lookUp(ctx, conn, protocol.MethodReviewHover, at, &out)
	return out.Text, err
}

// Declarations is where the name at at is declared, none when the language
// server knows nothing there.
func (r *Review) Declarations(ctx context.Context, conn *Conn, at Spot) ([]Declared, error) {
	var out protocol.DefinitionResult
	if err := r.lookUp(ctx, conn, protocol.MethodReviewDefinition, at, &out); err != nil {
		return nil, err
	}
	found := make([]Declared, len(out.Places))
	for i, p := range out.Places {
		spot := Spot{Path: p.Path, Side: at.Side, Line: p.Line, Column: p.Column}
		if at.Side == store.SideBase && !p.Outside {
			for _, f := range r.Files {
				if f.OldPath == p.Path {
					spot.Path = f.Path
				}
			}
		}
		found[i] = Declared{Spot: spot, Library: p.Outside, Text: p.Text}
	}
	return found, nil
}

func (r *Review) lookUp(ctx context.Context, conn *Conn, method string, at Spot, out any) error {
	if r.Opened == nil {
		return errors.New("the review isn't open")
	}
	path := at.Path
	if old := r.Files[path].OldPath; at.Side == store.SideBase && old != "" {
		path = old
	}
	return conn.Call(ctx, method, map[string]any{
		"review": r.Opened.Review, "side": at.Side, "path": path, "line": at.Line, "column": at.Column,
	}, out)
}

type (
	// spotPart is a Spot with its column as the page counts it.
	spotPart struct {
		Path string     `json:"path"`
		Side store.Side `json:"side"`
		Line int        `json:"line"`
		At   int        `json:"at"`
	}
	hoverAnswer struct {
		Text string `json:"text"`
	}
	definitionAnswer struct {
		Places []placePart `json:"places"`
	}
	placePart struct {
		spotPart

		Library bool     `json:"library,omitempty"`
		Text    []string `json:"text,omitempty"`
	}
)

func (s *Session) hover(ctx context.Context, p spotPart) (any, error) {
	v, spot, err := s.spot(ctx, p)
	if err != nil {
		return nil, err
	}
	text, err := v.Hover(ctx, s.conn, spot)
	if err != nil {
		return nil, errors.New(reason(err))
	}
	return hoverAnswer{Text: text}, nil
}

func (s *Session) definition(ctx context.Context, p spotPart) (any, error) {
	v, spot, err := s.spot(ctx, p)
	if err != nil {
		return nil, err
	}
	found, err := v.Declarations(ctx, s.conn, spot)
	if err != nil {
		return nil, errors.New(reason(err))
	}
	out := definitionAnswer{Places: make([]placePart, len(found))}
	for i, d := range found {
		text := lineAt(d.Text, d.Line)
		if !d.Library {
			_, f, err := s.file(ctx, d.Path)
			if err != nil {
				return nil, err
			}
			text = lineOn(f.diff, d.Side, d.Line)
		}
		out.Places[i] = placePart{
			spotPart: spotPart{Path: d.Path, Side: d.Side, Line: d.Line, At: units(text, d.Column)},
			Library:  d.Library, Text: d.Text,
		}
	}
	return out, nil
}

func (s *Session) spot(ctx context.Context, p spotPart) (*version, Spot, error) {
	v, f, err := s.file(ctx, p.Path)
	if err != nil {
		return nil, Spot{}, err
	}
	return v, Spot{Path: p.Path, Side: p.Side, Line: p.Line, Column: bytesIn(lineOn(f.diff, p.Side, p.Line), p.At)}, nil
}

func lineOn(diff protocol.FileDiffResult, side store.Side, line int) string {
	if side == store.SideBase {
		return lineAt(diff.OldLines, line)
	}
	return lineAt(diff.NewLines, line)
}

// bytesIn undoes units.
func bytesIn(text string, at int) int {
	for i, r := range text {
		if at <= 0 {
			return i
		}
		at--
		if r > 0xFFFF {
			at--
		}
	}
	return len(text)
}
