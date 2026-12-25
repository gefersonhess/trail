package golang

import (
	"bytes"
	"go/build"
	"go/build/constraint"
	"io"
	"path"
	"strings"
)

// condition is what a build needs to have file in it: its //go:build line and
// the system and architecture its name ends in, such as _linux_arm64.go. It is
// empty when every build has it.
func condition(file string, src []byte) string {
	var needs []string
	for line := range bytes.Lines(src) {
		text := strings.TrimSpace(string(line))
		if strings.HasPrefix(text, "package ") {
			break
		}
		if !constraint.IsGoBuild(text) {
			continue
		}
		if expr, err := constraint.Parse(text); err == nil {
			needs = append(needs, expr.String())
		}
		break
	}
	name := strings.TrimSuffix(strings.TrimSuffix(path.Base(file), ".go"), "_test")
	parts := strings.Split(name, "_")[1:]
	if n := len(parts); n >= 2 && isPlatform(parts[n-1]) && isPlatform(parts[n-2]) {
		needs = append(needs, parts[n-2], parts[n-1])
	} else if n >= 1 && isPlatform(parts[n-1]) {
		needs = append(needs, parts[n-1])
	}
	if len(needs) > 1 && strings.Contains(needs[0], "||") {
		needs[0] = "(" + needs[0] + ")"
	}
	return strings.Join(needs, " && ")
}

// isPlatform asks go/build, which keeps the list of systems and architectures
// to itself: for a system that doesn't exist, it leaves out exactly the files
// whose name ends in one that does.
func isPlatform(word string) bool {
	nowhere := build.Context{GOOS: "nowhere", GOARCH: "nowhere", Compiler: "gc", OpenFile: func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("package p\n")), nil
	}}
	matched, err := nowhere.MatchFile("", "x_"+word+".go")
	return err == nil && !matched
}
