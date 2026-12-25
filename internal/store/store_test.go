package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail/internal/store"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func open(t *testing.T, path string) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, s.Close()) })
	return s
}

func TestReviewState_RoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	key := store.PullKey("github.acme.internal", "accounts/api", 412)
	want := store.ReviewState{
		Seen:      map[string]bool{"h1": true},
		Positions: map[string]store.Position{"p1": {Step: 3, Path: "users/store.go", Line: 31}},
		Comments: []store.Comment{{
			ID: "c1", Path: "users/store.go", Side: store.SideHead, Line: 31, Anchor: "return errTooLong",
			Kind: store.KindBlocking, Body: "empty names no longer fail", Created: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
		}},
		Verdict:      store.VerdictRequestChanges,
		Note:         "owner of the users table",
		ReviewedHead: "a41c9e2",
		Findings:     map[string]store.FindingState{"f1": store.FindingDismissed},
	}

	empty, err := s.ReviewState(ctx, key)
	require.NoError(t, err)
	require.NoError(t, s.SaveReviewState(ctx, key, want))
	got, err := s.ReviewState(ctx, key)

	require.NoError(t, err)
	assert.Equal(t, store.ReviewState{}, empty)
	assert.Equal(t, want, got)
}

func TestKeys_NameTheReviewNotItsCommits(t *testing.T) {
	t.Parallel()
	assert.Equal(t, store.Key("pull:github.acme.internal/accounts/api#412"), store.PullKey("github.acme.internal", "accounts/api", 412))
	assert.Equal(t, store.Key("local:/src/api:main..feature"), store.LocalKey("/src/api", "main", "feature"))
}

// The app and trail watch open the same file; each sees the other's writes,
// and the version tells the app when to read again.
func TestTwoProcesses_SeeEachOthersWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "trail.db")
	app, watch := open(t, path), open(t, path)
	before, err := app.Version(ctx)
	require.NoError(t, err)

	require.NoError(t, watch.PutPulls(ctx, "h", "o/r", []store.Pull{pull(1, store.SectionWaiting, 10)}))
	after, err := app.Version(ctx)
	require.NoError(t, err)
	pulls, err := app.Pulls(ctx)

	require.NoError(t, err)
	assert.Greater(t, after, before)
	require.Len(t, pulls, 1)
	assert.Equal(t, "pull 1", pulls[0].Title)
}

func TestPutPulls(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{pull(1, store.SectionWaiting, 10), pull(2, store.SectionWatching, 20)}))
	require.NoError(t, s.PutPulls(ctx, "h", "o/other", []store.Pull{pull(7, store.SectionYours, 5)}))
	require.NoError(t, s.Mute(ctx, "h", "o/r", 1, true))
	require.NoError(t, s.MarkSeen(ctx, "h", "o/r", 1, "abc"))

	// #2 closed; #1 read again with a new title.
	updated := pull(1, store.SectionWaiting, 10)
	updated.Title = "renamed"
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{updated}))
	pulls, err := s.Pulls(ctx)

	require.NoError(t, err)
	require.Len(t, pulls, 2)
	assert.Equal(t, 1, pulls[0].Number, "newest first")
	assert.Equal(t, "renamed", pulls[0].Title)
	assert.True(t, pulls[0].Muted, "the reviewer's settings are kept")
	assert.Equal(t, "abc", pulls[0].SeenHead)
	assert.Equal(t, 7, pulls[1].Number, "another repository is untouched")

	require.NoError(t, s.PutPulls(ctx, "h", "o/r", nil))
	pulls, err = s.Pulls(ctx)
	require.NoError(t, err)
	assert.Len(t, pulls, 1, "an empty read closes them all")
}

func TestMarkDone_LastsUntilThePullRequestChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{pull(1, store.SectionWaiting, 10)}))

	require.NoError(t, s.MarkDone(ctx, "h", "o/r", 1, true))
	done, err := s.Pull(ctx, "h", "o/r", 1)
	require.NoError(t, err)
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{pull(1, store.SectionWaiting, 10)}))
	stillDone, err := s.Pull(ctx, "h", "o/r", 1)
	require.NoError(t, err)
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{pull(1, store.SectionWaiting, 11)}))
	changed, err := s.Pull(ctx, "h", "o/r", 1)
	require.NoError(t, err)

	assert.True(t, done.Done)
	assert.True(t, stillDone.Done, "read again unchanged")
	assert.False(t, changed.Done, "back once it changes")
	assert.ErrorIs(t, s.MarkDone(ctx, "h", "o/r", 99, true), store.ErrNotFound)
	_, err = s.Pull(ctx, "h", "o/r", 99)
	assert.ErrorIs(t, err, store.ErrNotFound)
}

