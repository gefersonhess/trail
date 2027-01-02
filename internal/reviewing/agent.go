package reviewing

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// ChatMessage is what a reviewer says to an agent, and the part of the review
// it is about (ADR 0042).
type ChatMessage struct {
	Pull protocol.PullRequest
	// Discussion says that Pull is a discussion, which shares its numbers with
	// the repository's pull requests.
	Discussion bool

	Title string
	URL   string
	// Head is the commit under review.
	Head string
	// About names the part: lines, a function, a path or a thread.
	About string
	// Material is that part's code or conversation.
	Material string
	Text     string
	// Ask names a question asked beside the code, so that its answer can be
	// found in the chat and shown there.
	Ask string
	// OthersMayRead says the reviewer knows that more people than them can
	// read the session.
	OthersMayRead bool
}

// ErrOthersCanRead is a chat's answer when the session isn't private and the
// reviewer hasn't said yet that others may read the code.
var ErrOthersCanRead = errors.New("other people can read this session")

// AgentAsk is what the agent of a chat asks of the review: to read it, to read
// one file's diff, or to suggest comments (ADR 0043). One of Read, Diff and
// Suggest is set.
type AgentAsk struct {
	ID   string `json:"id"`
	Read bool   `json:"read"`
	// Diff is the path of a file.
	Diff    string       `json:"diff"`
	Suggest *Suggestions `json:"suggest"`
	// OthersCanRead says the session isn't private.
	OthersCanRead bool `json:"othersCanRead"`
	// Answer gets the answer, once.
	Answer func(AgentAnswer) `json:"-"`
}

// Suggestions are comments for the reviewer to keep, edit or discard.
type Suggestions struct {
	// Review is what reading the review called it, so a suggestion never lands
	// on another one that the reviewer opened since.
	Review   string       `json:"review"`
	Overview string       `json:"overview"`
	Comments []Suggestion `json:"comments"`
}

// Suggestion is one comment on Line of the file's new version, on the lines
// up to EndLine, or on a thread.
type Suggestion struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	EndLine  int    `json:"endLine"`
	Thread   string `json:"thread"`
	Severity string `json:"severity"`
	Text     string `json:"text"`
	Checked  string `json:"checked"`
}

