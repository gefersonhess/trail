package reviewing_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/store"
)

// forum is a host with discussion 418, which has one thread. It takes what is
// posted, up to the comment it refuses.
type forum struct {
	mu     sync.Mutex
	posts  []string
	refuse string
	locked bool
	answer bool
}

func (f *forum) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var asked struct {
		Query     string
		Variables map[string]any
	}
	_ = json.NewDecoder(r.Body).Decode(&asked)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.Contains(asked.Query, "addDiscussionComment"):
		body := fmt.Sprint(asked.Variables["body"])
		if body == f.refuse {
			_, _ = io.WriteString(w, `{"errors":[{"message":"no more comments"}]}`)
			return
		}
		f.posts = append(f.posts, fmt.Sprintf("%v: %s", asked.Variables["replyTo"], body))
		_, _ = io.WriteString(w, `{"data":{"addDiscussionComment":{"comment":{"url":"https://h/d/418#new"}}}}`)
	case strings.Contains(asked.Query, "arkDiscussionCommentAsAnswer"):
		f.answer = strings.Contains(asked.Query, " markDiscussion") || strings.Contains(asked.Query, "\tmarkDiscussion")
		_, _ = io.WriteString(w, `{"data":{}}`)
	default:
		_, _ = fmt.Fprintf(w, `{"data":{"viewer":{"login":"ana"},"repository":{"discussion":{
			"id":"D1","number":418,"title":"Retry twice?","body":"How often?","url":"https://h/d/418","locked":%t,
			"author":{"login":"dan"},"category":{"name":"Q&A","isAnswerable":true},"comments":{"nodes":[
				{"id":"A","url":"https://h/d/418#A","body":"Once.","author":{"login":"bo"},"isAnswer":%t,"viewerCanMarkAsAnswer":true,
				 "replies":{"nodes":[{"id":"A1","body":"Sure?","author":{"login":"eve"}}]}},
				{"id":"B","body":"Mine.","author":{"login":"ana"},"replies":{"nodes":[]}}]}}}}}`, f.locked, f.answer)
	}
}

func (f *forum) posted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.posts)
}

type shownDiscussion struct {
	Title   string
	Read    bool
	Threads []struct {
		ID                string
		Unread            int
		Answer, CanAnswer bool
	}
	Drafts []struct {
		ID, Thread, Body string
		Suggested        bool
	}
	AI struct{ Blocked string }
}

// reader is a page with the discussion open.
type reader struct {
	*reviewing.Discussion
	mu   sync.Mutex
	told json.RawMessage
	said []reviewing.ChatMessage
}

func discuss(t *testing.T, gh *forum) *reader {
	t.Helper()
	srv := httptest.NewServer(gh)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(dir, "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	page := &reader{}
	page.Discussion = reviewing.NewDiscussion(reviewing.DiscussionOptions{
		Discussion: protocol.PullRequest{Host: "ghe.test", Repo: "acme/shop", Number: 418},
		Store:      db, ConfigPath: filepath.Join(dir, "config.toml"),
		Forge: forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL}, func(context.Context) (string, error) { return "t", nil }, srv.Client()),
		Chat: func(_ context.Context, m reviewing.ChatMessage) (string, error) {
			page.mu.Lock()
			defer page.mu.Unlock()
			page.said = append(page.said, m)
			return "s1", nil
		},
		Tell: func(_ string, value json.RawMessage) {
			page.mu.Lock()
			defer page.mu.Unlock()
			page.told = value
		},
	})
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); page.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
	require.Eventually(t, func() bool { return page.shown(t).Read }, 5*time.Second, 5*time.Millisecond)
	return page
}

func (r *reader) shown(t *testing.T) shownDiscussion {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var out shownDiscussion
	if r.told != nil {
		require.NoError(t, json.Unmarshal(r.told, &out))
	}
	return out
}

func (r *reader) ask(t *testing.T, method, params string) error {
	t.Helper()
	_, err := r.Ask(t.Context(), method, json.RawMessage(params))
	return err
}

func TestDiscussion_Reads(t *testing.T) {
	t.Parallel()
	page := discuss(t, &forum{})

	shown := page.shown(t)
	assert.Equal(t, "Retry twice?", shown.Title)
	require.Len(t, shown.Threads, 2)
	assert.Equal(t, 2, shown.Threads[0].Unread)
	assert.Zero(t, shown.Threads[1].Unread, "one's own comment is no news")

	require.NoError(t, page.ask(t, "read", `{"thread":"A"}`))
	assert.Zero(t, page.shown(t).Threads[0].Unread)
	require.Error(t, page.ask(t, "read", `{"thread":"gone"}`))
}

