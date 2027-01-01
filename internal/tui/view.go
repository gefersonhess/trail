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
	cursor       ansiStyle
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
		cursor:       bake(base.Reverse(true)),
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
	// page is true when a web page draws the app (ADR 0043).
	page                              bool
	theme                             Theme
	p                                 palette
	brand, tab, activeTab, bar        lipgloss.Style
	notice, key                       lipgloss.Style
	body, title, muted, faint, danger lipgloss.Style
	warn, ok, accentBold, border      lipgloss.Style
	cursor, selected, activeRow       lipgloss.Style
	ai, aiMuted                       lipgloss.Style

	md      markdown.Styles
	mdCache map[mdKey][]string
	// diagrams draws the mermaid blocks of rendered markdown.
	diagrams *diagrams

	bodyAnsi   ansiStyle
	chipAnsi   ansiStyle
	lineBody   linePalette
	lineCursor linePalette
	lineSel    linePalette
	lineAddBg  linePalette
	lineDelBg  linePalette
}

func newStyles(t Theme, d *diagrams) styles {
	p := t.palette
	body := lipgloss.NewStyle().Background(p.Bg).Foreground(p.Text)
	bar := lipgloss.NewStyle().Background(p.Panel).Foreground(p.Muted)
	cursor := lipgloss.NewStyle().Background(p.Panel).Foreground(p.Text)
	selected := lipgloss.NewStyle().Background(p.AccentSoft).Foreground(p.Text)
	return styles{
		page:       t.name == pageThemeName,
		theme:      t,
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

		md:      mdStylesOn(body, p, false),
		mdCache: map[mdKey][]string{},

		diagrams: d,
	}
}

