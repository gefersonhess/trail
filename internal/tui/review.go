package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// review is one open review: what the server said about it, the reviewer's
// state in it, and where they are.
type review struct {
	target   Review
	stateKey store.Key

	opened   *protocol.OpenResult
	progress *protocol.Progress
	paths    *protocol.Paths
	failed   *protocol.Failed
	err      error
	// early holds notifications that came before the review/open answer
	// named the review; they are applied once it does.
	early []notification
	// away is the reviewer's last visit when that was long ago.
	away visit

	nodes map[string]protocol.Node
	hunks map[string]protocol.Hunk
	files map[string]protocol.File
	diffs map[string]*diffDoc
	// loading holds the files whose diff has been asked for.
	loading map[string]bool
	// missing holds the files the server found no head version of.
	missing map[string]bool

	state store.ReviewState

	pull    *forge.PullRequest
	viewer  string
	pullErr error
	commits []protocol.Commit
	// stored is the inbox's copy of the pull request: its title, author and
	// why it's there, when GitHub isn't answering.
	stored      *store.Pull
	projections *protocol.ProjectionsResult
	// stateUnread is true when the saved state couldn't be read. Saving would
	// replace it, so nothing is.
	stateUnread bool
	// unsaved is true while saving fails, so only the first one interrupts.
	unsaved bool
	// sinceOnly limits the overview to what changed since the last review.
	sinceOnly bool
	// aiRun tracks a background AI run; aiErr keeps the last error visible.
	aiRun    aiState
	aiErr    string
	ai       aiView
	sending  bool
	sentURL  string
	reopened string

	graphLimit int

	wb workbench
	pv pathView
	// foldComments hides the comment and thread boxes under every line but
	// the cursor's, leaving the gutter's ● to mark them; it lasts the
	// whole review, across paths.
	foldComments bool
	// mdSource shows Markdown files as source for the rest of the review,
	// or rendered when review.render_markdown is off; p switches it.
	mdSource bool
	// imagesLoaded counts the Markdown images that have arrived, so
	// rendered lines are laid out again with them.
	imagesLoaded int
	pictures     map[pictureKey]*picture
	popup        *popup
	threads      threadList
	aiPane       aiList
	// jumped is set when a path just completed opened the next, so the next
	// path completing as it opens doesn't jump again before a key.
	jumped bool
	// lastResolved is what x last did, for u to undo.
	lastResolved *resolvedMsg
	send         sendList
	// adrift are the drafts whose line's text is no longer in their file,
	// by id.
	adrift map[string]bool
	cl     commitList

	// disc is the discussion this review reads, when it is one (ADR 0026).
	disc       *forge.Discussion
	discErr    error
	discLoaded bool
	dv         discussionView

	nextSave  uint64
	saveMu    sync.Mutex
	lastSaved uint64
}

func newReview(target Review, opts Options) *review {
	key := store.LocalKey(target.Repo, target.Base, target.Head)
	if target.Pull != nil {
		key = store.PullKey(target.Pull.Host, target.Pull.Repo, target.Pull.Number)
	}
	if d := target.Discussion; d != nil {
		key = store.DiscussionKey(d.Host, d.Repo, d.Number)
	}
	if target.scope != scopeNone {
		key = target.folderKey()
	}
	r := &review{target: target, stateKey: key, graphLimit: opts.Config.GraphLimit(), wb: workbench{allOpen: opts.Page}}
	r.forget()
	return r
}

