package reviewing

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
)

// sendWithin is how long GitHub gets to take a review, also once the page
// that sent it is gone.
const sendWithin = time.Minute

var (
	errNoPull   = errors.New("only the review of a pull request goes to GitHub")
	errSending  = errors.New("wait for GitHub to take the last one")
	errNothing  = errors.New("there is nothing to send yet: write a comment, or approve")
	errNoThread = errors.New("GitHub doesn't have this thread any more")
	errEmpty    = errors.New("the comment is empty")
)

type (
	threadsPart struct {
		Viewer  string       `json:"viewer"`
		Threads []threadPart `json:"threads"`
	}
	threadPart struct {
		ID       string        `json:"id"`
		Path     string        `json:"path"`
		Line     int           `json:"line,omitempty"`
		Resolved bool          `json:"resolved,omitempty"`
		Outdated bool          `json:"outdated,omitempty"`
		Comments []commentPart `json:"comments"`
	}
	commentPart struct {
		ID     int64     `json:"id"`
		URL    string    `json:"url"`
		Author string    `json:"author"`
		Body   string    `json:"body"`
		At     time.Time `json:"at"`
	}
	draftsPart struct {
		Drafts  []draftPart   `json:"drafts"`
		Verdict store.Verdict `json:"verdict"`
		Body    string        `json:"body"`
		Sending bool          `json:"sending"`
		// Reviewed says a review was sent at the commit on screen.
		Reviewed bool `json:"reviewed"`
	}
	draftPart struct {
		ID      string            `json:"id"`
		Path    string            `json:"path"`
		Side    store.Side        `json:"side"`
		Line    int               `json:"line"`
		EndLine int               `json:"endLine,omitempty"`
		Kind    store.CommentKind `json:"kind"`
		Body    string            `json:"body"`
		// Thread is the thread a reply answers.
		Thread  string `json:"thread,omitempty"`
		LeftOut bool   `json:"leftOut,omitempty"`
		// Adrift is a draft whose line's text is gone from the file.
		Adrift bool `json:"adrift,omitempty"`
		// Finding is the agent's finding it is made from.
		Finding string `json:"finding,omitempty"`
	}
)

func (s *Session) threads() threadsPart {
	out := threadsPart{Viewer: s.viewer, Threads: []threadPart{}}
	if s.pull == nil {
		return out
	}
	for _, t := range s.pull.Threads {
		line := t.Line
		if s.isOlder() {
			line = 0
		}
		part := threadPart{ID: t.ID, Path: t.Path, Line: line, Resolved: t.Resolved, Outdated: t.Outdated, Comments: []commentPart{}}
		for _, c := range t.Comments {
			part.Comments = append(part.Comments, commentPart{ID: c.ID, URL: c.URL, Author: c.Author, Body: c.Body, At: c.CreatedAt})
		}
		out.Threads = append(out.Threads, part)
	}
	return out
}

func (s *Session) drafts() draftsPart {
	out := draftsPart{
		Drafts: []draftPart{}, Verdict: VerdictOf(s.state), Body: s.state.Body, Sending: s.sending,
		Reviewed: s.state.ReviewedHead != "" && s.state.ReviewedHead == s.shown.Opened.Commits.Head,
	}
	for _, i := range Unsent(s.state.Comments) {
		c := s.state.Comments[i]
		out.Drafts = append(out.Drafts, draftPart{
			ID: c.ID, Path: c.Path, Side: c.Side, Line: c.Line, EndLine: c.EndLine, Kind: c.Kind, Body: c.Body,
			Thread: ThreadOf(c.ReplyTo), LeftOut: c.Unselected, Adrift: s.adrift[c.ID],
		})
	}
	return out
}

// place moves the drafts on path to where their text is in f, nil when the
// file is gone.
func (s *Session) place(ctx context.Context, path string, f *file) {
	var text func(store.Side) []string
	if f != nil {
		text = f.side
	}
	_, moved := placeAI(s.state.AI, path, text)
	if PlaceComments(slices.Clone(s.state.Comments), s.adrift, path, text) || moved {
		s.save(ctx, func(st *store.ReviewState) {
			PlaceComments(st.Comments, s.adrift, path, text)
			st.AI, _ = placeAI(st.AI, path, text)
		})
	}
}

func (f *file) side(side store.Side) []string {
	if side == store.SideBase {
		return f.diff.OldLines
	}
	return f.diff.NewLines
}

