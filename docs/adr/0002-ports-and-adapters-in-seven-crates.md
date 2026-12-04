# Ports and adapters in seven crates

- Feature Name: `ports_and_adapters`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none
- Mechanism replaced by: [0012](0012-write-the-server-in-go.md), with packages instead of crates and `depguard` instead of `cargo deny`

## Summary
[summary]: #summary

The server is seven crates. `trail-core` holds the domain and the analysis and defines ports (traits). `trail-git`, `trail-lsp` and one `trail-lang-*` crate per language implement those ports. `trail-protocol` holds the messages, and `trail-server` wires everything together. Adapters depend only on core, and tools enforce it.

## Motivation
[motivation]: #motivation

The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) was one crate of 14 modules with two import cycles: `review` and `paths` imported each other, and so did `rpc` and `review`. Several building blocks imported `rpc` for logging. Rust rejects cycles between crates but allows them between modules, so nothing flagged any of it, and reviewers had to catch changes in the wrong layer by eye.

The server also has several parts that will vary independently: languages, the way calls are found, transports, and later forges.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Where code goes:

| You are changing | Crate |
| --- | --- |
| What a hunk, node or path is, the impact walk, path layout | `trail-core` |
| A message clients see | `trail-protocol` |
| Reading commits, trees, file contents | `trail-git` |
| Starting or talking to any language server | `trail-lsp` |
| Anything specific to one language | `trail-lang-<language>` |
| Transports, sessions, wiring, error codes | `trail-server` |

Adding Python means a new `trail-lang-python` crate that implements core's `Language` port and a dependency in `trail-server`. Nothing else changes.

A language crate never talks to `trail-lsp`. It describes its language server as data in core's types, and `trail-server` hands that description to the client.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `trail-core` and `trail-protocol` depend on nothing trail-specific. `trail-core` does no I/O: repositories, call finding and languages are traits it defines.
- `trail-git`, `trail-lsp` and `trail-lang-*` depend on `trail-core` only.
- `trail-server` depends on all of them.
- The compiler rejects cycles between crates. `deny.toml` lists every adapter crate with `wrappers = ["trail-server"]`, so `cargo deny`, run by `scripts/check` and CI, rejects one adapter depending on another.
- Every crate takes its lints from `[workspace.lints]`.

## Drawbacks
[drawbacks]: #drawbacks

- More manifests to maintain.
- Anything one crate uses from another must be `pub`, so the interfaces between crates need deliberate design.
- Moving code between crates costs more than moving it between modules, which matters while the design is still settling.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **One crate with modules.** Cheapest to change, but no tool enforces direction, which is the problem the first engine had.
- **Two crates, core and server.** Enforces only one boundary; adapters could still depend on each other.
- **A crate per concern inside core** (diff, walk, layout). Premature: none of them is used on its own yet.

## Prior art
[prior-art]: #prior-art

- Ports and adapters (hexagonal architecture), Alistair Cockburn.
- rust-analyzer splits its work across many crates with a strict layering.
- Microsoft's Pragmatic Rust Guidelines: M-SMALLER-CRATES.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether the impact walk and path layout should leave `trail-core` once they grow.

## Future possibilities
[future-possibilities]: #future-possibilities

- A `trail-forge-github` adapter behind a forge port.
