package forge_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/forge"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

const pullsAnswer = `{"data": {
	"viewer": {"login": "gefersonhess"},
	"rateLimit": {"remaining": 4812, "resetAt": "2026-12-12T10:00:00Z"},
	"repository": {"pullRequests": {"nodes": [{
		"number": 412, "title": "Store user emails on signup", "body": "Fixes ACC-918", "url": "https://github.acme.internal/accounts/api/pull/412",
		"isDraft": false, "state": "OPEN", "createdAt": "2026-12-08T09:00:00Z", "updatedAt": "2026-12-12T08:42:00Z",
		"author": {"login": "marta"},
		"labels": {"nodes": [{"name": "dependencies"}, {"name": "no-review"}]},
		"baseRefName": "main", "headRefName": "emails", "baseRefOid": "b1", "headRefOid": "7d02b1f",
		"reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}, {"requestedReviewer": {"slug": "core"}}, {"requestedReviewer": null}]},
		"reviews": {"nodes": [{"author": {"login": "gefersonhess"}, "state": "CHANGES_REQUESTED", "submittedAt": "2026-12-09T10:00:00Z", "commit": {"oid": "a41c9e2"}}]},
		"reviewThreads": {"nodes": [{"id": "T1", "isResolved": false, "isOutdated": false, "path": "users/store.go", "line": 31,
			"comments": {"nodes": [
				{"databaseId": 11, "url": "https://github.acme.internal/accounts/api/pull/412#discussion_r11", "author": {"login": "gefersonhess"}, "body": "empty names no longer fail", "createdAt": "2026-12-09T10:00:00Z"},
				{"databaseId": 12, "author": null, "body": "fixed in 7d02b1f", "createdAt": "2026-12-12T08:40:00Z"}]}},
			{"id": "T2", "isResolved": true, "isOutdated": true, "path": "users/user.go", "line": null, "comments": {"nodes": []}}]},
		"commits": {"nodes": [{"commit": {"oid": "a41c9e2", "messageHeadline": "Add email", "statusCheckRollup": null}},
			{"commit": {"oid": "7d02b1f", "messageHeadline": "Reject empty names again", "statusCheckRollup": {"state": "SUCCESS"}}}]},
		"closingIssuesReferences": {"nodes": [{"number": 918}]},
		"timelineItems": {"nodes": [{"createdAt": "2026-12-08T09:05:00Z", "actor": {"login": "marta"}, "requestedReviewer": {"login": "gefersonhess"}}, {}]}
	}]}}
}}`

// fakeGitHub answers one route with a canned body and records what it got.
type fakeGitHub struct {
	status  int
	headers map[string]string
	body    string
	method  atomic.Value
	path    atomic.Value
	auth    atomic.Value
	request atomic.Value
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	f.method.Store(r.Method)
	f.path.Store(r.URL.Path)
	f.auth.Store(r.Header.Get("Authorization"))
	f.request.Store(string(data))
	for k, v := range f.headers {
		w.Header().Set(k, v)
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
	}
	_, _ = io.WriteString(w, f.body)
}

func client(t *testing.T, fake *fakeGitHub) *forge.Client {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return forge.New(forge.Endpoints{REST: srv.URL + "/api/v3", GraphQL: srv.URL + "/api/graphql"},
		func(context.Context) (string, error) { return "secret", nil }, srv.Client())
}

func TestPulls(t *testing.T) {
	t.Parallel()
	fake := &fakeGitHub{body: pullsAnswer}

	read, err := client(t, fake).Pulls(context.Background(), "accounts/api")

	require.NoError(t, err)
	assert.Equal(t, "Bearer secret", fake.auth.Load())
	assert.Equal(t, "/api/graphql", fake.path.Load())
	var sent struct {
		Variables map[string]any `json:"variables"`
	}
	require.NoError(t, json.Unmarshal([]byte(fake.request.Load().(string)), &sent))
	assert.Equal(t, map[string]any{"owner": "accounts", "name": "api"}, sent.Variables)
	assert.Equal(t, "gefersonhess", read.Viewer)
	assert.Equal(t, 4812, read.Budget.Remaining)
	require.Len(t, read.Pulls, 1)
	p := read.Pulls[0]
	assert.Equal(t, 412, p.Number)
	assert.Equal(t, "marta", p.Author)
	assert.Equal(t, "OPEN", p.State)
	assert.Equal(t, []string{"dependencies", "no-review"}, p.Labels)
	assert.Equal(t, "7d02b1f", p.HeadSHA)
	assert.Equal(t, []string{"gefersonhess", "team:core"}, p.Requested)
	assert.Equal(t, []forge.Review{{Author: "gefersonhess", State: "CHANGES_REQUESTED", Commit: "a41c9e2",
		SubmittedAt: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}}, p.Reviews)
	require.Len(t, p.Threads, 2)
	assert.Equal(t, 31, p.Threads[0].Line)
	assert.Equal(t, "ghost", p.Threads[0].Comments[1].Author, "a deleted account")
	assert.Equal(t, int64(12), p.Threads[0].Comments[1].ID)
	assert.Equal(t, "https://github.acme.internal/accounts/api/pull/412#discussion_r11", p.Threads[0].Comments[0].URL)
	assert.True(t, p.Threads[1].Outdated)
	assert.Zero(t, p.Threads[1].Line, "an outdated thread has no line")
	assert.Equal(t, "SUCCESS", p.Checks, "the head commit's checks")
	assert.Equal(t, []forge.Commit{{SHA: "a41c9e2", Subject: "Add email"}, {SHA: "7d02b1f", Subject: "Reject empty names again"}}, p.Commits)
	assert.Equal(t, []int{918}, p.Issues)
	assert.Equal(t, []forge.RequestEvent{{Actor: "marta", Reviewer: "gefersonhess", CreatedAt: time.Date(2026, 12, 8, 9, 5, 0, 0, time.UTC)}}, p.Events)
}

