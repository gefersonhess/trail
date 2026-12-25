// Package protocol defines every JSON-RPC message, notification and error code
// trail's clients see. docs/protocol.md describes the same contract in prose;
// the two must agree.
package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
)

const JSONRPC = "2.0"

// ID is a request id: a JSON integer or string, kept as sent so the answer
// echoes it unchanged. The zero ID is null, which answers carry when the
// request's id could not be read.
type ID struct {
	raw json.RawMessage
}

var (
	_ json.Marshaler   = ID{}
	_ json.Unmarshaler = (*ID)(nil)
	_ json.Marshaler   = Response{}
	_ error            = ErrorObject{}
)

var errInvalidID = errors.New("id must be an integer or a string")

func (id *ID) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		if _, err := strconv.ParseInt(string(data), 10, 64); err != nil {
			return errInvalidID
		}
	}
	id.raw = bytes.Clone(data)
	return nil
}

func (id ID) MarshalJSON() ([]byte, error) {
	if id.raw == nil {
		return []byte("null"), nil
	}
	return bytes.Clone(id.raw), nil
}

func (id ID) String() string {
	if id.raw == nil {
		return "null"
	}
	return string(id.raw)
}

// Response answers one request with either a result or an error.
type Response struct {
	id     ID
	result any
	err    *ErrorObject
}

// Result answers the request with id. A nil result is sent as null.
func Result(id ID, result any) Response {
	return Response{id: id, result: result}
}

func Failure(id ID, err ErrorObject) Response {
	return Response{id: id, err: &err}
}

func (r Response) MarshalJSON() ([]byte, error) {
	if r.err != nil {
		return json.Marshal(struct {
			JSONRPC string       `json:"jsonrpc"`
			ID      ID           `json:"id"`
			Error   *ErrorObject `json:"error"`
		}{JSONRPC: JSONRPC, ID: r.id, Error: r.err})
	}
	return json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      ID     `json:"id"`
		Result  any    `json:"result"`
	}{JSONRPC: JSONRPC, ID: r.id, Result: r.result})
}

// ErrorObject is the error member of an error answer. It is also an error, so
// handlers return it like any other and the server answers with its code.
type ErrorObject struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Data    any       `json:"data,omitempty"`
}

func NewError(code ErrorCode, message string) ErrorObject {
	return ErrorObject{Code: code, Message: message}
}

func (e ErrorObject) Error() string {
	return e.Message
}

type ErrorCode int

const (
	ParseError          ErrorCode = -32700
	InvalidRequest      ErrorCode = -32600
	MethodNotFound      ErrorCode = -32601
	InvalidParams       ErrorCode = -32602
	InternalError       ErrorCode = -32603
	NotInitialized      ErrorCode = -32002
	Cancelled           ErrorCode = -32800
	RepoNotFound        ErrorCode = 1001
	RepoKindUnsupported ErrorCode = 1002
	CommitNotFound      ErrorCode = 1003
	ReviewNotFound      ErrorCode = 1004
	VersionMismatch     ErrorCode = 1005
	TooManyReviews      ErrorCode = 1006
	FileNotInReview     ErrorCode = 1007
	BinaryFile          ErrorCode = 1008
	FileNotFound        ErrorCode = 1009
	FileTooLarge        ErrorCode = 1010
	FetchFailed         ErrorCode = 1011
	// LanguageServerFailed is a review/failed whose language server didn't
	// start or stopped answering: there are no paths without it.
	LanguageServerFailed ErrorCode = 1012
	// NotAnImage is a review/image whose file isn't a PNG, JPEG or GIF, or
	// is larger than an image a client may draw.
	NotAnImage ErrorCode = 1013
	// NoAccess is a pull request the host doesn't show to the session's
	// person: no token for the host, a refused one, or nothing there.
	NoAccess ErrorCode = 1014
)
