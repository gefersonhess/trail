package forge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// tokenTimeout bounds asking gh or the keychain, which may wait on a locked
// keychain's prompt.
const tokenTimeout = 30 * time.Second

var errNoToken = errors.New("no token")

// GHToken asks the gh CLI for its token for host. The token is read when a
// request first needs it and kept in memory only.
func GHToken(host string) Token {
	return cached(func(ctx context.Context) (string, error) {
		return run(ctx, "gh", "auth", "token", "--hostname", host)
	})
}

// KeychainToken reads the token stored for host under the service "trail":
// with secret-tool on Linux, security on macOS.
func KeychainToken(host string) Token {
	return cached(func(ctx context.Context) (string, error) {
		if runtime.GOOS == "darwin" {
			return run(ctx, "security", "find-generic-password", "-s", "trail", "-a", host, "-w")
		}
		return run(ctx, "secret-tool", "lookup", "service", "trail", "host", host)
	})
}

func cached(get Token) Token {
	var mu sync.Mutex
	var token string
	return func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if token != "" {
			return token, nil
		}
		t, err := get(ctx)
		if err != nil {
			return "", err
		}
		token = t
		return token, nil
	}
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	//nolint:gosec // G204: name is gh, security or secret-tool, named by this file's callers; no shell runs, and the host is one argument.
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// stderr, never stdout: stdout is where a token would be.
		return "", fmt.Errorf("asking %s for a token: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	token := strings.TrimSpace(stdout.String())
	if token == "" {
		return "", fmt.Errorf("asking %s for a token: %w", name, errNoToken)
	}
	return token, nil
}
