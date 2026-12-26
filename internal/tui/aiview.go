package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/store"
)

type findingUndo struct {
	id      string
	prev    store.FindingState
	hadPrev bool
	where   string
}

// aiView holds undo history for AI finding triage and in-flight Ask AI state.
type aiView struct {
	undo            []findingUndo
	pendingQuestion string
	pendingContext  string
}

func (r *review) findingPreview(a *App, f store.Finding, w, room int, scroll *int) []string {
	s := a.styles
	kind := r.shownKind(f)
	mark, sevStyle := findingStyle(s, kind)
	where := findingWhere(f)
	if f.Function != "" {
		where += " · " + f.Function
	}
	rows := []string{
		sevStyle.Bold(true).Render(mark+" "+string(kind)) + s.muted.Render("  "+where),
	}
	rows = append(rows, s.markdown(f.Text, w)...)
	if f.Checked != "" {
		rows = append(rows, wrapIn(s.muted, "checked: "+f.Checked, w)...)
	}
	rows = append(rows, s.border.Render(strings.Repeat("─", max(w, 4))))

	codeRoom := max(room-len(rows), 4)
	if doc := r.diffs[f.Path]; doc != nil {
		*scroll = min(*scroll, max(len(doc.lines)-codeRoom-max(findingLineIndex(doc.lines, f.Line)-codeRoom/2, 0), 0))
	}
	rows = append(rows, r.findingDiffLines(a, f, w, codeRoom, *scroll)...)
	return rows
}

func (r *review) findingDiffLines(a *App, f store.Finding, w, room, scroll int) []string {
	s := a.styles
	if f.Path == "" {
		return []string{s.muted.Render("no file attached to this finding")}
	}
	doc := r.diffs[f.Path]
	if doc == nil {
		return []string{s.muted.Render("loading diff for " + f.Path + "…")}
	}
	if len(doc.lines) == 0 {
		return []string{s.muted.Render("empty diff")}
	}
	target := findingLineIndex(doc.lines, f.Line)
	baseStart := max(target-room/2, 0)
	maxStart := max(len(doc.lines)-room, 0)
	start := min(max(baseStart+scroll, 0), maxStart)
	end := min(start+room, len(doc.lines))

	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		l := doc.lines[i]
		out = append(out, r.renderLine(a, f.Path, l, i == target, false, false, w, ""))
	}
	return out
}

func findingLineIndex(lines []diffLine, targetLine int) int {
	if targetLine > 0 {
		for i, l := range lines {
			if l.kind != lineDel && l.new == targetLine {
				return i
			}
		}
		for i, l := range lines {
			if l.kind != lineDel && l.new >= targetLine {
				return i
			}
		}
	}
	for i, l := range lines {
		if l.kind == lineAdd || l.kind == lineDel {
			return i
		}
	}
	return 0
}

func findingWhere(f store.Finding) string {
	if f.EndLine > f.Line {
		return fmt.Sprintf("%s:%d-%d", f.Path, f.Line, f.EndLine)
	}
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d", f.Path, f.Line)
	}
	if f.Path != "" {
		return f.Path
	}
	return "review"
}

func findingStyle(s styles, sev store.CommentKind) (string, lipgloss.Style) {
	switch sev {
	case store.KindBlocking:
		return "!", s.danger
	case store.KindNit, store.KindNote:
		return "·", s.muted
	case store.KindQuestion:
	}
	return "?", s.warn
}
