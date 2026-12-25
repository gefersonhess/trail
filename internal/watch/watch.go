package watch

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
	// Notify shows notices; nil shows none.
	Notify Notifier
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
		names := make([]string, len(cfg.Hosts))
		for i, h := range cfg.Hosts {
			names[i] = h.Name
		}
		if err := w.Store.ForgetPolls(ctx, names); err != nil {
			logging.From(ctx).Error("watch.forget_polls", "error", err)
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
	moved := false
	for _, p := range read.Pulls {
		if p.Draft && !repo.ListsDrafts() || ignore.Drops(p.Title, p.Author, p.Labels) {
			continue
		}
		old := seen[p.Number]
		pull, ok := Classify(h.Name, repo.Name, read.Viewer, repo.WatchWhat(), p, Seen{Head: old.SeenHead})
		if !ok {
			continue
		}
		pull.Muted = old.Muted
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
	if w.Clones != nil && (moved || len(before) == 0) && pulls > 0 {
		token, err := w.Token(h.Name)(ctx)
		if err != nil {
			return remaining, errors.Join(discErr, fmt.Errorf("getting the token for the clone: %w", err))
		}
		if err := w.Clones.Update(ctx, h.Name, repo.Name, token); err != nil {
			return remaining, errors.Join(discErr, err)
		}
	}
	return remaining, discErr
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
