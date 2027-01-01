//go:build integration

package tui_test

import (
	"context"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
)

var shopSeven = protocol.PullRequest{Host: "github.com", Repo: "acme/shop", Number: 7}

// runWithChats shows the inbox in the plugin's own app, where every pull
// request can have a chat.
func runWithChats(t *testing.T, gh *fakeGitHub, aiAllowed bool) (*teatest.TestModel, session) {
	t.Helper()
	return runWithChatsIn(t, sharedInbox(t), gh, aiAllowed)
}

func runWithChatsIn(t *testing.T, db *store.Store, gh *fakeGitHub, aiAllowed bool) (*teatest.TestModel, session) {
	t.Helper()
	s := session{said: make(chan tui.SessionMessage, 4), answers: make(chan error, 4)}
	srv := gh.serve(t)
	client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "token", nil }, srv.Client())
	tm := runShared(t, tui.Options{
		Store: db, OpenChat: s.discuss,
		Forge:  func(string) *forge.Client { return client },
		Config: config.Config{Hosts: []config.Host{{Name: "github.com", AI: aiAllowed}}},
	}, oneRepo{dir: shopRepo(t), asked: make(chan protocol.PullRequest, 4)})
	waitForText(t, tm, "Add tax")
	return tm, s
}

func openSeven(t *testing.T, tm *teatest.TestModel) {
	t.Helper()
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	waitForAll(t, tm, "1 path through the change", "unresolved threads")
}

func TestChat_OpensWithoutSayingAnything(t *testing.T) {
	t.Parallel()
	tm, s := runWithChats(t, &fakeGitHub{}, true)
	tm.Type("gc")
	fromInbox := s.next(t)
	s.answers <- nil
	waitForAll(t, tm, "1 path through the change", "unresolved threads")
	tm.Type("gc")
	fromReview := s.next(t)
	s.answers <- nil
	quit(t, tm)
	assert.Equal(t, shopSeven, fromInbox.Pull)
	assert.Equal(t, "Add tax", fromInbox.Title)
	assert.Empty(t, fromInbox.Text)
	assert.Equal(t, shopSeven, fromReview.Pull)
	assert.Empty(t, fromReview.Text)
}

func TestChat_AQuestionGoesToThePullRequestsOwnChat(t *testing.T) {
	t.Parallel()
	tm, s := runWithChats(t, &fakeGitHub{}, true)
	openSeven(t, tm)
	tm.Send(runes("i"))
	waitForText(t, tm, "about  ")
	tm.Type("why a tenth?")
	tm.Send(enter)
	said := s.next(t)
	s.answers <- nil
	waitForText(t, tm, "sent to the pull request's chat")
	quit(t, tm)
	assert.Equal(t, "why a tenth?", said.Text)
}

func TestChat_FixThisSendsTheThreadAndItsCode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		mine bool
	}{
		{name: "the reviewer's own pull request", mine: true},
		{name: "somebody else's"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tm, s := runWithChats(t, &fakeGitHub{mine: tt.mine}, true)
			openSeven(t, tm)
			tm.Send(runes("T"))
			waitForText(t, tm, "1 resolved · open")
			if tt.mine {
				tm.Send(runes("}"))
				waitForText(t, tm, "return sum + sum/10")
			}
			tm.Type("gf")
			if !tt.mine {
				waitForText(t, tm, "only your own pull requests")
				quit(t, tm)
				assert.Empty(t, s.said)
				return
			}
			waitForText(t, tm, "fix this")
			tm.Send(enter)
			said := s.next(t)
			s.answers <- nil
			waitForText(t, tm, "sent to the pull request's chat")
			quit(t, tm)
			assert.Equal(t, "thread · shop.go:14", said.About)
			assert.Contains(t, said.Material, "does the tax round down?")
			assert.Contains(t, said.Material, "return sum + sum/10")
			assert.Contains(t, said.Text, "Fix this")
		})
	}
}

func TestChat_StaysClosedForAHostThatDoesntAllowIt(t *testing.T) {
	t.Parallel()
	tm, s := runWithChats(t, &fakeGitHub{}, false)
	tm.Type("gc")
	waitForText(t, tm, "doesn't allow")
	quit(t, tm)
	assert.Empty(t, s.said)
}

func TestChat_AfterAWeekAwayAsksForACatchUpNote(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	tests := []struct {
		name   string
		opened time.Time
		want   string
	}{
		{name: "away for ten days", opened: time.Now().Add(-10 * day), want: "Write me a catch-up note"},
		{name: "here yesterday", opened: time.Now().Add(-day), want: "Review this change"},
		{name: "never here", want: "Review this change"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := sharedInbox(t)
			require.NoError(t, db.SaveReviewState(t.Context(), store.PullKey("github.com", "acme/shop", 7),
				store.ReviewState{Opened: tt.opened, LastHead: "0123456789"}))
			tm, s := runWithChatsIn(t, db, &fakeGitHub{}, true)
			openSeven(t, tm)
			tm.Type("a")
			waitForText(t, tm, "about  ")
			tm.Send(enter)
			said := s.next(t)
			s.answers <- nil
			waitForText(t, tm, "sent to the pull request's chat")
			quit(t, tm)
			assert.Contains(t, said.Text, tt.want)
			missed := "The reviewer last had this open on"
			if tt.want == "Write me a catch-up note" {
				assert.Contains(t, said.Material, missed)
				assert.Contains(t, said.Material, "- commit ")
				return
			}
			assert.NotContains(t, said.Material, missed)
		})
	}
}

func TestChat_DrawsThePathInFocusOnACanvas(t *testing.T) {
	t.Parallel()
	tm, s := runWithChats(t, &fakeGitHub{}, true)
	openSeven(t, tm)
	tm.Type("gp")
	waitForText(t, tm, "gp needs a path")
	tm.Type("1gp")
	waitForText(t, tm, "draw this path")
	tm.Send(enter)
	said := s.next(t)
	s.answers <- nil
	waitForText(t, tm, "sent to the pull request's chat")
	quit(t, tm)
	assert.Contains(t, said.Text, "on a canvas")
	assert.Contains(t, said.Material, "Total (changed) shop.go:")
	assert.Regexp(t, `\d calls \d`, said.Material)
}
