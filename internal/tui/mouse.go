package tui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	// wheelLines is how many lines of text one tick of the wheel scrolls.
	wheelLines = 3
	// doubleClick is how close two clicks on one thing are when they open it.
	doubleClick = 400 * time.Millisecond
)

// The names of what a click can land on besides the boxes that take the
// focus, which go by their pane's name.
const (
	onScreenTab  = "screen tab"
	onFinder     = "finder"
	onMessages   = "messages"
	onTalk       = "conversation"
	onFinding    = "finding"
	onDiscussion = "discussion"
	onBody       = "body"
)

// target is what is drawn somewhere on screen: a box, and one of its items
// by index, or -1 where the box has none.
type target struct {
	pane string
	row  int
	// inline is a box under a diff line, a comment or a thread.
	inline bool
}

// hit is a target and the column it starts at.
type hit struct {
	target
	x int
}

// pointer is what the mouse needs to know between two frames.
type pointer struct {
	// marks are the targets named in the frame being drawn, and hits where
	// each row of the last frame has them.
	marks []target
	hits  [][]hit
	// corner is where the errors in the corner are.
	corner region
	// tops are the first row each list showed, and held the list that keeps
	// it: one that was clicked, so its rows don't move under the pointer.
	tops map[string]int
	held string

	pressed target
	at      time.Time
	// clicks counts quick clicks on pressed: the second opens it, and any
	// after that are ignored.
	clicks int
}

// region is a rectangle of the screen's cells.
type region struct{ x, y, w, h int }

func (r region) has(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

// Rows carry their target through layout as an escape sequence no terminal
// acts on: it takes no cells, so scrolling, cutting and placing boxes side by
// side move it with its row. scan takes them all out before drawing.
const (
	markStart = "\x1b["
	markEnd   = ";7411z"
)

// mark starts every one of lines with t. A mark put in later is further
// left, so a row's own target wins over its box's.
func (a *App) mark(t target, lines []string) {
	if len(lines) == 0 {
		return
	}
	a.pointer.marks = append(a.pointer.marks, t)
	id := markStart + strconv.Itoa(len(a.pointer.marks)-1) + markEnd
	for i := range lines {
		lines[i] = id + lines[i]
	}
}

// scan takes the marks out of lines, and has the screen's hits be theirs.
func (a *App) scan(lines []string) []string {
	out := make([]string, len(lines))
	hits := make([][]hit, len(lines))
	for i, l := range lines {
		out[i], hits[i] = a.pointer.unmark(l)
	}
	a.pointer.hits = hits
	return out
}

func (p *pointer) unmark(line string) (string, []hit) {
	var b strings.Builder
	var hits []hit
	x := 0
	for {
		before, after, ok := strings.Cut(line, markEnd)
		at := strings.LastIndex(before, markStart)
		if !ok || at < 0 {
			if hits == nil {
				return line, nil
			}
			b.WriteString(line)
			return b.String(), hits
		}
		b.WriteString(before[:at])
		x += lipgloss.Width(before[:at])
		if id, err := strconv.Atoi(before[at+len(markStart):]); err == nil && id >= 0 && id < len(p.marks) {
			hits = append(hits, hit{target: p.marks[id], x: x})
		}
		line = after
	}
}

// under is the target at a cell of the screen, and how far into it the cell
// is.
func (a *App) under(x, y int) (target, int, bool) {
	row := y - 1
	var hits []hit
	if y == 0 {
		_, hits = a.pointer.unmark(a.header())
	} else if row >= 0 && row < len(a.pointer.hits) {
		hits = a.pointer.hits[row]
	}
	for _, h := range slices.Backward(hits) {
		if h.x <= x {
			return h.target, x - h.x, true
		}
	}
	return target{}, 0, false
}

// scrollList keeps line at of the list called name in view within height
// lines.
func (a *App) scrollList(name string, lines []string, at, height int) []string {
	if len(lines) <= height || height <= 0 {
		return lines
	}
	top := max(0, min(at-height/2, len(lines)-height))
	if was := a.pointer.tops[name]; a.pointer.held == name && at >= was && at < was+height {
		top = min(was, len(lines)-height)
	}
	if a.pointer.tops == nil {
		a.pointer.tops = map[string]int{}
	}
	a.pointer.tops[name] = top
	return lines[top : top+height]
}

func (a *App) mouse(msg tea.MouseMsg) tea.Cmd {
	if a.messages == nil && a.pointer.corner.has(msg.X, msg.Y) {
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			a.settle()
			a.openMessages()
		}
		return nil
	}
	t, off, ok := a.under(msg.X, msg.Y)
	switch msg.Action {
	case tea.MouseActionMotion:
		if ok && msg.Button == tea.MouseButtonLeft {
			return a.drag(t)
		}
		return nil
	case tea.MouseActionRelease:
		return nil
	case tea.MouseActionPress:
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		by := 1
		if msg.Button == tea.MouseButtonWheelUp {
			by = -1
		}
		a.settle()
		return a.wheel(t, by)
	case tea.MouseButtonLeft:
		return a.pressed(t, off, ok)
	case tea.MouseButtonNone, tea.MouseButtonMiddle, tea.MouseButtonRight, tea.MouseButtonWheelLeft,
		tea.MouseButtonWheelRight, tea.MouseButtonBackward, tea.MouseButtonForward, tea.MouseButton10, tea.MouseButton11:
	}
	return nil
}

