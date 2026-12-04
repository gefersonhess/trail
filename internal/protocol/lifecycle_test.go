package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail-server/internal/protocol"
)

func TestParseVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		text    string
		want    protocol.Version
		wantErr bool
	}{
		{name: "major and minor", text: "1.7", want: protocol.Version{Major: 1, Minor: 7}},
		{name: "largest uint32", text: "4294967295.0", want: protocol.Version{Major: 4294967295}},
		{name: "major only", text: "1", wantErr: true},
		{name: "empty minor", text: "1.", wantErr: true},
		{name: "empty major", text: ".1", wantErr: true},
		{name: "letter", text: "1.x", wantErr: true},
		{name: "prefix", text: "v1.0", wantErr: true},
		{name: "three parts", text: "1.0.0", wantErr: true},
		{name: "negative", text: "-1.0", wantErr: true},
		{name: "plus sign", text: "+1.0", wantErr: true},
		{name: "overflows uint32", text: "4294967296.0", wantErr: true},
		{name: "empty", text: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := protocol.ParseVersion(tt.text)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.text, got.String())
		})
	}
}

func FuzzParseVersion_RoundTrips(f *testing.F) {
	f.Add("1.0")
	f.Add("4294967295.0")
	f.Fuzz(func(t *testing.T, text string) {
		version, err := protocol.ParseVersion(text)
		if err != nil {
			return
		}
		again, err := protocol.ParseVersion(version.String())
		require.NoError(t, err)
		assert.Equal(t, version, again)
	})
}

func TestParseInitializeParams(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		raw     string
		want    protocol.InitializeParams
		wantErr string
	}{
		{
			name: "all fields, and unknown ones ignored",
			raw:  `{"protocolVersion":"1.2","client":{"name":"nvim","version":"0.1","extra":true},"later":1}`,
			want: protocol.InitializeParams{
				ProtocolVersion: protocol.Version{Major: 1, Minor: 2},
				Client:          protocol.Peer{Name: "nvim", Version: "0.1"},
			},
		},
		{name: "no params", raw: ``, wantErr: "missing field: protocolVersion"},
		{name: "null params", raw: `null`, wantErr: "missing field: protocolVersion"},
		{name: "no client", raw: `{"protocolVersion":"1.0"}`, wantErr: "missing field: client"},
		{name: "no client name", raw: `{"protocolVersion":"1.0","client":{"version":"0"}}`, wantErr: "missing field: client.name"},
		{name: "no client version", raw: `{"protocolVersion":"1.0","client":{"name":"t"}}`, wantErr: "missing field: client.version"},
		{name: "bad version", raw: `{"protocolVersion":"one","client":{"name":"t","version":"0"}}`, wantErr: "protocol version must be MAJOR.MINOR"},
		{name: "not an object", raw: `[1]`, wantErr: "decoding initialize params"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := protocol.ParseInitializeParams(json.RawMessage(tt.raw))

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
