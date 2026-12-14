package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/store"
)

// refreshEvery is how often the app checks the store for trail watch's
// writes: a cheap read of one row.
const refreshEvery = time.Second

const sidebarWidth = 28

type inbox struct {
	pulls   []store.Pull
	polls   []store.Poll
	version int64
	loaded  bool
	section int
	cursor  int
	filter  string
	err     error
}

type (
	tickMsg      struct{}
	versionMsg   int64
	inboxDataMsg struct {
		pulls []store.Pull
		polls []store.Poll
		err   error
	}
)

var sectionNames = map[store.Section]string{
	store.SectionWaiting:   "waiting on you",
	store.SectionRequested: "review requested",
	store.SectionYours:     "your pull requests",
	store.SectionWatching:  "watching",
	store.SectionDone:      "done",
}

func (a *App) tick() tea.Cmd {
	if a.opts.Store == nil {
		return nil
	}
	done := a.client.done
	return func() tea.Msg {
		timer := time.NewTimer(refreshEvery)
		defer timer.Stop()
		select {
		case <-timer.C:
			return tickMsg{}
		case <-done:
			return nil
		}
	}
}

func (a *App) checkVersion() tea.Cmd {
	return a.do(func(ctx context.Context) tea.Msg {
		v, err := a.opts.Store.Version(ctx)
		if err != nil {
			return inboxDataMsg{err: err}
		}
		return versionMsg(v)
	})
}

func (a *App) loadInbox() tea.Cmd {
	if a.opts.Store == nil {
		return nil
	}
	return a.do(func(ctx context.Context) tea.Msg {
		pulls, err := a.opts.Store.Pulls(ctx)
		if err != nil {
			return inboxDataMsg{err: err}
		}
		polls, err := a.opts.Store.Polls(ctx)
		return inboxDataMsg{pulls: pulls, polls: polls, err: err}
	})
}

func (a *App) updateInbox(msg tea.Msg) (tea.Cmd, bool) {
	in := &a.inbox
	switch msg := msg.(type) {
	case tickMsg:
		return tea.Batch(a.checkVersion(), a.tick()), true
	case versionMsg:
		if int64(msg) != in.version || !in.loaded {
			in.version = int64(msg)
			return a.loadInbox(), true
		}
		return nil, true
	case inboxDataMsg:
		if msg.err != nil {
			in.err = msg.err
			return nil, true
		}
		in.pulls, in.polls, in.loaded, in.err = msg.pulls, msg.polls, true, nil
		in.cursor = max(0, min(in.cursor, len(a.sectionPulls())-1))
		return nil, true
	}
	return nil, false
}

// sectionOf is where a pull request shows: done ones under done.
func sectionOf(p store.Pull) store.Section {
	if p.Done {
		return store.SectionDone
	}
	return p.Section
}

func (a *App) sectionPulls() []store.Pull {
	in := &a.inbox
	want := store.Sections[in.section]
	var out []store.Pull
	for _, p := range in.pulls {
		if sectionOf(p) != want {
			continue
		}
		if in.filter != "" && !fuzzy(strings.ToLower(fmt.Sprintf("%s %s #%d %s", p.Title, p.Repo, p.Number, p.Author)), strings.ToLower(in.filter)) {
			continue
		}
		out = append(out, p)
	}
	return out
}

var inboxKeys = []string{"j", "k", "down", "up", "gg", "G", "h", "l", "left", "right", "[", "]", "enter", "d", "m", "/", "esc", "o", "s"}