// draftPaths are the files with drafts and notes that follow their line's text.
func (s *Session) draftPaths() []string {
	paths := map[string]bool{}
	for _, c := range s.state.Comments {
		if Follows(c) {
			paths[c.Path] = true
		}
	}
	for _, c := range anchored(s.state.AI) {
		paths[c.Path] = true
	}
	for _, n := range s.state.Notes {
		paths[n.Path] = true
	}
	return slices.Sorted(maps.Keys(paths))
}

// placeAll puts every draft on its line in the version on screen.
func (s *Session) placeAll(ctx context.Context) {
	s.mu.Lock()
	paths := s.draftPaths()
	s.mu.Unlock()
	for _, path := range paths {
		v, f, err := s.file(ctx, path)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			f = nil
		}
		s.locked(func() {
			if err != nil || v == s.shown {
				s.place(ctx, path, f)
			}
		})
	}
}

func (s *Session) thread(id string) (forge.Thread, error) {
	if s.pull != nil {
		for _, t := range s.pull.Threads {
			if t.ID == id && len(t.Comments) > 0 {
				return t, nil
			}
		}
	}
	return forge.Thread{}, errNoThread
}

// comment is p as the reviewer's comment, with what the store has of it.
func (s *Session) comment(ctx context.Context, p draftPart) (store.Comment, error) {
	body := strings.TrimSpace(p.Body)
	if body == "" {
		return store.Comment{}, errEmpty
	}
	if !slices.Contains([]store.CommentKind{store.KindBlocking, store.KindQuestion, store.KindNit, store.KindNote}, p.Kind) {
		return store.Comment{}, fmt.Errorf("%w: kind %q", ErrAsk, p.Kind)
	}
	s.mu.Lock()
	at := slices.IndexFunc(s.state.Comments, func(c store.Comment) bool { return c.ID == p.ID && !c.Sent })
	c := store.Comment{ID: NewCommentID(), Created: time.Now(), Finding: p.Finding}
	if at >= 0 {
		c = s.state.Comments[at]
	}
	var thread forge.Thread
	var err error
	if p.Thread != "" && at < 0 {
		thread, err = s.thread(p.Thread)
	}
	s.mu.Unlock()
	c.Kind, c.Unselected = p.Kind, p.LeftOut
	switch {
	case err != nil:
		return store.Comment{}, err
	case at >= 0:
	case p.Thread != "":
		c.Path, c.Side, c.Line, c.Kind, c.ReplyTo = thread.Path, store.SideHead, thread.Line, store.KindNote, ReplyTo(thread)
	default:
		c.Path, c.Side, c.Line = p.Path, p.Side, p.Line
		if p.EndLine > p.Line {
			c.EndLine = p.EndLine
		}
	}
	if c.ReplyTo != "" {
		return Written(c, body, nil), nil
	}
	_, f, err := s.file(ctx, c.Path)
	if err != nil {
		return store.Comment{}, err
	}
	text, last := f.side(c.Side), max(c.Line, c.EndLine)
	if c.Anchor == "" {
		if c.Line < 1 || last > len(text) {
			return store.Comment{}, fmt.Errorf("%w: %s has no line %d", ErrAsk, c.Path, last)
		}
		c.Anchor = strings.TrimSpace(text[last-1])
	}
	return Written(c, body, Covered(c, f.diff.NewLines)), nil
}

// keep writes c over the draft with its id, or adds it.
func keep(st *store.ReviewState, c store.Comment) {
	if c.Finding != "" {
		markFinding(st, c.Finding, store.FindingKept)
	}
	if i := slices.IndexFunc(st.Comments, func(o store.Comment) bool { return o.ID == c.ID }); i >= 0 {
		st.Comments[i] = c
		return
	}
	st.Comments = append(st.Comments, c)
}

type kept struct {
	ID string `json:"id"`
}

func (s *Session) draft(ctx context.Context, p draftPart) (any, error) {
	c, err := s.comment(ctx, p)
	if err != nil {
		return nil, err
	}
	_, err = s.changeState(ctx, func(st *store.ReviewState) { keep(st, c) })
	return kept{ID: c.ID}, err
}

func (s *Session) undraft(ctx context.Context, ids []string) (any, error) {
	return s.changeState(ctx, func(st *store.ReviewState) {
		st.Comments = slices.DeleteFunc(st.Comments, func(c store.Comment) bool { return !c.Sent && slices.Contains(ids, c.ID) })
	})
}

