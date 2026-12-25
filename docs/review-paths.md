# Review paths

[`review/open`](review-open.md) answers with the diff and the changed
functions. The paths, how each change is reached from an entry point, follow
as notifications while the server walks the code in the background. This
document follows one real review from the answer to the last notification,
once with gopls and once without, when there are no paths.

## What the server does

After `review/open` has answered, a goroutine owned by the session walks the
review. Closing the review, `shutdown`, or the end of the session cancels it.

1. **Group** the changed functions by language. A review with none sends an
   empty `final` batch and stops. A language this session already walked for
   the same repository, merge base, head and `ignore` patterns comes from the
   walk cache, and only the others go on to the steps below; when none is
   left, the paths are sent at once
   ([ADR 0015](adr/0015-reuse-language-servers-and-cache-walks.md)). The
   cache holds the last 64 finished walks; a failed or cancelled walk is
   never stored.
2. **Get the language server** for the repository and language
   ([ADR 0015](adr/0015-reuse-language-servers-and-cache-walks.md)):
   `review/progress` with phase `loading`. The first review starts one
   ([lsp.md](lsp.md)) in a workspace of its own: a temporary directory
   holding an export of the head (`git archive`), so it sees exactly the head
   commit, never the user's work tree. Later reviews reuse it. One of another
   head moves the workspace there first: `git diff --raw` lists what differs,
   only those files are rewritten, added or deleted, and the server is told
   with `workspace/didChangeWatchedFiles`. Walks sharing a server take turns.
3. **Wait** for the server to be free, if another review's walk is using it.
4. **Walk** ([impact-walk.md](impact-walk.md)), asking the server what
   reaches each node: callers for a function or method, references for a
   type, constant or variable. `review/progress` with phase `walking`, a few
   times a second at most. Each caller or reference the server reports, a
   file and a line, becomes a node by finding which function in that file is
   declared there.
5. **Send** the paths in one `final` `review/paths` batch, with the unchanged
   nodes they name. A language whose server didn't start or stopped answering
   goes in the batch's `failed`. If every changed language's did, send
   `review/failed` with code 1012 instead; anything else that stops the walk is
   -32603. There is no fallback ([ADR 0014](adr/0014-always-a-language-server.md)).

The language server keeps running after the walk, for the next review. It
stops after 10 minutes without one, when a walk with it fails (the next
review starts a fresh one), or when the session ends; its workspace is
removed with it. A session runs at most `MaxLanguageServers` of them, 4 by
default: starting one more stops the least recently used idle one, logged
as `lsp.evicted`. A server in the middle of a walk is never stopped, so a
burst of walks can pass the limit until they finish. Reopening a review at
a head already walked is answered from the walk cache and doesn't count as
using the server.

## A real review

The module from the tests: `api.CreateUser` and `api.AdminCreateUser` call
`svc.Create`, which calls `svc.validate` twice, on lines 4 and 5, and the
feature branch changes `svc.validate`.
`svc_test.go` calls `svc.Create` too. Driven over stdio, each line is one
message from the server (the answer is cut to its nodes).

### With gopls

```text
answer          {"review": "r1", "nodes": [{"id": "go:svc.validate", "status": "changed", "path": "svc/svc.go", "lines": [8, 8], ...}]}
review/progress {"review": "r1", "phase": "loading", "language": "go", "done": 0, "total": 0}
review/progress {"review": "r1", "phase": "walking", "language": "go", "done": 1, "total": 2}
review/progress {"review": "r1", "phase": "walking", "language": "go", "done": 4, "total": 4}
review/paths    {"review": "r1", "final": true, "nodes": [...], "paths": [...]}
```

The `review/paths` batch, formatted:

