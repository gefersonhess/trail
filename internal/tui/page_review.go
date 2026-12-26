package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// drawPageStepRow draws a call-tree row for a web page using compact
// single-spine indentation (indenting only when a parent branches into >=2
// children) and method-first naming with muted receiver tags.
func (r *review) drawPageStepRow(a *App, rows []callRow, at int, added map[[2]string]bool, breaking map[string]bool, inner int, route map[int]bool, active, cursor bool) []string {
	s := a.styles
	c := rows[at]
	row := c.row
	n := r.nodes[row.Node]
	faded := s.body.Foreground(s.p.DimText)
	onRoute := s.body.Foreground(s.p.Info).Bold(true)

	// Count actual branching ancestors so single-child pass-through chains
	// stay on a single vertical spine instead of staircase-indenting.
	branchDepth := pageBranchDepth(rows, at)
	line := s.body.Render("  ")
	if row.Depth > 0 {
		for d := 0; d < branchDepth; d++ {
			line += s.body.Render(" ")
		}
		spine := "│"
		switch {
		case row.Join:
			spine = "┆"
		case pageHasSiblings(rows, at) && nextSibling(rows, at, row.Depth) < 0:
			spine = "└"
		case pageHasSiblings(rows, at):
			spine = "├"
		}
		edgeStyle := faded
		switch {
		case route[at]:
			edgeStyle = onRoute
		case c.kind == callRowNode && isAddedEdge(rows, at, added):
			edgeStyle = s.ok
		}
		line += edgeStyle.Render(spine) + s.body.Render(" ")
	}

	avail := max(inner-4-branchDepth, 8)
	mark, markStyle := "·", faded
	if row.Depth == 0 {
		mark, markStyle = "▸", s.body.Foreground(s.p.Info)
	}
	nameStyle := faded
	recv, method := splitReceiver(n.Short)
	if n.Condition != "" {
		method += " (" + n.Condition + ")"
	}
	prevRecv := pageParentReceiver(r, rows, at)
	showRecv := recv != "" && recv != prevRecv
	showSince := false
	finding := c.kind == callRowNode && hasFinding(n, r.openFindings())

	switch c.kind {
	case callRowGroup:
		mark, markStyle = "⇢", s.muted
		method = fmt.Sprintf("%d callers → %s", c.count, method)
		showRecv = false
	case callRowChain:
		method = ""
		if len(c.chain) > 0 {
			_, method = splitReceiver(r.nodes[c.chain[0]].Short)
		}
		nameStyle = s.body
		if active {
			mark, markStyle = "▶", s.ok.Bold(true)
		}
		showRecv = false
	case callRowNode:
		if n.Status != protocol.NodeContext {
			if r.seen(n) {
				mark, markStyle = "●", s.ok
			} else {
				mark, markStyle = "○", s.ok
			}
		}
		if active {
			mark, markStyle = "●", s.ok.Bold(true)
		}
		switch n.Status {
		case protocol.NodeAdded:
			nameStyle = s.ok.Bold(true)
		case protocol.NodeChanged:
			nameStyle = s.body.Bold(active)
		case protocol.NodeDeleted:
			nameStyle = s.danger
		case protocol.NodeContext:
			if route[at] {
				nameStyle = s.body
			}
		}
		if breaking[n.Path+":"+n.Short] {
			nameStyle = s.danger.Bold(true)
		}
		showSince = newSince(n.Since)
	case callRowUnset:
	}

	switch {
	case cursor:
		label := method
		if showRecv {
			label = recv + "." + method
		}
		line += s.cursor.Render(mark + " " + clip(label, avail))
	case active:
		label := method
		if showRecv {
			label = recv + "." + method
		}
		line += s.activeRow.Render(mark + " " + clip(label, avail))
	default:
		line += markStyle.Render(mark) + s.body.Render(" ")
		if showRecv && n.Status != protocol.NodeContext {
			line += faded.Render(recv+".") + nameStyle.Render(method)
		} else {
			line += nameStyle.Render(method)
			if showRecv {
				line += faded.Render(" · " + recv)
			}
		}
	}
	if showSince {
		line += s.accentBold.Render(" ●")
	}
	if finding {
		line += s.body.Foreground(s.p.AIAccent).Render(" ◆")
	}
	line = r.withStepSize(a, line, c, inner, cursor)

	spineKind := ""
	if row.Depth > 0 {
		spineKind = "line"
		switch {
		case row.Join:
			spineKind = "join"
		case pageHasSiblings(rows, at) && nextSibling(rows, at, row.Depth) < 0:
			spineKind = "last"
		case pageHasSiblings(rows, at):
			spineKind = "branch"
		}
	}
	role := "pass"
	switch c.kind {
	case callRowGroup:
		role = "group"
	case callRowChain:
		role = "chain"
	case callRowNode:
		switch {
		case row.Depth == 0 && n.Status == protocol.NodeContext:
			role = "entry"
		case n.Status == protocol.NodeAdded:
			role = "added"
		case n.Status == protocol.NodeDeleted:
			role = "deleted"
		case n.Status == protocol.NodeChanged:
			role = "changed"
		}
	case callRowUnset:
	}
	addedLines, removedLines, badge := 0, 0, ""
	if c.kind == callRowNode && n.Status != protocol.NodeContext {
		switch {
		case c.row.Join:
			badge = "above"
		case n.Status == protocol.NodeAdded:
			badge = "new"
		case n.Status == protocol.NodeDeleted:
			badge = "gone"
		default:
			addedLines, removedLines = r.linesChangedCounts(n)
		}
	}
	recvOut := ""
	if showRecv {
		recvOut = recv
	}
	line = a.markTreeStep(PageTreeStep{
		Role:        role,
		Spine:       spineKind,
		BranchDepth: branchDepth,
		OnRoute:     route[at],
		Active:      active,
		Cursor:      cursor,
		Seen:        c.kind == callRowNode && r.seen(n),
		Method:      method,
		Receiver:    recvOut,
		Added:       addedLines,
		Removed:     removedLines,
		Badge:       badge,
		Since:       showSince,
		Finding:     finding,
		Async:       strings.Contains(strings.ToLower(method), "loop") || strings.Contains(strings.ToLower(method), "async"),
	}, line)

	lines := []string{line}
	if c.kind != callRowChain || len(c.chain) < 2 {
		return lines
	}
	prefix := s.body.Render("  " + spaces(branchDepth) + "│   ")
	for _, id := range c.chain[1:] {
		rName, m := splitReceiver(r.nodes[id].Short)
		label := clipLeft(m, avail)
		var sub string
		switch {
		case cursor:
			sub = prefix + s.cursor.Render(label)
		case active:
			sub = prefix + s.activeRow.Render(label)
		default:
			sub = prefix + faded.Render(label)
		}
		sub = a.markTreeStep(PageTreeStep{
			Role:        "chain",
			Spine:       "line",
			BranchDepth: branchDepth + 1,
			OnRoute:     route[at],
			Active:      active,
			Cursor:      cursor,
			Method:      m,
			Receiver:    rName,
		}, sub)
		lines = append(lines, sub)
	}
	return lines
}

