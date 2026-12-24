package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/gefersonhess/trail/internal/protocol"
)

const (
	// cornerMax is how wide a message in the corner gets.
	cornerMax = 60
	// cornerErrors is how many errors the corner shows at once, and
	// cornerLines how many lines each text in it takes.
	cornerErrors = 3
	cornerLines  = 3
	// messagesKept bounds the errors and warnings the messages box lists.
	messagesKept = 200
)

type level int

const (
	// levelDone says what was done.
	levelDone level = iota
	// levelWarning says a key had nothing to do, or not yet.
	levelWarning
	levelError
)

// message is one thing the app tells the reviewer, in the top right corner
// (ADR 0029).
type message struct {
	level level
	text  string
	// why is an error's reason.
	why string
	at  time.Time
}

func (m message) mark() string {
	switch m.level {
	case levelError:
		return "✗ "
	case levelWarning:
		return "⚠ "
	case levelDone:
	}
	return "✓ "
}

func (m message) String() string {
	if m.why == "" {
		return m.text
	}
	return m.text + ": " + m.why
}

// messages is the box that lists the errors and warnings so far, the newest
// first. top is its first row; free is true once it was scrolled away from
// the selected message.
type messages struct {
	cursor, top int
	free        bool
}

// done says what was done, until the next key.
func (a *App) done(text string) {
	a.notice = message{level: levelDone, text: text}
}

// warn says a key had nothing to do, until the next key.
func (a *App) warn(text string) {
	a.notice = message{level: levelWarning, text: text, at: time.Now()}
	a.record(a.notice)
}

// fail says something didn't work, until the reviewer hides it. what
// completes "couldn't".
func (a *App) fail(what string, err error) {
	a.logErr("app.failed", fmt.Errorf("couldn't %s: %w", what, err))
	a.refuse(what, errorText(err))
}

// refuse is fail for what can't work until the reviewer changes something,
// such as a setting.
func (a *App) refuse(what, why string) {
	m := message{level: levelError, text: "couldn't " + what, why: strings.TrimSpace(why), at: time.Now()}
	a.errors = append(without(a.errors, m), m)
	a.record(m)
}

func (a *App) record(m message) {
	if a.messages != nil && a.messages.cursor < len(a.log) {
		a.messages.cursor++
	}
	a.log = append(without(a.log, m), m)
	a.log = a.log[max(len(a.log)-messagesKept, 0):]
	if a.messages != nil {
		a.messages.cursor = min(a.messages.cursor, len(a.log)-1)
	}
}

// without is list less what says the same as m, which is shown again as new.
func without(list []message, m message) []message {
	return slices.DeleteFunc(slices.Clone(list), func(old message) bool {
		return old.level == m.level && old.text == m.text && old.why == m.why
	})
}

// errorText is what the reviewer reads for err: the server's own message for
// an error answer, the whole chain otherwise.
func errorText(err error) string {
	var answer protocol.ErrorObject
	if errors.As(err, &answer) {
		return answer.Message
	}
	return err.Error()
}

// loadSaved is what fails when a review opens without its saved state.
const loadSaved = "load your saved drafts and progress"

func noGitHub(host string) string { return "no GitHub for " + host }

func noClone(repo string) string {
	return "no clone of " + repo + " yet: trail watch makes it on its next poll"
}

// openMessages opens the messages box, which shows the corner's errors too.
func (a *App) openMessages() {
	a.messages = &messages{}
	a.errors = nil
}

func (a *App) messagesKey(msg tea.KeyMsg) tea.Cmd {
	m := a.messages
	cmd, _, _ := a.keys.feed(msg.String(), messagesMap.commands(), false)
	last := max(len(a.log)-1, 0)
	switch cmd {
	case "esc", "q", "-", "gm":
		a.messages = nil
	case "j", "down":
		m.cursor, m.free = min(m.cursor+1, last), false
	case "k", "up":
		m.cursor, m.free = max(m.cursor-1, 0), false
	case "gg":
		m.cursor, m.free = 0, false
	case "G":
		m.cursor, m.free = last, false
	case "ctrl+d":
		m.top, m.free = m.top+10, true
	case "ctrl+u":
		m.top, m.free = max(m.top-10, 0), true
	case "y":
		if len(a.log) > 0 {
			picked := a.log[last-m.cursor]
			what := "the warning"
			if picked.level == levelError {
				what = "the error"
			}
			return copyText(a, picked.String(), what)
		}
	}
	return nil
}

