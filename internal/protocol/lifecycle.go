package protocol

import (
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	MethodInitialize = "initialize"
	MethodShutdown   = "shutdown"
)

// Current is the protocol version this package describes.
var Current = Version{Major: 1, Minor: 0}

// Version is written MAJOR.MINOR on the wire. A minor version only adds, so a
// client and server agree when their major versions match.
type Version struct {
	Major uint32
	Minor uint32
}

var (
	_ encoding.TextMarshaler   = Version{}
	_ encoding.TextUnmarshaler = (*Version)(nil)
	_ json.Marshaler           = InitializeParams{}
)

var (
	errInvalidVersion = errors.New("protocol version must be MAJOR.MINOR")
	errMissingField   = errors.New("missing field")
)

func (v Version) String() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

func ParseVersion(text string) (Version, error) {
	major, minor, ok := strings.Cut(text, ".")
	if !ok {
		return Version{}, errInvalidVersion
	}
	m, errMajor := strconv.ParseUint(major, 10, 32)
	n, errMinor := strconv.ParseUint(minor, 10, 32)
	if errMajor != nil || errMinor != nil {
		return Version{}, errInvalidVersion
	}
	return Version{Major: uint32(m), Minor: uint32(n)}, nil
}

func (v Version) MarshalText() ([]byte, error) {
	return []byte(v.String()), nil
}

func (v *Version) UnmarshalText(text []byte) error {
	parsed, err := ParseVersion(string(text))
	if err != nil {
		return err
	}
	*v = parsed
	return nil
}

type Peer struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type InitializeParams struct {
	ProtocolVersion Version
	Client          Peer
}

func (p InitializeParams) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(struct {
		ProtocolVersion Version `json:"protocolVersion"`
		Client          Peer    `json:"client"`
	}{p.ProtocolVersion, p.Client})
	if err != nil {
		return nil, fmt.Errorf("encoding initialize params: %w", err)
	}
	return data, nil
}

// ParseInitializeParams rejects params that leave out a field the protocol
// requires, which the JSON decoder alone would fill with zero values. Unknown
// fields are ignored, so newer minor versions of a client still initialize.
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
			return InitializeParams{}, fmt.Errorf("decoding initialize params: %w", err)
		}
	}
	switch {
	case wire.ProtocolVersion == nil:
		return InitializeParams{}, fmt.Errorf("%w: protocolVersion", errMissingField)
	case wire.Client == nil:
		return InitializeParams{}, fmt.Errorf("%w: client", errMissingField)
	case wire.Client.Name == nil:
		return InitializeParams{}, fmt.Errorf("%w: client.name", errMissingField)
	case wire.Client.Version == nil:
		return InitializeParams{}, fmt.Errorf("%w: client.version", errMissingField)
	}
	return InitializeParams{
		ProtocolVersion: *wire.ProtocolVersion,
		Client:          Peer{Name: *wire.Client.Name, Version: *wire.Client.Version},
	}, nil
}

type InitializeResult struct {
	ProtocolVersion Version    `json:"protocolVersion"`
	Server          Peer       `json:"server"`
	Languages       []Language `json:"languages"`
}

type Language struct {
	ID             string              `json:"id"`
	LanguageServer LanguageServerState `json:"languageServer"`
}

type LanguageServerState struct {
	State   ServerState `json:"state"`
	Message string      `json:"message,omitempty"`
}

type ServerState string

const (
	ServerReady   ServerState = "ready"
	ServerMissing ServerState = "missing"
	ServerFailed  ServerState = "failed"
)
