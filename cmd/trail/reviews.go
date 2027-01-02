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
	"github.com/gefersonhess/trail/internal/team"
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
	conn, hangUp := h.dial(ctx, person, begin.Folder)
	defer func() { err = errors.Join(err, hangUp()) }()
	var running sync.WaitGroup

	opts := reviewing.SessionOptions{
		Version: h.version, Pull: begin.Pull, Folder: begin.Folder, Store: person.Store(),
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
	h.answer(ctx, id, queue, asked{ask: session.Ask, agent: session.Agent, discussed: talk.answer})
	return nil
}

// discussion keeps one discussion open for a page until the queue is closed.
func (h *hub) discussion(ctx context.Context, id string, begin reviewStart, queue <-chan toScreen) (err error) {
	if begin.Pull == nil {
		return errors.New("a discussion needs its number")
	}
	person, err := h.join(ctx, begin.Person, begin.Own, begin.Tokens)
	if err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	defer func() { err = errors.Join(err, person.Leave()) }()
	opts := reviewing.DiscussionOptions{
		Discussion: *begin.Pull, Store: person.Store(), Forge: person.Forge(begin.Pull.Host), ConfigPath: person.ConfigPath(),
		Tell: func(part string, value json.RawMessage) {
			h.send(fromScreen{Screen: id, Parts: map[string]json.RawMessage{part: value}})
		},
	}
	talk := &talk{waiting: map[int]chan discussed{}}
	if begin.Discuss {
		opts.Chat = func(ctx context.Context, m reviewing.ChatMessage) (string, error) {
			folder, err := person.CheckoutMain(ctx, m.Pull)
			if err != nil {
				return "", fmt.Errorf("checking out the repository: %w", err)
			}
			return talk.say(ctx, m, folder, func(d discuss) { h.send(fromScreen{Screen: id, Discuss: &d}) })
		}
	}
	session := reviewing.NewDiscussion(opts)
	var running sync.WaitGroup
	runCtx, stop := context.WithCancel(ctx)
	defer running.Wait()
	defer stop()
	guard.Go(runCtx, &running, func() { session.Run(runCtx) })
	h.answer(ctx, id, queue, asked{ask: session.Ask, agent: session.Agent, discussed: talk.answer})
	return nil
}

// dial opens a protocol session as the person, which hangUp ends.
func (h *hub) dial(ctx context.Context, person *team.Person, folder string) (conn *reviewing.Conn, hangUp func() error) {
	toServer, fromPage := io.Pipe()
	toPage, fromServer := io.Pipe()
	var serving sync.WaitGroup
	guard.Go(ctx, &serving, func() {
		if err := person.Serve(ctx, toServer, fromServer, folder); err != nil && !errors.Is(err, context.Canceled) {
			logging.From(ctx).Error("review.serve", "error", err)
		}
		_ = fromServer.Close()
	})
	conn = reviewing.Dial(ctx, toPage, fromPage)
	return conn, func() error {
		defer serving.Wait()
		return conn.Close()
	}
}

// list keeps a page's list of pull requests until the queue is closed.
func (h *hub) list(ctx context.Context, id string, begin follow, queue <-chan toScreen) (err error) {
	person, err := h.join(ctx, begin.Person, begin.Own, begin.Tokens)
	if err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	defer func() { err = errors.Join(err, person.Leave()) }()
	conn, hangUp := h.dial(ctx, person, "")
	defer func() { err = errors.Join(err, hangUp()) }()
	list := reviewing.NewList(conn, reviewing.ListOptions{
		Version: h.version, Store: person.Store(), ConfigPath: person.ConfigPath(), Hosts: h.people.Hosts(),
		Tell: func(part string, value json.RawMessage) {
			h.send(fromScreen{Screen: id, Parts: map[string]json.RawMessage{part: value}})
		},
	})
	var running sync.WaitGroup
	runCtx, stop := context.WithCancel(ctx)
	defer running.Wait()
	defer stop()
	guard.Go(runCtx, &running, func() { list.Run(runCtx) })
	h.answer(ctx, id, queue, asked{ask: list.Ask})
	return nil
}

// asked answers what a page and its chat's agent ask; a list has no agent.
type asked struct {
	ask       func(ctx context.Context, method string, params json.RawMessage) (any, error)
	agent     func(ctx context.Context, ask reviewing.AgentAsk) reviewing.AgentAnswer
	discussed func(discussed)
}

// answer answers the questions of a page and of its chat's agent until the queue is closed. They are
// answered side by side: a file's diff must not hold up a seen mark.
func (h *hub) answer(ctx context.Context, id string, queue <-chan toScreen, to asked) {
	ctx, stop := context.WithCancel(ctx)
	var working sync.WaitGroup
	defer working.Wait()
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
			if msg.Discussed != nil && to.discussed != nil {
				to.discussed(*msg.Discussed)
				continue
			}
			if msg.Call == nil && (msg.Ask == nil || to.agent == nil) {
				continue
			}
			select {
			case free <- struct{}{}:
			case <-ctx.Done():
				return
			}
			guard.Go(ctx, &working, func() {
				defer func() { <-free }()
				if msg.Call == nil {
					out := to.agent(ctx, *msg.Ask)
					h.send(fromScreen{Screen: id, Answer: &out})
					return
				}
				call := *msg.Call
				value, err := guard.Call(func() (any, error) { return to.ask(ctx, call.Method, call.Params) })
				out := reviewResult{ID: call.ID, Value: value}
				if err != nil {
					out = reviewResult{ID: call.ID, Error: err.Error()}
				}
				h.send(fromScreen{Screen: id, Result: &out})
			})
		}
	}
}
