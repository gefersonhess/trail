package reviewing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

const (
	stateEvery  = 2 * time.Second
	folderEvery = 3 * time.Second
	// folderShare is how much longer than reading a folder took to wait before
	// reading it again.
	folderShare = 10
	pullEvery   = 2 * time.Minute
	configEvery = 5 * time.Second
)

// Scope is which of a folder's changes a review covers.
type Scope string

const (
	ScopeUncommitted Scope = "uncommitted"
	ScopeBranch      Scope = "branch"
)

// SessionOptions say what to review and for whom. Either Pull or Folder is set.
type SessionOptions struct {
	Version string
	Pull    *protocol.PullRequest
	Folder  string
	Store   *store.Store
	// Forge reads the pull request as the reviewer.
	Forge *forge.Client
	// ConfigPath is the reviewer's config.toml.
	ConfigPath string
	// Chat says something in the review's own chat, which it opens, and answers
	// with the chat's session. Nil when there is no agent to talk to.
	Chat func(ctx context.Context, m ChatMessage) (session string, err error)
	// Tell gets each part of the review when it changes, one call at a time.
	Tell func(part string, value json.RawMessage)
}

// Session is a review kept open for a page: it loads and saves the reviewer's
// state, follows the pull request or the folder, and says what changed.
type Session struct {
	opts SessionOptions
	conn *Conn
	key  store.Key

	// applies are results of work, each to be applied with mu held.
	applies chan func(ctx context.Context)
	nudge   chan struct{}
	working sync.WaitGroup

	mu sync.Mutex
	// shown is the version on screen, and next a newer one that takes its
	// place once it has its paths.
	shown, next *version
	opening     bool
	// skipped is a head that couldn't be opened, so it isn't tried each time.
	skipped string
	early   []Notification
	state   store.ReviewState
	unread  bool
	// saves counts them, so a state read before one isn't taken after it.
	saves  int
	stored *store.Pull
	pull   *forge.PullRequest
	viewer string
	folder protocol.FolderResult
	scope  Scope
	// run is the part of the commits to review, nil for the whole change.
	run *commitRun
	// commits are the whole change's, up to its head.
	commits  []protocol.Commit
	head     string
	failure  string
	problems map[string]string
	// adrift are the drafts whose line's text is gone from the version on screen.
	adrift  map[string]bool
	sending bool
	cfg     config.Config
	away    Visit
	teller  teller
	// sawHead is the head the inbox last heard was looked at.
	sawHead string
}

// version is the change at one head.
type version struct {
	Review
	head string
	// ignore are the files it was asked to leave out.
	ignore   []string
	progress *protocol.Progress
	failed   string
	final    bool
	files    map[string]*file
	run      *commitRun
	// projections is empty until the server answered.
	projections protocol.ProjectionsResult
	// told is true once the page has its outline as it is.
	told bool
}

type file struct {
	diff  protocol.FileDiffResult
	lines []Line
}

// NewSession makes a session over conn, which Run serves.
func NewSession(conn *Conn, opts SessionOptions) *Session {
	s := &Session{
		opts: opts, conn: conn, scope: ScopeUncommitted,
		applies: make(chan func(context.Context)), nudge: make(chan struct{}, 1),
		problems: map[string]string{}, adrift: map[string]bool{}, teller: teller{tell: opts.Tell, sent: map[string]string{}},
	}
	if p := opts.Pull; p != nil {
		s.key = store.PullKey(p.Host, p.Repo, p.Number)
	}
	return s
}

