// Command trail is trail's terminal app. It runs the server in the same
// process and talks to it in protocol v1 over an in-memory pipe (ADR 0019).
// The terminal is the app's screen, so logs go to a file.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/mermaid"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/tui"
	"github.com/gefersonhess/trail/internal/watch"
)

const (
	exitOK = iota
	exitFailed
	exitUsage
)

const usage = `usage: trail [base..head | #number | pull request URL]

  trail                 open the inbox
  trail main..feature   review feature against main, in this repository
  trail '#123'          review pull request 123 of this repository's origin
  trail https://github.example.com/owner/repo/pull/123
  trail watch ...       follow pull requests in the background: trail watch help
  trail sessions ...    run the app for several people at once, for Pi Roam
  trail --version       print the version

Settings live in $XDG_CONFIG_HOME/trail/config.toml, and your own themes in
themes/<name>.toml next to it. Environment: TRAIL_THEME overrides the config's
theme; TRAIL_LOG (debug, info, warn, error).`

var (
	errUsage = errors.New("usage")
	errHelp  = errors.New("help asked for")
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		if _, err := fmt.Fprintf(os.Stdout, "trail %s\n", buildVersion()); err != nil {
			return exitFailed
		}
		return exitOK
	}
	if len(args) > 0 && (args[0] == "watch" || args[0] == "sessions") {
		log, logFile, err := openLog(os.Getenv("TRAIL_LOG"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "trail: %v\n", err)
			return exitFailed
		}
		defer closeLog(logFile)
		if args[0] == "sessions" {
			return runSessions(args[1:], log)
		}
		return runWatch(args[1:], log)
	}
	arg, err := parseArgs(args)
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
	cfgPath, err := config.Path()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %s: %v\n", cfgPath, err)
		return exitUsage
	}
	themeFiles := os.DirFS(filepath.Join(filepath.Dir(cfgPath), "themes"))
	theme, err := chooseTheme(os.Getenv("TRAIL_THEME"), cfg.Theme, themeFiles)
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = logging.With(ctx, log)

	env, err := takeEnvTokens(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	forge := forges(cfg, env)
	review, err := target(ctx, arg, forge)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	if review != nil {
		review.RunBuild = runsBuild(ctx, cfg, review.Repo)
	}
	dbPath, err := store.Path()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Error("store.close", "error", err)
		}
	}()

	token, err := githubToken()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	version := buildVersion()
	clonesDir, err := watch.ClonesDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	clones := watch.Clones{Root: clonesDir}
	opts := tui.Options{Theme: theme, ThemeFiles: themeFiles, Version: version, Review: review, Store: db, Forge: forge, Config: cfg, ClonePath: clones.Path, ConfigPath: cfgPath,
		Agent: runAgent,
	}
	if err := runInTerminal(ctx, version, token, opts); err != nil {
		log.Error("app.failed", "error", err)
		fmt.Fprintf(os.Stderr, "trail: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// parseArgs returns the one argument, or "" for none.
func parseArgs(args []string) (string, error) {
	switch len(args) {
	case 0:
		return "", nil
	case 1:
	default:
		return "", fmt.Errorf("%w: one review at a time", errUsage)
	}
	if args[0] == "-h" || args[0] == "--help" {
		return "", errHelp
	}
	if pullURL.MatchString(args[0]) {
		return args[0], nil
	}
	if _, err := strconv.Atoi(strings.TrimPrefix(args[0], "#")); err == nil {
		return args[0], nil
	}
	base, head, ok := strings.Cut(args[0], "..")
	if !ok || base == "" || head == "" || strings.HasPrefix(head, ".") {
		return "", fmt.Errorf("%w: want base..head, such as main..feature, or a pull request", errUsage)
	}
	return args[0], nil
}

// target is what to review for the argument: nil for the inbox.
func target(ctx context.Context, arg string, forge func(string) *forge.Client) (*tui.Review, error) {
	if arg == "" {
		return nil, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("finding the current directory: %w", err)
	}
	if base, head, ok := strings.Cut(arg, ".."); ok && !pullURL.MatchString(arg) {
		return &tui.Review{Repo: dir, Base: base, Head: head}, nil
	}
	ref, err := pullRef(ctx, arg, dir)
	if err != nil {
		return nil, err
	}
	return pullReview(ctx, forge(ref.Host), ref, dir)
}

func chooseTheme(env, configured string, files fs.FS) (tui.Theme, error) {
	name := env
	if name == "" {
		name = configured
	}
	if name == "" {
		name = tui.DefaultTheme
	}
	theme, err := tui.ThemeNamed(name, files)
	if err != nil {
		return tui.Theme{}, fmt.Errorf("theme: %w", err)
	}
	return theme, nil
}

// runInTerminal runs the app in this process's terminal, with a server of its
// own.
func runInTerminal(ctx context.Context, version, token string, opts tui.Options) error {
	progOpts := []tea.ProgramOption{}
	if g := graphics(ctx, opts.Config); g != nil {
		opts.Graphics = g
		opts.Diagrams = mermaid.New(cacheDir(ctx))
		progOpts = append(progOpts, tea.WithOutput(g))
	}
	return serveAndRun(ctx, opts, func(ctx context.Context, in io.Reader, out io.Writer) error {
		return server.Serve(ctx, in, out, server.Config{Version: version, GitHubToken: token})
	}, func(app *tui.App, common ...tea.ProgramOption) *tea.Program {
		return tea.NewProgram(app, append(common, progOpts...)...)
	})
}

// serveAndRun connects the app to a session over two pipes and runs the app
// until the reviewer quits, then lets the session finish what it was doing.
func serveAndRun(ctx context.Context, opts tui.Options,
	serve func(ctx context.Context, in io.Reader, out io.Writer) error,
	program func(app *tui.App, common ...tea.ProgramOption) *tea.Program,
) error {
	toServer, fromApp := io.Pipe()
	toApp, fromServer := io.Pipe()

	var wg sync.WaitGroup
	var serveErr error
	guard.Go(ctx, &wg, func() {
		serveErr = serve(ctx, toServer, fromServer)
		// The app reads until the server's output ends.
		if err := fromServer.Close(); err != nil {
			logging.From(ctx).Warn("server.output", "error", err)
		}
	})

	app := tui.New(ctx, toApp, fromApp, opts)
	_, runErr := program(app, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithContext(ctx)).Run()
	if opts.Graphics != nil {
		if err := opts.Graphics.Clear(); err != nil {
			logging.From(ctx).Warn("graphics.clear", "error", err)
		}
	}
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

// graphicsWait is how long the terminal has to say whether it draws images:
// a local terminal answers in milliseconds, one over ssh in well under this.
const graphicsWait = 300 * time.Millisecond

// graphics is the terminal as the app's output when it draws images and
// review.images allows them, or nil.
func graphics(ctx context.Context, cfg config.Config) *tui.Graphics {
	if f := cfg.Review.Images; f != nil && !*f {
		return nil
	}
	ok, err := tui.SupportsGraphics(os.Stdin, os.Stdout, graphicsWait)
	if err != nil {
		logging.From(ctx).Warn("graphics.query", "error", err)
		return nil
	}
	logging.From(ctx).Info("graphics.query", "supported", ok)
	if !ok {
		return nil
	}
	return tui.NewGraphics(os.Stdout)
}

// cacheDir is where trail keeps what it can make again, or empty to keep it
// in memory.
func cacheDir(ctx context.Context) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		logging.From(ctx).Warn("cache.dir", "error", err)
		return ""
	}
	return filepath.Join(dir, "trail")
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
