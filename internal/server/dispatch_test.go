package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/gefersonhess/trail-server/internal/protocol"
)

func TestAPanicInsideARequestBecomesAnInternalError(t *testing.T) {
	s := &session{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var id protocol.ID
	if err := json.Unmarshal([]byte("7"), &id); err != nil {
		t.Fatal(err)
	}

	response := s.call(request{id: id, method: "review/open"}, func(json.RawMessage) (any, *protocol.ErrorObject) {
		panic("dependency bug")
	})

	line, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"jsonrpc":"2.0","id":7,"error":{"code":-32603,"message":"the server failed while handling this request"}}`
	if string(line) != want {
		t.Fatalf("got  %s\nwant %s", line, want)
	}
}
