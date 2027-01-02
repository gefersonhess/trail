package reviewing

import (
	"slices"
	"strings"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// SectionOf is where a pull request shows: done ones under done.
func SectionOf(p store.Pull) store.Section {
	if p.Done {
		return store.SectionDone
	}
	return p.Section
}

// Event is what happened to p, in a word or two.
func Event(p store.Pull) string {
	switch {
	case p.Badge != "":
		return p.Badge
	case p.Draft:
		return "draft"
	case p.Section == store.SectionWatching && p.Author != "":
		return "by " + p.Author
	case p.Section == store.SectionYours:
		return "waiting"
	}
	return ""
}

// events rank what happened, most pressing first; a pull request whose event
// names none of them comes after all of them.
var events = []string{"replies", "again", "new", "changes", "failing", "comments", "updated", "draft"}

func eventRank(p store.Pull) int {
	t := Event(p)
	if _, rest, ok := strings.Cut(t, " "); ok && t[0] >= '0' && t[0] <= '9' {
		t = rest
	}
	switch t {
	case "reply":
		t = "replies"
	case "comment":
		t = "comments"
	}
	if i := slices.Index(events, t); i >= 0 {
		return i
	}
	return len(events)
}

// ByEvent orders pull requests by what happened, then newest first.
func ByEvent(a, b store.Pull) int {
	if c := eventRank(a) - eventRank(b); c != 0 {
		return c
	}
	return b.UpdatedAt.Compare(a.UpdatedAt)
}

// Urgent is true when someone answered the reviewer and waits.
func Urgent(p store.Pull) bool {
	return p.Section == store.SectionWaiting && eventRank(p) == 0
}

// Measure counts what the list shows of a review: paths, changed functions, and
// changes no test reaches.
func Measure(paths protocol.Paths, changes int, head string) store.Size {
	untested := map[string]bool{}
	for _, p := range paths.Paths {
		for _, u := range p.Untested {
			untested[u] = true
		}
	}
	return store.Size{Head: head, Paths: len(paths.Paths), Changes: changes, Untested: len(untested)}
}
