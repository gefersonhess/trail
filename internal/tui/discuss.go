package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
)

// SessionMessage is what a reviewer says to the agent of the session the app is
// shown in, and the part of the review it is about (ADR 0042).
type SessionMessage struct {
	Pull  protocol.PullRequest
	Title string
	URL   string
	// Head is the commit under review.
	Head string
	// About names the part: a line, a function, a path or a thread.
	About string
	// Material is that part's code or conversation.
	Material string
	Text     string
	// OthersMayRead says the reviewer knows that more people than them can
	// read the session.
	OthersMayRead bool
}

// ErrOthersCanRead is Options.Discuss's answer when the session isn't private
// and the reviewer hasn't said yet that others may read the code.
var ErrOthersCanRead = errors.New("other people can read this session")

type discussedMsg struct {
	popup *popup
	err   error
}

// discussBlocked says why nothing can be sent to the session's agent, or ""
// when it can.
func (r *review) discussBlocked(a *App) string {
	switch {
	case r.Opened == nil:
		return "the review isn't open yet"
	case r.target.scope != scopeNone:
		return ""
	case r.target.Pull == nil:
		return "only a pull request can be discussed"
	}
	return a.chatBlocked(r.target.Pull.Host)
}

// hasChat reports whether an agent of Pi Roam's answers questions.
func (a *App) hasChat() bool { return a.opts.Discuss != nil || a.opts.OpenChat != nil }

func (r *review) openDiscuss(a *App, ctx askContext) tea.Cmd {
	if why := r.discussBlocked(a); why != "" {
		a.refuse("discuss this", why)
		return nil
	}
	text := newTextLine("")
	text.Placeholder = "say something about it to the agent"
	r.popup = &popup{
		kind:      popupDiscuss,
		title:     "discuss",
		text:      text,
		askCtx:    ctx,
		askScoped: ctx.extra != "",
		ownChat:   a.opts.Discuss == nil,
	}
	return nil
}

func (r *review) discussKey(a *App, msg tea.KeyMsg) tea.Cmd {
	p := r.popup
	if p.sending {
		if msg.String() == "esc" {
			r.popup = nil
		}
		return nil
	}
	switch msg.String() {
	case "tab":
		if p.askCtx.extra != "" {
			p.askScoped = !p.askScoped
		}
		return nil
	case "enter":
		if strings.TrimSpace(p.text.Value()) == "" {
			return nil
		}
		if p.othersCanRead {
			a.othersMayRead = true
		}
		return r.discuss(a)
	}
	if p.text.key(a, msg) == textClosed {
		r.popup = nil
	}
	return nil
}

func (r *review) discuss(a *App) tea.Cmd {
	p := r.popup
	p.sending = true
	m := r.sessionMessage(a, strings.TrimSpace(p.text.Value()))
	scoped, send := p.askScoped, a.discuss
	if p.ownChat {
		send = a.openChat
	}
	if scoped {
		m.About, m.Material = p.askCtx.label, p.askCtx.extra
	} else {
		m.Material = r.material(a)
	}
	return a.do(func(ctx context.Context) tea.Msg {
		if !scoped {
			diffs, err := r.diffText(ctx, a)
			if err != nil {
				return discussedMsg{popup: p, err: err}
			}
			m.Material += "\nThe diff:\n" + diffs
		}
		if err := send(m); err != nil {
			return discussedMsg{popup: p, err: fmt.Errorf("sending to the session's agent: %w", err)}
		}
		return discussedMsg{popup: p}
	})
}

func (r *review) sessionMessage(a *App, text string) SessionMessage {
	m := SessionMessage{Title: r.title(), Head: r.Opened.Commits.Head, About: wholeChange, Text: text, OthersMayRead: a.othersMayRead}
	if p := r.target.Pull; p != nil {
		m.Pull = protocol.PullRequest{Host: p.Host, Repo: p.Repo, Number: p.Number}
	}
	switch {
	case r.target.scope != scopeNone:
		// Whoever reads the session already reads its folder's changes.
		m.OthersMayRead = true
	case r.Pull != nil:
		m.URL = r.Pull.URL
	case r.stored != nil:
		m.URL = r.stored.URL
	}
	return m
}

// sendToAgent sends the selected comments on the folder's changes to the
// session's agent, which wrote them or can fix them.
func (r *review) sendToAgent(a *App) tea.Cmd {
	comments := r.selected()
	switch {
	case r.Opened == nil || r.sending:
		return nil
	case len(comments) == 0 && r.State.Body == "":
		a.warn("no comment to send")
		return nil
	case r.placing(comments):
		a.warn("still finding your comments' lines: try again in a moment")
		return nil
	}
	r.sending = true
	m := r.sessionMessage(a, "Here is my review. Please address each comment.")
	m.About, m.Material = count(len(comments), "comment"), reviewing.Markdown(r.State, r.label())
	ids := make([]string, 0, len(comments))
	for _, c := range comments {
		ids = append(ids, c.ID)
	}
	return a.do(func(context.Context) tea.Msg {
		if err := a.discuss(m); err != nil {
			return sentMsg{err: fmt.Errorf("sending to the session's agent: %w", err)}
		}
		return sentMsg{sent: ids}
	})
}

func (r *review) discussed(a *App, msg discussedMsg) {
	msg.popup.sending = false
	switch {
	case errors.Is(msg.err, ErrOthersCanRead):
		msg.popup.othersCanRead = true
		if r.popup != msg.popup {
			a.warn("not sent: other people can read this session")
		}
	case msg.err != nil:
		a.fail("send that to the agent", msg.err)
	default:
		if r.popup == msg.popup {
			r.popup = nil
		}
		if msg.popup.ownChat {
			a.done("sent to the pull request's chat")
			return
		}
		a.done("sent to this session's agent")
	}
}

func (r *review) discussBody(a *App, p *popup, w int) ([]string, [][2]string) {
	s := a.styles
	inner := max(w-4, 24)
	about := wholeChange
	if p.askScoped {
		about = p.askCtx.label
	}
	rows := []string{s.muted.Render("about  ") + s.accentBold.Render(clip(about, max(inner-7, 16)))}
	if p.askScoped {
		code := strings.Split(p.askCtx.extra, "\n")
		const shown = 8
		for _, line := range code[:min(len(code), shown)] {
			rows = append(rows, s.muted.Render(clip("  "+line, inner)))
		}
		if len(code) > shown {
			rows = append(rows, s.muted.Render(fmt.Sprintf("  +%d more lines", len(code)-shown)))
		}
	}
	rows = append(rows, "", s.body.Render("> ")+p.text.line(s, inner-2), "")
	send := "send"
	switch {
	case p.sending:
		return append(rows, s.muted.Render("sending…")), [][2]string{{"esc", "close"}}
	case p.othersCanRead:
		send = "send anyway"
		rows = append(rows, wrapIn(lipgloss.NewStyle().Inherit(s.warn),
			"Not sent yet: other people can open this session. They would read this code, whether or not their GitHub token allows it.", inner)...)
	}
	keys := [][2]string{{"⏎", send}}
	if p.askCtx.extra != "" {
		keys = append(keys, [2]string{"tab", "whole change"})
	}
	return rows, append(keys, p.text.keys("close")...)
}
