package tui

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
)

type listCursor struct {
	at int
}

func (l *listCursor) move(by, n int) {
	l.at = max(0, min(l.at+by, n-1))
}

// commitList is the commits screen: a cursor, and where a V selection began.
type commitList struct {
	listCursor
	mark int
	// marking is true while a V selection is open.
	marking bool
}

var listKeys = []string{"j", "k", "down", "up", "gg", "G", "enter", "-", "esc", "q"}

// key routes a key to the popup or the current view. It reports false for
// keys the review leaves to the app.
func (r *review) key(a *App, msg tea.KeyMsg) (tea.Cmd, bool) {
	if r.popup != nil {
		return r.popupKey(a, msg), true
	}
	if r.askInput != nil {
		return r.askKey(a, msg), true
	}
	k := msg.String()
	if r.opened == nil {
		return nil, false
	}
	var commands []string
	counts := true
	switch r.view {
	case viewOverview:
		commands, counts = overviewKeys, false
	case viewPath:
		commands = pathKeys
	case viewThreads:
		commands = append(slices.Clone(listKeys), "r", "x")
	case viewSend:
		commands = append(slices.Clone(listKeys), "v", "b", "s", " ", "d", "S", "y")
	case viewCommits:
		commands = append(slices.Clone(listKeys), "V", "a")
	case viewMap:
		commands = listKeys
	case viewResume:
		commands, counts = resumeKeys, false
	case viewUnset:
	}
	cmd, n, done := a.keys.feed(k, commands, counts)
	if !done {
		return nil, true
	}
	if cmd == "" {
		return nil, false
	}
	if r.view != viewOverview && (cmd == "-" || cmd == "esc" || cmd == "q") && r.view != viewPath {
		r.view = viewOverview
		return nil, true
	}
	if r.view == viewResume && cmd == "q" {
		r.view = viewOverview
		return nil, true
	}
	if r.view == viewOverview && cmd == "q" {
		return nil, false
	}
	switch r.view {
	case viewOverview:
		return r.overviewKey(a, cmd), true
	case viewPath:
		if cmd, ok := r.pathFocusKey(a, cmd); ok {
			return cmd, true
		}
		return r.pathKey(a, cmd, n), true
	case viewThreads:
		return r.threadsKey(a, cmd), true
	case viewSend:
		return r.sendKey(a, cmd), true
	case viewCommits:
		return r.commitsKey(a, cmd), true
	case viewMap:
		return r.mapKey(a, cmd), true
	case viewResume:
		return r.resumeKey(a, cmd), true
	case viewUnset:
	}
	return nil, false
}

func (r *review) lines2(a *App, height int) []string {
	switch r.view {
	case viewPath:
		return r.pathLines(a, height)
	case viewThreads:
		return r.threadsLines(a, height)
	case viewSend:
		return r.sendLines(a, height)
	case viewCommits:
		return r.commitsLines(a, height)
	case viewMap:
		return r.mapLines(a, height)
	case viewResume:
		return r.resumeLines(a, height)
	case viewOverview, viewUnset:
	}
	return r.overviewLines(a, height)
}

// --- threads

func (r *review) allThreads() []forge.Thread {
	if r.pull == nil {
		return nil
	}
	return r.pull.Threads
}

func (r *review) threadsKey(a *App, cmd string) tea.Cmd {
	threads := r.allThreads()
	switch cmd {
	case "j", "down":
		r.threads.move(1, len(threads))
	case "k", "up":
		r.threads.move(-1, len(threads))
	case "gg":
		r.threads.at = 0
	case "G":
		r.threads.at = max(len(threads)-1, 0)
	case "enter":
		if r.threads.at < len(threads) {
			t := threads[r.threads.at]
			return r.openAtLine(a, t.Path, t.Line)
		}
	case "r":
		if r.threads.at < len(threads) {
			return r.reply(threads[r.threads.at])
		}
	case "x":
		if r.threads.at < len(threads) {
			return r.resolve(a, threads[r.threads.at])
		}
	}
	return nil
}

// openAtLine opens a file at a head line: the path step whose declaration
// holds it, or the whole file.
func (r *review) openAtLine(a *App, path string, line int) tea.Cmd {
	for _, n := range r.changedNodes() {
		if n.Path == path && line >= n.Lines[0] && line <= n.Lines[1] {
			cmd := r.openNode(a, n.ID)
			r.pv.cursorTo = line
			return cmd
		}
	}
	r.pv = pathView{title: path, steps: []step{{file: path, row: -1}}, visual: -1, side: a.sideBySide(), cursorTo: line}
	r.view = viewPath
	return r.goStep(a, 0)
}

