package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/protocol"
)

// shortCommit is how many characters of a commit id the app shows, as git
// does by default.
const shortCommit = 7

// ansiStyle holds the ANSI escape prefix and suffix lipgloss produces for a
// style, so hot per-line rendering skips repeated hex parsing and termenv
// formatting while keeping identical output.
type ansiStyle struct {
	open, close string
}

func bake(st lipgloss.Style) ansiStyle {
	const sentinel = "\x00"
	open, close, ok := strings.Cut(st.Render(sentinel), sentinel)
	if !ok {
		return ansiStyle{}
	}
	return ansiStyle{open: open, close: close}
}

func (s ansiStyle) render(text string) string {
	if text == "" {
		return ""
	}
	if s.open == "" && s.close == "" {
		return text
	}
	return s.open + text + s.close
}

// linePalette holds the pre-baked ANSI styles for one diff-line background.
type linePalette struct {
	base         ansiStyle
	text         ansiStyle
	textUnder    ansiStyle
	muted        ansiStyle
	ok           ansiStyle
	okBold       ansiStyle
	dangerBold   ansiStyle
	warn         ansiStyle
	addSpan      ansiStyle
	addSpanUnder ansiStyle
	delSpan      ansiStyle
	delSpanUnder ansiStyle
	dimText      ansiStyle
	dimAdd       ansiStyle
	dimDel       ansiStyle
}

func newLinePalette(base lipgloss.Style, p palette) linePalette {
	addSpan := base.Foreground(p.AddText).Bold(true)
	delSpan := base.Foreground(p.DelText).Bold(true)
	return linePalette{
		base:         bake(base),
		text:         bake(base),
		textUnder:    bake(base.Underline(true)),
		muted:        bake(base.Foreground(p.Muted)),
		ok:           bake(base.Foreground(p.Ok)),
		okBold:       bake(base.Foreground(p.Ok).Bold(true)),
		dangerBold:   bake(base.Foreground(p.Danger).Bold(true)),
		warn:         bake(base.Foreground(p.Warn)),
		addSpan:      bake(addSpan),
		addSpanUnder: bake(addSpan.Underline(true)),
		delSpan:      bake(delSpan),
		delSpanUnder: bake(delSpan.Underline(true)),
		dimText:      bake(base.Foreground(p.DimText)),
		dimAdd:       bake(base.Foreground(p.DimAdd)),
		dimDel:       bake(base.Foreground(p.DimDel)),
	}
}

type styles struct {
	p                                 palette
	brand, tab, activeTab, bar        lipgloss.Style
	notice, key                       lipgloss.Style
	body, title, muted, faint, danger lipgloss.Style
	warn, ok, accentBold, border      lipgloss.Style
	cursor, selected, activeRow       lipgloss.Style
	ai, aiMuted                       lipgloss.Style

	bodyAnsi   ansiStyle
	chipAnsi   ansiStyle
	lineBody   linePalette
	lineCursor linePalette
	lineSel    linePalette
	lineAddBg  linePalette
	lineDelBg  linePalette
}

