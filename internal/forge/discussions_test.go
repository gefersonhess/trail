package forge_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/forge"
)

// graphQL answers each GraphQL request from answer, and keeps the requests
// it got in order.
type graphQL struct {
	answer func(query string, vars map[string]any) string
	mu     sync.Mutex
	got    []map[string]any
}

func (g *graphQL) client(t *testing.T) *forge.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		assert.NoError(t, json.Unmarshal(data, &req))
		g.mu.Lock()
		g.got = append(g.got, req.Variables)
		g.mu.Unlock()
		_, _ = io.WriteString(w, g.answer(req.Query, req.Variables))
	}))
	t.Cleanup(srv.Close)
	return forge.New(forge.Endpoints{REST: srv.URL + "/api/v3", GraphQL: srv.URL + "/api/graphql"},
		func(context.Context) (string, error) { return "secret", nil }, srv.Client())
}

func (g *graphQL) requests() []map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]map[string]any(nil), g.got...)
}

func TestDiscussions(t *testing.T) {
	t.Parallel()
	g := &graphQL{answer: func(string, map[string]any) string {
		return `{"data": {
			"viewer": {"login": "me"},
			"rateLimit": {"remaining": 4900, "resetAt": "2026-12-21T10:00:00Z"},
			"repository": {"hasDiscussionsEnabled": true, "discussions": {"nodes": [{
				"number": 418, "title": "Release plan for 4.2", "url": "https://h/accounts/api/discussions/418",
				"closed": false, "locked": true, "createdAt": "2026-12-18T10:00:00Z", "updatedAt": "2026-12-21T09:30:00Z",
				"author": null, "category": {"name": "Q&A"}, "labels": {"nodes": [{"name": "release"}]}
			}]}}
		}}`
	}}

	read, err := g.client(t).Discussions(context.Background(), "accounts/api")

	require.NoError(t, err)
	assert.Equal(t, "me", read.Viewer)
	assert.Equal(t, 4900, read.Budget.Remaining)
	assert.Equal(t, []forge.DiscussionSummary{{
		Number: 418, Title: "Release plan for 4.2", URL: "https://h/accounts/api/discussions/418", Author: "ghost",
		Category: "Q&A", Labels: []string{"release"}, Locked: true,
		CreatedAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC),
	}}, read.Discussions)
	assert.Equal(t, map[string]any{"owner": "accounts", "name": "api", "first": float64(50)}, g.requests()[0])
}

func TestDiscussions_Off(t *testing.T) {
	t.Parallel()
	g := &graphQL{answer: func(string, map[string]any) string {
		return `{"data": {"viewer": {"login": "me"}, "rateLimit": {"remaining": 1, "resetAt": "2026-12-21T10:00:00Z"},
			"repository": {"hasDiscussionsEnabled": false, "discussions": null}}}`
	}}

	_, err := g.client(t).Discussions(context.Background(), "accounts/api")

	require.ErrorIs(t, err, forge.ErrDiscussionsOff)
}

