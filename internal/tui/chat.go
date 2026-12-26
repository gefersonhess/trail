package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

type chatOpenedMsg struct{ err error }

// chatKey is gc: the chat of the pull request on screen, or under the inbox's
// cursor, whose review it opens too: the agent reads the one on screen.
func (a *App) chatKey() tea.Cmd {
	m := SessionMessage{}
	var open tea.Cmd
	switch r := a.review; {
	case a.screen == screenReview && r != nil && r.target.Pull != nil:
		if why := r.discussBlocked(a); why != "" {
			a.refuse("open its chat", why)
			return nil
		}
		m = r.sessionMessage(a, "")
	case a.screen == screenInbox && a.inbox.cursor < len(a.sectionPulls()):
		p := a.sectionPulls()[a.inbox.cursor]
		if p.IsDiscussion() {
			a.warn("only a pull request has a chat")
			return nil
		}
		if why := a.chatBlocked(p.Host); why != "" {
			a.refuse("open its chat", why)
			return nil
		}
		m, open = chatOf(p), a.openPull(p)
	default:
		a.warn("only a pull request has a chat")
		return nil
	}
	a.done(fmt.Sprintf("opening the chat of #%d", m.Pull.Number))
	return tea.Batch(open, a.do(func(context.Context) tea.Msg { return chatOpenedMsg{err: a.openChat(m)} }))
}

func chatOf(p store.Pull) SessionMessage {
	return SessionMessage{
		Pull:  protocol.PullRequest{Host: p.Host, Repo: p.Repo, Number: p.Number},
		Title: p.Title, URL: p.URL, Head: p.HeadSHA,
	}
}

// chatBlocked says why host's code can't go to an agent, or "" when it can.
func (a *App) chatBlocked(host string) string {
	if h, ok := a.opts.Config.Host(host); !ok || !h.AI {
		return host + " doesn't allow its code to go to the AI: allow it in settings"
	}
	return ""
}

// fixKey is gf: the thread in focus goes to the chat of the reviewer's own
// pull request, for its agent to fix.
func (r *review) fixKey(a *App) tea.Cmd {
	cur := r.currentRailItem()
	switch {
	case r.diffFocused(a):
		return r.onThread(a, r.lines(a), r.fix)
	case cur.kind == railThreads:
		if threads := r.shownThreads(); r.threads.at < len(threads) {
			return r.fix(a, threads[r.threads.at])
		}
	case cur.kind == railThread:
		if t, ok := r.threadByID(cur.threadID); ok {
			return r.fix(a, t)
		}
	}
	a.warn("gf needs a thread: pick one")
	return nil
}

func (r *review) fix(a *App, t forge.Thread) tea.Cmd {
	if r.pull == nil || r.pull.Author != r.viewer {
		a.warn("gf fixes only your own pull requests: i asks the agent about the thread")
		return nil
	}
	about := threadAskContext(t)
	if doc := r.diffs[t.Path]; doc != nil && t.Line > 0 {
		at := findingLineIndex(doc.lines, t.Line)
		lines := doc.lines[max(at-5, 0):min(at+6, len(doc.lines))]
		about.extra += "\n\nThe code there:\n" + strings.TrimRight(unified(lines), "\n")
	}
	cmd := r.openDiscuss(a, about)
	if r.popup != nil && r.popup.kind == popupDiscuss {
		r.popup.title, r.popup.ownChat = "fix this", true
		r.popup.text = newTextLine("Fix this, and show me the change before you commit or push it.")
	}
	return cmd
}