func (r *review) threadsLines(a *App, height int) []string {
	s := a.styles
	lines := []string{"", s.title.Render("  review threads")}
	if r.target.Pull == nil {
		return append(lines, s.muted.Render("  Threads come with a pull request: trail '#123'."))
	}
	if r.pull == nil {
		msg := "  reading the pull request"
		if r.pullErr != nil {
			msg = "  " + errorText(r.pullErr)
		}
		return append(lines, s.muted.Render(msg))
	}
	threads := r.allThreads()
	if len(threads) == 0 {
		return append(lines, s.muted.Render("  no review threads yet"))
	}
	header := len(lines)
	for i, t := range threads {
		state := "open"
		if t.Resolved {
			state = "resolved"
		}
		if t.Outdated {
			state += ", outdated"
		}
		last := t.Comments
		who := ""
		if len(last) > 0 {
			who = last[len(last)-1].Author + ": " + firstLine(last[len(last)-1].Body)
		}
		style := s.body
		if i == r.threads.at {
			style = s.cursor
		}
		text := fmt.Sprintf("  %s:%d  %s  %s", t.Path, t.Line, state, who)
		lines = append(lines, a.fill(style.Render(clip(text, a.width)), style))
	}
	lines = append(lines, "", s.muted.Render("  ⏎ open at its line · r reply · x resolve or reopen · - back"))
	return scrollTo(lines, header+r.threads.at, height)
}

func firstLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return first
}

// --- send

var verdicts = []store.Verdict{store.VerdictComment, store.VerdictApprove, store.VerdictRequestChanges, store.VerdictDraft}

func (r *review) unsent() []int {
	var out []int
	for i, c := range r.state.Comments {
		if !c.Sent {
			out = append(out, i)
		}
	}
	return out
}

func (r *review) verdict() store.Verdict {
	if r.state.Verdict == store.VerdictNone {
		return store.VerdictComment
	}
	return r.state.Verdict
}

func (r *review) sendKey(a *App, cmd string) tea.Cmd {
	unsent := r.unsent()
	switch cmd {
	case "j", "down":
		r.send.move(1, len(unsent))
	case "k", "up":
		r.send.move(-1, len(unsent))
	case "gg":
		r.send.at = 0
	case "G":
		r.send.at = max(len(unsent)-1, 0)
	case "v":
		i := slices.Index(verdicts, r.verdict())
		r.state.Verdict = verdicts[(i+1)%len(verdicts)]
		return a.save()
	case "b":
		r.openCompose("the review's overall comment", store.Comment{}, -1, r.state.Body)
		r.popup.into = &r.state.Body
	case "s", " ":
		if r.send.at < len(unsent) {
			c := &r.state.Comments[unsent[r.send.at]]
			c.Unselected = !c.Unselected
			return a.save()
		}
	case "d":
		if r.send.at < len(unsent) {
			r.state.Comments = slices.Delete(r.state.Comments, unsent[r.send.at], unsent[r.send.at]+1)
			r.send.move(0, len(unsent)-1)
			return a.save()
		}
	case "enter":
		if r.send.at < len(unsent) {
			c := r.state.Comments[unsent[r.send.at]]
			return r.openAtLine(a, c.Path, c.Line)
		}
	case "y":
		return copyText(a, r.markdown())
	case "S":
		return r.submit(a)
	}
	return nil
}

func (r *review) selected() []store.Comment {
	var out []store.Comment
	for _, i := range r.unsent() {
		if c := r.state.Comments[i]; !c.Unselected {
			out = append(out, c)
		}
	}
	return out
}

// submit sends the review: inline comments and the body as one review, then
// each reply to its thread.
func (r *review) submit(a *App) tea.Cmd {
	gh := r.forge(a)
	if gh == nil || r.opened == nil {
		a.notice = "sending needs a pull request; y copies the review as markdown"
		return nil
	}
	if r.sending {
		return nil
	}
	r.sending = true
	ref, head := *r.target.Pull, r.opened.Commits.Head
	event := map[store.Verdict]forge.Event{
		store.VerdictComment: forge.EventComment, store.VerdictApprove: forge.EventApprove,
		store.VerdictRequestChanges: forge.EventRequestChanges, store.VerdictDraft: forge.EventPending,
	}[r.verdict()]
	review := forge.NewReview{Commit: head, Body: r.state.Body, Event: event}
	var replies []store.Comment
	for _, c := range r.selected() {
		if c.ReplyTo != "" {
			replies = append(replies, c)
			continue
		}
		review.Comments = append(review.Comments, newComment(c))
	}
	return a.do(func(ctx context.Context) tea.Msg {
		url, err := gh.SubmitReview(ctx, ref.Repo, ref.Number, review)
		if err != nil {
			return sentMsg{err: err}
		}
		for _, c := range replies {
			_, id, _ := strings.Cut(c.ReplyTo, ":")
			n, err := strconv.ParseInt(id, 10, 64)
			if err != nil {
				return sentMsg{err: fmt.Errorf("reading the thread's comment id: %w", err)}
			}
			if err := gh.Reply(ctx, ref.Repo, ref.Number, n, c.Body); err != nil {
				return sentMsg{err: err}
			}
		}
		return sentMsg{url: url}
	})
}