// Run opens the review and follows it until ctx is cancelled or the connection
// ends.
func (s *Session) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer s.working.Wait()
	defer cancel()
	s.work(ctx, s.begin)

	state := time.NewTicker(stateEvery)
	defer state.Stop()
	settings := time.NewTicker(configEvery)
	defer settings.Stop()
	follow := time.NewTimer(pullEvery)
	defer follow.Stop()
	if s.opts.Folder != "" {
		follow.Reset(folderEvery)
	}
	following := false
	read := func() {
		if following {
			return
		}
		following = true
		s.work(ctx, func(ctx context.Context) func(context.Context) {
			start := time.Now()
			apply := s.look(ctx)
			wait := pullEvery
			if s.opts.Folder != "" {
				wait = max(folderEvery, time.Since(start)*folderShare)
			}
			return func(ctx context.Context) {
				following = false
				follow.Reset(wait)
				apply(ctx)
			}
		})
	}
	var seen int64
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.conn.Done:
			return nil
		case apply := <-s.applies:
			s.locked(func() { apply(ctx) })
		case n := <-s.conn.Notes:
			s.locked(func() { s.note(ctx, n) })
		case <-follow.C:
			read()
		case <-s.nudge:
			read()
		case <-state.C:
			now, err := s.opts.Store.Version(ctx)
			if err != nil || now == seen {
				continue
			}
			seen = now
			s.work(ctx, s.reread)
		case <-settings.C:
			s.work(ctx, s.readConfig)
		}
	}
}

// work runs f beside the session, which must keep reading the server's
// notifications, and applies what it returns.
func (s *Session) work(ctx context.Context, f func(ctx context.Context) func(ctx context.Context)) {
	guard.Go(ctx, &s.working, func() {
		apply := f(ctx)
		select {
		case s.applies <- apply:
		case <-ctx.Done():
		case <-s.conn.Done:
		}
	})
}

func (s *Session) locked(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
	s.tell()
}

func (s *Session) begin(ctx context.Context) func(context.Context) {
	err := s.conn.Call(ctx, protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.Current, Client: protocol.Peer{Name: "trail", Version: s.opts.Version},
	}, nil)
	if err != nil {
		return func(context.Context) { s.failure = reason(err) }
	}
	var stored *store.Pull
	var folder protocol.FolderResult
	key := s.key
	if p := s.opts.Pull; p != nil {
		if pull, err := s.opts.Store.Pull(ctx, p.Host, p.Repo, p.Number); err == nil {
			stored = &pull
		}
	} else {
		if folder, err = s.readFolder(ctx); err != nil {
			return func(context.Context) { s.failure = reason(err) }
		}
		key = store.LocalKey(s.opts.Folder, "worktree", folder.Branch)
	}
	state, err := s.opts.Store.ReviewState(ctx, key)
	settings := s.readConfig(ctx)
	return func(ctx context.Context) {
		settings(ctx)
		s.away = LongAgo(state, time.Now())
		s.key, s.stored, s.state, s.folder = key, stored, state, folder
		if err != nil {
			s.unread = true
			s.problems["state"] = "Your saved drafts and progress can't be read, so nothing in this review will be saved: " + err.Error()
		}
		if s.opts.Folder != "" && folder.Snapshot == folder.Head && folder.Trunk != "" {
			s.scope = ScopeBranch
		}
		s.open(ctx)
		s.Refresh()
	}
}

func (s *Session) readFolder(ctx context.Context) (protocol.FolderResult, error) {
	var out protocol.FolderResult
	err := s.conn.Call(ctx, protocol.MethodFolderRead, protocol.FolderParams{Path: s.opts.Folder}, &out)
	return out, err
}

// Refresh looks for news now rather than at the next turn.
func (s *Session) Refresh() {
	select {
	case s.nudge <- struct{}{}:
	default:
	}
}

// look asks for the newest head, and for a pull request its threads.
func (s *Session) look(ctx context.Context) func(context.Context) {
	if s.opts.Folder != "" {
		folder, err := s.readFolder(ctx)
		return func(ctx context.Context) {
			if s.problem("folder", "This folder can't be read", err) {
				return
			}
			s.folder = folder
			s.openNewer(ctx)
		}
	}
	p := s.opts.Pull
	pull, viewer, err := s.opts.Forge.Pull(ctx, p.Repo, p.Number)
	return func(ctx context.Context) {
		if s.problem("pull", "GitHub didn't show the pull request", err) {
			return
		}
		s.pull, s.viewer = &pull, viewer
		s.openNewer(ctx)
	}
}

func (s *Session) problem(name, what string, err error) bool {
	if err == nil {
		delete(s.problems, name)
		return false
	}
	s.problems[name] = what + ": " + reason(err)
	return true
}

