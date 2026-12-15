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

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/store"
)

// refreshEvery is how often the app checks the store for trail watch's
// writes: a cheap read of one row.
const refreshEvery = time.Second

type inbox struct {
	pulls   []store.Pull
	polls   []store.Poll
	version int64
	loaded  bool
	section int
	cursor  int
	filter  string
	// repo limits the inbox to a host, an owner or one repository; the
	// zero value is all.
	repo repoChoice
	// folded are the owners whose repositories the repositories box hides,
	// by host and owner.
	folded map[[2]string]bool
	err    error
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
		if sectionOf(p) != want || !a.inRepo(p) {
			continue
		}
		if in.filter != "" && !fuzzy(strings.ToLower(fmt.Sprintf("%s %s #%d %s", p.Title, p.Repo, p.Number, p.Author)), strings.ToLower(in.filter)) {
			continue
		}
		out = append(out, p)
	}
	return out
}

var inboxKeys = []string{"j", "k", "down", "up", "gg", "G", "h", "l", "left", "right", "[", "]", "J", "K", "enter", "d", "m", "/", "esc", "o", "s", "za"}

func (a *App) inboxKey(k string) (tea.Cmd, bool) {
	in := &a.inbox
	cmd, _, done := a.keys.feed(k, inboxKeys, false)
	if !done {
		return nil, true
	}
	pulls := a.sectionPulls()
	focus, _ := a.focusOf("inbox", inboxPanes)
	switch {
	case focus.name == "inbox" && (cmd == "j" || cmd == "down"):
		cmd = "l"
	case focus.name == "inbox" && (cmd == "k" || cmd == "up"):
		cmd = "h"
	case focus.name == "inbox" && cmd == "enter":
		a.setFocus("inbox", inboxPanes, "pull requests")
		return nil, true
	case focus.name == "repositories" && (cmd == "j" || cmd == "down"):
		cmd = "J"
	case focus.name == "repositories" && (cmd == "k" || cmd == "up"):
		cmd = "K"
	case focus.name == "repositories" && cmd == "enter":
		a.setFocus("inbox", inboxPanes, "pull requests")
		return nil, true
	case focus.name == "repositories" && cmd == "za":
		a.fold()
		return nil, true
	}
	switch cmd {
	case "J":
		a.pickRepo(1)
	case "K":
		a.pickRepo(-1)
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
		in.Cursor.SetMode(cursor.CursorStatic)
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
		Repo: dir, Pull: &PullRef{Host: p.Host, Repo: p.Repo, Number: p.Number},
	}
	target.Base, target.Head, target.Fetch = pullRevisions(p)
	return tea.Batch(a.startReview(target), a.do(func(ctx context.Context) tea.Msg {
		if err := a.opts.Store.MarkSeen(ctx, p.Host, p.Repo, p.Number, p.HeadSHA); err != nil {
			return failedMsg{err: err}
		}
		return nil
	}))
}

