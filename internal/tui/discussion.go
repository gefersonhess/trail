package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// DiscussionRef is a GitHub discussion on a host (ADR 0026).
type DiscussionRef struct {
	Host   string
	Repo   string
	Number int
}

// discussionView is where the reviewer is in a discussion: the rail's
// cursor, whether the rail is hidden, how far the body is scrolled, and the
// threads they had read when it opened, so the rail's groups stay put while
// reading moves threads from new to read.
type discussionView struct {
	focus        discFocus
	cursor       int
	railHidden   bool
	threadHidden bool
	// split is the body's share, in percent, of the columns the body and
	// the thread share; 0 is defaultSplit.
	split   int
	bodyTop int
	// body is the line cursor in the body while it has the keys, and what
	// V selects there.
	body       talkCursor
	readAtOpen map[string]string
}

// discFocus is the box with the keys. In the thread, the conversation's
// cursor is on as well.
type discFocus int

const (
	discFocusUnset discFocus = iota
	discFocusRail
	discFocusBody
	discFocusThread
)

type discItemKind int

const (
	discUnset discItemKind = iota
	discOverview
	discThread
	discSend
)

type discItem struct {
	kind   discItemKind
	thread int
}

type (
	discussionMsg struct {
		// stateErr is why the saved review state is missing.
		stateErr error
		d        forge.Discussion
		viewer   string
		state    store.ReviewState
		loaded   bool
		err      error
	}
	answerMarkedMsg   struct{ err error }
	discussionSentMsg struct {
		sent []string
		err  error
	}
)

// discussionWide is the narrowest window that shows the body and the thread
// side by side beside the rail; below it the thread takes the body's place.
const discussionWide = 130

const suggestedDraft = "● the agent's suggestion · e makes it yours to send"

// The body's share of the body and thread columns: < and > move it by
// splitStep, between splitMin and splitMax.
const (
	defaultSplit = 40
	splitMin     = 20
	splitMax     = 80
	splitStep    = 5
)

var (
	discussionKeys = [][2]string{{"j k", "thread"}, {"]n", "next new"}, {"l", "read"}, {"r", "reply"}, {"c", "comment"}, {"S", "send"}}
	discBodyKeys   = [][2]string{{"j k", "line"}, {"V", "select"}, {"y", "copy"}, {"c", "comment"}, {"tab", "thread"}, {"esc", "rail"}}
)

func (a *App) openDiscussion() tea.Cmd {
	r := a.review
	ref := *r.target.Discussion
	var gh *forge.Client
	if a.opts.Forge != nil {
		gh = a.opts.Forge(ref.Host)
	}
	return a.do(func(ctx context.Context) tea.Msg {
		msg := discussionMsg{}
		if a.opts.Store != nil && !r.discLoaded {
			state, err := a.opts.Store.ReviewState(ctx, r.stateKey)
			if err != nil {
				msg.stateErr = err
			}
			msg.state, msg.loaded = state, true
		}
		if gh == nil {
			msg.err = errors.New(noGitHub(ref.Host))
			return msg
		}
		msg.d, msg.viewer, msg.err = gh.Discussion(ctx, ref.Repo, ref.Number)
		return msg
	})
}

