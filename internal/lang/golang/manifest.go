package golang

import (
	"path"
	"strings"
)

func (Language) IsManifest(file string) bool {
	return path.Base(file) == "go.mod"
}

// Dependencies reads a go.mod's require directives, single and in blocks.
func (Language) Dependencies(src []byte) map[string]string {
	out := map[string]string{}
	block := false
	for _, line := range strings.Split(string(src), "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case block && fields[0] == ")":
			block = false
		case block && len(fields) >= 2:
			out[fields[0]] = fields[1]
		case fields[0] == "require" && len(fields) >= 2 && fields[1] == "(":
			block = true
		case fields[0] == "require" && len(fields) >= 3:
			out[fields[1]] = fields[2]
		}
	}
	return out
}
