package reviewing

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

const answerText = "Suggest an answer. Check what you say in the code first."

var (
	errLocked   = errors.New("the discussion is locked: GitHub takes no new comments on it")
	errNotRead  = errors.New("GitHub hasn't shown the discussion yet")
	errNoAnswer = errors.New("GitHub doesn't let you choose the answer here")
	errNoDrafts = errors.New("there is nothing to send yet: write a comment, or keep the agent's")
	errOthers   = errors.New("other people can read this session, so it doesn't get the discussion: ask the reader to make it private")
)

// DiscussionOptions say which discussion to follow and for whom.
type DiscussionOptions struct {
	// Discussion is named as a pull request is, by its number.
	Discussion protocol.PullRequest
	Store      *store.Store
	// Forge reads and writes as the reader.
	Forge *forge.Client
	// ConfigPath is the reader's config.toml.
	ConfigPath string
	// Chat says something in the discussion's own chat, which it opens, and
	// answers with the chat's session. Nil when there is no agent to talk to.
	Chat func(ctx context.Context, m ChatMessage) (session string, err error)
	// Tell gets each part of the discussion when it changes, one call at a time.
	Tell func(part string, value json.RawMessage)
}

// Discussion is a GitHub discussion kept open for a page.
type Discussion struct {
	opts  DiscussionOptions
	key   store.Key
	nudge chan struct{}

	mu      sync.Mutex
	now     *forge.Discussion
	viewer  string
	state   store.ReviewState
	loaded  bool
	cfg     config.Config
	problem string
	sending bool
	teller  teller
}

type (
	discussionPart struct {
		// Problem says why it can't be read, and the rest is then as it last was.
		Problem string              `json:"problem,omitempty"`
		Read    bool                `json:"read"`
		Title   string              `json:"title"`
		URL     string              `json:"url"`
		Author  string              `json:"author"`
		Body    string              `json:"body"`
		At      time.Time           `json:"at"`
		Topic   string              `json:"category"`
		Labels  []string            `json:"labels,omitempty"`
		Closed  bool                `json:"closed,omitempty"`
		Locked  bool                `json:"locked,omitempty"`
		Viewer  string              `json:"viewer"`
		Threads []discussionTalk    `json:"threads"`
		Drafts  []discussionDraft   `json:"drafts"`
		Sending bool                `json:"sending"`
		AI      discussionAgentPart `json:"ai"`
	}
	discussionAgentPart struct {
		// Blocked says why no agent gets this, and CanAllow that it is for the
		// reader to change.
		Blocked  string `json:"blocked,omitempty"`
		CanAllow bool   `json:"canAllow,omitempty"`
	}
	discussionTalk struct {
		ID string `json:"id"`
		// Unread is how many comments of others the reader hasn't seen.
		Unread    int                 `json:"unread"`
		Answer    bool                `json:"answer,omitempty"`
		CanAnswer bool                `json:"canAnswer,omitempty"`
		Comments  []discussionComment `json:"comments"`
	}
	discussionComment struct {
		ID      string    `json:"id"`
		URL     string    `json:"url"`
		Author  string    `json:"author"`
		Body    string    `json:"body"`
		At      time.Time `json:"at"`
		Edited  bool      `json:"edited,omitempty"`
		Hidden  bool      `json:"hidden,omitempty"`
		Deleted bool      `json:"deleted,omitempty"`
	}
	discussionDraft struct {
		ID string `json:"id"`
		// Thread is the one it replies to; a top-level comment has none.
		Thread string `json:"thread,omitempty"`
		Body   string `json:"body"`
		// Suggested says the agent wrote it, so it goes out only once the reader
		// edits or keeps it.
		Suggested bool `json:"suggested,omitempty"`
	}
)

// NewDiscussion makes a session that Run keeps current.
func NewDiscussion(opts DiscussionOptions) *Discussion {
	at := opts.Discussion
	return &Discussion{
		opts: opts, key: store.DiscussionKey(at.Host, at.Repo, at.Number), nudge: make(chan struct{}, 1),
		teller: teller{tell: opts.Tell, sent: map[string]string{}},
	}
}

// Run follows the discussion until ctx is cancelled.
func (d *Discussion) Run(ctx context.Context) {
	state := time.NewTicker(stateEvery)
	defer state.Stop()
	look := time.NewTicker(pullEvery)
	defer look.Stop()
	d.reread(ctx)
	d.look(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-state.C:
			d.reread(ctx)
		case <-look.C:
			d.look(ctx)
		case <-d.nudge:
			d.look(ctx)
		}
	}
}

func (d *Discussion) locked(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f()
	d.teller.say("discussion", d.part())
}

