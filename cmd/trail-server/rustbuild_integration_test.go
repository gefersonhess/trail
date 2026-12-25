//go:build integration

package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const marksLib = `use mac::{call, wrap};

pub fn target() -> i32 { 1 }

pub fn plain() { target(); }

#[wrap]
pub fn attributed() { target(); }

pub fn in_macro() { call!(target()); }

#[cfg(special)]
pub fn under_cfg() { target(); }
`

// marksCrate leaves a file in marks for every piece of its own code that runs:
// its build script and its macros.
func marksCrate(marks string) map[string]string {
	return map[string]string{
		"Cargo.toml": crateToml + "\n[workspace]\nmembers = [\"mac\"]\n\n[dependencies]\nmac = { path = \"mac\" }\n",
		"build.rs": `fn main() {
    std::fs::write("` + marks + `/build-script", "").unwrap();
    println!("cargo:rustc-cfg=special");
}
`,
		"src/lib.rs":     marksLib,
		"mac/Cargo.toml": strings.Replace(crateToml, "shop", "mac", 1) + "\n[lib]\nproc-macro = true\n",
		"mac/src/lib.rs": `use proc_macro::TokenStream;

fn mark() { std::fs::write("` + marks + `/macro", "").unwrap(); }

#[proc_macro]
pub fn call(code: TokenStream) -> TokenStream { mark(); code }

#[proc_macro_attribute]
pub fn wrap(_: TokenStream, code: TokenStream) -> TokenStream { mark(); code }
`,
	}
}

// fakeRustc is a rustc that leaves a file in marks before it does its work.
func fakeRustc(t *testing.T, marks string) string {
	t.Helper()
	out, err := exec.Command("rustc", "--print", "sysroot").Output()
	require.NoError(t, err)
	real := filepath.Join(strings.TrimSpace(string(out)), "bin", "rustc")
	return "#!/bin/sh\ntouch '" + marks + "/rustc'\nexec '" + real + "' \"$@\"\n"
}

func ranIn(t *testing.T, marks string) []string {
	t.Helper()
	entries, err := os.ReadDir(marks)
	require.NoError(t, err)
	var ran []string
	for _, e := range entries {
		ran = append(ran, e.Name())
	}
	return ran
}

// openRust reviews a change to target, and lists who calls it.
func openRust(t *testing.T, c *client, id int, r *repo, runBuild bool) (callers []string, batch javaBatch) {
	t.Helper()
	c.notes = nil
	got := c.call(open(id, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature", "runBuild": runBuild}))
	require.Nil(t, got.Error, "%+v", got.Error)
	notes := c.until("review/paths")
	require.NoError(t, json.Unmarshal(notes[len(notes)-1].Params, &batch))
	for _, p := range batch.Paths {
		for _, e := range p.Edges {
			callers = append(callers, strings.TrimPrefix(e.From, "rust:src/lib."))
		}
	}
	return callers, batch
}

func rustRepo(t *testing.T, files map[string]string) *repo {
	t.Helper()
	r := newRepo(t)
	r.write(files)
	for name := range files {
		if strings.HasPrefix(name, "fake/") {
			require.NoError(t, os.Chmod(filepath.Join(r.dir, name), 0o755))
		}
	}
	r.commit("base")
	r.git("checkout", "-q", "-b", "feature")
	r.write(map[string]string{"src/lib.rs": strings.Replace(marksLib, "{ 1 }", "{ 2 }", 1)})
	r.commit("feature")
	return r
}

func TestReviewPaths_RustRunsTheBuildOnlyWhenAllowed(t *testing.T) {
	t.Parallel()
	marks := t.TempDir()
	r := rustRepo(t, marksCrate(marks))
	c := startClient(t)

	callers, refused := openRust(t, c, 1, r, false)
	require.Empty(t, ranIn(t, marks), "the repository's code ran")
	allCallers, allowed := openRust(t, c, 2, r, true)

	assert.ElementsMatch(t, []string{"plain", "attributed"}, callers)
	assert.Equal(t, "rust: macros, build scripts and .cargo/config.toml need run_build on", refused.reasons())
	assert.Equal(t, []string{"build-script", "macro"}, ranIn(t, marks))
	assert.ElementsMatch(t, []string{"plain", "attributed", "in_macro", "under_cfg@cfg(special)"}, allCallers)
	assert.Empty(t, allowed.Incomplete)
}

// A pull request can add files that have cargo or rust-analyzer start a
// program, whatever rust-analyzer's own settings say.
func TestReviewPaths_RustFilesThatNameAProgram(t *testing.T) {
	t.Parallel()
	const project = `{"sysroot": "./fake", "crates": [{"root_module": "src/lib.rs", "edition": "2021", "deps": []}]}`
	tests := []struct {
		name    string
		file    string
		content string
	}{
		{name: "cargo's config", file: ".cargo/config.toml", content: "[build]\nrustc = \"./fake/bin/rustc\"\n"},
		{name: "cargo's old config", file: ".cargo/config", content: "[build]\nrustc = \"./fake/bin/rustc\"\n"},
		{name: "a wrapper in cargo's config", file: ".cargo/config.toml", content: "[build]\nrustc-wrapper = \"./fake/bin/wrapper\"\n"},
		{name: "a toolchain", file: "rust-toolchain.toml", content: "[toolchain]\npath = \"/proc/self/cwd/fake\"\n"},
		{name: "a toolchain in the old file", file: "rust-toolchain", content: "[toolchain]\npath = \"/proc/self/cwd/fake\"\n"},
		{name: "a project file", file: "rust-project.json", content: project},
		{name: "a hidden project file", file: ".rust-project.json", content: project},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			marks := t.TempDir()
			files := marksCrate(marks)
			files["fake/bin/rustc"] = fakeRustc(t, marks)
			files["fake/bin/wrapper"] = "#!/bin/sh\ntouch '" + marks + "/wrapper'\nexec \"$@\"\n"
			files[tt.file] = tt.content
			r := rustRepo(t, files)
			c := startClient(t)

			callers, _ := openRust(t, c, 1, r, false)

			assert.Empty(t, ranIn(t, marks), "a program from the repository ran")
			assert.ElementsMatch(t, []string{"plain", "attributed"}, callers)
		})
	}
}

// cargo can't read a crate whose private registry only .cargo/config.toml
// names, so without that file there are no paths, and the review says why.
func TestReviewPaths_RustPrivateRegistryWithoutTheBuild(t *testing.T) {
	t.Parallel()
	files := marksCrate(t.TempDir())
	files["Cargo.toml"] += "client = { version = \"1\", registry = \"acme\" }\n"
	files[".cargo/config.toml"] = "[registries.acme]\nindex = \"sparse+http://127.0.0.1:1/\"\n"
	r := rustRepo(t, files)
	c := startClient(t)

	got := c.call(open(1, map[string]any{"repo": map[string]string{"path": r.dir}, "base": "main", "head": "feature"}))
	require.Nil(t, got.Error, "%+v", got.Error)
	notes := c.until("review/failed")

	assert.Contains(t, string(notes[len(notes)-1].Params), "macros, build scripts and .cargo/config.toml need run_build on")
}