// target is what to open now, and the head it is at when that is known.
func (s *Session) target() (params protocol.OpenParams, head string) {
	params = protocol.OpenParams{Ignore: s.cfg.Review.Ignore, Previous: s.state.ReviewedHead}
	if s.opts.Folder == "" {
		params.Pull = s.opts.Pull
	} else {
		params.RepoPath = s.opts.Folder
	}
	if run := s.run; run != nil {
		params.Previous, params.Base, params.Head = "", run.First+"^", run.Last
		return params, params.Base + ".." + params.Head
	}
	if s.opts.Folder == "" {
		if s.pull != nil {
			head = s.pull.HeadSHA
		}
		return params, head
	}
	params.Base, params.Head = s.folder.Head, s.folder.Snapshot
	if s.scope == ScopeBranch {
		params.Base = s.folder.Trunk
	}
	return params, params.Base + ".." + params.Head
}

func (s *Session) openNewer(ctx context.Context) {
	params, head := s.target()
	if s.shown != nil && (head == s.skipped || head == s.shown.head && slices.Equal(params.Ignore, s.shown.ignore)) {
		return
	}
	s.open(ctx)
}

// open opens the newest version, behind the one on screen when there is one.
func (s *Session) open(ctx context.Context) {
	if s.opening || s.next != nil {
		return
	}
	s.opening = true
	scope, run := s.scope, s.run
	params, head := s.target()
	s.work(ctx, func(ctx context.Context) func(context.Context) {
		result, err := Open(ctx, s.conn, params)
		return func(ctx context.Context) {
			if scope != s.scope || run != s.run {
				s.opening, s.early = false, nil
				if err == nil {
					s.close(ctx, result.Review)
				}
				s.openNewer(ctx)
				return
			}
			s.opened(ctx, head, params.Ignore, result, err)
		}
	})
}

func (s *Session) opened(ctx context.Context, head string, ignore []string, result protocol.OpenResult, err error) {
	s.opening = false
	if err != nil {
		s.skipped = head
		what := "The newest version couldn't be opened"
		switch {
		case s.shown == nil:
			s.failure = reason(err)
			return
		case s.run != s.shown.run:
			s.run, what = s.shown.run, "Those commits couldn't be opened"
		}
		s.problem("open", what, err)
		return
	}
	s.failure = ""
	delete(s.problems, "open")
	v := &version{head: head, run: s.run, ignore: ignore, files: map[string]*file{}, Review: Review{
		Opened: &result, Nodes: map[string]protocol.Node{}, Hunks: map[string]protocol.Hunk{}, Files: map[string]protocol.File{},
	}}
	if s.opts.Pull != nil && s.run == nil {
		v.head = result.Commits.Head
	}
	v.Index(result.Nodes)
	for _, h := range result.Hunks {
		v.Hunks[h.ID] = h
	}
	for _, f := range result.Files {
		v.Files[f.Path] = f
	}
	switch {
	case s.shown == nil:
		s.show(ctx, v)
		s.saw(ctx)
	case s.shown.run != v.run:
		s.show(ctx, v)
	default:
		s.next = v
	}
	early := s.early
	s.early = nil
	for _, n := range early {
		s.note(ctx, n)
	}
}

// show puts v on screen.
func (s *Session) show(ctx context.Context, v *version) {
	if old := s.shown; old != nil {
		s.close(ctx, old.Opened.Review)
	}
	s.shown, s.next, s.adrift = v, nil, map[string]bool{}
	s.follow(ctx)
	s.project(ctx, v)
	if v.run != nil {
		return
	}
	s.save(ctx, func(st *store.ReviewState) { st.LastHead, st.Opened = v.Opened.Commits.Head, time.Now() })
	s.work(ctx, func(ctx context.Context) func(context.Context) {
		var out protocol.CommitsResult
		err := s.conn.Call(ctx, protocol.MethodReviewCommits, map[string]any{"review": v.Opened.Review}, &out)
		return func(context.Context) {
			if v != s.shown && (err != nil || s.shown.run == nil) {
				return
			}
			if !s.problem("commits", "The commits can't be listed", err) {
				s.commits, s.head = out.Commits, v.Opened.Commits.Head
			}
		}
	})
}

