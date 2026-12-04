// Command trail-server serves trail's protocol over stdio. stdout carries
// protocol messages only; logs go to stderr.
package main

import (
	"log/slog"
	"os"
	"runtime/debug"

	"github.com/gefersonhess/trail-server/internal/server"
)

func main() {
	os.Exit(run())
}

func run() int {
	var level slog.Level
	wanted := os.Getenv("TRAIL_LOG")
	invalid := wanted != "" && level.UnmarshalText([]byte(wanted)) != nil
	if invalid {
		level = slog.LevelInfo
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if invalid {
		log.Warn("log.level_invalid", "TRAIL_LOG", wanted)
	}

	version := buildVersion()
	log.Info("server.started", "version", version)
	if err := server.Serve(os.Stdin, os.Stdout, server.Config{Logger: log, Version: version}); err != nil {
		log.Error("server.failed", "error", err)
		return 1
	}
	log.Info("server.stopped")
	return 0
}

func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
}
