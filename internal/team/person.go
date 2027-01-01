package team

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/git"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/watch"
)

var errNoToken = errors.New("no token of yours for this host")

// Person is one person's part of trail.
type Person struct {
	team  *Team
	name  string
	dir   string
	store *store.Store
	// config is the path of the person's config.toml.
	config string
	// own is set for whoever runs the server, who signs in as their terminal
	// app does.
	own *Own
	// joined counts the Joins not yet matched by a Leave. The team's lock
	// guards it.
	joined  int
	stop    context.CancelFunc
	polled  sync.Once
	polling sync.WaitGroup
	// polledElsewhere says that trail watch fills the store, whose news only
	// it hears of.
	polledElsewhere atomic.Bool

	// checkouts has a value while one of the person's checkouts is made.
	checkouts chan struct{}

	// noticed has a value after a poll found something the person asked to
	// hear about, until Follow hears of it.
	noticed chan struct{}

	mu     sync.Mutex
	tokens map[string]string
	forges map[string]*forge.Client
}

func (t *Team) open(ctx context.Context, name string) (*Person, error) {
	dir := filepath.Join(t.cfg.Dir, "people", name)
	p := &Person{
		team: t, name: name, dir: dir, config: filepath.Join(dir, "config.toml"),
		tokens: map[string]string{}, forges: map[string]*forge.Client{}, stop: func() {},
		checkouts: make(chan struct{}, 1), noticed: make(chan struct{}, 1),
	}
	path := filepath.Join(dir, "trail.db")
	if name == ownName {
		p.dir, p.own = filepath.Join(t.cfg.Dir, "own"), t.cfg.Own
		p.config, path = p.own.ConfigPath, p.own.StorePath
	}
	db, err := store.Open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("opening a person's store: %w", err)
	}
	p.store = db
	return p, nil
}

// Leave ends one Join, after its Serve has returned.
func (p *Person) Leave() error { return p.team.leave(p) }

func (p *Person) Store() *store.Store { return p.store }

// ConfigPath is the person's config.toml.
func (p *Person) ConfigPath() string { return p.config }

func (p *Person) Config() (config.Config, error) {
	cfg, err := config.Load(p.ConfigPath())
	if err != nil {
		return config.Config{}, fmt.Errorf("reading a person's settings: %w", err)
	}
	return cfg, nil
}

// Forge is host's GitHub as the person. Without a token of theirs its calls
// fail before they reach the network.
func (p *Person) Forge(host string) *forge.Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.forges[host] == nil {
		p.forges[host] = forge.New(p.team.cfg.Endpoints(host), p.token(host), p.team.http)
	}
	return p.forges[host]
}

// token reads the person's token when a request needs it, so a new one is
// used at once. It never falls back to a sign-in of whoever runs the server.
func (p *Person) token(host string) forge.Token {
	if p.own != nil {
		token := p.own.Token(host)
		return func(ctx context.Context) (string, error) {
			value, err := token(ctx)
			if err != nil {
				return "", fmt.Errorf("%w: %s: %w", errNoToken, host, err)
			}
			return value, nil
		}
	}
	return func(context.Context) (string, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		token := p.tokens[host]
		if token == "" {
			return "", fmt.Errorf("%w: %s", errNoToken, host)
		}
		return token, nil
	}
}

func (p *Person) setTokens(tokens map[string]string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tokens = tokens
}

// addHosts lists the hosts the person has a token for in their settings, where
// they add the repositories to follow.
func (p *Person) addHosts(tokens map[string]string) error {
	cfg, err := p.Config()
	if err != nil {
		return err
	}
	added := false
	for _, host := range p.team.cfg.Hosts {
		if _, ok := cfg.Host(host); ok || tokens[host] == "" {
			continue
		}
		cfg.Hosts = append(cfg.Hosts, config.Host{Name: host})
		added = true
	}
	if !added {
		return nil
	}
	if err := config.Save(p.ConfigPath(), cfg); err != nil {
		return fmt.Errorf("writing a person's settings: %w", err)
	}
	return nil
}

