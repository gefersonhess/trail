---
paths:
  - "**/*.rs"
  - "**/Cargo.toml"
  - "Cargo.lock"
---

# Rust conventions for trail

Sources: Trail of Bits `rules/rust.md` and Microsoft's Pragmatic Rust
Guidelines. The lints in the workspace `Cargo.toml` enforce what they can;
these are the rest.

## Types

- Newtypes over primitives: `NodeId`, `HunkId`, `Commit`, `Line`, never bare
  `String` or `u32` for them.
- Enums for states, not boolean flags.
- Exhaustive `match`: no `_` arm over our own enums, explicit fields over `..`,
  so adding a variant breaks every place that must handle it.
- Every public type implements `Debug`.
- Types in `trail-protocol` are the public contract: renaming or removing a
  field is a protocol change.

## Errors and panics

- Library crates return `thiserror` errors; `trail-server` maps each kind to a
  protocol error code.
- No panics in our code (enforced). A broken invariant becomes an error variant
  with a message that says what was expected.
- Never discard a `Result`; handle it or return it.

## Style

- `let ... else` for early returns; keep the happy path unindented.
- Prefer `for` loops with clear accumulators over long iterator chains.
- Shadow through transformations (`let path = path.canonicalize()?`), no
  `raw_x` / `x2` names.
- Free functions for computation; associated functions for construction.
- Short names, at most two words, without repeating the module's name.
- Named constants for limits and timeouts, with a comment saying why the value.

## Structure

- No statics or global state: pass dependencies in, so tests can replace them.
- Parsing and diffing take bytes or `impl Read`, not paths; I/O stays at the edges.
- Module docs (`//!`) describe what the module is now, not how it got there.
- One item reachable through one path; no re-export chains.

## Logging

- `tracing` events with named fields and dot-separated names:
  `tracing::info!(review = %id, changes = n, "impact.walked")`.
- Never log file contents or tokens.

## Tests

- Black-box through public interfaces; mock only at system boundaries.
- `proptest` for diff parsing, hunk ids and other pure transformations.
- No tests that restate constants or mirror the implementation.
