package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

type changeTab int

const (
	tabGraph changeTab = iota
	tabAPI
	tabDeps
)

var changeTabs = []string{"graph", "public api", "deps"}

type resumeCard struct {
	tab changeTab
	top int
	// fn is the graph's function under the cursor, among those it lists.
	fn     int
	folded map[string]bool
}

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

// opensOnCard reports whether a review opens on its resume card: a pull
// request always does, and a local review does once there is something to
// come back to.
func (r *review) opensOnCard() bool {
	s := r.state
	return r.target.Pull != nil || s.ReviewedHead != "" || s.Note != "" || len(s.Comments) > 0
}

var resumeKeys = []string{"j", "k", "down", "up", "h", "l", "left", "right", "[", "]", "r", "R", "N", "e", "o", "Y", "q",
	"a", "i", "J", "K", "y", "n", "enter", "za"}

// cardPanes are the resume card's boxes, in the order tab visits them.
var cardPanes = []pane{
	{name: "what this changes", row: 0, col: 0, keys: [][2]string{{"j k", "function"}, {"za", "fold"}, {"h l", "graph / api / deps"}, {"⏎", "open its path"}}},
	{name: "why you're here", row: 1, col: 0, keys: [][2]string{{"e", "edit the note"}}},
	{name: "where you stopped", row: 1, col: 1, keys: [][2]string{{"r", "review since"}, {"R", "from the start"}}},
	{name: "ai", row: 2, col: 0, keys: [][2]string{{"j k", "finding"}, {"y", "make it my comment"}, {"n", "dismiss"}, {"i", "ask"}, {"a", "ask again"}}},
}

func (r *review) resumeKey(a *App, cmd string) tea.Cmd {
	focus, _ := a.focusOf("card", cardPanes)
	switch focus.name {
	case "what this changes":
		switch cmd {
		case "j", "down":
			r.card.fn++
			r.card.top++
			return nil
		case "k", "up":
			r.card.fn = max(r.card.fn-1, 0)
			r.card.top = max(r.card.top-1, 0)
			return nil
		case "za":
			r.foldGraphPath(a)
			return nil
		case "enter":
			return r.openGraphRow(a)
		}
	case "why you're here":
		if cmd == "e" {
			cmd = "N"
		}
	case "ai":
		switch cmd {
		case "j", "down":
			cmd = "J"
		case "k", "up":
			cmd = "K"
		}
	}
	switch cmd {
	case "l", "right", "]":
		r.card.tab = (r.card.tab + 1) % changeTab(len(changeTabs))
		r.card.top, r.card.fn = 0, 0
	case "h", "left", "[":
		r.card.tab = (r.card.tab + changeTab(len(changeTabs)) - 1) % changeTab(len(changeTabs))
		r.card.top, r.card.fn = 0, 0
	case "r":
		r.sinceOnly = r.hasSince()
		r.view = viewOverview
	case "R":
		r.sinceOnly = false
		r.view = viewOverview
	case "N":
		r.openCompose("why you're here", store.Comment{}, -1, r.state.Note)
		r.popup.into = &r.state.Note
	case "o":
		if r.pull != nil {
			return openURL(a, r.pull.URL)
		}
	case "Y":
		if r.pull != nil {
			return copyText(a, r.pull.URL)
		}
	case "a":
		return r.runAI(a)
	case "i":
		if why := r.aiBlocked(a); why != "" {
			a.notice = why
			return nil
		}
		return r.openAsk()
	case "J":
		r.finding = min(r.finding+1, max(len(r.openFindings())-1, 0))
	case "K":
		r.finding = max(r.finding-1, 0)
	case "y":
		return r.keepFinding(a)
	case "n":
		return r.dismissFinding(a)
	}
	return nil
}

// openGraphRow opens the path of the graph's function under the cursor, at
// that function.
func (r *review) openGraphRow(a *App) tea.Cmd {
	if r.card.tab != tabGraph {
		return nil
	}
	_, refs := r.graph(a, graphOptions{cursor: -1, current: graphRef{path: -1, row: -1}, path: -1})
	var picks []graphRef
	for _, g := range refs {
		if g.path >= 0 {
			picks = append(picks, g)
		}
	}
	if r.card.fn >= len(picks) {
		return nil
	}
	g := picks[r.card.fn]
	return r.openPath(a, g.path, g.row)
}

