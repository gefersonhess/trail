package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/tui"
)

// httpTimeout bounds one call to GitHub; a poll's query is the slowest.
const httpTimeout = 60 * time.Second

var errNotPull = errors.New("not a pull request")

// forges hands out one client per host, signed in as the config says, or
// with gh for a host the config doesn't list.
func forges(c config.Config, env *envTokens) func(host string) *forge.Client {
	var mu sync.Mutex
	clients := map[string]*forge.Client{}
	httpClient := &http.Client{Timeout: httpTimeout}
	return func(host string) *forge.Client {
		mu.Lock()
		defer mu.Unlock()
		if gh, ok := clients[host]; ok {
			return gh
		}
		gh := forge.New(forge.EndpointsFor(host), tokenFor(c, host, env), httpClient)
		clients[host] = gh
		return gh
	}
}

var pullURL = regexp.MustCompile(`^https?://([^/]+)/([^/]+/[^/]+)/pull/(\d+)`)

// pullRef reads "#123", "123" or a pull request's URL. A number names a pull
// request of the repository's origin.
func pullRef(ctx context.Context, arg, repoDir string) (tui.PullRef, error) {
	if m := pullURL.FindStringSubmatch(arg); m != nil {
		n, err := strconv.Atoi(m[3])
		if err != nil {
			return tui.PullRef{}, fmt.Errorf("reading the pull request's number: %w", err)
		}
		return tui.PullRef{Host: m[1], Repo: m[2], Number: n}, nil
	}
	n, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
	if err != nil || n <= 0 {
		return tui.PullRef{}, errNotPull
	}
	host, repo, err := origin(ctx, repoDir)
	if err != nil {
		return tui.PullRef{}, err
	}
	return tui.PullRef{Host: host, Repo: repo, Number: n}, nil
}

// origin is the host and owner/name of the repository's origin remote.
func origin(ctx context.Context, repoDir string) (host, repo string, err error) {
	//nolint:gosec // G204: the program is git and the directory one argument; no shell runs.
	out, err := exec.CommandContext(ctx, "git", "-C", repoDir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", "", fmt.Errorf("reading the origin remote: %w", err)
	}
	return parseRemote(strings.TrimSpace(string(out)))
}

// runsBuild reports whether the config lets reviews in repoDir run the
// repository's build. A repository without an origin isn't in the config.
func runsBuild(ctx context.Context, c config.Config, repoDir string) bool {
	host, repo, err := origin(ctx, repoDir)
	if err != nil {
		logging.From(ctx).Debug("run_build.no_origin", "error", err)
		return false
	}
	return c.RunsBuild(host, repo)
}

var scpRemote = regexp.MustCompile(`^(?:[^@]+@)?([^:/]+):(.+)$`)

func parseRemote(remote string) (host, repo string, err error) {
	var path string
	if u, err := url.Parse(remote); err == nil && u.Host != "" {
		host, path = u.Hostname(), u.Path
	} else if m := scpRemote.FindStringSubmatch(remote); m != nil {
		host, path = m[1], m[2]
	} else {
		return "", "", fmt.Errorf("origin %q isn't a GitHub remote", remote)
	}
	repo = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if strings.Count(repo, "/") != 1 {
		return "", "", fmt.Errorf("origin %q isn't owner/name on a host", remote)
	}
	return host, repo, nil
}

// pullReview turns a pull request into what to review: the commits GitHub
// compares, fetched from origin.
func pullReview(ctx context.Context, gh *forge.Client, ref tui.PullRef, repoDir string) (*tui.Review, error) {
	host, repo, err := origin(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	if host != ref.Host || !strings.EqualFold(repo, ref.Repo) {
		return nil, fmt.Errorf("this repository's origin is %s/%s, not %s/%s: run trail in a clone of it", host, repo, ref.Host, ref.Repo)
	}
	p, _, err := gh.Pull(ctx, ref.Repo, ref.Number)
	if err != nil {
		return nil, fmt.Errorf("reading the pull request: %w", err)
	}
	return &tui.Review{
		Repo: repoDir, Fetch: "origin", Base: p.BaseSHA, Head: p.HeadSHA, Pull: &ref,
	}, nil
}