// mdStylesOn are the markdown styles on base's background. A removed
// block's are faded red, so it reads as the old version.
func mdStylesOn(base lipgloss.Style, p palette, removed bool) markdown.Styles {
	text, heading := base, base.Bold(true)
	if removed {
		text, heading = base.Foreground(p.DimDel), base.Foreground(p.DimDel).Bold(true)
	}
	return markdown.Styles{
		Body:      text,
		Heading:   heading,
		Muted:     base.Foreground(p.Muted),
		Faint:     base.Foreground(p.Faint),
		Code:      base.Background(p.Panel).Foreground(p.Accent),
		CodeBlock: base.Background(p.Panel),
		Link:      base.Foreground(p.Info).Underline(true),
		Rule:      base.Foreground(p.Border),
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
// wraps plain text, at proseMax at most. A diagram drawn as an image takes
// all of w. View runs every frame, so the rows are kept until the theme
// changes or a diagram arrives.
func (s styles) markdown(src string, w int) []string {
	k := mdKey{src, w}
	if rows, ok := s.mdCache[k]; ok {
		return rows
	}
	prose := max(min(w, proseMax)-1, 10)
	rows := markdown.Render(src, prose, s.md, markdown.Options{Diagram: func(src string, avail int) ([]string, string) {
		return s.diagrams.rows(s, s.body, src, avail+max(w-1-prose, 0))
	}})
	if len(s.mdCache) >= mdCacheMax {
		clear(s.mdCache)
	}
	s.mdCache[k] = rows
	return rows
}

func (a *App) View() string {
	height := max(a.height-2, 0)
	a.pointer.marks = a.pointer.marks[:0]
	lines := a.scan(a.screenLines(height))
	if a.screen == screenReview && a.review != nil && a.review.popup != nil {
		lines = a.scan(a.styles.overlay(lines, a.review.popupView(a, a.width, height), height))
	}
	if a.screen == screenInbox && a.inboxSearch != nil {
		r := &review{popup: a.inboxSearch}
		lines = a.styles.overlay(lines, r.popupView(a, a.width, height), height)
	}
	if a.help != nil {
		lines = a.helpOverlay(lines, height)
	}
	if a.messages != nil {
		lines = a.scan(a.messagesOverlay(lines, height))
	}
	lines = a.corner(lines, height)
	if a.editor != nil && !a.editor.hidden {
		lines = a.overEditor(lines, height)
	}
	filled := a.help == nil && a.messages == nil && a.screen == screenReview && a.review != nil &&
		a.review.Opened != nil && a.review.wb.diffExact && a.review.popup == nil && a.width >= 8
	var b strings.Builder
	header, _ := a.pointer.unmark(a.header())
	b.WriteString(header)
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
func (s styles) overlay(lines []string, box string, height int) []string {
	boxLines := strings.Split(box, "\n")
	out := make([]string, height)
	copy(out, lines)
	top := max(0, height-len(boxLines)-1)
	for i, l := range boxLines {
		if top+i < height {
			out[top+i] = s.bodyAnsi.render("    ") + l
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
// is inside it, with the AI's progress at the right.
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
		a.mark(target{pane: onScreenTab, row: i}, parts[len(parts)-1:])
	}
	end := []string{""}
	a.mark(target{row: -1}, end)
	left := strings.Join(append(parts, end...), "")
	badge := ""
	if a.screen == screenReview && a.review != nil {
		badge = a.review.aiStatus(a)
	}
	right := ""
	if badge != "" {
		right = s.muted.Render(" " + clip(badge, max(a.width-lipgloss.Width(left)-4, 10)) + " ")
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
	if a.editor != nil && !a.editor.hidden {
		return a.editorStatus()
	}
	p := a.focusedPane()
	if t := a.textBox(); t != nil {
		p = pane{name: strings.TrimSpace(t.Mode().String() + "  " + t.Pending()), keys: t.modeKeys()}
	}
	left := s.bar.Foreground(s.p.Accent).Bold(true).Render(" " + p.name)
	for _, k := range p.keys {
		left += s.key.Render("  "+k[0]) + s.bar.Render(" "+k[1])
	}
	if pending := a.keys.pending(); pending != "" {
		left += s.bar.Render("  " + pending)
	}
	var right string
	if a.editor != nil {
		right = s.key.Render(a.editor.name()+" · "+hideKey) + s.bar.Render("  ")
	}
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
	if a.messages != nil {
		return pane{name: "messages", keys: messagesMap.edge()}
	}
	if a.help != nil {
		return pane{name: "keys", keys: helpKeys}
	}
	if r := a.review; a.screen == screenReview && r != nil && r.target.Discussion != nil {
		return r.discussionPane()
	}
	if name, panes := a.layout(); len(panes) > 0 {
		p, _ := a.focusOf(name, panes)
		return p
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
		if a.review == nil && a.opts.Folder != "" {
			return a.emptyBox("review", toneStructure, a.width, height, boxPlain, nil, "Reading this session's folder.")
		}
		if a.review == nil {
			return a.emptyBox("review", toneStructure, a.width, height, boxPlain, nil, a.noReview())
		}
		if a.review.target.Discussion != nil {
			return a.review.discussionLines(a, height)
		}
		return a.review.workbenchLines(a, height)
	case screenSettings:
		return a.settingsLines(height)
	case screenInbox, screenUnset:
	}
	if a.opts.Store == nil {
		return a.emptyBox("inbox", toneContext, a.width, height, boxPlain, nil,
			"The pull requests waiting on you will show here once trail watch runs.",
			"To review two revisions now: trail main..feature")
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
	case r.Paths != nil && r.Paths.Final:
		return count(len(r.Paths.Paths), "path") + " through the change"
	case r.progress != nil && r.progress.Phase == protocol.PhaseWalking:
		return fmt.Sprintf("finding paths: %s, %d of %d functions", r.progress.Language, r.progress.Done, r.progress.Total)
	case r.progress != nil:
		return "finding paths: starting the " + r.progress.Language + " language server"
	}
	return "finding paths"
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

func (a *App) noReview() string {
	switch {
	case a.opts.Folder != "":
		return "No review open. Pick a pull request in the inbox, or press gw for this session's folder"
	case a.opts.Shared:
		return "No review open. Pick a pull request in the inbox"
	}
	return "No review open. Start one with trail main..feature"
}
