// Package logging carries a logger in a context, so each request logs with
// its own attributes and nothing stores a logger in a struct.
package logging

import (
	"context"
	"log/slog"
)

type key struct{}

func With(ctx context.Context, log *slog.Logger) context.Context {
	return context.WithValue(ctx, key{}, log)
}

// From returns the logger With stored, or slog.Default when there is none.
func From(ctx context.Context) *slog.Logger {
	if log, ok := ctx.Value(key{}).(*slog.Logger); ok && log != nil {
		return log
	}
	return slog.Default()
}
