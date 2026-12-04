---
paths:
  - "**/*.go"
  - "go.mod"
  - "go.sum"
---

# Go conventions for trail

Sources: Effective Go, the Go Code Review Comments and Uber's Go style guide.
`.golangci.yml`, nilaway and `scripts/check` enforce what they can; these are
the rest.

## Types

- Named types over primitives: `NodeID`, `HunkID`, `Commit`, `Line`, never a
  bare `string` or `int` for them.
- A named type with constants for states, not boolean flags. Switch over it
  without a `default` case, so `exhaustive` flags every switch a new state must
  reach.
- Make the zero value useful, or unexported so it can't be built wrong.
- Types in `internal/protocol` are the public contract: renaming or removing a
  field is a protocol change.

## Errors and panics

- Return errors; wrap with `%w` and say what was being done:
  `fmt.Errorf("read tree %s: %w", commit, err)`.
- No panics in our code (`panic` is denied). A broken invariant is an error
  with a message that says what was expected.
- Never discard an error; handle it or return it. Never return a typed nil
  pointer as an `error`.
- Check the length before indexing a slice and `ok` before using a map value
  or a type assertion.

## Concurrency

- Start goroutines only through `spawn` (enforced). Every goroutine has an
  owner that waits for it.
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
- Never log file contents or tokens.

## Tests

- Black-box through exported APIs (`package foo_test`) or the binary;
  mock only at system boundaries.
- Fuzz tests (`go test -fuzz`) for diff parsing, hunk ids and other pure
  transformations. Commit the corpus entries a fuzz run finds.
- No tests that restate constants or mirror the implementation.