func splitReceiver(short string) (recv, method string) {
	if i := strings.LastIndex(short, "."); i > 0 {
		return short[:i], short[i+1:]
	}
	return "", short
}

func pageParentReceiver(r *review, rows []callRow, at int) string {
	want := rows[at].row.Depth - 1
	for i := at - 1; i >= 0; i-- {
		if rows[i].row.Depth == want {
			recv, _ := splitReceiver(r.nodes[rows[i].row.Node].Short)
			return recv
		}
	}
	return ""
}

func pageHasSiblings(rows []callRow, at int) bool {
	d := rows[at].row.Depth
	if d <= 0 {
		return false
	}
	if nextSibling(rows, at, d) >= 0 {
		return true
	}
	for i := at - 1; i >= 0; i-- {
		if rows[i].row.Depth < d {
			return false
		}
		if rows[i].row.Depth == d {
			return true
		}
	}
	return false
}

func pageBranchDepth(rows []callRow, at int) int {
	branches := 0
	d := rows[at].row.Depth
	cur := at
	for d > 0 {
		if pageHasSiblings(rows, cur) {
			branches++
		}
		want := d - 1
		found := -1
		for i := cur - 1; i >= 0; i-- {
			if rows[i].row.Depth == want {
				found = i
				break
			}
		}
		if found < 0 {
			break
		}
		cur = found
		d = want
	}
	return branches
}

// withStepSize ends a row of a page's call tree with how much its function
// changed.
func (r *review) withStepSize(a *App, line string, c callRow, w int, cursor bool) string {
	s := a.styles
	n := r.nodes[c.row.Node]
	if c.kind != callRowNode || n.Status == protocol.NodeContext {
		return line
	}
	size := ""
	switch {
	case c.row.Join:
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

// linesChangedCounts returns the added and removed line counts for node n.
func (r *review) linesChangedCounts(n protocol.Node) (added, removed int) {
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
			added += r.hunks[id].New.Count
			removed += r.hunks[id].Old.Count
		}
	}
	return added, removed
}

// linesChanged are the lines the change adds to a function and takes from it,
// as difftastic sees them, or as git does until its file's diff is loaded.
func (r *review) linesChanged(n protocol.Node) string {
	added, removed := r.linesChangedCounts(n)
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
	for _, n := range r.changedNodes() {
		if !r.seen(n) {
			unseen = append(unseen, n.Short)
		}
	}
	for _, p := range r.pathList() {
		for _, id := range p.Untested {
			if name := r.short(id); !slices.Contains(untested, name) {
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
	if r.stored != nil && r.opened != nil && r.stored.HeadSHA != "" && r.stored.HeadSHA != r.opened.Commits.Head {
		rows = append(rows, line(s.warn, "Δ", fmt.Sprintf("new commits since you opened it: %s is out", short(r.stored.HeadSHA))))
	}
	return rows
}
