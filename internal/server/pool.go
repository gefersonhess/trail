package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/guard"
	"github.com/gefersonhess/trail-server/internal/logging"
	"github.com/gefersonhess/trail-server/internal/lsp"
)

const (
	// idleTimeout is how long a language server waits for another review
	// before it's stopped (ADR 0015): long enough to cover reading a review
	// and pushing a fix, short enough not to hold a gigabyte all day.
	idleTimeout = 10 * time.Minute
	// reapInterval is how often idle servers are looked for; a server may
	// outlive idleTimeout by up to this much.
	reapInterval = time.Minute
)

type poolKey struct {
	root     string
	language string
}

// pooled is one language server kept between reviews, with the workspace it
// runs in, an export of head. turn holds one token while a walk uses it, so
// walks take turns: the workspace is at one head at a time.
type pooled struct {
	turn     chan struct{}
	client   *lsp.Client
	dir      string
	head     core.Commit
	lastUsed time.Time
}

// pool is a session's language servers, one per repository and language.
type pool struct {
	mu      sync.Mutex
	servers map[poolKey]*pooled
}

func newPool() *pool {
	return &pool{servers: map[poolKey]*pooled{}}
}

// lease is one walk's turn on a pooled server, in a workspace at the
// review's head.
type lease struct {
	p      *pooled
	client *lsp.Client
	head   *os.Root
}

// acquire waits for the turn on rv's language server and readies it for
// rv's head: starting it in a fresh export the first time, otherwise moving
// its workspace to the head and telling it which files changed. A workspace
// that can't be moved is exported again from scratch.
func (pl *pool) acquire(ctx context.Context, rv *review, lang language) (*lease, error) {
	p := pl.get(poolKey{root: rv.repo.Root(), language: lang.ID()})
	select {
	case p.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for the language server: %w", ctx.Err())
	}
	if err := p.ready(ctx, rv, lang); err != nil {
		p.stop(ctx)
		<-p.turn
		return nil, err
	}
	head, err := os.OpenRoot(p.dir)
	if err != nil {
		p.stop(ctx)
		<-p.turn
		return nil, fmt.Errorf("opening the workspace: %w", err)
	}
	return &lease{p: p, client: p.client, head: head}, nil
}

func (pl *pool) get(key poolKey) *pooled {
	pl.mu.Lock()
	defer pl.mu.Unlock()
	p, ok := pl.servers[key]
	if !ok {
		p = &pooled{turn: make(chan struct{}, 1)}
		pl.servers[key] = p
	}
	return p
}

func (p *pooled) ready(ctx context.Context, rv *review, lang language) error {
	log := logging.From(ctx)
	if p.client != nil && p.head != rv.head {
		changes, err := rv.repo.MoveExport(ctx, p.head, rv.head, p.dir)
		if err == nil {
			err = p.client.FilesChanged(ctx, changes)
		}
		if err == nil {
			log.Info("lsp.workspace_moved", "language", lang.ID(), "files", len(changes))
			p.head = rv.head
			return nil
		}
		log.Warn("lsp.workspace_rebuilt", "language", lang.ID(), "reason", err)
		p.stop(ctx)
	}
	if p.client != nil {
		return nil
	}
	dir, err := os.MkdirTemp("", "trail-workspace-")
	if err != nil {
		return fmt.Errorf("making a workspace: %w", err)
	}
	p.dir = dir
	if err := rv.repo.Export(ctx, rv.head, dir); err != nil {
		return fmt.Errorf("exporting the head: %w", err)
	}
	client, err := lsp.Start(ctx, lang.Server(), dir)
	if err != nil {
		return fmt.Errorf("%w didn't start: %w", errLanguageServer, err)
	}
	p.client, p.head = client, rv.head
	return nil
}

// release ends the walk's turn. A walk that failed may have left the server
// broken, so it's stopped, and the next review starts a fresh one.
func (l *lease) release(ctx context.Context, walkErr error) {
	if err := l.head.Close(); err != nil {
		logging.From(ctx).Warn("lsp.workspace_not_closed", "error", err)
	}
	if walkErr != nil {
		l.p.stop(ctx)
	}
	l.p.lastUsed = time.Now()
	<-l.p.turn
}

// stop shuts the server down and removes its workspace. The caller holds
// the turn.
func (p *pooled) stop(ctx context.Context) {
	log := logging.From(ctx)
	if p.client != nil {
		if err := p.client.Close(context.WithoutCancel(ctx)); err != nil {
			log.Warn("lsp.close_failed", "error", err)
		}
	}
	if p.dir != "" {
		if err := os.RemoveAll(p.dir); err != nil {
			log.Warn("lsp.workspace_not_removed", "dir", p.dir, "error", err)
		}
	}
	p.client, p.dir, p.head = nil, "", ""
}

// reap stops servers idle for idleTimeout, every reapInterval, until ctx
// ends. A server in use is skipped.
func (pl *pool) reap(ctx context.Context, wg *sync.WaitGroup) {
	guard.Go(ctx, wg, func() {
		ticker := time.NewTicker(reapInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				pl.stopIdle(ctx, now)
			}
		}
	})
}

func (pl *pool) stopIdle(ctx context.Context, now time.Time) {
	for _, p := range pl.all() {
		select {
		case p.turn <- struct{}{}:
		default:
			continue
		}
		if p.client != nil && now.Sub(p.lastUsed) >= idleTimeout {
			logging.From(ctx).Info("lsp.idle_stopped", "dir", p.dir)
			p.stop(ctx)
		}
		<-p.turn
	}
}

// closeAll stops every server, waiting for walks still using one. It runs
// when the session ends, after its walks have.
func (pl *pool) closeAll(ctx context.Context) {
	for _, p := range pl.all() {
		p.turn <- struct{}{}
		p.stop(ctx)
		<-p.turn
	}
}

func (pl *pool) all() []*pooled {
	pl.mu.Lock()
	defer pl.mu.Unlock()
	out := make([]*pooled, 0, len(pl.servers))
	for _, p := range pl.servers {
		out = append(out, p)
	}
	return out
}

var errLanguageServer = errors.New("language server")
