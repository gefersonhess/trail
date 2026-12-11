# Reuse language servers and cache walks

- Feature Name: `reuse_language_servers_and_cache_walks`
- Start Date: 2026-12-10
- RFC PR: [gefersonhess/trail-server#36](https://github.com/gefersonhess/trail-server/pull/36)
- Tracking Issue: none

## Summary
[summary]: #summary

A finished walk is cached for the session, keyed by the repository, the merge
base, the head, the language and the ignore patterns, so reopening the same
review sends its paths at once. A language server is kept running between
reviews of the same repository, in a workspace of its own that moves to each
review's head by rewriting only the files git says changed, so a review of a
new push reloads what changed instead of loading the whole workspace again.

## Motivation
[motivation]: #motivation

Since [ADR 0014](0014-always-a-language-server.md), every path needs a
language server, and every walk started one on a fresh export of the head
and stopped it at the end. gopls and rust-analyzer take seconds on a small
repository and minutes on a large one, and that wait came again for every
`review/open`:

- **Reopening the same commits,** when a client refreshes or opens a review
  it already had, walked everything again for the same answer.
- **Reviewing a new push** ([ADR 0011](0011-review-handles-and-reopen.md):
  close and reopen) loaded the whole workspace again for a change to a few
  files.

The old engine had both problems too; the protocol already promised the
first fix ("a cached review sends its paths as one `final` batch").

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Nothing changes on the wire. A client that opens a review it opened before
in the session gets, right after the answer:

```text
review/paths {"review": "r2", "final": true, ...}
```

with no `review/progress` before it. A client that closes a review after a
push and opens the new head sees the same notifications as before, sooner:
`loading` is short when the language server is already running.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

### The walk cache

- An entry is one language's finished `core.Impact`, keyed by the repository's
  root, the merge base, the head, the language and the ignore patterns, which
  together decide the changed nodes and everything the walk finds from them.
- Only a walk that finished is stored: a failed or cancelled one never is.
- It holds the last 64 walks, least recently used out first, and lives as
  long as the session, which with stdio is the server process. A transport
  with several sessions per process would move it to the process.
- A review whose every language is cached sends its paths at once, without
  starting a language server.

### The language-server pool

- One language server per repository and language, kept between reviews.
- It runs in a workspace of its own: a directory the server owns, holding an
  export of the last head it served. For a review of another head, the server
  asks git which files differ between the two (`git diff --name-status`),
  rewrites, adds and deletes those files in the workspace, and sends
  `workspace/didChangeWatchedFiles` before the walk's first request.
- A workspace is at one head at a time, so walks sharing a pooled server take
  turns.
- A server that's idle for 10 minutes is stopped and its workspace removed;
  every pooled server is stopped when the session ends. A server that fails
  is stopped and dropped from the pool, so the next review starts a fresh one,
  and the walk sends `review/failed` with 1012 as before.

## Drawbacks
[drawbacks]: #drawbacks

- Idle language servers hold memory between reviews: gopls on a large
  repository can hold a gigabyte for the 10 minutes it waits.
- A workspace is a full export of a head kept on disk while its server runs.
- Keeping a workspace in step is a new way to be wrong: a file missed when
  moving to a new head would give paths for code that isn't in the review.
  The workspace is rebuilt from scratch whenever the diff can't be read.
- Concurrent reviews of different heads of one repository walk one after the
  other instead of side by side.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Cache only.** Fixes reopening, not a new push, which is the common case
  in a review that goes back and forth.
- **A server per head, kept for a while.** Simple, but a new push still pays
  a full load, which is what this is for.
- **Use the user's work tree.** No export, and their editor may already run
  gopls there, but the work tree isn't the head under review: uncommitted
  changes or another checked-out branch would give wrong paths. The walk
  reads exactly the head commit ([review-paths.md](../review-paths.md)), and
  this keeps that.
- **A git worktree per server, moved with `git checkout`.** The same
  incremental idea, but it writes to the user's repository (`.git/worktrees`)
  and can fail on their hooks or locks; an export doesn't touch it.
- **Keep the cache on disk.** Survives restarts, but needs invalidation on
  server upgrades and a place to keep it. The session cache covers the
  refresh case, and [ADR 0003](0003-clients-own-review-state.md) has the
  server store no per-user data, so a restart loses only caches.

## Prior art
[prior-art]: #prior-art

- Editors keep one language server per workspace and send it
  `didChangeWatchedFiles` as files change on disk; this does the same with a
  workspace that changes by commit instead of by edit.
- Build tools such as Bazel keep a server running between builds for the
  same reason: loading is the expensive part.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether 10 minutes idle and 64 walks are the right numbers; both are
  constants to tune with use.

## Future possibilities
[future-possibilities]: #future-possibilities

- Starting a repository's language servers as soon as a review opens, before
  any walk needs them.
- Retrying paths after a language server is installed, without reopening
  (ADR 0014's unresolved question), which a pooled server makes cheap.
