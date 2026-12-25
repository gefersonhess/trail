package rust_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gefersonhess/trail/internal/core"
	"github.com/gefersonhess/trail/internal/lang/rust"
)

func TestLanguage(t *testing.T) {
	t.Parallel()
	var lang rust.Language

	assert.Equal(t, "rust", lang.ID())
	assert.True(t, lang.Matches("engine/src/review.rs"))
	assert.False(t, lang.Matches("engine/Cargo.toml"))
	assert.Equal(t, "rust-analyzer", lang.Server().Command)
}

func TestIsTest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file string
		want bool
	}{
		{file: "engine/tests/serve.rs", want: true},
		{file: "engine/src/review/tests.rs", want: true},
		{file: "engine/src/review_test.rs", want: true},
		{file: "engine/src/review_tests.rs", want: true},
		{file: "engine/src/review.rs", want: false},
		{file: "engine/src/latest.rs", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, rust.Language{}.IsTest(tt.file))
		})
	}
}

// fn is a want with the fields a test checks; NameAt is checked apart.
type fn struct {
	ID      core.NodeID
	Short   string
	Package string
	Kind    core.Kind
	Start   core.Line
	End     core.Line
	Test    bool
}

func functions(t *testing.T, file, src string) []fn {
	t.Helper()
	got, err := rust.Language{}.Functions(file, []byte(src))
	require.NoError(t, err)
	out := []fn{}
	for _, f := range got {
		out = append(out, fn{ID: f.ID, Short: f.Short, Package: f.Package, Kind: f.Kind, Start: f.Start, End: f.End, Test: f.Test})
	}
	return out
}

func TestFunctions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		src  string
		want []fn
	}{
		{
			name: "functions, methods and declarations, qualified by the file's module",
			file: "engine/src/store.rs",
			src: `pub struct Store<T> {
    items: Vec<T>,
}

pub enum Mode { Fast, Slow }

const LIMIT: usize = 10;
static NAME: &str = "store";
type Items = Vec<u8>;

pub fn open() -> Store<u8> {
    Store { items: vec![] }
}

impl<T> Store<T> {
    pub fn push(&mut self, v: T) {
        self.items.push(v);
    }
}
`,
			want: []fn{
				{ID: "rust:engine/src/store.Store", Short: "Store", Package: "store", Kind: core.KindType, Start: 1, End: 3},
				{ID: "rust:engine/src/store.Mode", Short: "Mode", Package: "store", Kind: core.KindType, Start: 5, End: 5},
				{ID: "rust:engine/src/store.LIMIT", Short: "LIMIT", Package: "store", Kind: core.KindConst, Start: 7, End: 7},
				{ID: "rust:engine/src/store.NAME", Short: "NAME", Package: "store", Kind: core.KindVar, Start: 8, End: 8},
				{ID: "rust:engine/src/store.Items", Short: "Items", Package: "store", Kind: core.KindType, Start: 9, End: 9},
				{ID: "rust:engine/src/store.open", Short: "open", Package: "store", Kind: core.KindFunction, Start: 11, End: 13},
				{ID: "rust:engine/src/store.Store.push", Short: "Store.push", Package: "store", Kind: core.KindMethod, Start: 16, End: 18},
			},
		},
		{
			name: "two trait impls of one method stay distinct, and a trait's default methods count",
			file: "src/lib.rs",
			src: `use std::fmt;

pub trait Named {
    fn name(&self) -> String;
    fn greet(&self) -> String { format!("hi {}", self.name()) }
}

impl fmt::Display for Store {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result { Ok(()) }
}

impl fmt::Debug for &Store {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result { Ok(()) }
}
`,
			want: []fn{
				{ID: "rust:src/lib.Named", Short: "Named", Package: "crate", Kind: core.KindType, Start: 3, End: 6},
				{ID: "rust:src/lib.Named.greet", Short: "Named.greet", Package: "crate", Kind: core.KindMethod, Start: 5, End: 5},
				{ID: "rust:src/lib.Store<fmt::Display>.fmt", Short: "Store.fmt", Package: "crate", Kind: core.KindMethod, Start: 9, End: 9},
				{ID: "rust:src/lib.Store<fmt::Debug>.fmt", Short: "Store.fmt", Package: "crate", Kind: core.KindMethod, Start: 13, End: 13},
			},
		},
		{
			name: "inline modules qualify, and tests are told by attributes",
			file: "engine/src/review/mod.rs",
			src: `fn build() {}

mod parse {
    pub fn hunk() {}
}

#[test]
fn builds() { build() }

#[cfg(test)]
mod checks {
    fn helper() {}

    #[tokio::test]
    async fn parses() { helper() }
}

#[cfg(not(test))]
fn real() {}
`,
			want: []fn{
				{ID: "rust:engine/src/review.build", Short: "build", Package: "review", Kind: core.KindFunction, Start: 1, End: 1},
				{ID: "rust:engine/src/review.parse.hunk", Short: "parse.hunk", Package: "review", Kind: core.KindFunction, Start: 4, End: 4},
				{ID: "rust:engine/src/review.builds", Short: "builds", Package: "review", Kind: core.KindFunction, Start: 8, End: 8, Test: true},
				{ID: "rust:engine/src/review.checks.helper", Short: "checks.helper", Package: "review", Kind: core.KindFunction, Start: 12, End: 12, Test: true},
				{ID: "rust:engine/src/review.checks.parses", Short: "checks.parses", Package: "review", Kind: core.KindFunction, Start: 15, End: 15, Test: true},
				{ID: "rust:engine/src/review.real", Short: "real", Package: "review", Kind: core.KindFunction, Start: 19, End: 19},
			},
		},
		{
			name: "everything in a test file is a test, and a main.rs at the root is the crate",
			file: "tests/serve.rs",
			src:  "fn starts() {}\n",
			want: []fn{{ID: "rust:tests/serve.starts", Short: "starts", Package: "serve", Kind: core.KindFunction, Start: 1, End: 1, Test: true}},
		},
		{
			name: "an impl's type is found through paths and generics",
			file: "src/len.rs",
			src:  "impl<T> crate::store::Store<T> {\n    fn len(&self) -> usize { 0 }\n}\n",
			want: []fn{{ID: "rust:src/len.Store.len", Short: "Store.len", Package: "len", Kind: core.KindMethod, Start: 2, End: 2}},
		},
		{
			name: "functions inside functions belong to the outer one",
			file: "src/main.rs",
			src:  "fn main() {\n    fn inner() {}\n    inner();\n}\n",
			want: []fn{{ID: "rust:src/main.main", Short: "main", Package: "crate", Kind: core.KindFunction, Start: 1, End: 4}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, functions(t, tt.file, tt.src))
		})
	}
}

