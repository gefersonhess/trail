package reviewing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// maxImage is the most bytes of a picture that a page is sent: it travels
// between the lines that answer keys.
const maxImage = 4 << 20

// PlacedNote is a note with its lines moved to where its text is now. Gone
// says that the text is no longer in the file; the note then stays as near its
// old line as the file allows, so it can still be read and edited.
type PlacedNote struct {
	store.Note
	Gone bool
}

// Last is the last line it is on.
func (n PlacedNote) Last() int { return max(n.Line, n.EndLine) }

// PlaceNote puts n on the line of its text in lines, its side of the file.
func PlaceNote(n store.Note, lines []string) PlacedNote {
	p := PlacedNote{Note: n}
	was := p.Last()
	now := NearestLine(lines, n.Anchor, was)
	if now == 0 {
		p.Gone = true
		now = min(was, len(lines))
	}
	p.Line = max(n.Line+now-was, min(now, 1))
	if n.EndLine != 0 {
		p.EndLine = now
	}
	return p
}

// SaveNote keeps n with body as its text. An empty body deletes it.
func SaveNote(st *store.ReviewState, n store.Note, body string) {
	i := slices.IndexFunc(st.Notes, func(o store.Note) bool { return o.ID == n.ID })
	n.Body = body
	switch {
	case i < 0 && body != "":
		st.Notes = append(st.Notes, n)
	case i >= 0 && body == "":
		st.Notes = slices.Delete(slices.Clone(st.Notes), i, i+1)
	case i >= 0:
		st.Notes = slices.Clone(st.Notes)
		st.Notes[i].Body = body
	}
}

type notePart struct {
	ID      string     `json:"id"`
	Path    string     `json:"path"`
	Side    store.Side `json:"side"`
	Line    int        `json:"line"`
	EndLine int        `json:"endLine,omitempty"`
	Body    string     `json:"body"`
	Gone    bool       `json:"gone,omitempty"`
}

func (s *Session) notes() []notePart {
	out := []notePart{}
	for _, n := range s.state.Notes {
		p := PlacedNote{Note: n}
		if f := s.shown.files[n.Path]; f != nil {
			p = PlaceNote(n, f.side(n.Side))
		}
		out = append(out, notePart{ID: n.ID, Path: n.Path, Side: n.Side, Line: p.Line, EndLine: p.EndLine, Body: n.Body, Gone: p.Gone})
	}
	return out
}

// writeNote changes the note p names, or writes a new one on p's lines.
func (s *Session) writeNote(ctx context.Context, p notePart) (any, error) {
	body := strings.TrimSpace(p.Body)
	if p.ID != "" {
		return s.changeState(ctx, func(st *store.ReviewState) {
			if slices.ContainsFunc(st.Notes, func(n store.Note) bool { return n.ID == p.ID }) {
				SaveNote(st, store.Note{ID: p.ID}, body)
			}
		})
	}
	_, f, err := s.file(ctx, p.Path)
	if err != nil {
		return nil, err
	}
	n := store.Note{ID: NewCommentID(), Path: p.Path, Side: p.Side, Line: p.Line, Created: time.Now()}
	last := max(p.Line, p.EndLine)
	if last > p.Line {
		n.EndLine = last
	}
	text := f.side(p.Side)
	if p.Line < 1 || last > len(text) {
		return nil, fmt.Errorf("%w: %s has no line %d", ErrAsk, p.Path, last)
	}
	n.Anchor = strings.TrimSpace(text[last-1])
	return s.changeState(ctx, func(st *store.ReviewState) { SaveNote(st, n, body) })
}

// image is a picture of the repository, as the version on screen has it.
func (s *Session) image(ctx context.Context, path string, side store.Side) (any, error) {
	s.mu.Lock()
	v := s.shown
	s.mu.Unlock()
	if v == nil {
		return nil, errNotOpen
	}
	var out protocol.ImageResult
	params := map[string]any{"review": v.Opened.Review, "side": side, "path": path}
	if err := s.conn.Call(ctx, protocol.MethodReviewImage, params, &out); err != nil {
		return nil, errors.New(reason(err))
	}
	if len(out.Data) > maxImage {
		return nil, errors.New("the picture is over 4 MiB")
	}
	return out, nil
}
