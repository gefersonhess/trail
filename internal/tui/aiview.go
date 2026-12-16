package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/store"
)

type aiFilter int

const (
	aiFilterOpen aiFilter = iota
	aiFilterAll
	aiFilterBlocking
	aiFilterQuestion
	aiFilterNit
)

const aiFilterCount = 5

func (f aiFilter) String() string {
	switch f {
	case aiFilterOpen:
		return "open"
	case aiFilterAll:
		return "all"
	case aiFilterBlocking:
		return "blocking"
	case aiFilterQuestion:
		return "question"
	case aiFilterNit:
		return "nit"
	}
	return "open"
}

type findingUndo struct {
	id      string
	prev    store.FindingState
	hadPrev bool
	where   string
}

// aiView holds the state of the AI triage workbench and in-flight Ask AI run.
type aiView struct {
	at              int
	filter          aiFilter
	previewTop      int
	returnView      view
	undo            []findingUndo
	pendingQuestion string
	pendingContext  string
}

var aiKeys = []string{
	"j", "k", "down", "up", "gg", "G", "ctrl+d", "ctrl+u",
	"enter", "y", "n", "u", "f", "a", "i", "-", "esc", "q",
}

var aiListBoxKeys = [][2]string{
	{"j k", "finding"}, {"y", "draft comment"}, {"n", "dismiss"}, {"u", "undo"}, {"⏎", "open in diff"},
}

var aiPreviewBoxKeys = [][2]string{
	{"ctrl+d ctrl+u", "scroll"}, {"i", "ask about this"},
}

func (r *review) openAIView(a *App) tea.Cmd {
	if r.view != viewAI {
		r.ai.returnView = r.view
	}
	r.view = viewAI
	r.ai.previewTop = 0
	shown := r.shownFindings()
	r.ai.at = max(0, min(r.ai.at, len(shown)-1))
	return r.loadFindingDiff(a)
}

func (r *review) shownFindings() []store.Finding {
	if r.state.AI == nil {
		return nil
	}
	var out []store.Finding
	for _, f := range r.state.AI.Findings {
		_, done := r.state.Findings[f.ID]
		switch r.ai.filter {
		case aiFilterOpen:
			if !done {
				out = append(out, f)
			}
		case aiFilterAll:
			out = append(out, f)
		case aiFilterBlocking:
			if !done && f.Severity == store.KindBlocking {
				out = append(out, f)
			}
		case aiFilterQuestion:
			if !done && f.Severity == store.KindQuestion {
				out = append(out, f)
			}
		case aiFilterNit:
			if !done && (f.Severity == store.KindNit || f.Severity == store.KindNote) {
				out = append(out, f)
			}
		}
	}
	return out
}

func (r *review) selectedFinding() (store.Finding, bool) {
	shown := r.shownFindings()
	if len(shown) == 0 {
		return store.Finding{}, false
	}
	at := max(0, min(r.ai.at, len(shown)-1))
	return shown[at], true
}

func (r *review) loadFindingDiff(a *App) tea.Cmd {
	f, ok := r.selectedFinding()
	if !ok || f.Path == "" {
		return nil
	}
	return a.loadDiff(f.Path)
}

