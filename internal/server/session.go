// Package server runs client sessions: JSON-RPC messages in, answers out.
//
// Lines are handled in order on one goroutine, so initialize is answered
// before the next line is looked at. Every other request runs in its own
// goroutine. A single writer goroutine owns the output, so answers never
// interleave.
package server

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
)

const serverName = "trail-server"

type Config struct {
	Version string
	// GitHubToken authenticates fetches from github.com over HTTPS, for
	// review/open's fetch. Empty leaves git's own credentials in charge.
	GitHubToken string
	// MaxReviews is how many reviews the session may hold open; 0 means
	// the protocol's default of 100.
	MaxReviews int
	// MaxLanguageServers is how many language servers may run at once;
	// past it, the least recently used idle one stops. 0 means 4.
	MaxLanguageServers int
	// Recheck is how long after GitHub showed a pull request to a person
	// their open review of it is checked again; 0 means 15 minutes.
	Recheck time.Duration
}

// Client is who a session is for.
type Client struct {
	// GitHubToken is as in Config.
	GitHubToken string
	// Pulls makes the session one person's on a server they share: it opens
	// pull requests through Pulls, no folder but Folder, and runs no build.
	Pulls  Pulls
	Folder string
}

// Server is what every session of a process shares: the language servers and
// the walks they finished, so people reviewing one repository don't each start
// their own.
type Server struct {
	version    string
	maxReviews int
	recheck    time.Duration
	languages  []language
	walkCache  *walkCache
	servers    *pool
	reaper     sync.WaitGroup
	stop       context.CancelFunc
}

// New starts a server with no sessions. Close it once they have all ended.
func New(ctx context.Context, cfg Config) *Server {
	ctx, stop := context.WithCancel(ctx)
	s := &Server{
		version:    cfg.Version,
		maxReviews: cfg.MaxReviews,
		recheck:    cmp.Or(cfg.Recheck, defaultRecheck),
		languages:  builtinLanguages(),
		walkCache:  newWalkCache(),
		servers:    newPool(cfg.MaxLanguageServers),
		stop:       stop,
	}
	s.servers.reap(ctx, &s.reaper)
	return s
}

// Close stops the language servers.
func (s *Server) Close(ctx context.Context) {
	s.stop()
	s.reaper.Wait()
	s.servers.closeAll(ctx)
}

// Serve runs a server with one session until in ends or ctx is cancelled.
func Serve(ctx context.Context, in io.Reader, out io.Writer, cfg Config) error {
	s := New(ctx, cfg)
	defer s.Close(ctx)
	return s.Session(ctx, in, out, Client{GitHubToken: cfg.GitHubToken})
}

// Session runs one session until in ends or ctx is cancelled. Either way it
// cancels the requests still running, writes their answers and returns; after
// a cancellation the error wraps ctx.Err().
//
// Reading in can't be interrupted, so after a cancellation the goroutine
// reading it ends only at the next line or at EOF. Session doesn't wait for it.
func (s *Server) Session(ctx context.Context, in io.Reader, out io.Writer, client Client) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	ss := &session{
		server:     s,
		reviews:    newReviews(s.maxReviews),
		client:     client,
		phase:      phaseStarting,
		outbox:     make(chan []byte),
		writerDone: make(chan struct{}),
	}

	var writer sync.WaitGroup
	var writeErr error
	guard.Go(ctx, &writer, func() {
		defer close(ss.writerDone)
		writeErr = writeLines(out, ss.outbox)
	})

	var reader sync.WaitGroup
	lines := make(chan []byte)
	var readErr error
	guard.Go(ctx, &reader, func() {
		defer close(lines)
		readErr = readLines(ctx, in, lines)
	})

	err := ss.loop(ctx, lines)
	if err == nil {
		reader.Wait()
		err = readErr
	}

	cancel()
	ss.requests.Wait()
	ss.walks.Wait()
	close(ss.outbox)
	writer.Wait()
	return errors.Join(err, writeErr)
}

type phase int

const (
	phaseUnset phase = iota
	phaseStarting
	phaseInitialized
)

type session struct {
	server     *Server
	reviews    *reviews
	client     Client
	phase      phase
	outbox     chan []byte
	writerDone chan struct{}
	requests   sync.WaitGroup
	walks      sync.WaitGroup
}

func (s *session) loop(ctx context.Context, lines <-chan []byte) error {
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("serving session: %w", ctx.Err())
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			s.handle(ctx, line)
		}
	}
}

