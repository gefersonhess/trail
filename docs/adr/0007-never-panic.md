# Never panic

- Feature Name: `never_panic`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none
- Superseded by: [0012](0012-write-the-server-in-go.md), which keeps the session from crashing in Go

## Summary
[summary]: #summary

Our code never panics. Every way to panic is denied by lint outside tests, and failures are returned as errors. A panic inside a dependency still cannot take the server down, because each request runs in its own task.

## Motivation
[motivation]: #motivation

The server is long-running and serves several clients. A panic that ended the process would drop every client's work in progress. The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) caught panics per request with `catch_unwind` and kept serving, which avoided the crash but left the cause in place.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Write code that can fail as code that returns an error:

```rust
let Some(hunk) = hunks.get(index) else {
    return Err(Error::HunkOutOfRange { index });
};
```

`hunks[index]`, `.unwrap()` and `.expect(...)` fail the build:

```text
error: used `unwrap()` on a `Result` value
```

Tests may unwrap and index freely.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `[workspace.lints.clippy]` denies `unwrap_used`, `expect_used`, `panic`, `panic_in_result_fn`, `unreachable`, `todo`, `unimplemented`, `indexing_slicing`, `string_slice` and `get_unwrap`.
- `clippy.toml` allows them in tests.
- Each request runs in a tokio task; a panic from a dependency surfaces as a `JoinError` and is answered with -32603, internal error.

## Drawbacks
[drawbacks]: #drawbacks

- More error variants and more plumbing.
- A detected bug becomes an error that a caller might handle and carry on past, where a panic would have stopped it.
- The lints don't cover every panic: integer overflow in debug builds and failed allocations still can.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Panic on detected bugs** (Microsoft's M-PANIC-ON-BUG). Standard for most programs, but in a server every such panic either stops the process for all clients or has to be caught, which can leave shared state broken.
- **Deny `panic!` but only warn on `expect`** (Trail of Bits' rules). Leaves a common panic source open.

## Prior art
[prior-art]: #prior-art

- Trail of Bits' `rules/rust.md` denies panics by lint.
- Microsoft's Pragmatic Rust Guidelines take the opposite view for detected bugs; this server departs from them on purpose.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether to deny `arithmetic_side_effects`, or enable overflow checks in release builds.

## Future possibilities
[future-possibilities]: #future-possibilities

- Fuzzing the parsers and diffing with `cargo-fuzz` to find panics in dependencies.
