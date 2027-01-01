package tui

import (
	"context"
	"errors"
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

// key routes a key to the popup or the current view. It reports false for
// keys the review leaves to the app.
func (r *review) key(a *App, msg tea.KeyMsg) (tea.Cmd, bool) {
	if r.target.Discussion != nil {
		return r.discussionKey(a, msg)
	}
	var handled bool
	cmd := r.holdRail(func() tea.Cmd {
		var cmd tea.Cmd
		r.arrived(a, false)
		cmd, handled = r.keyIn(a, msg)
		r.arrived(a, r.moves.jumping)
		r.moves.jumping = false
		return cmd
	})
	return cmd, handled
}

func (r *review) keyIn(a *App, msg tea.KeyMsg) (tea.Cmd, bool) {
	if r.popup != nil {
		r.moves.jumping = true
		return r.popupKey(a, msg), true
	}
	k := msg.String()
	if r.Opened == nil {
		return nil, false
	}
	var commands []string
	counts := true
	inDiff := r.diffFocused(a)
	list := r.listPane(a)
	switch {
	case inDiff:
		commands = join(diffMap, lineMap).commands()
	case list == "threads":
		commands = threadsMap.commands()
	case list == "send":
		commands = sendMap.commands()
	case list == "commits":
		commands = commitsMap.commands()
	case list == "ai":
		commands = aiMap.commands()
	default:
		commands, counts = railMap.commands(), false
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
		r.moves.jumping = jumps[cmd]
		return r.pathKey(a, cmd, n), true
	case list != "":
		if list == "threads" && (cmd == "h" || cmd == "left") && r.threads.talk.on {
			r.threads.talk = talkCursor{}
			return nil, true
		}
		if cmd, ok := r.paneKey(a, cmd); ok {
			return cmd, true
		}
		switch list {
		case "threads":
			return r.threadsKey(a, cmd), true
		case "send":
			return r.sendKey(a, cmd), true
		case "ai":
			return r.aiKey(a, cmd), true
		}
		return r.commitsKey(a, cmd), true
	}
	return r.workbenchKey(a, cmd), true
}

// paneKey answers paneKeys in a pane of the review group; send keeps S for
// itself.
func (r *review) paneKey(a *App, cmd string) (tea.Cmd, bool) {
	switch cmd {
	case "T", "C", "S", "A":
		if cmd == "S" && r.listPane(a) == "send" {
			return nil, false
		}
		return r.openPane(a, paneKinds[cmd]), true
	case "h", "left":
		r.focusRail(a)
		return nil, true
	case "\\":
		return r.toggleRail(a), true
	case "|h", "|k", "|j":
		return r.putPath(a, pathKeys[cmd]), true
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
	for _, n := range r.ChangedNodes() {
		if n.Path == path && line >= n.Lines[0] && line <= n.Lines[1] {
			cmd := r.openNode(a, n.ID)
			r.pv.land = landing{line: line}
			r.pv.firstChange(a, r)
			return cmd
		}
	}
	r.pv = pathView{title: path, steps: []step{{file: path, row: -1}}, visual: -1, side: a.sideBySide(), land: landing{line: line}}
	r.wb.inDiff = true
	a.setFocus("workbench", r.workbenchPanes(a), "diff")
	return r.goStep(a, 0)
}

func firstLine(s string) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if hasSuggestion(first) {
		code, _, _ := strings.Cut(rest, "\n")
		return "suggestion: " + strings.TrimSpace(code)
	}
	return first
}

// --- send

var verdicts = []store.Verdict{store.VerdictComment, store.VerdictApprove, store.VerdictRequestChanges, store.VerdictDraft}

// sendList is the send pane's cursor, the run V marks, and the removal
// waiting on y.
type sendList struct {
	listCursor
	mark    int
	marking bool
	// asking are the comment ids a removal will take once y confirms it.
	asking []string
	// removed is what the last removal took, for u.
	removed []removedComment
}

type removedComment struct {
	at      int
	comment store.Comment
}

// unsent are the comments not sent yet, as indices into the state's
// comments: blocking, questions, nits and notes, then replies.
func (r *review) unsent() []int {
	out := []int{}
	for i, c := range r.State.Comments {
		if !c.Sent {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int {
		return r.sendGroup(r.State.Comments[a]) - r.sendGroup(r.State.Comments[b])
	})
	return out
}

// removeComments deletes the comments with ids and keeps them, with where
// they were, for u.
func (r *review) removeComments(ids []string) {
	r.send.removed = nil
	for i := 0; i < len(r.State.Comments); {
		if slices.Contains(ids, r.State.Comments[i].ID) {
			r.send.removed = append(r.send.removed, removedComment{at: i + len(r.send.removed), comment: r.State.Comments[i]})
			r.State.Comments = slices.Delete(r.State.Comments, i, i+1)
			continue
		}
		i++
	}
	r.send.move(0, len(r.unsent()))
}

// sendGroup is the send pane's section a comment sits in.
func (r *review) sendGroup(c store.Comment) int {
	switch {
	case c.ReplyTo != "":
		return 3
	case c.Kind == store.KindBlocking:
		return 0
	case c.Kind == store.KindQuestion:
		return 1
	}
	return 2
}

var sendSections = [4][2]string{{"!", "blocking"}, {"?", "questions"}, {"·", "nits"}, {"↩", "replies"}}

func (r *review) verdict() store.Verdict {
	if r.State.Verdict == store.VerdictNone {
		return store.VerdictComment
	}
	return r.State.Verdict
}

func (r *review) sendKey(a *App, cmd string) tea.Cmd {
	unsent := r.unsent()
	if ids := r.send.asking; ids != nil {
		r.send.asking = nil
		if cmd == "y" {
			r.removeComments(ids)
			a.done("removed " + count(len(ids), "comment") + " · u brings them back")
			return a.save()
		}
		return nil
	}
	switch cmd {
	case "j", "down":
		r.send.move(1, len(unsent))
	case "k", "up":
		r.send.move(-1, len(unsent))
	case "gg":
		r.send.at = 0
	case "G":
		r.send.at = max(len(unsent)-1, 0)
	case "}", "{":
		group := func(i int) int { return r.sendGroup(r.State.Comments[unsent[i]]) }
		r.send.at = jumpGroup(groupStarts(len(unsent), group), r.send.at, cmd == "}")
	case "v":
		i := slices.Index(verdicts, r.verdict())
		r.State.Verdict = verdicts[(i+1)%len(verdicts)]
		return a.save()
	case "b":
		r.openCompose("the review's overall comment", store.Comment{}, -1, r.State.Body)
		r.popup.text.Edit()
		r.popup.into = &r.State.Body
	case "s", " ":
		if r.send.at < len(unsent) {
			c := &r.State.Comments[unsent[r.send.at]]
			c.Unselected = !c.Unselected
			return a.save()
		}
	case "V":
		r.send.marking = !r.send.marking
		r.send.mark = r.send.at
	case "d":
		from, to := r.send.at, r.send.at
		if r.send.marking {
			from, to = min(r.send.mark, r.send.at), max(r.send.mark, r.send.at)
		}
		r.send.marking = false
		if to >= len(unsent) {
			return nil
		}
		var ids []string
		for _, idx := range unsent[from : to+1] {
			ids = append(ids, r.State.Comments[idx].ID)
		}
		r.send.asking = ids
	case "D":
		var ids []string
		for _, idx := range unsent {
			if c := r.State.Comments[idx]; c.Unselected {
				ids = append(ids, c.ID)
			}
		}
		if len(ids) == 0 {
			a.warn("no comment is left out: space leaves one out")
			return nil
		}
		r.send.asking = ids
	case "u":
		if len(r.send.removed) == 0 {
			a.warn("nothing to bring back")
			return nil
		}
		for _, rc := range r.send.removed {
			at := min(rc.at, len(r.State.Comments))
			r.State.Comments = slices.Insert(r.State.Comments, at, rc.comment)
		}
		a.done("brought back " + count(len(r.send.removed), "comment"))
		r.send.removed = nil
		return a.save()
	case "enter":
		if r.send.at < len(unsent) {
			c := r.State.Comments[unsent[r.send.at]]
			cmd := r.openAtLine(a, c.Path, c.Line)
			r.wb.from = railSend
			return cmd
		}
	case "y":
		return copyText(a, r.markdown(), "the review as markdown")
	case "S":
		return r.submit(a)
	}
	return nil
}

func (r *review) selected() []store.Comment {
	var out []store.Comment
	for _, i := range r.unsent() {
		if c := r.State.Comments[i]; !c.Unselected {
			out = append(out, c)
		}
	}
	return out
}

// submit sends each reply to its thread, then the inline comments and the
// body as one review. The review goes last: once it is out, nothing is left
// that could fail and have it sent again.
func (r *review) submit(a *App) tea.Cmd {
	if r.target.scope != scopeNone && a.opts.Discuss != nil {
		return r.sendToAgent(a)
	}
	gh := r.forge(a)
	if gh == nil || r.Opened == nil {
		a.warn("sending needs a pull request; y copies the review as markdown")
		return nil
	}
	if r.sending {
		return nil
	}
	if r.placing(r.selected()) {
		a.warn("still finding your comments' lines: try again in a moment")
		return nil
	}
	r.sending = true
	ref, head := *r.target.Pull, r.Opened.Commits.Head
	event := map[store.Verdict]forge.Event{
		store.VerdictComment: forge.EventComment, store.VerdictApprove: forge.EventApprove,
		store.VerdictRequestChanges: forge.EventRequestChanges, store.VerdictDraft: forge.EventPending,
	}[r.verdict()]
	review := forge.NewReview{Commit: head, Body: r.State.Body, Event: event}
	var replies []store.Comment
	var inReview []string
	for _, c := range r.selected() {
		if c.ReplyTo != "" {
			replies = append(replies, c)
			continue
		}
		inReview = append(inReview, c.ID)
		if r.adrift[c.ID] {
			// GitHub would put it on whatever is on that line now.
			review.Body = strings.TrimSpace(review.Body + "\n\n" + after(fmt.Sprintf("`%s:%d`", c.Path, max(c.Line, c.EndLine)), commentBody(c)))
			continue
		}
		review.Comments = append(review.Comments, newComment(c))
	}
	return a.do(func(ctx context.Context) tea.Msg {
		var sent []string
		for _, c := range replies {
			_, id, _ := strings.Cut(c.ReplyTo, ":")
			n, err := strconv.ParseInt(id, 10, 64)
			if err != nil {
				return sentMsg{sent: sent, err: fmt.Errorf("reading the thread's comment id: %w", err)}
			}
			if err := gh.Reply(ctx, ref.Repo, ref.Number, n, c.Body); err != nil {
				return sentMsg{sent: sent, err: err}
			}
			sent = append(sent, c.ID)
		}
		url, err := gh.SubmitReview(ctx, ref.Repo, ref.Number, review)
		if err != nil {
			return sentMsg{sent: sent, err: err}
		}
		return sentMsg{url: url, sent: append(sent, inReview...)}
	})
}

// markdown is the review as text to paste anywhere.
func (r *review) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s** · %s\n\n", r.verdict(), r.label())
	if r.State.Body != "" {
		b.WriteString(r.State.Body + "\n\n")
	}
	for _, c := range r.selected() {
		line := strconv.Itoa(c.Line)
		if c.EndLine > c.Line {
			line += "-" + strconv.Itoa(c.EndLine)
		}
		b.WriteString(after(fmt.Sprintf("- `%s:%s`", c.Path, line), commentBody(c)) + "\n")
	}
	return b.String()
}

// copyText puts text on the clipboard with the platform's tool.
// copyText copies text to the clipboard; the notice says it copied what.
func copyText(a *App, text, what string) tea.Cmd {
	clip := a.opts.Clipboard
	if clip == nil {
		clip = systemClipboard
	}
	return a.do(func(ctx context.Context) tea.Msg {
		if err := clip(ctx, text); err != nil {
			return failedMsg{what: "copy " + what, err: err}
		}
		return noticeMsg("copied " + what)
	})
}

var errNoClipboard = errors.New("no clipboard tool found (pbcopy, wl-copy, xclip or xsel)")

func systemClipboard(ctx context.Context, text string) error {
	tools := [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	if runtime.GOOS == "darwin" {
		tools = [][]string{{"pbcopy"}}
	}
	for _, t := range tools {
		if _, err := exec.LookPath(t[0]); err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, t[0], t[1:]...) //nolint:gosec // G204: a fixed list of clipboard tools.
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("copying: %w", err)
		}
		return nil
	}
	return errNoClipboard
}