// look reads the discussion on GitHub.
func (d *Discussion) look(ctx context.Context) {
	at := d.opts.Discussion
	now, viewer, err := d.opts.Forge.Discussion(ctx, at.Repo, at.Number)
	if ctx.Err() != nil {
		return
	}
	d.locked(func() {
		if err != nil {
			d.problem = "GitHub didn't show the discussion: " + err.Error()
			return
		}
		d.now, d.viewer, d.problem = &now, viewer, ""
	})
}

// reread takes over what another screen changed.
func (d *Discussion) reread(ctx context.Context) {
	cfg, err := config.Load(d.opts.ConfigPath)
	d.locked(func() {
		if err == nil {
			d.cfg = cfg
		}
		if state, err := d.opts.Store.ReviewState(ctx, d.key); err == nil {
			d.state, d.loaded = state, true
		}
	})
}

func (d *Discussion) part() discussionPart {
	out := discussionPart{Problem: d.problem, Viewer: d.viewer, Sending: d.sending, Threads: []discussionTalk{}, Drafts: []discussionDraft{}}
	if err := d.blocked(); err != nil {
		out.AI = discussionAgentPart{Blocked: err.Error(), CanAllow: !errors.Is(err, errNoChat)}
	}
	// What is unread isn't known before both are there.
	if d.now == nil || !d.loaded {
		return out
	}
	n := d.now
	out.Read, out.Title, out.URL, out.Author, out.Body = true, n.Title, n.URL, n.Author, n.Body
	out.At, out.Topic, out.Labels, out.Closed, out.Locked = n.CreatedAt, n.Category, n.Labels, n.Closed, n.Locked
	for _, t := range n.Threads {
		one := discussionTalk{
			ID: t.ID, Unread: Unread(t, d.state.Read[t.ID], d.viewer), Answer: t.Answer, CanAnswer: t.CanAnswer, Comments: []discussionComment{},
		}
		for _, c := range t.Comments {
			one.Comments = append(one.Comments, discussionComment{
				ID: c.NodeID, URL: c.URL, Author: c.Author, Body: c.Body, At: c.CreatedAt, Edited: c.Edited, Hidden: c.Minimized, Deleted: c.Deleted,
			})
		}
		out.Threads = append(out.Threads, one)
	}
	for _, c := range d.state.Comments {
		if !c.Sent {
			out.Drafts = append(out.Drafts, discussionDraft{ID: c.ID, Thread: ThreadOf(c.ReplyTo), Body: c.Body, Suggested: c.Suggested})
		}
	}
	return out
}

// Unread is how many comments others wrote in a discussion's thread after the
// one called last, which is the last that viewer has read.
func Unread(t forge.Thread, last, viewer string) int {
	at := slices.IndexFunc(t.Comments, func(c forge.Comment) bool { return c.NodeID == last })
	n := 0
	for _, c := range t.Comments[at+1:] {
		if c.Author != viewer && !c.Deleted {
			n++
		}
	}
	return n
}

// Ask answers a page. docs/sessions.md describes each method.
func (d *Discussion) Ask(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "draft":
		return ask(params, func(p discussionDraft) (any, error) {
			id, err := d.draft(ctx, p)
			return kept{ID: id}, err
		})
	case "undraft":
		return ask(params, func(p struct{ IDs []string }) (any, error) {
			return d.save(ctx, func(st *store.ReviewState) { dropDrafts(st, p.IDs) })
		})
	case "send":
		return d.send(ctx, func(c store.Comment) bool { return !c.Unselected })
	case "post":
		return ask(params, func(p discussionDraft) (any, error) {
			// It is a draft until GitHub has it, so a failure doesn't lose it.
			id, err := d.draft(ctx, p)
			if err != nil {
				return nil, err
			}
			return d.send(ctx, func(c store.Comment) bool { return c.ID == id })
		})
	case "read":
		return ask(params, func(p struct{ Thread string }) (any, error) { return d.markRead(ctx, p.Thread) })
	case "answer":
		return ask(params, func(p struct {
			Thread string
			Answer bool
		}) (any, error) {
			return d.answer(ctx, p.Thread, p.Answer)
		})
	case "question":
		return ask(params, func(p question) (any, error) { return d.question(ctx, p) })
	case "chat":
		return d.openChat(ctx)
	case "allow":
		return d.allow()
	case "refresh":
		d.refresh()
		return struct{}{}, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrAsk, method)
}

func (d *Discussion) refresh() {
	select {
	case d.nudge <- struct{}{}:
	default:
	}
}

func (d *Discussion) save(ctx context.Context, change func(*store.ReviewState)) (any, error) {
	var err error
	d.locked(func() {
		var state store.ReviewState
		state, err = d.opts.Store.ChangeReviewState(ctx, d.key, func(st store.ReviewState) store.ReviewState {
			change(&st)
			return st
		})
		if err == nil {
			d.state, d.loaded = state, true
		}
	})
	return struct{}{}, err
}

