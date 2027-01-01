package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/reviewing"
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

// threadList is the threads screen: the thread under the cursor, the filter,
// how far its conversation is scrolled, and the cursor inside it.
type threadList struct {
	at     int
	filter threadFilter
	top    int
	talk   talkCursor
}

// talkCursor is a line of a conversation, once l moves into it: the comment
// it is on answers Y and r, and V selects lines from anchor to it.
type talkCursor struct {
	on        bool
	row       int
	selecting bool
	anchor    int
	// w is the width the conversation was last drawn at, so keys count the
	// same lines the reviewer sees.
	w int
}

// selected are the first and last selected rows.
func (c talkCursor) selected() (int, int) {
	return min(c.anchor, c.row), max(c.anchor, c.row)
}

// talkRow is one line of a conversation and the comment it belongs to, by
// its index in the thread, or -1 for gaps and drafts.
type talkRow struct {
	text    string
	comment int
}

var (
	threadBoxKeys = [][2]string{{"⏎", "open line"}, {"l", "read"}, {"r", "reply"}, {"x", "resolve"}, {"f", "filter"}, {"} {", "group"}, {"esc", "rail"}}
	talkKeys      = [][2]string{{"j k", "line"}, {"V", "select"}, {"y", "copy"}, {"Y", "link"}, {"r", "reply"}, {"esc", "list"}}
)

func (r *review) threadsBoxKeys() [][2]string {
	if r.threads.talk.on {
		return talkKeys
	}
	return threadBoxKeys
}

func (r *review) allThreads() []forge.Thread {
	if r.Pull == nil {
		return nil
	}
	return r.Pull.Threads
}

// shownThreads are the threads the filter lets through: waiting on the
// reviewer, on somebody else, then resolved.
func (r *review) shownThreads() []forge.Thread {
	groups := make([][]forge.Thread, 3)
	for _, t := range r.allThreads() {
		if r.threads.filter == threadsAll || r.threads.filter == filterOf(t) || r.threads.filter == threadsOpen && !t.Resolved {
			g := r.threadGroup(t)
			groups[g] = append(groups[g], t)
		}
	}
	return append(append(groups[0], groups[1]...), groups[2]...)
}

func (r *review) threadGroup(t forge.Thread) int { return reviewing.ThreadGroup(t, r.viewer) }

// filterOf is the narrowest filter that shows t.
func filterOf(t forge.Thread) threadFilter {
	switch {
	case t.Resolved:
		return threadsResolved
	case t.Outdated:
		return threadsOutdated
	}
	return threadsOpen
}

func (r *review) threadsKey(a *App, cmd string) tea.Cmd {
	threads := r.shownThreads()
	if r.threads.talk.on && r.threads.at < len(threads) {
		if c, ok := r.talkKey(a, threads[r.threads.at], cmd); ok {
			return c
		}
	}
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
		r.threads.at = jumpGroup(groupStarts(len(threads), func(i int) int { return r.threadGroup(threads[i]) }), r.threads.at, cmd == "}")
	case "f":
		r.threads.filter = (r.threads.filter + 1) % threadFilters
		r.threads.at, r.threads.top = 0, 0
	case "o":
		if r.Pull != nil && r.Pull.URL != "" {
			return openURL(a, r.Pull.URL)
		}
	case "u":
		return r.undoResolve(a)
	}
	if r.threads.at != moved {
		r.threads.top = 0
		r.threads.talk = talkCursor{}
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
				return warningMsg("the thread is outdated: its line is gone, so the file opens at the top")
			})
		}
		return r.openAtLine(a, t.Path, t.Line)
	case "l", "right":
		r.threads.talk = talkCursor{on: true, row: firstComment(r.talkRows(a, t, r.talkWidth()))}
		return nil
	case "Y", "gY":
		if len(t.Comments) > 0 {
			return copyLink(a, t.Comments[0], cmd == "gY")
		}
	case "r":
		return r.reply(t, "")
	case "x":
		return r.resolve(a, t)
	case "i":
		return r.openAskAbout(a, threadAskContext(t))
	}
	return nil
}

// talkKey answers the keys that work inside a conversation; ok is false for
// the rest, which the list answers.
func (r *review) talkKey(a *App, t forge.Thread, cmd string) (tea.Cmd, bool) {
	c := &r.threads.talk
	rows := r.talkRows(a, t, r.talkWidth())
	last := max(len(rows)-1, 0)
	switch cmd {
	case "j", "down":
		c.row = min(c.row+1, last)
	case "k", "up":
		c.row = max(c.row-1, 0)
	case "ctrl+d":
		c.row = min(c.row+10, last)
	case "ctrl+u":
		c.row = max(c.row-10, 0)
	case "gg":
		c.row = 0
	case "G":
		c.row = last
	case "V":
		c.selecting, c.anchor = !c.selecting, c.row
	case "y":
		if c.selecting {
			lines := a.diagrams.selectedText(rows, *c)
			c.selecting = false
			return copyText(a, strings.Join(lines, "\n"), count(len(lines), "line")), true
		}
		if com, ok := commentAt(t, rows, c.row); ok {
			return copyText(a, com.Body, com.Author+"'s comment"), true
		}
	case "Y", "gY":
		if com, ok := commentAt(t, rows, c.row); ok {
			return copyLink(a, com, cmd == "gY"), true
		}
	case "enter":
		if com, ok := commentAt(t, rows, c.row); ok && com.URL != "" {
			return openURL(a, com.URL), true
		}
	case "r", "c":
		quote := ""
		if c.selecting {
			quote = quoted(a.diagrams.selectedText(rows, *c))
			c.selecting = false
		}
		switch {
		case r.target.Discussion == nil && cmd == "c":
			return nil, false
		case r.target.Discussion == nil:
			return r.reply(t, quote), true
		case cmd == "c":
			return r.discussionComment(a, quote), true
		}
		com, _ := commentAt(t, rows, c.row)
		return r.discussionReply(a, t, com, quote), true
	default:
		return nil, false
	}
	return nil, true
}

