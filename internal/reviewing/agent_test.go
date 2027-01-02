package reviewing_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

type ai struct {
	Blocked, Overview string
	CanAllow          bool
	Findings          []struct{ ID, Path, Text, State, Thread string }
	Asked             []struct {
		ID, Kind, Path, Question, Answer, Thread string
		Line                                     int
		Deeper                                   bool
	}
	Missed *struct{ Commits, Comments []string }
}

func (r *reviewer) ai(t *testing.T) ai {
	t.Helper()
	var out ai
	require.NoError(t, json.Unmarshal([]byte(r.part("ai")), &out))
	return out
}

// withChat gives the review a chat that keeps what is said in it, on a host
// whose code may go to an agent when allowed.
func withChat(t *testing.T, allowed bool, said *[]reviewing.ChatMessage, err error) func(*reviewing.SessionOptions) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, config.Save(path, config.Config{Hosts: []config.Host{{Name: "ghe.test", AI: allowed}}}))
	return func(o *reviewing.SessionOptions) {
		o.ConfigPath = path
		o.Chat = func(_ context.Context, m reviewing.ChatMessage) (string, error) {
			if err != nil && !m.OthersMayRead {
				return "", err
			}
			*said = append(*said, m)
			return "s1", nil
		}
	}
}

func TestSession_Question(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, params, about, text string
		material                  []string
	}{
		{
			name: "about lines", params: `{"path":"a.go","side":"head","line":3,"text":"why A?"}`,
			about: "a.go:3", text: "why A?", material: []string{"func A() {}"},
		},
		{
			name: "about a thread", params: `{"thread":"T1","text":"is bo right?"}`,
			about: "thread · a.go:2", text: "is bo right?", material: []string{"bo: why?", "func A() {}"},
		},
		{
			name: "to fix a thread", params: `{"kind":"fix","thread":"T1"}`,
			about: "thread · a.go:2", text: "Fix this, and show me the change before you commit or push it.", material: []string{"bo: why?"},
		},
		{
			name: "to review the change", params: `{"kind":"review"}`,
			about: "whole change", text: "Review this change and suggest comments on it.\n\nMind the money.", material: []string{"Review: Tax"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var said []reviewing.ChatMessage
			page := review(t, &github{}, file, store.ReviewState{}, withChat(t, true, &said, nil))
			require.NoError(t, page.ask(t, "settings", `{"instructions":" Mind the money. "}`))

			require.NoError(t, page.ask(t, "question", tt.params))

			require.Len(t, said, 1)
			assert.Equal(t, tt.about, said[0].About)
			assert.Equal(t, tt.text, said[0].Text)
			for _, part := range tt.material {
				assert.Contains(t, said[0].Material, part)
			}
			asked := page.ai(t).Asked
			require.Len(t, asked, 1)
			assert.Equal(t, said[0].Ask, asked[0].ID)
			assert.Empty(t, asked[0].Answer)
			assert.NoError(t, page.ask(t, "answered", `{"id":"`+asked[0].ID+`","answer":"because"}`))
			assert.Equal(t, "because", page.ai(t).Asked[0].Answer)
			assert.NoError(t, page.ask(t, "forget", `{"id":"`+asked[0].ID+`"}`))
			assert.Empty(t, page.ai(t).Asked)
		})
	}
}

func TestSession_QuestionWaitsForTheReviewersWord(t *testing.T) {
	t.Parallel()
	var said []reviewing.ChatMessage
	page := review(t, &github{}, file, store.ReviewState{}, withChat(t, false, &said, reviewing.ErrOthersCanRead))
	const question = `{"path":"a.go","side":"head","line":3,"text":"why A?"}`

	require.ErrorContains(t, page.ask(t, "question", question), "until you allow it")
	assert.True(t, page.ai(t).CanAllow)
	require.NoError(t, page.ask(t, "allow", `{}`))
	assert.Empty(t, page.ai(t).Blocked)

	answer, err := page.Ask(t.Context(), "question", json.RawMessage(question))
	require.NoError(t, err)
	got, err := json.Marshal(answer)
	require.NoError(t, err)
	assert.JSONEq(t, `{"othersCanRead":true}`, string(got))
	assert.Empty(t, said)
	require.ErrorIs(t, page.ask(t, "question", `{"kind":"draw","route":"gone"}`), reviewing.ErrAsk)
	require.NoError(t, page.ask(t, "question", `{"path":"a.go","side":"head","line":3,"text":"why A?","othersMayRead":true}`))
	assert.Len(t, said, 1)
}

