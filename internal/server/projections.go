package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/protocol"
)

// projections extracts each kind at the merge base and the head and compares
// them (ADR 0017).
func (s *session) projections(ctx context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseReviewParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	rv, ok := s.reviews.get(params.Review)
	if !ok {
		return nil, protocol.NewError(protocol.ReviewNotFound, "no open review "+string(params.Review))
	}
	deps, err := dependencyChanges(ctx, rv)
	if err != nil {
		return nil, fmt.Errorf("projecting the dependencies: %w", err)
	}
	return protocol.ProjectionsResult{Kinds: []protocol.Projection{
		{Kind: "api", Entries: apiChanges(rv.nodes)},
		{Kind: "dependencies", Entries: deps},
	}}, nil
}

func apiChanges(nodes []core.Node) []protocol.Entry {
	entries := []protocol.Entry{}
	for _, n := range nodes {
		if n.Test || !n.Public {
			continue
		}
		e := protocol.Entry{Subject: n.Short, Path: n.Path, Line: int(n.Start)}
		switch n.Status {
		case core.NodeAdded:
			e.Change, e.Detail = "added", n.Signature
		case core.NodeDeleted:
			e.Change, e.Detail, e.Breaking = "removed", n.Signature, true
		case core.NodeChanged:
			if n.Signature == n.BaseSignature {
				continue
			}
			e.Change, e.Detail, e.Before, e.Breaking = "changed", n.Signature, n.BaseSignature, true
		case core.NodeStatusUnknown, core.NodeContext:
			continue
		}
		entries = append(entries, e)
	}
	return entries
}

// basePath is where a renamed file was in the base.
func basePath(rv *review, p string) string {
	for _, f := range rv.files {
		if f.Path == p && f.OldPath != "" {
			return f.OldPath
		}
	}
	return p
}

// dependencyChanges compares the files naming dependencies that the review
// changed.
func dependencyChanges(ctx context.Context, rv *review) ([]protocol.Entry, error) {
	entries := []protocol.Entry{}
	for _, f := range rv.files {
		i := slices.IndexFunc(rv.languages, func(l language) bool { return l.IsManifest(f.Path) })
		if i < 0 {
			continue
		}
		lang := rv.languages[i]
		before, after := map[string]string{}, map[string]string{}
		if f.Status != core.FileAdded {
			src, err := rv.repo.ReadFile(ctx, rv.mergeBase, basePath(rv, f.Path))
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", f.Path, err)
			}
			before = lang.Dependencies(src)
		}
		if f.Status != core.FileDeleted {
			src, err := rv.repo.ReadFile(ctx, rv.head, f.Path)
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", f.Path, err)
			}
			after = lang.Dependencies(src)
		}
		names := make([]string, 0, len(before)+len(after))
		for n := range before {
			names = append(names, n)
		}
		for n := range after {
			if _, ok := before[n]; !ok {
				names = append(names, n)
			}
		}
		slices.Sort(names)
		for _, n := range names {
			b, inBefore := before[n]
			a, inAfter := after[n]
			switch {
			case !inBefore:
				entries = append(entries, protocol.Entry{Change: "added", Subject: n, Detail: a, Path: f.Path})
			case !inAfter:
				entries = append(entries, protocol.Entry{Change: "removed", Subject: n, Before: b, Path: f.Path})
			case a != b:
				entries = append(entries, protocol.Entry{Change: "changed", Subject: n, Detail: a, Before: b, Path: f.Path})
			}
		}
	}
	return entries, nil
}
