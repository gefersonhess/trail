package tui

import (
	"regexp"
	"slices"
	"strings"

	"github.com/gefersonhess/trail/internal/store"
)

// suggestionFence opens a code suggestion. GitHub reads one only from a fence
// that starts its line.
var suggestionFence = regexp.MustCompile("(?m)^ {0,3}(?:```+|~~~+)suggestion\\b.*$")

func hasSuggestion(body string) bool { return suggestionFence.MatchString(body) }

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
	case hasSuggestion(p.text.Value()):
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
	last := max(c.Line, c.EndLine)
	if doc == nil || c.Side != store.SideHead || c.Line < 1 || last > len(doc.newText) {
		return nil
	}
	return slices.Clone(doc.newText[c.Line-1 : last])
}

// written is c with body as its text, and the lines a suggestion in it is
// for. Editing a suggestion doesn't change which those are.
func (r *review) written(c store.Comment, body string) store.Comment {
	c.Body = body
	switch {
	case c.ReplyTo != "" || !hasSuggestion(body):
		c.Replaces = nil
	case c.Replaces == nil:
		c.Replaces = r.commented(c)
	}
	return c
}

// nearestRun is the last line of the run of lines that reads want and ends
// closest to line from, or 0.
func nearestRun(lines, want []string, from int) int {
	found := 0
	for end := len(want); end <= len(lines); end++ {
		if slices.Equal(lines[end-len(want):end], want) && (found == 0 || max(end-from, from-end) < from-found) {
			found = end
		}
	}
	return found
}

// after puts body behind what introduces it, on lines of its own when it
// starts with a suggestion.
func after(intro, body string) string {
	if at := suggestionFence.FindStringIndex(body); at != nil && at[0] == 0 {
		return intro + "\n\n" + body
	}
	return intro + " " + body
}