```json
{
  "review": "r1",
  "final": true,
  "nodes": [
    {"id": "go:api.CreateUser", "short": "CreateUser", "package": "api", "kind": "function",
     "status": "context", "path": "api/users.go", "lines": [5, 5], "hunks": []},
    {"id": "go:api.AdminCreateUser", "short": "AdminCreateUser", "package": "api", "kind": "function",
     "status": "context", "path": "api/users.go", "lines": [7, 9], "hunks": []},
    {"id": "go:svc.Create", "short": "Create", "package": "svc", "kind": "function",
     "status": "context", "path": "svc/svc.go", "lines": [3, 6], "hunks": []},
    {"id": "go:svc.TestCreate", "short": "TestCreate", "package": "svc", "kind": "function",
     "status": "context", "path": "svc/svc_test.go", "lines": [5, 5], "hunks": []}
  ],
  "paths": [
    {
      "id": "p1",
      "entries": ["go:api.CreateUser", "go:api.AdminCreateUser"],
      "changes": ["go:svc.validate"],
      "rows": [
        {"node": "go:api.CreateUser", "depth": 0, "join": false},
        {"node": "go:svc.Create", "depth": 1, "join": false},
        {"node": "go:svc.validate", "depth": 2, "join": false},
        {"node": "go:api.AdminCreateUser", "depth": 0, "join": false},
        {"node": "go:svc.Create", "depth": 1, "join": true}
      ],
      "edges": [
        {"from": "go:api.CreateUser", "to": "go:svc.Create", "kind": "call", "lines": [5]},
        {"from": "go:svc.Create", "to": "go:svc.validate", "kind": "call", "lines": [4, 5]},
        {"from": "go:api.AdminCreateUser", "to": "go:svc.Create", "kind": "call", "lines": [8]}
      ],
      "truncated": false,
      "tests": [
        {"test": "go:svc.TestCreate", "calls": "go:svc.Create", "lines": [5]}
      ],
      "untested": []
    }
  ]
}
```

What to notice:

- The answer came first, then the notifications. The server only starts the
  walk after the answer is sent.
- The walk asked four functions for their callers: `validate`, `Create`, then
  the two handlers. `total` grew from 2 to 4 as callers were found.
  `TestCreate` was found as a caller of `Create`. It's in a test file, so it
  isn't asked for its own callers and isn't an entry point. It's the path's
  test instead, and since `validate` is below `Create`, nothing is `untested`.
- Both handlers reach the same change, so they share `p1`. The first one's
  tree goes all the way down; the second stops at `svc.Create`, which the
  first already showed, and that row is a join.
- `nodes` holds only what the answer didn't: the three unchanged functions
  on the way, and the test that calls into them.
- Each edge lists every line where the caller makes the call, in the caller's
  file: `svc.Create` calls `svc.validate` on lines 4 and 5, so a client can
  show both and jump to either.

### Without gopls

The same review with `gopls` missing from `PATH`:

```text
answer          {"review": "r1", "nodes": [{"id": "go:svc.validate", "kind": "function", "status": "changed", ...}]}
review/progress {"review": "r1", "phase": "loading", "language": "go", "done": 0, "total": 0}
review/failed   {"review": "r1", "error": {"code": 1012, "message": "the impact walk stopped: walking go: language server didn't start: finding language server: exec: \"gopls\": executable file not found in $PATH"}}
```

No paths, and no guess at them. The review stays open: files, hunks, nodes,
file diffs and peek all still answer, so the client can show the diff and
say that paths need gopls.

## Testing it

- `cmd/trail-server/paths_integration_test.go`, the binary over stdio:
  - the shop review with gopls: notifications in order, `call` edges, the
    merged path, the context nodes
  - the same with a `PATH` that has only `git`: `review/failed` with code
    1012 naming gopls, and `review/fileDiff` still answering
- `cmd/trail-server/java_integration_test.go`: a Go and a Java change with a
  `PATH` that has no jdtls: the Go paths, with Java in `failed`; opened again,
  only Java is walked. With neither server, `review/failed` names both
- `cmd/trail-server/kinds_integration_test.go`: a changed type and constant
  reached through `use` edges from the method mentioning them, and on up
  through its caller in another package
  - a review with no Go changes: one empty `final` batch and nothing else
  - the same review opened twice: the second gets its paths with no progress
    before them, the same paths; with other `ignore` patterns it walks again
  - three reviews of two heads, forward and back, with a `gopls` that counts
    its starts: one start, and each review's entry points follow its head (a
    caller added, one deleted)
- `internal/git`: `MoveExport` turns an export of one commit into the
  same export as `Export` of another: changed, added, deleted and
  re-moded files, and a file that became a symbolic link
- `internal/lsp`: after files change on disk, `FilesChanged` makes gopls
  answer from them
- `internal/server`, in process: 100 opens and closes on one session, each
  answered and then followed by its paths. The concurrent-limit test still
  passes with walks running.
- `internal/git`: `Export` writes the commit's files, not the work tree's,
  keeps executable bits, leaves out symbolic links, and fails on a missing
  directory.
