package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/gefersonhess/trail-server/internal/core"
	"github.com/gefersonhess/trail-server/internal/logging"
	"github.com/gefersonhess/trail-server/internal/lsp"
	"github.com/gefersonhess/trail-server/internal/protocol"
)

// progressInterval spaces review/progress notifications: the protocol
// promises a few a second at most, enough for a client to show movement
// without flooding it.
const progressInterval = 250 * time.Millisecond

// walk finds the review's paths in the background, after review/open has
// answered, and sends them as one final review/paths batch. A cancelled
// walk, because the review was closed or the session ended, sends nothing
// more; any other failure sends review/failed.
func (s *session) walk(ctx context.Context, id protocol.ReviewID, rv *review) {
	log := logging.From(ctx).With("review", id)
	ctx = logging.With(ctx, log)

	impact, err := s.impact(ctx, id, rv)
	if err != nil {
		if ctx.Err() != nil {
			log.Info("walk.stopped")
			return
		}
		log.Error("walk.failed", "error", err)
		code := protocol.InternalError
		if errors.Is(err, errLanguageServer) {
			code = protocol.LanguageServerFailed
		}
		s.send(ctx, protocol.Notify(protocol.NotifyFailed, protocol.Failed{
			Review: id,
			Error:  protocol.NewError(code, "the impact walk stopped: "+err.Error()),
		}))
		return
	}
	paths := toPaths(id, impact)
	log.Info("walk.done", "paths", len(paths.Paths), "context", len(paths.Nodes))
	s.send(ctx, protocol.Notify(protocol.NotifyPaths, paths))
}

// impact walks each language's changed nodes over an export of the head,
// which is the language server's workspace. A language walked before for
// the same commits and ignore patterns comes from the cache, and a review
// whose every language does needs no export at all.
func (s *session) impact(ctx context.Context, id protocol.ReviewID, rv *review) (impact core.Impact, err error) {
	byLanguage := map[string][]core.Node{}
	for _, n := range rv.nodes {
		for _, lang := range rv.languages {
			if lang.Matches(n.Path) {
				byLanguage[lang.ID()] = append(byLanguage[lang.ID()], n)
				break
			}
		}
	}
	var toWalk []language
	for _, lang := range rv.languages {
		if len(byLanguage[lang.ID()]) == 0 {
			continue
		}
		cached, ok := s.walkCache.get(newWalkKey(rv, lang.ID()))
		if !ok {
			toWalk = append(toWalk, lang)
			continue
		}
		logging.From(ctx).Info("walk.cached", "language", lang.ID())
		impact.Paths = append(impact.Paths, cached.Paths...)
		impact.Context = append(impact.Context, cached.Context...)
	}
	if len(toWalk) == 0 {
		return impact, nil
	}

	dir, err := os.MkdirTemp("", "trail-review-")
	if err != nil {
		return core.Impact{}, fmt.Errorf("making a directory for the head: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(dir); removeErr != nil {
			logging.From(ctx).Warn("export.not_removed", "dir", dir, "error", removeErr)
		}
	}()
	if err := rv.repo.Export(ctx, rv.head, dir); err != nil {
		return core.Impact{}, fmt.Errorf("exporting the head: %w", err)
	}
	head, err := os.OpenRoot(dir)
	if err != nil {
		return core.Impact{}, fmt.Errorf("opening the head: %w", err)
	}
	defer func() {
		if closeErr := head.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("closing the head: %w", closeErr))
		}
	}()

	for _, lang := range toWalk {
		found, err := s.walkLanguage(ctx, id, lang, head, byLanguage[lang.ID()])
		if err != nil {
			return core.Impact{}, fmt.Errorf("walking %s: %w", lang.ID(), err)
		}
		s.walkCache.put(newWalkKey(rv, lang.ID()), found)
		impact.Paths = append(impact.Paths, found.Paths...)
		impact.Context = append(impact.Context, found.Context...)
	}
	return impact, nil
}

