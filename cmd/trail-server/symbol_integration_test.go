//go:build integration

package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	symbolBase = `package shop

// Old counted things.
func Old(n int) int { return n }

func Use() int { return Old(1) }
`
	symbolHead = `package shop

import "strings"

// Count counts the words of s.
func Count(s string) int { return len(strings.Fields(s)) }

func Use() int { return Count("a b") }
`
	symbolWindows = `//go:build windows

package shop

func Tagged() int { return Count("") }
`
)

func symbolRepo(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	r.write(map[string]string{"go.mod": "module example.com/symbol\n\ngo 1.24\n", "shop.go": symbolBase})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"shop.go": symbolHead, "other.go": symbolWindows, "tagged.go": "//go:build never\n\n" + symbolHead})
	r.commit("feature")
	return r
}

type symbolPlace struct {
	Path    string   `json:"path"`
	Outside bool     `json:"outside"`
	Line    int      `json:"line"`
	Column  int      `json:"column"`
	Text    []string `json:"text"`
}

// symbolAt asks about the first name after before in src.
func symbolAt(id int, method, side, path, src, before, name string) string {
	at := strings.Index(src, before+name) + len(before)
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": map[string]any{
		"review": "r1", "side": side, "path": path,
		"line": strings.Count(src[:at], "\n") + 1, "column": at - strings.LastIndex(src[:at], "\n") - 1,
	}})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func openSymbols(t *testing.T, c *client, r *repo) {
	t.Helper()
	opened := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, opened.Error, "%+v", opened.Error)
}

func hoverText(t *testing.T, a answer) string {
	t.Helper()
	require.Nil(t, a.Error, "%+v", a.Error)
	var got struct {
		Text string `json:"text"`
	}
	require.NoError(t, json.Unmarshal(a.Result, &got))
	return got.Text
}

func places(t *testing.T, a answer) []symbolPlace {
	t.Helper()
	require.Nil(t, a.Error, "%+v", a.Error)
	var got struct {
		Places []symbolPlace `json:"places"`
	}
	require.NoError(t, json.Unmarshal(a.Result, &got))
	return got.Places
}

func TestReviewSymbols(t *testing.T) {
	t.Parallel()
	c := startClient(t)
	openSymbols(t, c, symbolRepo(t))

	t.Run("a name of the new code", func(t *testing.T) {
		text := hoverText(t, c.call(symbolAt(2, "review/hover", "head", "shop.go", symbolHead, "return ", "Count")))
		assert.Contains(t, text, "func Count(s string) int")
		assert.Contains(t, text, "Count counts the words of s.")

		found := places(t, c.call(symbolAt(3, "review/definition", "head", "shop.go", symbolHead, "return ", "Count")))
		assert.Equal(t, []symbolPlace{{Path: "shop.go", Line: 6, Column: 5}}, found)
	})
	t.Run("a name of a removed line, in the old version", func(t *testing.T) {
		text := hoverText(t, c.call(symbolAt(4, "review/hover", "base", "shop.go", symbolBase, "return ", "Old")))
		assert.Contains(t, text, "Old counted things.")

		found := places(t, c.call(symbolAt(5, "review/definition", "base", "shop.go", symbolBase, "return ", "Old")))
		assert.Equal(t, []symbolPlace{{Path: "shop.go", Line: 4, Column: 5}}, found)
	})
	t.Run("a name of the standard library comes with its file", func(t *testing.T) {
		found := places(t, c.call(symbolAt(6, "review/definition", "head", "shop.go", symbolHead, "strings.", "Fields")))
		require.Len(t, found, 1)
		assert.True(t, found[0].Outside)
		assert.True(t, strings.HasSuffix(found[0].Path, "strings/strings.go"), found[0].Path)
		require.Greater(t, len(found[0].Text), found[0].Line)
		assert.Contains(t, found[0].Text[found[0].Line-1], "func Fields(")
	})
	t.Run("a file for another system", func(t *testing.T) {
		text := hoverText(t, c.call(symbolAt(7, "review/hover", "head", "other.go", symbolWindows, "return ", "Count")))
		assert.Contains(t, text, "func Count(s string) int")
	})
	t.Run("a file whose tag is off says so", func(t *testing.T) {
		got := c.call(symbolAt(10, "review/hover", "head", "tagged.go", "//go:build never\n\n"+symbolHead, "return ", "Count"))
		require.NotNil(t, got.Error)
		assert.Equal(t, 1012, got.Error.Code)
		assert.Equal(t, "gopls doesn't read tagged.go: its build conditions leave it out", got.Error.Message)
	})
	t.Run("nothing to say about a keyword", func(t *testing.T) {
		assert.Empty(t, hoverText(t, c.call(symbolAt(8, "review/hover", "head", "shop.go", symbolHead, "", "package"))))
		assert.Empty(t, places(t, c.call(symbolAt(9, "review/definition", "head", "shop.go", symbolHead, "", "package"))))
	})
}

