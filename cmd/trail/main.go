// Command trail is trail's terminal app. It runs the server in the same
// process and talks to it in protocol v1 over an in-memory pipe (ADR 0019).
// The terminal is the app's screen, so logs go to a file.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/tui"
)

const (
	exitOK = iota
	exitFailed
	exitUsage
)

const usage = `usage: trail [base..head]

  trail                 open the inbox
  trail main..feature   review feature against main, in this repository

Environment: TRAIL_THEME (solarized-dark, solarized-light, night, terminal),
TRAIL_LOG (debug, info, warn, error).`

var (
	errUsage = errors.New("usage")
	errHelp  = errors.New("help asked for")
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	review, err := parseArgs(args)
	if errors.Is(err, errHelp) {
		if _, err := fmt.Fprintln(os.Stdout, usage); err != nil {
			return exitFailed
		}
		return exitOK
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n\n%s\n", err, usage)
		return exitUsage
	}
	theme, err := chooseTheme(os.Getenv("TRAIL_THEME"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitUsage
	}
	log, logFile, err := openLog(os.Getenv("TRAIL_LOG"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	defer closeLog(logFile)

	if review != nil {
		repo, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "trail: finding the current directory: %v\n", err)
			return exitFailed
		}
		review.Repo = repo
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = logging.With(ctx, log)

	token, err := githubToken()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	version := buildVersion()
	if err := serveAndRun(ctx, version, token, tui.Options{Theme: theme, Version: version, Review: review}); err != nil {
		log.Error("app.failed", "error", err)
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	return exitOK
}

func parseArgs(args []string) (*tui.Review, error) {
	switch len(args) {
	case 0:
		return nil, nil
	case 1:
	default:
		return nil, fmt.Errorf("%w: one review at a time", errUsage)
	}
	if args[0] == "-h" || args[0] == "--help" {
		return nil, errHelp
	}
	base, head, ok := strings.Cut(args[0], "..")
	if !ok || base == "" || head == "" || strings.HasPrefix(head, ".") {
		return nil, fmt.Errorf("%w: want base..head, such as main..feature", errUsage)
	}
	return &tui.Review{Base: base, Head: head}, nil
}

func chooseTheme(name string) (tui.Theme, error) {
	if name == "" {
		name = tui.DefaultTheme
	}
	theme, err := tui.ThemeNamed(name)
	if err != nil {
		return tui.Theme{}, fmt.Errorf("TRAIL_THEME: %w", err)
	}
	return theme, nil
}

// serveAndRun connects the app to a server over two pipes and runs the app
// until the reviewer quits, then lets the server finish what it was doing.
func serveAndRun(ctx context.Context, version, token string, opts tui.Options) error {
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()

	var wg sync.WaitGroup
	var serveErr error
	guard.Go(ctx, &wg, func() {
		serveErr = server.Serve(ctx, toServer, fromServer, server.Config{Version: version, GitHubToken: token})
		// The app reads until the server's output ends.
		if err := fromServer.Close(); err != nil {
			logging.From(ctx).Warn("server.output", "error", err)
		}
	})

	app := tui.New(ctx, toApp, fromApp, opts)
	_, runErr := tea.NewProgram(app, tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	closeErr := app.Close()
	wg.Wait()

	switch {
	case runErr != nil && !errors.Is(runErr, tea.ErrProgramKilled):
		return fmt.Errorf("running the app: %w", runErr)
	case closeErr != nil:
		return closeErr
	case serveErr != nil && !errors.Is(serveErr, context.Canceled):
		return fmt.Errorf("serving: %w", serveErr)
	}
	return nil
}

// githubToken reads TRAIL_GITHUB_TOKEN and removes it from the environment,
// so the programs the server starts don't inherit it (ADR 0013).
func githubToken() (string, error) {
	token := os.Getenv("TRAIL_GITHUB_TOKEN")
	if err := os.Unsetenv("TRAIL_GITHUB_TOKEN"); err != nil {
		return "", fmt.Errorf("clearing TRAIL_GITHUB_TOKEN: %w", err)
	}
	return token, nil
}

// openLog opens trail.log under $XDG_STATE_HOME/trail, or
// ~/.local/state/trail.
func openLog(level string) (*slog.Logger, *os.File, error) {
	var min slog.Level
	if level != "" {
		if err := min.UnmarshalText([]byte(level)); err != nil {
			return nil, nil, fmt.Errorf("TRAIL_LOG must be debug, info, warn or error: %w", err)
		}
	}
	dir, err := stateDir()
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("creating the log directory: %w", err)
	}
	//nolint:gosec // G304: the path is the reviewer's own state directory, from their environment or home.
	f, err := os.OpenFile(filepath.Join(dir, "trail.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the log: %w", err)
	}
	return slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: min})), f, nil
}

func stateDir() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "trail"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "trail"), nil
}

func closeLog(f *os.File) {
	if err := f.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "trail: closing the log: %v\n", err)
	}
}

func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
}
