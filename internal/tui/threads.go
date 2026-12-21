package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
)

type threadFilter int

// The filters in the order f cycles them; the zero value, open, is where a
// review starts.
const (
	threadsOpen threadFilter = iota
	threadsOutdated
	threadsResolved
	threadsAll
	threadFilters
)

func (f threadFilter) String() string {
	switch f {
	case threadsOutdated:
		return "outdated"
	case threadsResolved:
		return "resolved"
	case threadsAll:
		return "all"
	case threadsOpen, threadFilters:
	}
	return "open"
}

// threadGroup is the group a thread is listed under: 0 open, 1 outdated
// and still open, 2 resolved.
func threadGroup(t forge.Thread) int {
	switch {
	case t.Resolved:
		return 2
	case t.Outdated:
		return 1
	}
	return 0
}

// threadList is the threads screen: the thread under the cursor, the filter,
// and how far its conversation is scrolled.
type threadList struct {
	at     int
	filter threadFilter
	top    int
}

var threadBoxKeys = [][2]string{{"⏎", "open line"}, {"r", "reply"}, {"x", "resolve"}, {"f", "filter"}, {"} {", "group"}, {"esc", "rail"}}

func (r *review) allThreads() []forge.Thread {
	if r.pull == nil {
		return nil
	}
	return r.pull.Threads
}

// shownThreads are the threads the filter lets through: open, then
// outdated, then resolved.
func (r *review) shownThreads() []forge.Thread {
	groups := make([][]forge.Thread, 3)
	for _, t := range r.allThreads() {
		g := threadGroup(t)
		groups[g] = append(groups[g], t)
	}
	switch r.threads.filter {
	case threadsOpen:
		return append(groups[0], groups[1]...)
	case threadsOutdated:
		return groups[1]
	case threadsResolved:
		return groups[2]
	case threadsAll, threadFilters:
	}
	return append(append(groups[0], groups[1]...), groups[2]...)
}

func (r *review) threadsKey(a *App, cmd string) tea.Cmd {
	threads := r.shownThreads()
	moved := r.threads.at
	switch cmd {
	case "j", "down":
		r.threads.move(1, len(threads))
	case "k", "up":
		r.threads.move(-1, len(threads))
	case "gg":
		r.threads.at = 0
	case "G":
		r.threads.at = max(len(threads)-1, 0)
	case "ctrl+d":
		r.threads.top += 10
	case "ctrl+u":
		r.threads.top = max(r.threads.top-10, 0)
	case "}", "{":
		r.threads.at = jumpGroup(groupStarts(len(threads), func(i int) int { return threadGroup(threads[i]) }), r.threads.at, cmd == "}")
	case "f":
		r.threads.filter = (r.threads.filter + 1) % threadFilters
		r.threads.at, r.threads.top = 0, 0
	case "o":
		if r.pull != nil && r.pull.URL != "" {
			return openURL(a, r.pull.URL)
		}
	case "u":
		return r.undoResolve(a)
	}
	if r.threads.at != moved {
		r.threads.top = 0
	}
	if r.threads.at >= len(threads) {
		return nil
	}
	if r.threads.at != moved || cmd == "f" {
		return r.showThreads(a)
	}
	t := threads[r.threads.at]
	switch cmd {
	case "enter":
		defer func() { r.wb.from = railThreads }()
		if t.Line == 0 {
			return tea.Sequence(r.openAtLine(a, t.Path, 1), func() tea.Msg {
				return noticeMsg("the thread is outdated: its line is gone, so the file opens at the top")
			})
		}
		return r.openAtLine(a, t.Path, t.Line)
	case "r":
		return r.reply(t)
	case "x":
		return r.resolve(a, t)
	}
	return nil
}

// followThread keeps the cursor on a thread that moved between the open and
// resolved groups, or out of the filter.
func (r *review) followThread(id string) {
	for i, t := range r.shownThreads() {
		if t.ID == id {
			r.threads.at, r.threads.top = i, 0
			return
		}
	}
}

func (l *threadList) move(by, n int) {
	l.at = max(0, min(l.at+by, n-1))
}

