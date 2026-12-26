package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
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
	// all lists every section but done at once, as a page's inbox starts.
	all bool
	// allRepos shows the repositories box's lines without open pull requests too.
	allRepos bool
	err      error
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
	store.SectionYours:     "yours",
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
			if in.err == nil {
				a.fail("read the inbox", msg.err)
			}
			in.err = msg.err
			return nil, true
		}
		a.failedPolls(msg.polls)
		in.pulls, in.polls, in.loaded, in.err = msg.pulls, msg.polls, true, nil
		in.cursor = max(0, min(in.cursor, len(a.sectionPulls())-1))
		return nil, true
	}
	return nil, false
}

// failedPolls shows the hosts whose polls started to fail. One that keeps
// failing stays marked in the sidebar without interrupting at every poll.
func (a *App) failedPolls(polls []store.Poll) {
	for _, p := range polls {
		failing := slices.ContainsFunc(a.inbox.polls, func(was store.Poll) bool {
			return was.Host == p.Host && was.Error != ""
		})
		if p.Error != "" && !failing {
			a.fail("poll "+p.Host, errors.New(p.Error))
		}
	}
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
	if in.all {
		var out []store.Pull
		for i, sec := range store.Sections {
			if sec != store.SectionDone {
				out = append(out, a.pullsIn(store.Sections[i])...)
			}
		}
		return out
	}
	return a.pullsIn(store.Sections[in.section])
}

func (a *App) pullsIn(want store.Section) []store.Pull {
	in := &a.inbox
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
	slices.SortStableFunc(out, byEvent)
	return out
}

