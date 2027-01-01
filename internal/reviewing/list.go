package reviewing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// listEvery is how often a list looks for news from trail watch and for
// settings changed elsewhere. Both are cheap to read.
const listEvery = time.Second

// ListOptions say whose pull requests to list.
type ListOptions struct {
	Version string
	Store   *store.Store
	// ConfigPath is the reviewer's config.toml.
	ConfigPath string
	// Hosts are the ones a repository may be followed on, beside those the
	// config lists.
	Hosts []string
	// Tell gets each part of the list when it changes, one call at a time.
	Tell func(part string, value json.RawMessage)
}

// List keeps a page's list of pull requests and its settings current.
type List struct {
	opts ListOptions
	conn *Conn

	mu      sync.Mutex
	pulls   []store.Pull
	polls   []store.Poll
	cfg     config.Config
	loaded  bool
	version int64
	problem string
	// sizing are the pull requests being measured.
	sizing map[pullRef]bool
	teller teller

	// measuring has a value while a pull request is measured, and guards greeted,
	// which is true once the server knows who asks.
	measuring chan struct{}
	greeted   bool
}

type pullRef struct {
	Host   string `json:"host"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

type (
	listPart struct {
		// Problem says why the list or the settings can't be read.
		Problem string     `json:"problem,omitempty"`
		Pulls   []listPull `json:"pulls"`
	}
	listPull struct {
		pullRef

		Discussion bool          `json:"discussion,omitempty"`
		Title      string        `json:"title"`
		Author     string        `json:"author"`
		URL        string        `json:"url"`
		Body       string        `json:"body,omitempty"`
		Section    store.Section `json:"section"`
		Event      string        `json:"event,omitempty"`
		// Tone is how pressing the event is.
		Tone    string    `json:"tone"`
		Reason  string    `json:"reason,omitempty"`
		Draft   bool      `json:"draft,omitempty"`
		Muted   bool      `json:"muted,omitempty"`
		Checks  string    `json:"checks,omitempty"`
		Failing []string  `json:"failing,omitempty"`
		Commits []string  `json:"commits,omitempty"`
		Answers []replied `json:"answers,omitempty"`
		Updated time.Time `json:"updated"`
		Size    *listSize `json:"size,omitempty"`
		Sizing  bool      `json:"sizing,omitempty"`
	}
	// replied is an answer somebody gave in a thread the reviewer took part in.
	replied struct {
		By   string `json:"by"`
		Path string `json:"path"`
		Line int    `json:"line,omitempty"`
	}
	listSize struct {
		store.Size

		// Older is true when the pull request changed since.
		Older bool `json:"older,omitempty"`
	}
	hostPart struct {
		Name string `json:"name"`
		AI   bool   `json:"ai"`
		// Listed is false for a host nothing was set for yet.
		Listed bool       `json:"listed"`
		Polled *time.Time `json:"polled,omitempty"`
		Error  string     `json:"error,omitempty"`
		Repos  []repoPart `json:"repos"`
	}
	repoPart struct {
		Name        string          `json:"name"`
		Watch       config.Watch    `json:"watch"`
		Notify      []config.Notify `json:"notify"`
		Drafts      bool            `json:"drafts"`
		Discussions bool            `json:"discussions"`
	}
)

// NewList makes a list over conn, which Run serves.
func NewList(conn *Conn, opts ListOptions) *List {
	return &List{
		opts: opts, conn: conn, sizing: map[pullRef]bool{}, measuring: make(chan struct{}, 1),
		teller: teller{tell: opts.Tell, sent: map[string]string{}},
	}
}

// Run keeps the list current until ctx is cancelled.
func (l *List) Run(ctx context.Context) {
	timer := time.NewTicker(listEvery)
	defer timer.Stop()
	for {
		l.read(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (l *List) read(ctx context.Context) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := config.Load(l.opts.ConfigPath)
	if err == nil {
		l.cfg = cfg
		err = l.readStore(ctx)
	}
	if ctx.Err() != nil {
		return
	}
	l.problem = ""
	if err != nil {
		l.problem = err.Error()
	}
	l.tell()
}

func (l *List) readStore(ctx context.Context) error {
	version, err := l.opts.Store.Version(ctx)
	if err != nil || l.loaded && version == l.version {
		return err
	}
	pulls, err := l.opts.Store.Pulls(ctx)
	if err != nil {
		return err
	}
	polls, err := l.opts.Store.Polls(ctx)
	if err != nil {
		return err
	}
	slices.SortStableFunc(pulls, ByEvent)
	l.pulls, l.polls, l.version, l.loaded = pulls, polls, version, true
	return nil
}

func (l *List) tell() {
	l.teller.say("settings", settingsOf(l.cfg))
	l.teller.say("hosts", l.hosts())
	if l.loaded || l.problem != "" {
		l.teller.say("list", l.list())
	}
}

func (l *List) list() listPart {
	out := listPart{Problem: l.problem, Pulls: []listPull{}}
	for _, p := range l.pulls {
		one := listPull{
			pullRef: pullRef{p.Host, p.Repo, p.Number}, Discussion: p.IsDiscussion(),
			Title: p.Title, Author: p.Author, URL: p.URL, Body: p.Body, Section: SectionOf(p), Event: Event(p), Tone: tone(p), Reason: p.Reason,
			Draft: p.Draft, Muted: p.Muted, Checks: strings.ToLower(p.Checks), Updated: p.UpdatedAt,
		}
		for _, c := range p.Failing {
			one.Failing = append(one.Failing, c.Name)
		}
		for _, c := range p.Since {
			one.Commits = append(one.Commits, c.Subject)
		}
		for _, th := range p.Threads {
			if th.Answered && !th.Resolved {
				one.Answers = append(one.Answers, replied{th.LastBy, th.Path, th.Line})
			}
		}
		if p.Size != nil {
			one.Size = &listSize{Size: *p.Size, Older: p.Size.Head != p.HeadSHA}
		}
		one.Sizing = l.sizing[one.pullRef]
		out.Pulls = append(out.Pulls, one)
	}
	return out
}

func tone(p store.Pull) string {
	switch {
	case p.Section == store.SectionWatching || p.Done || p.Draft:
		return "quiet"
	case Urgent(p):
		return "urgent"
	case p.Section == store.SectionYours && p.Badge != "":
		return "bad"
	}
	return "new"
}

func (l *List) hosts() []hostPart {
	out := []hostPart{}
	for _, h := range l.cfg.Hosts {
		part := hostPart{Name: h.Name, AI: h.AI, Listed: true, Repos: []repoPart{}}
		for _, p := range l.polls {
			if p.Host == h.Name {
				part.Polled, part.Error = &p.At, p.Error
			}
		}
		for _, r := range h.Repos {
			repo := repoPart{Name: r.Name, Watch: r.WatchWhat(), Notify: []config.Notify{}, Drafts: r.ListsDrafts(), Discussions: r.FollowsDiscussions()}
			for _, n := range alerts {
				if r.Notifies(n) {
					repo.Notify = append(repo.Notify, n)
				}
			}
			part.Repos = append(part.Repos, repo)
		}
		out = append(out, part)
	}
	for _, name := range l.opts.Hosts {
		if _, ok := l.cfg.Host(name); !ok {
			out = append(out, hostPart{Name: name, Repos: []repoPart{}})
		}
	}
	return out
}

var alerts = []config.Notify{config.NotifyRequests, config.NotifyReplies, config.NotifyPushes}

// Ask answers a page. docs/sessions.md describes each method.
func (l *List) Ask(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case "done":
		return ask(params, func(p struct {
			pullRef

			Done bool
		}) (any, error) {
			return l.change(ctx, l.opts.Store.MarkDone(ctx, p.Host, p.Repo, p.Number, p.Done))
		})
	case "mute":
		return ask(params, func(p struct {
			pullRef

			Muted bool
		}) (any, error) {
			return l.change(ctx, l.opts.Store.Mute(ctx, p.Host, p.Repo, p.Number, p.Muted))
		})
	case "size":
		return ask(params, func(p pullRef) (any, error) { return l.size(ctx, p) })
	case "settings":
		return ask(params, func(p settingsChange) (any, error) {
			return l.edit(ctx, func(cfg *config.Config) error {
				p.apply(cfg)
				return nil
			})
		})
	case "host":
		return ask(params, func(p struct {
			Host string
			AI   bool
		}) (any, error) {
			return l.editHost(ctx, p.Host, func(h *config.Host) error {
				h.AI = p.AI
				return nil
			})
		})
	case "forgetHost":
		return ask(params, func(p struct{ Host string }) (any, error) {
			return l.edit(ctx, func(cfg *config.Config) error {
				cfg.Hosts = slices.DeleteFunc(cfg.Hosts, func(h config.Host) bool { return h.Name == p.Host })
				return nil
			})
		})
	case "follow":
		return ask(params, func(p struct{ Host, Repo string }) (any, error) {
			return l.follow(ctx, p.Host, strings.TrimSpace(p.Repo))
		})
	case "unfollow":
		return ask(params, func(p struct{ Host, Repo string }) (any, error) {
			return l.editHost(ctx, p.Host, func(h *config.Host) error {
				h.Repos = slices.DeleteFunc(h.Repos, func(r config.Repo) bool { return r.Name == p.Repo })
				return nil
			})
		})
	case "repo":
		return ask(params, func(p repoChange) (any, error) { return l.changeRepo(ctx, p) })
	}
	return nil, fmt.Errorf("%w: %s", ErrAsk, method)
}

// change shows at once what was written to the store.
func (l *List) change(ctx context.Context, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	l.read(ctx)
	return struct{}{}, nil
}

func (l *List) edit(ctx context.Context, change func(*config.Config) error) (any, error) {
	l.mu.Lock()
	_, err := editConfig(l.opts.ConfigPath, change)
	l.mu.Unlock()
	return l.change(ctx, err)
}

var errNoHost = errors.New("this Pi doesn't follow repositories on that host")

// editHost changes a host's settings, which it gets when it has none.
func (l *List) editHost(ctx context.Context, name string, change func(*config.Host) error) (any, error) {
	return l.edit(ctx, func(cfg *config.Config) error {
		i := slices.IndexFunc(cfg.Hosts, func(h config.Host) bool { return h.Name == name })
		if i < 0 {
			if !slices.Contains(l.opts.Hosts, name) {
				return errNoHost
			}
			cfg.Hosts = append(cfg.Hosts, config.Host{Name: name})
			i = len(cfg.Hosts) - 1
		}
		return change(&cfg.Hosts[i])
	})
}

var (
	repoName     = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100}$`)
	errRepoName  = errors.New("a repository is owner/name")
	errFollowed  = errors.New("you follow this repository already")
	errNotListed = errors.New("you don't follow this repository")
)