// leaveTalk steps out of a conversation: a selection first, then the
// conversation itself. It reports whether there was anything to leave.
func (r *review) leaveTalk() bool {
	switch {
	case r.threads.talk.selecting:
		r.threads.talk.selecting = false
	case r.threads.talk.on:
		r.threads.talk = talkCursor{}
	default:
		return false
	}
	return true
}

func (r *review) talkWidth() int {
	if r.threads.talk.w > 0 {
		return r.threads.talk.w
	}
	return proseMax
}

func firstComment(rows []talkRow) int {
	for i, row := range rows {
		if row.comment >= 0 {
			return i
		}
	}
	return 0
}

func commentAt(t forge.Thread, rows []talkRow, row int) (forge.Comment, bool) {
	if row < 0 || row >= len(rows) {
		return forge.Comment{}, false
	}
	i := rows[row].comment
	if i < 0 {
		for j := row; j >= 0 && i < 0; j-- {
			i = rows[j].comment
		}
	}
	if i < 0 || i >= len(t.Comments) {
		return forge.Comment{}, false
	}
	return t.Comments[i], true
}

// selectedText is the plain text of the selected rows, without trailing
// spaces. A picture's rows are its Mermaid source, once.
func (d *diagrams) selectedText(rows []talkRow, c talkCursor) []string {
	from, to := c.selected()
	var out []string
	last := uint32(0)
	for i := from; i <= to && i < len(rows); i++ {
		id, _ := imageOn(rows[i].text)
		repeated := id != 0 && id == last
		last = id
		if repeated {
			continue
		}
		if src, ok := d.sources[id]; ok {
			out = append(out, "```mermaid")
			out = append(out, strings.Split(strings.TrimRight(src, "\n"), "\n")...)
			out = append(out, "```")
			continue
		}
		out = append(out, strings.TrimRight(ansi.Strip(rows[i].text), " "))
	}
	return out
}

func quoted(lines []string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(strings.TrimRight("> "+l, " ") + "\n")
	}
	return b.String() + "\n"
}

func copyLink(a *App, c forge.Comment, asMarkdown bool) tea.Cmd {
	if c.URL == "" {
		a.warn("GitHub gave this comment no link")
		return nil
	}
	if asMarkdown {
		return copyText(a, fmt.Sprintf("[%s's comment](%s)", c.Author, c.URL), c.Author+"'s link as markdown")
	}
	return copyText(a, c.URL, c.Author+"'s link")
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
	if r.Pull == nil {
		if r.pullErr != nil {
			return a.messageBox(b, w, height, state, s.failed(errorText(r.pullErr)))
		}
		return one("reading the pull request")
	}
	all := r.allThreads()
	n := map[threadFilter]int{}
	for _, t := range all {
		n[filterOf(t)]++
	}
	b.tag = fmt.Sprintf("%d open · %d outdated · %d resolved · %s", n[threadsOpen], n[threadsOutdated], n[threadsResolved], r.threads.filter)
	if c := r.threads.talk; c.on && c.selecting {
		from, to := c.selected()
		b.tag = count(to-from+1, "line") + " selected · y copies · r quotes"
	}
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
		list = slicePreview(a.scrollList("threads", list, cursorRow, room), 0, room)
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
	b.rows = slicePreview(a.scrollList("threads", list, cursorRow, listRoom), 0, listRoom)
	b.rows = append(b.rows, a.rule(threadTitle(t), inner))
	b.rows = append(b.rows, r.talk(a, t, inner, talkRoom)...)
	return a.render(b, w, state)
}

// talk is the conversation of t, w wide, scrolled to fit room rows. Inside
// it, a gutter marks the cursor's line and the selected ones.
func (r *review) talk(a *App, t forge.Thread, w, room int) []string {
	out := r.talkLines(a, t, w, room)
	a.mark(target{pane: onTalk, row: -1}, out)
	return out
}

