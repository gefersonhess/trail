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

// JSONRPC is the only JSON-RPC version trail speaks.
const JSONRPC = "2.0"

// ID is a request id: a JSON integer or string. The zero ID is null, which
// answers carry when the request's id could not be read.
type ID struct {
	raw json.RawMessage
}

var errInvalidID = errors.New("id must be an integer or a string")

// UnmarshalJSON accepts an integer or a string and keeps it as sent, so the
// answer echoes it unchanged.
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

// MarshalJSON writes the id as it was received, or null.
func (id ID) MarshalJSON() ([]byte, error) {
	if id.raw == nil {
		return []byte("null"), nil
	}
	return id.raw, nil
}

// Response answers one request with either a result or an error.
type Response struct {
	id     ID
	result any
	err    *ErrorObject
}

// Result answers the request with id successfully. A nil result is sent as
// null.
func Result(id ID, result any) Response {
	return Response{id: id, result: result}
}

// Failure answers the request with id with an error.
func Failure(id ID, err ErrorObject) Response {
	return Response{id: id, err: &err}
}

// MarshalJSON writes exactly one of result and error.
func (r Response) MarshalJSON() ([]byte, error) {
	if r.err != nil {
		return json.Marshal(struct {
			JSONRPC string       `json:"jsonrpc"`
			ID      ID           `json:"id"`
			Error   *ErrorObject `json:"error"`
		}{JSONRPC, r.id, r.err})
	}
	return json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      ID     `json:"id"`
		Result  any    `json:"result"`
	}{JSONRPC, r.id, r.result})
}

// ErrorObject is the error member of an error answer.
type ErrorObject struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Data    any       `json:"data,omitempty"`
}

// NewError is an error with code and message, and no data.
func NewError(code ErrorCode, message string) ErrorObject {
	return ErrorObject{Code: code, Message: message}
}

// ErrorCode is a numeric error code clients branch on.
type ErrorCode int

// Every error code in protocol v1.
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
)
