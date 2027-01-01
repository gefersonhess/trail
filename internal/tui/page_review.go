package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// withStepSize ends a row of a page's call tree with how much its function
// changed.
func (r *review) withStepSize(a *App, line string, c reviewing.CallRow, w int, cursor bool) string {
	s := a.styles
	n := r.Nodes[c.Row.Node]
	if c.Kind != reviewing.NodeRow || n.Status == protocol.NodeContext {
		return line
	}
	size := ""
	switch {
	case c.Row.Join:
		size = "above"
	case n.Status == protocol.NodeAdded:
		size = "new"
	case n.Status == protocol.NodeDeleted:
		size = "gone"
	default:
		size = r.linesChanged(n)
	}
	style := s.body
	if cursor {
		style = s.cursor
	}
	pad := w - lipgloss.Width(line) - len(size)
	if pad < 1 {
		return line
	}
	return line + style.Render(spaces(pad)) + style.Foreground(s.p.Muted).Render(size)
}

// linesChanged are the lines the change adds to a function and takes from it,
// as difftastic sees them, or as git does until its file's diff is loaded.
func (r *review) linesChanged(n protocol.Node) string {
	added, removed := 0, 0
	if doc := r.diffs[n.Path]; doc != nil {
		for _, l := range doc.lines {
			switch {
			case !l.changed || !inside(l, &n):
			case l.kind == lineAdd:
				added++
			case l.kind == lineDel:
				removed++
			}
		}
	} else {
		for _, id := range n.Hunks {
			added += r.Hunks[id].New.Count
			removed += r.Hunks[id].Old.Count
		}
	}
	var out []string
	if added > 0 {
		out = append(out, "+"+strconv.Itoa(added))
	}
	if removed > 0 {
		out = append(out, "-"+strconv.Itoa(removed))
	}
	return strings.Join(out, " ")
}

// commentedLine is the line of code a comment is on, once its file is loaded.
func (r *review) commentedLine(c store.Comment, style lipgloss.Style, muted lipgloss.Color, w int) []string {
	doc := r.diffs[c.Path]
	if doc == nil {
		return nil
	}
	text := strings.TrimSpace(at(doc.side(c.Side), max(c.Line, c.EndLine)))
	if text == "" {
		return nil
	}
	return []string{style.Foreground(muted).Render(cell("      "+clip(expand(text), w-6), w, false))}
}

// lastCheck is what a reviewer would want to know before a review goes out:
// changes not looked at, changes no test reaches, and commits pushed since.
func (r *review) lastCheck(a *App, w int) []string {
	s := a.styles
	var unseen, untested []string
	for _, n := range r.ChangedNodes() {
		if !r.Seen(n) {
			unseen = append(unseen, n.Short)
		}
	}
	for _, p := range r.PathList() {
		for _, id := range p.Untested {
			if name := r.Short(id); !slices.Contains(untested, name) {
				untested = append(untested, name)
			}
		}
	}
	line := func(style lipgloss.Style, mark, text string) string {
		return style.Render("  "+mark+" ") + s.body.Render(clip(text, w-4))
	}
	rows := []string{"", sectionHeader(s, "", "before you send", "", w)}
	if len(unseen) == 0 {
		rows = append(rows, line(s.ok, "✓", "you have seen every change"))
	} else {
		rows = append(rows, line(s.warn, "○", "not seen yet: "+strings.Join(unseen, "  ")))
	}
	if len(untested) > 0 {
		rows = append(rows, line(s.danger, "!", "no test reaches "+strings.Join(untested, "  ")))
	}
	if r.stored != nil && r.Opened != nil && r.stored.HeadSHA != "" && r.stored.HeadSHA != r.Opened.Commits.Head {
		rows = append(rows, line(s.warn, "Δ", fmt.Sprintf("new commits since you opened it: %s is out", short(r.stored.HeadSHA))))
	}
	return rows
}
