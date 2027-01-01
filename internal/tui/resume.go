package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
)

type projectionsMsg struct {
	result protocol.ProjectionsResult
	err    error
}

func (a *App) loadProjections() tea.Cmd {
	r := a.review
	if r.opened == nil {
		return nil
	}
	id := r.opened.Review
	return a.do(func(ctx context.Context) tea.Msg {
		var result protocol.ProjectionsResult
		err := a.request(ctx, protocol.MethodReviewProjections, map[string]any{"review": id}, &result)
		return projectionsMsg{result: result, err: err}
	})
}

// hasSince reports whether the server compared the review with a previous
// one.
func (r *review) hasSince() bool {
	if r.opened == nil {
		return false
	}
	for _, f := range r.opened.Files {
		if f.Since != "" {
			return true
		}
	}
	return false
}

// quietPush reports whether every push since the last review left the change
// as it was, such as one that merged the base.
func (r *review) quietPush() bool {
	return r.hasSince() && r.State.ReviewedHead != "" && r.State.ReviewedHead != r.opened.Commits.Head &&
		!slices.ContainsFunc(r.opened.Files, func(f protocol.File) bool { return newSince(f.Since) })
}

// newSince reports whether a node or file changed since the previous review.
func newSince(s protocol.Since) bool {
	return s == protocol.SinceNew || s == protocol.SinceChanged
}

func (r *review) meta() []string {
	var meta []string
	switch {
	case r.Pull != nil:
		meta = append(meta, r.Pull.Author)
		if r.Pull.Checks != "" {
			meta = append(meta, "checks "+strings.ToLower(r.Pull.Checks))
		}
	case r.stored != nil:
		meta = append(meta, r.stored.Repo, r.stored.Author)
		if r.stored.Checks != "" {
			meta = append(meta, "checks "+r.stored.Checks)
		}
	}
	if o := r.opened; o != nil {
		meta = append(meta, count(len(o.Files), "file"), short(o.Commits.Head))
	}
	return meta
}

func (r *review) entries(kind string) []protocol.Entry {
	if r.projections == nil {
		return nil
	}
	for _, k := range r.projections.Kinds {
		if k.Kind == kind {
			return k.Entries
		}
	}
	return nil
}

// projectionLines draws the public API or dependency changes in w cells, or
// nil when none changed.
func (r *review) projectionLines(a *App, kind string, w int) []string {
	s := a.styles
	entries := r.entries(kind)
	if len(entries) == 0 {
		return nil
	}
	var lines []string
	for _, e := range entries {
		mark, style := "~", s.warn
		switch {
		case e.Breaking:
			mark, style = "!", s.danger
		case e.Change == "added":
			mark, style = "+", s.ok
		case e.Change == "removed":
			mark, style = "−", s.danger
		}
		text := e.Subject
		switch {
		case e.Before != "" && e.Detail != "" && kind == "dependencies":
			text += "  " + e.Before + " → " + e.Detail
		case e.Detail != "" && kind == "dependencies":
			text += "  " + e.Detail
		case e.Detail != "":
			text = e.Detail
		case e.Before != "":
			text = e.Before
		}
		lines = append(lines, style.Render("  "+mark+" ")+s.body.Render(clip(text, max(w-4, 16))))
		where := e.Path
		if e.Line > 0 {
			where = fmt.Sprintf("%s:%d", e.Path, e.Line)
		}
		if e.Breaking {
			where = "breaking · " + where
		}
		if e.Change == "changed" && e.Before != "" && kind == "api" {
			lines = append(lines, s.faint.Render("      was "+clip(e.Before, max(w-10, 12))))
		}
		lines = append(lines, s.muted.Render("    "+where))
	}
	return lines
}

func (r *review) breakingNodes() map[string]bool {
	breaking := map[string]bool{}
	for _, e := range r.entries("api") {
		if e.Breaking {
			breaking[e.Path+":"+e.Subject] = true
		}
	}
	return breaking
}

func addedEdges(p protocol.Path) map[[2]string]bool {
	added := map[[2]string]bool{}
	for _, e := range p.Edges {
		if e.Status == protocol.EdgeAdded {
			added[[2]string{e.From, e.To}] = true
		}
	}
	return added
}

