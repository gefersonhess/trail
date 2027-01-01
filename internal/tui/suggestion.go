package tui

import (
	"strings"

	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// suggest puts a suggestion of the comment's own lines in its text, to edit
// in place.
func (r *review) suggest(a *App) {
	p := r.popup
	c := p.comment
	switch {
	case p.note != nil, p.into != nil, r.target.Discussion != nil, c.ReplyTo != "":
		a.warn("a suggestion needs a comment on a line of the diff")
		return
	case c.Side != store.SideHead:
		a.warn("only lines of the new version take a suggestion")
		return
	case reviewing.HasSuggestion(p.text.Value()):
		a.warn("this comment already has a suggestion")
		return
	case r.adrift[c.ID]:
		a.warn("the comment's line changed: write a new one on the line it is now")
		return
	}
	lines := r.commented(c)
	if lines == nil {
		a.warn("trail hasn't read this line's file yet: try again in a moment")
		return
	}
	code := strings.Join(lines, "\n")
	fence := "```"
	for strings.Contains(code, fence) {
		fence += "`"
	}
	p.text.AddLines(fence+"suggestion\n"+code+"\n"+fence, 1)
}

// commented are the lines of the new version c is on, or nil when they
// aren't known.
func (r *review) commented(c store.Comment) []string {
	doc := r.diffs[c.Path]
	if doc == nil {
		return nil
	}
	return reviewing.Covered(c, doc.newText)
}
