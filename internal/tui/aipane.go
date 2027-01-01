package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// aiList is the ai pane's cursor over its findings, open first.
type aiList struct {
	at  int
	top int
}

// paneFindings are the AI's findings in the pane's order: open, then kept,
// then dismissed.
func (r *review) paneFindings() []store.Finding {
	if r.State.AI == nil {
		return nil
	}
	var open, kept, dismissed []store.Finding
	for _, f := range r.State.AI.Findings {
		switch st, done := r.State.Findings[f.ID]; {
		case !done:
			open = append(open, f)
		case st == store.FindingKept:
			kept = append(kept, f)
		default:
			dismissed = append(dismissed, f)
		}
	}
	return append(append(open, kept...), dismissed...)
}

func (r *review) showFinding(a *App) tea.Cmd {
	fs := r.paneFindings()
	if r.aiPane.at >= len(fs) || fs[r.aiPane.at].Path == "" {
		return nil
	}
	return a.loadDiff(fs[r.aiPane.at].Path)
}

func (r *review) aiKey(a *App, cmd string) tea.Cmd {
	fs := r.paneFindings()
	at := r.aiPane.at
	switch cmd {
	case "j", "down":
		r.aiPane.at = min(at+1, max(len(fs)-1, 0))
	case "k", "up":
		r.aiPane.at = max(at-1, 0)
	case "gg":
		r.aiPane.at = 0
	case "G":
		r.aiPane.at = max(len(fs)-1, 0)
	case "ctrl+d":
		r.aiPane.top += 8
		return nil
	case "ctrl+u":
		r.aiPane.top = max(r.aiPane.top-8, 0)
		return nil
	case "}", "{":
		r.aiPane.at = r.groupJump(fs, at, cmd == "}")
	case "a":
		return r.runAI(a)
	case "i":
		return r.openAsk(a)
	case "u":
		var id string
		if n := len(r.ai.undo); n > 0 {
			id = r.ai.undo[n-1].id
		}
		cmd := r.undoFinding(a)
		r.openPane(a, railAI)
		r.followFinding(id)
		return tea.Batch(cmd, r.showFinding(a))
	}
	if r.aiPane.at != at {
		r.aiPane.top = 0
		return r.showFinding(a)
	}
	if at >= len(fs) {
		return nil
	}
	f := fs[at]
	switch cmd {
	case "y":
		cmd := r.keep(a, f)
		r.followFinding(f.ID)
		return cmd
	case "e":
		cmd := r.keepEditing(a, f)
		r.followFinding(f.ID)
		return cmd
	case "n":
		cmd := r.dismiss(a, f)
		r.followFinding(f.ID)
		return cmd
	case "enter", "l", "right":
		if f.Path == "" {
			return nil
		}
		defer func() { r.wb.from = railAI }()
		return r.openAtLine(a, f.Path, max(f.Line, 1))
	}
	return nil
}

// groupJump is the first finding of the next group, open, kept or
// dismissed, or of the group before the one at is in; at when there is none.
func (r *review) groupJump(fs []store.Finding, at int, forward bool) int {
	group := func(i int) int {
		switch st, done := r.State.Findings[fs[i].ID]; {
		case !done:
			return 0
		case st == store.FindingKept:
			return 1
		}
		return 2
	}
	if at >= len(fs) {
		return at
	}
	return jumpGroup(groupStarts(len(fs), group), at, forward)
}

// followFinding keeps the cursor on a finding that moved to another group.
func (r *review) followFinding(id string) {
	for i, f := range r.paneFindings() {
		if f.ID == id {
			r.aiPane.at = i
			return
		}
	}
}

