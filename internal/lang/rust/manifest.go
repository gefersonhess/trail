package rust

import (
	"path"
	"regexp"
	"strings"
)

func (Language) IsManifest(file string) bool {
	return path.Base(file) == "Cargo.toml"
}

var cargoTable = regexp.MustCompile(`^\[(?:target\.[^\]]+\.)?((?:dev-|build-)?dependencies)\]$`)

// Dependencies reads a Cargo.toml's dependency tables: name = "version"
// or name = { version = ... }, keyed by table so a dev dependency is told
// apart.
func (Language) Dependencies(src []byte) map[string]string {
	out := map[string]string{}
	table := ""
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			table = ""
			if m := cargoTable.FindStringSubmatch(t); m != nil {
				table = m[1]
			}
			continue
		}
		if table == "" || t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		name, value, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(name)
		if table != "dependencies" {
			key += " (" + table + ")"
		}
		out[key] = strings.Trim(strings.TrimSpace(value), `"`)
	}
	return out
}
