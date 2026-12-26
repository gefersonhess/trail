package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// awayAfter is how long a reviewer stays away before a review tells them what
// happened meanwhile.
const awayAfter = 7 * 24 * time.Hour

// visit is when the reviewer last had a review open, and at which commit. It
// is zero unless that was long ago.
type visit struct {
	at   time.Time
	head string
}

func longAgo(s store.ReviewState, now time.Time) visit {
	if s.Opened.IsZero() || now.Sub(s.Opened) < awayAfter {
		return visit{}
	}
	return visit{at: s.Opened, head: s.LastHead}
}

// missed are the commits and the comments of others since the reviewer's
// last visit, when that was long ago.
func (r *review) missed() (commits []protocol.Commit, comments []string) {
	if r.away.at.IsZero() {
		return nil, nil
	}
	if r.away.head != r.opened.Commits.Head {
		after := slices.IndexFunc(r.commits, func(c protocol.Commit) bool { return c.ID == r.away.head })
		commits = r.commits[after+1:]
	}
	for _, t := range r.allThreads() {
		for _, c := range t.Comments {
			if c.CreatedAt.After(r.away.at) && c.Author != r.viewer {
				comments = append(comments, fmt.Sprintf("%s on %s: %s", c.Author, threadAskContext(t).label, strings.TrimSpace(c.Body)))
			}
		}
	}
	return commits, comments
}

// awayMaterial tells the agent what the reviewer missed, or is "".
func (r *review) awayMaterial() string {
	commits, comments := r.missed()
	if len(commits)+len(comments) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nThe reviewer last had this open on %s. Since then:\n", r.away.at.Local().Format("2 January 2006"))
	for _, c := range commits {
		fmt.Fprintf(&b, "- commit %s %s\n", c.Short, c.Subject)
	}
	for _, c := range comments {
		fmt.Fprintf(&b, "- %s\n", c)
	}
	b.WriteString("Begin the overview with a catch-up note of a few sentences: what happened since, and what waits for the reviewer.\n")
	return b.String()
}

// awayLine tells the reviewer what they missed, on the overview.
func (r *review) awayLine() string {
	commits, comments := r.missed()
	var what []string
	if len(commits) > 0 {
		what = append(what, count(len(commits), "commit"))
	}
	if len(comments) > 0 {
		what = append(what, count(len(comments), "comment"))
	}
	if len(what) == 0 {
		return ""
	}
	return fmt.Sprintf("you were last here on %s: %s since. a writes a catch-up note", r.away.at.Local().Format("2 January"), strings.Join(what, " and "))
}
