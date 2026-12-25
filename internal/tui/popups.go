package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

type popupKind int

const (
	popupUnset popupKind = iota
	// popupText shows lines to read: a function, a definition, a thread.
	popupText
	// popupCompose writes a comment, a reply or the review's body.
	popupCompose
	// popupFind filters a list: changed functions, or calls to peek.
	popupFind
	// popupSearch reads a search.
	popupSearch
	// popupAsk is the floating Ask AI conversation palette.
	popupAsk
)

type popup struct {
	kind  popupKind
	title string
	lines []string
	top   int

	// text is what is typed, in every kind but popupText.
	text *textBox
	// choices are what popupFind filters, and pick is what ⏎ does with one.
	choices []string
	pick    func(a *App, choice string) tea.Cmd
	cursor  int

	// For popupAsk: captured code/finding context and auto-scroll.
	askCtx    askContext
	askScoped bool
	follow    bool

	// For popupCompose: what the text becomes.
	comment store.Comment
	edit    int
	// into is where the text goes when it isn't a comment: the review's
	// body or its note.
	into *string
	// note is the note the text becomes, when it isn't a comment.
	note *store.Note
	// thread is the thread a reply answers, and flip whether tab set it to
	// be resolved or reopened with the reply.
	thread *forge.Thread
	flip   bool
}

type (
	peekMsg struct {
		name string
		defs []protocol.Definition
		err  error
	}
	fileTextMsg struct {
		title string
		lines []string
		first int
		err   error
	}
	sentMsg struct {
		url string
		// sent are the comments GitHub took, some even when err is set.
		sent []string
		err  error
	}
	postedMsg struct {
		id  string
		err error
	}
	resolvedMsg struct {
		thread   string
		where    string
		resolved bool
		// undo is true when u asked for it, which leaves nothing to undo.
		undo bool
		// replied is true when a reply went with it.
		replied bool
		// sent is the reply, once GitHub took it.
		sent string
		err  error
	}
	editorMsg struct{ err error }
)

func (r *review) updatePopups(a *App, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case peekMsg:
		if msg.err != nil {
			a.fail("look up "+msg.name, msg.err)
			return nil
		}
		if len(msg.defs) == 0 {
			a.warn("no definition of " + msg.name + " found")
			return nil
		}
		d := msg.defs[0]
		lines := numbered(d.Text, d.Lines[0])
		if len(msg.defs) > 1 {
			lines = append(lines, "", fmt.Sprintf("%s more definitions of %s", strconv.Itoa(len(msg.defs)-1), msg.name))
		}
		r.popup = &popup{kind: popupText, title: d.Short + " · " + d.Path, lines: lines}
	case fileTextMsg:
		if msg.err != nil {
			a.fail("read "+msg.title, msg.err)
			return nil
		}
		r.popup = &popup{kind: popupText, title: msg.title, lines: numbered(msg.lines, msg.first)}
	case sentMsg:
		r.sending = false
		r.markSent(msg.sent...)
		if msg.err != nil {
			a.fail("send the review", msg.err)
			return a.save()
		}
		r.sentURL = msg.url
		if r.opened != nil {
			r.state.ReviewedHead = r.opened.Commits.Head
		}
		a.done(fmt.Sprintf("sent · %s · %s", r.verdict(), count(len(msg.sent), "comment")))
		return tea.Batch(a.save(), a.loadPull())
	case postedMsg:
		r.sending = false
		if msg.err != nil {
			a.fail("post the comment", msg.err)
			return a.save()
		}
		r.markSent(msg.id)
		a.done("posted")
		return tea.Batch(a.save(), a.loadPull())
	case resolvedMsg:
		if msg.replied {
			r.sending = false
			r.markSent(msg.sent)
		}
		if msg.err != nil {
			a.fail("change the thread on "+msg.where, msg.err)
			return a.save()
		}
		if r.pull != nil {
			for i := range r.pull.Threads {
				if r.pull.Threads[i].ID == msg.thread {
					r.pull.Threads[i].Resolved = msg.resolved
				}
			}
		}
		r.followThread(msg.thread)
		did := "reopened"
		if msg.resolved {
			did = "resolved"
		}
		if msg.replied {
			did = "replied and " + did
		}
		a.done(did + " the thread on " + msg.where)
		if msg.replied {
			return tea.Batch(a.save(), a.loadPull())
		}
		if !msg.undo {
			last := msg
			r.lastResolved = &last
			a.notice.text += " · u undo"
		}
	case editorMsg:
		if msg.err != nil {
			a.fail("run your editor", msg.err)
		}
		// Bubble Tea turns the mouse off for the editor and leaves it off.
		return tea.EnableMouseCellMotion
	}
	return nil
}

