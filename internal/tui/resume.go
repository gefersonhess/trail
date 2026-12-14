package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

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

var resumeKeys = []string{"j", "k", "down", "up", "h", "l", "left", "right", "[", "]", "r", "R", "N", "o", "Y", "q",
	"a", "i", "J", "K", "y", "n"}

func (r *review) resumeKey(a *App, cmd string) tea.Cmd {
	switch cmd {
	case "j", "down":
		r.card.top++
	case "k", "up":
		r.card.top = max(r.card.top-1, 0)
	case "l", "right", "]":
		r.card.tab = (r.card.tab + 1) % changeTab(len(changeTabs))
		r.card.top = 0
	case "h", "left", "[":
		r.card.tab = (r.card.tab + changeTab(len(changeTabs)) - 1) % changeTab(len(changeTabs))
		r.card.top = 0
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
	var lines []string
	add := func(l ...string) { lines = append(lines, l...) }
	add("", s.title.Render("  "+r.title()))
	add(s.muted.Render("  " + strings.Join(r.meta(), " · ")))

	add("", r.tabsLine(a))
	body := r.changeLines(a)
	const shown = 12
	r.card.top = min(r.card.top, max(len(body)-shown, 0))
	end := min(r.card.top+shown, len(body))
	add(body[r.card.top:end]...)
	if end < len(body) {
		add(s.muted.Render(fmt.Sprintf("  and %d more lines, j to scroll", len(body)-end)))
	}

	add("", s.accentBold.Render("  why you're here"))
	if r.stored != nil && r.stored.Reason != "" {
		add(s.body.Render("  " + r.stored.Reason))
	}
	if r.state.Note != "" {
		for _, l := range strings.Split(r.state.Note, "\n") {
			add(s.muted.Render("  note: " + clip(l, a.width-10)))
		}
	} else {
		add(s.faint.Render("  no note yet: N writes one for next time"))
	}

	add("", s.accentBold.Render("  where you stopped"))
	seen, total := r.seenCount()
	stopped := []string{fmt.Sprintf("%d/%d hunks seen", seen, total)}
	if v := r.state.Verdict; v != "" {
		stopped = append([]string{string(v)}, stopped...)
	}
	if h := r.state.ReviewedHead; h != "" {
		stopped = append(stopped, "reviewed at "+short(h))
	} else {
		stopped = append(stopped, "not reviewed yet")
	}
	add(s.body.Render("  " + strings.Join(stopped, " · ")))
	for _, l := range r.attention() {
		add(s.warn.Render("  " + l))
	}

	if since := r.sinceLines(a); len(since) > 0 {
		add("", s.accentBold.Render("  since your review"))
		add(since...)
	}
	add(r.aiLines(a)...)
	at := 0
	if r.askInput != nil {
		add("", s.accentBold.Render("  ask  ")+r.askInput.View(), s.muted.Render("  ⏎ ask · esc cancel"))
		at = len(lines) - 1
	}
	add("", s.muted.Render("  r review the changes since · R from the start · h l another view · N note · o GitHub · Y copy its link"))
	return scrollTo(lines, at, height)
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
	parts := []string{s.title.Render("  what this changes ")}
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
			lines = append(lines, style.Render("  "+mark+" ")+s.body.Render(clip(text, a.width-6)))
			where := e.Path
			if e.Line > 0 {
				where = fmt.Sprintf("%s:%d", e.Path, e.Line)
			}
			if e.Breaking {
				where = "breaking · " + where
			}
			if e.Change == "changed" && e.Before != "" && kind == "api" {
				lines = append(lines, s.faint.Render("      was "+clip(e.Before, a.width-12)))
			}
			lines = append(lines, s.muted.Render("    "+where))
		}
		return lines
	}
	return []string{}
}

// graphLines draws each path as a tree, callers above what they call, each
// function marked by what the change does to it and each call the change
// adds drawn in the added colour.
func (r *review) graphLines(a *App) []string {
	s := a.styles
	paths := r.pathList()
	if len(paths) == 0 {
		switch {
		case r.failed != nil:
			return []string{s.danger.Render("  no graph: " + r.failed.Error.Message)}
		case r.paths == nil:
			return []string{s.muted.Render("  " + a.pathsLine())}
		}
		return []string{s.muted.Render("  no paths")}
	}
	breaking := map[string]bool{}
	for _, e := range r.entries("api") {
		if e.Breaking {
			breaking[e.Path+":"+e.Subject] = true
		}
	}
	added := map[[2]string]bool{}
	limit := a.opts.Config.GraphLimit()
	var lines []string
	drawn := map[string]bool{}
	for _, p := range paths {
		for _, e := range p.Edges {
			if e.Status == protocol.EdgeAdded {
				added[[2]string{e.From, e.To}] = true
			}
		}
		var stack []string
		for _, row := range p.Rows {
			stack = append(stack[:min(row.Depth, len(stack))], row.Node)
			if len(drawn) >= limit && !drawn[row.Node] {
				continue
			}
			drawn[row.Node] = true
			n := r.nodes[row.Node]
			mark, style := " ", s.muted
			switch n.Status {
			case protocol.NodeAdded:
				mark, style = "+", s.ok
			case protocol.NodeChanged:
				mark, style = "~", s.warn
			case protocol.NodeDeleted:
				mark, style = "−", s.danger
			case protocol.NodeContext:
			}
			if breaking[n.Path+":"+n.Short] {
				mark, style = "!", s.danger
			}
			line := "  " + strings.Repeat("    ", max(row.Depth-1, 0))
			if row.Depth > 0 {
				arrow := s.border.Render("└─▶ ")
				if added[[2]string{stack[row.Depth-1], row.Node}] {
					arrow = s.ok.Render("└─▶ ")
				}
				line += arrow
			}
			text := mark + " " + n.Short
			if row.Join {
				text += " ↑"
			}
			line += style.Render(text)
			if newSince(n.Since) {
				line += s.accentBold.Render("  ● since")
			}
			lines = append(lines, line)
		}
	}
	all := map[string]bool{}
	for _, p := range paths {
		for _, row := range p.Rows {
			all[row.Node] = true
		}
	}
	if len(all) > len(drawn) {
		lines = append(lines, s.muted.Render(fmt.Sprintf("  and %d more functions: the overview lists every path", len(all)-len(drawn))))
	}
	return append(lines, "", s.muted.Render("  + added  ~ changed  ! breaking  − removed  ")+s.ok.Render("─▶")+s.muted.Render(" a new call  ↑ shown above"))
}

// sinceLines are the commits after the head the reviewer last reviewed,
// newest first; review/commits lists them oldest first.
func (r *review) sinceLines(a *App) []string {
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
		lines = append(lines, s.muted.Render("  "+c.Short+" ")+s.body.Render(clip(c.Subject, a.width-14)))
	}
	if !found && r.commits != nil {
		return append([]string{s.warn.Render("  the branch was rewritten since " + short(head) + ": every commit is new")}, lines...)
	}
	return lines
}
