package tui

import (
	"context"
	"errors"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// sizer measures pull requests the reviewer asks about from the inbox: it
// opens each one's review in the clone, waits for its paths, records the
// counts and closes the review.
type sizer struct {
	// walking are the reviews opened for a size, waiting for their paths.
	walking map[protocol.ReviewID]*walk
	// opening counts review/open requests not answered yet; while any is,
	// notifications are kept, since a walk can report before its open's
	// answer arrives.
	opening int
	early   []notification
	busy    map[string]bool
}

// walk is one review opened for a size: the pull request, and how many
// functions it changes, from review/open's answer.
type walk struct {
	pull    store.Pull
	changes int
}

type sizeOpenedMsg struct {
	pull   store.Pull
	result protocol.OpenResult
	err    error
}

type sizedMsg struct {
	pull store.Pull
	err  error
}

func pullID(p store.Pull) string {
	return fmt.Sprintf("%s/%s#%d", p.Host, p.Repo, p.Number)
}

// sizePull starts measuring p.
func (a *App) sizePull(p store.Pull) tea.Cmd {
	if p.IsDiscussion() {
		a.warn("a discussion has no code to size")
		return nil
	}
	sz := &a.sizes
	if sz.busy[pullID(p)] || a.opts.ClonePath == nil {
		return nil
	}
	dir := a.opts.ClonePath(p.Host, p.Repo)
	if _, err := os.Stat(dir); err != nil {
		a.refuse(fmt.Sprintf("measure #%d", p.Number), noClone(p.Repo))
		return nil
	}
	if sz.busy == nil {
		sz.busy, sz.walking = map[string]bool{}, map[protocol.ReviewID]*walk{}
	}
	sz.busy[pullID(p)] = true
	sz.opening++
	base, head, fetch := pullRevisions(p)
	params := protocol.OpenParams{
		RepoPath: dir, Fetch: fetch, Base: base, Head: head,
		Ignore: a.opts.Config.Review.Ignore, RunBuild: a.opts.Config.RunsBuild(p.Host, p.Repo),
	}
	return a.do(func(ctx context.Context) tea.Msg {
		var result protocol.OpenResult
		err := a.request(ctx, protocol.MethodReviewOpen, params, &result)
		if err != nil {
			err = fmt.Errorf("opening it: %w", err)
		}
		return sizeOpenedMsg{pull: p, result: result, err: err}
	})
}

func (a *App) updateSizes(msg tea.Msg) (tea.Cmd, bool) {
	sz := &a.sizes
	switch msg := msg.(type) {
	case sizeOpenedMsg:
		sz.opening--
		if msg.err != nil {
			delete(sz.busy, pullID(msg.pull))
			a.fail(fmt.Sprintf("measure #%d", msg.pull.Number), msg.err)
			return nil, true
		}
		changes := 0
		for _, n := range msg.result.Nodes {
			if n.Status != protocol.NodeContext {
				changes++
			}
		}
		sz.walking[msg.result.Review] = &walk{pull: msg.pull, changes: changes}
		var cmds []tea.Cmd
		var rest []notification
		for _, n := range sz.early {
			if reviewOf(n) != msg.result.Review {
				rest = append(rest, n)
				continue
			}
			if cmd, ok := a.sizeNote(n); ok {
				cmds = append(cmds, cmd)
			}
		}
		sz.early = nil
		if sz.opening > 0 {
			sz.early = rest
		}
		return tea.Batch(cmds...), true
	case sizedMsg:
		delete(sz.busy, pullID(msg.pull))
		if msg.err != nil {
			a.fail(fmt.Sprintf("measure #%d", msg.pull.Number), msg.err)
			return nil, true
		}
		return a.loadInbox(), true
	}
	return nil, false
}

// sizeNote takes a notification about a review opened for a size, and keeps
// any notification that arrives while an open is unanswered.
func (a *App) sizeNote(n notification) (tea.Cmd, bool) {
	sz := &a.sizes
	id := reviewOf(n)
	w, ok := sz.walking[id]
	if !ok {
		if sz.opening > 0 {
			sz.early = append(sz.early, n)
		}
		return nil, false
	}
	p := w.pull
	var size store.Size
	switch n.method {
	case protocol.NotifyPaths:
		var paths protocol.Paths
		if err := decode(n, &paths); err != nil {
			a.fail(fmt.Sprintf("measure #%d", p.Number), err)
			return nil, true
		}
		if !paths.Final {
			return nil, true
		}
		if len(paths.Failed) > 0 {
			return a.unmeasured(id, p, errors.New(noPaths(paths.Failed[0]))), true
		}
		size = measure(paths, w.changes, p.HeadSHA)
	case protocol.NotifyFailed:
		var f protocol.Failed
		if err := decode(n, &f); err != nil {
			a.fail(fmt.Sprintf("measure #%d", p.Number), err)
			return nil, true
		}
		return a.unmeasured(id, p, f.Error), true
	default:
		return nil, true
	}
	delete(sz.walking, id)
	return tea.Batch(a.closeReview(id), a.do(func(ctx context.Context) tea.Msg {
		err := a.opts.Store.SetSize(ctx, p.Host, p.Repo, p.Number, size)
		if err != nil {
			err = fmt.Errorf("recording the size: %w", err)
		}
		return sizedMsg{pull: p, err: err}
	})), true
}

// reviewOf is the review a notification is about.
func reviewOf(n notification) protocol.ReviewID {
	var about struct {
		Review protocol.ReviewID `json:"review"`
	}
	if err := decode(n, &about); err != nil {
		return ""
	}
	return about.Review
}

func (a *App) unmeasured(id protocol.ReviewID, p store.Pull, err error) tea.Cmd {
	delete(a.sizes.walking, id)
	delete(a.sizes.busy, pullID(p))
	a.fail(fmt.Sprintf("measure #%d", p.Number), err)
	return a.closeReview(id)
}

// measure counts what the inbox line shows: paths, changed functions, and
// changes no test reaches.
func measure(paths protocol.Paths, changes int, head string) store.Size {
	untested := map[string]bool{}
	for _, p := range paths.Paths {
		for _, u := range p.Untested {
			untested[u] = true
		}
	}
	return store.Size{Head: head, Paths: len(paths.Paths), Changes: changes, Untested: len(untested)}
}

func (a *App) closeReview(id protocol.ReviewID) tea.Cmd {
	return a.do(func(ctx context.Context) tea.Msg {
		if err := a.request(ctx, protocol.MethodReviewClose, map[string]any{"review": id}, nil); err != nil {
			a.logErr("review.close", err)
		}
		return nil
	})
}

// sizeText is the inbox's words for p's size: paths, changed functions and
// changes no test reaches.
func (a *App) sizeText(p store.Pull) string {
	switch {
	case a.sizes.busy[pullID(p)]:
		return "…"
	case p.Size == nil:
		return ""
	}
	s := *p.Size
	text := fmt.Sprintf("%dp %dc", s.Paths, s.Changes)
	if s.Untested > 0 {
		text += fmt.Sprintf(" %du", s.Untested)
	}
	return text
}