// A discussion with more comments than a page, and a comment with more
// replies than a page, is read in full: the comments by their cursor, the
// replies by asking for that comment's.
func TestDiscussion_ReadsEveryPage(t *testing.T) {
	t.Parallel()
	comment := func(id, who, body string, extra string) string {
		return `{"id": "` + id + `", "databaseId": 1, "url": "https://h/d/418#` + id + `", "body": "` + body + `",
			"createdAt": "2026-12-18T10:00:00Z", "lastEditedAt": null, "isMinimized": false, "deletedAt": null,
			"author": {"login": "` + who + `"}` + extra + `}`
	}
	g := &graphQL{answer: func(query string, vars map[string]any) string {
		switch {
		case strings.Contains(query, "node(id:"):
			return `{"data": {"node": {"replies": {"pageInfo": {"hasNextPage": false}, "nodes": [` +
				comment("R2", "carol", "and another", "") + `]}}}}`
		case vars["after"] == nil:
			return `{"data": {"viewer": {"login": "me"}, "repository": {"discussion": {
				"id": "D1", "number": 418, "title": "Release plan", "body": "line one\r\nline two", "url": "https://h/d/418",
				"closed": false, "locked": false, "createdAt": "2026-12-18T10:00:00Z", "updatedAt": "2026-12-21T09:30:00Z",
				"author": {"login": "dan"}, "category": {"name": "Q&A", "isAnswerable": true}, "labels": {"nodes": []},
				"comments": {"pageInfo": {"hasNextPage": true, "endCursor": "C1"}, "nodes": [` +
				comment("A", "alice", "cut Thursday?", `, "isAnswer": true, "viewerCanUnmarkAsAnswer": true, "replies": {"pageInfo": {"hasNextPage": true, "endCursor": "R1"}, "nodes": [`+
					comment("R1", "bo", "fine", "")+`]}`) + `]}}}}}`
		default:
			return `{"data": {"viewer": {"login": "me"}, "repository": {"discussion": {
				"id": "D1", "number": 418, "title": "Release plan", "body": "", "url": "https://h/d/418",
				"author": {"login": "dan"}, "category": {"name": "Q&A", "isAnswerable": true}, "labels": {"nodes": []},
				"comments": {"pageInfo": {"hasNextPage": false}, "nodes": [` +
				comment("B", "erin", "docs?", `, "isMinimized": true, "replies": {"pageInfo": {"hasNextPage": false}, "nodes": []}`) + `]}}}}}`
		}
	}}

	d, viewer, err := g.client(t).Discussion(context.Background(), "accounts/api", 418)

	require.NoError(t, err)
	assert.Equal(t, "me", viewer)
	assert.Equal(t, "D1", d.ID)
	assert.Equal(t, "line one\nline two", d.Body, "GitHub's carriage returns are dropped")
	assert.True(t, d.Answerable)
	require.Len(t, d.Threads, 2)
	assert.Equal(t, "A", d.Threads[0].ID, "a thread is named by its top-level comment")
	assert.True(t, d.Threads[0].Answer)
	assert.True(t, d.Threads[0].CanAnswer)
	assert.False(t, d.Threads[1].CanAnswer)
	var who []string
	for _, c := range d.Threads[0].Comments {
		who = append(who, c.Author)
	}
	assert.Equal(t, []string{"alice", "bo", "carol"}, who, "the comment, then its replies over two pages")
	assert.Equal(t, "R1", d.Threads[0].Comments[1].NodeID)
	assert.True(t, d.Threads[1].Comments[0].Minimized)
	reqs := g.requests()
	require.Len(t, reqs, 3)
	assert.Equal(t, map[string]any{"id": "A", "after": "R1"}, reqs[1], "the rest of A's replies")
	assert.Equal(t, "C1", reqs[2]["after"], "the next page of comments")
}

func TestAddDiscussionComment(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		replyTo string
		want    any
	}{
		{name: "a top-level comment", replyTo: "", want: nil},
		{name: "a reply", replyTo: "A", want: "A"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := &graphQL{answer: func(string, map[string]any) string {
				return `{"data": {"addDiscussionComment": {"comment": {"url": "https://h/d/418#new"}}}}`
			}}

			url, err := g.client(t).AddDiscussionComment(context.Background(), "D1", tt.replyTo, "sounds good")

			require.NoError(t, err)
			assert.Equal(t, "https://h/d/418#new", url)
			got := g.requests()[0]
			assert.Equal(t, "D1", got["discussion"])
			assert.Equal(t, "sounds good", got["body"])
			assert.Equal(t, tt.want, got["replyTo"])
		})
	}
}

func TestMarkAnswer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		answer bool
		want   string
	}{
		{name: "the answer", answer: true, want: "{\n\tmarkDiscussionCommentAsAnswer"},
		{name: "no longer", answer: false, want: "{\n\tunmarkDiscussionCommentAsAnswer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			asked := make(chan string, 1)
			g := &graphQL{answer: func(query string, _ map[string]any) string {
				asked <- query
				return `{"data": {}}`
			}}

			err := g.client(t).MarkAnswer(context.Background(), "A", tt.answer)

			require.NoError(t, err)
			assert.Contains(t, <-asked, tt.want)
			assert.Equal(t, map[string]any{"id": "A"}, g.requests()[0])
		})
	}
}