// showThreads loads the file of the thread under the cursor, so its line of
// code shows above the conversation.
func (r *review) showThreads(a *App) tea.Cmd {
	threads := r.shownThreads()
	if r.threads.at >= len(threads) || threads[r.threads.at].Line == 0 {
		return nil
	}
	return a.loadDiff(threads[r.threads.at].Path)
}

// renderThreadsPane is the threads pane: one box with the threads, grouped
// open and resolved, over the conversation of the one under the cursor; side
// by side when the rail is hidden and the window is wide.
func (r *review) renderThreadsPane(a *App, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	room := max(height-2, 1)
	inner := max(w-4, 8)
	b := box{title: "threads", tone: toneAttention, keys: keys}
	one := func(msg string) []string {
		return a.emptyBox(b.title, b.tone, w, height, state, keys, msg)
	}
	if r.target.Pull == nil {
		return one("Threads come with a pull request: trail '#123'.")
	}
	if r.pull == nil {
		if r.pullErr != nil {
			return one(errorText(r.pullErr))
		}
		return one("reading the pull request")
	}
	all := r.allThreads()
	var n [3]int
	for _, t := range all {
		n[threadGroup(t)]++
	}
	b.tag = fmt.Sprintf("%d open · %d outdated · %d resolved · %s", n[0], n[1], n[2], r.threads.filter)
	threads := r.shownThreads()
	if len(threads) == 0 {
		msg := "no review threads yet"
		if len(all) > 0 {
			msg = "no " + r.threads.filter.String() + " threads: f shows the others"
		}
		return one(msg)
	}
	r.threads.at = min(r.threads.at, len(threads)-1)
	t := threads[r.threads.at]
	if r.wb.railHidden && w >= narrowBelow {
		cols := split(inner, 3, 2, 3)
		list, cursorRow := r.threadRows(a, threads, cols[0])
		list = slicePreview(scrollTo(list, cursorRow, room), 0, room)
		talk := r.talk(a, t, cols[1], room-1)
		talk = append([]string{a.rule(threadTitle(t), cols[1])}, talk...)
		rule := s.border.Render(" │ ")
		b.rows = make([]string, room)
		for i := range room {
			b.rows[i] = cell(list[i], cols[0], false) + rule + talk[i]
		}
		return a.render(b, w, state)
	}
	listRoom := max((room-1)*2/5, 2)
	talkRoom := max(room-1-listRoom, 1)
	list, cursorRow := r.threadRows(a, threads, inner)
	b.rows = slicePreview(scrollTo(list, cursorRow, listRoom), 0, listRoom)
	b.rows = append(b.rows, a.rule(threadTitle(t), inner))
	b.rows = append(b.rows, r.talk(a, t, inner, talkRoom)...)
	return a.render(b, w, state)
}

// talk is the conversation of t, w wide, scrolled to fit room rows.
func (r *review) talk(a *App, t forge.Thread, w, room int) []string {
	talk := r.conversation(a, t, min(w, proseMax))
	r.threads.top = min(r.threads.top, max(len(talk)-room, 0))
	return slicePreview(talk, r.threads.top, room)
}

// rule is a line w wide that names what follows it: ─ name ───.
func (a *App) rule(name string, w int) string {
	s := a.styles
	label := s.title.Render(clip(name, max(w-4, 1)))
	return s.border.Render("─ ") + label + s.border.Render(" "+strings.Repeat("─", max(w-lipgloss.Width(label)-3, 0)))
}

func threadTitle(t forge.Thread) string {
	where := fmt.Sprintf("%s:%d", t.Path, t.Line)
	if t.Line == 0 {
		where = t.Path
	}
	state := "open"
	if t.Resolved {
		state = "resolved"
	}
	if t.Outdated {
		state += " · outdated"
	}
	return where + " · " + state
}

func threadTone(t forge.Thread) tone {
	if t.Resolved {
		return toneNeutral
	}
	return toneAttention
}