func numbered(lines []string, first int) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = fmt.Sprintf("%4d  %s", first+i, expand(l))
	}
	return out
}

// showFunction shows the current step's declaration, as it is at the head
// or, for a deleted one, at the merge base.
func (r *review) showFunction(a *App) tea.Cmd {
	st := r.pv.current()
	if st.node == nil || r.opened == nil {
		return nil
	}
	n := *st.node
	side, lines := protocol.SideHead, n.Lines
	if n.Status == protocol.NodeDeleted && n.BaseLines != nil {
		side, lines = protocol.SideBase, *n.BaseLines
	}
	id := r.opened.Review
	return a.do(func(ctx context.Context) tea.Msg {
		var res protocol.FileResult
		err := a.request(ctx, protocol.MethodReviewFile, map[string]any{"review": id, "side": side, "path": n.Path, "lines": lines}, &res)
		return fileTextMsg{title: n.Short + " · " + n.Path, lines: res.Lines, first: res.First, err: err}
	})
}

// peekOnLine peeks the definition of a call on the cursor's line; with
// several, it asks which.
func (r *review) peekOnLine(a *App, lines []diffLine) tea.Cmd {
	if len(lines) == 0 || r.opened == nil {
		return nil
	}
	l := lines[r.pv.cursor]
	var calls []string
	for _, m := range callName.FindAllStringSubmatch(l.text, -1) {
		name := m[2]
		if m[1] != "" {
			name = m[1] + "." + m[2]
		}
		if !slices.Contains(calls, name) && !keyword(m[2]) {
			calls = append(calls, name)
		}
	}
	side := protocol.SideHead
	if l.kind == lineDel {
		side = protocol.SideBase
	}
	peek := func(a *App, call string) tea.Cmd {
		qualifier, name, ok := strings.Cut(call, ".")
		if !ok {
			qualifier, name = "", call
		}
		id, from := r.opened.Review, r.pv.current().file
		return a.do(func(ctx context.Context) tea.Msg {
			var res protocol.PeekResult
			err := a.request(ctx, protocol.MethodReviewPeek, map[string]any{
				"review": id, "side": side, "name": name, "qualifier": qualifier, "fromPath": from,
			}, &res)
			return peekMsg{name: call, defs: res.Definitions, err: err}
		})
	}
	switch len(calls) {
	case 0:
		a.warn("no call on this line")
		return nil
	case 1:
		return peek(a, calls[0])
	}
	r.openChoice("peek which call?", calls, peek)
	return nil
}

func keyword(name string) bool {
	switch name {
	case "if", "for", "switch", "func", "return", "fn", "match", "while", "make", "len", "append", "new", "cap", "Some", "Ok", "Err":
		return true
	}
	return false
}

// edit opens the reviewer's editor at the cursor's line, in the repository.
func (r *review) edit(a *App, lines []diffLine) tea.Cmd {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		a.refuse("open the file", "set $VISUAL or $EDITOR first")
		return nil
	}
	line := 1
	if len(lines) > 0 {
		if l := lines[r.pv.cursor]; l.new != 0 {
			line = l.new
		}
	}
	args := strings.Fields(editor)
	args = append(args, "+"+strconv.Itoa(line), filepath.Join(r.target.Repo, r.pv.current().file))
	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // G204: the reviewer's own editor, from their environment.
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorMsg{err: err} })
}

