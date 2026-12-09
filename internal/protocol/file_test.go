package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/protocol"
)

func TestParseFileParams(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		raw     string
		want    protocol.FileParams
		wantErr bool
	}{
		{
			name: "the whole file",
			raw:  `{"review": "r1", "side": "head", "path": "a.go"}`,
			want: protocol.FileParams{Review: "r1", Side: protocol.SideHead, Path: "a.go"},
		},
		{
			name: "a range",
			raw:  `{"review": "r1", "side": "base", "path": "a.go", "lines": [3, 3]}`,
			want: protocol.FileParams{Review: "r1", Side: protocol.SideBase, Path: "a.go", Lines: &[2]int{3, 3}},
		},
		{name: "no side", raw: `{"review": "r1", "path": "a.go"}`, wantErr: true},
		{name: "no path", raw: `{"review": "r1", "side": "head"}`, wantErr: true},
		{name: "no review", raw: `{"side": "head", "path": "a.go"}`, wantErr: true},
		{name: "an unknown side", raw: `{"review": "r1", "side": "main", "path": "a.go"}`, wantErr: true},
		{name: "a range starting at 0", raw: `{"review": "r1", "side": "head", "path": "a.go", "lines": [0, 4]}`, wantErr: true},
		{name: "a range ending before it starts", raw: `{"review": "r1", "side": "head", "path": "a.go", "lines": [5, 4]}`, wantErr: true},
		{name: "a range of one number", raw: `{"review": "r1", "side": "head", "path": "a.go", "lines": [5]}`, wantErr: true},
		{name: "no params", raw: ``, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := protocol.ParseFileParams(json.RawMessage(tt.raw))

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