func TestPull(t *testing.T) {
	t.Parallel()
	answer := strings.Replace(pullsAnswer, `"repository": {"pullRequests": {"nodes": [`, `"repository": {"pullRequest": `, 1)
	answer = strings.Replace(answer, "}]}}\n}}", "}}\n}}", 1)
	fake := &fakeGitHub{body: answer}

	p, viewer, err := client(t, fake).Pull(context.Background(), "accounts/api", 412)

	require.NoError(t, err)
	assert.Equal(t, "gefersonhess", viewer)
	assert.Equal(t, "main", p.BaseRef)
	assert.Equal(t, "7d02b1f", p.HeadSHA)
}

func TestPull_FailingChecks(t *testing.T) {
	t.Parallel()
	rollup := `"headCommit": {"nodes": [{"commit": {"statusCheckRollup": {` +
		`"state": "FAILURE", "contexts": {"nodes": [` +
		`{"name": "lint", "conclusion": "FAILURE", "detailsUrl": "https://ci/lint"},` +
		`{"name": "test", "conclusion": "SUCCESS", "detailsUrl": "https://ci/test"},` +
		`{"context": "sec/scan", "state": "ERROR", "targetUrl": "https://ci/scan"}` +
		`]}}}}]}`
	answer := strings.Replace(pullsAnswer, `"repository": {"pullRequests": {"nodes": [`, `"repository": {"pullRequest": `, 1)
	answer = strings.Replace(answer, `"closingIssuesReferences"`, rollup+`, "closingIssuesReferences"`, 1)
	answer = strings.Replace(answer, "}]}}\n}}", "}}\n}}", 1)
	fake := &fakeGitHub{body: answer}

	p, _, err := client(t, fake).Pull(context.Background(), "accounts/api", 412)

	require.NoError(t, err)
	assert.Equal(t, "FAILURE", p.Checks)
	assert.Equal(t, []forge.Check{
		{Name: "lint", State: "FAILURE", URL: "https://ci/lint"},
		{Name: "sec/scan", State: "ERROR", URL: "https://ci/scan"},
	}, p.FailingChecks)
}

func TestErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		fake   *fakeGitHub
		is     error
		limit  bool
		repo   string
		substr string
	}{
		{name: "refused credentials", fake: &fakeGitHub{status: 401, body: `{"message": "Bad credentials"}`}, is: forge.ErrUnauthorized},
		{name: "not found", fake: &fakeGitHub{status: 404}, is: forge.ErrNotFound},
		{name: "graphql not found", fake: &fakeGitHub{body: `{"errors": [{"type": "NOT_FOUND", "message": "Could not resolve"}]}`}, is: forge.ErrNotFound},
		{name: "a repository that isn't there", fake: &fakeGitHub{body: `{"data": {"viewer": {"login": "me"}, "repository": null}}`}, is: forge.ErrNotFound},
		{
			name: "rate limited", limit: true,
			fake: &fakeGitHub{status: 403, headers: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1797156000"}},
		},
		{name: "graphql rate limited", limit: true, fake: &fakeGitHub{body: `{"errors": [{"type": "RATE_LIMITED", "message": "API rate limit exceeded"}]}`}},
		{name: "forbidden with budget left", fake: &fakeGitHub{status: 403, headers: map[string]string{"X-RateLimit-Remaining": "10"}, body: `{"message": "Resource not accessible by integration"}`}, substr: "Resource not accessible"},
		{name: "other graphql error", fake: &fakeGitHub{body: `{"errors": [{"message": "Field 'x' doesn't exist"}]}`}, substr: "Field 'x'"},
		{name: "not owner/name", fake: &fakeGitHub{}, repo: "api", substr: "isn't owner/name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := tt.repo
			if repo == "" {
				repo = "accounts/api"
			}

			_, err := client(t, tt.fake).Pulls(context.Background(), repo)

			require.Error(t, err)
			if tt.is != nil {
				assert.ErrorIs(t, err, tt.is)
			}
			var limit *forge.RateLimitError
			assert.Equal(t, tt.limit, errors.As(err, &limit))
			assert.Contains(t, err.Error(), tt.substr)
			assert.NotContains(t, err.Error(), "secret", "the token never reaches an error")
		})
	}
}

