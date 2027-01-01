package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// folderEvery is how often a folder's review looks for edits. Reading a big
// folder slows it down, to folderShare of the time.
const (
	folderEvery = 3 * time.Second
	folderShare = 10
)

// folderScope is what a review of Options.Folder covers.
type folderScope int

const (
	// scopeNone is a review of something else.
	scopeNone folderScope = iota
	scopeUncommitted
	scopeBranch
)

// folder is what the app knows of Options.Folder (ADR 0043).
type folder struct {
	state protocol.FolderResult
	took  time.Duration
	// next is the review of newer files, until its paths are in and it can
	// take the place of the one on screen.
	next *folderNext
	// skip is a snapshot that couldn't be opened, so it isn't tried again.
	skip string
}

type folderNext struct {
	target Review
	opened *openedMsg
	early  []notification
}

type (
	folderMsg struct {
		// want is the scope to open, or scopeNone when only looking.
		want   folderScope
		result protocol.FolderResult
		took   time.Duration
		err    error
	}
	folderTickMsg   struct{}
	folderOpenedMsg struct {
		next   *folderNext
		opened openedMsg
		err    error
	}
)

func (a *App) readFolder(want folderScope) tea.Cmd {
	return a.do(func(ctx context.Context) tea.Msg {
		msg := folderMsg{want: want}
		start := time.Now()
		msg.err = a.request(ctx, protocol.MethodFolderRead, protocol.FolderParams{Path: a.opts.Folder}, &msg.result)
		msg.took = time.Since(start)
		return msg
	})
}

func (a *App) folderTick() tea.Cmd {
	wait, done := max(folderEvery, a.folder.took*folderShare), a.client.done
	return func() tea.Msg {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-timer.C:
			return folderTickMsg{}
		case <-done:
			return nil
		}
	}
}

// startFolder opens the folder's review as the app starts: what isn't
// committed, or the branch when everything is.
func (a *App) startFolder() tea.Cmd {
	return tea.Batch(a.readFolder(scopeUncommitted), a.folderTick())
}

// watchesFolder reports whether the review on screen follows the folder: not
// while it shows only some of the commits.
func (a *App) watchesFolder() bool {
	return a.screen == screenReview && a.review != nil && a.review.target.scope != scopeNone && a.review.reopened == ""
}

// folderKey is gw: the folder's review, or its other scope.
func (a *App) folderKey() tea.Cmd {
	want := scopeUncommitted
	if a.watchesFolder() && a.review.target.scope == scopeUncommitted {
		want = scopeBranch
	}
	return a.readFolder(want)
}

func (a *App) updateFolder(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case folderTickMsg:
		cmd := a.swapFolder()
		if a.watchesFolder() && a.folder.next == nil {
			cmd = tea.Batch(cmd, a.readFolder(scopeNone))
		}
		return tea.Batch(cmd, a.folderTick()), true
	case folderMsg:
		return a.gotFolder(msg), true
	case folderOpenedMsg:
		if msg.err != nil {
			a.folder.skip, a.folder.next = msg.next.target.Head, nil
			a.fail("open the review of your latest edits", msg.err)
			return nil, true
		}
		msg.next.opened = &msg.opened
		return a.swapFolder(), true
	}
	return nil, false
}

func (a *App) gotFolder(msg folderMsg) tea.Cmd {
	if msg.err != nil {
		if a.review == nil && a.screen == screenReview {
			// The session's folder has nothing to review.
			a.screen = screenInbox
			return nil
		}
		a.fail("read this folder", msg.err)
		return nil
	}
	first := a.folder.state.Head == ""
	a.folder.state, a.folder.took = msg.result, msg.took
	switch {
	case msg.want == scopeNone:
		return a.followFolder()
	case msg.want == scopeUncommitted && first && msg.result.Snapshot == msg.result.Head && msg.result.Trunk != "":
		msg.want = scopeBranch
	case msg.want == scopeBranch && msg.result.Trunk == "":
		a.warn("there is no main branch to compare with")
		return nil
	}
	return a.startReview(a.folderTarget(msg.want))
}

func (a *App) folderTarget(scope folderScope) Review {
	f := a.folder.state
	target := Review{Repo: a.opts.Folder, Base: f.Head, Head: f.Snapshot, scope: scope, branch: f.Branch}
	if scope == scopeBranch {
		target.Base = f.Trunk
	}
	return target
}

