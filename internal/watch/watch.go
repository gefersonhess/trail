package watch

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/store"
)

// tick is how often the loop looks for a host that is due. Hosts poll every
// few minutes, so a second of lateness doesn't matter.
const tick = time.Second

// lowBudget is the API budget below which a host polls half as often, so
// the reviewer's own use of GitHub keeps some.
const lowBudget = 500

type Watcher struct {
	// Config reads the config again before each poll, so a change made in
	// the app's settings applies at once.
	Config func() (config.Config, error)
	Store  *store.Store
	Forge  func(host string) *forge.Client
	Token  func(host string) forge.Token
	// Clones keeps bare clones; nil keeps none.
	Clones *Clones
	// SameChange reports whether a pull request on base changes the same thing
	// at two heads, in the clone at dir (ADR 0043). Nil calls every push news.
	SameChange func(ctx context.Context, dir, base, before, after string) (bool, error)
	// Notify shows notices; nil shows none.
	Notify Notifier

	// same keeps SameChange's answers, which never change for two commits.
	// Only the loop that polls uses it.
	same map[[2]string]bool
}

// Run polls each host when it is due or its settings change, until ctx is
// done.
func (w *Watcher) Run(ctx context.Context) error {
	next, polled := map[string]time.Time{}, map[string]settings{}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("watching: %w", ctx.Err())
		case <-timer.C:
		}
		cfg, err := w.Config()
		if err != nil {
			logging.From(ctx).Error("watch.config", "error", err)
			timer.Reset(time.Minute)
			continue
		}
		now := time.Now()
		if err := w.forget(ctx, cfg); err != nil {
			logging.From(ctx).Error("watch.forget", "error", err)
		}
		for _, h := range cfg.Hosts {
			current := settings{host: h, inbox: cfg.Inbox}
			if now.Before(next[h.Name]) && reflect.DeepEqual(polled[h.Name], current) {
				continue
			}
			polled[h.Name] = current
			next[h.Name] = now.Add(w.pollHost(ctx, cfg.Inbox, h))
		}
		timer.Reset(tick)
	}
}

// forget drops what the store has of hosts and repositories cfg no longer lists.
func (w *Watcher) forget(ctx context.Context, cfg config.Config) error {
	var hosts []string
	var repos []store.RepoName
	for _, h := range cfg.Hosts {
		hosts = append(hosts, h.Name)
		for _, r := range h.Repos {
			repos = append(repos, store.RepoName{Host: h.Name, Repo: r.Name})
		}
	}
	if err := errors.Join(w.Store.ForgetPolls(ctx, hosts), w.Store.ForgetPulls(ctx, repos)); err != nil {
		return fmt.Errorf("forgetting what isn't followed: %w", err)
	}
	return nil
}

// settings are what a host's poll depends on.
type settings struct {
	host  config.Host
	inbox config.Inbox
}

// pollHost polls one host and returns how long to wait before the next.
func (w *Watcher) pollHost(ctx context.Context, inbox config.Inbox, h config.Host) time.Duration {
	log := logging.From(ctx).With("host", h.Name)
	wait := h.PollEvery()
	poll, err := w.Poll(ctx, inbox, h)
	var limit *forge.RateLimitError
	switch {
	case errors.As(err, &limit):
		wait = max(time.Until(limit.Reset), wait)
		log.Warn("watch.rate_limited", "until", limit.Reset)
	case err != nil:
		log.Error("watch.poll", "error", err)
	case poll.Remaining >= 0 && poll.Remaining < lowBudget:
		wait *= 2
	}
	return wait
}

// Poll reads every repository of a host once: classifies its pull requests
// into the store, updates its clone when a head moved, sends notices, and
// records how the poll went.
func (w *Watcher) Poll(ctx context.Context, inbox config.Inbox, h config.Host) (store.Poll, error) {
	poll := store.Poll{Host: h.Name, At: time.Now(), Remaining: -1}
	gh := w.Forge(h.Name)
	var errs []error
	for _, repo := range h.Repos {
		remaining, err := w.pollRepo(ctx, gh, h, repo, inbox.For(repo))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", repo.Name, err))
			var limit *forge.RateLimitError
			if errors.As(err, &limit) || errors.Is(err, forge.ErrUnauthorized) {
				break
			}
			continue
		}
		poll.Remaining = remaining
	}
	err := errors.Join(errs...)
	if err != nil {
		poll.Error = err.Error()
	}
	if recErr := w.Store.RecordPoll(ctx, poll); recErr != nil {
		err = errors.Join(err, recErr)
	}
	return poll, err
}