func TestSubmitReview(t *testing.T) {
	t.Parallel()
	fake := &fakeGitHub{body: `{"html_url": "https://github.acme.internal/accounts/api/pull/412#pullrequestreview-1"}`}

	url, err := client(t, fake).SubmitReview(context.Background(), "accounts/api", 412, forge.NewReview{
		Commit: "7d02b1f", Body: "Two blocking comments.", Event: forge.EventRequestChanges,
		Comments: []forge.NewComment{
			{Path: "users/store.go", Side: forge.SideRight, Line: 31, Body: "empty names"},
			{Path: "users/user.go", Side: forge.SideLeft, StartLine: 8, Line: 12, Body: "why remove this?"},
		},
	})

	require.NoError(t, err)
	assert.Equal(t, "https://github.acme.internal/accounts/api/pull/412#pullrequestreview-1", url)
	assert.Equal(t, "POST", fake.method.Load())
	assert.Equal(t, "/api/v3/repos/accounts/api/pulls/412/reviews", fake.path.Load())
	assert.JSONEq(t, `{"commit_id": "7d02b1f", "body": "Two blocking comments.", "event": "REQUEST_CHANGES", "comments": [
		{"path": "users/store.go", "side": "RIGHT", "line": 31, "body": "empty names"},
		{"path": "users/user.go", "side": "LEFT", "line": 12, "start_line": 8, "start_side": "LEFT", "body": "why remove this?"}]}`,
		fake.request.Load().(string))
}

func TestSubmitReview_Pending(t *testing.T) {
	t.Parallel()
	fake := &fakeGitHub{body: `{}`}

	_, err := client(t, fake).SubmitReview(context.Background(), "o/r", 1, forge.NewReview{Commit: "c", Body: "draft"})

	require.NoError(t, err)
	assert.JSONEq(t, `{"commit_id": "c", "body": "draft", "comments": []}`, fake.request.Load().(string), "no event leaves it pending")
}

func TestReply(t *testing.T) {
	t.Parallel()
	fake := &fakeGitHub{body: `{}`}

	err := client(t, fake).Reply(context.Background(), "accounts/api", 412, 11, "looks right now")

	require.NoError(t, err)
	assert.Equal(t, "/api/v3/repos/accounts/api/pulls/412/comments/11/replies", fake.path.Load())
	assert.JSONEq(t, `{"body": "looks right now"}`, fake.request.Load().(string))
}

func TestPostComment(t *testing.T) {
	t.Parallel()
	fake := &fakeGitHub{body: `{}`}

	err := client(t, fake).PostComment(context.Background(), "o/r", 7, "c1", forge.NewComment{Path: "a.go", Side: forge.SideRight, Line: 3, Body: "nit"})

	require.NoError(t, err)
	assert.Equal(t, "/api/v3/repos/o/r/pulls/7/comments", fake.path.Load())
	assert.JSONEq(t, `{"commit_id": "c1", "path": "a.go", "side": "RIGHT", "line": 3, "body": "nit"}`, fake.request.Load().(string))
}

func TestResolve(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		resolved bool
		mutation string
	}{
		{name: "resolve", resolved: true, mutation: "resolveReviewThread"},
		{name: "reopen", resolved: false, mutation: "unresolveReviewThread"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := &fakeGitHub{body: `{"data": {}}`}

			err := client(t, fake).Resolve(context.Background(), "T1", tt.resolved)

			require.NoError(t, err)
			var sent struct {
				Query     string         `json:"query"`
				Variables map[string]any `json:"variables"`
			}
			require.NoError(t, json.Unmarshal([]byte(fake.request.Load().(string)), &sent))
			assert.Contains(t, sent.Query, tt.mutation+"(")
			assert.Equal(t, map[string]any{"id": "T1"}, sent.Variables)
		})
	}
}

func TestEndpointsFor(t *testing.T) {
	t.Parallel()
	assert.Equal(t, forge.Endpoints{REST: "https://api.github.com", GraphQL: "https://api.github.com/graphql"}, forge.EndpointsFor("github.com"))
	assert.Equal(t, forge.Endpoints{REST: "https://github.acme.internal/api/v3", GraphQL: "https://github.acme.internal/api/graphql"},
		forge.EndpointsFor("github.acme.internal"))
}
