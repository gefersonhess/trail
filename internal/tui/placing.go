package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/store"
)

// follows reports whether c is a draft that moves with the text of its
// line. A reply belongs to its thread instead.
func follows(c store.Comment) bool {
	return !c.Sent && c.ReplyTo == "" && (c.Anchor != "" || c.Replaces != nil)
}

// loadCommented asks for the diffs of the files with drafts, so the drafts
// are on their lines before they are read or sent.
func (r *review) loadCommented(a *App) tea.Cmd {
	var cmds []tea.Cmd
	for _, c := range r.state.Comments {
		if follows(c) {
			cmds = append(cmds, a.loadDiff(c.Path))
		}
	}
	for _, f := range r.openFindings() {
		if f.Anchor != "" {
			cmds = append(cmds, a.loadDiff(f.Path))
		}
	}
	return tea.Batch(cmds...)
}

// placeFindings moves the suggestions on path as placeComments does drafts.
func (r *review) placeFindings(path string, doc *diffDoc) bool {
	if r.state.AI == nil {
		return false
	}
	moved := false
	for i := range r.state.AI.Findings {
		f := &r.state.AI.Findings[i]
		last := max(f.Line, f.EndLine)
		if f.Path != path || f.Anchor == "" || f.Thread != "" {
			continue
		}
		now := nearestLine(doc.newText, f.Anchor, last)
		if now == 0 || now == last {
			continue
		}
		f.Line = max(f.Line+now-last, 1)
		if f.EndLine != 0 {
			f.EndLine = now
		}
		moved = true
	}
	return moved
}

// placeComments moves the drafts on path to where their text is in doc,
// nil when the file is gone, and reports whether any moved. A draft whose
// text is gone keeps its line and is in r.adrift. A suggestion needs all of
// the lines it replaces, since applying it would undo a change to any.
func (r *review) placeComments(path string, doc *diffDoc) bool {
	moved := false
	for i := range r.state.Comments {
		c := &r.state.Comments[i]
		if c.Path != path || !follows(*c) {
			continue
		}
		last, now := max(c.Line, c.EndLine), 0
		switch {
		case doc == nil:
		case c.Replaces != nil:
			now = nearestRun(doc.side(c.Side), c.Replaces, last)
		default:
			now = nearestLine(doc.side(c.Side), c.Anchor, last)
		}
		if now == 0 {
			r.adrift[c.ID] = true
			continue
		}
		delete(r.adrift, c.ID)
		if now == last {
			continue
		}
		c.Line = max(c.Line+now-last, 1)
		if c.EndLine != 0 {
			c.EndLine = now
		}
		moved = true
	}
	return moved
}

// placing reports whether a draft's file is still on its way, so its line
// may be an old one.
func (r *review) placing(comments []store.Comment) bool {
	for _, c := range comments {
		if follows(c) && r.loading[c.Path] {
			return true
		}
	}
	return false
}