func (l *List) follow(ctx context.Context, host, repo string) (any, error) {
	if !repoName.MatchString(repo) {
		return nil, errRepoName
	}
	return l.editHost(ctx, host, func(h *config.Host) error {
		if slices.ContainsFunc(h.Repos, func(r config.Repo) bool { return strings.EqualFold(r.Name, repo) }) {
			return errFollowed
		}
		h.Repos = append(h.Repos, config.Repo{Name: repo})
		return nil
	})
}

type repoChange struct {
	Host, Repo  string
	Watch       *config.Watch
	Notify      *[]config.Notify
	Drafts      *bool
	Discussions *bool
}

func (l *List) changeRepo(ctx context.Context, p repoChange) (any, error) {
	return l.editHost(ctx, p.Host, func(h *config.Host) error {
		i := slices.IndexFunc(h.Repos, func(r config.Repo) bool { return r.Name == p.Repo })
		if i < 0 {
			return errNotListed
		}
		r := &h.Repos[i]
		set(&r.Watch, p.Watch)
		if p.Drafts != nil {
			r.Drafts = p.Drafts
		}
		if p.Discussions != nil {
			r.Discussions = p.Discussions
		}
		if p.Notify != nil {
			switch r.Notify = *p.Notify; len(r.Notify) {
			case 0:
				r.Notify = []config.Notify{config.NotifyNone}
			case len(alerts):
				r.Notify = nil
			}
		}
		return nil
	})
}

