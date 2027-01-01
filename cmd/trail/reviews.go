package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/reviewing"
)

// callsAtOnce is how many of a page's questions are worked on at once.
const callsAtOnce = 8

type reviewStart struct {
	Person string      `json:"person"`
	Own    bool        `json:"own"`
	Tokens []hostToken `json:"tokens"`
	// Pull or Folder is what to review; whoever starts it has checked that the
	// person may read Folder.
	Pull   *protocol.PullRequest `json:"pull"`
	Folder string                `json:"folder"`
	// Discuss says that Discuss lines reach an agent: a folder's, or the one
	// of the pull request's chat.
	Discuss bool `json:"discuss"`
}

type reviewCall struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type reviewResult struct {
	ID    int    `json:"id"`
	Value any    `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

// review keeps one review open for a page until the queue is closed.
func (h *hub) review(ctx context.Context, id string, begin reviewStart, queue <-chan toScreen) (err error) {
	if (begin.Pull == nil) == (begin.Folder == "") {
		return errors.New("a review is of a pull request or of a folder")
	}
	person, err := h.join(ctx, begin.Person, begin.Own, begin.Tokens)
	if err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	defer func() { err = errors.Join(err, person.Leave()) }()
	cfg, err := person.Config()
	if err != nil {
		return err
	}

	toServer, fromPage := io.Pipe()
	toPage, fromServer := io.Pipe()
	var serving, running sync.WaitGroup
	defer serving.Wait()
	guard.Go(ctx, &serving, func() {
		if err := person.Serve(ctx, toServer, fromServer, begin.Folder); err != nil && !errors.Is(err, context.Canceled) {
			logging.From(ctx).Error("review.serve", "error", err)
		}
		_ = fromServer.Close()
	})
	conn := reviewing.Dial(ctx, toPage, fromPage)
	defer func() { err = errors.Join(err, conn.Close()) }()

	opts := reviewing.SessionOptions{
		Version: h.version, Pull: begin.Pull, Folder: begin.Folder, Ignore: cfg.Review.Ignore, Store: person.Store(),
		ConfigPath: person.ConfigPath(),
		Tell: func(part string, value json.RawMessage) {
			h.send(fromScreen{Screen: id, Parts: map[string]json.RawMessage{part: value}})
		},
	}
	if begin.Pull != nil {
		opts.Forge = person.Forge(begin.Pull.Host)
	}
	talk := &talk{waiting: map[int]chan discussed{}}
	if begin.Discuss {
		opts.Chat = func(ctx context.Context, m reviewing.ChatMessage) (string, error) {
			folder := ""
			if begin.Pull != nil {
				var err error
				if folder, err = person.Checkout(ctx, m.Pull); err != nil {
					return "", fmt.Errorf("checking out the pull request: %w", err)
				}
			}
			return talk.say(ctx, m, folder, func(d discuss) { h.send(fromScreen{Screen: id, Discuss: &d}) })
		}
	}
	session := reviewing.NewSession(conn, opts)
	runCtx, stop := context.WithCancel(ctx)
	defer running.Wait()
	defer stop()
	guard.Go(runCtx, &running, func() {
		if err := session.Run(runCtx); err != nil {
			logging.From(runCtx).Error("review.run", "error", err)
		}
	})
	h.answer(ctx, id, session, talk, queue)
	return nil
}

// answer answers the questions of a page and of its chat's agent until the queue is closed. They are
// answered side by side: a file's diff must not hold up a seen mark.
func (h *hub) answer(ctx context.Context, id string, session *reviewing.Session, talk *talk, queue <-chan toScreen) {
	ctx, stop := context.WithCancel(ctx)
	var asked sync.WaitGroup
	defer asked.Wait()
	defer stop()
	free := make(chan struct{}, callsAtOnce)
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-queue:
			if !ok {
				return
			}
			if msg.Discussed != nil {
				talk.answer(*msg.Discussed)
				continue
			}
			if msg.Call == nil && msg.Ask == nil {
				continue
			}
			select {
			case free <- struct{}{}:
			case <-ctx.Done():
				return
			}
			guard.Go(ctx, &asked, func() {
				defer func() { <-free }()
				if msg.Ask != nil {
					out := session.Agent(ctx, *msg.Ask)
					h.send(fromScreen{Screen: id, Answer: &out})
					return
				}
				call := *msg.Call
				value, err := guard.Call(func() (any, error) { return session.Ask(ctx, call.Method, call.Params) })
				out := reviewResult{ID: call.ID, Value: value}
				if err != nil {
					out = reviewResult{ID: call.ID, Error: err.Error()}
				}
				h.send(fromScreen{Screen: id, Result: &out})
			})
		}
	}
}
