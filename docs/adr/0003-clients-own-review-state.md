# Clients own review state

- Feature Name: `clients_own_review_state`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none

## Summary
[summary]: #summary

Seen hunks, comments, drafts and positions belong to each client. The server works everything out from git and keeps nothing about a reviewer's progress.

## Motivation
[motivation]: #motivation

Review state is the reviewer's own data; everything else trail shows can be recomputed from the repository at any time. The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) already worked this way: the plugin stored state in `.git/trail/<review>.json` and the engine stored nothing.

With three clients, the server could take that state over. Keeping it out means the server can restart at any moment without losing anything, and never has to merge edits from two clients.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

If it can be computed from git, it's the server's. If it's what the reviewer did, it's the client's.

Hunk ids are hashes of the file and the changed lines, so a client's record of seen hunks still applies after a review is closed and reopened.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- The server stores no per-user data. Restarting it loses only caches.
- The protocol has no methods to read or write review state.
- Each client chooses its own storage: the plugin and TUI under `.git/trail/`, the web UI in the browser or a store of its own.

## Drawbacks
[drawbacks]: #drawbacks

- Progress does not follow the reviewer from one client to another.
- Each client implements its own persistence, and their formats may drift apart.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **The server owns state.** Shared across clients, but the server must persist and migrate it and resolve concurrent edits. The browser cannot write `.git/trail/` anyway, so the web UI would need the server for it.
- **The server is the source of truth and clients cache.** Combines both costs.

## Prior art
[prior-art]: #prior-art

- Language servers keep no user state; the editor owns it.
- GitHub's review state lives on the server, the opposite choice, made for a shared web product.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether the plugin and the TUI should share one file format for `.git/trail/`.

## Future possibilities
[future-possibilities]: #future-possibilities

- A server-side store, if following a review across clients becomes important. That would need a new decision superseding this one.
