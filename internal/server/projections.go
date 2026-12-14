package server

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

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
	api, err := apiChanges(ctx, rv)
	if err != nil {
		return nil, fmt.Errorf("projecting the public API: %w", err)
	}
	deps, err := dependencyChanges(ctx, rv)
	if err != nil {
		return nil, fmt.Errorf("projecting the dependencies: %w", err)
	}
	return protocol.ProjectionsResult{Kinds: []protocol.Projection{
		{Kind: "api", Entries: api},
		{Kind: "dependencies", Entries: deps},
	}}, nil
}

func apiChanges(ctx context.Context, rv *review) ([]protocol.Entry, error) {
	entries := []protocol.Entry{}
	cache := map[string][]byte{}
	read := func(at core.Commit, p string) ([]byte, error) {
		key := string(at) + ":" + p
		if src, ok := cache[key]; ok {
			return src, nil
		}
		src, err := rv.repo.ReadFile(ctx, at, p)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", p, err)
		}
		cache[key] = src
		return src, nil
	}
	for _, n := range rv.nodes {
		if n.Test {
			continue
		}
		lang := languageFor(rv.languages, n.Path)
		if lang == nil {
			continue
		}
		var head, base string
		if n.Status != core.NodeDeleted {
			src, err := read(rv.head, n.Path)
			if err != nil {
				return nil, err
			}
			head = signature(lineRange(src, int(n.Start), int(n.End)))
		}
		if n.BaseStart != 0 {
			src, err := read(rv.mergeBase, basePath(rv, n.Path))
			if err != nil {
				return nil, err
			}
			base = signature(lineRange(src, int(n.BaseStart), int(n.BaseEnd)))
		}
		public := exported(lang.ID(), n.Short, head)
		if n.Status == core.NodeDeleted {
			public = exported(lang.ID(), n.Short, base)
		}
		if !public {
			continue
		}
		e := protocol.Entry{Subject: n.Short, Path: n.Path, Line: int(n.Start)}
		switch n.Status {
		case core.NodeAdded:
			e.Change, e.Detail = "added", head
		case core.NodeDeleted:
			e.Change, e.Detail, e.Breaking = "removed", base, true
		case core.NodeChanged:
			if head == base {
				continue
			}
			e.Change, e.Detail, e.Before, e.Breaking = "changed", head, base, true
		case core.NodeStatusUnknown, core.NodeContext:
			continue
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func languageFor(languages []language, file string) language {
	for _, l := range languages {
		if l.Matches(file) {
			return l
		}
	}
	return nil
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

var spaces = regexp.MustCompile(`\s+`)

// signature is a declaration's text up to its body: its lines, leaving out
// comments and attributes, until the line that opens the body.
func signature(text []byte) string {
	var parts []string
	for _, line := range strings.Split(string(text), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#[") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") {
			continue
		}
		if i := strings.Index(t, "{"); i >= 0 {
			parts = append(parts, strings.TrimSpace(t[:i]))
			break
		}
		parts = append(parts, t)
		if strings.HasSuffix(t, ";") || strings.HasSuffix(t, ")") && !strings.HasPrefix(t, "func") && !strings.HasPrefix(t, "fn") {
			break
		}
	}
	return strings.TrimSpace(spaces.ReplaceAllString(strings.Join(parts, " "), " "))
}

// exported reports whether a declaration is part of its package's public
// API: Go's capital letters (a method's type too), Rust's pub.
func exported(lang, short, sig string) bool {
	switch lang {
	case "go":
		for _, part := range strings.Split(short, ".") {
			part = strings.TrimLeft(part, "(*")
			if part == "" || !unicode.IsUpper([]rune(part)[0]) {
				return false
			}
		}
		return true
	case "rust":
		return strings.HasPrefix(sig, "pub ") && !strings.HasPrefix(sig, "pub(")
	}
	return false
}

// dependencyChanges compares the module files the review changed.
func dependencyChanges(ctx context.Context, rv *review) ([]protocol.Entry, error) {
	entries := []protocol.Entry{}
	for _, f := range rv.files {
		var parse func([]byte) map[string]string
		switch path.Base(f.Path) {
		case "go.mod":
			parse = goRequires
		case "Cargo.toml":
			parse = cargoDependencies
		default:
			continue
		}
		before, after := map[string]string{}, map[string]string{}
		if f.Status != core.FileAdded {
			src, err := rv.repo.ReadFile(ctx, rv.mergeBase, basePath(rv, f.Path))
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", f.Path, err)
			}
			before = parse(src)
		}
		if f.Status != core.FileDeleted {
			src, err := rv.repo.ReadFile(ctx, rv.head, f.Path)
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", f.Path, err)
			}
			after = parse(src)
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

// goRequires reads a go.mod's require directives, single and in blocks.
func goRequires(src []byte) map[string]string {
	out := map[string]string{}
	block := false
	for _, line := range strings.Split(string(src), "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case block && fields[0] == ")":
			block = false
		case block && len(fields) >= 2:
			out[fields[0]] = fields[1]
		case fields[0] == "require" && len(fields) >= 2 && fields[1] == "(":
			block = true
		case fields[0] == "require" && len(fields) >= 3:
			out[fields[1]] = fields[2]
		}
	}
	return out
}

var cargoTable = regexp.MustCompile(`^\[(?:target\.[^\]]+\.)?((?:dev-|build-)?dependencies)\]$`)

// cargoDependencies reads a Cargo.toml's dependency tables: name = "version"
// or name = { version = ... }, keyed by table so a dev dependency is told
// apart.
func cargoDependencies(src []byte) map[string]string {
	out := map[string]string{}
	table := ""
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			table = ""
			if m := cargoTable.FindStringSubmatch(t); m != nil {
				table = m[1]
			}
			continue
		}
		if table == "" || t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		name, value, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(name)
		if table != "dependencies" {
			key += " (" + table + ")"
		}
		out[key] = strings.Trim(strings.TrimSpace(value), `"`)
	}
	return out
}
