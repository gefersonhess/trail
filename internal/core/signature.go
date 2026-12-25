package core

import (
	"regexp"
	"strings"
)

var spaces = regexp.MustCompile(`\s+`)

// Signature is a declaration's text up to its body: its lines, leaving out
// comments and attributes, until the line that opens the body.
func Signature(text []byte) string {
	var parts []string
	for _, line := range strings.Split(string(text), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#[") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") {
			continue
		}
		if i := strings.Index(t, "{"); i >= 0 {
			parts = append(parts, strings.TrimSpace(t[:i]))
			break
		}
		parts = append(parts, t)
		if strings.HasSuffix(t, ";") || strings.HasSuffix(t, ")") && !strings.HasPrefix(t, "func") && !strings.HasPrefix(t, "fn") {
			break
		}
	}
	return strings.TrimSpace(spaces.ReplaceAllString(strings.Join(parts, " "), " "))
}