func (r *review) compose(a *App, lines []diffLine, kind store.CommentKind) tea.Cmd {
	if len(lines) == 0 {
		return nil
	}
	from, to := r.pv.selection()
	r.pv.visual = -1
	last := lines[min(to, len(lines)-1)]
	side, start, line := covered(lines[from : min(to, len(lines)-1)+1])
	anchor := last.text
	if doc := r.diffs[r.pv.current().file]; doc != nil {
		// A rendered Markdown row has no text of its own.
		anchor = at(doc.side(side), line)
	}
	c := store.Comment{
		ID: newCommentID(), Path: r.pv.current().file, Side: side, Line: start, Anchor: strings.TrimSpace(anchor),
		Kind: kind, Created: time.Now(),
	}
	if line != start {
		c.EndLine = line
	}
	r.openCompose(commentTitle(c), c, -1, "")
	return nil
}

// covered is the side the last of lines is on, and the first and last of its
// lines among them. The other side's lines count from another file's top.
func covered(lines []diffLine) (side store.Side, start, end int) {
	side, end = sideOf(lines[len(lines)-1])
	start = end
	for _, l := range lines {
		if s, line := sideOf(l); s == side && line != 0 {
			start = min(start, line)
		}
	}
	return side, start, end
}

func commentTitle(c store.Comment) string {
	return fmt.Sprintf("%s comment · %s:%d", c.Kind, c.Path, max(c.Line, c.EndLine))
}

func (r *review) openCompose(title string, c store.Comment, edit int, text string) {
	area := newText(text)
	area.Placeholder = "write here"
	r.popup = &popup{kind: popupCompose, title: title, text: area, comment: c, edit: edit}
}

func (r *review) commentOnCursor(a *App, lines []diffLine) (int, bool) {
	if len(lines) == 0 {
		return 0, false
	}
	side, line := sideOf(lines[r.pv.cursor])
	at := r.commentsAt(r.pv.current().file, side, line)
	if len(at) == 0 {
		a.warn("no comment of yours on this line")
		return 0, false
	}
	return at[len(at)-1], true
}

func (r *review) editComment(a *App, lines []diffLine) tea.Cmd {
	i, ok := r.commentOnCursor(a, lines)
	if !ok {
		return nil
	}
	c := r.state.Comments[i]
	r.openCompose(fmt.Sprintf("edit %s · %s:%d", c.Kind, c.Path, c.Line), c, i, c.Body)
	r.popup.text.Edit()
	return nil
}

func (r *review) deleteComment(a *App, lines []diffLine) tea.Cmd {
	i, ok := r.commentOnCursor(a, lines)
	if !ok {
		return nil
	}
	r.state.Comments = slices.Delete(r.state.Comments, i, i+1)
	return a.save()
}

// onThread does what to the thread on the cursor's line; with several, it
// asks which.
func (r *review) onThread(a *App, lines []diffLine, what func(a *App, t forge.Thread) tea.Cmd) tea.Cmd {
	if len(lines) == 0 {
		return nil
	}
	threads := r.threadsAt(r.pv.current().file, lines[r.pv.cursor].new)
	switch len(threads) {
	case 0:
		a.warn("no review thread on this line")
		return nil
	case 1:
		return what(a, threads[0])
	}
	choices := make([]string, len(threads))
	for i, t := range threads {
		first := ""
		if len(t.Comments) > 0 {
			first = t.Comments[0].Author + ": " + firstLine(t.Comments[0].Body)
		}
		choices[i] = fmt.Sprintf("%d. %s", i+1, first)
	}
	r.openChoice("which thread?", choices, func(a *App, choice string) tea.Cmd {
		i := slices.Index(choices, choice)
		if i < 0 {
			return nil
		}
		return what(a, threads[i])
	})
	return nil
}

