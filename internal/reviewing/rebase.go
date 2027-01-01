package reviewing

import (
	"maps"
	"reflect"
	"slices"

	"github.com/gefersonhess/trail/internal/store"
)

// Rebase puts what changed from base to mine on top of theirs: a review can be
// open in the terminal and in two tabs, each with its own copy of the state.
// Where both changed the same thing, mine stays.
func Rebase(base, mine, theirs store.ReviewState) store.ReviewState {
	out := theirs
	out.Seen = rebaseMap(base.Seen, mine.Seen, theirs.Seen)
	out.Positions = rebaseMap(base.Positions, mine.Positions, theirs.Positions)
	out.Findings = rebaseMap(base.Findings, mine.Findings, theirs.Findings)
	out.Read = rebaseMap(base.Read, mine.Read, theirs.Read)
	out.Comments = rebaseList(base.Comments, mine.Comments, theirs.Comments, func(c store.Comment) string { return c.ID })
	out.Notes = rebaseList(base.Notes, mine.Notes, theirs.Notes, func(n store.Note) string { return n.ID })
	out.Place = rebaseOne(base.Place, mine.Place, theirs.Place)
	out.Verdict = rebaseOne(base.Verdict, mine.Verdict, theirs.Verdict)
	out.Body = rebaseOne(base.Body, mine.Body, theirs.Body)
	out.Note = rebaseOne(base.Note, mine.Note, theirs.Note)
	out.ReviewedHead = rebaseOne(base.ReviewedHead, mine.ReviewedHead, theirs.ReviewedHead)
	out.LastHead = rebaseOne(base.LastHead, mine.LastHead, theirs.LastHead)
	out.Opened = rebaseOne(base.Opened, mine.Opened, theirs.Opened)
	if !reflect.DeepEqual(base.AI, mine.AI) {
		out.AI = mine.AI
	}
	return out
}

func rebaseOne[T comparable](base, mine, theirs T) T {
	if base != mine {
		return mine
	}
	return theirs
}

func rebaseMap[V comparable](base, mine, theirs map[string]V) map[string]V {
	out := maps.Clone(theirs)
	if out == nil {
		out = map[string]V{}
	}
	for k, v := range mine {
		if was, ok := base[k]; !ok || was != v {
			out[k] = v
		}
	}
	for k := range base {
		if _, ok := mine[k]; !ok {
			delete(out, k)
		}
	}
	return out
}

func rebaseList[T any](base, mine, theirs []T, id func(T) string) []T {
	find := func(list []T, want string) int {
		return slices.IndexFunc(list, func(v T) bool { return id(v) == want })
	}
	out := make([]T, 0, len(theirs))
	for _, v := range theirs {
		if find(base, id(v)) >= 0 && find(mine, id(v)) < 0 {
			continue
		}
		out = append(out, v)
	}
	for i, v := range mine {
		was, at := find(base, id(v)), find(out, id(v))
		switch {
		case was >= 0 && reflect.DeepEqual(base[was], v):
		case at >= 0:
			out[at] = v
		default:
			// One brought back goes where it was.
			out = slices.Insert(out, min(i, len(out)), v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
