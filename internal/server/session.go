// Package server runs client sessions: JSON-RPC messages in, answers out.
//
// Lines are read in order. initialize is answered before the next line is
// read, so nothing can overtake it; every other request runs in its own
// goroutine. A single writer goroutine owns the output, so answers never
// interleave.
package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"

	"github.com/gefersonhess/trail-server/internal/protocol"
)

// outboxSize bounds the answers waiting for the client to read them. When a
// client stops reading, requests wait here instead of piling up in memory.
const outboxSize = 64

const serverName = "trail-server"

// Config is what a session needs from the process that runs it.
type Config struct {
	Logger  *slog.Logger
	Version string
}

// Serve runs one session until in ends, then waits for running requests and
// writes their answers before returning.
func Serve(in io.Reader, out io.Writer, cfg Config) error {
	s := &session{
		log:     cfg.Logger,
		version: cfg.Version,
		outbox:  make(chan []byte, outboxSize),
	}

	var writer sync.WaitGroup
	var writeErr error
	spawn(&writer, s.log, func() { writeErr = writeLines(out, s.outbox) })

	readErr := s.readAll(in)

	s.requests.Wait()
	close(s.outbox)
	writer.Wait()
	return errors.Join(readErr, writeErr)
}

type phase int

const (
	starting phase = iota
	initialized
)

type session struct {
	log      *slog.Logger
	version  string
	phase    phase
	outbox   chan []byte
	requests sync.WaitGroup
}

func (s *session) readAll(in io.Reader) error {
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			s.handle(line)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (s *session) handle(line []byte) {
	req, invalid := decode(line)
	if invalid != nil {
		s.log.Warn("message.invalid", "error", invalid.Message)
		s.send(protocol.Failure(req.id, *invalid))
		return
	}
	if req.notification {
		s.log.Debug("notification.ignored", "method", req.method)
		return
	}

	switch s.phase {
	case starting:
		if req.method != protocol.MethodInitialize {
			s.send(protocol.Failure(req.id, protocol.NewError(protocol.NotInitialized, req.method+" sent before initialize")))
			return
		}
		result, rejected := s.initialize(req.params)
		if rejected != nil {
			s.send(protocol.Failure(req.id, *rejected))
			return
		}
		s.phase = initialized
		s.send(reply(req.id, result))
	case initialized:
		if req.method == protocol.MethodInitialize {
			s.send(protocol.Failure(req.id, protocol.NewError(protocol.InvalidRequest, "already initialized")))
			return
		}
		spawn(&s.requests, s.log, func() { s.send(s.call(req, route(req.method))) })
	}
}

func (s *session) initialize(raw json.RawMessage) (protocol.InitializeResult, *protocol.ErrorObject) {
	params, err := protocol.ParseInitializeParams(raw)
	if err != nil {
		return protocol.InitializeResult{}, failure(protocol.InvalidParams, err.Error())
	}
	if params.ProtocolVersion.Major != protocol.Current.Major {
		return protocol.InitializeResult{}, failure(protocol.VersionMismatch,
			"client speaks protocol "+params.ProtocolVersion.String()+", server speaks "+protocol.Current.String())
	}
	s.log.Info("session.initialized", "client", params.Client.Name, "client_version", params.Client.Version)
	return protocol.InitializeResult{
		ProtocolVersion: protocol.Current,
		Server:          protocol.Peer{Name: serverName, Version: s.version},
		Languages:       []protocol.Language{},
	}, nil
}

func (s *session) send(response protocol.Response) {
	line, err := json.Marshal(response)
	if err != nil {
		s.log.Error("response.unencodable", "error", err)
		return
	}
	s.outbox <- line
}

func reply(id protocol.ID, result any) protocol.Response {
	raw, err := json.Marshal(result)
	if err != nil {
		return protocol.Failure(id, protocol.NewError(protocol.InternalError, "the answer could not be encoded"))
	}
	return protocol.Result(id, json.RawMessage(raw))
}

func writeLines(out io.Writer, lines <-chan []byte) error {
	var failed error
	for line := range lines {
		if failed != nil {
			continue
		}
		if _, err := out.Write(append(line, '\n')); err != nil {
			failed = err
		}
	}
	return failed
}
