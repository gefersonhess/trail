package core

import (
	"bufio"
	"bytes"
	"regexp"
)

// generatedMarker is Go's convention for a generated file
// (https://go.dev/s/generatedcode), which sqlc, protoc-gen-go and stringer
// all follow.
var generatedMarker = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

// GeneratedSource reports whether src says it was generated: a line of Go's
// "Code generated ... DO NOT EDIT." marker before the package clause.
func GeneratedSource(src []byte) bool {
	lines := bufio.NewScanner(bytes.NewReader(src))
	for lines.Scan() {
		line := bytes.TrimSuffix(lines.Bytes(), []byte("\r"))
		if generatedMarker.Match(line) {
			return true
		}
		if bytes.HasPrefix(line, []byte("package ")) {
			return false
		}
	}
	return false
}
