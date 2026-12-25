package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/git"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/lang/golang"
	"github.com/gefersonhess/trail/internal/lang/java"
	"github.com/gefersonhess/trail/internal/lang/rust"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
)

type language interface {
	ID() string
	Matches(file string) bool
	IsTest(file string) bool
	Functions(file string, src []byte) ([]core.Function, error)
	Server() core.ServerSpec
	// IsManifest reports whether file names a project's dependencies, which
	// Dependencies reads: each one's version by its name.
	IsManifest(file string) bool
	Dependencies(src []byte) map[string]string
}

func builtinLanguages() []language {
	return []language{golang.Language{}, rust.Language{}, java.Language{}}
}

func (s *session) open(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseOpenParams(raw)
	if errors.Is(err, protocol.ErrRepoKind) {
		return nil, protocol.NewError(protocol.RepoKindUnsupported, err.Error())
	}
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	languages, err := s.pick(params.Languages)
	if err != nil {
		return nil, fmt.Errorf("picking languages: %w", err)
	}
	ignored, err := newIgnore(params.Ignore)
	if err != nil {
		return nil, fmt.Errorf("reading ignore patterns: %w", err)
	}

	params, allowed, err := s.locate(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("finding the review: %w", stopped(ctx, err))
	}
	rv, err := s.read(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("reading the review: %w", stopped(ctx, err))
	}
	rv.access = allowed
	var kept []core.File
	var skipped []string
	for _, file := range rv.files {
		if ignored.match(file.Path) {
			skipped = append(skipped, file.Path)
			continue
		}
		kept = append(kept, file)
	}
	kept, generated, err := withoutGenerated(ctx, rv, kept)
	if err != nil {
		return nil, fmt.Errorf("finding generated files: %w", stopped(ctx, err))
	}
	skipped = append(skipped, generated...)
	rv.files = kept
	rv.ignore = ignored
	rv.runBuild = params.RunBuild

	result := protocol.OpenResult{
		Commits: protocol.Commits{Base: string(rv.base), Head: string(rv.head), MergeBase: string(rv.mergeBase)},
		Files:   []protocol.File{},
		Hunks:   []protocol.Hunk{},
		Nodes:   []protocol.Node{},
		Ignored: append([]string{}, skipped...),
	}
	for _, file := range rv.files {
		lang := detect(languages, file)
		nodes, err := changedNodes(ctx, rv, lang, file)
		if err != nil {
			return nil, fmt.Errorf("finding changed functions: %w", stopped(ctx, err))
		}
		converted, err := toFile(file, lang)
		if err != nil {
			return nil, fmt.Errorf("converting file: %w", err)
		}
		result.Files = append(result.Files, converted)
		result.Hunks = append(result.Hunks, toHunks(file)...)
		result.Nodes = append(result.Nodes, toNodes(nodes)...)
		rv.nodes = append(rv.nodes, nodes...)
	}
	if params.Previous != "" {
		prev, err := resolve(ctx, rv.repo, "previous", params.Previous)
		if err != nil {
			return nil, fmt.Errorf("resolving the previous head: %w", err)
		}
		if err := markSince(ctx, rv, prev, languages, &result); err != nil {
			return nil, fmt.Errorf("comparing with the previous review: %w", stopped(ctx, err))
		}
	}
	rv.languages = languages

	walkCtx, cancel := context.WithCancel(ctx)
	rv.cancel = cancel
	id, err := s.reviews.add(rv)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("registering the review: %w", err)
	}
	result.Review = id
	logging.From(ctx).Info("review.opened", "review", id, "files", len(result.Files), "nodes", len(result.Nodes))
	return followUp{
		result: result,
		then: func() {
			guard.Go(walkCtx, &s.walks, func() { s.walk(walkCtx, id, rv) })
		},
	}, nil
}

// read resolves the review's commits and diffs the head against the merge
// base, so the review shows what the head adds, not what the base gained since.
func (s *session) read(ctx context.Context, params protocol.OpenParams) (*review, error) {
	repo, err := git.Open(ctx, params.RepoPath)
	if errors.Is(err, git.ErrNotRepository) {
		return nil, protocol.NewError(protocol.RepoNotFound, "not a git repository: "+params.RepoPath)
	}
	if err != nil {
		return nil, fmt.Errorf("opening repository: %w", err)
	}
	baseRev, headRev := params.Base, params.Head
	if params.Fetch != "" {
		fetched, err := repo.Fetch(ctx, params.Fetch, []string{params.Base, params.Head}, credentials(s.client.GitHubToken))
		if errors.Is(err, git.ErrUnknownRemote) || errors.Is(err, git.ErrFetchFailed) {
			return nil, protocol.NewError(protocol.FetchFailed, fmt.Sprintf("fetching from %s: %v", params.Fetch, err))
		}
		if err != nil {
			return nil, fmt.Errorf("fetching: %w", err)
		}
		baseRev, headRev = string(fetched[0]), string(fetched[1])
	}
	base, err := resolve(ctx, repo, "base", baseRev)
	if err != nil {
		return nil, fmt.Errorf("resolving base: %w", err)
	}
	head, err := resolve(ctx, repo, "head", headRev)
	if err != nil {
		return nil, fmt.Errorf("resolving head: %w", err)
	}
	mergeBase, err := repo.MergeBase(ctx, base, head)
	if errors.Is(err, git.ErrNoMergeBase) {
		return nil, protocol.NewError(protocol.CommitNotFound, "base and head share no history")
	}
	if err != nil {
		return nil, fmt.Errorf("finding merge base: %w", err)
	}
	files, err := repo.Diff(ctx, mergeBase, head)
	if err != nil {
		return nil, fmt.Errorf("diffing: %w", err)
	}
	return &review{repo: repo, base: base, head: head, mergeBase: mergeBase, files: files}, nil
}

