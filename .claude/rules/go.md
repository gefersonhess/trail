---
paths:
  - "**/*.go"
  - "go.mod"
  - "go.sum"
---

# Go conventions for trail

Sources: Effective Go, the Go Code Review Comments, Uber's Go style guide and
the go-dev, go-safety, go-concurrency, go-testing and go-wiring skills.
`.golangci.yml`, nilaway and `scripts/check` enforce what they can; these are
the rest.

## Types

- Named types over primitives: `NodeID`, `HunkID`, `Commit`, `Line`, never a
  bare `string` or `int` for them.
- A named type with constants for states, not boolean flags. With `iota`,
  the zero value is an explicit unset state, never a real one. Switch over it
  without a `default` case, so `exhaustive` flags every switch a new state must
  reach.
- Make the zero value useful, or unexported so it can't be built wrong.
- Types in `internal/protocol` are the public contract: renaming or removing a
  field is a protocol change.

## Errors and panics

- Return errors; wrap with `%w` and say what was being done:
  `fmt.Errorf("reading tree: %w", err)`. Lowercase, no "failed", and no
  values in the message; put those in the log line.
- Log or return an error, never both.
- Sentinel errors only when a caller branches on them; unexported otherwise.
- No panics in our code (`panic` is denied). A broken invariant is an error
  with a message that says what was expected.
- Never discard an error; handle it or return it. Never return a typed nil
  pointer as an `error`.
- Check the length before indexing a slice and `ok` before using a map value
  or a type assertion.

## Concurrency

- Start goroutines only through `guard.Go` (enforced). Every goroutine has an
  owner that waits for it; call `Add` before the goroutine starts, which
  `guard.Go` does.
- Channels are unbuffered unless a measurement says otherwise. A send that can
  outlive its receiver also selects on a done channel.
- Pass `context.Context` as the first parameter of anything that blocks or
  runs long, and stop when it is done.
- Share by communicating: one goroutine owns a resource and others send it
  messages. A mutex is fine for a small struct; never hold one across a
  channel operation or a call that blocks.
- The sender closes a channel, never the receiver.

## Style

- Early returns; keep the happy path unindented.
- Short names, scoped to their use; don't repeat the package name
  (`protocol.Version`, not `protocol.ProtocolVersion`).
- Doc comments only where the name and signature don't say it all.
- Compile-time checks for the interfaces a type must satisfy:
  `var _ json.Marshaler = ID{}`.
- Accept interfaces, return concrete types. Define an interface where it is
  used, and only when there are two implementations or a test needs one.
- Named constants for limits and timeouts, with a comment saying why the value.

## Structure

- No mutable package-level state: pass dependencies in, so tests can replace
  them. A package-level `var` only for a value that never changes.
- Parsing and diffing take `[]byte` or an `io.Reader`, not paths; I/O stays at
  the edges.
- Package docs describe what the package is now, not how it got there.
- Export only what another package uses. Never export for a test.

## Logging

- `log/slog` with named attributes and dot-separated messages:
  `log.Info("impact.walked", "review", id, "changes", n)`.
- Get the logger with `logging.From(ctx)`; add request attributes with
  `logging.With(ctx, log.With(...))`. Never store a logger in a struct.
- Never log file contents or tokens.

## Tests

- Black-box only: exported APIs from `package foo_test`, or the binary. Never
  `package foo` in a test file.
- Table-driven with a `name` per case, each a `t.Run` subtest with
  `t.Parallel()`.
- testify: `require` when the test can't go on, `assert` otherwise.
- `goleak.VerifyTestMain` in every package that starts goroutines.
- Mock only at system boundaries, with hand-written stubs.
- Tests that run git or another program go in `*_integration_test.go` with
  `//go:build integration`; `scripts/check` runs them.
- Fuzz tests (`go test -fuzz`) for diff parsing, hunk ids and other pure
  transformations. Commit the corpus entries a fuzz run finds.
- No tests that restate constants or mirror the implementation.