func (a *App) inboxKey(k string) (tea.Cmd, bool) {
	in := &a.inbox
	cmd, _, done := a.keys.feed(k, inboxKeys, false)
	if !done {
		return nil, true
	}
	pulls := a.sectionPulls()
	switch cmd {
	case "j", "down":
		in.cursor = min(in.cursor+1, max(len(pulls)-1, 0))
	case "k", "up":
		in.cursor = max(in.cursor-1, 0)
	case "gg":
		in.cursor = 0
	case "G":
		in.cursor = max(len(pulls)-1, 0)
	case "l", "right", "]":
		in.section = (in.section + 1) % len(store.Sections)
		in.cursor = 0
	case "h", "left", "[":
		in.section = (in.section + len(store.Sections) - 1) % len(store.Sections)
		in.cursor = 0
	case "/":
		in := textinput.New()
		in.Prompt = "/"
		in.SetValue(a.inbox.filter)
		in.Focus()
		a.inboxSearch = &popup{kind: popupSearch, title: "filter the inbox", input: in}
	case "esc":
		in.filter = ""
	case "enter":
		if in.cursor < len(pulls) {
			return a.openPull(pulls[in.cursor]), true
		}
	case "s":
		if in.cursor < len(pulls) {
			return a.sizePull(pulls[in.cursor]), true
		}
	case "o":
		if in.cursor < len(pulls) {
			return openURL(a, pulls[in.cursor].URL), true
		}
	case "d":
		if in.cursor < len(pulls) {
			p := pulls[in.cursor]
			return a.do(func(ctx context.Context) tea.Msg {
				if err := a.opts.Store.MarkDone(ctx, p.Host, p.Repo, p.Number, !p.Done); err != nil {
					return failedMsg{err: err}
				}
				return tickMsg{}
			}), true
		}
	case "m":
		if in.cursor < len(pulls) {
			p := pulls[in.cursor]
			return a.do(func(ctx context.Context) tea.Msg {
				if err := a.opts.Store.Mute(ctx, p.Host, p.Repo, p.Number, !p.Muted); err != nil {
					return failedMsg{err: err}
				}
				return noticeMsg(map[bool]string{true: "muted", false: "unmuted"}[!p.Muted])
			}), true
		}
	default:
		return nil, false
	}
	return nil, true
}

// openPull opens a pull request's review in trail watch's clone of its
// repository, and records its head as seen.
func (a *App) openPull(p store.Pull) tea.Cmd {
	if a.opts.ClonePath == nil {
		return nil
	}
	dir := a.opts.ClonePath(p.Host, p.Repo)
	if _, err := os.Stat(dir); err != nil {
		a.notice = "no clone of " + p.Repo + " yet: trail watch makes it on its next poll"
		return nil
	}
	target := Review{
		Repo: dir, Base: p.BaseRef, Head: fmt.Sprintf("refs/pull/%d/head", p.Number),
		Pull: &PullRef{Host: p.Host, Repo: p.Repo, Number: p.Number},
	}
	return tea.Batch(a.startReview(target), a.do(func(ctx context.Context) tea.Msg {
		if err := a.opts.Store.MarkSeen(ctx, p.Host, p.Repo, p.Number, p.HeadSHA); err != nil {
			return failedMsg{err: err}
		}
		return nil
	}))
}

// startReview opens a review in place of the current one.
func (a *App) startReview(target Review) tea.Cmd {
	var closing tea.Cmd
	if old := a.review; old != nil && old.opened != nil {
		id := old.opened.Review
		closing = a.do(func(ctx context.Context) tea.Msg {
			if err := a.request(ctx, "review/close", map[string]any{"review": id}, nil); err != nil {
				a.logErr("review.close", err)
			}
			return nil
		})
	}
	a.review = newReview(target)
	a.screen = screenReview
	return tea.Batch(closing, a.openReview())
}

func (a *App) inboxLines(height int) []string {
	s := a.styles
	in := &a.inbox
	if a.opts.Store == nil {
		return []string{"", s.muted.Render("  The inbox needs the store.")}
	}
	var side []string
	counts := map[store.Section]int{}
	hosts := map[string]int{}
	for _, p := range in.pulls {
		counts[sectionOf(p)]++
		if !p.Done {
			hosts[p.Host]++
		}
	}
	side = append(side, "")
	for i, sec := range store.Sections {
		name := sectionNames[sec]
		n := fmt.Sprint(counts[sec])
		text := fmt.Sprintf(" %s%-*s%s", map[bool]string{true: "▸ ", false: "  "}[i == in.section], sidebarWidth-5-len(n), name, n)
		if i == in.section {
			side = append(side, s.activeRow.Render(text))
		} else {
			side = append(side, s.body.Render(text))
		}
	}
	side = append(side, "", s.accentBold.Render(" hosts"))
	names := make([]string, 0, len(hosts))
	for h := range hosts {
		names = append(names, h)
	}
	slices.Sort(names)
	for _, h := range names {
		n := fmt.Sprint(hosts[h])
		side = append(side, s.body.Render(fmt.Sprintf("   %-*s%s", sidebarWidth-5-len(n), clip(h, sidebarWidth-8), n)))
	}
	for _, p := range in.polls {
		if p.Error != "" {
			side = append(side, s.danger.Render(clip(" "+p.Host+": "+p.Error, sidebarWidth)))
		}
	}

	mainW := a.width - sidebarWidth - 1
	var main []string
	sec := store.Sections[in.section]
	title := sectionNames[sec]
	hint := map[store.Section]string{
		store.SectionWaiting:   "leaves when your threads are resolved and you've seen the last push",
		store.SectionRequested: "asking for your review",
		store.SectionYours:     "what your own pull requests need",
		store.SectionWatching:  "the rest of the repositories you watch",
		store.SectionDone:      "back here when they change again",
	}[sec]
	main = append(main, "", s.title.Render(" "+title)+s.muted.Render(" · "+hint))
	if in.filter != "" {
		main = append(main, s.muted.Render(" filtered: "+in.filter+" (esc clears)"))
	}
	main = append(main, "")
	pulls := a.sectionPulls()
	switch {
	case in.err != nil:
		main = append(main, s.danger.Render(" "+errorText(in.err)))
	case !in.loaded:
		main = append(main, s.muted.Render(" reading the store"))
	case len(in.pulls) == 0:
		main = append(main, s.muted.Render(" Nothing yet. Add hosts and repositories to the config, then run trail watch:"),
			s.muted.Render("   trail watch install    or    trail watch poll"))
	case len(pulls) == 0:
		main = append(main, s.muted.Render(" nothing here"))
	}
	header := len(main)
	for i, p := range pulls {
		main = append(main, a.pullLines(p, i == in.cursor, mainW)...)
	}
	main = scrollTo(main, header+in.cursor*3, height)
	return strings.Split(joinColumns(a, side, main, sidebarWidth, mainW, height), "\n")
}