func TestFunctions_BuildConditions(t *testing.T) {
	t.Parallel()
	src := `#[cfg(unix)]
fn set() {}

#[cfg(windows)]
fn set() {}

#[cfg(feature = "fast")]
mod quick {
    #[cfg(unix)]
    fn go() {}
}

#[cfg(windows)]
impl Store {
    fn open() {}
}

#[cfg(not(test))]
fn real() {}

fn plain() {}

#[cfg(all(test, windows))]
mod checks {
    fn helper() {}
}
`
	got, err := rust.Language{}.Functions("src/lib.rs", []byte(src))
	require.NoError(t, err)
	conditions := map[core.NodeID]string{}
	for _, f := range got {
		conditions[f.ID] = f.Condition
		assert.Equal(t, f.Short == "checks.helper", f.Test, f.Short)
	}

	assert.Equal(t, map[core.NodeID]string{
		"rust:src/lib.set@cfg(unix)":                            "unix",
		"rust:src/lib.set@cfg(windows)":                         "windows",
		`rust:src/lib.quick.go@cfg(feature = "fast")@cfg(unix)`: `feature = "fast" && unix`,
		"rust:src/lib.Store.open@cfg(windows)":                  "windows",
		"rust:src/lib.real":                                     "",
		"rust:src/lib.plain":                                    "",
		"rust:src/lib.checks.helper@cfg(all(test, windows))":    "all(test, windows)",
	}, conditions)
}

func TestFunctions_PublicAPI(t *testing.T) {
	t.Parallel()
	src := `/// Opens.
#[inline]
pub fn open(
    name: &str,
) -> Store {
    Store
}

pub(crate) fn inside() {}

#[derive(Debug)] pub struct Store;

fn hidden() {}
`
	type api struct {
		short     string
		public    bool
		signature string
	}

	functions, err := rust.Language{}.Functions("src/lib.rs", []byte(src))

	require.NoError(t, err)
	got := []api{}
	for _, fn := range functions {
		got = append(got, api{fn.Short, fn.Public, fn.Signature})
	}
	assert.Equal(t, []api{
		{"open", true, "pub fn open( name: &str, ) -> Store"},
		{"inside", false, "pub(crate) fn inside()"},
		{"Store", true, "pub struct Store;"},
		{"hidden", false, "fn hidden()"},
	}, got)
}

func TestDependencies(t *testing.T) {
	t.Parallel()
	src := "[package]\nname = \"x\"\n\n[dependencies]\nserde = \"1\"\n# a note\n\n[dev-dependencies]\ninsta = \"1.40\"\n"

	assert.True(t, rust.Language{}.IsManifest("engine/Cargo.toml"))
	assert.False(t, rust.Language{}.IsManifest("Cargo.lock"))
	assert.Equal(t, map[string]string{"serde": "1", "insta (dev-dependencies)": "1.40"}, rust.Language{}.Dependencies([]byte(src)))
}

func TestFunctions_NameAt(t *testing.T) {
	t.Parallel()
	src := "struct Café;\n\nimpl Café {\n    fn brew(&self) {}\n}\n"

	got, err := rust.Language{}.Functions("src/cafe.rs", []byte(src))

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, core.Position{Line: 1, Column: len("struct ")}, got[0].NameAt)
	assert.Equal(t, core.Position{Line: 4, Column: len("    fn ")}, got[1].NameAt)
}

func FuzzFunctions(f *testing.F) {
	f.Add("fn a() {}\nimpl<T> S<T> { fn b(&self) {} }\n#[cfg(test)] mod t { #[test] fn c() {} }\n")
	f.Add("impl X for { fn")
	f.Fuzz(func(t *testing.T, src string) {
		functions, err := rust.Language{}.Functions("src/a.rs", []byte(src))
		if err != nil {
			return
		}
		for _, fn := range functions {
			if fn.Start < 1 || fn.End < fn.Start || fn.NameAt.Line < fn.Start || fn.NameAt.Line > fn.End {
				t.Fatalf("bad range %+v", fn)
			}
		}
	})
}