// poll keeps the person's inbox current until they leave.
func (p *Person) poll(ctx context.Context) {
	ctx, p.stop = context.WithCancel(ctx)
	w := &watch.Watcher{Config: p.Config, Store: p.store, Forge: p.Forge, Token: p.token, Clones: p.team.clones, SameChange: server.SameChange, Notify: p.notice}
	guard.Go(ctx, &p.polling, func() {
		unlock, ok := p.lock(ctx)
		if !ok {
			return
		}
		defer unlock()
		if err := w.Run(ctx); err != nil && ctx.Err() == nil {
			logging.From(ctx).Error("team.poll", "error", err)
		}
	})
}

// lockEvery is how often the server looks whether trail watch has stopped.
const lockEvery = time.Minute

// lock waits until nobody else polls into the person's store, or ctx is
// cancelled.
func (p *Person) lock(ctx context.Context) (unlock func(), ok bool) {
	if p.own == nil {
		return func() {}, true
	}
	for {
		unlock, err := p.own.Lock()
		if err == nil {
			p.polledElsewhere.Store(false)
			return unlock, true
		}
		p.polledElsewhere.Store(true)
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(lockEvery):
		}
	}
}

func (p *Person) notice(context.Context, watch.Notice) error {
	select {
	case p.noticed <- struct{}{}:
	default:
	}
	return nil
}

// followEvery is how often Follow looks whether the person has dealt with
// something in the inbox.
const followEvery = 2 * time.Second

// Waiting are the pull requests and discussions that need the person.
type Waiting struct {
	Pulls []store.Pull
	// News says that some came or changed in a way the person asked to hear
	// about.
	News bool
}

// Follow tells what needs the person now and after each change, until ctx is
// cancelled. One Follow a person hears of the news.
func (p *Person) Follow(ctx context.Context, tell func(Waiting)) error {
	timer := time.NewTicker(followEvery)
	defer timer.Stop()
	var last []store.Pull
	for first, news := true, false; ; first, news = false, false {
		if !first {
			select {
			case <-ctx.Done():
				return fmt.Errorf("following the inbox: %w", ctx.Err())
			case <-timer.C:
			case <-p.noticed:
				news = true
			}
		}
		pulls, err := p.store.Pulls(ctx)
		if err != nil {
			return fmt.Errorf("reading the inbox: %w", err)
		}
		pulls = slices.DeleteFunc(pulls, func(pull store.Pull) bool {
			return pull.Done || pull.Muted || pull.Section != store.SectionWaiting && pull.Section != store.SectionRequested
		})
		if p.polledElsewhere.Load() && !first {
			news = slices.ContainsFunc(pulls, func(pull store.Pull) bool {
				return !slices.ContainsFunc(last, func(old store.Pull) bool { return sameRow(old, pull) })
			})
		}
		if first || news || !slices.EqualFunc(pulls, last, sameRow) {
			tell(Waiting{Pulls: pulls, News: news})
		}
		last = pulls
	}
}

func sameRow(a, b store.Pull) bool {
	return a.Host == b.Host && a.Repo == b.Repo && a.Number == b.Number && a.Title == b.Title && a.Reason == b.Reason
}

// Serve runs a protocol v1 session as the person until in ends or ctx is
// cancelled. The session also opens folder, which the caller knows the person
// may read; empty for none.
func (p *Person) Serve(ctx context.Context, in io.Reader, out io.Writer, folder string) error {
	if err := p.team.server.Session(ctx, in, out, server.Client{Pulls: p, Folder: folder}); err != nil {
		return fmt.Errorf("serving a person: %w", err)
	}
	return nil
}

var _ server.Pulls = (*Person)(nil)

// Commits asks GitHub for the pull request as the person.
func (p *Person) Commits(ctx context.Context, pull protocol.PullRequest) (base, head string, err error) {
	pr, err := p.pull(ctx, pull)
	if err != nil {
		return "", "", err
	}
	return pr.BaseSHA, pr.HeadSHA, nil
}

func (p *Person) pull(ctx context.Context, pull protocol.PullRequest) (forge.PullRequest, error) {
	pr, _, err := p.Forge(pull.Host).Pull(ctx, pull.Repo, pull.Number)
	switch {
	case errors.Is(err, errNoToken) && p.own != nil:
		return forge.PullRequest{}, protocol.NewError(protocol.NoAccess, "trail in your terminal isn't signed in to "+pull.Host+": run gh auth login --hostname "+pull.Host)
	case errors.Is(err, errNoToken):
		return forge.PullRequest{}, protocol.NewError(protocol.NoAccess, "you have no token for "+pull.Host+": add one in Pi Roam's settings")
	case errors.Is(err, forge.ErrUnauthorized):
		return forge.PullRequest{}, protocol.NewError(protocol.NoAccess, pull.Host+" refuses your token: it may have expired")
	case errors.Is(err, forge.ErrNotFound), errors.Is(err, forge.ErrForbidden):
		return forge.PullRequest{}, protocol.NewError(protocol.NoAccess,
			fmt.Sprintf("%s doesn't show you %s#%d: it may not exist, or your token doesn't cover it", pull.Host, pull.Repo, pull.Number))
	case err != nil:
		return forge.PullRequest{}, fmt.Errorf("asking for the pull request: %w", err)
	}
	return pr, nil
}