func (d *Discussion) thread(id string) (forge.Thread, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.now == nil {
		return forge.Thread{}, errNotRead
	}
	for _, t := range d.now.Threads {
		if t.ID == id && len(t.Comments) > 0 {
			return t, nil
		}
	}
	return forge.Thread{}, errNoThread
}

// draft keeps what the reader wrote, which makes a suggestion of the agent
// theirs.
func (d *Discussion) draft(ctx context.Context, p discussionDraft) (string, error) {
	body := strings.TrimSpace(p.Body)
	if body == "" {
		return "", errEmpty
	}
	c, err := d.reply(p.Thread, body)
	if err != nil {
		return "", err
	}
	_, err = d.save(ctx, func(st *store.ReviewState) {
		if i := slices.IndexFunc(st.Comments, func(c store.Comment) bool { return c.ID == p.ID && !c.Sent }); i >= 0 {
			c = Written(st.Comments[i], body, nil)
		}
		keep(st, c)
	})
	return c.ID, err
}

// reply is a new comment in thread, or a top-level one without any.
func (d *Discussion) reply(thread, body string) (store.Comment, error) {
	c := store.Comment{ID: NewCommentID(), Kind: store.KindNote, Body: body, Created: time.Now()}
	if thread == "" {
		return c, nil
	}
	t, err := d.thread(thread)
	c.ReplyTo = t.ID + ":" + t.ID
	return c, err
}

// send posts the drafts that are picked in order, each marked sent as soon as
// GitHub takes it, so a failure leaves only what it didn't post.
func (d *Discussion) send(ctx context.Context, picked func(store.Comment) bool) (any, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendWithin)
	defer cancel()
	var drafts []store.Comment
	var discussion string
	var err error
	d.locked(func() {
		for _, c := range d.state.Comments {
			if !c.Sent && picked(c) {
				drafts = append(drafts, c)
			}
		}
		switch {
		case d.now == nil:
			err = errNotRead
		case d.now.Locked:
			err = errLocked
		case d.sending:
			err = errSending
		case len(drafts) == 0:
			err = errNoDrafts
		default:
			d.sending, discussion = true, d.now.ID
		}
	})
	if err != nil {
		return nil, err
	}
	defer d.refresh()
	defer d.locked(func() { d.sending = false })
	var out sentAnswer
	for _, c := range drafts {
		url, err := d.opts.Forge.AddDiscussionComment(ctx, discussion, ThreadOf(c.ReplyTo), c.Body)
		if err != nil {
			return out, err
		}
		out = sentAnswer{URL: url, Sent: out.Sent + 1}
		if _, err := d.save(ctx, func(st *store.ReviewState) { MarkSent(st.Comments, c.ID) }); err != nil {
			return out, err
		}
	}
	return out, nil
}

func dropDrafts(st *store.ReviewState, ids []string) {
	st.Comments = slices.DeleteFunc(st.Comments, func(c store.Comment) bool { return !c.Sent && slices.Contains(ids, c.ID) })
}

// markRead remembers that the reader saw thread, and tells their list that they
// saw the discussion.
func (d *Discussion) markRead(ctx context.Context, thread string) (any, error) {
	at := d.opts.Discussion
	if listed, err := d.opts.Store.Pull(ctx, at.Host, at.Repo, at.Number); err == nil {
		if err := d.opts.Store.MarkSeen(ctx, at.Host, at.Repo, at.Number, listed.Latest); err != nil {
			return nil, err
		}
	}
	if thread == "" {
		return struct{}{}, nil
	}
	t, err := d.thread(thread)
	if err != nil {
		return nil, err
	}
	return d.save(ctx, func(st *store.ReviewState) {
		if st.Read == nil {
			st.Read = map[string]string{}
		}
		st.Read[t.ID] = t.Comments[len(t.Comments)-1].NodeID
	})
}

func (d *Discussion) answer(ctx context.Context, thread string, answer bool) (any, error) {
	t, err := d.thread(thread)
	switch {
	case err != nil:
		return nil, err
	case !t.CanAnswer:
		return nil, errNoAnswer
	}
	if err := d.opts.Forge.MarkAnswer(ctx, thread, answer); err != nil {
		return nil, err
	}
	d.look(ctx)
	return struct{}{}, nil
}

func (d *Discussion) blocked() error {
	if d.opts.Chat == nil {
		return errNoChat
	}
	return allowed(d.cfg, d.opts.Discussion.Host)
}

