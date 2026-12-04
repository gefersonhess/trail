# tokio, with an actor per language server

- Feature Name: `tokio_actors`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none
- Superseded by: [0012](0012-write-the-server-in-go.md), which keeps an actor per language server in Go

## Summary
[summary]: #summary

The server runs on tokio. Each request is a task, each language server is owned by one task that serves requests from a channel, and blocking work runs in `spawn_blocking`.

## Motivation
[motivation]: #motivation

The server handles requests from several clients at once, runs analysis that takes minutes and must be cancellable, and manages many language-server processes. The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) used threads and kept every language server in a global map behind a mutex (`static CLIENTS` in `lsp.rs`), which made them hard to test and serialized access to them.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Nobody holds a language server directly. You hold a cheap, cloneable handle and send it a message:

```rust
let calls = lsp.incoming_calls(item).await?;
```

Behind the handle, one task owns the process, reads requests from a channel in order, and replies on a one-shot channel. Because it is the only owner, there are no locks and no shared state. If the process dies, that task restarts it or reports the failure.

Code that blocks, such as reading git objects or parsing with tree-sitter, goes through `spawn_blocking` so it never stalls the runtime.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- One actor per language and worktree.
- Dropping a request's task cancels its work.
- The `await_holding_lock` lint is denied, so no lock is held across an `.await`.
- A panic inside a request's task becomes a `JoinError`, which the server answers with -32603 ([0007](0007-never-panic.md)).

## Drawbacks
[drawbacks]: #drawbacks

- Async Rust adds complexity: pinning, cancellation at `.await` points, `Send` bounds.
- An actor adds a hop for every language-server call.
- The `spawn_blocking` pool suits blocking I/O better than CPU-heavy parsing.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **A main loop and a thread pool, without async,** as rust-analyzer does. Fits one editor; less so a server with several clients, cancellable long jobs and many child processes.
- **Shared language-server clients behind a mutex,** as in the first engine. Simple, but contended and hard to replace in tests.

## Prior art
[prior-art]: #prior-art

- Alice Ryhl, "Actors with Tokio", describes this pattern.
- rust-analyzer's main loop is the established alternative for a single-client server.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether parsing and diffing should move to a `rayon` pool instead of `spawn_blocking`.

## Future possibilities
[future-possibilities]: #future-possibilities

- Time and memory budgets per review, enforced by the tasks that run them.