// markdown is the review as text to paste anywhere.
func (r *review) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** · %s\n\n", r.verdict(), r.label())
	if r.state.Body != "" {
		b.WriteString(r.state.Body + "\n\n")
	}
	for _, c := range r.selected() {
		line := strconv.Itoa(c.Line)
		if c.EndLine > c.Line {
			line += "-" + strconv.Itoa(c.EndLine)
		}
		fmt.Fprintf(&b, "- `%s:%s` %s\n", c.Path, line, commentBody(c))
	}
	return b.String()
}

// copyText puts text on the clipboard with the platform's tool.
func copyText(a *App, text string) tea.Cmd {
	return a.do(func(ctx context.Context) tea.Msg {
		var tools [][]string
		if runtime.GOOS == "darwin" {
			tools = [][]string{{"pbcopy"}}
		} else {
			tools = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
		}
		for _, t := range tools {
			if _, err := exec.LookPath(t[0]); err != nil {
				continue
			}
			cmd := exec.CommandContext(ctx, t[0], t[1:]...) //nolint:gosec // G204: a fixed list of clipboard tools.
			cmd.Stdin = strings.NewReader(text)
			if err := cmd.Run(); err != nil {
				return noticeMsg("copying: " + err.Error())
			}
			return noticeMsg("review copied as markdown")
		}
		return noticeMsg("no clipboard tool found (pbcopy, wl-copy, xclip or xsel)")
	})
}

func (r *review) sendLines(a *App, height int) []string {
	s := a.styles
	lines := []string{"", s.title.Render("  send the review")}
	verdict := r.verdict()
	vs := make([]string, 0, len(verdicts))
	for _, v := range verdicts {
		if v == verdict {
			vs = append(vs, s.activeRow.Render(" "+string(v)+" "))
		} else {
			vs = append(vs, s.muted.Render(" "+string(v)+" "))
		}
	}
	lines = append(lines, "  "+strings.Join(vs, ""), "")
	body := r.state.Body
	if body == "" {
		body = "no overall comment (b to write one)"
	}
	lines = append(lines, s.muted.Render("  "+clip(firstLine(body), min(a.width-4, proseMax))), "")
	unsent := r.unsent()
	if len(unsent) == 0 {
		lines = append(lines, s.muted.Render("  no comments waiting to be sent"))
	}
	header := len(lines)
	cells := make([][]string, 0, len(unsent))
	for _, idx := range unsent {
		c := r.state.Comments[idx]
		box := "☑"
		if c.Unselected {
			box = "☐"
		}
		what := string(c.Kind)
		if c.ReplyTo != "" {
			what = "reply"
		}
		cells = append(cells, []string{box, what, fmt.Sprintf("%s:%d", c.Path, c.Line), firstLine(c.Body)})
	}
	// One space after the box, two between the other columns, as the gaps
	// columns counts them.
	widths := columns(cells, a.width-1, 3, 2)
	for i, row := range cells {
		style := s.body
		if i == r.send.at {
			style = s.cursor
		}
		where := cell(clipLeft(row[2], widths[2]), widths[2], false)
		lines = append(lines, a.fill(style.Render("  "+row[0]+" "+cell(row[1], widths[1], false)+"  "+where+"  "+clip(row[3], widths[3])), style))
	}
	lines = append(lines, "")
	switch {
	case r.sending:
		lines = append(lines, s.muted.Render("  sending"))
	case r.sentURL != "":
		lines = append(lines, s.ok.Render("  sent: "+r.sentURL))
	}
	keys := "v verdict · b overall comment · space include or not · d delete · ⏎ go to it · y copy as markdown"
	if r.target.Pull != nil {
		keys += " · S send to GitHub"
	}
	lines = append(lines, s.muted.Render("  "+keys))
	return scrollTo(lines, header+r.send.at, height)
}

// --- commits