// renderSendPane is the send pane: the verdict and the overall comment as
// labelled rows, then the comments waiting to be sent.
func (r *review) renderSendPane(a *App, w, height int, state boxState, keys [][2]string) []string {
	s := a.styles
	room := max(height-2, 1)
	inner := max(w-4, 8)
	unsent := r.unsent()
	b := box{
		title: "send", tone: toneAttention, keys: keys,
		tag: fmt.Sprintf("%d of %s · %s", len(r.selected()), count(len(unsent), "comment"), r.verdict()),
	}
	verdict := r.verdict()
	vs := make([]string, 0, len(verdicts))
	for _, v := range verdicts {
		if v == verdict {
			vs = append(vs, s.activeRow.Render(" "+string(v)+" "))
		} else {
			vs = append(vs, s.muted.Render(" "+string(v)+" "))
		}
	}
	body := s.body.Render(clip(firstLine(r.State.Body), max(min(inner-2, proseMax), 1)))
	if r.State.Body == "" {
		body = s.muted.Render("no overall comment")
	}
	rows := []string{
		sectionHeader(s, "◉", "verdict", "", inner), "  " + strings.Join(vs, ""), "",
		sectionHeader(s, "≡", "overall", "", inner), "  " + body,
	}
	if len(unsent) == 0 {
		rows = append(rows, "", s.muted.Render("no comments waiting to be sent"))
	}
	cells := make([][]string, 0, len(unsent))
	for _, idx := range unsent {
		c := r.State.Comments[idx]
		box := "☑"
		if c.Unselected {
			box = "☐"
		}
		what := string(c.Kind)
		if c.ReplyTo != "" {
			what = "reply"
		}
		text := firstLine(c.Body)
		if r.adrift[c.ID] {
			text = "its line changed · " + text
		}
		cells = append(cells, []string{box, what, fmt.Sprintf("%s:%d", c.Path, c.Line), text})
	}
	widths := columns(cells, inner-2, 3, 2)
	cursorRow := 0
	for i, row := range cells {
		g := r.sendGroup(r.State.Comments[unsent[i]])
		if i == 0 || g != r.sendGroup(r.State.Comments[unsent[i-1]]) {
			n := 0
			for _, idx := range unsent[i:] {
				if r.sendGroup(r.State.Comments[idx]) == g {
					n++
				}
			}
			rows = append(rows, "", sectionHeader(s, sendSections[g][0], sendSections[g][1], strconv.Itoa(n), inner))
		}
		if i == r.send.at {
			cursorRow = len(rows)
		}
		style := s.body
		if r.send.marking && i >= min(r.send.mark, r.send.at) && i <= max(r.send.mark, r.send.at) && i != r.send.at {
			style = s.selected
		}
		mark := "  "
		if i == r.send.at {
			style, mark = s.cursor, "▸ "
		}
		where := cell(clipLeft(row[2], widths[2]), widths[2], false)
		text := mark + row[0] + " " + cell(row[1], widths[1], false) + "  " + where + "  " + clip(row[3], widths[3])
		drawn := []string{a.fillTo(style.Render(text), style, inner)}
		if s.page {
			drawn = append(drawn, r.commentedLine(r.State.Comments[unsent[i]], style, s.p.Muted, inner)...)
		}
		a.mark(target{pane: "send", row: i}, drawn)
		rows = append(rows, drawn...)
	}
	if s.page && r.sentURL == "" {
		rows = append(rows, r.lastCheck(a, inner)...)
	}
	switch {
	case r.sending:
		rows = append(rows, "", s.muted.Render("sending"))
	case r.sentURL != "":
		rows = append(rows, "", s.ok.Render("sent: "+r.sentURL))
	}
	if r.send.marking {
		b.tag += fmt.Sprintf(" · marking %d", abs(r.send.at-r.send.mark)+1)
	}
	if ids := r.send.asking; ids != nil {
		what := count(len(ids), "comment")
		if r.send.leftOut(r, ids) {
			what = count(len(ids), "left-out comment")
		}
		ask := a.callout("remove "+what+"? y removes, any other key keeps", nil, inner)
		room = max(room-len(ask), 1)
		b.rows = append(ask, slicePreview(a.scrollList("send", rows, cursorRow, room), 0, room)...)
		return a.render(b, w, state)
	}
	b.rows = slicePreview(a.scrollList("send", rows, cursorRow, room), 0, room)
	return a.render(b, w, state)
}