func (r *review) talkLines(a *App, t forge.Thread, w, room int) []string {
	c := &r.threads.talk
	if !c.on {
		talk := r.conversation(a, t, w)
		code := len(r.codeLine(a, t, w))
		for i := code; i < len(talk); i++ {
			a.mark(target{pane: onTalk, row: i - code}, talk[i:i+1])
		}
		r.threads.top = min(r.threads.top, max(len(talk)-room, 0))
		return slicePreview(talk, r.threads.top, room)
	}
	s := a.styles
	c.w = w - 2
	rows := r.talkRows(a, t, c.w)
	c.row = max(0, min(c.row, len(rows)-1))
	switch {
	case c.row < r.threads.top:
		r.threads.top = c.row
	case c.row >= r.threads.top+room:
		r.threads.top = c.row - room + 1
	}
	from, to := c.selected()
	code := r.codeLine(a, t, c.w)
	out := make([]string, 0, len(code)+len(rows))
	for _, l := range code {
		out = append(out, "  "+l)
	}
	top := len(out)
	for i, row := range rows {
		mark := "  "
		switch {
		case c.selecting && i >= from && i <= to:
			mark = s.warn.Render("▌ ")
		case i == c.row:
			mark = s.accentBold.Render("▸ ")
		}
		out = append(out, mark+row.text)
		a.mark(target{pane: onTalk, row: i}, out[len(out)-1:])
	}
	if r.threads.top == 0 && c.row+top < room {
		return slicePreview(out, 0, room)
	}
	return slicePreview(out[top:], r.threads.top, room)
}

// rule is a line w wide that names what follows it: ─ name ───.
func (a *App) rule(name string, w int) string {
	s := a.styles
	if s.page {
		return kindRule.row(s.title.Render(name))
	}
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
	icons := [3][2]string{{"●", "waiting on you"}, {"○", "waiting on them"}, {"✓", "resolved"}}
	var rows []string
	cursorRow := 0
	group := -1
	for i, t := range threads {
		g := r.threadGroup(t)
		if g != group {
			n := 0
			for _, o := range threads[i:] {
				if r.threadGroup(o) == g {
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
		if t.Outdated && !t.Resolved {
			mark = "◌"
			extra += " · outdated"
		}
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
		a.mark(target{pane: "threads", row: i}, rows[len(rows)-1:])
	}
	return rows, cursorRow
}

// unsentReplies counts the reviewer's replies to t waiting for the review.
func (r *review) unsentReplies(t forge.Thread) int {
	n := 0
	for _, c := range r.State.Comments {
		if !c.Sent && reviewing.ThreadOf(c.ReplyTo) == t.ID {
			n++
		}
	}
	return n
}

// conversation is a thread's line of code, its comments and the reviewer's
// replies not sent yet.
func (r *review) conversation(a *App, t forge.Thread, w int) []string {
	out := r.codeLine(a, t, w)
	for _, row := range r.talkRows(a, t, w) {
		out = append(out, row.text)
	}
	return out
}

// codeLine is the thread's line of code and a gap, once its file has loaded.
// It sits above the conversation's rows, so its arrival doesn't move the
// cursor among them.
func (r *review) codeLine(a *App, t forge.Thread, w int) []string {
	d := r.diffs[t.Path]
	if d == nil || t.Line <= 0 || t.Line > len(d.newText) {
		return nil
	}
	s := a.styles
	return []string{s.muted.Render(fmt.Sprintf("%4d  ", t.Line)) + s.body.Render(clip(expand(d.newText[t.Line-1]), w-6)), ""}
}

func (r *review) talkRows(a *App, t forge.Thread, w int) []talkRow {
	s := a.styles
	var rows []talkRow
	add := func(comment int, texts ...string) {
		for _, text := range texts {
			rows = append(rows, talkRow{text: text, comment: comment})
		}
	}
	for i, c := range t.Comments {
		if i > 0 {
			add(-1, "")
		}
		add(i, commentRows(s, c, w, r.fresh(t, c))...)
	}
	for _, c := range r.State.Comments {
		if c.Sent || reviewing.ThreadOf(c.ReplyTo) != t.ID {
			continue
		}
		says := "● you · reply · not sent: S sends it with the review"
		if c.Suggested {
			says = suggestedDraft
		}
		add(-1, "", s.warn.Render(says))
		add(-1, s.markdown(c.Body, w)...)
	}
	return rows
}

// commentRows are one GitHub comment: its author and time, its kind when it
// has one, and its body rendered as Markdown, w wide. fresh marks one the
// reviewer hadn't read.
func commentRows(s styles, c forge.Comment, w int, fresh bool) []string {
	head := s.accentBold.Render(c.Author) + s.muted.Render(" · "+c.CreatedAt.Local().Format("Jan 2 15:04"))
	if c.Edited {
		head += s.muted.Render(" · edited")
	}
	if fresh {
		head += s.warn.Render(" · new")
	}
	switch {
	case c.Deleted:
		return []string{s.muted.Render("a deleted comment")}
	case c.Minimized:
		return []string{head, s.muted.Render("hidden on GitHub: o opens it there")}
	}
	rows := []string{head}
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
	if r.lastResolved == nil || r.Pull == nil {
		a.warn("nothing to undo")
		return nil
	}
	last := *r.lastResolved
	r.lastResolved = nil
	return r.setResolved(a, last.thread, last.where, !last.resolved, true)
}