var errNoCode = errors.New("a discussion has no code to measure")

// size opens the pull request's review for its paths, and records how big it is.
func (l *List) size(ctx context.Context, ref pullRef) (any, error) {
	pull, err := l.opts.Store.Pull(ctx, ref.Host, ref.Repo, ref.Number)
	if err != nil {
		return nil, err
	}
	if pull.IsDiscussion() {
		return nil, errNoCode
	}
	l.showSizing(ref, true)
	defer l.showSizing(ref, false)
	select {
	case l.measuring <- struct{}{}:
		defer func() { <-l.measuring }()
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting to measure: %w", ctx.Err())
	}
	size, err := l.measure(ctx, pull)
	if err != nil {
		return nil, err
	}
	return l.change(ctx, l.opts.Store.SetSize(ctx, ref.Host, ref.Repo, ref.Number, size))
}

func (l *List) showSizing(ref pullRef, on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if on {
		l.sizing[ref] = true
	} else {
		delete(l.sizing, ref)
	}
	l.tell()
}

func (l *List) measure(ctx context.Context, pull store.Pull) (size store.Size, err error) {
	l.mu.Lock()
	ignore := l.cfg.Review.Ignore
	l.mu.Unlock()
	var notes []Notification
	if !l.greeted {
		hello := protocol.InitializeParams{ProtocolVersion: protocol.Current, Client: protocol.Peer{Name: "trail", Version: l.opts.Version}}
		if err := l.call(ctx, protocol.MethodInitialize, hello, nil, &notes); err != nil {
			return store.Size{}, err
		}
		l.greeted = true
	}
	var opened protocol.OpenResult
	params := protocol.OpenParams{Ignore: ignore, Pull: &protocol.PullRequest{Host: pull.Host, Repo: pull.Repo, Number: pull.Number}}
	if err := l.call(ctx, protocol.MethodReviewOpen, params, &opened, &notes); err != nil {
		return store.Size{}, err
	}
	defer func() {
		err = errors.Join(err, l.call(ctx, protocol.MethodReviewClose, map[string]any{"review": opened.Review}, nil, &notes))
	}()
	changes := 0
	for _, n := range opened.Nodes {
		if n.Status != protocol.NodeContext {
			changes++
		}
	}
	for {
		if len(notes) == 0 {
			select {
			case <-ctx.Done():
				return store.Size{}, fmt.Errorf("measuring: %w", ctx.Err())
			case <-l.conn.Done:
				return store.Size{}, errClosed
			case n := <-l.conn.Notes:
				notes = append(notes, n)
			}
		}
		paths, err := finalPaths(notes[0], opened.Review)
		if notes = notes[1:]; err != nil {
			return store.Size{}, err
		}
		if paths != nil {
			return Measure(*paths, changes, opened.Commits.Head), nil
		}
	}
}