// leftOut reports whether ids are all comments left out with space, which
// is what D asks about.
func (l sendList) leftOut(r *review, ids []string) bool {
	for _, c := range r.State.Comments {
		if slices.Contains(ids, c.ID) && !c.Unselected {
			return false
		}
	}
	return len(ids) > 1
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
	case "}", "{":
		r.cl.at = jumpGroup(groupStarts(n, r.commitGroup), r.cl.at, cmd == "}")
	case "a":
		if r.target.scope != scopeNone {
			return a.readFolder(r.target.scope)
		}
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
	next := newReview(target, a.opts)
	next.stateKey = old.stateKey
	next.Pull, next.viewer = old.Pull, old.viewer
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
		return a.emptyBox(b.title, b.tone, w, height, state, keys, "reading the commits")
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
	rows := make([]string, 0, len(r.commits)+4)
	cursorRow := 0
	since := r.sinceCount()
	for i, c := range cells {
		if i == 0 || r.commitGroup(i) != r.commitGroup(i-1) {
			if i > 0 {
				rows = append(rows, "")
			}
			switch {
			case since < 0:
				rows = append(rows, sectionHeader(s, "≡", "commits", strconv.Itoa(len(cells)), inner))
			case r.commitGroup(i) == 0:
				rows = append(rows, sectionHeader(s, "✓", "reviewed before", strconv.Itoa(len(cells)-since), inner))
			default:
				rows = append(rows, sectionHeader(s, "Δ", "since your review ("+short(r.State.ReviewedHead)+")", strconv.Itoa(since), inner))
			}
		}
		if i == r.cl.at {
			cursorRow = len(rows)
		}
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
		a.mark(target{pane: "commits", row: i}, rows[len(rows)-1:])
	}
	b.rows = slicePreview(a.scrollList("commits", rows, cursorRow, room), 0, room)
	return a.render(b, w, state)
}

// commitGroup is 1 for a commit after the head last reviewed, 0 otherwise.
func (r *review) commitGroup(i int) int {
	if since := r.sinceCount(); since >= 0 && i >= len(r.commits)-since {
		return 1
	}
	return 0
}