// drawRow draws a row of a path's tree: one line, or for a caller chain one
// line per function, the rest under the first.
func (r *review) drawRow(a *App, rows []reviewing.CallRow, at int, added map[[2]string]bool, breaking map[string]bool, indent string, inner int, route map[int]bool, active, cursor bool) []string {
	s := a.styles
	c := rows[at]
	row := c.Row
	n := r.Nodes[row.Node]
	faded := s.body.Foreground(s.p.DimText)
	onRoute := s.body.Foreground(s.p.Info)
	line := ""
	if indent != "" {
		line = s.body.Render(indent)
	}
	gutter := func(d int) string {
		next := nextSibling(rows, at, d)
		switch {
		case next >= 0 && route[next]:
			return onRoute.Render("│")
		case next >= 0:
			return s.muted.Render("│")
		default:
			return s.body.Render(" ")
		}
	}
	if row.Depth > 0 {
		for d := 1; d < row.Depth; d++ {
			line += gutter(d)
		}
		branch := "├"
		if nextSibling(rows, at, row.Depth) < 0 {
			branch = "└"
		}
		if row.Join {
			branch = "┆"
		}
		edgeStyle := s.muted
		switch {
		case route[at]:
			edgeStyle = onRoute
		case c.Kind == reviewing.NodeRow && isAddedEdge(rows, at, added):
			edgeStyle = s.ok
		case c.Kind != reviewing.NodeRow || n.Status == protocol.NodeContext:
			edgeStyle = faded
		}
		line += edgeStyle.Render(branch)
	}
	avail := max(inner-lipgloss.Width(indent)-row.Depth-2, 6)
	mark, markStyle := "◇", faded
	nameStyle := faded
	label := n.Short
	if n.Condition != "" {
		label += " (" + n.Condition + ")"
	}
	showSince := false
	finding := c.Kind == reviewing.NodeRow && hasFinding(n, r.openFindings())
	if finding {
		label = clip(label, avail-4)
	}
	switch c.Kind {
	case reviewing.GroupRow:
		label = fmt.Sprintf("%d callers → %s", c.Count, n.Short)
	case reviewing.ChainRow:
		label = ""
		if len(c.Chain) > 0 {
			label = clipLeft(r.Nodes[c.Chain[0]].Short, avail)
		}
		nameStyle = s.body
		if active {
			mark = "▶"
		}
	case reviewing.NodeRow:
		if n.Status != protocol.NodeContext {
			if r.Seen(n) {
				mark, markStyle = "●", s.ok
			} else {
				mark, markStyle = "○", s.muted
			}
		}
		if active {
			mark = "▶"
		}
		switch n.Status {
		case protocol.NodeAdded:
			nameStyle = s.ok
		case protocol.NodeChanged:
			nameStyle = s.body
		case protocol.NodeDeleted:
			nameStyle = s.danger
		case protocol.NodeContext:
		}
		if breaking[n.Path+":"+n.Short] {
			nameStyle = s.danger
		}
		showSince = newSince(n.Since)
	case reviewing.UnsetRow:
	}
	switch {
	case cursor:
		line += s.cursor.Render(mark + " " + label)
	case active:
		line += s.activeRow.Render(mark + " " + label)
	default:
		line += markStyle.Render(mark) + s.body.Render(" ") + nameStyle.Render(label)
	}
	if showSince {
		line += s.accentBold.Render(" ●")
	}
	if finding {
		line += s.body.Foreground(s.p.AIAccent).Render(" ◆")
	}
	lines := []string{line}
	if c.Kind != reviewing.ChainRow || len(c.Chain) < 2 {
		return lines
	}
	prefix := ""
	if indent != "" {
		prefix = s.body.Render(indent)
	}
	for d := 1; d <= row.Depth; d++ {
		prefix += gutter(d)
	}
	for _, id := range c.Chain[1:] {
		label := "  " + clipLeft(r.Nodes[id].Short, avail)
		switch {
		case cursor:
			lines = append(lines, prefix+s.cursor.Render(label))
		case active:
			lines = append(lines, prefix+s.activeRow.Render(label))
		default:
			lines = append(lines, prefix+faded.Render(label))
		}
	}
	return lines
}

func isAddedEdge(rows []reviewing.CallRow, at int, added map[[2]string]bool) bool {
	if len(added) == 0 {
		return false
	}
	row := rows[at].Row
	want := row.Depth - 1
	for i := at - 1; i >= 0; i-- {
		if rows[i].Row.Depth == want {
			if rows[i].Kind == reviewing.GroupRow {
				for j := i + 1; j < at; j++ {
					if rows[j].Kind == reviewing.ChainRow && added[[2]string{rows[j].Row.Node, row.Node}] {
						return true
					}
				}
				return false
			}
			return added[[2]string{rows[i].Row.Node, row.Node}]
		}
	}
	return false
}

