package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
)

// maxMessage bounds one line from the server. review/open's answer for a
// large change is the biggest message, a few MiB.
const maxMessage = 64 << 20

var errClosed = errors.New("connection to the server closed")

// client speaks protocol v1 to one server: requests out on w, answers and
// notifications in on r, one JSON message per line.
type client struct {
	wmu sync.Mutex
	w   io.WriteCloser

	mu      sync.Mutex
	next    int64
	pending map[int64]chan answer
	closed  bool

	notes     chan notification
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
	wg        sync.WaitGroup
}

type answer struct {
	result json.RawMessage
	err    error
}

type notification struct {
	method string
	params json.RawMessage
}

// envelope is any message the server sends.
type envelope struct {
	ID     *int64                `json:"id"`
	Method string                `json:"method"`
	Params json.RawMessage       `json:"params"`
	Result json.RawMessage       `json:"result"`
	Error  *protocol.ErrorObject `json:"error"`
}

func newClient(ctx context.Context, r io.Reader, w io.WriteCloser) *client {
	c := &client{
		w:       w,
		pending: make(map[int64]chan answer),
		notes:   make(chan notification),
		done:    make(chan struct{}),
	}
	guard.Go(ctx, &c.wg, func() { c.read(ctx, r) })
	return c
}

// call sends one request and decodes its answer into out. An error answer
// comes back as a protocol.ErrorObject.
func (c *client) call(ctx context.Context, method string, params, out any) error {
	// Buffered so the reader never waits on a caller that has given up.
	reply := make(chan answer, 1)
	id, err := c.send(method, params, reply)
	if err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		c.forget(id)
		return fmt.Errorf("waiting for %s: %w", method, ctx.Err())
	case a := <-reply:
		if a.err != nil {
			return a.err
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(a.result, out); err != nil {
			return fmt.Errorf("decoding %s answer: %w", method, err)
		}
		return nil
	}
}

// send registers the reply before writing, so the answer always finds it.
// Writes take their own lock: the reader never waits on a write in progress.
func (c *client) send(method string, params any, reply chan answer) (int64, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return 0, errClosed
	}
	c.next++
	id := c.next
	c.pending[id] = reply
	c.mu.Unlock()

	line, err := json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int64  `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{protocol.JSONRPC, id, method, params})
	if err != nil {
		c.forget(id)
		return 0, fmt.Errorf("encoding %s: %w", method, err)
	}
	c.wmu.Lock()
	_, err = c.w.Write(append(line, '\n'))
	c.wmu.Unlock()
	if err != nil {
		c.forget(id)
		return 0, fmt.Errorf("sending %s: %w", method, err)
	}
	return id, nil
}

func (c *client) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// read routes each message until r ends: answers to their calls,
// notifications to notes.
func (c *client) read(ctx context.Context, r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), maxMessage)
	for scanner.Scan() {
		var msg envelope
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			logging.From(ctx).Warn("client.unreadable", "error", err)
			continue
		}
		if msg.ID == nil {
			select {
			case c.notes <- notification{method: msg.Method, params: msg.Params}:
			case <-c.done:
			}
			continue
		}
		c.mu.Lock()
		reply, ok := c.pending[*msg.ID]
		delete(c.pending, *msg.ID)
		c.mu.Unlock()
		if !ok {
			continue
		}
		if msg.Error != nil {
			reply <- answer{err: *msg.Error}
			continue
		}
		reply <- answer{result: msg.Result}
	}
	if err := scanner.Err(); err != nil {
		logging.From(ctx).Warn("client.read", "error", err)
	}
	c.mu.Lock()
	c.closed = true
	for id, reply := range c.pending {
		reply <- answer{err: errClosed}
		delete(c.pending, id)
	}
	c.mu.Unlock()
}

// close ends the session: the server sees its input end, answers what is
// still running and closes its output, which ends read.
func (c *client) close() error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		close(c.done)
		c.wmu.Lock()
		err := c.w.Close()
		c.wmu.Unlock()
		c.wg.Wait()
		if err != nil {
			c.closeErr = fmt.Errorf("closing the connection: %w", err)
		}
	})
	return c.closeErr
}
