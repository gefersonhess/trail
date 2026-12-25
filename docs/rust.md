# Rust

`internal/lang/rust` is the Rust language. It reads declarations with
tree-sitter's Rust grammar, tells tests apart, and names rust-analyzer as its
language server. The walk, paths and the protocol are the same as for Go;
this document is about what is Rust-specific.

## Declarations and their ids

`Functions(file, src)` lists functions, methods, and structs, enums, unions,
traits, type aliases, constants and statics, at the top level and in inline
modules. Functions declared inside another function belong to it, as Go's
function literals do.

A Rust module is a file, not a folder, so an id is qualified by the file's
module path rather than its directory: `src/store.rs` is `src/store`, and
`src/review/mod.rs` is `src/review`, the same module as `src/review.rs`
would be. Inline modules, impl types and traits come after it, separated by
dots, as in Go's `Service.Create`, so peek's ranking works unchanged:

| Declaration | `id` | `short` | `kind` |
| --- | --- | --- | --- |
| `pub fn open()` in `engine/src/store.rs` | `rust:engine/src/store.open` | `open` | `function` |
| `fn push` in `impl<T> Store<T>` | `rust:engine/src/store.Store.push` | `Store.push` | `method` |
| `fn hunk` in `mod parse { }` in `engine/src/review/mod.rs` | `rust:engine/src/review.parse.hunk` | `parse.hunk` | `function` |
| `fn fmt` in `impl fmt::Display for Store` in `src/lib.rs` | `rust:src/lib.Store<fmt::Display>.fmt` | `Store.fmt` | `method` |
| `fn greet` with a body in `trait Named` | `rust:src/lib.Named.greet` | `Named.greet` | `method` |
| `fn set` under `#[cfg(windows)]` in `src/lib.rs` | `rust:src/lib.set@cfg(windows)` | `set` | `function` |
| `const LIMIT`, `static NAME` | `...store.LIMIT`, `...store.NAME` | | `const`, `var` |

A method in a trait impl has the trait in its id, as written, so one type's
`Display` and `Debug` `fmt` methods are two nodes; its `short` stays
`Store.fmt`. A trait method without a body is a signature, not code, and
isn't listed. An impl's type is found through references, pointers, generics
and paths: `impl Debug for &Store` and `impl<T> crate::store::Store<T>` are
both `Store`.

A file can declare one name several times, each under its own `#[cfg(...)]`, so
the `cfg` is part of the id, along with any on the module or impl around it. A
`cfg` about nothing but `test` isn't: `#[cfg(test)]` marks tests, and
`#[cfg(not(test))]` is in every build that ships.

`package` is the file's module name (`store`, `review`), or for `lib.rs` and
`main.rs` the crate's folder above `src/`, `crate` at the repository root.

## Tests

Rust tests usually live in the file they test, so a test is told per
declaration (`Test` on each function, and `test` on each node):

- a function with `#[test]`, `#[tokio::test]` or any `path::test`,
  `#[rstest]` or `#[test_case(...)]`
- anything in a module with `#[cfg(test)]` (but not `#[cfg(not(test))]`), or
  a module named `tests`
- anything in a test file: under a `tests/` folder, or named `tests.rs`,
  `*_test.rs` or `*_tests.rs` (`IsTest`, which also sets a file's `test`)

The walk keeps calls from tests out of the callers and reports them as the
path's `tests`, as for Go.

## The language server

Paths come from rust-analyzer ([ADR 0014](adr/0014-always-a-language-server.md)),
started on the exported head like gopls ([lsp.md](lsp.md)), and given the
same five minutes to load. It finds the crate from `Cargo.toml` at the root
of the repository or a folder below it. Without rust-analyzer on `PATH`, a
Rust change gets no paths and the review says why
([ADR 0033](adr/0033-a-language-fails-alone.md)); the diff, nodes, file diffs
and peek still work.

Without `runBuild`, rust-analyzer runs none of the repository's code: no build
scripts, procedural macros or `cargo check`, and the workspace lacks the files
that could start a program, such as `.cargo/config.toml`. Callers inside a
procedural macro's `call!(...)` or under a `cfg` that `build.rs` turns on are
then missing, and `incomplete` says so
([ADR 0035](adr/0035-rust-builds-need-run-build.md)).

## Testing it

- `internal/lang/rust`: the declarations, ids, kinds and lines above, test
  attributes and modules, test files, names after non-ASCII text, and a fuzz
  test that every range holds its name.
- `cmd/trail-server/rust_integration_test.go`, the binary with rust-analyzer:
  a crate whose feature branch changes a struct and the function using it.
  The answer's nodes, one path from `lib.create` with a `call` and two `use`
  edges, and the `#[cfg(test)]` test calling `create` kept as the path's
  test, not an entry point. It needs rust-analyzer on `PATH`; CI installs it
  with `rustup component add rust-analyzer rust-src`.
- `cmd/trail-server/rustbuild_integration_test.go`: a crate whose build script,
  macros and a stand-in `rustc` each leave a file behind when they run. None
  does without `runBuild`, with each of the files that could start one.
