// Package team lets several people use trail on one machine (ADR 0041). Each
// has settings, a store and GitHub tokens of their own, and reads only what
// GitHub shows them. They share clones, paths and language servers. It knows
// nothing of what draws a person's screen.
package team

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/watch"
)

// httpTimeout bounds one call to GitHub; a poll's query is the slowest.
const httpTimeout = 60 * time.Second

type Config struct {
	// Dir keeps the clones and each person's files.
	Dir string
	// Hosts are the only ones a person's token is taken for.
	Hosts  []string
	Server server.Config
	// Own are the files of whoever runs the server, for JoinOwn; nil for none.
	Own *Own
	// Endpoints and Remote are where a host's APIs and repositories live; nil
	// means GitHub's own addresses.
	Endpoints func(host string) forge.Endpoints
	Remote    func(host, repo string) string
}

// Own is the terminal app of whoever runs the server: its settings, its store
// and its sign-in, so that they have one inbox in both places.
type Own struct {
	ConfigPath, StorePath string
	Token                 func(host string) forge.Token
	// Lock keeps two programs from polling into one store. It fails while
	// trail watch runs, which polls then.
	Lock func() (unlock func(), err error)
}

type Team struct {
	cfg    Config
	server *server.Server
	clones *watch.Clones
	http   *http.Client

	mu     sync.Mutex
	people map[string]*Person
}

func New(ctx context.Context, cfg Config) *Team {
	if cfg.Endpoints == nil {
		cfg.Endpoints = forge.EndpointsFor
	}
	if cfg.Remote == nil {
		cfg.Remote = watch.HTTPSRemote
	}
	return &Team{
		cfg:    cfg,
		server: server.New(ctx, cfg.Server),
		clones: &watch.Clones{Root: filepath.Join(cfg.Dir, "clones"), Remote: cfg.Remote},
		http:   &http.Client{Timeout: httpTimeout},
		people: map[string]*Person{},
	}
}

// Hosts are the ones people may follow repositories on.
func (t *Team) Hosts() []string { return slices.Clone(t.cfg.Hosts) }

// Close stops the language servers, once every person has left.
func (t *Team) Close(ctx context.Context) {
	t.server.Close(ctx)
}

// personName is what a person may be called: their files are in a folder of
// that name.
var personName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

var errBadName = errors.New("a person's name is letters, digits, - and _")

// Join gives a person their part of trail until they Leave, as often as they
// joined. tokens are by host, and replace the ones they joined with before.
// Their inbox is followed until they leave or ctx is cancelled.
func (t *Team) Join(ctx context.Context, name string, tokens map[string]string) (*Person, error) {
	if !personName.MatchString(name) {
		return nil, errBadName
	}
	kept := map[string]string{}
	for host, token := range tokens {
		if slices.Contains(t.cfg.Hosts, host) && token != "" {
			kept[host] = token
		}
	}
	p, err := t.enter(ctx, name)
	if err != nil {
		return nil, err
	}
	p.setTokens(kept)
	if err := p.addHosts(kept); err != nil {
		return nil, errors.Join(err, p.Leave())
	}
	// Only now that the person's tokens and hosts are there to poll with.
	p.polled.Do(func() { p.poll(ctx) })
	return p, nil
}

// ownName is no person's: their names hold no space.
const ownName = "the terminal's"

var errNoOwn = errors.New("the terminal app's files aren't for sharing here: -own is off")

// JoinOwn is Join for whoever runs the server, with the terminal app's files.
// The caller has checked that it is them.
func (t *Team) JoinOwn(ctx context.Context) (*Person, error) {
	if t.cfg.Own == nil {
		return nil, errNoOwn
	}
	p, err := t.enter(ctx, ownName)
	if err != nil {
		return nil, err
	}
	p.polled.Do(func() { p.poll(ctx) })
	return p, nil
}

func (t *Team) enter(ctx context.Context, name string) (*Person, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.people[name]
	if p == nil {
		opened, err := t.open(ctx, name)
		if err != nil {
			return nil, err
		}
		p = opened
		t.people[name] = p
	}
	p.joined++
	return p, nil
}

// leave closes p once nobody uses it.
func (t *Team) leave(p *Person) error {
	t.mu.Lock()
	p.joined--
	last := p.joined == 0
	if last {
		delete(t.people, p.name)
	}
	t.mu.Unlock()
	if !last {
		return nil
	}
	p.stop()
	p.polling.Wait()
	if err := p.store.Close(); err != nil {
		return fmt.Errorf("closing a person's store: %w", err)
	}
	return nil
}