func TestSession_Agent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, want, refuse string
		blocked            bool
		ask                reviewing.AgentAsk
	}{
		{name: "reads the review", ask: reviewing.AgentAsk{Read: true}, want: "Review name: acme/shop#12"},
		{name: "reads its threads", ask: reviewing.AgentAsk{Read: true}, want: "a.go:2 (id T1):\nbo: why?"},
		{name: "reads a file", ask: reviewing.AgentAsk{Diff: "a.go"}, want: "    3 func A() {}"},
		{name: "gets nothing of a host that doesn't allow it", blocked: true, ask: reviewing.AgentAsk{Read: true}, refuse: "until you allow it"},
		{name: "gets no code where others can read it", ask: reviewing.AgentAsk{Diff: "a.go", OthersCanRead: true}, refuse: "other people can read"},
		{name: "suggests on another review", ask: reviewing.AgentAsk{Suggest: &reviewing.Suggestions{Review: "acme/shop#8"}}, refuse: "read it again"},
		{
			name: "suggests on no line", want: "Comment 1: a.go has lines 1 to 3 after the change, not 9.",
			ask: reviewing.AgentAsk{Suggest: &reviewing.Suggestions{Review: "acme/shop#12", Comments: []reviewing.Suggestion{{Path: "a.go", Line: 9, Text: "x"}}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var said []reviewing.ChatMessage
			page := review(t, &github{}, file, store.ReviewState{}, withChat(t, !tt.blocked, &said, nil))

			got := page.Agent(t.Context(), tt.ask)

			assert.Contains(t, got.Text, tt.want)
			assert.Contains(t, got.Error, tt.refuse)
			assert.Equal(t, tt.refuse == "", got.Error == "")
		})
	}
}

func TestSession_ASuggestionIsAnsweredOnce(t *testing.T) {
	t.Parallel()
	var said []reviewing.ChatMessage
	gh := &github{}
	page := review(t, gh, file, store.ReviewState{}, withChat(t, true, &said, nil))
	suggest := reviewing.AgentAsk{Suggest: &reviewing.Suggestions{Review: "acme/shop#12", Overview: "Adds A.", Comments: []reviewing.Suggestion{
		{Path: "a.go", Line: 3, Severity: "nit", Text: "short name"}, {Thread: "T1", Text: "It is new."},
	}}}
	require.Empty(t, page.Agent(t.Context(), suggest).Error)
	found := page.ai(t)
	require.Len(t, found.Findings, 2)
	assert.Equal(t, "Adds A.", found.Overview)
	assert.Equal(t, "T1", found.Findings[1].Thread)

	require.NoError(t, page.ask(t, "draft", `{"path":"a.go","side":"head","line":3,"kind":"nit","body":"longer name?","finding":"`+found.Findings[0].ID+`"}`))
	require.NoError(t, page.ask(t, "finding", `{"id":"`+found.Findings[1].ID+`","state":"dismissed"}`))
	require.Empty(t, page.Agent(t.Context(), suggest).Error)

	now := page.ai(t)
	require.Len(t, now.Findings, 2)
	assert.Equal(t, "kept", now.Findings[0].State)
	assert.Equal(t, "dismissed", now.Findings[1].State)
	assert.Equal(t, "longer name?", page.drafts(t).Drafts[0].Body)
	assert.Empty(t, gh.posted())
}

func TestSession_TellsWhatTheReviewerMissed(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	tests := []struct {
		name   string
		before store.ReviewState
		want   []string
	}{
		{name: "after ten days, without the merge of the base", before: store.ReviewState{Opened: time.Now().Add(-10 * day), LastHead: "c1"}, want: []string{"second"}},
		{name: "only a merge of the base", before: store.ReviewState{Opened: time.Now().Add(-10 * day), LastHead: "c2"}},
		{name: "here yesterday", before: store.ReviewState{Opened: time.Now().Add(-day), LastHead: "c1"}},
		{name: "never here"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			page := review(t, &github{}, file, tt.before)
			if tt.want == nil {
				assert.Never(t, func() bool { return page.ai(t).Missed != nil }, 100*time.Millisecond, 10*time.Millisecond)
				return
			}
			require.Eventually(t, func() bool {
				missed := page.ai(t).Missed
				return missed != nil && len(missed.Commits) > 0
			}, 5*time.Second, 5*time.Millisecond)
			assert.Equal(t, tt.want, page.ai(t).Missed.Commits)
		})
	}
}