// nextSibling is the next row at depth under the same parent as the row at
// from, or -1 when it is the last.
func nextSibling(rows []reviewing.CallRow, from, depth int) int {
	for i := from + 1; i < len(rows); i++ {
		if rows[i].Row.Depth < depth {
			return -1
		}
		if rows[i].Row.Depth == depth {
			return i
		}
	}
	return -1
}

// route are the rows from a tree's root down to the row at, at included: the
// branches the graph draws in the info colour.
func route(rows []reviewing.CallRow, at int) map[int]bool {
	out := map[int]bool{}
	if at < 0 || at >= len(rows) {
		return out
	}
	out[at] = true
	depth := rows[at].Row.Depth
	for i := at - 1; i >= 0 && depth > 0; i-- {
		if rows[i].Row.Depth < depth {
			out[i] = true
			depth = rows[i].Row.Depth
		}
	}
	return out
}

// sinceLines are the commits after the head the reviewer last reviewed,
// newest first; review/commits lists them oldest first.
func (r *review) sinceLines(a *App, w int) []string {
	s := a.styles
	head := r.State.ReviewedHead
	if head == "" || r.opened == nil || head == r.opened.Commits.Head {
		if r.stored != nil && len(r.stored.Since) > 0 {
			var lines []string
			for _, c := range r.stored.Since {
				sh := short(c.SHA)
				lines = append(lines, s.muted.Render("  "+sh+" ")+s.body.Render(clip(c.Subject, max(w-lipgloss.Width(sh)-3, 12))))
			}
			return lines
		}
		return nil
	}
	var lines []string
	found := false
	for i := len(r.commits) - 1; i >= 0; i-- {
		c := r.commits[i]
		if c.ID == head {
			found = true
			break
		}
		lines = append(lines, s.muted.Render("  "+c.Short+" ")+s.body.Render(clip(c.Subject, max(w-lipgloss.Width(c.Short)-3, 12))))
	}
	if !found && r.commits != nil {
		return append([]string{s.warn.Render("  the branch was rewritten since " + short(head) + ": every commit is new")}, lines...)
	}
	return lines
}

// sinceCount is how many commits came after the head the reviewer last
// reviewed, or -1 when that head isn't among the review's commits.
func (r *review) sinceCount() int {
	head := r.State.ReviewedHead
	if head == "" || r.commits == nil {
		return -1
	}
	for i, c := range r.commits {
		if c.ID == head {
			return len(r.commits) - 1 - i
		}
	}
	return -1
}

// scope names the commits the review covers, short for the rail's tag.
func (r *review) scope() string {
	if r.sinceOnly {
		return r.sinceScope()
	}
	return r.allScope()
}

func (r *review) sinceScope() string {
	if n := r.sinceCount(); n >= 0 {
		return fmt.Sprintf("Δ %d since %s", n, short(r.State.ReviewedHead))
	}
	return "Δ since " + short(r.State.ReviewedHead)
}

func (r *review) allScope() string {
	if r.commits == nil {
		return "all commits"
	}
	return "all " + count(len(r.commits), "commit")
}

// scopeLine is the overview's first row: the commits the review covers and
// what gs switches to.
func (r *review) scopeLine(a *App) string {
	s := a.styles
	if other := r.otherFolderScope(); other != "" {
		return s.accentBold.Render("scope  ") + s.body.Render(r.title()) + s.muted.Render(" · gw → "+other)
	}
	label := r.scope()
	if r.sinceOnly {
		if n := r.sinceCount(); n >= 0 {
			label = fmt.Sprintf("Δ %s since %s", count(n, "commit"), short(r.State.ReviewedHead))
		}
	}
	line := s.accentBold.Render("scope  ") + s.body.Render(label)
	switch {
	case r.sinceOnly:
		line += s.muted.Render(" · gs → " + r.allScope())
	case r.hasSince():
		other := "since " + short(r.State.ReviewedHead)
		if n := r.sinceCount(); n >= 0 {
			other = fmt.Sprintf("%d since %s", n, short(r.State.ReviewedHead))
		}
		line += s.muted.Render(" · gs → " + other)
	}
	return line
}

// shortScope is scope in the few cells the rail's top edge has.
func (r *review) shortScope() string {
	switch {
	case r.target.scope == scopeUncommitted && r.reopened == "":
		return "uncommitted"
	case r.sinceOnly && r.sinceCount() >= 0:
		return fmt.Sprintf("Δ %d", r.sinceCount())
	case r.sinceOnly:
		return "Δ"
	case r.commits == nil:
		return "all"
	}
	return fmt.Sprintf("all %d", len(r.commits))
}