func (s *session) handle(ctx context.Context, line []byte) {
	log := logging.From(ctx)
	req, err := decode(line)
	if err != nil {
		log.Warn("message.invalid", "error", err)
		s.send(ctx, protocol.Failure(req.id, answerFor(ctx, err)))
		return
	}
	if req.notification {
		log.Debug("notification.ignored", "method", req.method)
		return
	}
	ctx = logging.With(ctx, log.With("request", req.id.String(), "method", req.method))

	switch s.phase {
	case phaseUnset:
		s.send(ctx, protocol.Failure(req.id, protocol.NewError(protocol.InternalError, "session not started")))
	case phaseStarting:
		s.start(ctx, req)
	case phaseInitialized:
		if req.method == protocol.MethodInitialize {
			s.send(ctx, protocol.Failure(req.id, protocol.NewError(protocol.InvalidRequest, "already initialized")))
			return
		}
		guard.Go(ctx, &s.requests, func() {
			response, then := call(ctx, req, s.route(req.method))
			s.send(ctx, response)
			if then != nil {
				then()
			}
		})
	}
}

func (s *session) start(ctx context.Context, req request) {
	if req.method != protocol.MethodInitialize {
		s.send(ctx, protocol.Failure(req.id, protocol.NewError(protocol.NotInitialized, req.method+" sent before initialize")))
		return
	}
	result, err := s.initialize(ctx, req.params)
	if err != nil {
		s.send(ctx, protocol.Failure(req.id, answerFor(ctx, err)))
		return
	}
	s.phase = phaseInitialized
	s.send(ctx, reply(ctx, req.id, result))
}

func (s *session) initialize(ctx context.Context, raw json.RawMessage) (protocol.InitializeResult, error) {
	params, err := protocol.ParseInitializeParams(raw)
	if err != nil {
		return protocol.InitializeResult{}, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	if params.ProtocolVersion.Major != protocol.Current.Major {
		return protocol.InitializeResult{}, protocol.NewError(protocol.VersionMismatch,
			"client speaks protocol "+params.ProtocolVersion.String()+", server speaks "+protocol.Current.String())
	}
	logging.From(ctx).Info("session.initialized", "client", params.Client.Name, "client_version", params.Client.Version)
	return protocol.InitializeResult{
		ProtocolVersion: protocol.Current,
		Server:          protocol.Peer{Name: serverName, Version: s.server.version},
		Languages:       s.describeLanguages(),
	}, nil
}

// send hands response to the writer. It doesn't watch ctx: a cancelled
// request still gets its answer. It stops waiting only if the writer is gone.
// send hands a message to the writer: an answer or a notification.
func (s *session) send(ctx context.Context, msg json.Marshaler) {
	line, err := json.Marshal(msg)
	if err != nil {
		logging.From(ctx).Error("response.unencodable", "error", err)
		return
	}
	select {
	case s.outbox <- line:
	case <-s.writerDone:
		logging.From(ctx).Warn("response.dropped", "reason", "output closed")
	}
}

func readLines(ctx context.Context, in io.Reader, lines chan<- []byte) error {
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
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
			return fmt.Errorf("reading input: %w", err)
		}
	}
}

func writeLines(out io.Writer, lines <-chan []byte) error {
	w := bufio.NewWriter(out)
	for line := range lines {
		if _, err := w.Write(line); err != nil {
			return fmt.Errorf("writing answer: %w", err)
		}
		if err := w.WriteByte('\n'); err != nil {
			return fmt.Errorf("writing answer: %w", err)
		}
		if err := w.Flush(); err != nil {
			return fmt.Errorf("writing answer: %w", err)
		}
	}
	return nil
}

// describeLanguages reports each language and whether its server is
// installed. Until the language-server client lands, ready means the command
// is on PATH, not that it has started.
func (s *session) describeLanguages() []protocol.Language {
	described := make([]protocol.Language, 0, len(s.server.languages))
	for _, lang := range s.server.languages {
		state := protocol.LanguageServerState{State: protocol.ServerReady}
		spec := lang.Server()
		if spec.Command == "" && spec.RunBuild != nil {
			spec = *spec.RunBuild
		}
		if _, err := exec.LookPath(spec.Command); err != nil {
			state = protocol.LanguageServerState{State: protocol.ServerMissing}
		}
		described = append(described, protocol.Language{ID: lang.ID(), LanguageServer: state})
	}
	return described
}