// followFolder opens a review of the newest files behind the one on screen.
func (a *App) followFolder() tea.Cmd {
	if !a.watchesFolder() || a.folder.next != nil {
		return nil
	}
	r := a.review
	target := a.folderTarget(r.target.scope)
	if r.Opened == nil || target == r.target || target.Head == a.folder.skip {
		return nil
	}
	next := &folderNext{target: target}
	a.folder.next = next
	params := target.params(a.opts.Config.Review.Ignore, r.State.ReviewedHead)
	return a.do(func(ctx context.Context) tea.Msg {
		result, err := a.openOnServer(ctx, params)
		return folderOpenedMsg{next: next, opened: openedMsg{result: result}, err: err}
	})
}

// noteFolder keeps a notification for the review that opens behind the one on
// screen.
func (a *App) noteFolder(n notification) tea.Cmd {
	if a.folder.next == nil {
		return nil
	}
	a.folder.next.early = append(a.folder.next.early, n)
	return a.swapFolder()
}

// ready reports whether the review has all its paths, or never will.
func (n *folderNext) ready() bool {
	return n.opened != nil && slices.ContainsFunc(n.early, func(note notification) bool {
		var about struct {
			Review protocol.ReviewID `json:"review"`
			Final  bool              `json:"final"`
		}
		return decode(note, &about) == nil && about.Review == n.opened.result.Review &&
			(note.method == protocol.NotifyFailed || note.method == protocol.NotifyPaths && about.Final)
	})
}

// swapFolder puts the review of the newest files on screen once it is
// complete and nothing the reviewer is in the middle of would be lost.
func (a *App) swapFolder() tea.Cmd {
	next := a.folder.next
	if next == nil || !next.ready() || a.midway() {
		return nil
	}
	a.folder.next = nil
	r := a.review
	if !a.watchesFolder() || r.target.scope != next.target.scope {
		return a.closeReview(next.opened.result.Review)
	}
	old := r.Opened.Review
	log, errs := a.log, a.errors
	cmd := r.renew(a, *next)
	// What was already said of the last snapshot isn't said again.
	a.errors = errs
	for _, m := range a.log {
		if len(without(log, m)) == len(log) {
			a.errors = append(a.errors, m)
		}
	}
	return tea.Batch(cmd, a.closeReview(old))
}

// midway reports whether the reviewer is typing, selecting or answering.
func (a *App) midway() bool {
	r := a.review
	return a.typing() || a.editing || a.help != nil || a.messages != nil || a.keys.pending() != "" || a.pointer.held != "" ||
		r != nil && (r.pv.visual >= 0 && len(r.pv.steps) > 0 || r.send.asking != nil || r.send.marking || r.sending || r.cl.marking)
}

// renew shows next's change in place of r's, at the same place, with the
// reviewer's state as it was.
func (r *review) renew(a *App, next folderNext) tea.Cmd {
	was := r.spot(a)
	files, hunks, diffs, base := r.Files, r.Hunks, r.diffs, r.Opened.Commits.MergeBase
	r.target = next.target
	r.forget()
	r.early = next.early
	opened := *next.opened
	opened.state = r.State
	cmd := r.updateMsg(a, opened)
	if r.Opened.Commits.MergeBase == base {
		for path, doc := range diffs {
			if reflect.DeepEqual(files[path], r.Files[path]) && !slices.ContainsFunc(files[path].Hunks, func(id string) bool {
				return hunks[id] != r.Hunks[id]
			}) {
				r.diffs[path] = doc
			}
		}
	}
	return tea.Batch(cmd, r.goTo(a, was))
}

// spot is where the reviewer is in a review, in names that last from one
// snapshot to the next.
type spot struct {
	rail         railItem
	pathID, node string
	inDiff       bool
	file, group  string
	line, top    int
	side, trim   bool
}

func (r *review) spot(a *App) spot {
	p := spot{rail: r.currentRailItem(), inDiff: r.wb.inDiff && len(r.pv.steps) > 0, side: r.pv.side, trim: r.pv.trim}
	if paths := r.PathList(); (p.rail.kind == railPath || p.rail.kind == railStep) && p.rail.path < len(paths) {
		p.pathID = paths[p.rail.path].ID
		if row := max(p.rail.row, p.rail.targetRow); row >= 0 && row < len(paths[p.rail.path].Rows) {
			p.node = paths[p.rail.path].Rows[row].Node
		}
	}
	if !p.inDiff {
		return p
	}
	st := r.pv.current()
	p.file, p.pathID, p.node, p.group = st.file, r.pv.pathID, "", p.rail.group
	if st.node != nil {
		p.node = st.node.ID
	}
	for i, l := range r.lines(a) {
		if i <= r.pv.cursor && l.new > 0 {
			p.line = l.new
		}
	}
	p.top = r.pv.cursor - r.pv.top
	return p
}