// finalPaths are the paths n brings when it is the last word on review.
func finalPaths(n Notification, review protocol.ReviewID) (*protocol.Paths, error) {
	switch n.Method {
	case protocol.NotifyPaths:
		var paths protocol.Paths
		if err := json.Unmarshal(n.Params, &paths); err != nil {
			return nil, fmt.Errorf("decoding %s: %w", n.Method, err)
		}
		if paths.Review != review || !paths.Final {
			return nil, nil
		}
		if len(paths.Failed) > 0 {
			return nil, fmt.Errorf("the %s call paths couldn't be found: %s", paths.Failed[0].Language, paths.Failed[0].Reason)
		}
		return &paths, nil
	case protocol.NotifyFailed:
		var failed protocol.Failed
		if err := json.Unmarshal(n.Params, &failed); err != nil {
			return nil, fmt.Errorf("decoding %s: %w", n.Method, err)
		}
		if failed.Review == review {
			return nil, errors.New(failed.Error.Message)
		}
	}
	return nil, nil
}

// call is conn.Call while nothing else takes the notifications, which would
// hold up its answer.
func (l *List) call(ctx context.Context, method string, params, out any, notes *[]Notification) error {
	answered := make(chan error, 1)
	var calling sync.WaitGroup
	defer calling.Wait()
	guard.Go(ctx, &calling, func() { answered <- l.conn.Call(ctx, method, params, out) })
	for {
		select {
		case err := <-answered:
			if err != nil {
				return errors.New(reason(err))
			}
			return nil
		case n := <-l.conn.Notes:
			*notes = append(*notes, n)
		}
	}
}