func (r *review) commitsKey(a *App, cmd string) tea.Cmd {
	n := len(r.commits)
	switch cmd {
	case "j", "down":
		r.cl.move(1, n)
	case "k", "up":
		r.cl.move(-1, n)
	case "gg":
		r.cl.at = 0
	case "G":
		r.cl.at = max(n-1, 0)
	case "V":
		r.cl.marking = !r.cl.marking
		r.cl.mark = r.cl.at
	case "a":
		return a.reopen(r.target.Base, r.target.Head, "all commits")
	case "enter":
		if r.cl.at >= n {
			return nil
		}
		from, to := r.cl.at, r.cl.at
		if r.cl.marking {
			from, to = min(r.cl.mark, r.cl.at), max(r.cl.mark, r.cl.at)
		}
		r.cl.marking = false
		first, last := r.commits[from], r.commits[to]
		label := last.Short
		if from != to {
			label = first.Short + ".." + last.Short
		}
		return a.reopen(first.ID+"^", last.ID, label)
	}
	return nil
}

// reopen opens a new review of a range of the branch's commits in place of
// this one. Comments and seen hunks stay with the review.
func (a *App) reopen(base, head, label string) tea.Cmd {
	old := a.review
	target := old.target
	target.Base, target.Head, target.Fetch = base, head, ""
	next := newReview(target)
	next.stateKey = old.stateKey
	next.pull, next.viewer = old.pull, old.viewer
	next.reopened = label
	if label == "all commits" {
		next.target = old.target
		next.reopened = ""
	}
	a.review = next
	return a.openReview()
}

func (r *review) commitsLines(a *App, height int) []string {
	s := a.styles
	lines := []string{"", s.title.Render("  commits") + s.muted.Render("  oldest first")}
	if r.commits == nil {
		return append(lines, s.muted.Render("  reading the commits"))
	}
	header := len(lines)
	authorW := 0
	for _, c := range r.commits {
		authorW = max(authorW, lipgloss.Width(c.Author))
	}
	authorW = min(authorW, max(a.width/4, 8))
	for i, c := range r.commits {
		style := s.body
		inMark := r.cl.marking && i >= min(r.cl.mark, r.cl.at) && i <= max(r.cl.mark, r.cl.at)
		switch {
		case i == r.cl.at:
			style = s.cursor
		case inMark:
			style = s.selected
		}
		text := "  " + c.Short + "  " + cell(c.Author, authorW, false) + "  " + c.Subject
		lines = append(lines, a.fill(style.Render(clip(text, a.width)), style))
	}
	lines = append(lines, "", s.muted.Render("  ⏎ review this commit · V then ⏎ a run of them · a all of them · - back"))
	return scrollTo(lines, header+r.cl.at, height)
}

// --- map

// mapLines lists each path's functions by package, the path under the cursor
// in colour.
func (r *review) mapLines(a *App, height int) []string {
	s := a.styles
	lines := []string{"", s.title.Render("  map of the paths, by package")}
	paths := r.pathList()
	if len(paths) == 0 {
		return append(lines, s.muted.Render("  no paths yet"))
	}
	at := 0
	for i, p := range paths {
		style := s.muted
		if i == r.mp.at {
			style = s.accentBold
			at = len(lines)
		}
		lines = append(lines, style.Render(fmt.Sprintf("  path %d · %s", i+1, r.pathName(p))))
		byPkg := map[string][]string{}
		var order []string
		for _, row := range p.Rows {
			n := r.nodes[row.Node]
			if _, ok := byPkg[n.Package]; !ok {
				order = append(order, n.Package)
			}
			byPkg[n.Package] = append(byPkg[n.Package], n.Short+statusMark(n.Status))
		}
		pkgW := 0
		for _, pkg := range order {
			pkgW = max(pkgW, lipgloss.Width(pkg))
		}
		pkgW = min(pkgW, max(a.width/3, 8))
		for _, pkg := range order {
			text := "     " + cell(clipLeft(pkg, pkgW), pkgW, false) + "  " + strings.Join(byPkg[pkg], " › ")
			if i == r.mp.at {
				lines = append(lines, s.body.Render(clip(text, a.width)))
			} else {
				lines = append(lines, s.muted.Render(clip(text, a.width)))
			}
		}
	}
	lines = append(lines, "", s.muted.Render("  j k another path · ⏎ open it · - back"))
	return scrollTo(lines, at, height)
}

func (r *review) mapKey(a *App, cmd string) tea.Cmd {
	n := len(r.pathList())
	switch cmd {
	case "j", "down":
		r.mp.move(1, n)
	case "k", "up":
		r.mp.move(-1, n)
	case "enter":
		return r.openPath(a, r.mp.at, -1)
	}
	return nil
}