func (w *Watcher) pollRepo(ctx context.Context, gh *forge.Client, h config.Host, repo config.Repo, ignore config.Ignore) (int, error) {
	read, err := gh.Pulls(ctx, repo.Name)
	if err != nil {
		return -1, err
	}
	all, err := w.Store.Pulls(ctx)
	if err != nil {
		return -1, fmt.Errorf("reading the store: %w", err)
	}
	var before []store.Pull
	seen := map[int]store.Pull{}
	for _, p := range all {
		if p.Host == h.Name && p.Repo == repo.Name {
			before = append(before, p)
			seen[p.Number] = p
		}
	}
	var after []store.Pull
	moved, updated := false, false
	var cloneErr error
	if w.SameChange != nil && pushedTo(read.Pulls, seen) && w.Clones.has(h.Name, repo.Name) {
		updated, cloneErr = true, w.updateClone(ctx, h.Name, repo.Name)
	}
	for _, p := range read.Pulls {
		if p.Draft && !repo.ListsDrafts() || ignore.Drops(p.Title, p.Author, p.Labels) {
			continue
		}
		old := seen[p.Number]
		pull, ok := Classify(h.Name, repo.Name, read.Viewer, repo.WatchWhat(), p, Seen{
			Head: old.SeenHead, Same: func(head string) bool { return w.sameChange(ctx, h.Name, repo.Name, p, head) },
		})
		if !ok {
			continue
		}
		pull.Muted = old.Muted
		w.keepQuiet(ctx, h.Name, repo.Name, p, old, &pull)
		after = append(after, pull)
		moved = moved || old.HeadSHA != p.HeadSHA
	}
	pulls := len(after)
	remaining := read.Budget.Remaining
	var discErr error
	if repo.FollowsDiscussions() {
		discussions, left, err := w.discussions(ctx, gh, h, repo, ignore, seen)
		switch {
		case errors.Is(err, forge.ErrDiscussionsOff):
			// Nothing to follow: the repository polls as pull requests only.
			logging.From(ctx).Debug("watch.discussions_off", "repo", repo.Name)
		case err != nil:
			discErr = err
			for _, p := range before {
				if p.IsDiscussion() {
					discussions = append(discussions, p)
				}
			}
		}
		after = append(after, discussions...)
		if left >= 0 {
			remaining = left
		}
	}
	if err := w.Store.PutPulls(ctx, h.Name, repo.Name, after); err != nil {
		return -1, errors.Join(discErr, fmt.Errorf("saving pull requests: %w", err))
	}
	if w.Notify != nil {
		for _, n := range Notices(repo, before, after) {
			if err := w.Notify(ctx, n); err != nil {
				logging.From(ctx).Warn("watch.notify", "error", err)
			}
		}
	}
	if w.Clones != nil && !updated && (moved || len(before) == 0) && pulls > 0 {
		cloneErr = w.updateClone(ctx, h.Name, repo.Name)
	}
	return remaining, errors.Join(discErr, cloneErr)
}

func (w *Watcher) updateClone(ctx context.Context, host, repo string) error {
	token, err := w.Token(host)(ctx)
	if err != nil {
		return fmt.Errorf("getting the token for the clone: %w", err)
	}
	return w.Clones.Update(ctx, host, repo, token)
}

func pushedTo(pulls []forge.PullRequest, seen map[int]store.Pull) bool {
	return slices.ContainsFunc(pulls, func(p forge.PullRequest) bool {
		old, known := seen[p.Number]
		return known && old.HeadSHA != p.HeadSHA
	})
}

func (w *Watcher) sameChange(ctx context.Context, host, repo string, p forge.PullRequest, before string) bool {
	if w.SameChange == nil || w.Clones == nil || before == "" {
		return false
	}
	key := [2]string{before, p.HeadSHA}
	if same, known := w.same[key]; known {
		return same
	}
	same, err := w.SameChange(ctx, w.Clones.Path(host, repo), p.BaseSHA, before, p.HeadSHA)
	if err != nil {
		// The older head may be from before the clone was made.
		logging.From(ctx).Debug("watch.same_change", "repo", repo, "number", p.Number, "error", err)
		return false
	}
	if w.same == nil {
		w.same = map[[2]string]bool{}
	}
	w.same[key] = same
	return same
}

// keepQuiet leaves a pull request where it was in the inbox, done included,
// when all that happened is a push that changed nothing of it.
func (w *Watcher) keepQuiet(ctx context.Context, host, repo string, p forge.PullRequest, old store.Pull, now *store.Pull) {
	if old.HeadSHA == "" {
		return
	}
	quiet := p.UpdatedAt.Equal(old.QuietAt)
	if old.HeadSHA != p.HeadSHA {
		quiet = old.Section == now.Section && old.Badge == now.Badge && old.Reason == now.Reason && w.sameChange(ctx, host, repo, p, old.HeadSHA)
	}
	if quiet {
		now.QuietAt, now.UpdatedAt = p.UpdatedAt, old.UpdatedAt
	}
}

// discussions reads a repository's discussions into inbox rows (ADR 0026).
// A discussion is read in full only when it changed since the last poll, or
// when the reviewer has since read what made it new. Discussions older than
// the poll's page keep their rows. remaining is the API budget left, or -1.
func (w *Watcher) discussions(ctx context.Context, gh *forge.Client, h config.Host, repo config.Repo, ignore config.Ignore, seen map[int]store.Pull) (rows []store.Pull, remaining int, err error) {
	list, err := gh.Discussions(ctx, repo.Name)
	if err != nil {
		return nil, -1, err
	}
	listed := map[int]bool{}
	for _, s := range list.Discussions {
		listed[s.Number] = true
		if s.Closed || ignore.Drops(s.Title, s.Author, s.Labels) || ignore.DropsCategory(s.Category) {
			continue
		}
		old, had := seen[s.Number]
		if had && old.IsDiscussion() && old.UpdatedAt.Equal(s.UpdatedAt) && (old.Badge == "" || old.SeenHead != old.Latest) {
			rows = append(rows, old)
			continue
		}
		d, viewer, err := gh.Discussion(ctx, repo.Name, s.Number)
		if err != nil {
			return nil, -1, err
		}
		row, ok := ClassifyDiscussion(h.Name, repo.Name, viewer, repo.WatchWhat(), d, Seen{Head: old.SeenHead})
		if !ok {
			continue
		}
		row.Muted = old.Muted
		rows = append(rows, row)
	}
	for n, old := range seen {
		if old.IsDiscussion() && !listed[n] {
			rows = append(rows, old)
		}
	}
	return rows, list.Budget.Remaining, nil
}