// goTo goes to p, or as near as the change still has.
func (r *review) goTo(a *App, p spot) tea.Cmd {
	at, row := r.findStep(p)
	if !p.inDiff {
		r.pv = pathView{visual: -1, side: p.side}
		for i, it := range r.railItems() {
			if at >= 0 && it.path == at && (it.kind == railPath || it.kind == railStep) {
				if r.wb.cursor = i; it.kind == p.rail.kind && it.row == row {
					break
				}
			} else if at < 0 && it.kind == p.rail.kind && it.group == p.rail.group && it.file == p.rail.file && it.findingID == p.rail.findingID {
				r.wb.cursor = i
				break
			}
		}
		return r.syncPreview(a)
	}
	var cmd tea.Cmd
	switch _, changed := r.Files[p.file]; {
	case at >= 0:
		cmd = r.openPath(a, at, row)
	case changed && slices.Contains(r.FileGroups()[reviewing.Group(p.group)], p.file):
		cmd = r.openFiles(a, p.group, p.file)
	case changed:
		cmd = r.openAtLine(a, p.file, p.line)
	default:
		r.pv, r.wb.inDiff, r.wb.cursor = pathView{visual: -1, side: p.side}, false, 0
		return nil
	}
	r.pv.side, r.pv.trim, r.pv.cursorTo = p.side, p.trim, p.line
	r.pv.firstChange(a, r)
	r.pv.top = max(r.pv.cursor-p.top, 0)
	r.pv.clamp(a)
	return cmd
}

// findStep is the path p was in and its function's row there, or -1.
func (r *review) findStep(p spot) (path, row int) {
	if p.pathID == "" {
		return -1, -1
	}
	for i, one := range r.PathList() {
		if one.ID != p.pathID {
			continue
		}
		for j, row := range one.Rows {
			if row.Node == p.node {
				return i, j
			}
		}
		if p.node == "" {
			return i, -1
		}
	}
	return -1, -1
}

// openOnServer opens a review. One whose last reviewed head git has since
// thrown away opens without what changed since.
func (a *App) openOnServer(ctx context.Context, params protocol.OpenParams) (protocol.OpenResult, error) {
	var result protocol.OpenResult
	err := a.request(ctx, protocol.MethodReviewOpen, params, &result)
	var answer protocol.ErrorObject
	if params.Previous != "" && errors.As(err, &answer) && answer.Code == protocol.CommitNotFound {
		params.Previous = ""
		err = a.request(ctx, protocol.MethodReviewOpen, params, &result)
	}
	return result, err
}

func (r Review) folderKey() store.Key {
	return store.LocalKey(r.Repo, "worktree", r.branch)
}

func (r *review) folderTitle() string {
	switch r.target.scope {
	case scopeUncommitted:
		return "uncommitted changes"
	case scopeBranch:
		branch := r.target.branch
		if branch == "" {
			branch = "this commit"
		}
		return fmt.Sprintf("%s against %s", branch, r.target.Base)
	case scopeNone:
	}
	return ""
}

// otherFolderScope names what gw switches to, or "" when gs has more to say.
func (r *review) otherFolderScope() string {
	switch {
	case r.reopened != "" || r.SinceOnly || r.hasSince():
	case r.target.scope == scopeUncommitted:
		return "the whole branch"
	case r.target.scope == scopeBranch:
		return "uncommitted changes"
	}
	return ""
}

// folderEmpty says why a folder's review shows nothing.
func (r *review) folderEmpty() string {
	switch {
	case r.Opened == nil || len(r.Opened.Files) > 0:
	case r.target.scope == scopeUncommitted:
		return "Nothing is uncommitted here. gw shows the whole branch, and new edits show up by themselves."
	case r.target.scope == scopeBranch:
		return "Nothing here differs from " + r.target.Base + ". New edits show up by themselves."
	}
	return ""
}
