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

var listKeys = []string{"j", "k", "down", "up", "gg", "G", "enter"}

// key routes a key to the popup or the current view. It reports false for
// keys the review leaves to the app.
func (r *review) key(a *App, msg tea.KeyMsg) (tea.Cmd, bool) {
	var handled bool
	cmd := r.holdRail(func() tea.Cmd {
		var cmd tea.Cmd
		cmd, handled = r.keyIn(a, msg)
		return cmd
	})
	return cmd, handled
}

func (r *review) keyIn(a *App, msg tea.KeyMsg) (tea.Cmd, bool) {
	if r.popup != nil {
		return r.popupKey(a, msg), true
	}
	k := msg.String()
	if r.opened == nil {
		return nil, false
	}
	var commands []string
	counts := true
	inDiff := r.diffFocused(a)
	list := r.listPane(a)
	switch {
	case inDiff:
		commands = pathKeys
	case list == "threads":
		commands = append(slices.Clone(threadKeys), paneKeys...)
	case list == "send":
		commands = append(slices.Clone(listKeys), "v", "b", "s", " ", "d", "y")
		commands = append(commands, paneKeys...)
	case list == "commits":
		commands = append(slices.Clone(listKeys), "V", "a")
		commands = append(commands, paneKeys...)
	default:
		commands, counts = railKeys, false
	}
	cmd, n, done := a.keys.feed(k, commands, counts)
	if !done {
		return nil, true
	}
	if cmd == "" {
		return nil, false
	}
	switch {
	case inDiff:
		if cmd, ok := r.pathFocusKey(a, cmd); ok {
			return cmd, true
		}
		return r.pathKey(a, cmd, n), true
	case list != "":
		if cmd, ok := r.paneKey(a, cmd); ok {
			return cmd, true
		}
		switch list {
		case "threads":
			return r.threadsKey(a, cmd), true
		case "send":
			return r.sendKey(a, cmd), true
		}
		return r.commitsKey(a, cmd), true
	}
	return r.workbenchKey(a, cmd), true
}

// paneKeys are what every pane of the review group answers besides its own
// keys: the other panes, and the rail's width.
var paneKeys = []string{"T", "C", "S", "h", "left", "\\", "<", ">", "="}

// paneKey answers paneKeys in a pane of the review group; send keeps S for
// itself.
func (r *review) paneKey(a *App, cmd string) (tea.Cmd, bool) {
	switch cmd {
	case "T", "C", "S":
		if cmd == "S" && r.listPane(a) == "send" {
			return nil, false
		}
		return r.openPane(a, paneKinds[cmd]), true
	case "h", "left":
		r.focusRail(a)
		return nil, true
	case "\\":
		return r.toggleRail(a), true
	case "<":
		return a.resizeSidebar(-2), true
	case ">":
		return a.resizeSidebar(2), true
	case "=":
		return a.resizeSidebar(0), true
	}
	return nil, false
}

// --- threads

// openAtLine opens a file at a head line: the path step whose declaration
// holds it, or the whole file.
func (r *review) openAtLine(a *App, path string, line int) tea.Cmd {
	for _, n := range r.changedNodes() {
		if n.Path == path && line >= n.Lines[0] && line <= n.Lines[1] {
			cmd := r.openNode(a, n.ID)
			r.pv.cursorTo = line
			r.pv.firstChange(a, r)
			return cmd
		}
	}
	r.pv = pathView{title: path, steps: []step{{file: path, row: -1}}, visual: -1, side: a.sideBySide(), cursorTo: line}
	r.wb.inDiff = true
	a.setFocus("workbench", r.workbenchPanes(a), "diff")
	return r.goStep(a, 0)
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

// renderSendPane is the send pane: the verdict, the overall comment and the
// comments waiting to be sent.
func (r *review) renderSendPane(a *App, w, height int, state boxState, keys [][2]string) []string {
	room := max(height-2, 1)
	return a.render(box{title: "send the review", tone: toneAttention, rows: slicePreview(r.sendLines(a, w-4, room), 0, room), keys: keys}, w, state)
}

func (r *review) sendLines(a *App, width, height int) []string {
	s := a.styles
	var lines []string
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
	lines = append(lines, s.muted.Render("  "+clip(firstLine(body), min(width-2, proseMax))), "")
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
	widths := columns(cells, width-1, 3, 2)
	for i, row := range cells {
		style := s.body
		if i == r.send.at {
			style = s.cursor
		}
		where := cell(clipLeft(row[2], widths[2]), widths[2], false)
		lines = append(lines, a.fillTo(style.Render("  "+row[0]+" "+cell(row[1], widths[1], false)+"  "+where+"  "+clip(row[3], widths[3])), style, width))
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

// renderCommitsPane is the commits pane: the branch's commits, oldest
// first, to review one or a run of them.
func (r *review) renderCommitsPane(a *App, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	room := max(height-2, 1)
	inner := max(w-4, 8)
	b := box{title: "commits", tone: toneStructure, keys: keys}
	if r.commits == nil {
		b.rows = slicePreview([]string{s.muted.Render("reading the commits")}, 0, room)
		return a.render(b, w, state)
	}
	b.tag = fmt.Sprintf("%d · oldest first", len(r.commits))
	if r.cl.marking {
		b.tag = fmt.Sprintf("%d · marking %d", len(r.commits), abs(r.cl.at-r.cl.mark)+1)
	}
	cells := make([][]string, 0, len(r.commits))
	for _, c := range r.commits {
		cells = append(cells, []string{c.Short, c.Author, c.Subject})
	}
	widths := columns(cells, inner-2, 2, 2)
	rows := make([]string, 0, len(r.commits))
	for i, c := range cells {
		style := s.body
		inMark := r.cl.marking && i >= min(r.cl.mark, r.cl.at) && i <= max(r.cl.mark, r.cl.at)
		switch {
		case i == r.cl.at:
			style = s.cursor
		case inMark:
			style = s.selected
		}
		mark := "  "
		if i == r.cl.at {
			mark = "▸ "
		}
		text := mark + cell(c[0], widths[0], false) + "  " + cell(c[1], widths[1], false) + "  " + clip(c[2], widths[2])
		rows = append(rows, a.fillTo(style.Render(text), style, inner))
	}
	b.rows = slicePreview(scrollTo(rows, r.cl.at, room), 0, room)
	return a.render(b, w, state)
}