func newStyles(t Theme) styles {
	p := t.palette
	body := lipgloss.NewStyle().Background(p.Bg).Foreground(p.Text)
	bar := lipgloss.NewStyle().Background(p.Panel).Foreground(p.Muted)
	cursor := lipgloss.NewStyle().Background(p.Panel).Foreground(p.Text)
	selected := lipgloss.NewStyle().Background(p.AccentSoft).Foreground(p.Text)
	return styles{
		p:          p,
		brand:      lipgloss.NewStyle().Background(p.Accent).Foreground(p.OnAccent).Bold(true),
		tab:        bar,
		activeTab:  lipgloss.NewStyle().Background(p.AccentSoft).Foreground(p.Accent).Bold(true),
		bar:        bar,
		notice:     bar.Foreground(p.Warn),
		key:        bar.Foreground(p.Accent),
		body:       body,
		title:      body.Bold(true),
		muted:      body.Foreground(p.Muted),
		faint:      body.Foreground(p.Faint),
		danger:     body.Foreground(p.Danger),
		warn:       body.Foreground(p.Warn),
		ok:         body.Foreground(p.Ok),
		accentBold: body.Foreground(p.Accent).Bold(true),
		border:     body.Foreground(p.Border),
		cursor:     cursor,
		selected:   selected,
		activeRow:  lipgloss.NewStyle().Background(p.AccentSoft).Foreground(p.Accent).Bold(true),
		ai:         lipgloss.NewStyle().Background(p.AIBg).Foreground(p.AIText),
		aiMuted:    lipgloss.NewStyle().Background(p.AIBg).Foreground(p.AIMuted),

		bodyAnsi:   bake(body),
		chipAnsi:   bake(body.Background(p.WarnSoft).Foreground(p.Warn)),
		lineBody:   newLinePalette(body, p),
		lineCursor: newLinePalette(cursor, p),
		lineSel:    newLinePalette(selected, p),
		lineAddBg:  newLinePalette(body.Background(p.AddSoft), p),
		lineDelBg:  newLinePalette(body.Background(p.DelSoft), p),
	}
}

func (a *App) View() string {
	height := max(a.height-2, 0)
	var lines []string
	switch {
	case a.help:
		lines = a.helpLines()
	default:
		lines = a.screenLines(height)
	}
	if a.screen == screenReview && a.review != nil && a.review.popup != nil {
		lines = overlay(lines, a.review.popupView(a, a.width, height), height)
	}
	if a.screen == screenInbox && a.inboxSearch != nil {
		r := &review{popup: a.inboxSearch}
		lines = overlay(lines, r.popupView(a, a.width, height), height)
	}
	filled := !a.help && a.screen == screenReview && a.review != nil &&
		a.review.opened != nil && a.review.view == viewPath && a.review.popup == nil && a.width >= 8
	var b strings.Builder
	b.WriteString(a.tabBar())
	for i := range height {
		b.WriteString("\n")
		if i < len(lines) {
			if filled {
				b.WriteString(lines[i])
			} else {
				b.WriteString(a.fill(lines[i], a.styles.body))
			}
		} else {
			b.WriteString(a.fill("", a.styles.body))
		}
	}
	b.WriteString("\n")
	b.WriteString(a.statusLine())
	return b.String()
}

// overlay draws box over the lower part of lines.
func overlay(lines []string, box string, height int) []string {
	boxLines := strings.Split(box, "\n")
	out := make([]string, height)
	copy(out, lines)
	top := max(0, height-len(boxLines)-1)
	for i, l := range boxLines {
		if top+i < height {
			out[top+i] = "    " + l
		}
	}
	return out
}

// fill pads a rendered line to the window's width in style's background.
func (a *App) fill(line string, style lipgloss.Style) string {
	pad := a.width - lipgloss.Width(line)
	if pad <= 0 {
		return line
	}
	return line + style.Render(strings.Repeat(" ", pad))
}

func (a *App) tabBar() string {
	s := a.styles
	parts := []string{s.brand.Render(" trail ")}
	for _, sc := range screens {
		style := s.tab
		if sc == a.screen {
			style = s.activeTab
		}
		name := sc.name()
		if sc == screenReview && a.review != nil {
			name = a.review.label()
		}
		parts = append(parts, style.Render(" "+name+" "))
	}
	left := strings.Join(parts, "")
	badge := a.notice
	badgeStyle := s.notice
	if badge == "" && a.screen == screenReview && a.review != nil {
		if st := a.review.aiStatus(a); st != "" {
			badge = st
			badgeStyle = s.muted
		}
	}
	if badge == "" {
		return a.fill(left, s.bar)
	}
	right := badgeStyle.Render(" " + clip(badge, max(a.width-lipgloss.Width(left)-4, 10)) + " ")
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return a.fill(left, s.bar)
	}
	return left + s.bar.Render(strings.Repeat(" ", gap)) + right
}

