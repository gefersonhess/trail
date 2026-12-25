// Command trail-server serves trail's protocol over stdio. stdout carries
// protocol messages only; logs go to stderr.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/server"
)

const (
	exitOK = iota
	exitFailed
	exitUsage
)

func main() {
	os.Exit(run())
}

func run() int {
	log, err := newLogger(os.Getenv("TRAIL_LOG"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail-server: %v\n", err)
		return exitUsage
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = logging.With(ctx, log)

	token, err := githubToken()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail-server: %v\n", err)
		return exitFailed
	}
	version := buildVersion()
	log.Info("server.started", "version", version, "github_token", token != "")
	err = server.Serve(ctx, os.Stdin, os.Stdout, server.Config{Version: version, GitHubToken: token})
	switch {
	case errors.Is(err, context.Canceled):
		log.Info("server.stopped", "reason", "signal")
	case err != nil:
		log.Error("server.failed", "error", err)
		return exitFailed
	default:
		log.Info("server.stopped", "reason", "input closed")
	}
	return exitOK
}

// githubToken reads TRAIL_GITHUB_TOKEN and removes it from the environment,
// so the language servers, git and difftastic the server starts don't
// inherit it. Git gets it only for a fetch (ADR 0013).
func githubToken() (string, error) {
	token := os.Getenv("TRAIL_GITHUB_TOKEN")
	if err := os.Unsetenv("TRAIL_GITHUB_TOKEN"); err != nil {
		return "", fmt.Errorf("clearing TRAIL_GITHUB_TOKEN: %w", err)
	}
	return token, nil
}

func newLogger(level string) (*slog.Logger, error) {
	var min slog.Level
	if level != "" {
		if err := min.UnmarshalText([]byte(level)); err != nil {
			return nil, fmt.Errorf("TRAIL_LOG must be debug, info, warn or error: %w", err)
		}
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: min})), nil
}

// version is set by a release build: -ldflags "-X main.version=v1.2.3".
var version string

func buildVersion() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
}
