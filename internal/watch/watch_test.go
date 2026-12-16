package watch_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/watch"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestNotices(t *testing.T) {
	t.Parallel()
	waiting := store.Pull{Repo: "o/r", Number: 1, Section: store.SectionWaiting, Badge: "1 reply", Reason: "marta answered your thread on a.go:3"}
	pushed := store.Pull{Repo: "o/r", Number: 2, Section: store.SectionWaiting, Badge: "2 new", Reason: "2 commits since your review: x"}
	requested := store.Pull{Repo: "o/r", Number: 3, Title: "Add x", Section: store.SectionRequested, Badge: "new"}
	watching := store.Pull{Repo: "o/r", Number: 4, Section: store.SectionWatching, Badge: "updated"}
	muted := waiting
	muted.Number, muted.Muted = 5, true
	tests := []struct {
		name   string
		repo   config.Repo
		before []store.Pull
		after  []store.Pull
		want   []watch.Notice
	}{
		{
			name:  "new things that need me",
			after: []store.Pull{waiting, pushed, requested, watching, muted},
			want: []watch.Notice{
				{Title: "o/r #1", Body: "marta answered your thread on a.go:3"},
				{Title: "o/r #2", Body: "2 commits since your review: x"},
				{Title: "o/r #3: review requested", Body: "Add x"},
			},
		},
		{
			name:   "nothing changed",
			before: []store.Pull{waiting, requested},
			after:  []store.Pull{waiting, requested},
		},
		{
			name:  "only what the repository asks for",
			repo:  config.Repo{Notify: []config.Notify{config.NotifyPushes}},
			after: []store.Pull{waiting, pushed, requested},
			want:  []watch.Notice{{Title: "o/r #2", Body: "2 commits since your review: x"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, watch.Notices(tt.repo, tt.before, tt.after))
		})
	}
}

const answer = `{"data": {
	"viewer": {"login": "gefersonhess"},
	"rateLimit": {"remaining": 4000, "resetAt": "2026-12-12T10:00:00Z"},
	"repository": {"pullRequests": {"nodes": [
		{"number": 1, "title": "Asked of me", "author": {"login": "marta"}, "headRefOid": "a1", "updatedAt": "2026-12-12T08:00:00Z",
		 "reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}]}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}},
		{"number": 2, "title": "Someone else's", "author": {"login": "jonas"}, "headRefOid": "b1", "updatedAt": "2026-12-12T07:00:00Z",
		 "reviewRequests": {"nodes": []}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}}
	]}}
}}`

func fakeGitHub(t *testing.T, status int, body string) func(string) *forge.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	gh := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL}, func(context.Context) (string, error) { return "t", nil }, srv.Client())
	return func(string) *forge.Client { return gh }
}

func TestPoll(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	var mu sync.Mutex
	var notices []watch.Notice
	host := config.Host{Name: "github.acme.internal", Repos: []config.Repo{{Name: "accounts/api", Watch: config.WatchInvolved}}}
	w := &watch.Watcher{
		Store: db, Forge: fakeGitHub(t, 200, answer),
		Notify: func(_ context.Context, n watch.Notice) error {
			mu.Lock()
			defer mu.Unlock()
			notices = append(notices, n)
			return nil
		},
	}

	poll, err := w.Poll(ctx, host)
	require.NoError(t, err)
	_, err = w.Poll(ctx, host)
	require.NoError(t, err)

	assert.Equal(t, 4000, poll.Remaining)
	pulls, err := db.Pulls(ctx)
	require.NoError(t, err)
	require.Len(t, pulls, 1, "only the pull request I'm involved in")
	assert.Equal(t, store.SectionRequested, pulls[0].Section)
	assert.Equal(t, []watch.Notice{{Title: "accounts/api #1: review requested", Body: "Asked of me"}}, notices, "once, not on every poll")
	polls, err := db.Polls(ctx)
	require.NoError(t, err)
	require.Len(t, polls, 1)
	assert.Empty(t, polls[0].Error)
}

// Run forgets the last poll of a host the config no longer lists.
func TestRun_ForgetsRemovedHosts(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.RecordPoll(ctx, store.Poll{Host: "https://gone.example", At: time.Now(), Error: "lookup https: no such host", Remaining: -1}))
	w := &watch.Watcher{
		Store: db, Forge: fakeGitHub(t, 200, answer),
		Config: func() (config.Config, error) {
			return config.Config{Hosts: []config.Host{{Name: "github.acme.internal"}}}, nil
		},
	}
	done := make(chan error, 1)
	var wg sync.WaitGroup
	guard.Go(ctx, &wg, func() { done <- w.Run(ctx) })

	require.Eventually(t, func() bool {
		polls, err := db.Polls(ctx)
		return err == nil && len(polls) == 1 && polls[0].Host == "github.acme.internal"
	}, 5*time.Second, 20*time.Millisecond)
	cancel()
	wg.Wait()
	require.ErrorIs(t, <-done, context.Canceled)
}

func TestPoll_RecordsWhatWentWrong(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	w := &watch.Watcher{Store: db, Forge: fakeGitHub(t, 401, `{"message": "Bad credentials"}`)}
	host := config.Host{Name: "h", Repos: []config.Repo{{Name: "o/a"}, {Name: "o/b"}}}

	_, err = w.Poll(ctx, host)

	require.ErrorIs(t, err, forge.ErrUnauthorized)
	polls, err := db.Polls(ctx)
	require.NoError(t, err)
	require.Len(t, polls, 1)
	assert.Contains(t, polls[0].Error, "o/a")
	assert.NotContains(t, polls[0].Error, "o/b", "refused credentials stop the poll")
}

const draftAndReady = `{"data": {
	"viewer": {"login": "gefersonhess"},
	"rateLimit": {"remaining": 4000, "resetAt": "2026-12-12T10:00:00Z"},
	"repository": {"pullRequests": {"nodes": [
		{"number": 1, "title": "Draft", "isDraft": true, "author": {"login": "marta"}, "headRefOid": "a1", "updatedAt": "2026-12-12T08:00:00Z",
		 "reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}]}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}},
		{"number": 2, "title": "Ready", "author": {"login": "jonas"}, "headRefOid": "b1", "updatedAt": "2026-12-12T07:00:00Z",
		 "reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}]}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}}
	]}}
}}`

func TestPoll_Drafts(t *testing.T) {
	t.Parallel()
	off := false
	tests := []struct {
		name    string
		drafts  *bool
		want    []int
		notices int
	}{
		{name: "listed by default", want: []int{1, 2}, notices: 2},
		{name: "left out with drafts = false", drafts: &off, want: []int{2}, notices: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, db.Close()) })
			var mu sync.Mutex
			var notices []watch.Notice
			w := &watch.Watcher{
				Store: db, Forge: fakeGitHub(t, 200, draftAndReady),
				Notify: func(_ context.Context, n watch.Notice) error {
					mu.Lock()
					defer mu.Unlock()
					notices = append(notices, n)
					return nil
				},
			}
			host := config.Host{Name: "h", Repos: []config.Repo{{Name: "o/r", Drafts: tt.drafts}}}

			_, err = w.Poll(ctx, host)
			require.NoError(t, err)

			pulls, err := db.Pulls(ctx)
			require.NoError(t, err)
			var got []int
			for _, p := range pulls {
				got = append(got, p.Number)
			}
			assert.ElementsMatch(t, tt.want, got)
			assert.Len(t, notices, tt.notices)
		})
	}
}