func (r *review) updateDiscussion(a *App, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case discussionMsg:
		if msg.loaded {
			r.State, r.discLoaded = msg.state, true
		}
		if msg.stateErr != nil {
			r.leaveUnread(a, msg.stateErr)
		}
		if msg.err != nil {
			r.discErr = msg.err
			a.fail("read the discussion", msg.err)
			return nil
		}
		r.disc, r.viewer, r.discErr = &msg.d, msg.viewer, nil
		if r.dv.readAtOpen == nil {
			r.dv.readAtOpen = maps.Clone(r.State.Read)
			if r.dv.readAtOpen == nil {
				r.dv.readAtOpen = map[string]string{}
			}
			if i := slices.IndexFunc(r.discItems(), func(it discItem) bool { return it.kind == discThread }); i >= 0 {
				r.dv.cursor = i
			}
		}
		return r.markShownRead(a)
	case answerMarkedMsg:
		if msg.err != nil {
			a.fail("change the answer", msg.err)
			return nil
		}
		return a.openDiscussion()
	case discussionSentMsg:
		r.sending = false
		reviewing.MarkSent(r.State.Comments, msg.sent...)
		switch {
		case msg.err != nil:
			what := "post the comment"
			if len(msg.sent) > 0 {
				what = "post them all: only " + count(len(msg.sent), "comment") + " went out"
			}
			a.fail(what, msg.err)
		default:
			a.done("posted " + count(len(msg.sent), "comment"))
		}
		return tea.Batch(a.save(), a.openDiscussion())
	}
	return nil
}

// discItems are the rail's rows: the overview, the threads with comments
// the reviewer hadn't read when the discussion opened, the rest, and send.
func (r *review) discItems() []discItem {
	items := []discItem{{kind: discOverview}}
	if r.disc == nil {
		return items
	}
	var fresh, read []discItem
	for i, t := range r.disc.Threads {
		if r.unreadIn(t, r.dv.readAtOpen) > 0 {
			fresh = append(fresh, discItem{kind: discThread, thread: i})
		} else {
			read = append(read, discItem{kind: discThread, thread: i})
		}
	}
	items = append(items, fresh...)
	items = append(items, read...)
	return append(items, discItem{kind: discSend})
}

// unreadIn counts the comments of t by others after the one read names.
func (r *review) unreadIn(t forge.Thread, read map[string]string) int {
	last := read[t.ID]
	at := slices.IndexFunc(t.Comments, func(c forge.Comment) bool { return c.NodeID == last })
	n := 0
	for i, c := range t.Comments {
		if i > at && c.Author != r.viewer && !c.Deleted {
			n++
		}
	}
	return n
}

// shownThread is the thread the right column shows: the one under the
// cursor, or on the overview the first with new comments, or the first.
func (r *review) shownThread() (forge.Thread, bool) {
	if r.disc == nil || len(r.disc.Threads) == 0 {
		return forge.Thread{}, false
	}
	items := r.discItems()
	r.dv.cursor = max(0, min(r.dv.cursor, len(items)-1))
	if it := items[r.dv.cursor]; it.kind == discThread {
		return r.disc.Threads[it.thread], true
	}
	for _, it := range items {
		if it.kind == discThread {
			return r.disc.Threads[it.thread], true
		}
	}
	return forge.Thread{}, false
}

// markShownRead marks the shown thread read up to its last comment.
func (r *review) markShownRead(a *App) tea.Cmd {
	t, ok := r.shownThread()
	if !ok || len(t.Comments) == 0 {
		return nil
	}
	last := t.Comments[len(t.Comments)-1].NodeID
	if r.State.Read[t.ID] == last {
		return nil
	}
	if r.State.Read == nil {
		r.State.Read = map[string]string{}
	}
	r.State.Read[t.ID] = last
	return a.save()
}

