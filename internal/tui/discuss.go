package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/gefersonhess/trail/internal/protocol"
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
	case r.target.Pull == nil:
		return "only a pull request can be discussed"
	case r.opened == nil:
		return "the review isn't open yet"
	}
	if h, ok := a.opts.Config.Host(r.target.Pull.Host); !ok || !h.AI {
		return r.target.Pull.Host + " doesn't allow its code to go to the AI: allow it in settings"
	}
	return ""
}

func (r *review) openDiscuss(a *App, ctx askContext) tea.Cmd {
	if why := r.discussBlocked(a); why != "" {
		a.refuse("discuss this", why)
		return nil
	}
	text := newTextLine("")
	text.Placeholder = "say something about it to this session's agent"
	r.popup = &popup{
		kind:      popupDiscuss,
		title:     "discuss",
		text:      text,
		askCtx:    ctx,
		askScoped: ctx.extra != "",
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
	m := SessionMessage{
		Pull:  protocol.PullRequest{Host: r.target.Pull.Host, Repo: r.target.Pull.Repo, Number: r.target.Pull.Number},
		Title: r.title(), Head: r.opened.Commits.Head,
		About: wholeChange, Text: strings.TrimSpace(p.text.Value()), OthersMayRead: a.othersMayRead,
	}
	switch {
	case r.pull != nil:
		m.URL = r.pull.URL
	case r.stored != nil:
		m.URL = r.stored.URL
	}
	scoped := p.askScoped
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
		if err := a.discuss(m); err != nil {
			return discussedMsg{popup: p, err: fmt.Errorf("sending to the session's agent: %w", err)}
		}
		return discussedMsg{popup: p}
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