// renderAIPane is the ai pane: the AI's overview and its findings grouped
// open, kept and dismissed, over the one under the cursor and its code.
func (r *review) renderAIPane(a *App, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	room := max(height-2, 1)
	inner := max(w-4, 8)
	b := box{title: "ai", tone: toneAI, keys: keys}
	ai := r.State.AI
	if ai == nil {
		msg := "a runs an ai review · i asks a question"
		if a.hasChat() {
			msg = "a asks the chat's agent for a review · i asks it a question"
		}
		switch {
		case r.aiRun != aiIdle:
			msg = r.aiStatus(a)
		case r.aiErr != "":
			return a.messageBox(b, w, height, state, a.styles.failed(r.aiErr))
		case !a.hasChat() && r.aiBlocked(a) != "":
			msg = r.aiBlocked(a)
		}
		return a.emptyBox(b.title, b.tone, w, height, state, keys, msg)
	}
	b.tag = r.aiCounts() + " · " + short(ai.Head)
	if st := r.aiStatus(a); st != "" {
		b.tag += " · " + st
	}

	fs := r.paneFindings()
	r.aiPane.at = min(r.aiPane.at, max(len(fs)-1, 0))
	sec := sectioned{s: s, w: inner}
	if ai.Overview != "" {
		sec.rows = append(sec.rows, s.markdown(ai.Overview, inner)...)
	}
	cursorRow := 0
	group := func(icon, title string, from, to int) {
		var body []string
		for i := from; i < to; i++ {
			if i == r.aiPane.at {
				cursorRow = len(sec.rows) + 1 + len(body)
				if len(sec.rows) > 0 {
					cursorRow++
				}
			}
			body = append(body, r.findingRow(a, fs[i], i == r.aiPane.at, inner))
			a.mark(target{pane: "ai", row: i}, body[len(body)-1:])
		}
		sec.add(icon, title, fmt.Sprint(to-from), body)
	}
	open, kept := 0, 0
	for _, f := range fs {
		switch st, done := r.State.Findings[f.ID]; {
		case !done:
			open++
		case st == store.FindingKept:
			kept++
		}
	}
	group("◆", "open", 0, open)
	group("✓", "kept", open, open+kept)
	group("✗", "dismissed", open+kept, len(fs))
	if len(ai.Asked) > 0 && !a.opts.Page {
		var asked []string
		for _, q := range ai.Asked {
			asked = append(asked, s.body.Render(clip("  › "+q.Question, inner)))
		}
		sec.add("?", "asked", fmt.Sprint(len(ai.Asked)), asked)
	}
	if len(fs) == 0 {
		sec.rows = append(sec.rows, "", s.muted.Render("no findings"))
	}

	listRoom := max(min(len(sec.rows), (room-1)/2), 2)
	if len(fs) == 0 {
		listRoom = room
	}
	b.rows = slicePreview(a.scrollList("ai", sec.rows, cursorRow, listRoom), 0, listRoom)
	if len(fs) > 0 {
		f := fs[r.aiPane.at]
		b.rows = append(b.rows, a.rule(reviewing.FindingWhere(f), inner))
		code := slicePreview(r.findingPreview(a, f, inner, room-listRoom-1, &r.aiPane.top), 0, room-listRoom-1)
		a.mark(target{pane: onFinding, row: -1}, code)
		b.rows = append(b.rows, code...)
	}
	return a.render(b, w, state)
}

// findingRow is one finding in the ai pane's list.
func (r *review) findingRow(a *App, f store.Finding, cur bool, w int) string {
	s := a.styles
	kind := r.shownKind(f)
	mark, sevStyle := findingStyle(s, kind)
	where := " " + reviewing.FindingWhere(f)
	if r.State.Findings[f.ID] == store.FindingKept {
		where = " " + string(kind) + " ✓ kept ·" + where
	}
	text := clip(firstLine(f.Text), max(w-lipgloss.Width(where)-4, 6))
	if cur {
		return s.cursor.Render(cell("▸ "+mark+" "+text+where, w, false))
	}
	left := "  " + sevStyle.Bold(true).Render(mark+" ") + s.body.Render(text)
	return left + spaces(max(w-lipgloss.Width(left)-lipgloss.Width(where), 0)) + s.muted.Render(where)
}
