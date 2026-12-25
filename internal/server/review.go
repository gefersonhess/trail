package server

import (
	"context"
	"fmt"
	"sync"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/git"
	"github.com/gefersonhess/trail/internal/protocol"
)

// defaultReviewLimit is protocol v1's default for open reviews per session:
// plenty for a client with many tabs, and a bound on what a runaway client
// can make the server hold in memory.
const defaultReviewLimit = 100

// review is what later requests about an open review need.
type review struct {
	repo      *git.Repo
	base      core.Commit
	head      core.Commit
	mergeBase core.Commit
	files     []core.File
	nodes     []core.Node
	languages []language
	ignore    ignore
	// runBuild lets a language server run the repository's own build.
	runBuild bool
	// access is nil for a review whose session isn't a person's.
	access *access
	// cancel stops the review's impact walk when the review is closed.
	cancel context.CancelFunc
	// diffs keeps each file's answer to review/fileDiff: the review's
	// commits never change, and difftastic takes over a second on a long
	// file. Requests run concurrently, so every access holds diffMu.
	diffMu sync.Mutex
	diffs  map[string]protocol.FileDiffResult
}

// server is the language server rv's walks use for lang.
func (rv *review) server(lang language) core.ServerSpec {
	spec := lang.Server()
	if rv.runBuild && spec.RunBuild != nil {
		return *spec.RunBuild
	}
	return spec
}

// reviews is a session's open reviews. Requests run concurrently, so every
// access holds mu.
type reviews struct {
	mu    sync.Mutex
	limit int
	next  int
	open  map[protocol.ReviewID]*review
}

func newReviews(limit int) *reviews {
	if limit <= 0 {
		limit = defaultReviewLimit
	}
	return &reviews{limit: limit, open: map[protocol.ReviewID]*review{}}
}

func (r *reviews) add(rv *review) (protocol.ReviewID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.open) >= r.limit {
		return "", protocol.NewError(protocol.TooManyReviews,
			fmt.Sprintf("this session already holds %d open reviews; close one first", r.limit))
	}
	r.next++
	id := protocol.ReviewID(fmt.Sprintf("r%d", r.next))
	r.open[id] = rv
	return id, nil
}

func (r *reviews) get(id protocol.ReviewID) (*review, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rv, ok := r.open[id]
	if !ok || rv == nil {
		return nil, false
	}
	return rv, true
}

func (r *reviews) remove(id protocol.ReviewID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	rv, ok := r.open[id]
	if ok {
		rv.cancel()
	}
	delete(r.open, id)
	return ok
}

func (r *reviews) clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rv := range r.open {
		rv.cancel()
	}
	clear(r.open)
}