func (a *App) statusLine() string {
	s := a.styles
	if name, panes := a.layout(); len(panes) > 1 && !a.help {
		return a.focusLine(name, panes)
	}
	context := a.context()
	if p := a.keys.pending(); p != "" {
		context += "  " + p
	}
	left := s.bar.Render(" " + context)
	var keys []string
	for _, k := range a.statusKeys() {
		keys = append(keys, s.key.Render(k[0])+s.bar.Render(" "+k[1]))
	}
	right := strings.Join(keys, s.bar.Render("  ")) + s.bar.Render(" ")
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return a.fill(left, s.bar)
	}
	return left + s.bar.Render(strings.Repeat(" ", gap)) + right
}

// focusLine names the focused box and its keys, and how to move the focus.
func (a *App) focusLine(layout string, panes []pane) string {
	s := a.styles
	p, _ := a.focusOf(layout, panes)
	left := s.bar.Foreground(s.p.Accent).Bold(true).Render(" " + p.name)
	for _, k := range p.keys {
		left += s.key.Render("  "+k[0]) + s.bar.Render(" "+k[1])
	}
	if pending := a.keys.pending(); pending != "" {
		left += s.bar.Render("  " + pending)
	}
	right := s.key.Render("tab") + s.bar.Render(" next box  ") + s.key.Render("ctrl+hjkl") + s.bar.Render(" move  ") +
		s.key.Render("gt") + s.bar.Render(" screen  ") + s.key.Render("?") + s.bar.Render(" keys ")
	if room := a.width - lipgloss.Width(right) - 2; lipgloss.Width(left) > room {
		left = ansi.Truncate(left, max(room, 0), "…")
	}
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return a.fill(left, s.bar)
	}
	return left + s.bar.Render(strings.Repeat(" ", gap)) + right
}

func (a *App) statusKeys() [][2]string {
	if a.screen == screenReview && a.review != nil && a.review.opened != nil {
		switch a.review.view {
		case viewOverview:
			return [][2]string{{"⏎", "open"}, {"za", "unfold"}, {"r", "resume"}, {"gc", "card"}, {"S", "send"}, {"?", "keys"}}
		case viewResume:
			return [][2]string{{"r", "review the changes"}, {"R", "from the start"}, {"A", "ai triage"}, {"a", "ai review"}, {"i", "ask ai"}, {"N", "note"}, {"?", "keys"}}
		case viewAI:
			return [][2]string{{"y", "draft"}, {"n", "dismiss"}, {"u", "undo"}, {"⏎", "open"}, {"i", "ask ai"}, {"f", "filter"}, {"-", "back"}, {"?", "keys"}}
		case viewPath:
			return [][2]string{{"]s", "step"}, {"]c", "change"}, {"]]", "follow"}, {"cc", "comment"}, {"gd", "peek"}, {"-", "back"}, {"?", "keys"}}
		case viewThreads:
			return [][2]string{{"r", "reply"}, {"x", "resolve"}, {"u", "undo"}, {"f", "filter"}, {"-", "back"}, {"?", "keys"}}
		case viewSend, viewCommits, viewMap, viewUnset:
			return [][2]string{{"⏎", "open"}, {"-", "back"}, {"?", "keys"}}
		}
	}
	if a.screen == screenInbox && a.opts.Store != nil {
		return [][2]string{{"⏎", "open"}, {"s", "size"}, {"h l", "section"}, {"d", "done"}, {"m", "mute"}, {"/", "filter"}, {"o", "github"}, {"?", "keys"}}
	}
	if a.screen == screenSettings {
		return [][2]string{{"⏎", "change"}, {"a", "add"}, {"d", "remove"}, {"?", "keys"}}
	}
	return [][2]string{{"gt", "next screen"}, {"?", "keys"}, {"q", "quit"}}
}

func (a *App) context() string {
	switch a.screen {
	case screenReview:
		r := a.review
		if r == nil {
			return "review"
		}
		ctx := r.label()
		if r.reopened != "" {
			ctx += " · " + r.reopened
		}
		if r.view == viewPath {
			pv := &r.pv
			ctx = pv.current().file + fmt.Sprintf(" · step %d/%d", pv.at+1, len(pv.steps))
		}
		return ctx
	case screenSettings:
		return "settings"
	case screenInbox, screenUnset:
	}
	return "inbox"
}