func (r *review) replyOnLine(a *App, lines []diffLine) tea.Cmd {
	return r.onThread(a, lines, func(_ *App, t forge.Thread) tea.Cmd { return r.reply(t, "") })
}

// reply opens the comment box on a reply to t, starting with text.
func (r *review) reply(t forge.Thread, text string) tea.Cmd {
	if len(t.Comments) == 0 {
		return nil
	}
	c := store.Comment{
		ID: newCommentID(), Path: t.Path, Side: store.SideHead, Line: t.Line, Kind: store.KindNote,
		ReplyTo: t.ID + ":" + strconv.FormatInt(t.Comments[0].ID, 10), Created: time.Now(),
	}
	r.openCompose(replyTitle(t, false), c, -1, text)
	r.popup.thread = &t
	return nil
}

func replyTitle(t forge.Thread, flip bool) string {
	what := "reply"
	if flip && t.Resolved {
		what = "reply and reopen"
	} else if flip {
		what = "reply and resolve"
	}
	return what + " · " + threadWhere(t)
}

func (r *review) resolveOnLine(a *App, lines []diffLine) tea.Cmd {
	return r.onThread(a, lines, r.resolve)
}

func (r *review) resolve(a *App, t forge.Thread) tea.Cmd {
	return r.setResolved(a, t.ID, threadWhere(t), !t.Resolved, false)
}

func (r *review) setResolved(a *App, id, where string, resolved, undo bool) tea.Cmd {
	gh := r.forge(a)
	if gh == nil {
		a.refuse("change the thread", "the review has no GitHub to send it to")
		return nil
	}
	return a.do(func(ctx context.Context) tea.Msg {
		return resolvedMsg{thread: id, where: where, resolved: resolved, undo: undo, err: gh.Resolve(ctx, id, resolved)}
	})
}

func threadWhere(t forge.Thread) string {
	if t.Line == 0 {
		return t.Path
	}
	return fmt.Sprintf("%s:%d", t.Path, t.Line)
}

func (r *review) forge(a *App) *forge.Client {
	if r.target.Pull == nil || a.opts.Forge == nil {
		return nil
	}
	return a.opts.Forge(r.target.Pull.Host)
}

func (r *review) showThread(a *App, lines []diffLine) tea.Cmd {
	return r.onThread(a, lines, func(_ *App, t forge.Thread) tea.Cmd {
		r.popup = threadPopup(t)
		return nil
	})
}

func threadPopup(t forge.Thread) *popup {
	var lines []string
	for _, c := range t.Comments {
		lines = append(lines, c.Author+" · "+c.CreatedAt.Local().Format("Jan 2 15:04"))
		lines = append(lines, strings.Split(c.Body, "\n")...)
		lines = append(lines, "")
	}
	title := fmt.Sprintf("%s:%d", t.Path, t.Line)
	if t.Resolved {
		title += " · resolved"
	}
	return &popup{kind: popupText, title: title, lines: lines}
}

func (r *review) openSearch() {
	r.popup = &popup{kind: popupSearch, text: newTextLine("")}
}

// openFinder finds a changed function by name and opens it.
func (r *review) openFinder() {
	nodes := r.changedNodes()
	choices := make([]string, 0, len(nodes))
	for _, n := range nodes {
		choices = append(choices, n.Short+"  "+n.Path)
	}
	r.openChoice("find a changed function", choices, func(a *App, choice string) tea.Cmd {
		for _, n := range nodes {
			if n.Short+"  "+n.Path == choice {
				return r.openNode(a, n.ID)
			}
		}
		return nil
	})
}