func (r *review) discussionKey(a *App, msg tea.KeyMsg) (tea.Cmd, bool) {
	if r.popup != nil {
		return r.popupKey(a, msg), true
	}
	cmd, _, done := a.keys.feed(msg.String(), discussionMap.commands(), false)
	if !done {
		return nil, true
	}
	if cmd == "" {
		return nil, false
	}
	if cmd == "tab" || cmd == "shift+tab" {
		r.cycleFocus(a, cmd == "tab")
		return nil, true
	}
	if r.focusOf() == discFocusBody {
		if c, ok := r.bodyKey(a, cmd); ok {
			return c, true
		}
	}
	if r.threads.talk.on {
		if t, ok := r.shownThread(); ok {
			if c, ok := r.talkKey(a, t, cmd); ok {
				return c, true
			}
		}
		if cmd == "h" || cmd == "left" {
			r.threads.talk = talkCursor{}
			r.dv.focus = discFocusRail
			return nil, true
		}
	}
	items := r.discItems()
	moved := r.dv.cursor
	switch cmd {
	case "j", "down":
		r.dv.cursor = min(r.dv.cursor+1, len(items)-1)
	case "k", "up":
		r.dv.cursor = max(r.dv.cursor-1, 0)
	case "gg":
		r.dv.cursor = 0
	case "G":
		r.dv.cursor = len(items) - 1
	case "]n":
		r.nextNew(items)
	case "ctrl+d":
		r.dv.bodyTop += 8
	case "ctrl+u":
		r.dv.bodyTop = max(r.dv.bodyTop-8, 0)
	case "\\":
		r.dv.railHidden = !r.dv.railHidden
	case "|":
		r.dv.threadHidden = !r.dv.threadHidden
		if r.dv.threadHidden && r.focusOf() == discFocusThread {
			r.threads.talk = talkCursor{}
			r.dv.focus = discFocusRail
		}
	case "<":
		r.dv.split = max(r.bodyShare()-splitStep, splitMin)
	case ">":
		r.dv.split = min(r.bodyShare()+splitStep, splitMax)
	case "=":
		r.dv.split = 0
	case "l", "right", "enter":
		switch items[r.dv.cursor].kind {
		case discSend:
			return r.sendDiscussion(a), true
		case discOverview:
			r.dv.focus = discFocusBody
		case discThread, discUnset:
			r.enterThread(a)
		}
	case "r":
		if t, ok := r.shownThread(); ok && len(t.Comments) > 0 {
			return r.discussionReply(a, t, t.Comments[0], ""), true
		}
	case "c":
		return r.discussionComment(a, ""), true
	case "e":
		r.editDiscussionDraft(a)
	case "x":
		return r.markAnswer(a), true
	case "S":
		return r.sendDiscussion(a), true
	case "o":
		if r.disc != nil {
			return openURL(a, r.disc.URL), true
		}
	case "Y", "gY":
		if r.disc != nil {
			if cmd == "gY" {
				return copyText(a, fmt.Sprintf("[%s](%s)", r.disc.Title, r.disc.URL), "the discussion's link as markdown"), true
			}
			return copyText(a, r.disc.URL, "the discussion's link"), true
		}
	case "R":
		return a.openDiscussion(), true
	}
	if r.dv.cursor != moved {
		r.threads.top = 0
		r.threads.talk = talkCursor{}
		return r.markShownRead(a), true
	}
	return nil, true
}

// focusOf is the box with the keys.
func (r *review) focusOf() discFocus {
	switch {
	case r.threads.talk.on:
		return discFocusThread
	case r.dv.focus == discFocusBody:
		return discFocusBody
	}
	return discFocusRail
}

func (r *review) enterThread(a *App) {
	t, ok := r.shownThread()
	if !ok {
		return
	}
	r.dv.threadHidden = false
	r.dv.focus = discFocusThread
	r.threads.talk = talkCursor{on: true, row: firstComment(r.talkRows(a, t, r.talkWidth()))}
	r.threads.top = 0
}

// cycleFocus moves the keys to the next box, rail, body, then the thread
// when there is one, or back the other way.
func (r *review) cycleFocus(a *App, forward bool) {
	order := []discFocus{discFocusRail, discFocusBody}
	if _, ok := r.shownThread(); ok && !r.dv.threadHidden {
		order = append(order, discFocusThread)
	}
	at := slices.Index(order, r.focusOf())
	step := 1
	if !forward {
		step = len(order) - 1
	}
	next := order[(at+step)%len(order)]
	r.threads.talk = talkCursor{}
	r.dv.focus = next
	if next == discFocusThread {
		r.enterThread(a)
	}
}

