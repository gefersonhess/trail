package server

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/git"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/lsp"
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

	found, err := s.impact(ctx, id, rv)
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
	paths := toPaths(id, found.impact, addedLines(rv, found.impact))
	paths.Incomplete, paths.Failed = found.incomplete, found.failed
	log.Info("walk.done", "paths", len(paths.Paths), "context", len(paths.Nodes))
	s.send(ctx, protocol.Notify(protocol.NotifyPaths, paths))
}

// reviewImpact is what a review's walks found, in every language together.
type reviewImpact struct {
	impact     core.Impact
	incomplete []protocol.Incomplete
	failed     []protocol.FailedLanguage
}

func (r *reviewImpact) add(lang language, w walked) {
	r.impact.Paths = append(r.impact.Paths, w.impact.Paths...)
	r.impact.Context = append(r.impact.Context, w.impact.Context...)
	r.impact.NotInBuild = append(r.impact.NotInBuild, w.impact.NotInBuild...)
	for _, reason := range slices.Concat(w.outside, w.buildErrors) {
		r.incomplete = append(r.incomplete, protocol.Incomplete{Language: lang.ID(), Reason: reason})
	}
}

// impact walks each language's changed nodes over an export of the head,
// which is the language server's workspace. A language walked before for
// the same commits and ignore patterns comes from the cache, and a review
// whose every language does needs no export at all. A language whose server
// fails leaves the others their paths; when they all do, that is the error.
func (s *session) impact(ctx context.Context, id protocol.ReviewID, rv *review) (reviewImpact, error) {
	all := reviewImpact{incomplete: []protocol.Incomplete{}, failed: []protocol.FailedLanguage{}}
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
		cached, ok := s.server.walkCache.get(newWalkKey(rv, lang.ID()))
		if !ok {
			toWalk = append(toWalk, lang)
			continue
		}
		logging.From(ctx).Info("walk.cached", "language", lang.ID())
		all.add(lang, cached)
	}

	var failures []error
	for _, lang := range toWalk {
		found, err := s.walkLanguage(ctx, id, rv, lang, byLanguage[lang.ID()])
		if errors.Is(err, errLanguageServer) && ctx.Err() == nil {
			failures = append(failures, fmt.Errorf("walking %s: %w", lang.ID(), err))
			all.failed = append(all.failed, protocol.FailedLanguage{Language: lang.ID(), Reason: err.Error()})
			continue
		}
		if err != nil {
			return reviewImpact{}, fmt.Errorf("walking %s: %w", lang.ID(), err)
		}
		if len(found.buildErrors) == 0 {
			s.server.walkCache.put(newWalkKey(rv, lang.ID()), found)
		}
		all.add(lang, found)
	}
	if len(failures) > 0 && len(failures) == len(byLanguage) {
		return reviewImpact{}, errors.Join(failures...)
	}
	for _, err := range failures {
		logging.From(ctx).Error("walk.language_failed", "error", err)
	}
	return all, nil
}

// walked is what one language's walk found. outside says what its server never
// reads, such as a changed file that belongs to no project, and buildErrors what the server
// couldn't read in the projects' build files. The second can come right
// without the code changing, such as when a download works again.
type walked struct {
	impact      core.Impact
	outside     []string
	buildErrors []string
}

// walkLanguage walks with the language's pooled server (ADR 0014: there is
// no walk without one; ADR 0015: it's kept between reviews).
func (s *session) walkLanguage(ctx context.Context, id protocol.ReviewID, rv *review, lang language, nodes []core.Node) (found walked, err error) {
	spec := rv.server(lang)
	if len(spec.BuildFiles) > 0 || spec.Command == "" {
		nodes, found, err = inProjects(ctx, rv, spec, nodes)
		if err != nil {
			return walked{}, fmt.Errorf("looking for build files: %w", err)
		}
		if len(nodes) == 0 {
			return found, nil
		}
	}
	report := s.reporter(ctx, id, lang.ID())
	report(protocol.PhaseLoading, 0, 0)
	l, err := s.server.servers.acquire(ctx, rv, lang)
	if err != nil {
		return walked{}, err
	}
	defer func() {
		broken := err
		if ctx.Err() != nil {
			broken = nil
		}
		if len(found.buildErrors) > 0 {
			broken = errBuildFiles
		}
		l.release(ctx, broken)
	}()
	if cached, ok := s.server.walkCache.get(newWalkKey(rv, lang.ID())); ok {
		logging.From(ctx).Info("walk.cached", "language", lang.ID())
		return cached, nil
	}
	nodes, unread, err := readByServer(ctx, l.client, nodes)
	if err != nil {
		return walked{}, fmt.Errorf("%w stopped answering: %w", errLanguageServer, err)
	}
	opts := core.WalkOptions{
		Progress: func(done, found int) { report(protocol.PhaseWalking, done, found) },
	}
	finder := &lspFinder{client: l.client, lang: lang, spec: spec, head: l.head}
	impact, err := core.Walk(ctx, nodes, finder, opts)
	if closeErr := finder.close(context.WithoutCancel(ctx)); err == nil {
		err = closeErr
	}
	if err != nil {
		if spec.Unseen != "" {
			err = fmt.Errorf("%w (%s)", err, spec.Unseen)
		}
		return walked{}, fmt.Errorf("%w stopped answering: %w", errLanguageServer, err)
	}
	if spec.Unseen != "" {
		found.outside = append(found.outside, spec.Unseen)
	}
	impact.NotInBuild = slices.Concat(found.impact.NotInBuild, unread.impact.NotInBuild, impact.NotInBuild)
	found.impact, found.buildErrors = impact, l.client.BuildErrors()
	if len(found.buildErrors) == 0 {
		found.buildErrors = unread.buildErrors
	}
	return found, nil
}

