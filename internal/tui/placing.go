package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// loadCommented asks for the diffs of the files with drafts, so the drafts
// are on their lines before they are read or sent.
func (r *review) loadCommented(a *App) tea.Cmd {
	var cmds []tea.Cmd
	for _, c := range r.State.Comments {
		if reviewing.Follows(c) {
			cmds = append(cmds, a.loadDiff(c.Path))
		}
	}
	for _, f := range r.OpenFindings() {
		if f.Anchor != "" {
			cmds = append(cmds, a.loadDiff(f.Path))
		}
	}
	return tea.Batch(cmds...)
}

// placeFindings moves the suggestions on path as placeComments does drafts.
func (r *review) placeFindings(path string, doc *diffDoc) bool {
	if r.State.AI == nil {
		return false
	}
	moved := false
	for i := range r.State.AI.Findings {
		f := &r.State.AI.Findings[i]
		last := max(f.Line, f.EndLine)
		if f.Path != path || f.Anchor == "" || f.Thread != "" {
			continue
		}
		now := reviewing.NearestLine(doc.newText, f.Anchor, last)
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

// placeComments moves the drafts on path to where their text is in doc, nil
// when the file is gone, and reports whether any moved.
func (r *review) placeComments(path string, doc *diffDoc) bool {
	if doc == nil {
		return reviewing.PlaceComments(r.State.Comments, r.adrift, path, nil)
	}
	return reviewing.PlaceComments(r.State.Comments, r.adrift, path, doc.side)
}

// placing reports whether a draft's file is still on its way, so its line
// may be an old one.
func (r *review) placing(comments []store.Comment) bool {
	for _, c := range comments {
		if reviewing.Follows(c) && r.loading[c.Path] {
			return true
		}
	}
	return false
}