// openNode opens the first path that reaches a node, at it, or its file.
func (r *review) openNode(a *App, id string) tea.Cmd {
	for i, p := range r.pathList() {
		for _, c := range r.callRows(p) {
			if c.kind == callRowGroup {
				continue
			}
			if c.row.Node == id || slices.Contains(c.chain, id) {
				return r.openPath(a, i, c.at)
			}
		}
	}
	for i, p := range r.pathList() {
		for j, row := range p.Rows {
			if row.Node == id {
				return r.openPath(a, i, j)
			}
		}
	}
	n := r.nodes[id]
	steps := []step{{node: &n, file: n.Path, row: -1}}
	r.pv = pathView{title: n.Short, steps: steps, visual: -1, side: a.sideBySide()}
	r.wb.inDiff = true
	a.setFocus("workbench", r.workbenchPanes(a), "diff")
	return r.goStep(a, 0)
}

func (r *review) openChoice(title string, choices []string, pick func(a *App, choice string) tea.Cmd) {
	r.popup = &popup{kind: popupFind, title: title, text: newTextLine(""), choices: choices, pick: pick}
}

func (p *popup) filtered() []string {
	q := strings.ToLower(p.text.Value())
	var out []string
	for _, c := range p.choices {
		if fuzzy(strings.ToLower(c), q) {
			out = append(out, c)
		}
	}
	return out
}

// fuzzy reports whether every rune of q appears in s, in order.
func fuzzy(s, q string) bool {
	for _, r := range q {
		i := strings.IndexRune(s, r)
		if i < 0 {
			return false
		}
		s = s[i+len(string(r)):]
	}
	return true
}

var commentKinds = []store.CommentKind{store.KindBlocking, store.KindQuestion, store.KindNit, store.KindNote}

// popupKey handles a key while a popup is open.
func (r *review) popupKey(a *App, msg tea.KeyMsg) tea.Cmd {
	p := r.popup
	switch p.kind {
	case popupText:
		switch msg.String() {
		case "esc", "q", "enter":
			r.popup = nil
		case "j", "down":
			p.top = min(p.top+1, max(len(p.lines)-1, 0))
		case "k", "up":
			p.top = max(p.top-1, 0)
		case "ctrl+d":
			p.top = min(p.top+10, max(len(p.lines)-1, 0))
		case "ctrl+u":
			p.top = max(p.top-10, 0)
		}
		return nil
	case popupSearch:
		if msg.String() == "enter" {
			r.pv.search = p.text.Value()
			r.popup = nil
			return r.pathKey(a, "n", 1)
		}
		if p.text.key(a, msg) == textClosed {
			r.popup = nil
		}
		return nil
	case popupFind:
		move := func(by int) { p.cursor = max(0, min(p.cursor+by, len(p.filtered())-1)) }
		switch msg.String() {
		case "up", "ctrl+k":
			move(-1)
			return nil
		case "down", "ctrl+j":
			move(1)
			return nil
		case "enter":
			choices := p.filtered()
			r.popup = nil
			if p.cursor < len(choices) {
				return p.pick(a, choices[p.cursor])
			}
			return nil
		}
		was := p.text.Value()
		switch p.text.key(a, msg) {
		case textClosed:
			r.popup = nil
		case textLeft:
			switch msg.String() {
			case "j":
				move(1)
			case "k":
				move(-1)
			}
		case textUsed:
			if p.text.Value() != was {
				p.cursor = 0
			}
		}
		return nil
	case popupCompose:
		return r.composeKey(a, msg)
	case popupAsk:
		return r.askPopupKey(a, msg)
	case popupUnset:
	}
	return nil
}