// bodyKey moves the body's line cursor while the body has the keys, and
// selects, copies and quotes its lines; ok is false for keys it leaves to
// the rail's.
func (r *review) bodyKey(a *App, cmd string) (tea.Cmd, bool) {
	c := &r.dv.body
	rows := r.bodyRows(a, r.bodyWidth())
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
		if !c.selecting {
			return copyText(a, r.disc.Body, "the discussion's body"), true
		}
		lines := a.diagrams.bodySelection(rows, *c)
		c.selecting = false
		return copyText(a, strings.Join(lines, "\n"), count(len(lines), "line")), true
	case "c":
		quote := ""
		if c.selecting {
			quote = quoted(a.diagrams.bodySelection(rows, *c))
			c.selecting = false
		}
		return r.discussionComment(a, quote), true
	case "h", "left":
		r.dv.body.selecting = false
		r.dv.focus = discFocusRail
	case "l", "right":
		r.dv.body.selecting = false
		r.enterThread(a)
	default:
		return nil, false
	}
	return nil, true
}

// bodyShare is the body's share, in percent, of the columns it shares
// with the thread.
func (r *review) bodyShare() int {
	if r.dv.split > 0 {
		return r.dv.split
	}
	return defaultSplit
}

// splitBody is the body's width when it and the thread share w columns,
// one apart, keeping each at least a box's width.
func (r *review) splitBody(w int) int {
	const least = 20
	return max(min(w*r.bodyShare()/100, w-1-least), least)
}

func (r *review) bodyWidth() int {
	if r.dv.body.w > 0 {
		return r.dv.body.w
	}
	return proseMax
}

// bodySelection is the plain text of the body's selected rows.
func (d *diagrams) bodySelection(rows []string, c talkCursor) []string {
	talk := make([]talkRow, len(rows))
	for i, row := range rows {
		talk[i] = talkRow{text: row, comment: -1}
	}
	return d.selectedText(talk, c)
}

// nextNew moves to the next thread with comments still unread, after the
// cursor and around.
func (r *review) nextNew(items []discItem) {
	for step := 1; step <= len(items); step++ {
		i := (r.dv.cursor + step) % len(items)
		if it := items[i]; it.kind == discThread && r.unreadIn(r.disc.Threads[it.thread], r.State.Read) > 0 {
			r.dv.cursor = i
			return
		}
	}
}

// discussionPane names what has the keys, for the status line.
func (r *review) discussionPane() pane {
	switch r.focusOf() {
	case discFocusThread:
		return pane{name: "thread", keys: talkKeys}
	case discFocusBody:
		return pane{name: "body", keys: discBodyKeys}
	case discFocusRail, discFocusUnset:
	}
	return pane{name: "discussion", keys: discussionKeys}
}

// discussionBack leaves the thread for the rail; at the rail it leaves the
// key to the app.
func (r *review) discussionBack() bool {
	if r.focusOf() == discFocusBody {
		if r.dv.body.selecting {
			r.dv.body.selecting = false
		} else {
			r.dv.focus = discFocusRail
		}
		return true
	}
	if r.leaveTalk() {
		if !r.threads.talk.on {
			r.dv.focus = discFocusRail
		}
		return true
	}
	return false
}

func (r *review) locked(a *App) bool {
	if r.disc != nil && r.disc.Locked {
		a.warn("the discussion is locked: GitHub takes no new comments on it")
		return true
	}
	return false
}

// discussionReply opens the comment box on a reply to c in t. GitHub nests
// replies one level, so a reply to a reply goes under the thread's first
// comment and starts by naming whom it answers.
func (r *review) discussionReply(a *App, t forge.Thread, c forge.Comment, quote string) tea.Cmd {
	if r.locked(a) || len(t.Comments) == 0 {
		return nil
	}
	text := quote
	if c.NodeID != t.Comments[0].NodeID {
		text = "@" + c.Author + " " + quote
	}
	draft := store.Comment{ID: reviewing.NewCommentID(), Kind: store.KindNote, ReplyTo: t.ID + ":" + c.NodeID, Created: time.Now()}
	r.openCompose("reply · "+threadName(t), draft, -1, text)
	return nil
}