func (a *App) inboxKey(k string) (tea.Cmd, bool) {
	in := &a.inbox
	cmd, _, done := a.keys.feed(k, a.inboxKeys().commands(), false)
	if !done {
		return nil, true
	}
	pulls := a.sectionPulls()
	focus, _ := a.focusOf("inbox", inboxPanes)
	switch {
	case focus.name == "inbox" && (cmd == "j" || cmd == "down"):
		cmd = "]"
	case focus.name == "inbox" && (cmd == "k" || cmd == "up"):
		cmd = "["
	case focus.name != "pull requests" && (cmd == "enter" || cmd == "l" || cmd == "right"):
		a.setFocus("inbox", inboxPanes, "pull requests")
		return nil, true
	case focus.name == "pull requests" && (cmd == "h" || cmd == "left"):
		a.setFocus("inbox", inboxPanes, "inbox")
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
	case focus.name == "repositories" && cmd == "a":
		in.allRepos = !in.allRepos
		return nil, true
	}
	if a.opts.Page {
		switch cmd {
		case "0", "1", "2", "3", "4", "5":
			n, _ := strconv.Atoi(cmd)
			in.pickSection(n)
			return nil, true
		case "]":
			in.stepSection(1)
			return nil, true
		case "[":
			in.stepSection(-1)
			return nil, true
		}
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
	case "]":
		in.section = (in.section + 1) % len(store.Sections)
		in.cursor = 0
	case "[":
		in.section = (in.section + len(store.Sections) - 1) % len(store.Sections)
		in.cursor = 0
	case "1", "2", "3", "4", "5":
		n, _ := strconv.Atoi(cmd)
		in.section = min(n, len(store.Sections)) - 1
		in.cursor = 0
	case "/":
		a.inboxSearch = &popup{kind: popupSearch, title: "filter the inbox", text: newTextLine(a.inbox.filter)}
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
					return failedMsg{what: fmt.Sprintf("mark #%d done", p.Number), err: err}
				}
				return tickMsg{}
			}), true
		}
	case "m":
		if in.cursor < len(pulls) {
			p := pulls[in.cursor]
			return a.do(func(ctx context.Context) tea.Msg {
				if err := a.opts.Store.Mute(ctx, p.Host, p.Repo, p.Number, !p.Muted); err != nil {
					return failedMsg{what: fmt.Sprintf("mute #%d", p.Number), err: err}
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
	if p.IsDiscussion() {
		return tea.Batch(a.startReview(Review{Discussion: &DiscussionRef{Host: p.Host, Repo: p.Repo, Number: p.Number}}),
			a.do(func(ctx context.Context) tea.Msg {
				if err := a.opts.Store.MarkSeen(ctx, p.Host, p.Repo, p.Number, p.Latest); err != nil {
					return failedMsg{what: fmt.Sprintf("mark #%d seen", p.Number), err: err}
				}
				return nil
			}))
	}
	target, ok := a.reviewOf(p, "open")
	if !ok {
		return nil
	}
	return tea.Batch(a.startReview(target), a.do(func(ctx context.Context) tea.Msg {
		if err := a.opts.Store.MarkSeen(ctx, p.Host, p.Repo, p.Number, p.HeadSHA); err != nil {
			return failedMsg{what: fmt.Sprintf("mark #%d seen", p.Number), err: err}
		}
		return nil
	}))
}

// reviewOf is p as a review the server can open. Without a clone of its
// repository it says that it can't do what.
func (a *App) reviewOf(p store.Pull, what string) (target Review, ok bool) {
	target.Pull = &PullRef{Host: p.Host, Repo: p.Repo, Number: p.Number}
	if a.opts.Shared {
		return target, true
	}
	if a.opts.ClonePath == nil {
		return target, false
	}
	target.Repo = a.opts.ClonePath(p.Host, p.Repo)
	if _, err := os.Stat(target.Repo); err != nil {
		a.refuse(fmt.Sprintf("%s #%d", what, p.Number), noClone(p.Repo))
		return target, false
	}
	target.RunBuild = a.opts.Config.RunsBuild(p.Host, p.Repo)
	target.Base, target.Head, target.Fetch = pullRevisions(p)
	return target, true
}

// params ask the server for the review.
func (r Review) params(ignore []string, previous string) protocol.OpenParams {
	params := protocol.OpenParams{Ignore: ignore, Previous: previous, RunBuild: r.RunBuild}
	if r.Repo == "" && r.Pull != nil {
		params.Pull = &protocol.PullRequest{Host: r.Pull.Host, Repo: r.Pull.Repo, Number: r.Pull.Number}
		return params
	}
	params.RepoPath, params.Fetch, params.Base, params.Head = r.Repo, r.Fetch, r.Base, r.Head
	return params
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
	a.diagrams.forget()
	clear(a.styles.mdCache)
	a.review = newReview(target, a.opts.Config.GraphLimit())
	a.switchScreen(screenReview)
	a.entering = false
	return tea.Batch(closing, a.openReview())
}

// inboxPanes are the inbox's boxes: the pull requests first, so they have
// the focus when the inbox opens.
var inboxPanes = []pane{
	{name: "pull requests", row: 0, col: 1, keys: [][2]string{{"⏎", "open"}, {"s", "size"}, {"d", "done"}, {"m", "mute"}, {"o", "github"}, {"/", "filter"}}},
	{name: "inbox", row: 0, col: 0, keys: [][2]string{{"j k", "section"}, {"⏎ l", "list"}}},
	{name: "repositories", row: 1, col: 0, keys: [][2]string{{"j k", "repository"}, {"za", "fold"}, {"a", "all"}}},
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
		text := sideRow(i == in.section, itemNumber(i), sectionNames[sec], n, sideW-4)
		if i == in.section {
			sections = append(sections, s.activeRow.Render(text))
		} else {
			sections = append(sections, s.body.Render(text))
		}
		a.mark(target{pane: "inbox", row: i}, sections[i:])
	}
	side := a.render(box{title: "inbox", tone: toneContext, rows: sections, keys: inboxPanes[1].keys,
		hint: [][2]string{{"[ ]", "section"}}}, sideW, a.state("inbox", inboxPanes, "inbox"))
	a.mark(target{pane: "inbox", row: -1}, side)
	repos := a.render(box{title: "repositories", tone: toneContext, rows: a.repoRows(sideW - 4), keys: inboxPanes[2].keys,
		hint: [][2]string{{"J K", "repository"}}},
		sideW, a.state("inbox", inboxPanes, "repositories"))
	a.mark(target{pane: "repositories", row: -1}, repos)
	side = append(side, repos...)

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
		rows = append(rows, s.failed(errorText(in.err)))
	case !in.loaded:
		rows = append(rows, s.muted.Render("reading the store"))
	case len(in.pulls) == 0:
		if a.opts.Shared {
			rows = append(rows, s.muted.Render("Nothing yet. Add the repositories you review in settings."))
		} else {
			rows = append(rows, s.muted.Render("Nothing yet. Add hosts and repositories in settings, then run trail watch:"),
				s.muted.Render("  trail watch install    or    trail watch poll"))
		}
	case len(pulls) == 0:
		rows = append(rows, s.muted.Render("nothing here"))
	}
	layout := a.layoutRows(pulls)
	var header []string
	if len(pulls) > 0 {
		header = []string{a.pullHeader(layout, mainW-4)}
	}
	for i, p := range pulls {
		rows = append(rows, a.pullLine(p, i == in.cursor, layout, mainW-4))
		a.mark(target{pane: "pull requests", row: i}, rows[len(rows)-1:])
	}
	rows = append(header, a.scrollList("pull requests", rows, in.cursor, height-2-len(header))...)
	for len(rows) < height-2 {
		rows = append(rows, "")
	}
	main := a.render(box{title: sectionNames[sec], tag: tag, tone: toneStructure, rows: rows, keys: inboxPanes[0].keys},
		mainW, a.state("inbox", inboxPanes, "pull requests"))
	a.mark(target{pane: "pull requests", row: -1}, main)
	if a.width < narrowBelow {
		switch focus, _ := a.focusOf("inbox", inboxPanes); focus.name {
		case "inbox", "repositories":
			return side
		}
		return main
	}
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

// itemNumber is the indent of a sidebar's item i, which a digit picks: its
// number, from 1.
func itemNumber(i int) string {
	return strconv.Itoa(i+1) + " "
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

// repoChoices are the lines of the repositories box: all of them, then each
// host by name, its owners, and each open owner's repositories, the busiest
// first. They come from the config and from the inbox's pull requests. Unless
// the box shows all, a line with no open pull requests is left out, save the
// selection and its parents, and a host whose last poll failed.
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
	open := a.openCounts()
	failed := map[string]bool{}
	for _, p := range a.inbox.polls {
		failed[p.Host] = p.Error != ""
	}
	sel := a.inbox.repo
	keep := func(c repoChoice) bool {
		holdsSelection := sel.host == c.host && (c.owner == "" || c.owner == sel.owner) && (c.repo == "" || c.repo == sel.repo)
		return a.inbox.allRepos || open[c] > 0 || holdsSelection || (c.owner == "" && failed[c.host])
	}
	busiest := func(names []string, at func(string) repoChoice) []string {
		slices.SortStableFunc(names, func(x, y string) int { return open[at(y)] - open[at(x)] })
		return names
	}
	out := []repoChoice{{}}
	for _, h := range sortedNames(byHost) {
		if !keep(repoChoice{host: h}) {
			continue
		}
		out = append(out, repoChoice{host: h})
		for _, o := range busiest(sortedNames(byHost[h]), func(o string) repoChoice { return repoChoice{host: h, owner: o} }) {
			if !keep(repoChoice{host: h, owner: o}) {
				continue
			}
			out = append(out, repoChoice{host: h, owner: o})
			if a.inbox.folded[[2]string{h, o}] {
				continue
			}
			for _, r := range busiest(sortedNames(byHost[h][o]), func(r string) repoChoice { return repoChoice{host: h, owner: o, repo: r} }) {
				if keep(repoChoice{host: h, owner: o, repo: r}) {
					out = append(out, repoChoice{host: h, owner: o, repo: r})
				}
			}
		}
	}
	return out
}

// openCounts are each line's open pull requests, a host's adding up its
// owners' and an owner's its repositories'.
func (a *App) openCounts() map[repoChoice]int {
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
	return open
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
// pull requests.
func (a *App) repoRows(w int) []string {
	s := a.styles
	open := a.openCounts()
	errs := map[string]string{}
	for _, p := range a.inbox.polls {
		errs[p.Host] = p.Error
	}
	var rows []string
	for i, c := range a.repoChoices() {
		from := len(rows)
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
				rows = append(rows, s.failed(clip(e, w-2)))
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
		a.mark(target{pane: "repositories", row: i}, rows[from:])
	}
	return rows
}

// tagW is the width of what happened: "2 comments" fits.
const tagW = 10

// tag is what happened to p, in a word or two.
func tag(p store.Pull) string {
	switch {
	case p.Badge != "":
		return p.Badge
	case p.Draft:
		return "draft"
	case p.Section == store.SectionWatching && p.Author != "":
		return "by " + p.Author
	case p.Section == store.SectionYours:
		return "waiting"
	}
	return ""
}

// events rank what happened, most pressing first; a pull request whose tag
// names none of them comes after all of them.
var events = []string{"replies", "again", "new", "changes", "failing", "comments", "updated", "draft"}

func eventRank(p store.Pull) int {
	t := tag(p)
	if _, rest, ok := strings.Cut(t, " "); ok && t[0] >= '0' && t[0] <= '9' {
		t = rest
	}
	switch t {
	case "reply":
		t = "replies"
	case "comment":
		t = "comments"
	}
	if i := slices.Index(events, t); i >= 0 {
		return i
	}
	return len(events)
}

// byEvent orders pull requests by what happened, then newest first.
func byEvent(a, b store.Pull) int {
	if c := eventRank(a) - eventRank(b); c != 0 {
		return c
	}
	return b.UpdatedAt.Compare(a.UpdatedAt)
}

// pullColumns is what the rows of one section share, so their columns line up.
type pullColumns struct {
	numberW, whereW, sizeW, ageW int
	hosts                        bool
}

func (a *App) layoutRows(pulls []store.Pull) pullColumns {
	hosts := map[string]bool{}
	for _, h := range a.opts.Config.Hosts {
		hosts[h.Name] = true
	}
	for _, p := range a.inbox.pulls {
		hosts[p.Host] = true
	}
	l := pullColumns{ageW: 3, hosts: len(hosts) > 1 && a.inbox.repo.host == ""}
	for _, p := range pulls {
		l.numberW = max(l.numberW, lipgloss.Width(fmt.Sprintf("#%d", p.Number)))
		l.whereW = max(l.whereW, lipgloss.Width(a.where(p, l)))
		l.sizeW = max(l.sizeW, lipgloss.Width(a.sizeText(p)))
		l.ageW = max(l.ageW, lipgloss.Width(ago(p.UpdatedAt)))
	}
	return l
}

// where is p's repository, unless the inbox shows only that one, and its
// host when the inbox shows more than one.
func (a *App) where(p store.Pull, l pullColumns) string {
	switch {
	case a.inbox.repo.repo != "":
		return ""
	case l.hosts:
		return p.Repo + " · " + p.Host
	}
	return p.Repo
}

// formatWhere fits p's location in maxW cells, letting the host give way
// before cutting the repository name from the left.
func formatWhere(repo, host string, showHost bool, maxW int) string {
	if !showHost {
		return clipLeft(repo, maxW)
	}
	full := repo + " · " + host
	if lipgloss.Width(full) <= maxW {
		return full
	}
	if repoW := lipgloss.Width(repo); repoW+4 <= maxW {
		return repo + " · " + clip(host, maxW-repoW-3)
	}
	return clipLeft(repo, maxW)
}

// rowWidths is how wide the title and repository columns are in a row.
type rowWidths struct{ title, where int }

// widths splits a row w cells wide: the title takes what the other columns
// leave, and the repository gets at most half of it, keeping the end of its name.
func (l pullColumns) widths(w int) rowWidths {
	fixed := 2 + l.numberW + 2 + tagW + 2 + 2 + 1 + 2 + l.ageW
	if l.sizeW > 0 {
		fixed += l.sizeW + 2
	}
	avail := max(w-fixed, 1)
	var r rowWidths
	if l.whereW > 0 {
		r.where = min(l.whereW, max(avail/2-2, 4))
		avail -= r.where + 2
	}
	r.title = max(avail, 1)
	return r
}

// pullHeader names the columns of the rows pullLine draws with l, w cells wide.
func (a *App) pullHeader(l pullColumns, w int) string {
	r := l.widths(w)
	where := "repository"
	if l.hosts {
		where = "repository · host"
	}
	cols := []string{"  " + cell("#", l.numberW, false), cell("event", tagW, false), cell("title", r.title, false)}
	if r.where > 0 {
		cols = append(cols, cell(where, r.where, false))
	}
	if l.sizeW > 0 {
		cols = append(cols, cell("size", l.sizeW, false))
	}
	cols = append(cols, "✓", cell("age", l.ageW, true))
	return a.styles.muted.Render(cell(strings.Join(cols, "  "), w, false))
}

func (a *App) pullLine(p store.Pull, current bool, l pullColumns, w int) string {
	s := a.styles
	style := s.body
	if current {
		style = s.cursor
	}
	bar := s.p.Accent
	switch {
	case p.Section == store.SectionWatching || p.Section == store.SectionDone || p.Done || p.Draft:
		bar = s.p.Muted
	case p.Section == store.SectionWaiting && eventRank(p) == 0:
		bar = s.p.Warn
	case p.Section == store.SectionYours && p.Badge != "":
		bar = s.p.Danger
	}
	edge := "▌"
	if s.page {
		edge = " "
	}
	if p.Muted {
		edge = "◌"
	}
	gap := style.Render("  ")
	line := style.Foreground(bar).Render(edge) + style.Render(" ") +
		style.Foreground(s.p.Muted).Render(cell(fmt.Sprintf("#%d", p.Number), l.numberW, false)) + gap +
		style.Foreground(bar).Render(cell(tag(p), tagW, false)) + gap
	var tail string
	r := l.widths(w)
	if r.where > 0 {
		tail += style.Foreground(s.p.Muted).Render(cell(formatWhere(p.Repo, p.Host, l.hosts, r.where), r.where, false)) + gap
	}
	if l.sizeW > 0 {
		size := style.Foreground(s.p.Info)
		if p.Size != nil && p.Size.Head != p.HeadSHA && !a.sizes.busy[pullID(p)] {
			size = style.Foreground(s.p.Muted)
		}
		tail += size.Render(cell(a.sizeText(p), l.sizeW, false)) + gap
	}
	check, tone := " ", s.p.Muted
	switch strings.ToLower(p.Checks) {
	case "success":
		check, tone = "✓", s.p.Ok
	case "failure", "error":
		check, tone = "✗", s.p.Danger
	case "pending":
		check, tone = "●", s.p.Warn
	}
	tail += style.Foreground(tone).Render(check) + gap +
		style.Foreground(s.p.Muted).Render(cell(ago(p.UpdatedAt), l.ageW, true))
	if p.IsDiscussion() {
		line += style.Foreground(s.p.Accent).Bold(true).Render("¶ ") + style.Bold(true).Render(cell(p.Title, max(r.title-2, 1), false)) + gap + tail
	} else {
		line += style.Bold(true).Render(cell(p.Title, r.title, false)) + gap + tail
	}
	if pad := w - lipgloss.Width(line); pad > 0 {
		line += style.Render(spaces(pad))
	}
	return line
}

func (a *App) inboxSearchKey(msg tea.KeyMsg) tea.Cmd {
	p := a.inboxSearch
	if msg.String() == "enter" {
		a.inbox.filter = p.text.Value()
		a.inbox.cursor = 0
		a.inboxSearch = nil
		return nil
	}
	if p.text.key(a, msg) == textClosed {
		a.inboxSearch = nil
	}
	return nil
}

// joinColumns lays a sidebar and a main column side by side.

// openURL opens a page in the browser.
func openURL(a *App, url string) tea.Cmd {
	browse := a.opts.OpenURL
	if browse == nil {
		browse = systemBrowser
	}
	return a.do(func(ctx context.Context) tea.Msg {
		if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
			return failedMsg{what: "open the link", err: errors.New("not a web page: " + url)}
		}
		if err := browse(ctx, url); err != nil {
			return failedMsg{what: "open " + url, err: err}
		}
		return nil
	})
}

func systemBrowser(ctx context.Context, url string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	//nolint:gosec // G204: the program is xdg-open or open, with one argument its caller checked to be a web address; no shell runs.
	if err := exec.CommandContext(ctx, name, url).Run(); err != nil {
		return fmt.Errorf("running %s: %w", name, err)
	}
	return nil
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
