//go:build integration

package tui_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/tui"
)

// session is the Pi Roam session the app is shown in.
type session struct {
	said    chan tui.SessionMessage
	answers chan error
}

func (s session) discuss(ctx context.Context, m tui.SessionMessage) error {
	s.said <- m
	select {
	case err := <-s.answers:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s session) next(t *testing.T) tui.SessionMessage {
	t.Helper()
	select {
	case m := <-s.said:
		return m
	case <-time.After(waitFor):
		t.Fatal("nothing reached the session")
		return tui.SessionMessage{}
	}
}

// runInSession opens the shop's pull request 7 beside a session's chat.
func runInSession(t *testing.T, aiAllowed bool) (*teatest.TestModel, session) {
	t.Helper()
	s := session{said: make(chan tui.SessionMessage, 4), answers: make(chan error, 4)}
	srv := (&fakeGitHub{}).serve(t)
	client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "token", nil }, srv.Client())
	github := oneRepo{dir: shopRepo(t), asked: make(chan protocol.PullRequest, 4)}
	tm := runShared(t, tui.Options{
		Store: sharedInbox(t), Discuss: s.discuss,
		Forge:  func(string) *forge.Client { return client },
		Config: config.Config{Hosts: []config.Host{{Name: "github.com", AI: aiAllowed}}},
	}, github)
	waitForText(t, tm, "Add tax")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForAll(t, tm, "1 path through the change", "unresolved threads")
	return tm, s
}

func TestDiscuss_SendsThePartUnderTheCursor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// keys lead to the part, each once the screen shows its text.
		keys         []tea.KeyMsg
		shows        []string
		about        string
		material     []string
		leftOut      string
		discussWhole bool
	}{
		{
			name: "a line in the diff", keys: []tea.KeyMsg{runes("1"), runes("]c")}, shows: []string{"return sum + sum/10", ""},
			about: "shop.go:", material: []string{"return sum + sum/10"},
		},
		{
			name: "a thread", keys: []tea.KeyMsg{runes("T")}, shows: []string{"1 resolved · open"},
			about: "thread · shop.go:14", material: []string{"alice: **question**: does the tax round down?", "marta: yes, on purpose"},
			leftOut: "rename Total",
		},
		{
			name: "the whole change instead", keys: []tea.KeyMsg{runes("T")}, shows: []string{"1 resolved · open"}, discussWhole: true,
			about: "whole change", material: []string{"Paths from entry points", "Checkout", "return sum + sum/10"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm, s := runInSession(t, true)
			for i, k := range tt.keys {
				tm.Send(k)
				waitForText(t, tm, tt.shows[i])
			}
			tm.Send(runes("i"))
			waitForText(t, tm, "about  ")
			if tt.discussWhole {
				tm.Send(tea.KeyMsg{Type: tea.KeyTab})
			}
			tm.Type("why a tenth?")
			tm.Send(enter)
			said := s.next(t)
			s.answers <- nil
			waitForText(t, tm, "sent to this session's agent")
			quit(t, tm)

			assert.Equal(t, protocol.PullRequest{Host: "github.com", Repo: "acme/shop", Number: 7}, said.Pull)
			assert.Equal(t, "why a tenth?", said.Text)
			assert.NotEmpty(t, said.Head)
			assert.Contains(t, said.About, tt.about)
			for _, want := range tt.material {
				assert.Contains(t, said.Material, want)
			}
			if tt.leftOut != "" {
				assert.NotContains(t, said.Material, tt.leftOut)
			}
		})
	}
}

func TestDiscuss_RailSendsThePathOrTheFunction(t *testing.T) {
	t.Parallel()
	tm, s := runInSession(t, true)
	abouts, path := map[string]string{}, ""
	for range 12 {
		tm.Send(runes("i"))
		waitForText(t, tm, "about  ")
		tm.Type("look")
		tm.Send(enter)
		m := s.next(t)
		s.answers <- nil
		waitForText(t, tm, "sent to this session's agent")
		abouts[m.About] = m.Material
		if strings.HasPrefix(m.About, "path · ") {
			path = m.Material
			tm.Send(runes("za"))
		}
		tm.Send(runes("j"))
	}
	quit(t, tm)

	assert.Contains(t, abouts, "whole change")
	assert.Contains(t, path, "Checkout")
	assert.Contains(t, path, "Total (changed)")
	total, ok := abouts["shop.go · Total"]
	require.True(t, ok, "%v", abouts)
	assert.Contains(t, total, "return sum + sum/10")
	assert.NotContains(t, total, "func Checkout", "a function is sent without the rest of its file")
}

func TestDiscuss_AsksBeforeOthersCanReadTheCode(t *testing.T) {
	t.Parallel()
	tm, s := runInSession(t, true)
	tm.Send(runes("T"))
	waitForText(t, tm, "1 resolved · open")
	tm.Send(runes("i"))
	tm.Type("why a tenth?")
	tm.Send(enter)
	assert.False(t, s.next(t).OthersMayRead)
	s.answers <- tui.ErrOthersCanRead
	waitForText(t, tm, "other people can open this session")
	tm.Send(enter)
	again := s.next(t)
	assert.True(t, again.OthersMayRead)
	assert.Equal(t, "why a tenth?", again.Text)
	s.answers <- nil
	waitForText(t, tm, "sent to this session's agent")

	tm.Send(runes("i"))
	tm.Type("and this?")
	tm.Send(enter)
	assert.True(t, s.next(t).OthersMayRead, "asked once per screen")
	s.answers <- nil
	quit(t, tm)
}

func TestDiscuss_KeepsWhatWasTypedWhenItCantBeSent(t *testing.T) {
	t.Parallel()
	tm, s := runInSession(t, true)
	tm.Send(runes("i"))
	tm.Type("why a tenth?")
	tm.Send(enter)
	s.next(t)
	s.answers <- errors.New("you may not send to this session's agent")
	waitForText(t, tm, "you may not send")
	assert.Contains(t, ansi.Strip(quit(t, tm)), "why a tenth?")
}

func TestDiscuss_QuittingDoesntWaitForTheSession(t *testing.T) {
	t.Parallel()
	tm, s := runInSession(t, true)
	tm.Send(runes("i"))
	tm.Type("why?")
	tm.Send(enter)
	s.next(t)
	quit(t, tm)
}

func TestDiscuss_SendsNothingFromAHostThatDoesntAllowIt(t *testing.T) {
	t.Parallel()
	tm, s := runInSession(t, false)
	tm.Send(runes("i"))
	waitForText(t, tm, "doesn't allow")
	tm.Send(alt("3"))
	waitForText(t, tm, "ai allowed")
	quit(t, tm)
	assert.Empty(t, s.said)
}
