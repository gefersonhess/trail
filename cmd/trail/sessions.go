package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/reviewing"
	"github.com/gefersonhess/trail/internal/server"
	"github.com/gefersonhess/trail/internal/store"
	"github.com/gefersonhess/trail/internal/team"
)

const sessionsUsage = `usage: trail sessions [-hosts github.com,...] [-max-language-servers 4] [-own]

Runs reviews for several people at once over stdin and stdout, one JSON object
per line (ADR 0041). The Pi Roam plugin starts it. With -own, whoever runs it
has the settings, inbox and sign-in of their own trail.`

// screenQueue is how many lines a screen may be behind before the next are
// dropped: it is stuck then, and must not hold up everyone else's.
const screenQueue = 1024

type hostToken struct {
	Host  string `json:"host"`
	Token string `json:"token"`
}

type toScreen struct {
	Screen string `json:"screen"`
	// Follow tells what needs the person until it ends.
	Follow *follow `json:"follow"`
	// Review opens a review for a page (ADR 0044), and Call asks it something.
	Review *reviewStart `json:"review"`
	// Discussion opens a GitHub discussion, named in its Pull, for a page.
	Discussion *reviewStart `json:"discussion"`
	// List keeps a page's list of pull requests, which Call asks too.
	List *follow     `json:"list"`
	Call *reviewCall `json:"call"`
	// Ask is from the session's agent; an answer goes back.
	Ask *reviewing.AgentAsk `json:"ask"`
	End bool                `json:"end"`
	// Discussed answers a Discuss line.
	Discussed *discussed `json:"discussed"`
}

func (m toScreen) starts() bool {
	return m.Follow != nil || m.Review != nil || m.Discussion != nil || m.List != nil
}

type fromScreen struct {
	Screen string `json:"screen"`
	// Discuss goes to the session's agent.
	Discuss *discuss               `json:"discuss,omitempty"`
	Answer  *reviewing.AgentAnswer `json:"answer,omitempty"`
	// Parts are those of a review that changed, by name, and Result answers a
	// Call.
	Parts  map[string]json.RawMessage `json:"parts,omitempty"`
	Result *reviewResult              `json:"result,omitempty"`
	// Waiting is what needs the person, on a Follow line's screen.
	Waiting *waiting `json:"waiting,omitempty"`
	End     bool     `json:"end,omitempty"`
	Error   string   `json:"error,omitempty"`
}

