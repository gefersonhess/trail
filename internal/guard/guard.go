// Package guard contains panics. It is the only place trail starts a
// goroutine, so a panic in a dependency ends one request or one goroutine and
// never the server.
package guard

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"

	"github.com/gefersonhess/trail-server/internal/logging"
)

var ErrPanic = errors.New("panic recovered")

// PanicError is what Call returns when fn panics.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string {
	return fmt.Sprintf("%v: %v", ErrPanic, e.Value)
}

func (e *PanicError) Unwrap() error {
	return ErrPanic
}

// Call runs fn and returns a *PanicError if it panics.
func Call[T any](fn func() (T, error)) (result T, err error) {
	defer func() {
		if r := recover(); r != nil {
			var zero T
			result, err = zero, &PanicError{Value: r, Stack: debug.Stack()}
		}
	}()
	return fn()
}

// Go runs fn in a new goroutine counted by wg. A panic in fn is logged with
// the logger in ctx and ends only that goroutine.
func Go(ctx context.Context, wg *sync.WaitGroup, fn func()) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := Call(func() (struct{}, error) {
			fn()
			return struct{}{}, nil
		})
		var crash *PanicError
		if errors.As(err, &crash) {
			logging.From(ctx).Error("goroutine.crashed", "panic", crash.Value, "stack", string(crash.Stack))
		}
	}()
}