func (s *Session) summary(ctx context.Context, verdict store.Verdict, body string) (any, error) {
	if !slices.Contains([]store.Verdict{store.VerdictComment, store.VerdictApprove, store.VerdictRequestChanges, store.VerdictDraft}, verdict) {
		return nil, fmt.Errorf("%w: verdict %q", ErrAsk, verdict)
	}
	return s.changeState(ctx, func(st *store.ReviewState) { st.Verdict, st.Body = verdict, body })
}

// sendOne has one thing at a time go to GitHub, which finishes also when the
// page closes meanwhile.
func (s *Session) sendOne(ctx context.Context, what func(ctx context.Context, post Poster) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendWithin)
	defer cancel()
	var post Poster
	var err error
	s.locked(func() {
		switch {
		case s.opts.Pull == nil:
			err = errNoPull
		case s.shown == nil:
			err = errNotOpen
		case s.sending:
			err = errSending
		default:
			s.sending = true
			post = Poster{Forge: s.opts.Forge, Repo: s.opts.Pull.Repo, Number: s.opts.Pull.Number, Head: s.shown.Opened.Commits.Head}
			// Another screen may have sent some of it.
			s.save(ctx, func(*store.ReviewState) {})
		}
	})
	if err != nil {
		return err
	}
	defer s.Refresh()
	defer s.locked(func() { s.sending = false })
	return what(ctx, post)
}

type sentAnswer struct {
	URL  string `json:"url"`
	Sent int    `json:"sent"`
}

func (s *Session) send(ctx context.Context) (any, error) {
	var out sentAnswer
	err := s.sendOne(ctx, func(ctx context.Context, post Poster) error {
		if s.partial() {
			return errPartial
		}
		s.placeAll(ctx)
		s.mu.Lock()
		state, adrift := s.state, maps.Clone(s.adrift)
		state.Comments = slices.Clone(state.Comments)
		s.mu.Unlock()
		if NothingToSend(state) {
			return errNothing
		}
		url, sent, err := post.Review(ctx, state, adrift)
		s.locked(func() {
			s.save(ctx, func(st *store.ReviewState) {
				MarkSent(st.Comments, sent...)
				if err == nil {
					Reviewed(st, post.Head)
				}
			})
		})
		out = sentAnswer{URL: url, Sent: len(sent)}
		return err
	})
	return out, err
}

// postNow posts a comment without the review, and then resolves the thread it
// replies to, or opens it again, when resolve says so.
func (s *Session) postNow(ctx context.Context, p draftPart, resolve *bool) (any, error) {
	return struct{}{}, s.sendOne(ctx, func(ctx context.Context, post Poster) error {
		c, err := s.comment(ctx, p)
		if err != nil {
			return err
		}
		if c.ReplyTo == "" && c.Side == store.SideBase && s.partial() {
			return errPartial
		}
		s.mu.Lock()
		adrift := s.adrift[c.ID]
		s.mu.Unlock()
		if adrift && HasSuggestion(c.Body) {
			return errors.New("the comment's line changed, so its suggestion can't go on it")
		}
		// It is a draft until GitHub has it, so a failure doesn't lose it.
		s.locked(func() { s.save(ctx, func(st *store.ReviewState) { keep(st, c) }) })
		if err := post.Comment(ctx, c); err != nil {
			return err
		}
		s.locked(func() { s.save(ctx, func(st *store.ReviewState) { MarkSent(st.Comments, c.ID) }) })
		if resolve == nil || p.Thread == "" {
			return nil
		}
		return s.setResolved(ctx, p.Thread, *resolve)
	})
}

func (s *Session) resolve(ctx context.Context, thread string, resolved bool) (any, error) {
	if s.opts.Pull == nil {
		return nil, errNoPull
	}
	return struct{}{}, s.setResolved(ctx, thread, resolved)
}

func (s *Session) setResolved(ctx context.Context, thread string, resolved bool) error {
	s.mu.Lock()
	_, err := s.thread(thread)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := s.opts.Forge.Resolve(ctx, thread, resolved); err != nil {
		return err
	}
	s.locked(func() {
		pull := *s.pull
		pull.Threads = slices.Clone(pull.Threads)
		for i := range pull.Threads {
			if pull.Threads[i].ID == thread {
				pull.Threads[i].Resolved = resolved
			}
		}
		s.pull = &pull
	})
	return nil
}

type text struct {
	Text string `json:"text"`
}

func (s *Session) markdown() (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return nil, errNotOpen
	}
	return text{Text: Markdown(s.state, s.about().Title)}, nil
}