// AgentAnswer answers an AgentAsk with text for the agent to read.
type AgentAnswer struct {
	ID    string `json:"id"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

const (
	wholeChange = "whole change"
	// codeAround is how many lines before and after those asked about go along.
	codeAround = 5

	reviewText   = "Review this change and suggest comments on it."
	noteText     = "Write me a catch-up note: what happened here since my last visit, and what waits for me. Suggest it as the overview."
	fixText      = "Fix this, and show me the change before you commit or push it."
	commentsText = "Here is my review. Please address each comment."
	drawText     = "Draw this path on a canvas: one box per function, one arrow per call, and mark what changed."
)

var errNoChat = errors.New("there is no agent to talk to here")

type (
	aiPart struct {
		// Blocked says why no agent gets this code, and CanAllow that it is for
		// the reviewer to change.
		Blocked  string `json:"blocked,omitempty"`
		CanAllow bool   `json:"canAllow,omitempty"`
		Overview string `json:"overview,omitempty"`
		// Older says the agent wrote about a commit before the one on screen.
		Older    bool          `json:"older,omitempty"`
		Findings []findingPart `json:"findings"`
		Asked    []askedPart   `json:"asked"`
		Missed   *missedPart   `json:"missed,omitempty"`
	}
	findingPart struct {
		ID      string             `json:"id"`
		Path    string             `json:"path"`
		Line    int                `json:"line,omitempty"`
		EndLine int                `json:"endLine,omitempty"`
		Thread  string             `json:"thread,omitempty"`
		Kind    store.CommentKind  `json:"kind"`
		Text    string             `json:"text"`
		Checked string             `json:"checked,omitempty"`
		State   store.FindingState `json:"state,omitempty"`
	}
	askedPart struct {
		ID       string        `json:"id"`
		Kind     store.AskKind `json:"kind,omitempty"`
		Path     string        `json:"path,omitempty"`
		Side     store.Side    `json:"side,omitempty"`
		Line     int           `json:"line,omitempty"`
		EndLine  int           `json:"endLine,omitempty"`
		Thread   string        `json:"thread,omitempty"`
		Question string        `json:"question"`
		Answer   string        `json:"answer,omitempty"`
		Failed   bool          `json:"failed,omitempty"`
		Deeper   bool          `json:"deeper,omitempty"`
	}
	missedPart struct {
		Since    time.Time `json:"since"`
		Commits  []string  `json:"commits"`
		Comments []string  `json:"comments"`
	}
	// question is something for the agent, and the part of the review it is
	// about: lines, a thread, one of the reviewer's comments, a finding, or
	// a path to draw, or the whole change.
	question struct {
		Kind          store.AskKind
		Path          string
		Side          store.Side
		Line          int
		EndLine       int
		Thread        string
		Draft         string
		Finding       string
		Route         string
		Text          string
		OthersMayRead bool
	}
	chatAnswer struct {
		ID      string `json:"id,omitempty"`
		Session string `json:"session,omitempty"`
		// OthersCanRead means nothing was sent: others can open the session.
		OthersCanRead bool `json:"othersCanRead,omitempty"`
	}
)

func (s *Session) ai() aiPart {
	out := aiPart{Findings: []findingPart{}, Asked: []askedPart{}}
	if err := s.blocked(); err != nil {
		out.Blocked, out.CanAllow = err.Error(), !errors.Is(err, errNoChat)
	}
	if missed := s.missed(); !missed.Nothing() {
		out.Missed = &missedPart{Since: missed.Since, Commits: []string{}, Comments: append([]string{}, missed.Comments...)}
		for _, c := range missed.Commits {
			out.Missed.Commits = append(out.Missed.Commits, c.Subject)
		}
	}
	ai := s.state.AI
	if ai == nil {
		return out
	}
	out.Overview, out.Older = ai.Overview, ai.Head != s.shown.Opened.Commits.Head
	for _, f := range ai.Findings {
		out.Findings = append(out.Findings, findingPart{
			ID: f.ID, Path: f.Path, Line: f.Line, EndLine: f.EndLine, Thread: f.Thread, Kind: f.Severity, Text: f.Text,
			Checked: f.Checked, State: s.state.Findings[f.ID],
		})
	}
	for _, q := range ai.Asked {
		if q.ID == "" {
			continue
		}
		out.Asked = append(out.Asked, askedPart{
			ID: q.ID, Kind: q.Kind, Path: q.Path, Side: q.Side, Line: q.Line, EndLine: q.EndLine, Thread: q.Thread,
			Question: q.Question, Answer: q.Answer, Failed: q.Failed, Deeper: q.Deeper,
		})
	}
	return out
}

func (s *Session) missed() Missed {
	var threads []forge.Thread
	if s.pull != nil {
		threads = s.pull.Threads
	}
	return s.away.Missed(s.head, s.commits, threads, s.viewer)
}

// blocked says why no agent gets this code. Whoever talks to a session already
// reads its folder's changes there.
func (s *Session) blocked() error {
	if s.opts.Chat == nil {
		return errNoChat
	}
	if s.opts.Pull == nil {
		return nil
	}
	return allowed(s.cfg, s.opts.Pull.Host)
}

// allowed says why no agent gets what is on host.
func allowed(cfg config.Config, host string) error {
	if h, ok := cfg.Host(host); !ok || !h.AI {
		return fmt.Errorf("the code on %s doesn't go to an agent until you allow it", host)
	}
	return nil
}

func allowHost(cfg *config.Config, host string) {
	i := slices.IndexFunc(cfg.Hosts, func(h config.Host) bool { return h.Name == host })
	if i < 0 {
		cfg.Hosts = append(cfg.Hosts, config.Host{Name: host})
		i = len(cfg.Hosts) - 1
	}
	cfg.Hosts[i].AI = true
}

func (s *Session) readConfig(context.Context) func(context.Context) {
	if s.opts.ConfigPath == "" {
		return func(context.Context) {}
	}
	cfg, err := config.Load(s.opts.ConfigPath)
	return func(ctx context.Context) {
		if err == nil {
			s.cfg = cfg
		}
		if s.shown != nil {
			s.openNewer(ctx)
		}
	}
}

func (s *Session) changeConfig(change func(*config.Config)) (any, error) {
	var err error
	s.locked(func() {
		var cfg config.Config
		cfg, err = editConfig(s.opts.ConfigPath, func(cfg *config.Config) error {
			change(cfg)
			return nil
		})
		if err == nil {
			s.cfg = cfg
		}
	})
	return struct{}{}, err
}

func (s *Session) allow() (any, error) {
	if s.opts.Pull == nil {
		return nil, errNoPull
	}
	return s.changeConfig(func(cfg *config.Config) { allowHost(cfg, s.opts.Pull.Host) })
}

// chatReady is a message about the whole change, for a review an agent may
// read.
func (s *Session) chatReady() (ChatMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return ChatMessage{}, errNotOpen
	}
	if err := s.blocked(); err != nil {
		return ChatMessage{}, err
	}
	about := s.about()
	m := ChatMessage{Title: about.Title, Head: s.shown.Opened.Commits.Head, About: wholeChange}
	if p := s.opts.Pull; p != nil {
		m.Pull, m.URL = *p, about.Pull.URL
	} else {
		m.OthersMayRead = true
	}
	return m, nil
}

func (s *Session) openChat(ctx context.Context) (any, error) {
	m, err := s.chatReady()
	if err != nil {
		return nil, err
	}
	session, err := s.opts.Chat(ctx, m)
	return chatAnswer{Session: session}, err
}

// question asks the agent in the review's chat. Its answer comes there, and the
// page brings it back with "answered".
func (s *Session) question(ctx context.Context, p question) (any, error) {
	m, err := s.chatReady()
	if err != nil {
		return nil, err
	}
	m.OthersMayRead = m.OthersMayRead || p.OthersMayRead
	asked := store.Asked{ID: NewCommentID(), Kind: p.Kind, Path: p.Path, Side: p.Side, Line: p.Line, EndLine: p.EndLine, Thread: p.Thread, At: time.Now()}
	m.Ask, m.Text = asked.ID, strings.TrimSpace(p.Text)
	var comments []string
	switch p.Kind {
	case store.AskReview:
		s.mu.Lock()
		m.Text = strings.TrimSpace(cmp.Or(m.Text, reviewText) + "\n\n" + s.cfg.AI.Instructions)
		s.mu.Unlock()
	case store.AskNote:
		m.Text = cmp.Or(m.Text, noteText)
	case store.AskFix:
		m.Text = cmp.Or(m.Text, fixText)
	case store.AskComments:
		if s.opts.Pull != nil {
			return nil, fmt.Errorf("%w: a pull request's comments go to GitHub", ErrAsk)
		}
		m.Text = cmp.Or(m.Text, commentsText)
		s.mu.Lock()
		for _, c := range Selected(s.state.Comments) {
			comments = append(comments, c.ID)
		}
		m.About, m.Material = fmt.Sprintf("%d of my comments", len(comments)), Markdown(s.state, m.Title)
		s.mu.Unlock()
		if len(comments) == 0 {
			return nil, errNothing
		}
	case store.AskDraw:
		m.Text = cmp.Or(m.Text, drawText)
		m.About, m.Material, err = s.drawing(p.Route)
		if err != nil {
			return nil, err
		}
	case store.AskQuestion:
		if m.Text == "" {
			return nil, errEmpty
		}
	default:
		return nil, fmt.Errorf("%w: kind %q", ErrAsk, p.Kind)
	}
	if m.Material == "" {
		if err := s.subject(ctx, p, &m, &asked); err != nil {
			return nil, err
		}
	}
	asked.Question, asked.Context = m.Text, m.About
	session, err := s.opts.Chat(ctx, m)
	if errors.Is(err, ErrOthersCanRead) {
		return chatAnswer{OthersCanRead: true}, nil
	}
	if err != nil {
		return nil, err
	}
	_, err = s.changeState(ctx, func(st *store.ReviewState) {
		MarkSent(st.Comments, comments...)
		st.AI = aiOf(st.AI, s.shown.Opened.Commits.Head)
		st.AI.Asked = append(st.AI.Asked, asked)
	})
	return chatAnswer{ID: asked.ID, Session: session}, err
}

// drawing is the path to draw, by its id.
func (s *Session) drawing(id string) (about, graph string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.shown.PathList() {
		if p.ID == id {
			return "path · " + s.shown.PathName(p), s.shown.PathGraph(p), nil
		}
	}
	return "", "", fmt.Errorf("%w: path %q", ErrAsk, id)
}

// aiOf is ai to change, or a new one at head.
func aiOf(ai *store.AIAnswer, head string) *store.AIAnswer {
	if ai == nil {
		return &store.AIAnswer{Head: head}
	}
	out := *ai
	out.Asked, out.Findings = slices.Clone(ai.Asked), slices.Clone(ai.Findings)
	return &out
}

// subject puts what p is about in m and on asked.
func (s *Session) subject(ctx context.Context, p question, m *ChatMessage, asked *store.Asked) error {
	said := ""
	s.mu.Lock()
	switch {
	case p.Thread != "":
		t, err := s.thread(p.Thread)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		m.About, said = ThreadLabel(t), ThreadText(t)
		p.Path, p.Side, p.Line, p.EndLine = t.Path, store.SideHead, t.Line, 0
		asked.Path, asked.Side, asked.Line = p.Path, p.Side, p.Line
	case p.Draft != "":
		i := slices.IndexFunc(s.state.Comments, func(c store.Comment) bool { return c.ID == p.Draft })
		if i >= 0 {
			c := s.state.Comments[i]
			said = "My comment, not sent yet: " + c.Body
			p.Path, p.Side, p.Line, p.EndLine = c.Path, c.Side, c.Line, c.EndLine
		}
	case p.Finding != "":
		if f, ok := findingIn(s.state.AI, p.Finding); ok {
			said = "Your suggestion there: " + f.Text
			p.Path, p.Side, p.Line, p.EndLine = f.Path, store.SideHead, f.Line, f.EndLine
		}
	}
	s.mu.Unlock()
	if p.Path == "" {
		var err error
		m.Material, err = s.material(ctx)
		return err
	}
	_, f, err := s.file(ctx, p.Path)
	if err != nil {
		return err
	}
	last := max(p.Line, p.EndLine)
	if p.Thread == "" {
		m.About = p.Path
		if p.Line > 0 {
			m.About += ":" + lineRange(p.Line, last)
		}
		asked.Path, asked.Side, asked.Line, asked.EndLine = p.Path, p.Side, p.Line, p.EndLine
	}
	asked.Anchor = strings.TrimSpace(lineAt(f.side(p.Side), last))
	code := strings.TrimRight(Unified(around(f.lines, p.Side, p.Line, last)), "\n")
	m.Material = strings.TrimSpace(said + "\n\nThe code there:\n" + code)
	return nil
}

// around are the lines from first to last on a side and a few beside them, or
// all of them without a line.
func around(lines []Line, side store.Side, first, last int) []Line {
	if first < 1 {
		return lines
	}
	from, to := -1, -1
	for i, l := range lines {
		n := l.New
		if side == store.SideBase {
			n = l.Old
		}
		if n >= first && n <= last {
			if from < 0 {
				from = i
			}
			to = i
		}
	}
	if from < 0 {
		return nil
	}
	return lines[max(0, from-codeAround):min(len(lines), to+1+codeAround)]
}

func (s *Session) material(ctx context.Context) (string, error) {
	s.mu.Lock()
	v := s.shown
	s.mu.Unlock()
	if v == nil {
		return "", errNotOpen
	}
	var projections protocol.ProjectionsResult
	if err := s.conn.Call(ctx, protocol.MethodReviewProjections, map[string]any{"review": v.Opened.Review}, &projections); err != nil {
		return "", errors.New(reason(err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return v.Material(s.about().Title, &projections, s.missed()), nil
}

// changeAsked changes a question, or forgets it when change is nil.
func (s *Session) changeAsked(ctx context.Context, id string, change func(*store.Asked)) (any, error) {
	return s.changeState(ctx, func(st *store.ReviewState) {
		if st.AI == nil {
			return
		}
		st.AI = aiOf(st.AI, "")
		if change == nil {
			st.AI.Asked = slices.DeleteFunc(st.AI.Asked, func(q store.Asked) bool { return q.ID == id })
			return
		}
		for i := range st.AI.Asked {
			if st.AI.Asked[i].ID == id {
				change(&st.AI.Asked[i])
			}
		}
	})
}

func (s *Session) finding(ctx context.Context, id string, state store.FindingState) (any, error) {
	if state != "" && state != store.FindingDismissed {
		return nil, fmt.Errorf("%w: a finding's state %q", ErrAsk, state)
	}
	return s.changeState(ctx, func(st *store.ReviewState) { markFinding(st, id, state) })
}

func markFinding(st *store.ReviewState, id string, state store.FindingState) {
	findings := maps.Clone(st.Findings)
	if findings == nil {
		findings = map[string]store.FindingState{}
	}
	if state == "" {
		delete(findings, id)
	} else {
		findings[id] = state
	}
	st.Findings = findings
}

func findingIn(ai *store.AIAnswer, id string) (store.Finding, bool) {
	if ai == nil {
		return store.Finding{}, false
	}
	i := slices.IndexFunc(ai.Findings, func(f store.Finding) bool { return f.ID == id })
	if i < 0 {
		return store.Finding{}, false
	}
	return ai.Findings[i], true
}

// anchored are the questions and findings that follow the text of their line,
// as comments there.
func anchored(ai *store.AIAnswer) []store.Comment {
	if ai == nil {
		return nil
	}
	var out []store.Comment
	for _, q := range ai.Asked {
		if q.Anchor != "" {
			out = append(out, store.Comment{ID: q.ID, Path: q.Path, Side: q.Side, Line: q.Line, EndLine: q.EndLine, Anchor: q.Anchor})
		}
	}
	for _, f := range ai.Findings {
		if f.Anchor != "" && f.Thread == "" {
			out = append(out, store.Comment{ID: f.ID, Path: f.Path, Side: store.SideHead, Line: f.Line, EndLine: f.EndLine, Anchor: f.Anchor})
		}
	}
	return out
}

// placeAI is ai with what follows the text of its line on path moved to it,
// and whether any did.
func placeAI(ai *store.AIAnswer, path string, text func(store.Side) []string) (*store.AIAnswer, bool) {
	on := anchored(ai)
	if !PlaceComments(on, map[string]bool{}, path, text) {
		return ai, false
	}
	out := aiOf(ai, "")
	for _, c := range on {
		for i := range out.Asked {
			if q := &out.Asked[i]; q.ID == c.ID {
				q.Line, q.EndLine = c.Line, c.EndLine
			}
		}
		for i := range out.Findings {
			if f := &out.Findings[i]; f.ID == c.ID {
				f.Line, f.EndLine = c.Line, c.EndLine
			}
		}
	}
	return out, true
}

// Agent answers the agent of the review's chat.
func (s *Session) Agent(ctx context.Context, ask AgentAsk) AgentAnswer {
	text, err := s.agent(ctx, ask)
	out := AgentAnswer{ID: ask.ID, Text: text}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// agent checks first that the review may be read. Suggestions carry only what
// the agent wrote, so who can read the session doesn't matter to them.
func (s *Session) agent(ctx context.Context, ask AgentAsk) (string, error) {
	s.mu.Lock()
	err := errNotOpen
	if s.shown != nil {
		err = s.blocked()
	}
	name := s.name()
	s.mu.Unlock()
	switch {
	case err != nil:
		return "", err
	case ask.Suggest != nil && ask.Suggest.Review != name:
		return "", fmt.Errorf("the review beside this chat is %q, not %q: read it again", name, ask.Suggest.Review)
	case ask.Suggest != nil:
		return s.suggest(ctx, *ask.Suggest)
	case ask.OthersCanRead && s.opts.Pull != nil:
		return "", errors.New("other people can read this session, so it doesn't get the code: ask the reviewer to make it private")
	case ask.Diff != "":
		_, f, err := s.file(ctx, ask.Diff)
		if err != nil {
			return "", err
		}
		return Unified(f.lines), nil
	}
	return s.read(ctx)
}

// name is what the agent calls the review.
func (s *Session) name() string {
	if p := s.opts.Pull; p != nil {
		return fmt.Sprintf("%s#%d", p.Repo, p.Number)
	}
	return s.about().Title
}

// read is the review as text: what it changes, its paths and threads, and
// where the reviewer is.
func (s *Session) read(ctx context.Context) (string, error) {
	material, err := s.material(ctx)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.shown
	var b strings.Builder
	fmt.Fprintf(&b, "Review name: %s\nCommits: %s..%s\n%s\nFiles:\n", s.name(), v.Opened.Commits.Base, v.Opened.Commits.Head, material)
	for _, f := range v.Opened.Files {
		fmt.Fprintf(&b, "- %s\n", f.Path)
	}
	if s.pull != nil {
		for _, t := range s.pull.Threads {
			if !t.Resolved && len(t.Comments) > 0 {
				fmt.Fprintf(&b, "\nOpen %s (id %s):\n%s\n", ThreadLabel(t), t.ID, ThreadText(t))
			}
		}
	}
	if fs := (&Review{State: s.state}).OpenFindings(); len(fs) > 0 {
		b.WriteString("\nSuggestions the reviewer hasn't answered yet:\n")
		for _, f := range fs {
			fmt.Fprintf(&b, "- %s: %s\n", FindingWhere(f), f.Text)
		}
	}
	if at := s.state.Place; at.File != "" {
		fmt.Fprintf(&b, "\nThe reviewer was last at %s:%d of the %s version.\n", at.File, at.Line, at.Side)
	}
	return b.String(), nil
}

func (s *Session) suggest(ctx context.Context, asked Suggestions) (string, error) {
	var findings []store.Finding
	var refused []string
	for i, c := range asked.Comments {
		f, err := s.findingOf(ctx, c)
		if err != nil {
			refused = append(refused, fmt.Sprintf("Comment %d: %v.", i+1, err))
			continue
		}
		findings = append(findings, f)
	}
	_, err := s.changeState(ctx, func(st *store.ReviewState) {
		ai := aiOf(st.AI, "")
		ai.Head = s.shown.Opened.Commits.Head
		ai.Overview = cmp.Or(strings.TrimSpace(asked.Overview), ai.Overview)
		for _, f := range findings {
			if !slices.ContainsFunc(ai.Findings, func(had store.Finding) bool { return had.ID == f.ID }) {
				ai.Findings = append(ai.Findings, f)
			}
		}
		st.AI = ai
	})
	if err != nil {
		return "", err
	}
	return suggested(len(findings), refused), nil
}

// suggested tells the agent what became of its suggestions.
func suggested(shown int, refused []string) string {
	text := fmt.Sprintf("Shown to the reviewer as suggestions: %d. They keep, edit or discard each one; nothing is sent to GitHub.", shown)
	if len(refused) > 0 {
		text += "\nNot shown:\n" + strings.Join(refused, "\n")
	}
	return text
}

// findingOf checks that c points at something in the review.
func (s *Session) findingOf(ctx context.Context, c Suggestion) (store.Finding, error) {
	f := store.Finding{
		Path: c.Path, Line: c.Line, Thread: c.Thread, Severity: findingKind(c.Severity),
		Text: strings.TrimSpace(c.Text), Checked: strings.TrimSpace(c.Checked), Suggested: true,
	}
	if f.Text == "" {
		return store.Finding{}, errors.New("it has no text")
	}
	s.mu.Lock()
	v := s.shown
	var thread forge.Thread
	var err error
	if c.Thread != "" {
		thread, err = s.thread(c.Thread)
	}
	s.mu.Unlock()
	if err != nil {
		return store.Finding{}, fmt.Errorf("the review has no thread %q", c.Thread)
	}
	if c.Thread != "" {
		f.Path, f.Line, f.Severity = thread.Path, thread.Line, store.KindNote
		f.ID = findingID(c.Thread, f)
		return f, nil
	}
	if v == nil {
		return store.Finding{}, errNotOpen
	}
	if _, ok := v.Files[c.Path]; !ok {
		return store.Finding{}, fmt.Errorf("%q isn't a file of the change", c.Path)
	}
	_, text, err := s.file(ctx, c.Path)
	if err != nil {
		return store.Finding{}, err
	}
	lines, last := text.diff.NewLines, max(c.Line, c.EndLine)
	if c.Line < 1 || last > len(lines) {
		return store.Finding{}, fmt.Errorf("%s has lines 1 to %d after the change, not %s", c.Path, len(lines), lineRange(c.Line, last))
	}
	if last > c.Line {
		f.EndLine = last
	}
	f.Anchor = strings.TrimSpace(lines[last-1])
	f.ID = findingID(c.Path, f)
	return f, nil
}

func lineRange(from, to int) string {
	if to > from {
		return fmt.Sprintf("%d to %d", from, to)
	}
	return strconv.Itoa(from)
}

// findingID is the same for the same suggestion, so an agent that repeats one
// doesn't bring back what the reviewer discarded.
func findingID(on string, f store.Finding) string {
	sum := sha256.Sum256([]byte(on + "\x00" + f.Anchor + "\x00" + f.Text))
	return hex.EncodeToString(sum[:8])
}

func findingKind(severity string) store.CommentKind {
	switch kind := store.CommentKind(severity); kind {
	case store.KindBlocking, store.KindQuestion, store.KindNit, store.KindNote:
		return kind
	}
	return store.KindQuestion
}
