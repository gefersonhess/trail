package server

import (
	"encoding/json"

	"github.com/gefersonhess/trail-server/internal/protocol"
)

type request struct {
	id           protocol.ID
	notification bool
	method       string
	params       json.RawMessage
}

// decode reads a line as a request. On failure the request still carries the
// id when it could be read, because JSON-RPC answers with it; otherwise the id
// is null.
func decode(line []byte) (request, *protocol.ErrorObject) {
	var probe any
	if err := json.Unmarshal(line, &probe); err != nil {
		return request{}, failure(protocol.ParseError, "not JSON: "+err.Error())
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(line, &fields); err != nil || fields == nil {
		return request{}, failure(protocol.InvalidRequest, "a message must be a JSON object")
	}

	var req request
	rawID, hasID := fields["id"]
	if !hasID || isNull(rawID) {
		req.notification = true
	} else if err := json.Unmarshal(rawID, &req.id); err != nil {
		return request{}, failure(protocol.InvalidRequest, "id must be an integer or a string")
	}

	var version string
	if err := json.Unmarshal(fields["jsonrpc"], &version); err != nil || version != protocol.JSONRPC {
		return req, failure(protocol.InvalidRequest, `jsonrpc must be "2.0"`)
	}
	rawMethod, hasMethod := fields["method"]
	if !hasMethod || isNull(rawMethod) || json.Unmarshal(rawMethod, &req.method) != nil {
		return req, failure(protocol.InvalidRequest, "method must be a string")
	}
	req.params = fields["params"]
	return req, nil
}

func failure(code protocol.ErrorCode, message string) *protocol.ErrorObject {
	err := protocol.NewError(code, message)
	return &err
}

func isNull(raw json.RawMessage) bool {
	return string(raw) == "null"
}
