package tui

import (
	"fmt"
	"strings"

	"github.com/gefersonhess/trail/internal/reviewing"
)

func (r *review) missed() reviewing.Missed {
	return r.away.Missed(r.Opened.Commits.Head, r.commits, r.allThreads(), r.viewer)
}

// awayLine tells the reviewer what they missed, on the overview.
func (r *review) awayLine() string {
	missed := r.missed()
	var what []string
	if len(missed.Commits) > 0 {
		what = append(what, count(len(missed.Commits), "commit"))
	}
	if len(missed.Comments) > 0 {
		what = append(what, count(len(missed.Comments), "comment"))
	}
	if len(what) == 0 {
		return ""
	}
	return fmt.Sprintf("you were last here on %s: %s since. a writes a catch-up note", missed.Since.Local().Format("2 January"), strings.Join(what, " and "))
}
