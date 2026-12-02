# Review handles, reopened on new commits

- Feature Name: `review_handles`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none

## Summary
[summary]: #summary

`review/open` returns a handle that later requests use, and `review/close` releases it. When the branch gets new commits, the client closes the review and opens a new one instead of asking the server to refresh it.

## Motivation
[motivation]: #motivation

Streaming paths, cancelling a walk and caching results all need something to refer to. In the [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) every request repeated the repository path and both commits, which works for one-shot answers but gives nothing to stream to or cancel.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```text
review/open {repo, base, head}  ->  r1
review/fileDiff {r1, path}
review/paths (notifications for r1)
review/close {r1}
```

When the author pushes, the client closes `r1` and opens `r2`. Hunk ids are stable hashes of the file and the changed lines, so the client keeps its progress on every hunk that didn't change.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- Handles belong to the session that opened them; closing the connection releases them all.
- A session holds at most a configured number of open reviews, 100 by default; past that, `review/open` fails with 1006.
- `review/close` cancels the review's running work.
- A request with an unknown or closed handle fails with 1004.

## Drawbacks
[drawbacks]: #drawbacks

- The server holds analysis results per open review, which costs memory.
- Clients must close what they open.
- Reopening recomputes the review, softened by the cache.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Stateless requests keyed by repo, base and head,** as in the first engine. Nothing to stream to or cancel.
- **Subscriptions** the server keeps updated. More machinery than needed.
- **`review/refresh` on the same handle, or a server that watches the repository.** Saves the client some work, at the cost of diffing old and new results in the server.

## Prior art
[prior-art]: #prior-art

- LSP's `textDocument/didOpen` and `didClose` give documents the same kind of lifecycle.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Memory limits per review.

## Future possibilities
[future-possibilities]: #future-possibilities

- `review/refresh`, if reopening proves slow.
