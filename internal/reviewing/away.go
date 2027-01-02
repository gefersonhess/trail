package reviewing

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// awayAfter is how long a reviewer stays away before a review tells them what
// happened meanwhile.
const awayAfter = 7 * 24 * time.Hour

// Visit is when the reviewer last had a review open, and at which commit. It
// is zero unless that was long ago.
type Visit struct {
	At   time.Time
	Head string
}

// LongAgo is the reviewer's last visit, when it was long before now.
func LongAgo(s store.ReviewState, now time.Time) Visit {
	if s.Opened.IsZero() || now.Sub(s.Opened) < awayAfter {
		return Visit{}
	}
	return Visit{At: s.Opened, Head: s.LastHead}
}

// Missed is what happened since a visit: commits of the branch, and comments
// of others. Merging the base is no news, so merges aren't in it.
type Missed struct {
	Since    time.Time
	Commits  []protocol.Commit
	Comments []string
}

// Missed compares the last visit with the review now. Head is the commit under
// review.
func (v Visit) Missed(head string, commits []protocol.Commit, threads []forge.Thread, viewer string) Missed {
	out := Missed{Since: v.At}
	if v.At.IsZero() {
		return out
	}
	if v.Head != head {
		after := slices.IndexFunc(commits, func(c protocol.Commit) bool { return c.ID == v.Head })
		for _, c := range commits[after+1:] {
			if !c.Merge {
				out.Commits = append(out.Commits, c)
			}
		}
	}
	for _, t := range threads {
		for _, c := range t.Comments {
			if c.CreatedAt.After(v.At) && c.Author != viewer {
				out.Comments = append(out.Comments, fmt.Sprintf("%s on %s: %s", c.Author, ThreadLabel(t), strings.TrimSpace(c.Body)))
			}
		}
	}
	return out
}

func (m Missed) Nothing() bool { return len(m.Commits)+len(m.Comments) == 0 }

// Material tells an agent what the reviewer missed, or is "".
func (m Missed) Material() string {
	if m.Nothing() {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nThe reviewer last had this open on %s. Since then:\n", m.Since.Local().Format("2 January 2006"))
	for _, c := range m.Commits {
		fmt.Fprintf(&b, "- commit %s %s\n", c.Short, c.Subject)
	}
	for _, c := range m.Comments {
		fmt.Fprintf(&b, "- %s\n", c)
	}
	b.WriteString("Begin the overview with a catch-up note of a few sentences: what happened since, and what waits for the reviewer.\n")
	return b.String()
}