func (r *review) aiViewKey(a *App, cmd string) tea.Cmd {
	shown := r.shownFindings()
	moved := r.ai.at
	switch cmd {
	case "j", "down":
		r.ai.at = max(0, min(r.ai.at+1, len(shown)-1))
	case "k", "up":
		r.ai.at = max(r.ai.at-1, 0)
	case "gg":
		r.ai.at = 0
	case "G":
		r.ai.at = max(len(shown)-1, 0)
	case "ctrl+d":
		r.ai.previewTop += 8
		return nil
	case "ctrl+u":
		r.ai.previewTop = max(r.ai.previewTop-8, 0)
		return nil
	case "f":
		r.ai.filter = (r.ai.filter + 1) % aiFilterCount
		r.ai.at, r.ai.previewTop = 0, 0
		return r.loadFindingDiff(a)
	case "a":
		return r.runAI(a)
	case "i":
		return r.openAsk(a)
	case "u":
		return r.undoFinding(a)
	}
	if r.ai.at != moved {
		r.ai.previewTop = 0
		return r.loadFindingDiff(a)
	}
	f, ok := r.selectedFinding()
	if !ok {
		return nil
	}
	switch cmd {
	case "enter":
		if f.Path == "" {
			return nil
		}
		return r.openAtLine(a, f.Path, max(f.Line, 1))
	case "y":
		saveCmd := r.keep(a, f)
		next := r.shownFindings()
		r.ai.at = max(0, min(r.ai.at, len(next)-1))
		r.ai.previewTop = 0
		return tea.Batch(saveCmd, r.loadFindingDiff(a))
	case "n":
		saveCmd := r.dismiss(a, f)
		next := r.shownFindings()
		r.ai.at = max(0, min(r.ai.at, len(next)-1))
		r.ai.previewTop = 0
		return tea.Batch(saveCmd, r.loadFindingDiff(a))
	}
	return nil
}

func (r *review) aiViewLines(a *App, height int) []string {
	s := a.styles
	w := a.width
	ai := r.state.AI
	header := s.title.Render("  ai review")
	if meta := r.aiViewMeta(a); meta != "" {
		header += s.muted.Render("   " + meta)
	}
	lines := []string{"", header}
	if ai != nil && r.opened != nil && ai.Head != r.opened.Commits.Head {
		lines = append(lines, s.warn.Render("  ran on older commit "+short(ai.Head)+": press a to run again on "+short(r.opened.Commits.Head)))
	}
	lines = append(lines, "")

	var overviewRows []string
	if r.aiRun != aiIdle {
		overviewRows = append(overviewRows, s.muted.Render(r.aiStatus(a)))
	}
	if r.aiErr != "" {
		overviewRows = append(overviewRows, wrapIn(s.danger, "error: "+r.aiErr, max(w-6, 24))...)
	}
	switch {
	case ai != nil && ai.Overview != "":
		if len(overviewRows) > 0 {
			overviewRows = append(overviewRows, "")
		}
		overviewRows = append(overviewRows, wrapIn(s.body, ai.Overview, max(w-6, 24))...)
	case ai == nil && r.aiRun == aiIdle && r.aiErr == "":
		msg := "no AI review yet: press a to run one, or i to ask a question"
		if why := r.aiBlocked(a); why != "" {
			msg = why
		}
		overviewRows = append(overviewRows, s.muted.Render(msg))
	}
	if len(overviewRows) == 0 {
		overviewRows = append(overviewRows, s.muted.Render("no overview returned"))
	}
	lines = append(lines, a.render(box{
		title: "overview",
		tag:   "suggestions, not your review: you still read every line",
		tone:  toneAI,
		rows:  overviewRows,
	}, w, boxPlain)...)

	shown := r.shownFindings()
	if len(shown) == 0 {
		msg := "  no findings yet: press a to run an AI review, or i to ask a question"
		if ai != nil {
			switch {
			case len(ai.Findings) == 0:
				msg = "  no findings from this run"
			case r.ai.filter == aiFilterOpen:
				msg = "  all findings triaged · f shows all · u undoes"
			default:
				msg = "  no " + r.ai.filter.String() + " findings · f changes filter"
			}
		}
		lines = append(lines, "", s.muted.Render(msg))
		return append(lines, "", "  "+r.aiFooterHints(s))
	}

	r.ai.at = max(0, min(r.ai.at, len(shown)-1))
	cols := split(w, 2, 2, 3)
	left, right := cols[0], cols[1]
	if w < narrowBelow {
		left, right = w, w
	}
	room := max(height-len(lines)-4, 8)
	if w < narrowBelow {
		room = max((height-len(lines)-6)/2, 6)
	}
	listRows, cursorRow := r.findingListRows(a, shown, max(left-4, 16))
	listRows = scrollTo(listRows, cursorRow, room)
	f := shown[r.ai.at]
	previewRows := r.findingPreview(a, f, max(right-4, 20), room)

	listBox := a.render(box{
		title: fmt.Sprintf("findings (%d)", len(shown)),
		tag:   "showing " + r.ai.filter.String(),
		tone:  toneAI,
		rows:  listRows,
		keys:  aiListBoxKeys,
	}, left, boxFocused)
	previewBox := a.render(box{
		title: "preview · " + findingWhere(f),
		tone:  toneStructure,
		rows:  previewRows,
		keys:  aiPreviewBoxKeys,
	}, right, boxPlain)
	lines = append(lines, a.besideOrStacked(w, listBox, previewBox)...)
	return append(lines, "", "  "+r.aiFooterHints(s))
}