// discussionComment opens the comment box on a new top-level comment.
func (r *review) discussionComment(a *App, quote string) tea.Cmd {
	if r.locked(a) || r.disc == nil {
		return nil
	}
	draft := store.Comment{ID: reviewing.NewCommentID(), Kind: store.KindNote, Created: time.Now()}
	r.openCompose(fmt.Sprintf("comment · ¶%d %s", r.disc.Number, r.disc.Title), draft, -1, quote)
	return nil
}

// editDiscussionDraft opens the last draft in the thread under the cursor, or
// of a top-level comment on the overview.
func (r *review) editDiscussionDraft(a *App) {
	thread := ""
	if t, ok := r.shownThread(); ok && (r.threads.talk.on || r.discItems()[r.dv.cursor].kind == discThread) {
		thread = t.ID
	}
	for i, c := range slices.Backward(r.State.Comments) {
		if !c.Sent && parentOf(c) == thread {
			r.openCompose("your draft", c, i, c.Body)
			return
		}
	}
	a.warn("no draft of yours here")
}

// markAnswer makes the shown thread's first comment the discussion's answer,
// or no longer.
func (r *review) markAnswer(a *App) tea.Cmd {
	t, ok := r.shownThread()
	gh := r.discussionForge(a)
	if !ok || gh == nil || !t.CanAnswer {
		a.warn("GitHub doesn't let you choose the answer here")
		return nil
	}
	return a.do(func(ctx context.Context) tea.Msg {
		return answerMarkedMsg{err: gh.MarkAnswer(ctx, t.ID, !t.Answer)}
	})
}

// sendDiscussion posts the drafts in order, each marked sent as soon as
// GitHub takes it, so a failure leaves only what it didn't post.
func (r *review) sendDiscussion(a *App) tea.Cmd {
	var drafts []store.Comment
	for _, c := range r.State.Comments {
		if !c.Sent && !c.Unselected {
			drafts = append(drafts, c)
		}
	}
	switch {
	case r.disc == nil:
		return nil
	case len(drafts) == 0:
		a.warn("no drafts to send")
		return nil
	case r.locked(a):
		return nil
	}
	gh := r.discussionForge(a)
	if gh == nil {
		a.refuse("post to the discussion", noGitHub(r.target.Discussion.Host))
		return nil
	}
	r.sending = true
	id := r.disc.ID
	return a.do(func(ctx context.Context) tea.Msg {
		var sent []string
		for _, c := range drafts {
			if _, err := gh.AddDiscussionComment(ctx, id, parentOf(c), c.Body); err != nil {
				return discussionSentMsg{sent: sent, err: err}
			}
			sent = append(sent, c.ID)
		}
		return discussionSentMsg{sent: sent}
	})
}

// postDiscussionNow posts one comment at once, from the comment box.
func (r *review) postDiscussionNow(a *App, c store.Comment, edit int) tea.Cmd {
	gh := r.discussionForge(a)
	if gh == nil || r.disc == nil {
		a.refuse("post to the discussion", noGitHub(r.target.Discussion.Host))
		return nil
	}
	if r.locked(a) {
		return nil
	}
	r.draft(c, edit)
	r.sending = true
	id := r.disc.ID
	return a.do(func(ctx context.Context) tea.Msg {
		if _, err := gh.AddDiscussionComment(ctx, id, parentOf(c), c.Body); err != nil {
			return discussionSentMsg{err: err}
		}
		return discussionSentMsg{sent: []string{c.ID}}
	})
}

// parentOf is the top-level comment a draft replies to, or "" for a new
// top-level comment.
func parentOf(c store.Comment) string {
	return reviewing.ThreadOf(c.ReplyTo)
}

