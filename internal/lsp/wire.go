package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"strconv"
	"strings"
)

// maxMessage bounds one message from the server, so a broken server can't
// make the client allocate without limit. Call hierarchy answers are small;
// the largest messages are diagnostics, well under this.
const maxMessage = 64 << 20

var (
	errFrame     = errors.New("malformed message frame")
	errTooLarge  = errors.New("message larger than the client accepts")
	errNoContent = errors.New("message without Content-Length")
)

// message is any JSON-RPC message in either direction. A request has a
// method and an id, a notification a method only, a response an id only.
type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *ResponseError   `json:"error,omitempty"`
}

// ResponseError is an error a language server answered with.
type ResponseError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *ResponseError) Error() string {
	return fmt.Sprintf("language server error %d: %s", e.Code, e.Message)
}

func writeMessage(w io.Writer, msg message) error {
	msg.JSONRPC = "2.0"
	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("encoding message: %w", err)
	}
	frame := make([]byte, 0, len(body)+32)
	frame = append(frame, "Content-Length: "...)
	frame = strconv.AppendInt(frame, int64(len(body)), 10)
	frame = append(frame, "\r\n\r\n"...)
	frame = append(frame, body...)
	if _, err := w.Write(frame); err != nil {
		return fmt.Errorf("writing message: %w", err)
	}
	return nil
}

func readMessage(r *bufio.Reader) (message, error) {
	header, err := textproto.NewReader(r).ReadMIMEHeader()
	if err != nil {
		return message{}, fmt.Errorf("reading message header: %w", err)
	}
	lengthText := strings.TrimSpace(header.Get("Content-Length"))
	if lengthText == "" {
		return message{}, errNoContent
	}
	length, err := strconv.Atoi(lengthText)
	if err != nil || length < 0 {
		return message{}, errFrame
	}
	if length > maxMessage {
		return message{}, errTooLarge
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return message{}, fmt.Errorf("reading message body: %w", err)
	}
	var msg message
	if err := json.Unmarshal(body, &msg); err != nil {
		return message{}, fmt.Errorf("decoding message: %w", err)
	}
	return msg, nil
}