func (r *review) aiFooterHints(s styles) string {
	return keyHints(s, [][2]string{
		{"j k", "finding"}, {"y", "draft"}, {"n", "dismiss"}, {"u", "undo"},
		{"⏎", "open in diff"}, {"i", "ask ai"}, {"f", "filter"}, {"a", "re-run"}, {"-", "back"},
	}, " · ")
}

func (r *review) aiViewMeta(a *App) string {
	if r.aiRun != aiIdle {
		return r.aiStatus(a)
	}
	ai := r.state.AI
	if ai == nil {
		return ""
	}
	open := len(r.openFindings())
	total := len(ai.Findings)
	triaged := total - open
	parts := []string{
		fmt.Sprintf("%d open", open),
		fmt.Sprintf("%d/%d triaged", triaged, total),
		"showing " + r.ai.filter.String(),
	}
	model := ai.Model
	if model == "" {
		model = "default model"
	}
	if ai.Thinking != "" {
		model += " (" + ai.Thinking + ")"
	}
	parts = append(parts, model, short(ai.Head))
	return strings.Join(parts, " · ")
}

func (r *review) findingListRows(a *App, findings []store.Finding, w int) ([]string, int) {
	s := a.styles
	var rows []string
	cursorRow := 0
	for i, f := range findings {
		if i > 0 {
			rows = append(rows, "")
		}
		if i == r.ai.at {
			cursorRow = len(rows)
		}
		kind := r.shownKind(f)
		mark, sevStyle := findingStyle(s, kind)
		pointer := "  "
		textStyle := s.body
		if i == r.ai.at {
			pointer = "▸ "
			textStyle = s.cursor.Bold(true)
		}
		badge := ""
		if st, done := r.state.Findings[f.ID]; done {
			switch st {
			case store.FindingKept:
				badge = s.ok.Render(" ✓ kept")
			case store.FindingDismissed:
				badge = s.faint.Render(" × dismissed")
			}
		}
		where := clipLeft(findingWhere(f), max(w-18, 12))
		head := s.accentBold.Render(pointer) + sevStyle.Bold(true).Render(mark+" "+string(kind)) + badge + s.muted.Render("  "+where)
		rows = append(rows, head)
		for _, wl := range wrapIn(textStyle, f.Text, max(w-4, 16)) {
			rows = append(rows, "    "+wl)
		}
	}
	return rows, cursorRow
}

func (r *review) findingPreview(a *App, f store.Finding, w, room int) []string {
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
	rows = append(rows, wrapIn(s.body, f.Text, w)...)
	rows = append(rows, s.border.Render(strings.Repeat("─", max(w, 4))))

	codeRoom := max(room-len(rows), 4)
	rows = append(rows, r.findingDiffLines(a, f, w, codeRoom)...)
	return rows
}

func (r *review) findingDiffLines(a *App, f store.Finding, w, room int) []string {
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
	// Center around target, then apply any manual ctrl+d/ctrl+u scroll offset.
	baseStart := max(target-room/2, 0)
	maxStart := max(len(doc.lines)-room, 0)
	start := min(max(baseStart+r.ai.previewTop, 0), maxStart)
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