func (r *review) discussionForge(a *App) *forge.Client {
	if r.target.Discussion == nil || a.opts.Forge == nil {
		return nil
	}
	return a.opts.Forge(r.target.Discussion.Host)
}

func threadName(t forge.Thread) string {
	if len(t.Comments) == 0 {
		return "thread"
	}
	return clip(firstLine(t.Comments[0].Body), 50)
}

func (r *review) discussionCrumbs() []string {
	ref := r.target.Discussion
	out := []string{fmt.Sprintf("¶%d %s", ref.Number, ref.Repo)}
	if r.disc != nil {
		out[0] = fmt.Sprintf("¶%d %s", r.disc.Number, r.disc.Title)
	}
	if t, ok := r.shownThread(); ok && r.dv.cursor > 0 {
		out = append(out, threadName(t))
	}
	return out
}

func (r *review) discussionLines(a *App, height int) []string {
	if r.disc == nil {
		msg := "reading the discussion from GitHub…"
		if r.discErr != nil {
			return a.messageBox(box{title: "discussion", tone: toneContext}, a.width, height, boxFocused, a.styles.failed(errorText(r.discErr)))
		}
		return a.emptyBox("discussion", toneContext, a.width, height, boxFocused, nil, msg)
	}
	threadState, railState, bodyState := boxPlain, boxFocused, boxPlain
	switch r.focusOf() {
	case discFocusThread:
		threadState, railState = boxFocused, boxPlain
	case discFocusBody:
		bodyState, railState = boxFocused, boxPlain
	case discFocusRail, discFocusUnset:
	}
	t, hasThread := r.shownThread()
	hasThread = hasThread && !r.dv.threadHidden
	if r.dv.railHidden {
		listState := railState
		if r.focusOf() == discFocusBody {
			listState = bodyState
		}
		if !hasThread || a.width < discussionWide-30 {
			return r.discussionBody(a, a.width, height, listState, true)
		}
		bodyW := r.splitBody(a.width)
		return a.beside(1, r.discussionBody(a, bodyW, height, listState, true),
			r.discussionThread(a, t, a.width-bodyW-1, height, threadState))
	}
	railW := min(a.reviewSidebar(a.width), 40)
	rest := a.width - railW - 1
	rail := r.discussionRail(a, railW, height, railState)
	onThread := r.discItems()[r.dv.cursor].kind == discThread
	switch {
	case !hasThread:
		return a.beside(1, rail, r.discussionBody(a, rest, height, bodyState, false))
	case a.width >= discussionWide:
		bodyW := r.splitBody(rest)
		return a.beside(1, rail, r.discussionBody(a, bodyW, height, bodyState, false),
			r.discussionThread(a, t, rest-bodyW-1, height, threadState))
	case r.focusOf() == discFocusBody:
	case onThread || r.threads.talk.on:
		return a.beside(1, rail, r.discussionThread(a, t, rest, height, threadState))
	}
	return a.beside(1, rail, r.discussionBody(a, rest, height, bodyState, false))
}

