package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
)

// shortCommit is how many characters of a commit id the app shows, as git
// does by default.
const shortCommit = 7

type styles struct {
	brand, tab, activeTab, bar, notice lipgloss.Style
	body, title, muted, danger, key    lipgloss.Style
}

func newStyles(t Theme) styles {
	p := t.palette
	body := lipgloss.NewStyle().Background(p.Bg).Foreground(p.Text)
	bar := lipgloss.NewStyle().Background(p.Panel).Foreground(p.Muted)
	return styles{
		brand:     lipgloss.NewStyle().Background(p.Accent).Foreground(p.OnAccent).Bold(true),
		tab:       bar,
		activeTab: lipgloss.NewStyle().Background(p.AccentSoft).Foreground(p.Accent).Bold(true),
		bar:       bar,
		notice:    bar.Foreground(p.Warn),
		body:      body,
		title:     body.Bold(true),
		muted:     body.Foreground(p.Muted),
		danger:    body.Foreground(p.Danger),
		key:       bar.Foreground(p.Accent),
	}
}

func (a *App) View() string {
	height := max(a.height-2, 0)
	lines := a.screenLines()
	if a.help {
		lines = a.helpLines()
	}
	var b strings.Builder
	b.WriteString(a.tabBar())
	for i := range height {
		b.WriteString("\n")
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		b.WriteString(a.fill(line, a.styles.body))
	}
	b.WriteString("\n")
	b.WriteString(a.statusLine())
	return b.String()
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
		parts = append(parts, style.Render(" "+sc.name()+" "))
	}
	left := strings.Join(parts, "")
	if a.notice == "" {
		return a.fill(left, s.bar)
	}
	right := s.notice.Render(" " + a.notice + " ")
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return a.fill(left, s.bar)
	}
	return left + s.bar.Render(strings.Repeat(" ", gap)) + right
}

func (a *App) statusLine() string {
	s := a.styles
	left := s.bar.Render(" " + a.context())
	var keys []string
	for _, k := range [][2]string{{"tab", "next screen"}, {"?", "keys"}, {"q", "quit"}} {
		keys = append(keys, s.key.Render(k[0])+s.bar.Render(" "+k[1]))
	}
	right := strings.Join(keys, s.bar.Render("  ")) + s.bar.Render(" ")
	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return a.fill(left, s.bar)
	}
	return left + s.bar.Render(strings.Repeat(" ", gap)) + right
}

func (a *App) context() string {
	switch a.screen {
	case screenReview:
		if r := a.opts.Review; r != nil {
			return r.Base + ".." + r.Head
		}
		return "review"
	case screenSettings:
		return "settings · theme " + a.opts.Theme.name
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

func (a *App) screenLines() []string {
	switch a.screen {
	case screenReview:
		return a.reviewLines()
	case screenSettings:
		return []string{
			"",
			a.styles.title.Render("  Settings"),
			"",
			a.styles.body.Render("  theme  " + a.opts.Theme.name),
			"",
			a.styles.muted.Render("  Hosts, repositories and the rest of the settings come with trail watch's config."),
		}
	case screenInbox, screenUnset:
	}
	return []string{
		"",
		a.styles.title.Render("  Inbox"),
		"",
		a.styles.muted.Render("  The pull requests waiting on you will show here once trail watch runs."),
		a.styles.muted.Render("  To review two revisions now: trail main..feature"),
	}
}

func (a *App) reviewLines() []string {
	s := a.styles
	r := a.review
	if a.opts.Review == nil {
		return []string{"", s.muted.Render("  No review open. Start one with trail main..feature")}
	}
	title := s.title.Render("  " + a.opts.Review.Base + ".." + a.opts.Review.Head)
	if r.opened == nil {
		if r.err != nil {
			return []string{"", title, "", s.danger.Render("  " + errorText(r.err))}
		}
		return []string{"", title, "", s.muted.Render("  opening")}
	}
	o := r.opened
	changed := 0
	for _, n := range o.Nodes {
		if n.Status != protocol.NodeContext {
			changed++
		}
	}
	return []string{
		"",
		title,
		s.muted.Render(fmt.Sprintf("  merge base %s · head %s", short(o.Commits.MergeBase), short(o.Commits.Head))),
		"",
		s.body.Render(fmt.Sprintf("  %s · %s · %s",
			count(len(o.Files), "file"), count(len(o.Hunks), "hunk"), count(changed, "changed declaration"))),
		a.pathsLine(),
	}
}

func (a *App) pathsLine() string {
	s := a.styles
	r := a.review
	switch {
	case r.failed != nil:
		return s.danger.Render("  no paths: " + r.failed.Error.Message)
	case r.paths != nil && r.paths.Final:
		return s.body.Render("  " + count(len(r.paths.Paths), "path") + " through the change")
	case r.progress != nil && r.progress.Phase == protocol.PhaseWalking:
		return s.muted.Render(fmt.Sprintf("  finding paths: %s, %d of %d functions",
			r.progress.Language, r.progress.Done, r.progress.Total))
	case r.progress != nil:
		return s.muted.Render("  finding paths: starting the " + r.progress.Language + " language server")
	}
	return s.muted.Render("  finding paths")
}

func (a *App) helpLines() []string {
	s := a.styles
	lines := []string{"", s.title.Render("  Keys")}
	for _, k := range [][2]string{
		{"tab  shift+tab", "next and previous screen"},
		{"1  2  3", "inbox, review, settings"},
		{"?", "show or hide these keys"},
		{"q", "close this, or quit"},
		{"ctrl+c", "quit"},
	} {
		lines = append(lines, s.body.Render(fmt.Sprintf("  %-16s", k[0]))+s.muted.Render(k[1]))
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