func TestDiscussion_SendsInOrderAndKeepsWhatFailed(t *testing.T) {
	t.Parallel()
	gh := &forum{refuse: "third"}
	page := discuss(t, gh)
	for _, draft := range []string{`{"body":"first"}`, `{"thread":"A","body":" second "}`, `{"body":"third"}`} {
		require.NoError(t, page.ask(t, "draft", draft))
	}
	require.Error(t, page.ask(t, "draft", `{"body":" "}`))

	require.ErrorContains(t, page.ask(t, "send", `{}`), "no more comments")

	assert.Equal(t, []string{"<nil>: first", "A: second"}, gh.posted())
	left := page.shown(t).Drafts
	require.Len(t, left, 1)
	assert.Equal(t, "third", left[0].Body)

	require.NoError(t, page.ask(t, "post", `{"id":"`+left[0].ID+`","body":"third, shorter"}`))
	assert.Equal(t, "<nil>: third, shorter", gh.posted()[2])
	assert.Empty(t, page.shown(t).Drafts)
	require.Error(t, page.ask(t, "send", `{}`), "nothing is left")
}

func TestDiscussion_Locked(t *testing.T) {
	t.Parallel()
	gh := &forum{locked: true}
	page := discuss(t, gh)

	require.ErrorContains(t, page.ask(t, "post", `{"body":"hello"}`), "locked")

	assert.Empty(t, gh.posted())
	assert.Len(t, page.shown(t).Drafts, 1, "what was written is kept")
}

func TestDiscussion_MarksTheAnswer(t *testing.T) {
	t.Parallel()
	page := discuss(t, &forum{})

	require.NoError(t, page.ask(t, "answer", `{"thread":"A","answer":true}`))
	assert.True(t, page.shown(t).Threads[0].Answer)
	require.NoError(t, page.ask(t, "answer", `{"thread":"A","answer":false}`))
	assert.False(t, page.shown(t).Threads[0].Answer)
	assert.Error(t, page.ask(t, "answer", `{"thread":"B","answer":true}`), "GitHub doesn't let them")
}

func TestDiscussion_TheAgentsAnswerIsADraftToKeep(t *testing.T) {
	t.Parallel()
	gh := &forum{}
	page := discuss(t, gh)
	suggestion := reviewing.AgentAsk{ID: "1", Suggest: &reviewing.Suggestions{
		Review:   "acme/shop#418",
		Comments: []reviewing.Suggestion{{Thread: "A", Text: "Twice, see retry.go."}, {Thread: "gone", Text: "?"}},
	}}
	require.Error(t, page.ask(t, "question", `{"thread":"A"}`), "the host doesn't allow agents yet")
	assert.NotEmpty(t, page.Agent(t.Context(), suggestion).Error)
	assert.NotEmpty(t, page.Agent(t.Context(), reviewing.AgentAsk{Read: true}).Error)

	require.NoError(t, page.ask(t, "allow", `{}`))
	require.NoError(t, page.ask(t, "question", `{"thread":"A"}`))
	require.Len(t, page.said, 1)
	assert.True(t, page.said[0].Discussion)
	assert.Contains(t, page.said[0].About, "bo")
	assert.Contains(t, page.said[0].Material, "eve: Sure?")
	assert.Contains(t, page.Agent(t.Context(), reviewing.AgentAsk{Read: true}).Text, "Review name: acme/shop#418")
	assert.NotEmpty(t, page.Agent(t.Context(), reviewing.AgentAsk{Read: true, OthersCanRead: true}).Error)

	answer := page.Agent(t.Context(), suggestion)
	page.Agent(t.Context(), suggestion)

	assert.Contains(t, answer.Text, "suggestions: 1")
	assert.Contains(t, answer.Text, "Comment 2")
	drafts := page.shown(t).Drafts
	require.Len(t, drafts, 1, "the same one again adds nothing")
	assert.True(t, drafts[0].Suggested)
	require.Error(t, page.ask(t, "send", `{}`), "it isn't the reader's yet")
	require.NoError(t, page.ask(t, "draft", `{"id":"`+drafts[0].ID+`","body":"Twice."}`))
	require.NoError(t, page.ask(t, "send", `{}`))
	assert.Equal(t, []string{"A: Twice."}, gh.posted())
}
