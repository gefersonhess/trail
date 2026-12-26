package watch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// cloneTimeout bounds one clone or fetch; a first clone of a big repository
// is the slowest.
const cloneTimeout = 15 * time.Minute

// Clones keeps a bare clone of each watched repository, so reviews opened
// from the inbox never touch the reviewer's working copies.
type Clones struct {
	Root string
	// Remote is where a repository is cloned from; for a host it is
	// https://<host>/<owner>/<repo>.git.
	Remote func(host, repo string) string

	mu sync.Mutex
	// turns has a channel per clone that holds a value while it is updated,
	// so two people's polls never clone into one folder at once.
	turns map[string]chan struct{}
}

func (c *Clones) turn(dir string) chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turns == nil {
		c.turns = map[string]chan struct{}{}
	}
	if c.turns[dir] == nil {
		c.turns[dir] = make(chan struct{}, 1)
	}
	return c.turns[dir]
}

// ClonesDir is $XDG_DATA_HOME/trail/repos, or ~/.local/share/trail/repos.
func ClonesDir() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "trail", "repos"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "trail", "repos"), nil
}

// HTTPSRemote is a host's HTTPS address for a repository.
func HTTPSRemote(host, repo string) string {
	return "https://" + host + "/" + repo + ".git"
}

// Path is where a repository's clone lives.
func (c *Clones) Path(host, repo string) string {
	return filepath.Join(c.Root, host, filepath.FromSlash(repo)+".git")
}

func (c *Clones) has(host, repo string) bool {
	if c == nil {
		return false
	}
	_, err := os.Stat(filepath.Join(c.Path(host, repo), "HEAD"))
	return err == nil
}

// Update clones the repository if it isn't there yet, then fetches its
// branches and pull request heads. The token reaches git only through a
// credential helper scoped to the host, which reads it from the git
// process's environment: never a command line, a file or a log (ADR 0016).
func (c *Clones) Update(ctx context.Context, host, repo, token string) error {
	ctx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	dir := c.Path(host, repo)
	turn := c.turn(dir)
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done():
		return fmt.Errorf("waiting for another update of %s: %w", repo, ctx.Err())
	}
	remote := c.Remote(host, repo)
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return fmt.Errorf("creating the clones directory: %w", err)
		}
		if err := git(ctx, host, token, "", "clone", "--bare", "--quiet", remote, dir); err != nil {
			return fmt.Errorf("cloning %s: %w", repo, err)
		}
	}
	err := git(ctx, host, token, dir, "fetch", "--quiet", "--prune", "--no-tags", remote,
		"+refs/heads/*:refs/heads/*", "+refs/pull/*/head:refs/pull/*/head")
	if err != nil {
		return fmt.Errorf("fetching %s: %w", repo, err)
	}
	return nil
}

// credentialHelper answers git with the token in its environment. It is
// set for https://<host> only, so no other remote ever sees it.
//
//nolint:gosec // G101: a shell function that reads the token from git's environment; it holds no credential.
const credentialHelper = `!f() { test "$1" = get && echo username=x-access-token && echo "password=$TRAIL_WATCH_TOKEN"; }; f`

func git(ctx context.Context, host, token, dir string, args ...string) error {
	full := []string{"-c", "credential.helper=", "-c", "credential.https://" + host + ".helper=" + credentialHelper}
	if dir != "" {
		full = append(full, "-C", dir)
	}
	cmd := exec.CommandContext(ctx, "git", append(full, args...)...) //nolint:gosec // G204: git, with the config's own host and repository names.
	cmd.Env = append(os.Environ(), "TRAIL_WATCH_TOKEN="+token, "GIT_TERMINAL_PROMPT=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := stderr.String()
		if token != "" {
			msg = strings.ReplaceAll(msg, token, "<token>")
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(msg))
	}
	return nil
}