func runSessions(args []string, log *slog.Logger) int {
	// Bubble Tea prints a panic it recovers to os.Stdout, which here carries
	// only JSON.
	out := os.Stdout
	os.Stdout = os.Stderr
	flags := flag.NewFlagSet("sessions", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprintln(os.Stderr, sessionsUsage) }
	hosts := flags.String("hosts", "github.com", "")
	own := flags.Bool("own", false, "")
	servers := flags.Int("max-language-servers", 0, "")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		if err == nil {
			flags.Usage()
		}
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = logging.With(ctx, log)
	// One person's token must not come from the environment of whoever
	// started the server.
	if _, err := githubToken(); err != nil {
		fmt.Fprintf(os.Stderr, "trail sessions: %v\n", err)
		return exitFailed
	}
	state, err := stateDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "trail sessions: %v\n", err)
		return exitFailed
	}
	version := buildVersion()
	var terminal *team.Own
	if *own {
		if terminal, err = terminalFiles(); err != nil {
			fmt.Fprintf(os.Stderr, "trail sessions: %v\n", err)
			return exitFailed
		}
	}
	people := team.New(ctx, team.Config{
		Dir: filepath.Join(state, "team"), Hosts: strings.Split(*hosts, ","), Own: terminal,
		Server: server.Config{Version: version, MaxLanguageServers: *servers},
	})
	defer people.Close(ctx)
	err = (&hub{people: people, version: version}).run(ctx, os.Stdin, out)
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Error("sessions.failed", "error", err)
		fmt.Fprintf(os.Stderr, "trail sessions: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// hub runs every screen: a review, a discussion, a list of pull requests, or
// what needs somebody.
type hub struct {
	people  *team.Team
	version string
	outbox  chan fromScreen
	written chan struct{}
	running sync.WaitGroup
}

// run reads lines until in ends or ctx is cancelled, then ends every screen.
func (h *hub) run(ctx context.Context, in io.Reader, out io.Writer) error {
	h.outbox, h.written = make(chan fromScreen), make(chan struct{})
	var writer sync.WaitGroup
	var writeErr error
	guard.Go(ctx, &writer, func() {
		defer close(h.written)
		writeErr = writeScreens(out, h.outbox)
	})

	lines := make(chan []byte)
	var reader sync.WaitGroup
	var readErr error
	reading, stopReading := context.WithCancel(ctx)
	guard.Go(ctx, &reader, func() {
		defer close(lines)
		readErr = readScreens(reading, in, lines)
	})

	err := h.loop(ctx, lines)
	stopReading()
	if err == nil {
		reader.Wait()
		err = readErr
	}
	h.running.Wait()
	close(h.outbox)
	writer.Wait()
	return errors.Join(err, writeErr)
}

func (h *hub) loop(ctx context.Context, lines <-chan []byte) error {
	// A screen told to end stays here without a queue until it has.
	screens := map[string]chan toScreen{}
	ended := make(chan string)
	defer func() {
		for _, queue := range screens {
			if queue != nil {
				close(queue)
			}
		}
		// Every screen still says that it ended.
		for range screens {
			<-ended
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("running sessions: %w", ctx.Err())
		case <-h.written:
			return nil
		case id := <-ended:
			delete(screens, id)
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			var msg toScreen
			if err := json.Unmarshal(line, &msg); err != nil || msg.Screen == "" {
				// The line may hold a token, so not even the error is logged.
				logging.From(ctx).Warn("sessions.line_unreadable")
				continue
			}
			queue, open := screens[msg.Screen]
			switch {
			case !open && !msg.starts():
				h.send(fromScreen{Screen: msg.Screen, End: true, Error: "this screen isn't open"})
			case !open:
				queue = make(chan toScreen, screenQueue)
				screens[msg.Screen] = queue
				guard.Go(ctx, &h.running, func() {
					defer func() { ended <- msg.Screen }()
					h.screen(ctx, msg, queue)
				})
			case msg.End:
				if queue != nil {
					close(queue)
					screens[msg.Screen] = nil
				}
			case msg.starts():
				logging.From(ctx).Warn("sessions.started_twice", "screen", msg.Screen)
			default:
				select {
				case queue <- msg:
				default:
					logging.From(ctx).Error("sessions.screen_stuck", "screen", msg.Screen)
				}
			}
		}
	}
}

// screen opens what its first line says, until that ends or the queue is
// closed.
func (h *hub) screen(ctx context.Context, first toScreen, queue <-chan toScreen) {
	id, person, run := first.Screen, "", func(context.Context) error { return nil }
	if begin := first.Follow; begin != nil {
		person, run = begin.Person, func(ctx context.Context) error { return h.follow(ctx, id, *begin, queue) }
	} else if begin := first.Review; begin != nil {
		person, run = begin.Person, func(ctx context.Context) error { return h.review(ctx, id, *begin, queue) }
	} else if begin := first.Discussion; begin != nil {
		person, run = begin.Person, func(ctx context.Context) error { return h.discussion(ctx, id, *begin, queue) }
	} else if begin := first.List; begin != nil {
		person, run = begin.Person, func(ctx context.Context) error { return h.list(ctx, id, *begin, queue) }
	}
	log := logging.From(ctx).With("screen", id, "person", person)
	ctx = logging.With(ctx, log)
	log.Info("screen.started")
	_, err := guard.Call(func() (struct{}, error) { return struct{}{}, run(ctx) })
	last := fromScreen{Screen: id, End: true}
	if err != nil {
		log.Error("screen.failed", "error", err)
		last.Error = err.Error()
	}
	h.send(last)
	log.Info("screen.ended")
}

// terminalFiles are what trail uses in the terminal of whoever runs this.
func terminalFiles() (*team.Own, error) {
	cfgPath, err := config.Path()
	if err != nil {
		return nil, fmt.Errorf("finding your settings: %w", err)
	}
	dbPath, err := store.Path()
	if err != nil {
		return nil, fmt.Errorf("finding your inbox: %w", err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cfgPath, err)
	}
	env, err := takeEnvTokens(cfg)
	if err != nil {
		return nil, err
	}
	return &team.Own{
		ConfigPath: cfgPath, StorePath: dbPath,
		// The settings may have changed since, such as a host's sign-in.
		Token: func(host string) forge.Token {
			return func(ctx context.Context) (string, error) {
				cfg, err := config.Load(cfgPath)
				if err != nil {
					return "", fmt.Errorf("%s: %w", cfgPath, err)
				}
				return tokenFor(cfg, host, env)(ctx)
			}
		},
		Lock: func() (func(), error) { return lock(dbPath + ".watch.lock") },
	}, nil
}

// join gives a person their part of trail, or whoever runs this theirs.
func (h *hub) join(ctx context.Context, name string, own bool, tokens []hostToken) (*team.Person, error) {
	if own {
		return h.people.JoinOwn(ctx)
	}
	return h.people.Join(ctx, name, byHost(tokens))
}

func byHost(tokens []hostToken) map[string]string {
	out := map[string]string{}
	for _, t := range tokens {
		out[t.Host] = t.Token
	}
	return out
}

func (h *hub) send(msg fromScreen) {
	select {
	case h.outbox <- msg:
	case <-h.written:
	}
}

func readScreens(ctx context.Context, in io.Reader, lines chan<- []byte) error {
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			select {
			case lines <- line:
			case <-ctx.Done():
				return nil
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading stdin: %w", err)
		}
	}
}

func writeScreens(out io.Writer, msgs <-chan fromScreen) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	for msg := range msgs {
		if err := enc.Encode(msg); err != nil {
			return fmt.Errorf("writing stdout: %w", err)
		}
	}
	return nil
}
