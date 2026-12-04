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

	"github.com/gefersonhess/trail-server/internal/logging"
	"github.com/gefersonhess/trail-server/internal/server"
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

	version := buildVersion()
	log.Info("server.started", "version", version)
	err = server.Serve(ctx, os.Stdin, os.Stdout, server.Config{Version: version})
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

func newLogger(level string) (*slog.Logger, error) {
	var min slog.Level
	if level != "" {
		if err := min.UnmarshalText([]byte(level)); err != nil {
			return nil, fmt.Errorf("TRAIL_LOG must be debug, info, warn or error: %w", err)
		}
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: min})), nil
}

func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
}