// pressed answers the button going down off cells into t; ok is false when
// nothing is there.
func (a *App) pressed(t target, off int, ok bool) tea.Cmd {
	a.settle()
	if t != a.pointer.pressed || time.Since(a.pointer.at) >= doubleClick {
		a.pointer.clicks = 0
	}
	a.pointer.pressed, a.pointer.at = t, time.Now()
	a.pointer.clicks++
	if !ok || a.pointer.clicks > 2 {
		return nil
	}
	return a.click(t, off, a.pointer.clicks == 2)
}

// settle drops what a key would: the notice and a half-typed command.
func (a *App) settle() {
	a.notice = message{}
	a.keys.reset()
	a.gHeld = false
	a.pointer.held = ""
}

func (a *App) press(k tea.KeyType) tea.Cmd {
	return a.key(tea.KeyMsg{Type: k})
}

func (a *App) focusPane(name string) {
	layout, panes := a.layout()
	a.setFocus(layout, panes, name)
}

// click selects what is under the pointer, and a double click opens it as ⏎
// does.
func (a *App) click(t target, off int, double bool) tea.Cmd {
	if a.messages != nil {
		if t.pane == onMessages {
			a.messages.cursor, a.messages.free = t.row, true
		}
		return nil
	}
	if a.help != nil || a.typing() && t.pane != onFinder {
		return nil
	}
	var cmd tea.Cmd
	switch t.pane {
	case onScreenTab:
		a.switchScreen(screens[t.row])
		return a.entered()
	case onFinder:
		if a.review != nil && a.review.popup != nil {
			a.review.popup.cursor = t.row
		}
	case "inbox", "repositories", "pull requests":
		a.focusPane(t.pane)
		if t.row >= 0 && a.clickInbox(t, off) {
			a.pointer.clicks = 0
			return nil
		}
	case "categories", "settings":
		a.focusPane(t.pane)
		if t.row >= 0 && t.pane == "categories" {
			a.settings.category = t.row
		} else if t.row >= 0 {
			a.setRowCursor(t.row)
		}
	default:
		if a.review == nil {
			return nil
		}
		var done bool
		if cmd, done = a.review.click(a, t, off); done {
			a.pointer.clicks = 0
			return cmd
		}
	}
	a.pointer.held = t.pane
	if double && t.row >= 0 {
		return tea.Batch(cmd, a.press(tea.KeyEnter))
	}
	return cmd
}

// foldAt reports whether off is on the ▸ of a row that folds, which is at.
func foldAt(off, at int) bool { return off >= at && off < at+2 }

