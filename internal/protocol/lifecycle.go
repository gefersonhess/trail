package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Methods that start and end a session.
const (
	MethodInitialize = "initialize"
	MethodShutdown   = "shutdown"
)

// Current is the protocol version this package describes.
var Current = Version{Major: 1, Minor: 0}

// Version is written MAJOR.MINOR on the wire. A minor version only
// adds, so a client and server agree when their major versions match.
type Version struct {
	Major uint32
	Minor uint32
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// ParseVersion reads MAJOR.MINOR, two whole numbers.
func ParseVersion(text string) (Version, error) {
	major, minor, ok := strings.Cut(text, ".")
	if !ok {
		return Version{}, fmt.Errorf("protocol version %q is not MAJOR.MINOR", text)
	}
	m, errMajor := strconv.ParseUint(major, 10, 32)
	n, errMinor := strconv.ParseUint(minor, 10, 32)
	if errMajor != nil || errMinor != nil {
		return Version{}, fmt.Errorf("protocol version %q is not MAJOR.MINOR", text)
	}
	return Version{Major: uint32(m), Minor: uint32(n)}, nil
}

// MarshalText writes MAJOR.MINOR.
func (v Version) MarshalText() ([]byte, error) {
	return []byte(v.String()), nil
}

// UnmarshalText reads MAJOR.MINOR.
func (v *Version) UnmarshalText(text []byte) error {
	parsed, err := ParseVersion(string(text))
	if err != nil {
		return err
	}
	*v = parsed
	return nil
}

// Peer is a client or server naming itself.
type Peer struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// InitializeParams are the params of initialize.
type InitializeParams struct {
	ProtocolVersion Version
	Client          Peer
}

// ParseInitializeParams reads initialize's params and rejects any that leave
// out a field the protocol requires. Unknown fields are ignored, so newer
// minor versions of a client still initialize.
func ParseInitializeParams(raw json.RawMessage) (InitializeParams, error) {
	var wire struct {
		ProtocolVersion *Version `json:"protocolVersion"`
		Client          *struct {
			Name    *string `json:"name"`
			Version *string `json:"version"`
		} `json:"client"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &wire); err != nil {
			return InitializeParams{}, err
		}
	}
	switch {
	case wire.ProtocolVersion == nil:
		return InitializeParams{}, errors.New("missing protocolVersion")
	case wire.Client == nil:
		return InitializeParams{}, errors.New("missing client")
	case wire.Client.Name == nil:
		return InitializeParams{}, errors.New("missing client.name")
	case wire.Client.Version == nil:
		return InitializeParams{}, errors.New("missing client.version")
	}
	return InitializeParams{
		ProtocolVersion: *wire.ProtocolVersion,
		Client:          Peer{Name: *wire.Client.Name, Version: *wire.Client.Version},
	}, nil
}

// InitializeResult is the result of initialize.
type InitializeResult struct {
	ProtocolVersion Version    `json:"protocolVersion"`
	Server          Peer       `json:"server"`
	Languages       []Language `json:"languages"`
}

// Language is a language this build of the server supports.
type Language struct {
	ID             string              `json:"id"`
	LanguageServer LanguageServerState `json:"languageServer"`
}

// LanguageServerState says whether a language's server can be used.
type LanguageServerState struct {
	State   ServerState `json:"state"`
	Message string      `json:"message,omitempty"`
}

// ServerState is whether a language server is installed and starts.
type ServerState string

// The states of a language server.
const (
	ServerReady   ServerState = "ready"
	ServerMissing ServerState = "missing"
	ServerFailed  ServerState = "failed"
)
