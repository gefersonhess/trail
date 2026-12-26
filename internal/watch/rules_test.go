package watch_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/watch"
)

const me = "gefersonhess"

func at(hour int) time.Time {
	return time.Date(2026, 12, 12, hour, 0, 0, 0, time.UTC)
}

// base is marta's pull request that asked for my review at 9, with two
// commits.
func base() forge.PullRequest {
	return forge.PullRequest{
		Number: 412, Title: "Store user emails on signup", Author: "marta", BaseSHA: "b1", HeadSHA: "c2",
		Commits: []forge.Commit{{SHA: "c1", Subject: "Add email"}, {SHA: "c2", Subject: "Backfill emails"}},
		Events:  []forge.RequestEvent{{Actor: "marta", Reviewer: me, CreatedAt: at(9)}},
	}
}

func myReview(state, commit string, hour int) forge.Review {
	return forge.Review{Author: me, State: state, Commit: commit, SubmittedAt: at(hour)}
}

func thread(resolved bool, comments ...forge.Comment) forge.Thread {
	return forge.Thread{ID: "T1", Path: "users/store.go", Line: 31, Resolved: resolved, Comments: comments}
}

func comment(author, body string, hour int) forge.Comment {
	return forge.Comment{ID: int64(hour), Author: author, Body: body, CreatedAt: at(hour)}
}

func TestClassify(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		pull    func(p *forge.PullRequest)
		watch   config.Watch
		seen    watch.Seen
		section store.Section
		badge   string
		reason  string
		skip    bool
	}{
		{
			name:    "review requested",
			pull:    func(p *forge.PullRequest) { p.Requested = []string{me} },
			section: store.SectionRequested, badge: "new", reason: "requested by marta",
		},
		{
			name: "an answer on my thread",
			pull: func(p *forge.PullRequest) {
				p.Reviews = []forge.Review{myReview("CHANGES_REQUESTED", "c2", 10)}
				p.Threads = []forge.Thread{thread(false, comment(me, "**blocking**: empty names", 10), comment("marta", "fixed", 11))}
			},
			section: store.SectionWaiting, badge: "1 reply", reason: "marta answered your blocking thread on users/store.go:31",
		},
		{
			name: "an answer and pushes since my review",
			pull: func(p *forge.PullRequest) {
				p.Reviews = []forge.Review{myReview("CHANGES_REQUESTED", "c1", 10)}
				p.Threads = []forge.Thread{thread(false, comment(me, "why?", 10), comment("marta", "because", 11))}
			},
			section: store.SectionWaiting, badge: "1 reply", reason: "marta answered your thread on users/store.go:31 · 1 push since your review",
		},
		{
			name: "my thread, answered by me last",
			pull: func(p *forge.PullRequest) {
				p.Reviews = []forge.Review{myReview("COMMENTED", "c2", 10)}
				p.Threads = []forge.Thread{thread(false, comment("marta", "?", 10), comment(me, "answered", 11))}
			},
			seen:    watch.Seen{Head: "c2"},
			section: store.SectionWatching, reason: "by marta",
		},
		{
			name: "a resolved thread waits on no one",
			pull: func(p *forge.PullRequest) {
				p.Reviews = []forge.Review{myReview("COMMENTED", "c2", 10)}
				p.Threads = []forge.Thread{thread(true, comment(me, "nit", 10), comment("marta", "done", 11))}
			},
			seen:    watch.Seen{Head: "c2"},
			section: store.SectionWatching, reason: "by marta",
		},
		{
			name:    "pushes after my review",
			pull:    func(p *forge.PullRequest) { p.Reviews = []forge.Review{myReview("CHANGES_REQUESTED", "c1", 10)} },
			section: store.SectionWaiting, badge: "1 new", reason: "1 commit since your review: Backfill emails",
		},
		{
			name:    "a push after my review that only merged main",
			pull:    func(p *forge.PullRequest) { p.Reviews = []forge.Review{myReview("CHANGES_REQUESTED", "c1", 10)} },
			seen:    watch.Seen{Head: "c1", Same: func(head string) bool { return head == "c1" }},
			section: store.SectionWatching, reason: "by marta",
		},
		{
			name: "asked again after a push that only merged main",
			pull: func(p *forge.PullRequest) {
				p.Reviews, p.Requested = []forge.Review{myReview("CHANGES_REQUESTED", "c1", 10)}, []string{me}
			},
			seen:    watch.Seen{Same: func(string) bool { return true }},
			section: store.SectionWaiting, badge: "again", reason: "marta asked for your review again",
		},
		{
			name:    "pushes after I approved wait on no one",
			pull:    func(p *forge.PullRequest) { p.Reviews = []forge.Review{myReview("APPROVED", "c1", 10)} },
			section: store.SectionWatching, badge: "updated", reason: "by marta",
		},
		{
			name: "a comment after changes requested keeps changes requested",
			pull: func(p *forge.PullRequest) {
				p.Reviews = []forge.Review{myReview("CHANGES_REQUESTED", "c1", 10), myReview("COMMENTED", "c1", 11)}
			},
			section: store.SectionWaiting, badge: "1 new",
		},
		{
			name: "asked again after my review",
			pull: func(p *forge.PullRequest) {
				p.Requested = []string{me}
				p.Reviews = []forge.Review{myReview("CHANGES_REQUESTED", "c1", 10)}
				p.Events = append(p.Events, forge.RequestEvent{Actor: "jonas", Reviewer: me, CreatedAt: at(12)})
			},
			section: store.SectionWaiting, badge: "again", reason: "jonas asked for your review again · 1 commit since your review",
		},
		{
			name: "mine, with changes requested",
			pull: func(p *forge.PullRequest) {
				p.Author = me
				p.Reviews = []forge.Review{{Author: "marta", State: "CHANGES_REQUESTED", SubmittedAt: at(10)}}
			},
			section: store.SectionYours, badge: "changes", reason: "marta requested changes",
		},
		{
			name:    "mine, failing checks",
			pull:    func(p *forge.PullRequest) { p.Author, p.Checks = me, "FAILURE" },
			section: store.SectionYours, badge: "failing", reason: "checks are failing",
		},
		{
			name: "mine, a thread waiting on my answer",
			pull: func(p *forge.PullRequest) {
				p.Author = me
				p.Threads = []forge.Thread{thread(false, comment("marta", "why?", 10))}
			},
			section: store.SectionYours, badge: "1 comment", reason: "1 thread waiting on your answer",
		},
		{
			name:    "mine, waiting on reviewers",
			pull:    func(p *forge.PullRequest) { p.Author, p.Requested = me, []string{"marta"} },
			section: store.SectionYours, reason: "waiting on marta",
		},
		{
			name:    "watched, updated since I looked",
			seen:    watch.Seen{Head: "c1"},
			section: store.SectionWatching, badge: "updated", reason: "by marta",
		},
		{
			name:    "watched, seen",
			seen:    watch.Seen{Head: "c2"},
			section: store.SectionWatching, reason: "by marta",
		},
		{
			name:  "not involved, in a repository watched for involved ones",
			watch: config.WatchInvolved,
			skip:  true,
		},
		{
			name:    "involved through a thread, in a repository watched for involved ones",
			watch:   config.WatchInvolved,
			pull:    func(p *forge.PullRequest) { p.Threads = []forge.Thread{thread(true, comment(me, "ok", 10))} },
			seen:    watch.Seen{Head: "c2"},
			section: store.SectionWatching, reason: "by marta",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := base()
			if tt.pull != nil {
				tt.pull(&p)
			}
			w := tt.watch
			if w == "" {
				w = config.WatchAll
			}

			got, ok := watch.Classify("github.acme.internal", "accounts/api", me, w, p, tt.seen)

			if tt.skip {
				assert.False(t, ok)
				return
			}
			require.True(t, ok)
			assert.Equal(t, tt.section, got.Section)
			assert.Equal(t, tt.badge, got.Badge)
			if tt.reason != "" {
				assert.Equal(t, tt.reason, got.Reason)
			}
		})
	}
}

