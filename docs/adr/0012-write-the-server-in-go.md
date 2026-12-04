# Write the server in Go

- Feature Name: `go_server`
- Start Date: 2026-12-04
- RFC PR: [gefersonhess/trail-server#4](https://github.com/gefersonhess/trail-server/pull/4)
- Tracking Issue: none
- Supersedes: [0006](0006-tokio-and-actors.md), [0007](0007-never-panic.md)
- Replaces the Rust mechanisms in: [0002](0002-ports-and-adapters-in-seven-crates.md), [0008](0008-languages-compiled-in.md)

## Summary
[summary]: #summary

The server is written in Go, not Rust. The architecture stays: one server for many clients, ports and adapters with enforced import direction, an actor per language server, a session that never crashes, and languages compiled in. What changes is how each of those is built and enforced, and this RFC says how.

## Motivation
[motivation]: #motivation

Agents write most of the code, and the owner reviews every pull request. Review is the only check on design: whether code sits in the right layer, whether a module owns what it should. Lints and the compiler don't catch those mistakes.

The owner reads Go fluently and Rust with gaps. In Rust, the check that matters most would be the weakest one. Nothing beyond the scaffold has merged yet, so switching now costs one small pull request of code.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Where code goes:

| You are changing | Package |
| --- | --- |
| What a hunk, node or path is, the impact walk, path layout | `internal/core` |
| A message clients see | `internal/protocol` |
| Reading commits, trees, file contents | `internal/git` |
| Starting or talking to any language server | `internal/lsp` |
| Anything specific to one language | `internal/lang/<language>`, such as `internal/lang/golang` |
| Transports, sessions, wiring, error codes | `internal/server` |

`cmd/trail-server` only builds the server and runs it.

Each request runs in its own goroutine with a `context.Context`. `$/cancelRequest` cancels that context, and code that runs for long checks it.

A language server is owned by one goroutine. Everyone else holds a handle and sends it messages:

```go
calls, err := lsp.IncomingCalls(ctx, item)
```

Behind the handle, the owning goroutine reads requests from a channel in order and answers each on its own reply channel. It is the only owner, so there are no locks around the process.

Code that can fail returns an error. It doesn't panic:

```go
if index < 0 || index >= len(hunks) {
	return Hunk{}, fmt.Errorf("hunk %d of %d: %w", index, len(hunks), ErrHunkOutOfRange)
}
```

Never start a goroutine with a bare `go` statement. Use the server's helper, which recovers a panic and reports it as an error.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

Layout and direction:

- One module, `github.com/gefersonhess/trail-server`. Everything lives under `internal/`, so no other program can import it. `docs/protocol.md` is the contract for clients; no Go package is.
- The Go compiler rejects import cycles between any two packages.
- golangci-lint's `depguard` enforces direction. `internal/core` and `internal/protocol` import no trail package. `internal/git`, `internal/lsp` and `internal/lang/...` import `internal/core` only. Only `internal/server` and `cmd/trail-server` import everything.

Concurrency:

- The standard library only: goroutines, channels, `context`, `sync`.
- `scripts/check` runs the tests with `-race`.

Never crash a session:

- Every goroutine the server starts goes through one helper that recovers a panic. In a request goroutine, the panic is answered with -32603 and the session goes on.
- golangci-lint runs `errcheck`, `exhaustive`, `forcetypeassert` and `forbidigo`. `forbidigo` rejects `panic`, `log.Fatal`, `os.Exit` and `fmt.Print*` outside tests and `cmd/trail-server`, so stdout carries protocol messages only.
- `nilaway` runs in `scripts/check` to catch nil dereferences.
- Parsers and diffing get fuzz tests (`go test -fuzz`).

Errors and logging:

- Packages return wrapped errors with sentinel or typed errors. `internal/server` maps them to protocol error codes with `errors.Is` and `errors.As`.
- Logging uses `log/slog`, written to stderr.

Languages:

- Each `internal/lang/<language>` package implements core's `Language` interface. `internal/server` registers it, behind a build tag so a build can leave it out. A default build includes every language.
- Parsing uses the official tree-sitter Go bindings, which need cgo.

Dependencies:

- `govulncheck` runs in `scripts/check` and CI.

## Drawbacks
[drawbacks]: #drawbacks

- **Panics are found at runtime, not at build time.** A nil map write, an index out of range or a send on a closed channel all panic. Lints catch some cases and the recover helper catches the rest, but a goroutine started without the helper takes the whole process down. That rule is checked in review.
- **No sum types.** Protocol states become constants checked by the `exhaustive` lint, which is weaker than a Rust `match`.
- **Data races are found by `-race` in tests**, and only on paths the tests run. The Rust compiler rejected them outright.
- **cgo for tree-sitter.** Builds need a C compiler, and cross-compiling needs one per target.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Stay with Rust.** Stronger guarantees: no nil, exhaustive enums, panics denied by lint, races rejected by the compiler. But those guarantees cover memory and control flow, and review covers design. A reviewer who can't read the code confidently leaves design unchecked.
- **Stay with Rust and learn it through the reviews.** Possible, but every pull request would carry that learning cost, and design mistakes would slip through until then.

## Prior art
[prior-art]: #prior-art

- gopls is a long-running Go language server that serves JSON-RPC, runs each request with a cancellable context and keeps working while requests fail.
- The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) was Rust. Its lessons are in 0002, 0006 and 0007 and apply here as well.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- How to check dependency licenses, which `cargo deny` did.
- Whether to use a JSON-RPC library or keep the small hand-written loop.

## Future possibilities
[future-possibilities]: #future-possibilities

- Running the fuzz tests in CI on a schedule.
