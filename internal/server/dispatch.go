package server

import (
	"encoding/json"
	"log/slog"
	"runtime/debug"
	"sync"

	"github.com/gefersonhess/trail-server/internal/protocol"
)

type handler func(params json.RawMessage) (any, *protocol.ErrorObject)

func route(method string) handler {
	switch method {
	case protocol.MethodShutdown:
		return func(json.RawMessage) (any, *protocol.ErrorObject) { return nil, nil }
	default:
		return func(json.RawMessage) (any, *protocol.ErrorObject) {
			return nil, failure(protocol.MethodNotFound, "unknown method "+method)
		}
	}
}

// call answers req with h. A panic inside h, from a dependency, fails this
// request with an internal error and leaves the session running.
func (s *session) call(req request, h handler) (response protocol.Response) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("request.crashed", "method", req.method, "panic", r, "stack", string(debug.Stack()))
			response = protocol.Failure(req.id, protocol.NewError(protocol.InternalError, "the server failed while handling this request"))
		}
	}()
	result, err := h(req.params)
	if err != nil {
		return protocol.Failure(req.id, *err)
	}
	return reply(req.id, result)
}

// spawn is the only way the server starts a goroutine. A panic that escapes
// work is logged instead of ending the process.
func spawn(wg *sync.WaitGroup, log *slog.Logger, work func()) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() {
			if r := recover(); r != nil {
				log.Error("goroutine.crashed", "panic", r, "stack", string(debug.Stack()))
			}
		}()
		work()
	}()
}