// threadRows are the list's rows under their group headers, and the row the
// cursor is on.
func (r *review) threadRows(a *App, threads []forge.Thread, w int) ([]string, int) {
	s := a.styles
	icons := [3][2]string{{"●", "open"}, {"◌", "outdated"}, {"✓", "resolved"}}
	var rows []string
	cursorRow := 0
	group := -1
	for i, t := range threads {
		g := threadGroup(t)
		if g != group {
			n := 0
			for _, o := range threads[i:] {
				if threadGroup(o) == g {
					n++
				}
			}
			if group >= 0 {
				rows = append(rows, "")
			}
			rows = append(rows, sectionHeader(s, icons[g][0], icons[g][1], fmt.Sprint(n), w))
			group = g
		}
		mark := icons[g][0]
		who := ""
		if len(t.Comments) > 0 {
			who = t.Comments[0].Author
		}
		extra := fmt.Sprintf("  %s · %d", who, len(t.Comments))
		if r.unsentReplies(t) > 0 {
			extra += " · ✎"
		}
		where := fmt.Sprintf("%s:%d", t.Path, t.Line)
		if t.Line == 0 {
			where = t.Path
		}
		where = clipLeft(where, max(w-4-len([]rune(extra)), 8))
		style, lead := s.body, "  "
		if i == r.threads.at {
			style, lead, cursorRow = s.cursor, "▸ ", len(rows)
		}
		rows = append(rows, a.fillTo(style.Render(lead+mark+" "+where)+style.Foreground(s.p.Muted).Render(extra), style, w))
	}
	return rows, cursorRow
}

// unsentReplies counts the reviewer's replies to t waiting for the review.
func (r *review) unsentReplies(t forge.Thread) int {
	n := 0
	for _, c := range r.state.Comments {
		if !c.Sent && threadOf(c.ReplyTo) == t.ID {
			n++
		}
	}
	return n
}

// threadOf is the thread id in a comment's ReplyTo, "thread:comment".
func threadOf(replyTo string) string {
	id, _, _ := strings.Cut(replyTo, ":")
	return id
}

// conversation is a thread's line of code, its comments and the reviewer's
// replies not sent yet.
func (r *review) conversation(a *App, t forge.Thread, w int) []string {
	s := a.styles
	rows := []string{}
	if d := r.diffs[t.Path]; d != nil && t.Line > 0 && t.Line <= len(d.newText) {
		rows = append(rows, s.muted.Render(fmt.Sprintf("%4d  ", t.Line))+s.body.Render(clip(expand(d.newText[t.Line-1]), w-6)), "")
	}
	for i, c := range t.Comments {
		if i > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, commentRows(s, c, w)...)
	}
	for _, c := range r.state.Comments {
		if c.Sent || threadOf(c.ReplyTo) != t.ID {
			continue
		}
		rows = append(rows, "", s.warn.Render("● you · reply · not sent: S sends it with the review"))
		rows = append(rows, s.markdown(c.Body, w)...)
	}
	return rows
}

// commentRows are one GitHub comment: its author and time, its kind when it
// has one, and its body rendered as Markdown, w wide.
func commentRows(s styles, c forge.Comment, w int) []string {
	rows := []string{s.accentBold.Render(c.Author) + s.muted.Render(" · "+c.CreatedAt.Local().Format("Jan 2 15:04"))}
	kind, body := splitKind(c.Body)
	if kind != "" {
		rows = append(rows, kindStyle(s, kind).Render(string(kind)))
	}
	return append(rows, s.markdown(body, w)...)
}

// splitKind reads the kind a comment's body starts with, as commentBody
// writes it: "**nit**: text".
func splitKind(body string) (store.CommentKind, string) {
	for _, k := range commentKinds {
		for _, prefix := range []string{"**" + string(k) + "**:", "**" + string(k) + ":**"} {
			if rest, ok := strings.CutPrefix(body, prefix); ok {
				return k, strings.TrimSpace(rest)
			}
		}
	}
	return "", body
}

func kindStyle(s styles, k store.CommentKind) lipgloss.Style {
	switch k {
	case store.KindBlocking:
		return s.danger.Bold(true)
	case store.KindQuestion:
		return s.warn.Bold(true)
	case store.KindNit, store.KindNote:
	}
	return s.muted.Bold(true)
}

// undoResolve flips back the thread x last resolved or reopened.
func (r *review) undoResolve(a *App) tea.Cmd {
	if r.lastResolved == nil || r.pull == nil {
		a.notice = "nothing to undo"
		return nil
	}
	last := *r.lastResolved
	r.lastResolved = nil
	return r.setResolved(a, last.thread, last.where, !last.resolved, true)
}