// forget drops what the server said of the change.
func (r *review) forget() {
	r.opened, r.progress, r.paths, r.failed = nil, nil, nil, nil
	r.nodes, r.hunks, r.files = map[string]protocol.Node{}, map[string]protocol.Hunk{}, map[string]protocol.File{}
	r.diffs, r.loading, r.missing, r.adrift = map[string]*diffDoc{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
}

func (r *review) limit() int {
	if r.graphLimit > 0 {
		return r.graphLimit
	}
	return config.DefaultGraphLimit
}

type (
	openedMsg struct {
		// stateErr is why the saved review state is missing.
		stateErr error
		result   protocol.OpenResult
		state    store.ReviewState
		stored   *store.Pull
	}
	diffMsg struct {
		// review is the server's name for the review it was asked of.
		review protocol.ReviewID
		path   string
		result protocol.FileDiffResult
		err    error
	}
	pullMsg struct {
		pull   forge.PullRequest
		viewer string
		err    error
	}
	savedMsg   struct{ err error }
	commitsMsg struct {
		commits []protocol.Commit
		err     error
	}
)

func (a *App) openReview() tea.Cmd {
	r := a.review
	if r.target.Discussion != nil {
		return a.openDiscussion()
	}
	open := a.do(func(ctx context.Context) tea.Msg {
		var state store.ReviewState
		var stored *store.Pull
		var stateErr error
		if a.opts.Store != nil {
			var err error
			state, err = a.opts.Store.ReviewState(ctx, r.stateKey)
			if err != nil {
				stateErr = err
			}
			if p := r.target.Pull; p != nil {
				pull, err := a.opts.Store.Pull(ctx, p.Host, p.Repo, p.Number)
				if err == nil {
					stored = &pull
				}
			}
		}
		result, err := a.openOnServer(ctx, r.target.params(a.opts.Config.Review.Ignore, state.ReviewedHead))
		if err != nil {
			return failedMsg{what: "open the review", err: err}
		}
		return openedMsg{result: result, state: state, stateErr: stateErr, stored: stored}
	})
	return tea.Batch(open, a.loadPull())
}

// loadPull reads the pull request and its threads, when the review is one.
func (a *App) loadPull() tea.Cmd {
	r := a.review
	if r.target.Pull == nil || a.opts.Forge == nil {
		return nil
	}
	ref := *r.target.Pull
	gh := a.opts.Forge(ref.Host)
	if gh == nil {
		return nil
	}
	return a.do(func(ctx context.Context) tea.Msg {
		p, viewer, err := gh.Pull(ctx, ref.Repo, ref.Number)
		return pullMsg{pull: p, viewer: viewer, err: err}
	})
}

func (r *review) update(a *App, msg tea.Msg) tea.Cmd {
	return r.holdRail(func() tea.Cmd { return r.updateMsg(a, msg) })
}

func (r *review) updateMsg(a *App, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case openedMsg:
		r.opened = &msg.result
		r.state = msg.state
		if msg.stateErr != nil {
			r.leaveUnread(a, msg.stateErr)
		}
		r.stored = msg.stored
		r.index(msg.result.Nodes)
		for _, h := range msg.result.Hunks {
			r.hunks[h.ID] = h
		}
		for _, f := range msg.result.Files {
			r.files[f.Path] = f
		}
		for _, n := range r.early {
			r.note(a, n)
		}
		r.early = nil
		if away := longAgo(r.state, time.Now()); away != (visit{}) {
			r.away = away
		}
		r.state.LastHead, r.state.Opened = msg.result.Commits.Head, time.Now()
		return tea.Batch(a.save(), a.loadProjections(), a.loadCommits(), r.loadCommented(a))
	case diffMsg:
		if r.opened == nil || msg.review != r.opened.Review {
			return nil
		}
		delete(r.loading, msg.path)
		var answer protocol.ErrorObject
		if errors.As(msg.err, &answer) && answer.Code == protocol.FileNotFound {
			r.missing[msg.path] = true
			r.placeComments(msg.path, nil)
			return nil
		}
		if msg.err != nil {
			a.fail("load a diff", msg.err)
			return nil
		}
		r.diffs[msg.path] = newDiffDoc(msg.path, msg.result)
		if r.pv.current().file == msg.path {
			r.pv.firstChange(a, r)
		}
		r.pv.clamp(a)
		var saved tea.Cmd
		drafts, suggestions := r.placeComments(msg.path, r.diffs[msg.path]), r.placeFindings(msg.path, r.diffs[msg.path])
		if drafts || suggestions {
			saved = a.save()
		}
		return tea.Batch(saved, r.markSeen(a), r.loadPictures(a, msg.path))
	case pictureMsg:
		return r.gotPicture(a, msg)
	case pullMsg:
		if msg.err != nil {
			r.pullErr = msg.err
			a.fail("read the pull request from GitHub", msg.err)
			return nil
		}
		r.pull = &msg.pull
		r.viewer = msg.viewer
		return nil
	case aiMsg, askedMsg:
		return r.updateAI(a, msg)
	case discussedMsg:
		r.discussed(a, msg)
		return nil
	case projectionsMsg:
		if msg.err != nil {
			a.fail("load the projections", msg.err)
			return nil
		}
		r.projections = &msg.result
		return nil
	case savedMsg:
		if msg.err != nil {
			if !r.unsaved {
				a.fail("save your review", msg.err)
			}
		}
		r.unsaved = msg.err != nil
		return nil
	case commitsMsg:
		if msg.err != nil {
			a.fail("load the commits", msg.err)
			return nil
		}
		r.commits = msg.commits
		return nil
	case peekMsg, fileTextMsg, sentMsg, postedMsg, resolvedMsg, editMsg:
		return r.updatePopups(a, msg)
	case discussionMsg, discussionSentMsg:
		return r.updateDiscussion(a, msg)
	}
	return nil
}