func (r *review) composeKey(a *App, msg tea.KeyMsg) tea.Cmd {
	p := r.popup
	if p.note != nil {
		switch msg.String() {
		case "tab":
			return nil
		case "ctrl+g":
			r.suggest(a)
			return nil
		case "ctrl+y":
			a.warn("a note is never posted: ctrl+s saves it")
			return nil
		case "ctrl+s":
			r.popup = nil
			return r.saveNote(a, *p.note, strings.TrimSpace(p.text.Value()))
		}
	}
	switch msg.String() {
	case "ctrl+g":
		r.suggest(a)
		return nil
	case "tab":
		if r.target.Discussion != nil {
			return nil
		}
		if p.thread != nil {
			p.flip = !p.flip
			p.title = replyTitle(*p.thread, p.flip)
			return nil
		}
		if p.into != nil || p.comment.ReplyTo != "" {
			return nil
		}
		i := slices.Index(commentKinds, p.comment.Kind)
		p.comment.Kind = commentKinds[(i+1)%len(commentKinds)]
		p.title = commentTitle(p.comment)
		return nil
	case "ctrl+s":
		text := strings.TrimSpace(p.text.Value())
		if p.flip {
			a.warn("resolving goes to GitHub at once: ctrl+y posts the reply with it, tab keeps only the reply")
			return nil
		}
		r.popup = nil
		if p.into != nil {
			*p.into = text
			return a.save()
		}
		if text == "" {
			return nil
		}
		r.draft(r.written(p.comment, text), p.edit)
		return a.save()
	case "ctrl+y":
		if r.sending {
			a.warn("wait for GitHub to take the last one")
			return nil
		}
		text := strings.TrimSpace(p.text.Value())
		if r.target.Discussion != nil && text != "" {
			r.popup = nil
			c := p.comment
			c.Body = text
			return r.postDiscussionNow(a, c)
		}
		gh := r.forge(a)
		if p.thread != nil && p.flip && gh != nil {
			return r.replyAndFlip(a, gh, *p.thread, p.comment, text)
		}
		if gh == nil || text == "" || p.into != nil || r.opened == nil {
			a.warn("posting at once needs a pull request")
			return nil
		}
		if r.adrift[p.comment.ID] && hasSuggestion(text) {
			a.warn("the comment's line changed, so its suggestion can't go on it: ctrl+s keeps it for the review")
			return nil
		}
		r.popup = nil
		c := r.written(p.comment, text)
		r.draft(c, p.edit)
		r.sending = true
		ref, head := *r.target.Pull, r.opened.Commits.Head
		return a.do(func(ctx context.Context) tea.Msg {
			if c.ReplyTo != "" {
				_, id, _ := strings.Cut(c.ReplyTo, ":")
				n, err := strconv.ParseInt(id, 10, 64)
				if err != nil {
					return postedMsg{id: c.ID, err: fmt.Errorf("reading the thread's comment id: %w", err)}
				}
				return postedMsg{id: c.ID, err: gh.Reply(ctx, ref.Repo, ref.Number, n, text)}
			}
			return postedMsg{id: c.ID, err: gh.PostComment(ctx, ref.Repo, ref.Number, head, newComment(c))}
		})
	}
	if p.text.key(a, msg) == textClosed {
		r.popup = nil
	}
	return nil
}

// draft keeps c as a draft, in place of the one at edit unless that is
// negative.
func (r *review) draft(c store.Comment, edit int) {
	if edit >= 0 && edit < len(r.state.Comments) {
		r.state.Comments[edit] = c
		return
	}
	r.state.Comments = append(r.state.Comments, c)
}

// markSent takes the comments GitHub has out of the drafts. Until it answers
// they stay drafts, so a failure loses none and nothing goes out twice.
func (r *review) markSent(ids ...string) {
	for i, c := range r.state.Comments {
		if slices.Contains(ids, c.ID) {
			r.state.Comments[i].Sent = true
		}
	}
}

// replyAndFlip posts a reply, if there is text, then resolves or reopens its
// thread.
func (r *review) replyAndFlip(a *App, gh *forge.Client, t forge.Thread, c store.Comment, text string) tea.Cmd {
	if r.target.Pull == nil || len(t.Comments) == 0 {
		return nil
	}
	r.popup = nil
	ref := *r.target.Pull
	replied := text != ""
	if replied {
		c.Body = text
		r.draft(c, -1)
		r.sending = true
	}
	return a.do(func(ctx context.Context) tea.Msg {
		done := resolvedMsg{thread: t.ID, where: threadWhere(t), resolved: !t.Resolved, replied: replied}
		if replied {
			if err := gh.Reply(ctx, ref.Repo, ref.Number, t.Comments[0].ID, text); err != nil {
				done.err = err
				return done
			}
			done.sent = c.ID
		}
		done.err = gh.Resolve(ctx, t.ID, !t.Resolved)
		return done
	})
}

