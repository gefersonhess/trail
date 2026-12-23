package watch_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/watch"
)

func hourOf(hour int) time.Time {
	return time.Date(2026, 12, 21, hour, 0, 0, 0, time.UTC)
}

func note(id, who, body string, hour int) forge.Comment {
	return forge.Comment{NodeID: id, Author: who, Body: body, CreatedAt: at(hour)}
}

// release is a discussion by dan where "me" asked a question that alice
// answered, and carol mentioned "me" in another thread.
var release = forge.Discussion{
	ID: "D1", Number: 418, Title: "Release plan", Author: "dan", Category: "Q&A", URL: "https://h/d/418", UpdatedAt: hourOf(12),
	Threads: []forge.Thread{
		{ID: "A", Comments: []forge.Comment{
			note("A", "me", "Do we cut on Friday?", 9),
			note("A2", "alice", "Thursday is better", 11),
		}},
		{ID: "B", Comments: []forge.Comment{
			note("B", "bo", "Who owns the changelog?", 8),
			note("B2", "carol", "@me can you take it?", 10),
		}},
	},
}

func TestClassifyDiscussion(t *testing.T) {
	t.Parallel()
	mine := release
	mine.Author = "me"
	quiet := forge.Discussion{Number: 7, Title: "Docs", Author: "dan", Category: "Ideas", Threads: []forge.Thread{
		{ID: "C", Comments: []forge.Comment{note("C", "erin", "typo on page 2", 10)}},
	}}
	closed := release
	closed.Closed = true
	tests := []struct {
		name    string
		watch   config.Watch
		d       forge.Discussion
		seen    string
		ok      bool
		section store.Section
		badge   string
		reason  string
	}{
		{name: "answered in my thread", d: release, ok: true, section: store.SectionWaiting,
			badge: "1 reply", reason: "alice answered you in “Do we cut on Friday?”"},
		{name: "read the answer, still mentioned after it", d: release, seen: "A2", ok: true, section: store.SectionWatching},
		{name: "read the mention but not the answer", d: release, seen: "B2", ok: true, section: store.SectionWaiting, badge: "1 reply"},
		{name: "mentioned only", d: forge.Discussion{Number: 9, Author: "dan", Category: "General", Threads: release.Threads[1:]},
			ok: true, section: store.SectionWaiting, badge: "mentioned", reason: "carol mentioned you"},
		{name: "mine, with new comments", d: mine, seen: "A", ok: true, section: store.SectionYours,
			badge: "2 new", reason: "2 new comments since you looked · carol, alice"},
		{name: "watching, all new", d: quiet, ok: true, section: store.SectionWatching, badge: "1 new", reason: "1 new comment · erin"},
		{name: "watching, read", d: quiet, seen: "C", ok: true, section: store.SectionWatching, reason: "by dan · Ideas"},
		{name: "not involved, watching involved only", watch: config.WatchInvolved, d: quiet},
		{name: "closed", d: closed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := watch.ClassifyDiscussion("h", "o/r", "me", tt.watch, tt.d, watch.Seen{Head: tt.seen})

			require.Equal(t, tt.ok, ok)
			if !ok {
				return
			}
			assert.Equal(t, store.KindDiscussion, got.Kind)
			assert.Equal(t, tt.section, got.Section)
			assert.Equal(t, tt.badge, got.Badge)
			if tt.reason != "" {
				assert.Equal(t, tt.reason, got.Reason)
			}
		})
	}
}

// The newest comment is what opening a discussion marks seen.
func TestClassifyDiscussion_Latest(t *testing.T) {
	t.Parallel()
	got, ok := watch.ClassifyDiscussion("h", "o/r", "me", config.WatchAll, release, watch.Seen{})

	require.True(t, ok)
	assert.Equal(t, "A2", got.Latest)
}

func TestNotices_Discussions(t *testing.T) {
	t.Parallel()
	old := store.Pull{Kind: store.KindDiscussion, Repo: "o/r", Number: 418, Title: "Release plan", Section: store.SectionWatching, Reason: "by dan · Q&A"}
	news := old
	news.Badge, news.Reason = "1 new", "1 new comment · erin"
	fresh := store.Pull{Kind: store.KindDiscussion, Repo: "o/r", Number: 420, Title: "Docs freeze", Section: store.SectionWatching, Reason: "by dan · General"}
	tests := []struct {
		name   string
		repo   config.Repo
		before []store.Pull
		after  []store.Pull
		want   []watch.Notice
	}{
		{name: "the first poll only learns what is there", after: []store.Pull{news, fresh}},
		{
			name: "a new comment and a new discussion", before: []store.Pull{old}, after: []store.Pull{news, fresh},
			// Discussions notify whatever the repository's notify list says.
			repo: config.Repo{Notify: []config.Notify{config.NotifyPushes}},
			want: []watch.Notice{
				{Title: "o/r ¶418", Body: "1 new comment · erin"},
				{Title: "o/r ¶420: new discussion", Body: "Docs freeze · by dan · General"},
			},
		},
		{name: "read since", before: []store.Pull{news}, after: []store.Pull{old}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, watch.Notices(tt.repo, tt.before, tt.after))
		})
	}
}

// discussionsGitHub answers a poll: no pull requests, and the discussions
// in list, each read in full from full by number. It counts the full reads.
// With off, the repository has discussions turned off.
type discussionsGitHub struct {
	off   bool
	list  string
	full  map[int]string
	mu    sync.Mutex
	reads []int
}

