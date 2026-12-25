package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/protocol"
)

func TestInitializeParams_RoundTrip(t *testing.T) {
	t.Parallel()
	want := protocol.InitializeParams{
		ProtocolVersion: protocol.Version{Major: 1, Minor: 3},
		Client:          protocol.Peer{Name: "trail", Version: "v0.1.0"},
	}

	raw, err := json.Marshal(want)
	require.NoError(t, err)
	got, err := protocol.ParseInitializeParams(raw)

	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.JSONEq(t, `{"protocolVersion": "1.3", "client": {"name": "trail", "version": "v0.1.0"}}`, string(raw))
}

func TestOpenParams_RoundTrip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		params protocol.OpenParams
		wire   string
	}{
		{
			name:   "only what is required",
			params: protocol.OpenParams{RepoPath: "/src/api", Base: "main", Head: "feature"},
			wire:   `{"repo": {"path": "/src/api"}, "base": "main", "head": "feature"}`,
		},
		{
			name: "every field",
			params: protocol.OpenParams{
				RepoPath: "/src/api", Fetch: "origin", Base: "main", Head: "refs/pull/7/head",
				Languages: []string{"go"}, Ignore: []string{"*.pb.go"}, Previous: "a41c9e2", RunBuild: true,
			},
			wire: `{"repo": {"path": "/src/api"}, "fetch": "origin", "base": "main", "head": "refs/pull/7/head",
				"languages": ["go"], "ignore": ["*.pb.go"], "previous": {"head": "a41c9e2"}, "runBuild": true}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			raw, err := json.Marshal(tt.params)
			require.NoError(t, err)
			got, err := protocol.ParseOpenParams(raw)

			require.NoError(t, err)
			assert.Equal(t, tt.params, got)
			assert.JSONEq(t, tt.wire, string(raw))
		})
	}
}

func TestDiffRow_RoundTrip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		row  protocol.DiffRow
		wire string
	}{
		{name: "both sides", row: protocol.DiffRow{Old: 3, New: 4}, wire: `[3,4]`},
		{name: "only old", row: protocol.DiffRow{Old: 3}, wire: `[3,null]`},
		{name: "only new", row: protocol.DiffRow{New: 4}, wire: `[null,4]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			raw, err := json.Marshal(tt.row)
			require.NoError(t, err)
			var got protocol.DiffRow
			require.NoError(t, json.Unmarshal(raw, &got))

			assert.JSONEq(t, tt.wire, string(raw))
			assert.Equal(t, tt.row, got)
		})
	}
}