func resolve(ctx context.Context, repo *git.Repo, side, rev string) (core.Commit, error) {
	commit, err := repo.Resolve(ctx, rev)
	if errors.Is(err, git.ErrUnknownRevision) {
		return "", protocol.NewError(protocol.CommitNotFound, side+" not found: "+rev)
	}
	if err != nil {
		return "", fmt.Errorf("resolving revision: %w", err)
	}
	return commit, nil
}

// changedNodes reads both versions of file and maps its hunks to the
// functions they touch. A file the language can't parse still shows its
// hunks; it just has no nodes, and the reason is logged.
func changedNodes(ctx context.Context, rv *review, lang language, file core.File) ([]core.Node, error) {
	if lang == nil || file.Binary || len(file.Hunks) == 0 {
		return nil, nil
	}
	var base, head []core.Function
	if file.Status != core.FileAdded {
		functions, err := functionsAt(ctx, rv, lang, rv.mergeBase, file.OldPath)
		if err != nil {
			return nil, fmt.Errorf("finding base functions: %w", err)
		}
		base = functions
	}
	if file.Status != core.FileDeleted {
		functions, err := functionsAt(ctx, rv, lang, rv.head, file.Path)
		if err != nil {
			return nil, fmt.Errorf("finding head functions: %w", err)
		}
		head = functions
	}
	return core.ChangedNodes(file, base, head), nil
}

func functionsAt(ctx context.Context, rv *review, lang language, at core.Commit, file string) ([]core.Function, error) {
	src, err := rv.repo.ReadFile(ctx, at, file)
	if err != nil {
		return nil, fmt.Errorf("reading file: %w", err)
	}
	functions, err := lang.Functions(file, src)
	if err != nil {
		logging.From(ctx).Warn("file.unparsed", "path", file, "language", lang.ID(), "error", err)
		return nil, nil
	}
	return functions, nil
}

func detect(languages []language, file core.File) language {
	for _, lang := range languages {
		if lang.Matches(file.Path) {
			return lang
		}
	}
	return nil
}

func (s *session) pick(ids []string) ([]language, error) {
	if len(ids) == 0 {
		return s.server.languages, nil
	}
	var picked []language
	for _, id := range ids {
		found := false
		for _, lang := range s.server.languages {
			if lang.ID() == id {
				picked = append(picked, lang)
				found = true
			}
		}
		if !found {
			return nil, protocol.NewError(protocol.InvalidParams, "unknown language "+id)
		}
	}
	return picked, nil
}

// stopped reports a cancelled request as cancelled, whatever error the work
// it interrupted happened to return.
func stopped(ctx context.Context, err error) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("request stopped: %w", err)
	}
	return err
}

// withoutGenerated leaves out the files a reviewer doesn't read: those
// .gitattributes at the head marks linguist-generated, as GitHub folds them,
// and Go files whose own header says they're generated. A deleted file is
// read at the merge base, where it last was.
func withoutGenerated(ctx context.Context, rv *review, files []core.File) (kept []core.File, generated []string, err error) {
	paths := make([]string, len(files))
	for i, file := range files {
		paths[i] = file.Path
	}
	marked, err := rv.repo.Generated(ctx, rv.head, paths)
	if err != nil {
		return nil, nil, fmt.Errorf("reading attributes: %w", err)
	}
	for _, file := range files {
		says, err := saysGenerated(ctx, rv, file)
		if err != nil {
			return nil, nil, err
		}
		if marked[file.Path] || says {
			generated = append(generated, file.Path)
			continue
		}
		kept = append(kept, file)
	}
	return kept, generated, nil
}

func saysGenerated(ctx context.Context, rv *review, file core.File) (bool, error) {
	if file.Binary || !strings.HasSuffix(file.Path, ".go") {
		return false, nil
	}
	at, name := rv.head, file.Path
	if file.Status == core.FileDeleted {
		at, name = rv.mergeBase, file.OldPath
	}
	src, err := rv.repo.ReadFile(ctx, at, name)
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", name, err)
	}
	return core.GeneratedSource(src), nil
}

// ignore holds review/open's ignore patterns. A pattern is matched with
// path.Match against the path from the repository root; one with no slash
// also matches the base name anywhere, and a trailing /** matches everything
// under a directory.
type ignore []string

func newIgnore(patterns []string) (ignore, error) {
	for _, pattern := range patterns {
		if _, err := path.Match(strings.TrimSuffix(pattern, "/**"), ""); err != nil || pattern == "" {
			return nil, protocol.NewError(protocol.InvalidParams, "invalid ignore pattern "+pattern)
		}
	}
	return ignore(patterns), nil
}

func (ig ignore) match(file string) bool {
	for _, pattern := range ig {
		if dir, ok := strings.CutSuffix(pattern, "/**"); ok {
			if underDir(dir, file) {
				return true
			}
			continue
		}
		if matched, _ := path.Match(pattern, file); matched {
			return true
		}
		if !strings.Contains(pattern, "/") {
			if matched, _ := path.Match(pattern, path.Base(file)); matched {
				return true
			}
		}
	}
	return false
}

func underDir(dir, file string) bool {
	parts := strings.Split(file, "/")
	depth := strings.Count(dir, "/") + 1
	if len(parts) <= depth {
		return false
	}
	matched, _ := path.Match(dir, strings.Join(parts[:depth], "/"))
	return matched
}

// githubURL is the host the configured token is for. GitHub Enterprise hosts
// would need their own setting (ADR 0013).
const githubURL = "https://github.com"

func credentials(token string) git.Credentials {
	if token == "" {
		return git.Credentials{}
	}
	return git.Credentials{URL: githubURL, Token: token}
}