// Clone brings commits into the team's clone with the person's token. The
// clone is whoever's fetched it first, so what it holds says nothing about
// what the person may read.
func (p *Person) Clone(ctx context.Context, pull protocol.PullRequest, commits ...string) (string, error) {
	token, err := p.token(pull.Host)(ctx)
	if err != nil {
		return "", err
	}
	dir := p.team.clones.Path(pull.Host, pull.Repo)
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); errors.Is(err, fs.ErrNotExist) {
		if err := p.team.clones.Update(ctx, pull.Host, pull.Repo, token); err != nil {
			return "", fmt.Errorf("cloning: %w", err)
		}
	}
	repo, err := git.Open(ctx, dir)
	if err != nil {
		return "", fmt.Errorf("opening the clone: %w", err)
	}
	missing := slices.ContainsFunc(commits, func(c string) bool {
		_, err := repo.Resolve(ctx, c)
		return err != nil
	})
	if !missing {
		return dir, nil
	}
	if _, err := repo.Fetch(ctx, "origin", commits, git.Credentials{URL: "https://" + pull.Host, Token: token}); err != nil {
		return "", fmt.Errorf("fetching: %w", err)
	}
	return dir, nil
}

// CheckoutMain is a folder of the person's own with the repository's default
// branch, for an agent to work in on a discussion, which no change belongs to.
func (p *Person) CheckoutMain(ctx context.Context, discussion protocol.PullRequest) (string, error) {
	// The clone is the team's: GitHub says whether the person may read it.
	if _, _, err := p.Forge(discussion.Host).Discussion(ctx, discussion.Repo, discussion.Number); err != nil {
		return "", fmt.Errorf("asking for the discussion: %w", err)
	}
	token, err := p.token(discussion.Host)(ctx)
	if err != nil {
		return "", err
	}
	if err := p.team.clones.Update(ctx, discussion.Host, discussion.Repo, token); err != nil {
		return "", fmt.Errorf("bringing the clone up to date: %w", err)
	}
	return p.checkout(ctx, discussion, p.team.clones.Path(discussion.Host, discussion.Repo), fmt.Sprintf("discussion-%d", discussion.Number), "HEAD")
}

// Checkout is a folder of the person's own with the pull request's branch
// checked out, for an agent to work in. It moves to a new head until someone
// changes something there.
func (p *Person) Checkout(ctx context.Context, pull protocol.PullRequest) (string, error) {
	pr, err := p.pull(ctx, pull)
	if err != nil {
		return "", err
	}
	clone, err := p.Clone(ctx, pull, pr.HeadSHA)
	if err != nil {
		return "", err
	}
	return p.checkout(ctx, pull, clone, pr.HeadRef, pr.HeadSHA)
}

// checkout puts rev of clone in the folder for of, on branch.
func (p *Person) checkout(ctx context.Context, of protocol.PullRequest, clone, branch, rev string) (string, error) {
	select {
	case p.checkouts <- struct{}{}:
		defer func() { <-p.checkouts }()
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for another checkout: %w", ctx.Err())
	}
	repo, err := git.Open(ctx, clone)
	if err != nil {
		return "", fmt.Errorf("opening the clone: %w", err)
	}
	head, err := repo.Resolve(ctx, rev)
	if err != nil {
		return "", fmt.Errorf("finding the head: %w", err)
	}
	dir := filepath.Join(p.dir, "checkouts", of.Host, filepath.FromSlash(of.Repo), strconv.Itoa(of.Number))
	if err := repo.Checkout(ctx, dir, p.team.cfg.Remote(of.Host, of.Repo), branch, head); err != nil {
		return "", fmt.Errorf("checking it out: %w", err)
	}
	return dir, nil
}