func (g *discussionsGitHub) forge(t *testing.T) func(string) *forge.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		assert.NoError(t, json.Unmarshal(data, &req))
		header := `"viewer": {"login": "me"}, "rateLimit": {"remaining": 3000, "resetAt": "2026-12-21T13:00:00Z"}`
		switch {
		case strings.Contains(req.Query, "pullRequests("):
			_, _ = io.WriteString(w, `{"data": {`+header+`, "repository": {"pullRequests": {"nodes": []}}}}`)
		case strings.Contains(req.Query, "discussions(") && g.off:
			_, _ = io.WriteString(w, `{"data": {`+header+`, "repository": {"hasDiscussionsEnabled": false, "discussions": null}}}`)
		case strings.Contains(req.Query, "discussions("):
			_, _ = io.WriteString(w, `{"data": {`+header+`, "repository": {"hasDiscussionsEnabled": true, "discussions": {"nodes": [`+g.list+`]}}}}`)
		default:
			n, _ := req.Variables["number"].(float64)
			g.mu.Lock()
			g.reads = append(g.reads, int(n))
			g.mu.Unlock()
			_, _ = io.WriteString(w, `{"data": {`+header+`, "repository": {"discussion": `+g.full[int(n)]+`}}}`)
		}
	}))
	t.Cleanup(srv.Close)
	client := forge.New(forge.Endpoints{REST: srv.URL, GraphQL: srv.URL + "/graphql"},
		func(context.Context) (string, error) { return "t", nil }, srv.Client())
	return func(string) *forge.Client { return client }
}

func (g *discussionsGitHub) fullReads() []int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]int(nil), g.reads...)
}

const releaseFull = `{"id": "D1", "number": 418, "title": "Release plan", "body": "", "url": "https://h/d/418",
	"closed": false, "locked": false, "createdAt": "2026-12-18T10:00:00Z", "updatedAt": "2026-12-21T11:00:00Z",
	"author": {"login": "dan"}, "category": {"name": "Q&A", "isAnswerable": true}, "labels": {"nodes": []},
	"comments": {"pageInfo": {"hasNextPage": false}, "nodes": [
		{"id": "A", "databaseId": 1, "url": "u", "body": "Do we cut on Friday?", "createdAt": "2026-12-21T09:00:00Z",
		 "author": {"login": "me"}, "isAnswer": false, "replies": {"pageInfo": {"hasNextPage": false}, "nodes": [
			{"id": "A2", "databaseId": 2, "url": "u", "body": "Thursday is better", "createdAt": "2026-12-21T11:00:00Z", "author": {"login": "alice"}}]}}]}}`

func summary(number int, title, category, updated string) string {
	return `{"number": ` + strconv.Itoa(number) + `, "title": "` + title + `", "url": "u",
		"closed": false, "locked": false, "createdAt": "2026-12-18T10:00:00Z", "updatedAt": "` + updated + `",
		"author": {"login": "dan"}, "category": {"name": "` + category + `"}, "labels": {"nodes": []}}`
}

func TestPoll_Discussions(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	on := true
	host := config.Host{Name: "h", Repos: []config.Repo{{Name: "o/r", Discussions: &on, Ignore: config.Ignore{Categories: []string{"announcements"}}}}}
	gh := &discussionsGitHub{
		list: summary(418, "Release plan", "Q&A", "2026-12-21T11:00:00Z") + "," + summary(5, "Office party", "Announcements", "2026-12-21T12:00:00Z"),
		full: map[int]string{418: releaseFull},
	}
	w := &watch.Watcher{Store: db, Forge: gh.forge(t)}

	_, err = w.Poll(context.Background(), config.Inbox{}, host)
	require.NoError(t, err)
	_, err = w.Poll(context.Background(), config.Inbox{}, host)
	require.NoError(t, err)

	pulls, err := db.Pulls(context.Background())
	require.NoError(t, err)
	require.Len(t, pulls, 1, "Announcements are ignored")
	assert.True(t, pulls[0].IsDiscussion())
	assert.Equal(t, store.SectionWaiting, pulls[0].Section)
	assert.Equal(t, []int{418}, gh.fullReads(), "the second poll reads nothing that didn't change")

	require.NoError(t, db.MarkSeen(context.Background(), "h", "o/r", 418, pulls[0].Latest))
	_, err = w.Poll(context.Background(), config.Inbox{}, host)
	require.NoError(t, err)

	pulls, err = db.Pulls(context.Background())
	require.NoError(t, err)
	require.Len(t, pulls, 1)
	assert.Equal(t, store.SectionWatching, pulls[0].Section, "reading the answer takes it off waiting on you")
	assert.Equal(t, []int{418, 418}, gh.fullReads())
}

// Without the flag, a poll never asks for discussions.
func TestPoll_DiscussionsOff(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	gh := &discussionsGitHub{list: summary(418, "Release plan", "Q&A", "2026-12-21T11:00:00Z"), full: map[int]string{418: releaseFull}}
	w := &watch.Watcher{Store: db, Forge: gh.forge(t)}

	_, err = w.Poll(context.Background(), config.Inbox{}, config.Host{Name: "h", Repos: []config.Repo{{Name: "o/r"}}})

	require.NoError(t, err)
	pulls, err := db.Pulls(context.Background())
	require.NoError(t, err)
	assert.Empty(t, pulls)
	assert.Empty(t, gh.fullReads())
}

// A repository with discussions turned off on GitHub polls as pull requests
// only, without an error.
func TestPoll_DiscussionsTurnedOff(t *testing.T) {
	t.Parallel()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, db.Close()) })
	on := true
	host := config.Host{Name: "h", Repos: []config.Repo{{Name: "o/r", Discussions: &on}}}
	w := &watch.Watcher{Store: db, Forge: (&discussionsGitHub{off: true}).forge(t)}

	_, err = w.Poll(context.Background(), config.Inbox{}, host)

	require.NoError(t, err)
	pulls, err := db.Pulls(context.Background())
	require.NoError(t, err)
	assert.Empty(t, pulls)
}