func (r *review) foldGraphPath(a *App) {
	if r.card.tab != tabGraph {
		return
	}
	_, refs := r.graph(a, graphOptions{cursor: -1, current: graphRef{path: -1, row: -1}, path: -1})
	var picks []graphRef
	for _, g := range refs {
		if g.path >= 0 {
			picks = append(picks, g)
		}
	}
	if r.card.fn >= len(picks) {
		return
	}
	g := picks[r.card.fn]
	paths := r.pathList()
	if g.path >= len(paths) {
		return
	}
	id := paths[g.path].ID
	if r.card.folded == nil {
		r.card.folded = map[string]bool{}
	}
	r.card.folded[id] = !r.card.folded[id]
	_, refs = r.graph(a, graphOptions{cursor: -1, current: graphRef{path: -1, row: -1}, path: -1})
	pick := 0
	for _, ref := range refs {
		if ref.path < 0 {
			continue
		}
		if ref.path == g.path && ref.row == -1 {
			r.card.fn = pick
			r.card.top = min(r.card.top, pick)
			break
		}
		pick++
	}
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

// newSince reports whether a node or file changed since the previous review.
func newSince(s protocol.Since) bool {
	return s == protocol.SinceNew || s == protocol.SinceChanged
}

func (r *review) resumeLines(a *App, height int) []string {
	s := a.styles
	w := a.width
	st := func(name string) boxState { return a.state("card", cardPanes, name) }
	head := []string{"", s.title.Render("  "+r.title()) + s.muted.Render("   "+strings.Join(r.meta(), " · ")), ""}
	// The boxes under the graph are drawn first, so the graph can take the
	// height they leave.
	var lines []string

	cols := split(w, 2, 1, 1)
	half, right := cols[0], cols[1]
	if w < narrowBelow {
		half, right = w, w
	}
	var why []string
	if r.stored != nil && r.stored.Reason != "" {
		why = append(why, wrapIn(s.body, r.stored.Reason, half-4)...)
		why = append(why, "")
	}
	if r.state.Note != "" {
		for i, l := range wrapIn(s.body, r.state.Note, half-10) {
			label := "      "
			if i == 0 {
				label = "note  "
			}
			why = append(why, s.muted.Render(label)+l)
		}
	} else {
		why = append(why, s.faint.Render("no note yet: e writes one for next time"))
	}
	seen, total := r.seenCount()
	stopped := []string{fmt.Sprintf("%d/%d hunks seen", seen, total)}
	if v := r.state.Verdict; v != "" {
		stopped = append([]string{string(v)}, stopped...)
	}
	if h := r.state.ReviewedHead; h != "" {
		stopped = append([]string{"reviewed at " + short(h)}, stopped...)
	} else {
		stopped = append(stopped, "not reviewed yet")
	}
	where := []string{s.body.Render(strings.Join(stopped, " · "))}
	for _, l := range r.attention() {
		where = append(where, wrapIn(s.warn, l, right-4)...)
	}
	if since := r.sinceLines(a, right-4); len(since) > 0 {
		where = append(where, "", s.muted.Render("since then"))
		where = append(where, since...)
	}
	whyBox := a.render(box{title: "why you're here", tone: toneContext, rows: why, keys: cardPanes[1].keys}, half, st("why you're here"))
	whereBox := a.render(box{title: "where you stopped", tone: toneContext, rows: where, keys: cardPanes[2].keys}, right, st("where you stopped"))
	var tailHits []paneHit
	if w < narrowBelow {
		tailHits = append(tailHits, paneHit{rect: rect{x: 0, y: len(lines), w: half, h: len(whyBox)}, layout: "card", pane: "why you're here"})
		lines = append(lines, whyBox...)
		tailHits = append(tailHits, paneHit{rect: rect{x: 0, y: len(lines), w: right, h: len(whereBox)}, layout: "card", pane: "where you stopped"})
		lines = append(lines, whereBox...)
	} else {
		tailHits = append(tailHits,
			paneHit{rect: rect{x: 0, y: len(lines), w: half, h: len(whyBox)}, layout: "card", pane: "why you're here"},
			paneHit{rect: rect{x: half + 2, y: len(lines), w: right, h: len(whereBox)}, layout: "card", pane: "where you stopped"},
		)
		lines = append(lines, a.beside(2, whyBox, whereBox)...)
	}
	ai := r.aiLines(a)
	if r.askInput != nil {
		ai = append(ai, "", s.accentBold.Render("ask  ")+r.askInput.View(), s.muted.Render("⏎ ask · esc cancel"))
	}
	aiBox := a.render(box{title: "ai", tag: "suggestions, not your review: you still read every line", tone: toneAI,
		rows: ai, keys: cardPanes[3].keys}, w, st("ai"))
	tailHits = append(tailHits, paneHit{rect: rect{x: 0, y: len(lines), w: w, h: len(aiBox)}, layout: "card", pane: "ai"})
	lines = append(lines, aiBox...)
	lines = append(lines, "", keyHints(s, [][2]string{{"r", "review what changed since"}, {"R", "from the start"}, {"a", "ask the ai"}, {"o", "GitHub"}, {"Y", "copy link"}}, "   "))
	body := r.changeLines(a)
	// The graph box's frame, tabs line and blank take 5 lines, the "and n
	// more" line one more; a short window still shows 12.
	shown := max(height-len(head)-len(lines)-6, 12)
	r.card.top = min(r.card.top, max(len(body)-shown, 0))
	end := min(r.card.top+shown, len(body))
	rows := append([]string{r.tabsLine(a), ""}, body[r.card.top:end]...)
	if end < len(body) {
		rows = append(rows, s.muted.Render(fmt.Sprintf("and %d more lines: j to scroll", len(body)-end)))
	}
	graph := a.render(box{title: "what this changes", tone: toneStructure, rows: rows, keys: cardPanes[0].keys}, w, st("what this changes"))
	a.addHit(0, 1+len(head), w, len(graph), "card", "what this changes")
	tailStart := len(head) + len(graph)
	for _, h := range tailHits {
		y0 := tailStart + h.rect.y
		y1 := min(y0+h.rect.h, height)
		a.addHit(h.rect.x, 1+y0, h.rect.w, y1-y0, h.layout, h.pane)
	}
	lines = append(append(head, graph...), lines...)
	return scrollTo(lines, 0, height)
}

func (r *review) meta() []string {
	var meta []string
	switch {
	case r.pull != nil:
		meta = append(meta, r.pull.Author)
		if r.pull.Checks != "" {
			meta = append(meta, "checks "+strings.ToLower(r.pull.Checks))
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

func (r *review) tabsLine(a *App) string {
	s := a.styles
	counts := []int{len(r.changedNodes()), len(r.entries("api")), len(r.entries("dependencies"))}
	var parts []string
	for i, name := range changeTabs {
		label := fmt.Sprintf(" %s %d ", name, counts[i])
		if changeTab(i) == r.card.tab {
			parts = append(parts, s.activeRow.Render(label))
		} else {
			parts = append(parts, s.muted.Render(label))
		}
	}
	return strings.Join(parts, " ")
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

func (r *review) changeLines(a *App) []string {
	s := a.styles
	switch r.card.tab {
	case tabGraph:
		return r.graphLines(a)
	case tabAPI, tabDeps:
		kind := "api"
		if r.card.tab == tabDeps {
			kind = "dependencies"
		}
		if r.projErr != nil {
			return []string{s.danger.Render("  " + errorText(r.projErr))}
		}
		if r.projections == nil {
			return []string{s.muted.Render("  reading")}
		}
		entries := r.entries(kind)
		if len(entries) == 0 {
			return []string{s.muted.Render("  no changes")}
		}
		lines := []string{}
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
			lines = append(lines, style.Render("  "+mark+" ")+s.body.Render(clip(text, a.width-10)))
			where := e.Path
			if e.Line > 0 {
				where = fmt.Sprintf("%s:%d", e.Path, e.Line)
			}
			if e.Breaking {
				where = "breaking · " + where
			}
			if e.Change == "changed" && e.Before != "" && kind == "api" {
				lines = append(lines, s.faint.Render("      was "+clip(e.Before, a.width-14)))
			}
			lines = append(lines, s.muted.Render("    "+where))
		}
		return lines
	}
	return []string{}
}

// graphRef is which path, and which of its rows, a line of the graph
// draws; path is -1 for a line that draws none, and row is -1 for a path's
// header line.
type graphRef struct {
	path, row int
}

// graphOptions shape the graph: the line under the cursor among the
// selectable lines, the step to mark as the current one, and the single
// path to draw (-1 for every path, with a foldable header on each).
type graphOptions struct {
	cursor  int
	current graphRef
	path    int
}

// graph draws each path as a tree, callers above what they call, each
// function marked with its review progress and coloured by what the change
// does to it. refs says what each line draws.
func (r *review) graph(a *App, o graphOptions) ([]string, []graphRef) {
	s := a.styles
	none := graphRef{path: -1, row: -1}
	paths := r.pathList()
	if len(paths) == 0 {
		switch {
		case r.failed != nil:
			return []string{s.danger.Render("no graph: " + r.failed.Error.Message)}, []graphRef{none}
		case r.paths == nil:
			return []string{s.muted.Render(a.pathsLine())}, []graphRef{none}
		}
		return []string{s.muted.Render("no paths")}, []graphRef{none}
	}
	breaking := r.breakingNodes()
	limit := a.opts.Config.GraphLimit()
	lines := []string{}
	refs := []graphRef{}
	drawn := map[string]bool{}
	skipped := map[string]bool{}
	pick := 0
	for pi, p := range paths {
		if o.path >= 0 && pi != o.path {
			continue
		}
		indent := ""
		if o.path < 0 {
			indent = "  "
			done, all := r.pathProgress(p)
			fold := "▾"
			if r.card.folded[p.ID] {
				fold = "▸"
			}
			head := fmt.Sprintf("%s %d  %s", fold, pi+1, r.pathName(p))
			info := fmt.Sprintf("  %d/%d reviewed", done, all)
			line := s.body.Render(head) + s.muted.Render(info)
			if pick == o.cursor {
				line = s.cursor.Render(head) + s.muted.Render(info)
			}
			lines, refs = append(lines, line), append(refs, graphRef{path: pi, row: -1})
			pick++
			if r.card.folded[p.ID] {
				continue
			}
		}
		added := addedEdges(p)
		calls := r.callRows(p)
		if o.path < 0 {
			if types := r.changedTypes(p); len(types) > 0 {
				lines = append(lines, s.body.Render(indent)+s.muted.Render(clip("changed types: "+strings.Join(types, ", "), max(a.width-12, 20))))
				refs = append(refs, none)
			}
		}
		rows := []protocol.Row{}
		rowIdx := []int{}
		for _, c := range calls {
			row := c.row
			if o.path < 0 && len(drawn) >= limit && !drawn[row.Node] {
				skipped[row.Node] = true
				continue
			}
			drawn[row.Node] = true
			rows = append(rows, row)
			rowIdx = append(rowIdx, c.at)
		}
		current := -1
		for k, ri := range rowIdx {
			if o.current.path == pi && o.current.row == ri {
				current = k
			}
		}
		onRoute := route(rows, current)
		for k := range rows {
			ri := rowIdx[k]
			active := k == current
			line := r.drawRow(a, rows, k, added, breaking, indent, onRoute, active, pick == o.cursor)
			lines, refs = append(lines, line), append(refs, graphRef{path: pi, row: ri})
			pick++
		}
	}
	for id := range drawn {
		delete(skipped, id)
	}
	if len(skipped) > 0 {
		lines, refs = append(lines, s.muted.Render(fmt.Sprintf("and %d more functions: the overview lists every path", len(skipped)))), append(refs, none)
	}
	return lines, refs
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

func (r *review) drawRow(a *App, rows []protocol.Row, at int, added map[[2]string]bool, breaking map[string]bool, indent string, route map[int]bool, active, cursor bool) string {
	s := a.styles
	row := rows[at]
	n := r.nodes[row.Node]
	faded := s.body.Foreground(s.p.DimText)
	onRoute := s.body.Foreground(s.p.Info)
	line := ""
	if indent != "" {
		line = s.body.Render(indent)
	}
	if row.Depth > 0 {
		for d := 1; d < row.Depth; d++ {
			next := nextSibling(rows, at, d)
			switch {
			case next >= 0 && route[next]:
				line += onRoute.Render("│")
			case next >= 0:
				line += s.muted.Render("│")
			default:
				line += s.body.Render(" ")
			}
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
		case added[[2]string{parentNode(rows, at), row.Node}]:
			edgeStyle = s.ok
		case n.Status == protocol.NodeContext:
			edgeStyle = faded
		}
		line += edgeStyle.Render(branch)
	}
	mark, markStyle := "◇", faded
	if n.Status != protocol.NodeContext {
		if r.seen(n) {
			mark, markStyle = "●", s.ok
		} else {
			mark, markStyle = "○", s.muted
		}
	}
	if active {
		mark = "▶"
	}
	nameStyle := faded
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
	switch {
	case cursor:
		line += s.cursor.Render(mark + " " + n.Short)
	case active:
		line += s.activeRow.Render(mark + " " + n.Short)
	default:
		line += markStyle.Render(mark) + s.body.Render(" ") + nameStyle.Render(n.Short)
	}
	if newSince(n.Since) {
		line += s.accentBold.Render("  ● since")
	}
	return line
}

// nextSibling is the next row at depth under the same parent as the row at
// from, or -1 when it is the last.
func nextSibling(rows []protocol.Row, from, depth int) int {
	for i := from + 1; i < len(rows); i++ {
		if rows[i].Depth < depth {
			return -1
		}
		if rows[i].Depth == depth {
			return i
		}
	}
	return -1
}

// route are the rows from a tree's root down to the row at, at included: the
// branches the graph draws in the info colour.
func route(rows []protocol.Row, at int) map[int]bool {
	out := map[int]bool{}
	if at < 0 || at >= len(rows) {
		return out
	}
	out[at] = true
	depth := rows[at].Depth
	for i := at - 1; i >= 0 && depth > 0; i-- {
		if rows[i].Depth < depth {
			out[i] = true
			depth = rows[i].Depth
		}
	}
	return out
}

func parentNode(rows []protocol.Row, at int) string {
	want := rows[at].Depth - 1
	for i := at - 1; i >= 0; i-- {
		if rows[i].Depth == want {
			return rows[i].Node
		}
	}
	return ""
}

func (r *review) graphLines(a *App) []string {
	_, refs := r.graph(a, graphOptions{cursor: -1, current: graphRef{path: -1, row: -1}, path: -1})
	picks := 0
	for _, g := range refs {
		if g.path >= 0 {
			picks++
		}
	}
	r.card.fn = min(r.card.fn, max(picks-1, 0))
	cursor := -1
	if f, _ := a.focusOf("card", cardPanes); f.name == "what this changes" {
		cursor = r.card.fn
	}
	lines, _ := r.graph(a, graphOptions{cursor: cursor, current: graphRef{path: -1, row: -1}, path: -1})
	return lines
}

// sinceLines are the commits after the head the reviewer last reviewed,
// newest first; review/commits lists them oldest first.
func (r *review) sinceLines(a *App, w int) []string {
	s := a.styles
	head := r.state.ReviewedHead
	if head == "" || r.opened == nil || head == r.opened.Commits.Head {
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
		lines = append(lines, s.muted.Render("  "+c.Short+" ")+s.body.Render(clip(c.Subject, w-lipgloss.Width(c.Short)-3)))
	}
	if !found && r.commits != nil {
		return append([]string{s.warn.Render("  the branch was rewritten since " + short(head) + ": every commit is new")}, lines...)
	}
	return lines
}
