package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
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
	paths := toPaths(id, impact, addedLines(rv, impact))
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
		impact.NotInBuild = append(impact.NotInBuild, cached.NotInBuild...)
	}
	if len(toWalk) == 0 {
		return impact, nil
	}

	for _, lang := range toWalk {
		found, err := s.walkLanguage(ctx, id, rv, lang, byLanguage[lang.ID()])
		if err != nil {
			return core.Impact{}, fmt.Errorf("walking %s: %w", lang.ID(), err)
		}
		s.walkCache.put(newWalkKey(rv, lang.ID()), found)
		impact.Paths = append(impact.Paths, found.Paths...)
		impact.Context = append(impact.Context, found.Context...)
		impact.NotInBuild = append(impact.NotInBuild, found.NotInBuild...)
	}
	return impact, nil
}

// walkLanguage walks with the language's pooled server (ADR 0014: there is
// no walk without one; ADR 0015: it's kept between reviews).
func (s *session) walkLanguage(ctx context.Context, id protocol.ReviewID, rv *review, lang language, nodes []core.Node) (impact core.Impact, err error) {
	report := s.reporter(ctx, id, lang.ID())
	report(protocol.PhaseLoading, 0, 0)
	l, err := s.servers.acquire(ctx, rv, lang)
	if err != nil {
		return core.Impact{}, err
	}
	defer func() {
		broken := err
		if ctx.Err() != nil {
			broken = nil
		}
		l.release(ctx, broken)
	}()
	opts := core.WalkOptions{
		Progress: func(done, found int) { report(protocol.PhaseWalking, done, found) },
	}
	finder := &lspFinder{client: l.client, lang: lang, head: l.head}
	impact, err = core.Walk(ctx, nodes, finder, opts)
	if closeErr := finder.close(context.WithoutCancel(ctx)); err == nil {
		err = closeErr
	}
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

// addedLines is, for each node, the head lines of its file the change
// added or rewrote: where a call is new.
func addedLines(rv *review, impact core.Impact) map[core.NodeID]map[int]bool {
	byFile := map[string]map[int]bool{}
	for _, f := range rv.files {
		set := map[int]bool{}
		for _, h := range f.Hunks {
			for l := int(h.New.Start); l < int(h.New.Start)+h.New.Count; l++ {
				set[l] = true
			}
		}
		byFile[f.Path] = set
	}
	out := map[core.NodeID]map[int]bool{}
	for _, n := range append(slices.Clone(rv.nodes), impact.Context...) {
		out[n.ID] = byFile[n.Path]
	}
	return out
}

func toPaths(id protocol.ReviewID, impact core.Impact, added map[core.NodeID]map[int]bool) protocol.Paths {
	batch := protocol.Paths{
		Review:     id,
		Final:      true,
		Nodes:      toNodes(impact.Context),
		Paths:      make([]protocol.Path, 0, len(impact.Paths)),
		NotInBuild: ids(impact.NotInBuild),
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
			edge := protocol.Edge{
				From:   string(e.From),
				To:     string(e.To),
				Kind:   protocol.EdgeKind(e.Kind.String()),
				Lines:  lines(e.Lines),
				Status: protocol.EdgeUnchanged,
			}
			for _, l := range edge.Lines {
				if added[e.From][l] {
					edge.Status = protocol.EdgeAdded
					break
				}
			}
			path.Edges = append(path.Edges, edge)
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
