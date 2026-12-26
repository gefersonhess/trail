package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/watch"
)

const watchUsage = `usage: trail watch <run | poll | status | install>

  run       poll every host in the config until stopped
  poll      poll every host once, then print the status
  status    when each host was last polled, and the inbox's counts
  install   install trail watch as a user service (systemd or launchd)`

var errLocked = errors.New("another trail watch is running")

func runWatch(args []string, log *slog.Logger) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, watchUsage)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = logging.With(ctx, log)
	var err error
	switch args[0] {
	case "run":
		err = watchRun(ctx, false)
	case "poll":
		if err = watchRun(ctx, true); err == nil {
			err = watchStatus(ctx, os.Stdout)
		}
	case "status":
		err = watchStatus(ctx, os.Stdout)
	case "install":
		err = watchInstall(os.Stdout)
	default:
		fmt.Fprintln(os.Stderr, watchUsage)
		return exitUsage
	}
	if errors.Is(err, context.Canceled) {
		return exitOK
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail watch: %v\n", err)
		return exitFailed
	}
	return exitOK
}

func watchRun(ctx context.Context, once bool) error {
	cfgPath, err := config.Path()
	if err != nil {
		return err
	}
	dbPath, err := store.Path()
	if err != nil {
		return err
	}
	unlock, err := lock(dbPath + ".watch.lock")
	if err != nil {
		return err
	}
	defer unlock()
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	clonesDir, err := watch.ClonesDir()
	if err != nil {
		return err
	}
	load := func() (config.Config, error) { return config.Load(cfgPath) }
	cfg, err := load()
	if err != nil {
		return fmt.Errorf("%s: %w", cfgPath, err)
	}
	env, err := takeEnvTokens(cfg)
	if err != nil {
		return err
	}
	gh := forges(cfg, env)
	w := &watch.Watcher{
		Config:     load,
		Store:      db,
		Forge:      gh,
		Token:      func(host string) forge.Token { return tokenFor(cfg, host, env) },
		Clones:     &watch.Clones{Root: clonesDir, Remote: watch.HTTPSRemote},
		SameChange: server.SameChange,
		Notify:     watch.Desktop,
	}
	if !once {
		logging.From(ctx).Info("watch.started", "hosts", len(cfg.Hosts))
		return w.Run(ctx)
	}
	var errs []error
	for _, h := range cfg.Hosts {
		if _, err := w.Poll(ctx, cfg.Inbox, h); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", h.Name, err))
		}
	}
	return errors.Join(errs...)
}

// lock holds a lock file for as long as the process runs, so two pollers
// never fight over the store.
func lock(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating the state directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: the reviewer's own state directory.
	if err != nil {
		return nil, fmt.Errorf("opening the lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errLocked
	}
	return func() { _ = f.Close() }, nil
}

func watchStatus(ctx context.Context, out io.Writer) error {
	dbPath, err := store.Path()
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	polls, err := db.Polls(ctx)
	if err != nil {
		return err
	}
	pulls, err := db.Pulls(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "host\tlast poll\tcalls left\terror")
	for _, p := range polls {
		left := "?"
		if p.Remaining >= 0 {
			left = fmt.Sprint(p.Remaining)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s ago\t%s\t%s\n", p.Host, time.Since(p.At).Round(time.Second), left, p.Error)
	}
	if len(polls) == 0 {
		_, _ = fmt.Fprintln(tw, "no host polled yet")
	}
	counts := map[store.Section]int{}
	for _, p := range pulls {
		if p.Done {
			counts[store.SectionDone]++
			continue
		}
		counts[p.Section]++
	}
	_, _ = fmt.Fprintln(tw)
	for _, s := range store.Sections {
		_, _ = fmt.Fprintf(tw, "%s\t%d\n", s, counts[s])
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("writing the status: %w", err)
	}
	return nil
}

func watchInstall(out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("finding this program: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("finding the home directory: %w", err)
	}
	shell := os.Getenv("SHELL")
	if !filepath.IsAbs(shell) {
		shell = "/bin/sh"
	}
	var path, text, next string
	if runtime.GOOS == "darwin" {
		path = filepath.Join(home, "Library", "LaunchAgents", "dev.trail.watch.plist")
		var args strings.Builder
		for _, arg := range serviceArgs(shell, exe) {
			args.WriteString("<string>")
			if err := xml.EscapeText(&args, []byte(arg)); err != nil {
				return fmt.Errorf("writing the service: %w", err)
			}
			args.WriteString("</string>")
		}
		text = fmt.Sprintf(launchdPlist, args.String())
		next = "launchctl load -w " + path
	} else {
		path = filepath.Join(home, ".config", "systemd", "user", "trail-watch.service")
		args := serviceArgs(shell, exe)
		for i, arg := range args {
			args[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `$$`, `%`, `%%`).Replace(arg) + `"`
		}
		text = fmt.Sprintf(systemdUnit, strings.Join(args, " "))
		next = "systemctl --user daemon-reload && systemctl --user enable --now trail-watch"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if _, err := fmt.Fprintf(out, "wrote %s\nstart it with:\n  %s\n", path, next); err != nil {
		return fmt.Errorf("writing: %w", err)
	}
	return nil
}

// serviceArgs start trail watch run through the user's login shell. A
// service manager passes almost no environment, so a token_env variable that
// the shell's startup files export, such as from $(gh auth token), would
// otherwise never reach trail. -i reads the files an interactive shell does,
// such as ~/.zshrc. trail's path is $0, never parsed by the shell.
func serviceArgs(shell, exe string) []string {
	return []string{shell, "-l", "-i", "-c", `exec "$0" watch run`, exe}
}

const systemdUnit = `[Unit]
Description=trail watch: follows your pull requests
After=network-online.target

[Service]
ExecStart=%s
Restart=on-failure
RestartSec=30

[Install]
WantedBy=default.target
`

const launchdPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>dev.trail.watch</string>
	<key>ProgramArguments</key><array>%s</array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
</dict>
</plist>
`

// tokenFor is the host's token source, as the config says.
func tokenFor(c config.Config, host string, env *envTokens) forge.Token {
	h, ok := c.Host(host)
	if !ok {
		return forge.GHToken(host)
	}
	switch h.SignInWith() {
	case config.SignInKeychain:
		return forge.KeychainToken(host)
	case config.SignInEnv:
		return env.token(h.TokenEnv)
	case config.SignInGH:
	}
	return forge.GHToken(host)
}
