package reviewing

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// ErrAsk is a question the session doesn't know or can't read.
var ErrAsk = errors.New("the review doesn't know this question")

// Ask answers a page. docs/sessions.md describes each method.
func (s *Session) Ask(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "lines":
		return ask(params, func(p struct{ Path string }) (any, error) { return s.lines(ctx, p.Path) })
	case "names":
		return ask(params, func(p struct{ Path string }) (any, error) { return s.names(ctx, p.Path) })
	case "hover":
		return ask(params, func(p spotPart) (any, error) { return s.hover(ctx, p) })
	case "definition":
		return ask(params, func(p spotPart) (any, error) { return s.definition(ctx, p) })
	case "seen":
		return ask(params, func(p struct {
			Hunks []string
			Seen  bool
		}) (any, error) {
			return s.changeState(ctx, func(st *store.ReviewState) {
				r := Review{State: *st}
				r.MarkHunks(p.Hunks, p.Seen)
				*st = r.State
			})
		})
	case "place":
		return ask(params, func(p store.Place) (any, error) {
			return s.changeState(ctx, func(st *store.ReviewState) { st.Place = p })
		})
	case "scope":
		return ask(params, func(p struct{ Scope Scope }) (any, error) { return s.changeScope(ctx, p.Scope) })
	case "commits":
		return ask(params, func(p commitRun) (any, error) { return s.changeRun(ctx, p) })
	case "draft":
		return ask(params, func(p draftPart) (any, error) { return s.draft(ctx, p) })
	case "note":
		return ask(params, func(p notePart) (any, error) { return s.writeNote(ctx, p) })
	case "why":
		return ask(params, func(p struct{ Text string }) (any, error) { return s.why(ctx, p.Text) })
	case "image":
		return ask(params, func(p struct {
			Path string
			Side store.Side
		}) (any, error) {
			return s.image(ctx, p.Path, p.Side)
		})
	case "undraft":
		return ask(params, func(p struct{ IDs []string }) (any, error) { return s.undraft(ctx, p.IDs) })
	case "summary":
		return ask(params, func(p struct {
			Verdict store.Verdict
			Body    string
		}) (any, error) {
			return s.summary(ctx, p.Verdict, p.Body)
		})
	case "send":
		return s.send(ctx)
	case "post":
		return ask(params, func(p struct {
			draftPart

			Resolve *bool `json:"resolve"`
		}) (any, error) {
			return s.postNow(ctx, p.draftPart, p.Resolve)
		})
	case "resolve":
		return ask(params, func(p struct {
			Thread   string
			Resolved bool
		}) (any, error) {
			return s.resolve(ctx, p.Thread, p.Resolved)
		})
	case "markdown":
		return s.markdown()
	case "question":
		return ask(params, func(p question) (any, error) { return s.question(ctx, p) })
	case "answered":
		return ask(params, func(p struct {
			ID     string
			Answer string
			Failed bool
		}) (any, error) {
			return s.changeAsked(ctx, p.ID, func(q *store.Asked) { q.Answer, q.Failed = strings.TrimSpace(p.Answer), p.Failed })
		})
	case "deeper":
		return ask(params, func(p struct{ ID string }) (any, error) {
			return s.changeAsked(ctx, p.ID, func(q *store.Asked) { q.Deeper = true })
		})
	case "forget":
		return ask(params, func(p struct{ ID string }) (any, error) { return s.changeAsked(ctx, p.ID, nil) })
	case "chat":
		return s.openChat(ctx)
	case "finding":
		return ask(params, func(p struct {
			ID    string
			State store.FindingState
		}) (any, error) {
			return s.finding(ctx, p.ID, p.State)
		})
	case "settings":
		return ask(params, func(p settingsChange) (any, error) { return s.changeConfig(p.apply) })
	case "allow":
		return s.allow()
	case "refresh":
		s.Refresh()
		return struct{}{}, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrAsk, method)
}

func ask[P any](raw json.RawMessage, answer func(P) (any, error)) (any, error) {
	var params P
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAsk, err)
	}
	return answer(params)
}

var errNotOpen = errors.New("the review isn't open yet")

func (s *Session) changeState(ctx context.Context, change func(*store.ReviewState)) (any, error) {
	var err error
	s.locked(func() {
		if s.shown == nil {
			err = errNotOpen
			return
		}
		s.saw(ctx)
		s.save(ctx, change)
	})
	return struct{}{}, err
}

func (s *Session) changeScope(ctx context.Context, scope Scope) (any, error) {
	var err error
	s.locked(func() {
		switch {
		case s.shown == nil || s.opts.Folder == "":
			err = errNotOpen
		case scope == ScopeBranch && s.folder.Trunk == "":
			err = errors.New("there is no main branch to compare with")
		case scope != ScopeUncommitted && scope != ScopeBranch:
			err = fmt.Errorf("%w: scope %q", ErrAsk, scope)
		default:
			s.scope, s.run = scope, nil
			s.openOther(ctx)
		}
	})
	return struct{}{}, err
}

// file is path's diff in the version on screen.
func (s *Session) file(ctx context.Context, path string) (*version, *file, error) {
	s.mu.Lock()
	v := s.shown
	var f *file
	if v != nil {
		f = v.files[path]
	}
	s.mu.Unlock()
	if v == nil {
		return nil, nil, errNotOpen
	}
	if f != nil {
		return v, f, nil
	}
	diff, err := v.Load(ctx, s.conn, path)
	if err != nil {
		return nil, nil, errors.New(reason(err))
	}
	f = &file{diff: diff, lines: Lines(diff)}
	s.mu.Lock()
	defer s.mu.Unlock()
	v.files[path] = f
	return v, f, nil
}

