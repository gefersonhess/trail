package core

import (
	"cmp"
	"path"
	"slices"
	"strings"
)

// Definition is a function found by its name, and the file it's in.
type Definition struct {
	Function
	Path string
}

// RankDefinitions keeps the definitions whose name is name and orders them
// best first for a reader in fromPath who wrote qualifier before the name
// (auth.Save, Hasher.Save), which may be empty: first those the qualifier
// names, by the method's type, the package or its directory; then those in
// fromPath; then those in its directory; then by path and line.
func RankDefinitions(defs []Definition, name, qualifier, fromPath string) []Definition {
	type ranked struct {
		Definition
		key [3]bool
	}
	var out []ranked
	for _, d := range defs {
		parent, short := "", d.Short
		if i := strings.LastIndexByte(d.Short, '.'); i >= 0 {
			parent, short = d.Short[:i], d.Short[i+1:]
		}
		if short != name {
			continue
		}
		named := qualifier == "" || qualifier == d.Package || qualifier == path.Base(path.Dir(d.Path)) ||
			(parent != "" && qualifier == parent)
		out = append(out, ranked{Definition: d, key: [3]bool{
			!named,
			d.Path != fromPath,
			path.Dir(d.Path) != path.Dir(fromPath),
		}})
	}
	slices.SortStableFunc(out, func(a, b ranked) int {
		for i := range a.key {
			if c := compareBool(a.key[i], b.key[i]); c != 0 {
				return c
			}
		}
		return cmp.Or(strings.Compare(a.Path, b.Path), cmp.Compare(a.Start, b.Start))
	})
	result := make([]Definition, len(out))
	for i, r := range out {
		result[i] = r.Definition
	}
	return result
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}