func newComment(c store.Comment) forge.NewComment {
	side := forge.SideRight
	if c.Side == store.SideBase {
		side = forge.SideLeft
	}
	n := forge.NewComment{Path: c.Path, Side: side, Line: max(c.Line, c.EndLine), Body: commentBody(c)}
	if c.EndLine > c.Line {
		n.StartLine = c.Line
	}
	return n
}

// commentBody is what GitHub shows: the kind first, so the author knows a
// nit from a blocker.
func commentBody(c store.Comment) string {
	switch c.Kind {
	case store.KindBlocking, store.KindQuestion, store.KindNit:
		return after("**"+string(c.Kind)+"**:", c.Body)
	case store.KindNote:
	}
	return c.Body
}

func (r *review) popupView(a *App, width, height int) string {
	s := a.styles
	p := r.popup
	w := min(width-8, proseMax)
	var body [][2]string
	var rows []string
	tone := toneContext
	title := p.title
	switch p.kind {
	case popupText:
		end := min(p.top+height-6, len(p.lines))
		for _, l := range p.lines[p.top:end] {
			rows = append(rows, clip(l, w-4))
		}
		body = [][2]string{{"j k", "scroll"}, {"esc", "close"}}
	case popupCompose:
		rows = p.text.rows(s, w-4, min(8, height-8))
		switch {
		case p.thread != nil && p.thread.Resolved:
			body = append(body, [2]string{"tab", "reply / reopen"})
		case p.thread != nil:
			body = append(body, [2]string{"tab", "reply / resolve"})
		case p.into == nil && p.note == nil && p.comment.ReplyTo == "":
			body = append(body, [2]string{"tab", "kind"})
			if p.comment.Side == store.SideHead && r.target.Discussion == nil {
				body = append(body, [2]string{"ctrl+g", "suggest"})
			}
		}
		if r.target.Pull != nil && p.into == nil && p.note == nil {
			body = append(body, [2]string{"ctrl+s", "keep for the review"}, [2]string{"ctrl+y", "post now"})
		} else {
			body = append(body, [2]string{"ctrl+s", "save"})
		}
		body = append(body, p.text.keys("cancel")...)
	case popupSearch:
		if title == "" {
			title = "search"
		}
		rows = []string{s.body.Render("/") + p.text.line(s, w-5)}
		body = append([][2]string{{"⏎", "find"}}, p.text.keys("close")...)
	case popupFind:
		rows = append(rows, s.body.Render("> ")+p.text.line(s, w-6), "")
		for i, c := range p.filtered() {
			if i >= height-10 {
				break
			}
			line := "  " + clip(c, w-6)
			if i == p.cursor {
				line = s.cursor.Render("▸ " + clip(c, w-6))
			}
			rows = append(rows, line)
			a.mark(target{pane: onFinder, row: i}, rows[len(rows)-1:])
		}
		body = append([][2]string{{"⏎", "open"}}, p.text.keys("close")...)
	case popupAsk:
		tone = toneAI
		rows, body = r.askPopupBody(a, p, w, height)
		if m := a.opts.Config.AI.Model; m != "" {
			title += "  " + m
			if a.opts.Config.AI.Thinking != "" {
				title += " (" + string(a.opts.Config.AI.Thinking) + ")"
			}
		}
	case popupUnset:
	}
	return strings.Join(a.render(box{title: title, tone: tone, rows: rows, keys: body}, w, boxFocused), "\n")
}