func TestPolls(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	at := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

	require.NoError(t, s.RecordPoll(ctx, store.Poll{Host: "b", At: at, Remaining: 4812}))
	require.NoError(t, s.RecordPoll(ctx, store.Poll{Host: "a", At: at, Error: "401", Remaining: -1}))
	require.NoError(t, s.RecordPoll(ctx, store.Poll{Host: "b", At: at.Add(time.Minute), Remaining: 4800}))
	polls, err := s.Polls(ctx)

	require.NoError(t, err)
	require.Len(t, polls, 2)
	assert.Equal(t, store.Poll{Host: "a", At: at.Local(), Error: "401", Remaining: -1}, polls[0])
	assert.Equal(t, 4800, polls[1].Remaining)
}

// A host taken out of the config keeps no last poll, so status doesn't show
// its old error forever.
func TestForgetPolls(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	at := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	for _, host := range []string{"a", "https://a", "b"} {
		require.NoError(t, s.RecordPoll(ctx, store.Poll{Host: host, At: at, Remaining: -1}))
	}

	require.NoError(t, s.ForgetPolls(ctx, []string{"a", "b"}))
	polls, err := s.Polls(ctx)

	require.NoError(t, err)
	var hosts []string
	for _, p := range polls {
		hosts = append(hosts, p.Host)
	}
	assert.Equal(t, []string{"a", "b"}, hosts)
	require.NoError(t, s.ForgetPolls(ctx, nil))
	polls, err = s.Polls(ctx)
	require.NoError(t, err)
	assert.Empty(t, polls, "no host left keeps nothing")
}

func TestOpen_KeepsWhatWasSaved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "trail.db")
	first, err := store.Open(ctx, path)
	require.NoError(t, err)
	require.NoError(t, first.SaveReviewState(ctx, "k", store.ReviewState{Note: "kept"}))
	require.NoError(t, first.Close())

	again := open(t, path)
	st, err := again.ReviewState(ctx, "k")

	require.NoError(t, err)
	assert.Equal(t, "kept", st.Note)
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "only its owner may read it")
}

func pull(n int, section store.Section, minute int) store.Pull {
	return store.Pull{
		Host: "h", Repo: "o/r", Number: n, Title: "pull " + string(rune('0'+n)),
		Section: section, UpdatedAt: time.Date(2026, 12, 12, 9, minute, 0, 0, time.UTC),
	}
}

func TestPutPulls_NamesEachByItsRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{{Number: 1, Title: "no host or repo set"}}))

	p, err := s.Pull(ctx, "h", "o/r", 1)

	require.NoError(t, err)
	assert.Equal(t, "h", p.Host)
	assert.Equal(t, "o/r", p.Repo)
}

func TestMarkDone_WithoutAnUpdateTime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{{Number: 1}}))

	require.NoError(t, s.MarkDone(ctx, "h", "o/r", 1, true))
	p, err := s.Pull(ctx, "h", "o/r", 1)

	require.NoError(t, err)
	assert.True(t, p.Done)
}

func TestSetSize_OutlivesAPoll(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "trail.db"))
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{pull(1, store.SectionRequested, 10)}))
	before, err := s.Pull(ctx, "h", "o/r", 1)
	require.NoError(t, err)

	size := store.Size{Head: "abc", Paths: 3, Changes: 12, Untested: 2}
	require.NoError(t, s.SetSize(ctx, "h", "o/r", 1, size))
	require.NoError(t, s.PutPulls(ctx, "h", "o/r", []store.Pull{pull(1, store.SectionRequested, 11)}))
	after, err := s.Pull(ctx, "h", "o/r", 1)
	require.NoError(t, err)

	assert.Nil(t, before.Size, "unmeasured until asked")
	require.NotNil(t, after.Size)
	assert.Equal(t, size, *after.Size)
	assert.ErrorIs(t, s.SetSize(ctx, "h", "o/r", 99, size), store.ErrNotFound)
}

// The app opens the store while trail watch, or another screen of the same
// person, closes it.
func TestOpen_WhileAnotherCloses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "trail.db")
	db, err := store.Open(ctx, path)
	require.NoError(t, err)
	for i := range 200 {
		require.NoError(t, db.PutPulls(ctx, "h", "o/r", []store.Pull{{Number: i, Title: "x"}}))
		closed := make(chan error, 1)
		closing := db
		go func() { closed <- closing.Close() }()
		time.Sleep(time.Duration(i%20) * 50 * time.Microsecond)
		db, err = store.Open(ctx, path)
		require.NoError(t, err)
		require.NoError(t, <-closed)
	}
	require.NoError(t, db.Close())
}
