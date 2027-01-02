package reviewing

import (
	"context"
	"errors"

	"github.com/gefersonhess/trail/internal/protocol"
)

// Open opens a review on the server. One whose last reviewed head git has
// since thrown away opens without what changed since.
func Open(ctx context.Context, conn *Conn, params protocol.OpenParams) (protocol.OpenResult, error) {
	var result protocol.OpenResult
	err := conn.Call(ctx, protocol.MethodReviewOpen, params, &result)
	var answer protocol.ErrorObject
	if params.Previous != "" && errors.As(err, &answer) && answer.Code == protocol.CommitNotFound {
		params.Previous = ""
		err = conn.Call(ctx, protocol.MethodReviewOpen, params, &result)
	}
	return result, err
}

// Load asks for a file's diff. A file outside the change, which a path can go
// through, comes as its head lines, all unchanged.
func (r *Review) Load(ctx context.Context, conn *Conn, path string) (protocol.FileDiffResult, error) {
	if r.Opened == nil {
		return protocol.FileDiffResult{}, errors.New("the review isn't open")
	}
	id := r.Opened.Review
	if _, changed := r.Files[path]; changed {
		var out protocol.FileDiffResult
		err := conn.Call(ctx, protocol.MethodReviewFileDiff, map[string]any{"review": id, "path": path}, &out)
		return out, err
	}
	var out protocol.FileResult
	err := conn.Call(ctx, protocol.MethodReviewFile, map[string]any{"review": id, "side": protocol.SideHead, "path": path}, &out)
	return Unchanged(out.Lines), err
}
