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

const (
	threadsAll threadFilter = iota
	threadsOpen
	threadsResolved
)

func (f threadFilter) String() string {
	switch f {
	case threadsOpen:
		return "open"
	case threadsResolved:
		return "resolved"
	case threadsAll:
	}
	return "all"
}

// threadList is the threads screen: the thread under the cursor, the filter,
// and how far its conversation is scrolled.
type threadList struct {
	at     int
	filter threadFilter
	top    int
}

var threadKeys = []string{"j", "k", "down", "up", "gg", "G", "enter", "-", "esc", "q",
	"r", "x", "u", "f", "o", "ctrl+d", "ctrl+u"}

var threadBoxKeys = [][2]string{{"r", "reply"}, {"x", "resolve or reopen"}, {"ctrl+d ctrl+u", "scroll"}}

func (r *review) allThreads() []forge.Thread {
	if r.pull == nil {
		return nil
	}
	return r.pull.Threads
}

// shownThreads are the threads the filter lets through, open ones first.
func (r *review) shownThreads() []forge.Thread {
	var open, resolved []forge.Thread
	for _, t := range r.allThreads() {
		if t.Resolved {
			resolved = append(resolved, t)
		} else {
			open = append(open, t)
		}
	}
	switch r.threads.filter {
	case threadsOpen:
		return open
	case threadsResolved:
		return resolved
	case threadsAll:
	}
	return append(open, resolved...)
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
	case "f":
		r.threads.filter = (r.threads.filter + 1) % 3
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

// threadsLines draws the threads screen: the threads grouped open and
// resolved, beside the conversation of the one under the cursor.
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
	all := r.allThreads()
	open := 0
	for _, t := range all {
		if !t.Resolved {
			open++
		}
	}
	lines[1] += s.muted.Render(fmt.Sprintf("   %d open · %d resolved · showing %s", open, len(all)-open, r.threads.filter))
	lines = append(lines, "")
	threads := r.shownThreads()
	if len(threads) == 0 {
		msg := "  no review threads yet"
		if len(all) > 0 {
			msg = "  no " + r.threads.filter.String() + " threads: f shows the others"
		}
		return append(lines, s.muted.Render(msg))
	}
	r.threads.at = min(r.threads.at, len(threads)-1)
	w := a.width
	cols := split(w, 2, 2, 3)
	left, right := cols[0], cols[1]
	if w < narrowBelow {
		left, right = w, w
	}
	room := max(height-len(lines)-3, 6)
	list, cursorRow := r.threadRows(a, threads, left-4)
	list = scrollTo(list, cursorRow, room)
	t := threads[r.threads.at]
	talk := r.conversation(a, t, right-4)
	r.threads.top = min(r.threads.top, max(len(talk)-room, 0))
	talk = talk[r.threads.top:min(r.threads.top+room, len(talk))]
	listBox := a.render(box{title: "threads", tone: toneNeutral, rows: list}, left, boxPlain)
	talkBox := a.render(box{title: threadTitle(t), tone: threadTone(t), rows: talk, keys: threadBoxKeys}, right, boxFocused)
	lines = append(lines, a.besideOrStacked(w, listBox, talkBox)...)
	return append(lines, "", "  "+keyHints(s, [][2]string{
		{"j k", "move"}, {"⏎", "open at its line"}, {"r", "reply"}, {"x", "resolve or reopen"}, {"u", "undo"},
		{"f", "filter"}, {"ctrl+d ctrl+u", "scroll"}, {"o", "GitHub"}, {"-", "back"},
	}, " · "))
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
	var rows []string
	cursorRow := 0
	group := ""
	for i, t := range threads {
		g := "open"
		if t.Resolved {
			g = "resolved"
		}
		if g != group {
			n := 0
			for _, o := range threads[i:] {
				if o.Resolved == t.Resolved {
					n++
				}
			}
			if group != "" {
				rows = append(rows, "")
			}
			rows = append(rows, s.muted.Render(fmt.Sprintf("%s (%d)", g, n)))
			group = g
		}
		mark := "●"
		if t.Resolved {
			mark = "✓"
		}
		who := ""
		if len(t.Comments) > 0 {
			who = t.Comments[0].Author
		}
		extra := fmt.Sprintf("  %s · %d", who, len(t.Comments))
		if t.Outdated {
			extra += " · outdated"
		}
		if r.unsentReplies(t) > 0 {
			extra += " · ✎"
		}
		where := fmt.Sprintf("%s:%d", t.Path, t.Line)
		if t.Line == 0 {
			where = t.Path
		}
		where = clipLeft(where, max(w-2-len([]rune(extra)), 8))
		style := s.body
		if i == r.threads.at {
			style, cursorRow = s.cursor, len(rows)
		}
		rows = append(rows, a.fillTo(style.Render(mark+" "+where)+style.Foreground(s.p.Muted).Render(extra), style, w))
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
		rows = append(rows, s.accentBold.Render(c.Author)+s.muted.Render(" · "+c.CreatedAt.Format("Jan 2 15:04")))
		kind, body := splitKind(c.Body)
		if kind != "" {
			rows = append(rows, kindStyle(s, kind).Render(string(kind)))
		}
		rows = append(rows, wrapIn(s.body, body, w)...)
	}
	for _, c := range r.state.Comments {
		if c.Sent || threadOf(c.ReplyTo) != t.ID {
			continue
		}
		rows = append(rows, "", s.warn.Render("● you · reply · not sent: S sends it with the review"))
		rows = append(rows, wrapIn(s.body, c.Body, w)...)
	}
	return rows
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