func (d *Discussion) allow() (any, error) {
	var err error
	d.locked(func() {
		var cfg config.Config
		cfg, err = editConfig(d.opts.ConfigPath, func(cfg *config.Config) error {
			allowHost(cfg, d.opts.Discussion.Host)
			return nil
		})
		if err == nil {
			d.cfg = cfg
		}
	})
	return struct{}{}, err
}

func (d *Discussion) name() string {
	return fmt.Sprintf("%s#%d", d.opts.Discussion.Repo, d.opts.Discussion.Number)
}

// message is one about the whole discussion, once an agent may read it.
func (d *Discussion) message() (ChatMessage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.now == nil {
		return ChatMessage{}, errNotRead
	}
	if err := d.blocked(); err != nil {
		return ChatMessage{}, err
	}
	return ChatMessage{
		Pull: d.opts.Discussion, Discussion: true, Title: d.now.Title, URL: d.now.URL,
		About: "the discussion", Material: discussionText(*d.now),
	}, nil
}

func discussionText(d forge.Discussion) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n%s: %s\n", d.Title, d.Author, strings.TrimSpace(d.Body))
	for _, t := range d.Threads {
		answer := ""
		if t.Answer {
			answer = ", the chosen answer"
		}
		fmt.Fprintf(&b, "\nThread (id %s%s):\n%s\n", t.ID, answer, ThreadText(t))
	}
	return b.String()
}

func (d *Discussion) openChat(ctx context.Context) (any, error) {
	m, err := d.message()
	if err != nil {
		return nil, err
	}
	session, err := d.opts.Chat(ctx, m)
	return chatAnswer{Session: session}, err
}

// question asks the agent in the discussion's chat, for an answer when the
// reader says nothing else.
func (d *Discussion) question(ctx context.Context, p question) (any, error) {
	m, err := d.message()
	if err != nil {
		return nil, err
	}
	if p.Thread != "" {
		t, err := d.thread(p.Thread)
		if err != nil {
			return nil, err
		}
		m.About = fmt.Sprintf("the thread %s started (id %s)", t.Comments[0].Author, t.ID)
	}
	m.Text, m.OthersMayRead = cmp.Or(strings.TrimSpace(p.Text), answerText), p.OthersMayRead
	session, err := d.opts.Chat(ctx, m)
	if errors.Is(err, ErrOthersCanRead) {
		return chatAnswer{OthersCanRead: true}, nil
	}
	return chatAnswer{Session: session}, err
}

// Agent answers the agent of the discussion's chat.
func (d *Discussion) Agent(ctx context.Context, ask AgentAsk) AgentAnswer {
	text, err := d.agent(ctx, ask)
	out := AgentAnswer{ID: ask.ID, Text: text}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

func (d *Discussion) agent(ctx context.Context, ask AgentAsk) (string, error) {
	m, err := d.message()
	switch {
	case err != nil:
		return "", err
	case ask.Suggest != nil && ask.Suggest.Review != d.name():
		return "", fmt.Errorf("the discussion beside this chat is %q, not %q: read it again", d.name(), ask.Suggest.Review)
	case ask.Suggest != nil:
		return d.suggest(ctx, ask.Suggest.Comments)
	case ask.OthersCanRead:
		return "", errOthers
	case ask.Diff != "":
		return "", errors.New("a discussion has no diff: read the code in your working folder")
	}
	return fmt.Sprintf("Review name: %s\nIt is a GitHub discussion, without a change. Suggest an answer as a comment with the thread it "+
		"replies to, or without any for a new one.\n\n%s", d.name(), m.Material), nil
}

// suggest keeps what the agent wrote as drafts, which don't go out until the
// reader makes them theirs.
func (d *Discussion) suggest(ctx context.Context, comments []Suggestion) (string, error) {
	var drafts []store.Comment
	var refused []string
	for i, c := range comments {
		body := strings.TrimSpace(c.Text)
		draft, err := d.reply(c.Thread, body)
		if body == "" {
			err = errEmpty
		}
		if err != nil {
			refused = append(refused, fmt.Sprintf("Comment %d: %v.", i+1, err))
			continue
		}
		// A suggestion's own number keeps those made in one moment apart.
		draft.ID += "-" + strconv.Itoa(i)
		draft.Suggested, draft.Unselected = true, true
		drafts = append(drafts, draft)
	}
	_, err := d.save(ctx, func(st *store.ReviewState) {
		for _, draft := range drafts {
			if !slices.ContainsFunc(st.Comments, func(c store.Comment) bool { return c.ReplyTo == draft.ReplyTo && c.Body == draft.Body }) {
				st.Comments = append(st.Comments, draft)
			}
		}
	})
	if err != nil {
		return "", err
	}
	return suggested(len(drafts), refused), nil
}