// clickInbox selects a row of one of the inbox's boxes. It reports whether
// that was all the click is for.
func (a *App) clickInbox(t target, off int) bool {
	in := &a.inbox
	switch t.pane {
	case "inbox":
		if a.opts.Page {
			in.pickSection(t.row)
			return false
		}
		in.section, in.cursor = t.row, 0
	case "repositories":
		choices := a.repoChoices()
		if t.row >= len(choices) {
			return true
		}
		in.repo, in.cursor = choices[t.row], 0
		if in.repo.owner != "" && in.repo.repo == "" && foldAt(off, 4) {
			a.fold()
			return true
		}
	default:
		in.cursor = t.row
	}
	return false
}

// click selects a row of one of the review's boxes. It reports whether that
// was all the click is for, so a second one doesn't press ⏎.
func (r *review) click(a *App, t target, off int) (tea.Cmd, bool) {
	switch t.pane {
	case "review":
		r.focusRail(a)
		if t.row < 0 {
			return nil, true
		}
		r.wb.cursor = t.row
		if it := r.currentRailItem(); (it.kind == railPath || it.kind == railFiles) && foldAt(off, 0) {
			r.toggleFold(it)
			a.pointer.held = t.pane
			return r.syncPreview(a), true
		}
		return r.syncPreview(a), false
	case "diff":
		a.focusPane("diff")
		if t.row < 0 || !r.showsDiff() {
			return nil, true
		}
		r.pv.visual = -1
		r.pv.cursor = t.row
		if lines := r.lines(a); t.row < len(lines) && !t.inline {
			r.pv.col = colAt(lines[t.row].text, off-textAt(r.pv.side))
		}
		r.pv.clamp(a)
		if t.inline {
			a.focusPane("this line")
		}
		return r.markSeen(a), true
	case "threads", "commits", "send", "ai":
		a.focusPane(t.pane)
		if t.row < 0 {
			return nil, true
		}
		return r.clickList(a, t, off)
	case onTalk:
		if t.row < 0 {
			return nil, true
		}
		if r.target.Discussion != nil {
			r.dv.body.selecting = false
			r.enterThread(a)
		} else {
			a.focusPane("threads")
		}
		r.threads.talk.on, r.threads.talk.selecting = true, false
		r.threads.talk.row = t.row
		return nil, true
	case onFinding:
		a.focusPane("ai")
	case onDiscussion:
		r.dv.body.selecting = false
		r.dv.focus = discFocusRail
		r.threads.talk = talkCursor{}
		if t.row < 0 || t.row == r.dv.cursor {
			return nil, t.row < 0
		}
		r.dv.cursor = t.row
		r.threads.top = 0
		return r.markShownRead(a), false
	case onBody:
		r.threads.talk = talkCursor{}
		r.dv.focus = discFocusBody
		r.dv.body.selecting = false
		if t.row >= 0 {
			r.dv.body.row = t.row
		}
	}
	return nil, true
}

func (r *review) clickList(a *App, t target, off int) (tea.Cmd, bool) {
	switch t.pane {
	case "threads":
		r.threads.talk = talkCursor{}
		if r.threads.at != t.row {
			r.threads.at, r.threads.top = t.row, 0
			return r.showThreads(a), false
		}
	case "commits":
		r.cl.at = t.row
	case "send":
		r.send.asking = nil
		r.send.at = t.row
		if foldAt(off, 2) {
			a.pointer.held = t.pane
			return r.sendKey(a, " "), true
		}
	case "ai":
		if r.aiPane.at != t.row {
			r.aiPane.at, r.aiPane.top = t.row, 0
			return r.showFinding(a), false
		}
	}
	return nil, false
}