func (r *review) index(nodes []protocol.Node) {
	for _, n := range nodes {
		r.nodes[n.ID] = n
	}
}

func (r *review) note(a *App, n notification) {
	if r.opened == nil {
		r.early = append(r.early, n)
		return
	}
	id := r.opened.Review
	switch n.method {
	case protocol.NotifyProgress:
		var p protocol.Progress
		if err := decode(n, &p); err != nil {
			a.fail("read the server's answer", err)
		} else if p.Review == id {
			r.progress = &p
		}
	case protocol.NotifyPaths:
		var p protocol.Paths
		if err := decode(n, &p); err != nil {
			a.fail("read the server's answer", err)
		} else if p.Review == id {
			r.paths = &p
			r.index(p.Nodes)
			for _, f := range p.Failed {
				a.refuse("find the "+f.Language+" paths", f.Reason)
			}
			if n := len(p.Incomplete); n > 0 {
				why := p.Incomplete[0].Reason
				if n > 1 {
					why += fmt.Sprintf(" (and %d more)", n-1)
				}
				a.refuse("find every caller", why)
			}
		}
	case protocol.NotifyFailed:
		var f protocol.Failed
		if err := decode(n, &f); err != nil {
			a.fail("read the server's answer", err)
		} else if f.Review == id {
			r.failed = &f
			a.fail("find the paths", f.Error)
		}
	}
}

// leaveUnread opens the review without its saved state, which it keeps as is.
func (r *review) leaveUnread(a *App, err error) {
	r.stateUnread = true
	a.fail("load your saved drafts and progress, so nothing in this review will be saved", err)
}

// save writes the review state to the store, skipping snapshots superseded by
// a newer save.
func (a *App) save() tea.Cmd {
	r := a.review
	if a.opts.Store == nil || r == nil || r.stateUnread {
		return nil
	}
	r.nextSave++
	seq := r.nextSave
	state, key := cloneState(r.state), r.stateKey
	return a.do(func(ctx context.Context) tea.Msg {
		r.saveMu.Lock()
		defer r.saveMu.Unlock()
		if seq <= r.lastSaved {
			return savedMsg{}
		}
		err := a.opts.Store.SaveReviewState(ctx, key, state)
		if err == nil {
			r.lastSaved = seq
		}
		return savedMsg{err: err}
	})
}

func cloneState(s store.ReviewState) store.ReviewState {
	out := s
	out.Seen = maps.Clone(s.Seen)
	out.Positions = maps.Clone(s.Positions)
	out.Comments = slices.Clone(s.Comments)
	out.Findings = maps.Clone(s.Findings)
	out.Read = maps.Clone(s.Read)
	if s.AI != nil {
		ai := *s.AI
		ai.Findings = slices.Clone(s.AI.Findings)
		ai.Asked = slices.Clone(s.AI.Asked)
		out.AI = &ai
	}
	return out
}

// loadDiff asks for a file's diff once. A file outside the diff, which a
// context step can be in, comes as its head lines, all unchanged.
func (a *App) loadDiff(path string) tea.Cmd {
	r := a.review
	if r.opened == nil || r.diffs[path] != nil || r.loading[path] {
		return nil
	}
	f, changed := r.files[path]
	if changed && f.Binary {
		return nil
	}
	r.loading[path] = true
	id := r.opened.Review
	if !changed {
		return a.do(func(ctx context.Context) tea.Msg {
			var res protocol.FileResult
			err := a.request(ctx, protocol.MethodReviewFile, map[string]any{"review": id, "side": protocol.SideHead, "path": path}, &res)
			return diffMsg{review: id, path: path, result: unchanged(res.Lines), err: err}
		})
	}
	return a.do(func(ctx context.Context) tea.Msg {
		var result protocol.FileDiffResult
		err := a.request(ctx, protocol.MethodReviewFileDiff, map[string]any{"review": id, "path": path}, &result)
		return diffMsg{review: id, path: path, result: result, err: err}
	})
}