func (a *App) pullLines(p store.Pull, current bool, w int) []string {
	s := a.styles
	style := s.body
	if current {
		style = s.cursor
	}
	mark, markStyle := "●", style.Foreground(s.p.Muted)
	switch {
	case p.Section == store.SectionWaiting && strings.Contains(p.Badge, "repl"):
		mark, markStyle = "↩", style.Foreground(s.p.Warn)
	case p.Section == store.SectionWaiting:
		mark, markStyle = "↑", style.Foreground(s.p.Accent)
	case p.Section == store.SectionYours && p.Badge != "":
		mark, markStyle = "!", style.Foreground(s.p.Danger)
	}
	if p.Muted {
		mark = "◌"
	}
	badge := fmt.Sprintf(" %s %-9s ", mark, clip(p.Badge, 9))
	where := fmt.Sprintf(" %s #%d · %s", p.Repo, p.Number, p.Host)
	age := ago(p.UpdatedAt)
	first := markStyle.Render(badge) + style.Bold(true).Render(clip(p.Title, w/2)) + style.Foreground(s.p.Muted).Render(clip(where, w/2))
	pad := w - lipglossWidth(first) - len(age) - 1
	if pad > 0 {
		first += style.Render(strings.Repeat(" ", pad))
	}
	first += style.Foreground(s.p.Muted).Render(age + " ")
	reason := p.Reason
	if p.Checks == "failure" && p.Section != store.SectionYours {
		reason += " · checks failing"
	}
	if size := a.sizeText(p); size != "" {
		reason += " · " + size
	}
	second := style.Render(strings.Repeat(" ", 13)) + style.Foreground(s.p.Muted).Render(clip(reason, w-14))
	if pad := w - lipglossWidth(second); pad > 0 {
		second += style.Render(strings.Repeat(" ", pad))
	}
	return []string{first, second, ""}
}

func (a *App) inboxSearchKey(msg tea.KeyMsg) tea.Cmd {
	p := a.inboxSearch
	switch msg.String() {
	case "esc":
		a.inboxSearch = nil
		return nil
	case "enter":
		a.inbox.filter = p.input.Value()
		a.inbox.cursor = 0
		a.inboxSearch = nil
		return nil
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	return cmd
}

// joinColumns lays a sidebar and a main column side by side.
func joinColumns(a *App, side, main []string, sideW, mainW, height int) string {
	s := a.styles
	sep := s.border.Render(strings.Repeat("│\n", max(height-1, 0)) + "│")
	return lipgloss.JoinHorizontal(lipgloss.Top, column(side, sideW, height, s.body), sep, column(main, mainW, height, s.body))
}

func lipglossWidth(s string) int {
	return lipgloss.Width(s)
}

// openURL opens a page in the browser.
func openURL(a *App, url string) tea.Cmd {
	return a.do(func(ctx context.Context) tea.Msg {
		if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
			return noticeMsg("not a web page: " + url)
		}
		name := "xdg-open"
		if runtime.GOOS == "darwin" {
			name = "open"
		}
		//nolint:gosec // G204: the program is xdg-open or open, with one argument checked above to be a web address; no shell runs.
		if err := exec.CommandContext(ctx, name, url).Run(); err != nil {
			return noticeMsg("opening " + url + ": " + err.Error())
		}
		return nil
	})
}

func ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