func (sc screen) name() string {
	switch sc {
	case screenReview:
		return "review"
	case screenSettings:
		return "settings"
	case screenInbox, screenUnset:
	}
	return "inbox"
}

func (a *App) screenLines(height int) []string {
	switch a.screen {
	case screenReview:
		if a.review == nil {
			return []string{"", a.styles.muted.Render("  No review open. Start one with trail main..feature")}
		}
		return a.review.lines2(a, height)
	case screenSettings:
		return a.settingsLines(height)
	case screenInbox, screenUnset:
	}
	if a.opts.Store == nil {
		return []string{
			"",
			a.styles.title.Render("  Inbox"),
			"",
			a.styles.muted.Render("  The pull requests waiting on you will show here once trail watch runs."),
			a.styles.muted.Render("  To review two revisions now: trail main..feature"),
		}
	}
	return a.inboxLines(height)
}

func (a *App) pathsLine() string {
	r := a.review
	switch {
	case r == nil:
		return ""
	case r.failed != nil:
		return "no paths: " + r.failed.Error.Message
	case r.paths != nil && r.paths.Final:
		return count(len(r.paths.Paths), "path") + " through the change"
	case r.progress != nil && r.progress.Phase == protocol.PhaseWalking:
		return fmt.Sprintf("finding paths: %s, %d of %d functions", r.progress.Language, r.progress.Done, r.progress.Total)
	case r.progress != nil:
		return "finding paths: starting the " + r.progress.Language + " language server"
	}
	return "finding paths"
}

