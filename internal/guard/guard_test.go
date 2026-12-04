package guard_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/gefersonhess/trail-server/internal/guard"
	"github.com/gefersonhess/trail-server/internal/logging"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestCall(t *testing.T) {
	t.Parallel()
	failure := errors.New("no repo")

	tests := []struct {
		name      string
		fn        func() (int, error)
		want      int
		wantErr   error
		wantPanic any
	}{
		{
			name: "returns the result",
			fn:   func() (int, error) { return 7, nil },
			want: 7,
		},
		{
			name:    "returns the error",
			fn:      func() (int, error) { return 0, failure },
			wantErr: failure,
		},
		{
			name:      "turns a panic into a PanicError",
			fn:        func() (int, error) { panic("dependency bug") },
			wantErr:   guard.ErrPanic,
			wantPanic: "dependency bug",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := guard.Call(tt.fn)

			assert.Equal(t, tt.want, got)
			if tt.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.wantErr)
			var crash *guard.PanicError
			if tt.wantPanic != nil {
				require.ErrorAs(t, err, &crash)
				assert.Equal(t, tt.wantPanic, crash.Value)
				assert.Contains(t, string(crash.Stack), "guard_test.go")
			}
		})
	}
}

func TestGo_RecoversAPanicAndLogsIt(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	ctx := logging.With(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
	var wg sync.WaitGroup
	ran := make(chan struct{})

	guard.Go(ctx, &wg, func() { panic("dependency bug") })
	guard.Go(ctx, &wg, func() { close(ran) })
	wg.Wait()

	<-ran
	assert.Contains(t, logs.String(), "goroutine.crashed")
	assert.Contains(t, logs.String(), "dependency bug")
}