// readByServer keeps the nodes whose file is in a project the server says it
// has read. jdtls leaves a project out without an error when it can't get
// the Gradle the project asks for.
func readByServer(ctx context.Context, client *lsp.Client, nodes []core.Node) (inside []core.Node, rest walked, err error) {
	projects, known, err := client.Projects(ctx)
	if err != nil {
		return nil, walked{}, fmt.Errorf("listing projects: %w", err)
	}
	if !known {
		return nodes, walked{}, nil
	}
	for _, n := range nodes {
		if slices.ContainsFunc(projects, func(dir string) bool { return dir == "." || strings.HasPrefix(n.Path, dir+"/") }) {
			inside = append(inside, n)
			continue
		}
		rest.impact.NotInBuild = append(rest.impact.NotInBuild, n.ID)
		if reason := "the language server read no project for " + n.Path; !slices.Contains(rest.buildErrors, reason) {
			rest.buildErrors = append(rest.buildErrors, reason)
		}
	}
	return inside, rest, nil
}

// inProjects keeps the nodes a walk starts from whose file has one of the
// server's build files in its folder or one above. The server finds nothing
// about the others, so they are reported instead.
func inProjects(ctx context.Context, rv *review, spec core.ServerSpec, nodes []core.Node) (inside []core.Node, rest walked, err error) {
	reasons := map[string]string{}
	for _, n := range nodes {
		if n.Status == core.NodeDeleted || n.Test {
			continue
		}
		reason, seen := reasons[n.Path]
		if !seen {
			reason, err = outsideProjects(ctx, rv, spec, n.Path)
			if err != nil {
				return nil, walked{}, err
			}
			reasons[n.Path] = reason
		}
		if reason == "" {
			inside = append(inside, n)
			continue
		}
		rest.impact.NotInBuild = append(rest.impact.NotInBuild, n.ID)
		if !slices.Contains(rest.outside, reason) {
			rest.outside = append(rest.outside, reason)
		}
	}
	return inside, rest, nil
}

// outsideProjects says why the server reads no project for file, or nothing
// when it can.
func outsideProjects(ctx context.Context, rv *review, spec core.ServerSpec, file string) (string, error) {
	found, err := buildFileFor(ctx, rv, spec.BuildFiles, file)
	if err != nil || found != "" {
		return "", err
	}
	if spec.RunBuild != nil {
		found, err = buildFileFor(ctx, rv, spec.RunBuild.BuildFiles, file)
		if err != nil {
			return "", err
		}
		if found != "" {
			return found + " is only read with run_build on", nil
		}
	}
	names := spec.BuildFiles
	if spec.RunBuild != nil {
		names = spec.RunBuild.BuildFiles
	}
	return "no build file for " + file + ", such as " + names[0], nil
}

// buildFileFor finds the nearest of names in file's folder or one above.
func buildFileFor(ctx context.Context, rv *review, names []string, file string) (string, error) {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		for _, name := range names {
			candidate := path.Join(dir, name)
			_, err := rv.repo.Stat(ctx, rv.head, candidate)
			if err == nil {
				return candidate, nil
			}
			if !errors.Is(err, git.ErrFileNotFound) {
				return "", fmt.Errorf("checking for a build file: %w", err)
			}
		}
		if dir == "." {
			return "", nil
		}
	}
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
