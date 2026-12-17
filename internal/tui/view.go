package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/tui/markdown"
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

	md      markdown.Styles
	mdCache map[mdKey][]string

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

		md: markdown.Styles{
			Body:      body,
			Heading:   body.Bold(true),
			Muted:     body.Foreground(p.Muted),
			Faint:     body.Foreground(p.Faint),
			Code:      body.Background(p.Panel).Foreground(p.Accent),
			CodeBlock: body.Background(p.Panel),
			Link:      body.Foreground(p.Info).Underline(true),
			Rule:      body.Foreground(p.Border),
		},
		mdCache: map[mdKey][]string{},
	}
}

type mdKey struct {
	src string
	w   int
}

// mdCacheMax bounds the rendered markdown kept between frames; past it the
// cache starts over.
const mdCacheMax = 256

// markdown lays out GitHub-flavoured markdown as rows, wrapped as wrapIn
// wraps plain text. View runs
// every frame, so the rows are kept until the theme changes.
func (s styles) markdown(src string, w int) []string {
	k := mdKey{src, w}
	if rows, ok := s.mdCache[k]; ok {
		return rows
	}
	rows := markdown.Render(src, max(w-1, 10), s.md)
	if len(s.mdCache) >= mdCacheMax {
		clear(s.mdCache)
	}
	s.mdCache[k] = rows
	return rows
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
		a.review.opened != nil && a.review.view == viewWorkbench && a.review.wb.diffExact && a.review.popup == nil && a.width >= 8
	var b strings.Builder
	b.WriteString(a.header())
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

// header names the screens, the active one marked, and where the reviewer
// is inside it, with a notice or the AI's progress at the right.
func (a *App) header() string {
	s := a.styles
	parts := []string{s.brand.Render(" trail ")}
	for i, sc := range screens {
		style := s.tab
		if sc == a.screen {
			style = s.activeTab
		}
		name := sc.name()
		if a.width < narrowBelow {
			name = fmt.Sprintf("%d", i+1)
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
	right := ""
	if badge != "" {
		right = badgeStyle.Render(" " + clip(badge, max(a.width-lipgloss.Width(left)-4, 10)) + " ")
	}
	if crumbs := a.crumbs(); len(crumbs) > 0 {
		room := a.width - lipgloss.Width(left) - lipgloss.Width(right) - 4
		if room -= 3; room > 8 {
			left += s.bar.Render(" │ " + clipLeft(strings.Join(crumbs, " › "), room) + " ")
		}
	}
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if right == "" || gap < 1 {
		return a.fill(left, s.bar)
	}
	return left + s.bar.Render(strings.Repeat(" ", gap)) + right
}

// statusLine names the focused box and its keys, and how to move the focus
// and find the rest of the keys.
func (a *App) statusLine() string {
	s := a.styles
	p := a.focusedPane()
	left := s.bar.Foreground(s.p.Accent).Bold(true).Render(" " + p.name)
	for _, k := range p.keys {
		left += s.key.Render("  "+k[0]) + s.bar.Render(" "+k[1])
	}
	if pending := a.keys.pending(); pending != "" {
		left += s.bar.Render("  " + pending)
	}
	var right string
	for _, k := range globalKeys.edge() {
		right += s.key.Render(k[0]) + s.bar.Render(" "+k[1]+"  ")
	}
	right = strings.TrimSuffix(right, s.bar.Render("  ")) + s.bar.Render(" ")
	if room := a.width - lipgloss.Width(right) - 2; lipgloss.Width(left) > room {
		left = ansi.Truncate(left, max(room, 0), "…")
	}
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return a.fill(left, s.bar)
	}
	return left + s.bar.Render(strings.Repeat(" ", gap)) + right
}

// focusedPane is the box with the focus; a screen of one box names itself.
func (a *App) focusedPane() pane {
	if a.help {
		return pane{name: "keys", keys: [][2]string{{"esc", "close"}}}
	}
	if name, panes := a.layout(); len(panes) > 0 {
		p, _ := a.focusOf(name, panes)
		return p
	}
	if r := a.review; a.screen == screenReview && r != nil && r.opened != nil {
		switch r.view {
		case viewThreads:
			return pane{name: "threads", keys: [][2]string{{"r", "reply"}, {"x", "resolve"}, {"u", "undo"}, {"f", "filter"}}}
		case viewSend:
			return pane{name: "send", keys: [][2]string{{"v", "verdict"}, {"b", "comment"}, {"S", "send"}}}
		case viewCommits:
			return pane{name: "commits", keys: [][2]string{{"⏎", "review"}, {"V", "range"}, {"a", "all"}}}
		case viewWorkbench, viewUnset:
		}
	}
	return pane{name: a.screen.name()}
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
			{"w  D  N", "on a repository: what to watch, whether drafts are listed, what notifies you"},
		})
	}
	section("everywhere", globalKeys.help())
	if a.screen == screenReview && a.review != nil {
		switch a.review.view {
		case viewWorkbench:
			section("review rail", [][2]string{
				{"j k  gg G", "move in the rail (right pane previews)"}, {"⏎  l  1-9", "enter the diff, or jump to path 1-9"},
				{"za", "fold or unfold a path's call tree or file group"}, {"gs", "only what changed since your last review, or everything"},
				{"r  R", "reply on a thread or resume review; R reviews all from the start"},
				{"x  u", "resolve a thread in needs you; undo resolve or finding triage"},
				{"y  n", "make an AI finding your draft comment, or dismiss it"},
				{"a  A  i", "run an AI review, jump to open findings, ask the AI a question"},
				{"N  o  Y", "write why-you're-here note, open failing check or PR on GitHub, copy link"},
				{"mr  ctrl+p", "mark path reviewed, find a changed function"},
				{"T  C  S", "all review threads, commits range picker, send the review"},
			})
			section("inside the diff", [][2]string{
				{"j k  gg G", "move, with a count: 5j"}, {"ctrl+d ctrl+u", "half a page"}, {"{ }", "previous and next change"},
				{"]s [s", "next and previous step"}, {"]c [c", "next and previous change, across steps"},
				{"]h [h", "next and previous hunk"}, {"]t [t", "next and previous thread or comment"},
				{"]]  2]]", "enter the function the line's first, second call goes into; [[ back"},
				{"K  gd  e", "step's whole function, peek definition, open in $EDITOR"},
				{"t  o", "unified or side by side; fold away code outside the step"},
				{"\\  < >  =", "hide or show the rail; narrow, widen or fit the sidebar"},
				{"V  / n N", "select lines; search"}, {"mh  mr", "mark hunk seen, mark path reviewed"},
				{"cc cb cq cn", "comment: default kind, blocking, question, nit"}, {"ce cd", "edit or delete your comment"},
				{"⏎  r  x", "open thread on line, reply, resolve"}, {"esc", "cancel the selection, leave this line, then the diff"}, {"-  q", "focus the review rail"},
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
				{"o", "open the pull request on GitHub"},
			})
		case viewCommits, viewUnset:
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