type (
	linesAnswer struct {
		Review protocol.ReviewID   `json:"review"`
		Engine protocol.DiffEngine `json:"engine"`
		Lines  []linePart          `json:"lines"`
	}
	// linePart has short names since a file has thousands.
	linePart struct {
		Kind    LineKind `json:"k"`
		Old     int      `json:"o,omitempty"`
		New     int      `json:"n,omitempty"`
		Text    string   `json:"t"`
		Row     int      `json:"r"`
		Changed bool     `json:"c,omitempty"`
		Spans   [][2]int `json:"s,omitempty"`
	}
	namesAnswer struct {
		Review protocol.ReviewID   `json:"review"`
		Names  map[string]nameSpot `json:"names"`
		Calls  []callSpot          `json:"calls"`
	}
	nameSpot struct {
		Side store.Side `json:"side"`
		Line int        `json:"line"`
		At   int        `json:"at"`
		End  int        `json:"end"`
	}
	callSpot struct {
		From string `json:"from"`
		To   string `json:"to"`
		Line int    `json:"line"`
		// At is -1 when the line doesn't name the function.
		At  int `json:"at"`
		End int `json:"end"`
	}
)

func (s *Session) lines(ctx context.Context, path string) (any, error) {
	v, f, err := s.file(ctx, path)
	if err != nil {
		return nil, err
	}
	out := linesAnswer{Review: v.Opened.Review, Engine: f.diff.Engine, Lines: make([]linePart, 0, len(f.lines))}
	for _, l := range f.lines {
		part := linePart{Kind: l.Kind, Old: l.Old, New: l.New, Text: l.Text, Row: l.Row, Changed: l.Changed}
		for _, span := range l.Spans {
			part.Spans = append(part.Spans, [2]int{units(l.Text, span[0]), units(l.Text, span[1])})
		}
		out.Lines = append(out.Lines, part)
	}
	return out, nil
}

// names are where path's functions are named and where they call others of the
// review.
func (s *Session) names(ctx context.Context, path string) (any, error) {
	v, f, err := s.file(ctx, path)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := namesAnswer{Review: v.Opened.Review, Names: map[string]nameSpot{}, Calls: []callSpot{}}
	shown := map[string]bool{}
	for _, p := range v.PathList() {
		for _, row := range v.CallRows(p) {
			if row.Kind == NodeRow {
				shown[row.Row.Node] = true
			}
		}
	}
	for id, n := range v.Nodes {
		if n.Path != path {
			continue
		}
		out.Names[id] = nameOf(n, f.diff)
	}
	told := map[callSpot]bool{}
	for _, p := range v.PathList() {
		for _, e := range p.Edges {
			if v.Nodes[e.From].Path != path || !shown[e.To] || e.From == e.To {
				continue
			}
			name := lastPart(v.Nodes[e.To].Short)
			for _, line := range e.Lines {
				text := lineAt(f.diff.NewLines, line)
				spot := callSpot{From: e.From, To: e.To, Line: line, At: CallAt(text, name), End: -1}
				if spot.At >= 0 {
					spot.At, spot.End = units(text, spot.At), units(text, spot.At+len(name))
				}
				if !told[spot] {
					told[spot] = true
					out.Calls = append(out.Calls, spot)
				}
			}
		}
	}
	// As unsigned numbers, a call the line doesn't name goes last.
	slices.SortFunc(out.Calls, func(a, b callSpot) int {
		return cmp.Or(a.Line-b.Line, cmp.Compare(uint(a.At), uint(b.At)), strings.Compare(a.To, b.To))
	})
	return out, nil
}

// nameOf is the line of n that names it, or its first.
func nameOf(n protocol.Node, diff protocol.FileDiffResult) nameSpot {
	side, lines, span := store.SideHead, diff.NewLines, n.Lines
	if n.Status == protocol.NodeDeleted && n.BaseLines != nil {
		side, lines, span = store.SideBase, diff.OldLines, *n.BaseLines
	}
	name := lastPart(n.Short)
	for line := span[0]; line <= span[1]; line++ {
		text := lineAt(lines, line)
		if at := wordAt(text, name); at >= 0 {
			return nameSpot{Side: side, Line: line, At: units(text, at), End: units(text, at+len(name))}
		}
	}
	return nameSpot{Side: side, Line: span[0]}
}

func lastPart(short string) string {
	return short[strings.LastIndex(short, ".")+1:]
}

// CallAt is where text calls name: name( or name[ first, else name alone, or
// -1.
func CallAt(text, name string) int {
	for from := 0; ; {
		at := wordAt(text[from:], name)
		if at < 0 {
			return wordAt(text, name)
		}
		from += at + len(name)
		if rest := strings.TrimLeft(text[from:], " "); rest != "" && (rest[0] == '(' || rest[0] == '[') {
			return from - len(name)
		}
	}
}

// wordAt is where name is a word of text, or -1.
func wordAt(text, name string) int {
	if name == "" {
		return -1
	}
	letter := func(b byte) bool {
		return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
	}
	for from := 0; ; {
		at := strings.Index(text[from:], name)
		if at < 0 {
			return -1
		}
		at += from
		end := at + len(name)
		if (at == 0 || !letter(text[at-1])) && (end == len(text) || !letter(text[end])) {
			return at
		}
		from = end
	}
}

// units is how many UTF-16 units come before the byte at in text: what
// JavaScript counts a string in.
func units(text string, at int) int {
	n := 0
	for _, r := range text[:max(0, min(at, len(text)))] {
		n += utf16.RuneLen(r)
	}
	return n
}