func TestReviewSymbols_Rust(t *testing.T) {
	t.Parallel()
	const before = "fn old(n: u32) -> u32 { n }\n\npub fn run() -> u32 { old(1) }\n"
	const after = "/// Doubles a number.\nfn twice(n: u32) -> u32 { n * 2 }\n\npub fn run() -> u32 { twice(1) }\n"
	r := newRepo(t)
	r.write(map[string]string{"Cargo.toml": "[package]\nname = \"symbol\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": before})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"src/lib.rs": after})
	r.commit("feature")
	c := startClient(t)
	openSymbols(t, c, r)

	text := hoverText(t, c.call(symbolAt(2, "review/hover", "head", "src/lib.rs", after, "-> u32 { ", "twice")))
	assert.Contains(t, text, "fn twice(n: u32) -> u32")
	assert.Contains(t, text, "Doubles a number.")
	assert.Equal(t, []symbolPlace{{Path: "src/lib.rs", Line: 2, Column: 3}},
		places(t, c.call(symbolAt(3, "review/definition", "head", "src/lib.rs", after, "-> u32 { ", "twice"))))
	assert.Equal(t, []symbolPlace{{Path: "src/lib.rs", Line: 1, Column: 3}},
		places(t, c.call(symbolAt(4, "review/definition", "base", "src/lib.rs", before, "-> u32 { ", "old"))))
}

func TestReviewSymbols_KeepsOtherFilesOfTheMachineToItself(t *testing.T) {
	t.Parallel()
	secret := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(secret, "go.mod"), []byte("module example.com/secret\n\ngo 1.24\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(secret, "secret.go"), []byte("package secret\n\nfunc Key() string { return \"hidden\" }\n"), 0o600))
	src := "package shop\n\nimport \"example.com/secret\"\n\nfunc Use() string { return secret.Key() }\n"
	r := newRepo(t)
	r.write(map[string]string{"go.mod": "module example.com/symbol\n\ngo 1.24\n", "shop.go": "package shop\n"})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{
		"go.mod":  fmt.Sprintf("module example.com/symbol\n\ngo 1.24\n\nrequire example.com/secret v0.0.0\n\nreplace example.com/secret => %s\n", secret),
		"shop.go": src,
	})
	r.commit("feature")
	c := startClient(t)
	openSymbols(t, c, r)

	found := places(t, c.call(symbolAt(2, "review/definition", "head", "shop.go", src, "secret.", "Key")))

	assert.Equal(t, []symbolPlace{{Path: "secret.go", Outside: true, Line: 3, Column: 5}}, found)
}

func TestReviewSymbols_DoNotWaitForTheCallPaths(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	self, err := os.Executable()
	require.NoError(t, err)
	require.NoError(t, os.Symlink(self, filepath.Join(bin, slowServer)))
	c := startClient(t, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r := newRepo(t)
	r.write(map[string]string{"go.mod": "module example.com/symbol\n\ngo 1.24\n"})
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	src := "package shop\n\nfunc A() {}\n\nfunc B() {}\n\nfunc C() {}\n\nfunc D() {}\n"
	r.write(map[string]string{"shop.go": src})
	r.commit("feature")
	openSymbols(t, c, r)

	text := hoverText(t, c.call(symbolAt(2, "review/hover", "head", "shop.go", src, "func ", "A")))

	assert.Equal(t, "from the running server", text)
	assert.NotContains(t, methods(c.notes), "review/paths", "the walk was still going")
	assert.Contains(t, methods(c.until("review/paths")), "review/paths")
}

func TestReviewSymbols_Errors(t *testing.T) {
	t.Parallel()
	c := startClient(t, pathWith(t, "git"))
	openSymbols(t, c, symbolRepo(t))

	t.Run("without the language server", func(t *testing.T) {
		got := c.call(symbolAt(2, "review/hover", "head", "shop.go", symbolHead, "return ", "Count"))
		require.NotNil(t, got.Error)
		assert.Equal(t, 1012, got.Error.Code)
		assert.Contains(t, got.Error.Message, `"gopls": executable file not found`)
	})
	t.Run("a file of no language", func(t *testing.T) {
		got := c.call(symbolAt(3, "review/definition", "head", "go.mod", "module", "", "module"))
		require.NotNil(t, got.Error)
		assert.Equal(t, -32602, got.Error.Code)
	})
	t.Run("a line before the first", func(t *testing.T) {
		got := c.call(`{"jsonrpc":"2.0","id":4,"method":"review/hover","params":{"review":"r1","side":"head","path":"shop.go","line":0,"column":0}}`)
		require.NotNil(t, got.Error)
		assert.Equal(t, -32602, got.Error.Code)
	})
}
