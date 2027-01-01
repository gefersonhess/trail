package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gefersonhess/trail/internal/guard"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
)

type handler func(ctx context.Context, params json.RawMessage) (any, error)

func (s *session) route(method string) handler {
	switch method {
	case protocol.MethodShutdown:
		return s.shutdown
	case protocol.MethodReviewOpen:
		return s.open
	case protocol.MethodFolderRead:
		return s.folder
	case protocol.MethodReviewClose:
		return s.close
	case protocol.MethodReviewFileDiff:
		return s.fileDiff
	case protocol.MethodReviewCommits:
		return s.commits
	case protocol.MethodReviewFile:
		return s.file
	case protocol.MethodReviewImage:
		return s.image
	case protocol.MethodReviewPeek:
		return s.peek
	case protocol.MethodReviewHover:
		return s.hover
	case protocol.MethodReviewDefinition:
		return s.definition
	case protocol.MethodReviewProjections:
		return s.projections
	default:
		return func(context.Context, json.RawMessage) (any, error) {
			return nil, protocol.NewError(protocol.MethodNotFound, "unknown method "+method)
		}
	}
}

func (s *session) shutdown(context.Context, json.RawMessage) (any, error) {
	s.reviews.clear()
	return nil, nil
}

func (s *session) close(_ context.Context, raw json.RawMessage) (any, error) {
	params, err := protocol.ParseReviewParams(raw)
	if err != nil {
		return nil, protocol.NewError(protocol.InvalidParams, err.Error())
	}
	if !s.reviews.remove(params.Review) {
		return nil, protocol.NewError(protocol.ReviewNotFound, "no open review "+string(params.Review))
	}
	return nil, nil
}

// followUp is a handler's result with work to start once the answer has
// been sent, so nothing the work sends can reach the client before the
// answer it follows.
type followUp struct {
	result any
	then   func()
}

func call(ctx context.Context, req request, h handler) (protocol.Response, func()) {
	result, err := guard.Call(func() (any, error) { return h(ctx, req.params) })
	if err != nil {
		return protocol.Failure(req.id, answerFor(ctx, err)), nil
	}
	var then func()
	if f, ok := result.(followUp); ok {
		result, then = f.result, f.then
	}
	return reply(ctx, req.id, result), then
}

// answerFor maps an error to what the client sees. Protocol errors pass
// through; anything else is our failure, logged here and answered with
// -32603 so internal details stay out of the answer.
func answerFor(ctx context.Context, err error) protocol.ErrorObject {
	var answer protocol.ErrorObject
	var crash *guard.PanicError
	switch {
	case errors.As(err, &answer):
		return answer
	case errors.Is(err, context.Canceled):
		return protocol.NewError(protocol.Cancelled, "request cancelled")
	case errors.As(err, &crash):
		logging.From(ctx).Error("request.crashed", "panic", crash.Value, "stack", string(crash.Stack))
	default:
		logging.From(ctx).Error("request.failed", "error", err)
	}
	return protocol.NewError(protocol.InternalError, "the server failed while handling this request")
}

func reply(ctx context.Context, id protocol.ID, result any) protocol.Response {
	raw, err := json.Marshal(result)
	if err != nil {
		logging.From(ctx).Error("result.unencodable", "error", err)
		return protocol.Failure(id, protocol.NewError(protocol.InternalError, "the answer could not be encoded"))
	}
	return protocol.Result(id, json.RawMessage(raw))
}