// messagesOverlay draws the messages box centred over lines, the screen. The
// selected message shows all of its text, the others one line.
func (a *App) messagesOverlay(lines []string, height int) []string {
	s, m := a.styles, a.messages
	w := max(min(a.width-4, proseMax), 8)
	inner := w - 4
	var rows []string
	from, to := 0, 0
	for i, msg := range slices.Backward(a.log) {
		at := len(a.log) - 1 - i
		start := len(rows)
		head := msg.at.Format("15:04") + "  "
		if at == m.cursor {
			rows = append(rows, s.cursor.Render(cell(msg.mark()+head+msg.text, inner, false)))
			indent := strings.Repeat(" ", lipgloss.Width(msg.mark()+head))
			body := msg.why
			if lipgloss.Width(msg.text) > inner-len(indent) {
				body = strings.TrimSpace(msg.text + "\n" + body)
			}
			if body != "" {
				for _, l := range wrapIn(s.body, body, inner-len(indent)) {
					rows = append(rows, s.body.Render(indent)+l)
				}
			}
			from, to = start, len(rows)
		} else {
			rest := strings.Join(strings.Fields(msg.String()), " ")
			rows = append(rows, a.markStyle(msg.level).Render(msg.mark())+s.muted.Render(head)+
				s.body.Render(clip(rest, inner-lipgloss.Width(msg.mark()+head))))
		}
		a.mark(target{pane: onMessages, row: at}, rows[start:])
	}
	if len(rows) == 0 {
		rows = []string{s.muted.Render("no errors or warnings so far")}
	}
	room := min(len(rows), max(height-4, 1))
	if !m.free {
		m.top = min(max(m.top, to-room), from)
	}
	m.top = max(min(m.top, len(rows)-room), 0)
	b := a.render(box{
		title: "messages", tag: count(len(a.log), "message"), tone: toneContext,
		rows: rows[m.top : m.top+room], keys: messagesMap.edge(),
	}, w, boxFocused)
	return place(lines, b, w, height, a.width)
}

func (a *App) markStyle(l level) lipgloss.Style {
	s := a.styles
	switch l {
	case levelError:
		return s.danger
	case levelWarning:
		return s.body.Foreground(s.p.Warn)
	case levelDone:
	}
	return s.ok
}

type cornerRow struct {
	level level
	text  string
	style func(lipgloss.Style) lipgloss.Style
}

// corner draws the errors not yet hidden, the newest first, and the last
// notice over the top right of lines, the screen.
func (a *App) corner(lines []string, height int) []string {
	a.pointer.corner = region{}
	room := min(cornerMax, a.width-8)
	if room < 8 || len(a.errors) == 0 && a.notice.text == "" {
		return lines
	}
	bold := func(st lipgloss.Style) lipgloss.Style { return st.Bold(true) }
	plain := func(st lipgloss.Style) lipgloss.Style { return st.Foreground(a.styles.p.Text) }
	var rows []cornerRow
	add := func(l level, mark, text string, style func(lipgloss.Style) lipgloss.Style) {
		wrapped := strings.Split(ansi.Wrap(text, room-2, ""), "\n")
		if len(wrapped) > cornerLines {
			wrapped = wrapped[:cornerLines]
			wrapped[cornerLines-1] = clip(wrapped[cornerLines-1], room-3) + "…"
		}
		for i, line := range wrapped {
			if i > 0 {
				mark = "  "
			}
			rows = append(rows, cornerRow{l, mark + strings.TrimRight(line, " "), style})
		}
	}
	shown := a.errors[max(len(a.errors)-cornerErrors, 0):]
	for _, m := range slices.Backward(shown) {
		add(levelError, m.mark(), m.text, bold)
		if m.why != "" {
			add(levelError, "  ", m.why, plain)
		}
	}
	if len(shown) > 0 {
		hint := "gm shows all of it"
		if more := len(a.errors) - len(shown); more > 0 {
			hint = fmt.Sprintf("%d more · gm shows them", more)
		}
		if a.textBox() == nil && a.messages == nil {
			hint = "esc hides · " + hint
		}
		rows = append(rows, cornerRow{levelError, "  " + hint, func(st lipgloss.Style) lipgloss.Style { return st }})
	}
	errorRows := len(rows)
	if a.notice.text != "" {
		add(a.notice.level, a.notice.mark(), a.notice.text, bold)
	}
	rows = rows[:min(len(rows), max(height-2, 0))]
	w := 0
	for _, r := range rows {
		w = max(w, lipgloss.Width(r.text))
	}
	drawn := make([]string, len(rows))
	for i, r := range rows {
		color, soft := a.cornerColors(r.level)
		bg := a.styles.body.Background(soft)
		drawn[i] = bg.Foreground(color).Render("▌ ") + r.style(bg.Foreground(color)).Render(cell(r.text, w, false)) + bg.Render(" ")
	}
	left := a.width - w - 5
	a.pointer.corner = region{x: left, y: 2, w: w + 3, h: min(errorRows, len(rows))}
	return placeAt(lines, drawn, w+3, height, a.width, 1, left)
}

func (a *App) cornerColors(l level) (color, soft lipgloss.Color) {
	p := a.styles.p
	switch l {
	case levelError:
		return p.Danger, p.DangerSoft
	case levelWarning:
		return p.Warn, p.WarnSoft
	case levelDone:
	}
	return p.Ok, p.Panel
}

// failed is why a pane has nothing to show, in the place of what is missing.
func (s styles) failed(why string) string {
	return s.danger.Render("✗ " + why)
}
