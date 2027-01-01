package watch_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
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

	poll, err := w.Poll(ctx, config.Inbox{}, host)
	require.NoError(t, err)
	_, err = w.Poll(ctx, config.Inbox{}, host)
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

// Run forgets the last poll of a host the config no longer lists, and the pull
// requests of a repository.
func TestRun_ForgetsWhatIsNotFollowed(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	require.NoError(t, db.RecordPoll(ctx, store.Poll{Host: "https://gone.example", At: time.Now(), Error: "lookup https: no such host", Remaining: -1}))
	require.NoError(t, db.PutPulls(ctx, "github.acme.internal", "accounts/gone", []store.Pull{{Number: 1}}))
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
	assert.Empty(t, numbers(t, db))
	cancel()
	wg.Wait()
	require.ErrorIs(t, <-done, context.Canceled)
}

// A repository added in settings shows its pull requests at once, not on the
// host's next round.
func TestRun_PollsAgainWhenTheConfigChanges(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	var added atomic.Bool
	w := &watch.Watcher{
		Store: db, Forge: fakeGitHub(t, 200, answer),
		Config: func() (config.Config, error) {
			host := config.Host{Name: "github.acme.internal", Poll: config.Duration{Duration: time.Hour}}
			if added.Load() {
				host.Repos = []config.Repo{{Name: "accounts/api"}}
			}
			return config.Config{Hosts: []config.Host{host}}, nil
		},
	}
	done := make(chan error, 1)
	var wg sync.WaitGroup
	guard.Go(ctx, &wg, func() { done <- w.Run(ctx) })
	require.Eventually(t, func() bool {
		polls, err := db.Polls(ctx)
		return err == nil && len(polls) == 1
	}, 5*time.Second, 20*time.Millisecond)

	added.Store(true)
	assert.Eventually(t, func() bool {
		pulls, err := db.Pulls(ctx)
		return err == nil && len(pulls) > 0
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

	_, err = w.Poll(ctx, config.Inbox{}, host)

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

			_, err = w.Poll(ctx, config.Inbox{}, host)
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

const labelled = `{"data": {
	"viewer": {"login": "gefersonhess"},
	"rateLimit": {"remaining": 4000, "resetAt": "2026-12-12T10:00:00Z"},
	"repository": {"pullRequests": {"nodes": [
		{"number": 1, "title": "chore(deps): bump golang.org/x/net", "author": {"login": "marta"}, "headRefOid": "a1", "updatedAt": "2026-12-12T08:00:00Z",
		 "labels": {"nodes": []}, "reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}]}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}},
		{"number": 2, "title": "Store emails", "author": {"login": "jonas"}, "headRefOid": "b1", "updatedAt": "2026-12-12T07:00:00Z",
		 "labels": {"nodes": [{"name": "Dependencies"}]}, "reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}]}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}},
		{"number": 3, "title": "Reject empty names", "author": {"login": "dependabot[bot]"}, "headRefOid": "c1", "updatedAt": "2026-12-12T06:00:00Z",
		 "labels": {"nodes": []}, "reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}]}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}},
		{"number": 4, "title": "Add login", "author": {"login": "ana"}, "headRefOid": "d1", "updatedAt": "2026-12-12T05:00:00Z",
		 "labels": {"nodes": [{"name": "bug"}]}, "reviewRequests": {"nodes": [{"requestedReviewer": {"login": "gefersonhess"}}]}, "reviews": {"nodes": []},
		 "reviewThreads": {"nodes": []}, "commits": {"nodes": []}, "closingIssuesReferences": {"nodes": []}, "timelineItems": {"nodes": []}}
	]}}
}}`

func TestPoll_Ignore(t *testing.T) {
	t.Parallel()
	byTitle := config.Ignore{Titles: []string{"CHORE(deps):*"}}
	byLabel := config.Ignore{Labels: []string{"dependencies"}}
	byAuthor := config.Ignore{Authors: []string{"Dependabot[bot]"}}
	tests := []struct {
		name    string
		inbox   config.Ignore
		repo    config.Ignore
		want    []int
		notices int
	}{
		{name: "no rules", want: []int{1, 2, 3, 4}, notices: 4},
		{name: "title in the inbox", inbox: byTitle, want: []int{2, 3, 4}, notices: 3},
		{name: "label in the inbox", inbox: byLabel, want: []int{1, 3, 4}, notices: 3},
		{name: "author in the inbox", inbox: byAuthor, want: []int{1, 2, 4}, notices: 3},
		{name: "title in the repository", repo: byTitle, want: []int{2, 3, 4}, notices: 3},
		{name: "label in the repository", repo: byLabel, want: []int{1, 3, 4}, notices: 3},
		{name: "author in the repository", repo: byAuthor, want: []int{1, 2, 4}, notices: 3},
		{name: "inbox and repository together", inbox: byTitle, repo: config.Ignore{Labels: byLabel.Labels, Authors: byAuthor.Authors}, want: []int{4}, notices: 1},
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
				Store: db, Forge: fakeGitHub(t, 200, labelled),
				Notify: func(_ context.Context, n watch.Notice) error {
					mu.Lock()
					defer mu.Unlock()
					notices = append(notices, n)
					return nil
				},
			}
			host := config.Host{Name: "h", Repos: []config.Repo{{Name: "o/r", Ignore: tt.repo}}}

			_, err = w.Poll(ctx, config.Inbox{Ignore: tt.inbox}, host)
			require.NoError(t, err)

			assert.ElementsMatch(t, tt.want, numbers(t, db))
			assert.Len(t, notices, tt.notices)
		})
	}
}

// A pull request that comes to match a rule leaves on the next poll, and
// comes back once it no longer does.
func TestPoll_IgnoreChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	w := &watch.Watcher{Store: db, Forge: fakeGitHub(t, 200, labelled)}
	host := config.Host{Name: "h", Repos: []config.Repo{{Name: "o/r"}}}
	ignoring := config.Inbox{Ignore: config.Ignore{Labels: []string{"bug"}}}

	for _, step := range []struct {
		inbox config.Inbox
		want  []int
	}{
		{want: []int{1, 2, 3, 4}},
		{inbox: ignoring, want: []int{1, 2, 3}},
		{want: []int{1, 2, 3, 4}},
	} {
		_, err := w.Poll(ctx, step.inbox, host)
		require.NoError(t, err)
		assert.ElementsMatch(t, step.want, numbers(t, db))
	}
}

func numbers(t *testing.T, db *store.Store) []int {
	t.Helper()
	pulls, err := db.Pulls(context.Background())
	require.NoError(t, err)
	var got []int
	for _, p := range pulls {
		got = append(got, p.Number)
	}
	return got
}