// drag selects lines from where the button went down to t, as V does.
func (a *App) drag(t target) tea.Cmd {
	from := a.pointer.pressed
	r := a.review
	if t.pane != from.pane || t.row < 0 || from.row < 0 || r == nil || a.messages != nil || a.help != nil || a.typing() {
		return nil
	}
	var c *talkCursor
	switch t.pane {
	case "diff":
		if t.row == from.row && r.pv.visual < 0 {
			return nil
		}
		a.focusPane("diff")
		r.pv.visual, r.pv.cursor = from.row, t.row
		r.pv.clamp(a)
		return r.markSeen(a)
	case onTalk:
		c = &r.threads.talk
	case onBody:
		c = &r.dv.body
	default:
		return nil
	}
	if t.row != from.row || c.selecting {
		c.selecting, c.anchor, c.row = true, from.row, t.row
	}
	return nil
}

// wheel scrolls the text under the pointer, or moves through the list there.
func (a *App) wheel(t target, by int) tea.Cmd {
	lines := by * wheelLines
	r := a.review
	switch {
	case a.messages != nil:
		a.messages.top, a.messages.free = max(a.messages.top+lines, 0), true
		return nil
	case a.help != nil:
		a.help.top = max(a.help.top+lines, 0)
		return nil
	case a.typing():
		return a.wheelTyping(by)
	}
	switch t.pane {
	case "pull requests", "settings":
		a.focusPane(t.pane)
		return a.wheelList(by)
	}
	if r == nil {
		return nil
	}
	switch t.pane {
	case "diff":
		if !r.showsDiff() {
			r.wb.previewTop = max(r.wb.previewTop+lines, 0)
			return nil
		}
		a.focusPane("diff")
		return r.scrollDiff(a, lines)
	case "review":
		r.focusRail(a)
		return a.wheelList(by)
	case "threads":
		r.threads.talk = talkCursor{}
		a.focusPane(t.pane)
		return a.wheelList(by)
	case "commits", "send", "ai":
		a.focusPane(t.pane)
		return a.wheelList(by)
	case onDiscussion:
		r.threads.talk = talkCursor{}
		r.dv.focus = discFocusRail
		return a.wheelList(by)
	case onFinding:
		r.aiPane.top = max(r.aiPane.top+lines, 0)
	case onTalk:
		if r.threads.talk.on {
			r.threads.talk.row = max(r.threads.talk.row+lines, 0)
		} else {
			r.threads.top = max(r.threads.top+lines, 0)
		}
	case onBody:
		if r.focusOf() == discFocusBody {
			r.dv.body.row = max(r.dv.body.row+lines, 0)
		} else {
			r.dv.bodyTop = max(r.dv.bodyTop+lines, 0)
		}
	}
	return nil
}

func (a *App) wheelList(by int) tea.Cmd {
	if by < 0 {
		return a.press(tea.KeyUp)
	}
	return a.press(tea.KeyDown)
}

// wheelTyping scrolls the popup on screen with its arrow keys, which never
// type anything.
func (a *App) wheelTyping(by int) tea.Cmd {
	n := 1
	if r := a.review; a.screen == screenReview && r != nil && r.popup != nil && (r.popup.kind == popupText || r.popup.kind == popupAsk) {
		n = wheelLines
	}
	var cmds []tea.Cmd
	for range n {
		cmds = append(cmds, a.wheelList(by))
	}
	return tea.Batch(cmds...)
}

// scrollDiff moves the diff by lines and leaves the cursor on its line until
// that would leave the screen. At either end the cursor moves instead.
func (r *review) scrollDiff(a *App, lines int) tea.Cmd {
	pv := &r.pv
	dl := r.lines(a)
	h := a.bodyHeight()
	top := max(0, min(pv.top+lines, len(dl)-h))
	if top == pv.top {
		pv.cursor += lines
		pv.clamp(a)
		return r.markSeen(a)
	}
	pv.top = top
	pv.cursor = max(pv.cursor, top)
	file, used := pv.current().file, 0
	for i := top; i < min(pv.cursor, len(dl)); i++ {
		used += 1 + len(r.inlineBoxes(a, file, dl[i], pv.drawnW, false, false))
		if used >= h {
			pv.cursor = i
		}
	}
	return r.markSeen(a)
}