// unchanged is a file's lines as a diff with nothing in it.
func unchanged(lines []string) protocol.FileDiffResult {
	rows := make([]protocol.DiffRow, len(lines))
	for i := range lines {
		rows[i] = protocol.DiffRow{Old: i + 1, New: i + 1}
	}
	return protocol.FileDiffResult{Engine: protocol.EngineLine, OldLines: lines, NewLines: lines, Rows: rows}
}

func (a *App) loadCommits() tea.Cmd {
	r := a.review
	if r.opened == nil {
		return nil
	}
	id := r.opened.Review
	return a.do(func(ctx context.Context) tea.Msg {
		var result protocol.CommitsResult
		err := a.request(ctx, protocol.MethodReviewCommits, map[string]any{"review": id}, &result)
		return commitsMsg{commits: result.Commits, err: err}
	})
}

// changedNodes are the nodes the change touches, as opposed to the context
// nodes paths pass through.
func (r *review) changedNodes() []protocol.Node {
	var out []protocol.Node
	for _, n := range r.nodes {
		if n.Status != protocol.NodeContext {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b protocol.Node) int {
		if a.Path != b.Path {
			if a.Path < b.Path {
				return -1
			}
			return 1
		}
		return a.Lines[0] - b.Lines[0]
	})
	return out
}

// seen reports whether every hunk of a node has been seen.
func (r *review) seen(n protocol.Node) bool {
	if len(n.Hunks) == 0 {
		return false
	}
	for _, h := range n.Hunks {
		if !r.state.Seen[h] {
			return false
		}
	}
	return true
}

func (r *review) seenCount() (seen, total int) {
	for id := range r.hunks {
		total++
		if r.state.Seen[id] {
			seen++
		}
	}
	return seen, total
}

func (r *review) markHunks(ids []string, seen bool) bool {
	changed := false
	for _, id := range ids {
		if r.state.Seen[id] == seen {
			continue
		}
		if r.state.Seen == nil {
			r.state.Seen = map[string]bool{}
		}
		if seen {
			r.state.Seen[id] = true
		} else {
			delete(r.state.Seen, id)
		}
		changed = true
	}
	return changed
}

// thread is a pull request's review thread on a line of a file.
func (r *review) threadsAt(path string, line int) []forge.Thread {
	if r.pull == nil {
		return nil
	}
	var out []forge.Thread
	for _, t := range r.pull.Threads {
		if t.Path == path && t.Line == line && line != 0 {
			out = append(out, t)
		}
	}
	return out
}

func (r *review) commentsAt(path string, side store.Side, line int) []int {
	var out []int
	for i, c := range r.state.Comments {
		last := max(c.Line, c.EndLine)
		if c.Path == path && c.Side == side && line >= c.Line && line <= last && !c.Sent {
			out = append(out, i)
		}
	}
	return out
}

func newCommentID() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}

func (r *review) title() string {
	switch {
	case r.target.scope != scopeNone:
		return r.folderTitle()
	case r.pull != nil:
		return r.pull.Title
	case r.stored != nil && r.stored.Title != "":
		return r.stored.Title
	}
	return r.target.Base + ".." + r.target.Head
}

func (r *review) label() string {
	p := r.target.Pull
	if p == nil {
		return r.title()
	}
	if r.pull == nil && (r.stored == nil || r.stored.Title == "") {
		return fmt.Sprintf("#%d %s", p.Number, p.Repo)
	}
	return fmt.Sprintf("#%d %s", p.Number, r.title())
}

// gone says why path has no version at the review's head, or "" when it has.
func (r *review) gone(path string) string {
	if f, ok := r.files[path]; ok && f.Status == protocol.FileDeleted {
		return "deleted in this pull request"
	}
	for _, f := range r.files {
		if f.OldPath == path && f.Status == protocol.FileRenamed {
			return "moved to " + f.Path
		}
	}
	if r.missing[path] {
		return "deleted or moved in a later commit"
	}
	return ""
}