// errLanguageServer marks a walk that failed because the language server
// didn't start or stopped answering, which the client hears as its own code.
var errLanguageServer = errors.New("language server")

// walkLanguage walks with the language's server
// (ADR 0014: there is no walk without it).
func (s *session) walkLanguage(ctx context.Context, id protocol.ReviewID, lang language, head *os.Root, nodes []core.Node) (core.Impact, error) {
	report := s.reporter(ctx, id, lang.ID())
	report(protocol.PhaseLoading, 0, 0)
	opts := core.WalkOptions{
		Progress: func(done, found int) { report(protocol.PhaseWalking, done, found) },
	}
	client, err := lsp.Start(ctx, lang.Server(), head.Name())
	if err != nil {
		return core.Impact{}, fmt.Errorf("%w didn't start: %w", errLanguageServer, err)
	}
	defer func() {
		if closeErr := client.Close(context.WithoutCancel(ctx)); closeErr != nil {
			logging.From(ctx).Warn("lsp.close_failed", "error", closeErr)
		}
	}()
	impact, err := core.Walk(ctx, nodes, &lspFinder{client: client, lang: lang, head: head}, opts)
	if err != nil {
		return core.Impact{}, fmt.Errorf("%w stopped answering: %w", errLanguageServer, err)
	}
	return impact, nil
}

// reporter sends review/progress, spaced by progressInterval, except that a
// new phase and the end of a phase always go out.
func (s *session) reporter(ctx context.Context, id protocol.ReviewID, language string) func(protocol.Phase, int, int) {
	var last time.Time
	var lastPhase protocol.Phase
	return func(phase protocol.Phase, done, total int) {
		now := time.Now()
		if phase == lastPhase && done != total && now.Sub(last) < progressInterval {
			return
		}
		last, lastPhase = now, phase
		s.send(ctx, protocol.Notify(protocol.NotifyProgress, protocol.Progress{
			Review: id, Phase: phase, Language: language, Done: done, Total: total,
		}))
	}
}

func toPaths(id protocol.ReviewID, impact core.Impact) protocol.Paths {
	batch := protocol.Paths{
		Review: id,
		Final:  true,
		Nodes:  toNodes(impact.Context),
		Paths:  make([]protocol.Path, 0, len(impact.Paths)),
	}
	for i, p := range impact.Paths {
		path := protocol.Path{
			ID:        "p" + strconv.Itoa(i+1),
			Entries:   ids(p.Entries),
			Changes:   ids(p.Changes),
			Rows:      make([]protocol.Row, 0, len(p.Rows)),
			Edges:     make([]protocol.Edge, 0, len(p.Edges)),
			Truncated: p.Truncated,
			Tests:     make([]protocol.TestCall, 0, len(p.Tests)),
			Untested:  ids(p.Untested),
		}
		for _, r := range p.Rows {
			path.Rows = append(path.Rows, protocol.Row{Node: string(r.Node), Depth: r.Depth, Join: r.Join})
		}
		for _, e := range p.Edges {
			path.Edges = append(path.Edges, protocol.Edge{
				From:  string(e.From),
				To:    string(e.To),
				Kind:  protocol.EdgeKind(e.Kind.String()),
				Lines: lines(e.Lines),
			})
		}
		for _, c := range p.Tests {
			path.Tests = append(path.Tests, protocol.TestCall{Test: string(c.Test), Calls: string(c.Calls), Lines: lines(c.Lines)})
		}
		batch.Paths = append(batch.Paths, path)
	}
	return batch
}

func ids(list []core.NodeID) []string {
	out := make([]string, len(list))
	for i, id := range list {
		out[i] = string(id)
	}
	return out
}

func lines(ls []core.Line) []int {
	out := make([]int, len(ls))
	for i, l := range ls {
		out[i] = int(l)
	}
	return out
}