func (r *review) discussionRail(a *App, w, height int, state boxState) []string {
	s := a.styles
	inner := max(w-4, 8)
	items := r.discItems()
	rows := make([]string, 0, len(items)+6)
	cursorRow := 0
	group := ""
	for i, it := range items {
		first := len(rows)
		isCur := i == r.dv.cursor
		style := s.body
		if isCur {
			style = s.cursor
		}
		switch it.kind {
		case discOverview:
			label := "  overview"
			if isCur {
				label = "▸ overview"
			}
			rows = append(rows, style.Render(cell(label, inner, false)))
		case discThread:
			t := r.disc.Threads[it.thread]
			name, header := "read", s.muted.Bold(true)
			if r.unreadIn(t, r.dv.readAtOpen) > 0 {
				name, header = "new", s.warn.Bold(true)
			}
			if name != group {
				group = name
				n := 0
				for _, o := range items {
					if o.kind == discThread && (r.unreadIn(r.disc.Threads[o.thread], r.dv.readAtOpen) > 0) == (name == "new") {
						n++
					}
				}
				rows = append(rows, "", header.Render(fmt.Sprintf("%s (%d)", name, n)))
			}
			if isCur {
				cursorRow = len(rows)
			}
			first = len(rows)
			rows = append(rows, r.threadRow(a, t, isCur, inner))
		case discSend:
			if isCur {
				cursorRow = len(rows)
			}
			rows = append(rows, "", s.accentBold.Render("review"), style.Render(sideRow(isCur, "", "send", count(len(r.unsent()), "draft"), inner)))
			first = len(rows) - 1
		case discUnset:
		}
		a.mark(target{pane: onDiscussion, row: i}, rows[first:])
	}
	room := max(height-2, 1)
	rows = a.scrollList(onDiscussion, rows, cursorRow, room)
	for len(rows) < room {
		rows = append(rows, "")
	}
	keys := discussionKeys
	if r.focusOf() != discFocusRail {
		keys = nil
	}
	out := a.render(box{title: "discussion", tag: r.disc.Category, tone: toneContext, rows: rows, keys: keys}, w, state)
	a.mark(target{pane: onDiscussion, row: -1}, out)
	return out
}

// threadRow is a thread in the rail: a mark, its first author and line, and
// how many of its comments are new.
func (r *review) threadRow(a *App, t forge.Thread, isCur bool, w int) string {
	s := a.styles
	who := ""
	if len(t.Comments) > 0 {
		who = t.Comments[0].Author
	}
	unread := r.unreadIn(t, r.State.Read)
	mark, markStyle := "○ ", s.muted
	switch {
	case unread > 0:
		mark, markStyle = "● ", s.warn
	case t.Answer:
		mark, markStyle = "✓ ", s.ok
	}
	right := ""
	if unread > 0 {
		right = fmt.Sprint(unread)
	}
	if r.unsentReplies(t) > 0 {
		right = "✎ " + right
	}
	label := clip(who+" · "+threadName(t), max(w-2-len([]rune(right))-1, 4))
	if isCur {
		return s.cursor.Render(cell("▸ "+label, w-len([]rune(right)), false) + right)
	}
	pad := max(w-2-len([]rune(label))-len([]rune(right)), 1)
	return markStyle.Render(mark) + s.body.Render(label+strings.Repeat(" ", pad)) + s.warn.Render(right)
}

// bodyRows are the discussion's own lines, w wide: who opened it, its
// answer and lock, its body, and the reviewer's top-level drafts.
func (r *review) bodyRows(a *App, w int) []string {
	s := a.styles
	d := r.disc
	meta := d.Author + " · " + d.Category + " · opened " + d.CreatedAt.Local().Format("Jan 2")
	rows := []string{s.muted.Render(clip(meta, w))}
	for _, t := range d.Threads {
		if t.Answer && len(t.Comments) > 0 {
			rows = append(rows, s.ok.Render("✓ answered by "+t.Comments[0].Author))
		}
	}
	if d.Locked {
		rows = append(rows, s.warn.Render("locked: GitHub takes no new comments"))
	}
	rows = append(rows, "")
	rows = append(rows, s.markdown(d.Body, w)...)
	for _, c := range r.State.Comments {
		if c.Sent || c.ReplyTo != "" {
			continue
		}
		says := "● you · comment · not sent: S sends it"
		if c.Suggested {
			says = suggestedDraft
		}
		rows = append(rows, "", s.warn.Render(says))
		rows = append(rows, s.markdown(c.Body, w)...)
	}
	return rows
}