func (a *App) helpLines() []string {
	s := a.styles
	lines := []string{"", s.title.Render("  Keys")}
	// keyW lines every section's descriptions up in one column: two cells
	// past the longest key on the screen.
	keyW := 0
	var sections []func()
	section := func(name string, keys [][2]string) {
		for _, k := range keys {
			keyW = max(keyW, lipgloss.Width(k[0]))
		}
		sections = append(sections, func() {
			lines = append(lines, "", s.accentBold.Render("  "+name))
			for _, k := range keys {
				lines = append(lines, s.body.Render("  "+cell(k[0], keyW+2, false))+s.muted.Render(clip(k[1], a.width-keyW-4)))
			}
		})
	}
	if a.screen == screenInbox {
		section("inbox", [][2]string{
			{"j k  gg G", "move in the focused box"}, {"h l  [ ]", "previous and next section"}, {"J K", "previous and next repository, owner or host"}, {"za", "in the repositories, fold or unfold an owner"},
			{"a", "in the repositories, show or hide the ones with no open pull requests"},
			{"⏎", "open the pull request's review"},
			{"d", "done: out of the inbox until it changes"}, {"m", "mute: no notifications"},
			{"/", "filter by title, repository or author"}, {"o", "open it on GitHub"},
			{"s", "measure it: paths, changed functions, changes no test reaches"},
		})
	}
	if a.screen == screenSettings {
		section("settings", [][2]string{
			{"j k  gg G", "move in the focused box"}, {"⏎  l", "in the categories, open one"}, {"h", "back to the categories"},
			{"⏎  space", "change the value: cycle or toggle it"},
			{"a", "add a repository to the host, or a host"}, {"d", "remove the repository, or the host"},
			{"w  N", "on a repository: what to watch, what notifies you"},
		})
	}
	section("everywhere", [][2]string{
		{"gt  gT", "next and previous screen"},
		{"tab  shift+tab", "next and previous box"},
		{"ctrl+h j k l", "the box to the left, below, above, to the right"},
		{"1  2  3", "inbox, review, settings (outside a review)"},
		{"?", "show or hide these keys"},
		{"q", "close this, go back, or quit"},
		{"ctrl+c", "quit"},
	})
	if a.screen == screenReview && a.review != nil {
		switch a.review.view {
		case viewOverview:
			section("review overview", [][2]string{
				{"j k  gg G", "move"}, {"⏎  1-9", "open a path, or a step of its tree"}, {"za", "unfold a path or a group"},
				{"r", "resume where you stopped"}, {"mr", "mark the path reviewed, or not"}, {"ctrl+p", "find a changed function"},
				{"T", "review threads"}, {"S", "send the review"}, {"C", "commits"}, {"gm", "map of the paths"},
				{"gc", "the resume card"}, {"gs", "only what changed since your last review, or everything"},
				{"A", "open the AI review triage workbench"}, {"a", "run an AI review in the background"}, {"i", "ask the AI a question"},
			})
		case viewResume:
			section("resume card", [][2]string{
				{"r", "review what changed since your last review"}, {"R", "review from the start"},
				{"h l  [ ]", "graph, public api, dependencies"}, {"j k", "scroll the view"}, {"za", "in the graph, fold or unfold the path"},
				{"N", "write the note: why you're here"}, {"o  Y", "open the pull request on GitHub, copy its link"},
				{"A", "open the AI review triage workbench"}, {"a", "run an AI review (overview and findings) in the background"}, {"i", "ask the AI a question"},
				{"q", "to the overview"},
			})
		case viewAI:
			section("ai review triage", [][2]string{
				{"j k  gg G", "pick a finding (preview follows)"}, {"ctrl+d ctrl+u", "scroll the diff preview"},
				{"y  n", "make the finding your draft comment, or dismiss it"}, {"u", "undo the last keep or dismiss"},
				{"⏎", "open the finding in the full path diff"}, {"f", "filter: open, all, blocking, question, nit"},
				{"i", "ask the AI about the selected finding"}, {"a", "run or re-run the AI review"},
				{"-  esc", "back"},
			})
		case viewPath:
			section("inside a path", [][2]string{
				{"j k  gg G", "move, with a count: 5j"}, {"ctrl+d ctrl+u", "half a page"}, {"{ }", "previous and next change"},
				{"]s [s", "next and previous step"}, {"]c [c", "next and previous change, across steps"},
				{"]h [h", "next and previous hunk"}, {"]t [t", "next and previous thread or comment"},
				{"]]  2]]", "enter the function the line's first, second call goes into; on a line without one, down to the next call"}, {"[[", "back to the call"},
				{"K", "the step's whole function"}, {"gd", "peek the definition of a call on the line"},
				{"e", "open the file in your editor at this line"}, {"t", "unified or side by side"}, {"o", "fold away the code outside the step, or show it"},
				{"< >  =", "narrow or widen the sidebar, or fit it to the window"},
				{"]] G", "the functions ]] and ]s enter, at the line's end; settings turns them off"},
				{"V", "select lines"}, {"/  n N", "search"}, {"mh", "mark the hunk seen, or not"}, {"mr", "mark the path reviewed"},
				{"cc cb cq cn", "comment: your default kind, blocking, question, nit"}, {"ce cd", "edit or delete your comment"},
				{"⏎", "open the thread on the line"}, {"r  x", "reply to the thread, resolve it"},
				{"i", "ask the AI about the current line or selection"}, {"A  a", "open AI triage, run an AI review"},
				{"-", "back to the overview"},
			})
		case viewSend:
			section("send", [][2]string{
				{"v", "verdict"}, {"b", "overall comment"}, {"space", "include a comment or not"}, {"d", "delete"},
				{"⏎", "go to the comment"}, {"y", "copy as markdown"}, {"S", "send to GitHub"},
			})
		case viewThreads:
			section("review threads", [][2]string{
				{"j k  gg G", "move"}, {"ctrl+d ctrl+u", "scroll the conversation"},
				{"⏎", "open the thread at its line; an outdated one at its file"},
				{"r", "reply: ctrl+s keeps it for the review, ctrl+y posts it now, tab resolves it too"},
				{"x  u", "resolve or reopen the thread, undo that"}, {"f", "all, open or resolved threads"},
				{"o", "open the pull request on GitHub"}, {"-", "back to the overview"},
			})
		case viewCommits, viewMap, viewUnset:
		}
	}
	for _, draw := range sections {
		draw()
	}
	return lines
}

func short(commit string) string {
	if len(commit) <= shortCommit {
		return commit
	}
	return commit[:shortCommit]
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