func TestClassify_KeepsWhatTheResumeCardShows(t *testing.T) {
	t.Parallel()
	p := base()
	p.Body, p.Checks, p.Issues = "Fixes the signup", "FAILURE", []int{918}
	p.FailingChecks = []forge.Check{{Name: "lint", State: "FAILURE", URL: "https://ci/lint"}}
	p.Reviews = []forge.Review{myReview("CHANGES_REQUESTED", "c1", 10), {Author: "jonas", State: "APPROVED", SubmittedAt: at(11)}}
	p.Threads = []forge.Thread{
		thread(false, comment(me, "**nit**: rename\nthis", 10), comment("marta", "ok", 11)),
		{ID: "T2", Path: "a.go", Comments: []forge.Comment{comment("jonas", "lgtm", 10)}},
	}

	got, ok := watch.Classify("h", "o/r", me, config.WatchAll, p, watch.Seen{})

	require.True(t, ok)
	assert.Equal(t, "b1", got.BaseSHA, "the review opens at the commits GitHub compares")
	assert.Equal(t, "failure", got.Checks)
	assert.Equal(t, []store.Check{{Name: "lint", URL: "https://ci/lint"}}, got.Failing)
	assert.Equal(t, []string{"#918"}, got.Issues)
	assert.Equal(t, 1, got.Approvals)
	assert.Equal(t, []store.Commit{{SHA: "c2", Subject: "Backfill emails"}}, got.Since, "newest first, after my review")
	require.Len(t, got.Threads, 1, "only threads I wrote in")
	assert.Equal(t, store.Thread{ID: "T1", Path: "users/store.go", Line: 31, LastBy: "marta", LastAt: at(11),
		Answered: true, Kind: "nit", First: "rename"}, got.Threads[0])
}