// saw tells the inbox that the reviewer looked at the version on screen. One
// that came while nobody was at the page isn't seen.
func (s *Session) saw(ctx context.Context) {
	p, head := s.opts.Pull, s.shown.Opened.Commits.Head
	if p == nil || s.shown.run != nil || head == s.sawHead {
		return
	}
	s.sawHead = head
	if err := s.opts.Store.MarkSeen(ctx, p.Host, p.Repo, p.Number, head); err != nil && !errors.Is(err, store.ErrNotFound) {
		logging.From(ctx).Warn("review.mark_seen", "error", err)
	}
}

// follow puts the drafts on their lines, which takes reading their files.
func (s *Session) follow(ctx context.Context) {
	if len(s.draftPaths()) == 0 {
		return
	}
	s.work(ctx, func(ctx context.Context) func(context.Context) {
		s.placeAll(ctx)
		return func(context.Context) {}
	})
}

func (s *Session) close(ctx context.Context, id protocol.ReviewID) {
	s.work(ctx, func(ctx context.Context) func(context.Context) {
		if err := s.conn.Call(ctx, protocol.MethodReviewClose, map[string]any{"review": id}, nil); err != nil {
			logging.From(ctx).Warn("review.close", "error", err)
		}
		return func(context.Context) {}
	})
}

func (s *Session) note(ctx context.Context, n Notification) {
	var about struct {
		Review protocol.ReviewID `json:"review"`
	}
	if err := json.Unmarshal(n.Params, &about); err != nil {
		logging.From(ctx).Warn("review.note_unreadable", "method", n.Method, "error", err)
		return
	}
	var v *version
	for _, known := range []*version{s.shown, s.next} {
		if known != nil && known.Opened.Review == about.Review {
			v = known
		}
	}
	if v == nil {
		if s.opening {
			s.early = append(s.early, n)
		}
		return
	}
	if err := v.note(n); err != nil {
		logging.From(ctx).Warn("review.note_unreadable", "method", n.Method, "error", err)
		return
	}
	if v == s.next && v.final {
		s.show(ctx, v)
	}
}

func (v *version) note(n Notification) error {
	var err error
	switch n.Method {
	case protocol.NotifyProgress:
		var p protocol.Progress
		err = json.Unmarshal(n.Params, &p)
		v.progress = &p
	case protocol.NotifyPaths:
		var p protocol.Paths
		if err = json.Unmarshal(n.Params, &p); err == nil {
			v.Paths, v.final = &p, p.Final
			v.Index(p.Nodes)
			v.told = false
		}
	case protocol.NotifyFailed:
		var f protocol.Failed
		err = json.Unmarshal(n.Params, &f)
		v.failed, v.final = f.Error.Message, true
	}
	if err != nil {
		return fmt.Errorf("decoding %s: %w", n.Method, err)
	}
	return nil
}

// reread picks up what another screen saved.
func (s *Session) reread(ctx context.Context) func(context.Context) {
	s.mu.Lock()
	key, ready, saves := s.key, s.shown != nil && !s.unread, s.saves
	s.mu.Unlock()
	if !ready {
		return func(context.Context) {}
	}
	state, err := s.opts.Store.ReviewState(ctx, key)
	return func(ctx context.Context) {
		if err != nil {
			logging.From(ctx).Warn("review.reread", "error", err)
			return
		}
		if saves == s.saves {
			s.state = state
			s.follow(ctx)
		}
	}
}

// save changes the reviewer's state in the store, and here to what the store
// then has.
func (s *Session) save(ctx context.Context, change func(*store.ReviewState)) {
	if s.unread {
		change(&s.state)
		return
	}
	state, err := s.opts.Store.ChangeReviewState(ctx, s.key, func(st store.ReviewState) store.ReviewState {
		change(&st)
		return st
	})
	if s.problem("save", "Your review couldn't be saved", err) {
		change(&s.state)
		return
	}
	s.state = state
	s.saves++
}

// reason is err in the words a reader should see.
func reason(err error) string {
	var answer protocol.ErrorObject
	if errors.As(err, &answer) {
		return answer.Message
	}
	return err.Error()
}