// pullRevisions are the commits GitHub compares for p, so the review matches
// the pull request even when the clone's refs haven't been fetched since it
// moved. A commit the clone lacks is fetched from origin; one it has never
// reaches the network. A pull stored before trail watch kept its base commit
// falls back to the clone's refs.
func pullRevisions(p store.Pull) (base, head, fetch string) {
	if p.BaseSHA == "" || p.HeadSHA == "" {
		return p.BaseRef, fmt.Sprintf("refs/pull/%d/head", p.Number), ""
	}
	return p.BaseSHA, p.HeadSHA, "origin"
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

// inboxPanes are the inbox's boxes: the pull requests first, so they have
// the focus when the inbox opens.
var inboxPanes = []pane{
	{name: "pull requests", row: 0, col: 1, keys: [][2]string{{"⏎", "open"}, {"s", "size"}, {"d", "done"}, {"m", "mute"}, {"o", "github"}, {"/", "filter"}}},
	{name: "inbox", row: 0, col: 0, keys: [][2]string{{"j k", "section"}}},
	{name: "repositories", row: 1, col: 0, keys: [][2]string{{"j k", "repository"}, {"za", "fold"}}},
}

func (a *App) inboxLines(height int) []string {
	s := a.styles
	in := &a.inbox
	if a.opts.Store == nil {
		return []string{"", s.muted.Render("  The inbox needs the store.")}
	}
	counts := map[store.Section]int{}
	for _, p := range in.pulls {
		if a.inRepo(p) {
			counts[sectionOf(p)]++
		}
	}
	sideW := sidebarWidth(a.width)
	if a.width < narrowBelow {
		sideW = a.width
	}
	var sections []string
	for i, sec := range store.Sections {
		n := fmt.Sprint(counts[sec])
		text := sideRow(i == in.section, "", sectionNames[sec], n, sideW-4)
		if i == in.section {
			sections = append(sections, s.activeRow.Render(text))
		} else {
			sections = append(sections, s.body.Render(text))
		}
	}
	secBox := a.render(box{title: "inbox", tone: toneContext, rows: sections, keys: inboxPanes[1].keys}, sideW, a.state("inbox", inboxPanes, "inbox"))
	repoBox := a.render(box{title: "repositories", tone: toneContext, rows: a.repoRows(sideW - 4), keys: inboxPanes[2].keys},
		sideW, a.state("inbox", inboxPanes, "repositories"))
	side := append(secBox, repoBox...)

	mainW := a.width - sideW - 1
	if a.width < narrowBelow {
		mainW = a.width
	}
	sec := store.Sections[in.section]
	hint := map[store.Section]string{
		store.SectionWaiting:   "leaves when your threads are resolved and you've seen the last push",
		store.SectionRequested: "asking for your review",
		store.SectionYours:     "what your own pull requests need",
		store.SectionWatching:  "the rest of the repositories you watch",
		store.SectionDone:      "back here when they change again",
	}[sec]
	tag := a.repoName() + " · " + hint
	if in.filter != "" {
		tag = "filtered: " + in.filter + " (esc clears) · " + tag
	}
	var rows []string
	pulls := a.sectionPulls()
	switch {
	case in.err != nil:
		rows = append(rows, s.danger.Render(errorText(in.err)))
	case !in.loaded:
		rows = append(rows, s.muted.Render("reading the store"))
	case len(in.pulls) == 0:
		rows = append(rows, s.muted.Render("Nothing yet. Add hosts and repositories in settings, then run trail watch:"),
			s.muted.Render("  trail watch install    or    trail watch poll"))
	case len(pulls) == 0:
		rows = append(rows, s.muted.Render("nothing here"))
	}
	for i, p := range pulls {
		rows = append(rows, a.pullLines(p, i == in.cursor, mainW-4)...)
	}
	rows = scrollTo(rows, in.cursor*3, height-2)
	for len(rows) < height-2 {
		rows = append(rows, "")
	}
	main := a.render(box{title: sectionNames[sec], tag: tag, tone: toneStructure, rows: rows, keys: inboxPanes[0].keys},
		mainW, a.state("inbox", inboxPanes, "pull requests"))
	if a.width < narrowBelow {
		switch focus, _ := a.focusOf("inbox", inboxPanes); focus.name {
		case "inbox", "repositories":
			a.addHit(0, 1, sideW, len(secBox), "inbox", "inbox")
			a.addHit(0, 1+len(secBox), sideW, len(repoBox), "inbox", "repositories")
			return side
		}
		a.addHit(0, 1, mainW, len(main), "inbox", "pull requests")
		return main
	}
	a.addHit(0, 1, sideW, len(secBox), "inbox", "inbox")
	a.addHit(0, 1+len(secBox), sideW, len(repoBox), "inbox", "repositories")
	a.addHit(sideW+1, 1, mainW, len(main), "inbox", "pull requests")
	return a.beside(1, side, main)
}

// sideRow is one line of a sidebar, w cells wide: the marker, the indent,
// the name cut to fit keeping its end, and the count at the right edge.
func sideRow(on bool, indent, name, count string, w int) string {
	mark := "  "
	if on {
		mark = "▸ "
	}
	nameW := max(w-2-lipgloss.Width(indent)-lipgloss.Width(count)-1, 1)
	return mark + indent + cell(clipLeft(name, nameW), nameW, false) + " " + count
}

// repoChoice is one line of the repositories box, and what it limits the
// inbox to: all repositories when host is empty, a host when owner is, an
// owner when repo is, and otherwise one repository, repo being owner/name.
type repoChoice struct {
	host, owner, repo string
}

// ownerOf is what comes before a repository's first slash; a name without
// one is its own owner.
func ownerOf(repo string) string {
	owner, _, _ := strings.Cut(repo, "/")
	return owner
}

// repoChoices are the lines of the repositories box: all of them, then
// each host, its owners, and each open owner's repositories, by name. They
// come from the config and from the inbox's pull requests.
func (a *App) repoChoices() []repoChoice {
	byHost := map[string]map[string]map[string]bool{}
	add := func(host, repo string) {
		if byHost[host] == nil {
			byHost[host] = map[string]map[string]bool{}
		}
		if repo == "" {
			return
		}
		owner := ownerOf(repo)
		if byHost[host][owner] == nil {
			byHost[host][owner] = map[string]bool{}
		}
		byHost[host][owner][repo] = true
	}
	for _, h := range a.opts.Config.Hosts {
		add(h.Name, "")
		for _, r := range h.Repos {
			add(h.Name, r.Name)
		}
	}
	for _, p := range a.inbox.pulls {
		add(p.Host, p.Repo)
	}
	out := []repoChoice{{}}
	for _, h := range sortedNames(byHost) {
		out = append(out, repoChoice{host: h})
		for _, o := range sortedNames(byHost[h]) {
			out = append(out, repoChoice{host: h, owner: o})
			if a.inbox.folded[[2]string{h, o}] {
				continue
			}
			for _, r := range sortedNames(byHost[h][o]) {
				out = append(out, repoChoice{host: h, owner: o, repo: r})
			}
		}
	}
	return out
}

func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// pickRepo moves the repository filter by one line.
func (a *App) pickRepo(by int) {
	choices := a.repoChoices()
	at := max(slices.Index(choices, a.inbox.repo), 0)
	a.inbox.repo = choices[(at+by+len(choices))%len(choices)]
	a.inbox.cursor = 0
}

// fold folds or unfolds the selected owner, or the owner of the selected
// repository, which then becomes the selection.
func (a *App) fold() {
	r := a.inbox.repo
	if r.owner == "" {
		return
	}
	if a.inbox.folded == nil {
		a.inbox.folded = map[[2]string]bool{}
	}
	key := [2]string{r.host, r.owner}
	a.inbox.folded[key] = !a.inbox.folded[key]
	if r.repo != "" {
		a.inbox.repo = repoChoice{host: r.host, owner: r.owner}
		a.inbox.cursor = 0
	}
}

func (a *App) inRepo(p store.Pull) bool {
	r := a.inbox.repo
	switch {
	case r.host == "":
		return true
	case p.Host != r.host:
		return false
	case r.owner == "":
		return true
	case r.repo == "":
		return ownerOf(p.Repo) == r.owner
	}
	return p.Repo == r.repo
}

func (a *App) repoName() string {
	r := a.inbox.repo
	switch {
	case r.host == "":
		return "all repositories"
	case r.owner == "":
		return r.host
	case r.repo == "":
		return r.owner
	}
	return r.repo
}

// repoRows draws the repositories box w cells wide: each line with its open
// pull requests, a host's adding up its owners' and an owner's its
// repositories'.
func (a *App) repoRows(w int) []string {
	s := a.styles
	open := map[repoChoice]int{}
	for _, p := range a.inbox.pulls {
		if p.Done {
			continue
		}
		owner := ownerOf(p.Repo)
		open[repoChoice{}]++
		open[repoChoice{host: p.Host}]++
		open[repoChoice{host: p.Host, owner: owner}]++
		open[repoChoice{host: p.Host, owner: owner, repo: p.Repo}]++
	}
	errs := map[string]string{}
	for _, p := range a.inbox.polls {
		errs[p.Host] = p.Error
	}
	var rows []string
	for _, c := range a.repoChoices() {
		on := c == a.inbox.repo
		n := fmt.Sprint(open[c])
		style := s.body
		if on {
			style = s.activeRow
		}
		switch {
		case c.host == "":
			rows = append(rows, style.Render(sideRow(on, "", "all repositories", n, w)))
		case c.owner == "":
			// The host's dot takes the marker's place when it isn't selected,
			// so hosts line up with all repositories either way.
			dot := s.ok
			if errs[c.host] != "" {
				dot = s.danger
			}
			if on {
				rows = append(rows, "", style.Render(sideRow(true, "", c.host, n, w)))
			} else {
				rows = append(rows, "", dot.Render("● ")+s.title.Render(sideRow(false, "", c.host, n, w)[2:]))
			}
			if e := errs[c.host]; e != "" {
				rows = append(rows, s.danger.Render("  "+clip(e, w-2)))
			}
		case c.repo == "":
			arrow := "▾ "
			if a.inbox.folded[[2]string{c.host, c.owner}] {
				arrow = "▸ "
			}
			rows = append(rows, style.Render(sideRow(on, "  "+arrow, c.owner, n, w)))
		default:
			_, name, _ := strings.Cut(c.repo, "/")
			if name == "" {
				name = c.repo
			}
			rows = append(rows, style.Render(sideRow(on, "    ", name, n, w)))
		}
	}
	return rows
}

func (a *App) pullLines(p store.Pull, current bool, w int) []string {
	s := a.styles
	style := s.body
	if current {
		style = s.cursor
	}
	bar := s.p.Accent
	mark := "●"
	switch {
	case p.Section == store.SectionWaiting && strings.Contains(p.Badge, "repl"):
		mark, bar = "↩", s.p.Warn
	case p.Section == store.SectionWaiting:
		mark = "↑"
	case p.Section == store.SectionYours && p.Badge != "":
		mark, bar = "!", s.p.Danger
	case p.Section == store.SectionWatching || p.Section == store.SectionDone:
		bar = s.p.Muted
	}
	if p.Muted {
		mark = "◌"
	}
	edge := style.Foreground(bar).Render("▌")
	badge := style.Foreground(bar).Render(" " + mark + " " + cell(clip(p.Badge, 9), 9, false) + " ")
	age := ago(p.UpdatedAt)
	ageW := max(lipgloss.Width(age), 3)
	// The title takes what the repository and the age leave. Where it is gets
	// at most half: the host gives way first, then the repository's name,
	// keeping its end.
	rest := w - lipgloss.Width(edge) - lipgloss.Width(badge) - ageW - 2
	number := fmt.Sprintf(" #%d", p.Number)
	half := rest / 2
	where := clipLeft(p.Repo, max(half-lipgloss.Width(number), 4)) + number
	if host := " · " + p.Host; lipgloss.Width(where+host) <= half {
		where += host
	}
	titleW := max(rest-lipgloss.Width(where)-2, 1)
	first := edge + badge +
		style.Bold(true).Render(cell(p.Title, titleW, false)) +
		style.Foreground(s.p.Muted).Render("  "+where) +
		style.Render("  ") +
		style.Foreground(s.p.Muted).Render(cell(age, ageW, true))
	// The reason starts under the title and, with what follows it, ends at
	// the box's edge.
	indent := lipgloss.Width(badge)
	reason := style.Foreground(s.p.Muted).Render(p.Reason)
	if p.Checks == "failure" && p.Section != store.SectionYours {
		reason += style.Foreground(s.p.Muted).Render(" · ") + style.Foreground(s.p.Danger).Render("checks failing")
	}
	if size := a.sizeText(p); size != "" {
		reason += style.Foreground(s.p.Muted).Render(" · ") + style.Foreground(s.p.Info).Render(size)
	}
	second := edge + style.Render(spaces(indent)) + ansi.Truncate(reason, max(w-lipgloss.Width(edge)-indent, 1), "…")
	if pad := w - lipgloss.Width(second); pad > 0 {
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
