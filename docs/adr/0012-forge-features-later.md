# Forge features come later

- Feature Name: `forge_later`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none

## Summary
[summary]: #summary

Listing pull requests, reading review threads, posting comments and submitting reviews are not part of protocol v1. Until a forge adapter exists, a client resolves a pull request to its base and head itself, and the server only analyses code.

## Motivation
[motivation]: #motivation

The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) had six GitHub methods, run through the `gh` CLI. Bringing them over would add authentication, a second large API surface and its failure modes to the server before its core works. The engine comes first.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

To review pull request 123, the Neovim plugin asks `gh` for its base and head commits and calls `review/open` with them. Comments are kept and submitted by the client, as before.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- Protocol v1 has no forge methods.
- The `forge/` method namespace is kept free for them.

## Drawbacks
[drawbacks]: #drawbacks

- The plugin keeps its own GitHub code meanwhile.
- The web UI has no pull-request features until a forge adapter exists, since a browser can't run `gh`.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Port the GitHub methods as they are.** Fast, but ties the server to `gh` and widens it before the core works.
- **Leave forges to clients for good.** Each client would build its own GitHub support, and the web UI couldn't.

## Prior art
[prior-art]: #prior-art

- The first engine's `pull_request.rs`, which owned all GitHub access through `gh`.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether forge access uses `gh`, the REST API directly, or both.

## Future possibilities
[future-possibilities]: #future-possibilities

- A forge port in `trail-core` with a `trail-forge-github` adapter first, and other forges as further adapters.