// discussionBody is the discussion's own text, and with the rail hidden,
// its threads under it so j k still pick one. While it has the keys, a
// gutter marks its cursor's line and the selected ones.
func (r *review) discussionBody(a *App, w, height int, state boxState, withThreads bool) []string {
	s := a.styles
	d := r.disc
	inner := max(w-4, 16)
	room := max(height-2, 1)
	focused := state == boxFocused && r.focusOf() == discFocusBody
	c := &r.dv.body
	var rows []string
	if focused {
		c.w = inner - 2
		body := r.bodyRows(a, c.w)
		c.row = max(0, min(c.row, len(body)-1))
		switch {
		case c.row < r.dv.bodyTop:
			r.dv.bodyTop = c.row
		case c.row >= r.dv.bodyTop+room:
			r.dv.bodyTop = c.row - room + 1
		}
		from, to := c.selected()
		rows = make([]string, 0, len(body)+len(d.Threads)+2)
		for i, row := range body {
			mark := "  "
			switch {
			case c.selecting && i >= from && i <= to:
				mark = s.warn.Render("▌ ")
			case i == c.row:
				mark = s.accentBold.Render("▸ ")
			}
			rows = append(rows, mark+row)
			a.mark(target{pane: onBody, row: i}, rows[i:])
		}
	} else {
		rows = r.bodyRows(a, inner)
		for i := range rows {
			a.mark(target{pane: onBody, row: i}, rows[i:i+1])
		}
	}
	if withThreads {
		rows = append(rows, "", sectionHeader(s, "●", "threads", fmt.Sprint(len(d.Threads)), inner))
		cursorRow := len(rows)
		for i, it := range r.discItems() {
			if it.kind != discThread {
				continue
			}
			if i == r.dv.cursor {
				cursorRow = len(rows)
			}
			rows = append(rows, r.threadRow(a, d.Threads[it.thread], i == r.dv.cursor, inner))
			a.mark(target{pane: onDiscussion, row: i}, rows[len(rows)-1:])
		}
		if !focused && cursorRow >= room {
			r.dv.bodyTop = max(r.dv.bodyTop, cursorRow-room+1)
		}
	}
	r.dv.bodyTop = min(r.dv.bodyTop, max(len(rows)-room, 0))
	rows = slicePreview(rows, r.dv.bodyTop, room)
	var keys [][2]string
	switch {
	case focused:
		keys = discBodyKeys
	case withThreads && !r.threads.talk.on:
		keys = discussionKeys
	}
	tag := ""
	if focused && c.selecting {
		from, to := c.selected()
		tag = count(to-from+1, "line") + " selected · y copies · c quotes"
	}
	out := a.render(box{title: d.Title, tag: tag, tone: toneContext, rows: rows, keys: keys}, w, state)
	a.mark(target{pane: onBody, row: -1}, out)
	return out
}

func (r *review) discussionThread(a *App, t forge.Thread, w, height int, state boxState) []string {
	room := max(height-2, 1)
	tag := ""
	switch n := r.unreadIn(t, r.dv.readAtOpen); {
	case t.Answer:
		tag = "✓ answer"
	case n > 0:
		tag = fmt.Sprintf("%d new", n)
	}
	var keys [][2]string
	if r.threads.talk.on {
		keys = talkKeys
	}
	title := threadName(t)
	if len(t.Comments) > 0 {
		title = t.Comments[0].Author + " · " + title
	}
	out := a.render(box{title: title, tag: tag, tone: threadTone(t), rows: r.talk(a, t, max(w-4, 16), room), keys: keys}, w, state)
	a.mark(target{pane: onTalk, row: -1}, out)
	return out
}

// fresh reports whether c was new to the reviewer when the discussion
// opened, for the conversation's "· new" mark.
func (r *review) fresh(t forge.Thread, c forge.Comment) bool {
	if r.target.Discussion == nil || c.Author == r.viewer {
		return false
	}
	last := r.dv.readAtOpen[t.ID]
	at := slices.IndexFunc(t.Comments, func(o forge.Comment) bool { return o.NodeID == last })
	i := slices.IndexFunc(t.Comments, func(o forge.Comment) bool { return o.NodeID == c.NodeID })
	return i > at
}
