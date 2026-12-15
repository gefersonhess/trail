# Opening a review

`review/open` is the first request of every review. A client names a
repository and two commits, and gets back everything it needs to draw the
review before any call graph exists: the files, the hunks and the changed
functions. This document follows one real session from the request to the
answer: the git commands the server runs, what comes back, and why it's shaped
this way. [`protocol.md`](protocol.md#reviewopen) is the reference for every
field; this is the walkthrough.

The server puts together the steps the earlier documents describe:

1. `internal/protocol` parses the params (`ParseOpenParams`).
2. `internal/git` opens the repository, resolves both commits, finds their
   merge base and runs the diff.
3. `internal/core` parses the diff into files and hunks
   ([diff.md](diff.md)).
4. For each file a language claims, the server reads both versions, and the
   language and core find the changed functions
   ([changed-functions.md](changed-functions.md)).
5. `internal/server` converts the result to protocol types (`convert.go`),
   registers the review in the session, and answers.

## The example repository

A Go module where `main` moved on after a feature branch forked from it:

```
* 5016222 feature: validate names
| * 7a2edba main: Keep returns 2
|/
* 400d449 base
```

On `feature`, the author adds a name check to `CreateUser`, replaces
`DeleteUser` with `NewUser`, edits the README and updates a vendored package.
On `main`, someone else changes `Keep` to return 2.

## The session

The client starts `trail-server`, writes one JSON message per line on its
stdin, and reads one answer per line from its stdout.

```json
--> {"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1.0","client":{"name":"demo","version":"0.1"}}}
<-- {"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"1.0","server":{"name":"trail-server","version":"v0.0.0-20261207201747-fd84861fc684"},"languages":[{"id":"go","languageServer":{"state":"missing"}}]}}
```

`missing` means `gopls` isn't on the server's `PATH`. The review still opens:
finding changed functions needs only tree-sitter. The language server is for
the impact walk, which comes later.

```json
--> {"jsonrpc":"2.0","id":2,"method":"review/open","params":{"repo":{"path":"/home/claude/scratch/shop"},"base":"main","head":"feature","ignore":["vendor/**"]}}
```

### The git commands it runs

Every git command the server ran for that request, in order:

```sh
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager rev-parse --show-toplevel
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager rev-parse --verify --quiet --end-of-options main^{commit}
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager rev-parse --verify --quiet --end-of-options feature^{commit}
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager merge-base --end-of-options 7a2edba5aea03cbdd6d42c1f87b1926d8f590912 5016222d3830a135b54fd815218dcfb029a8491f
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager diff --no-color --no-ext-diff --no-textconv --no-relative --submodule=short -U0 -M --src-prefix=a/ --dst-prefix=b/ --end-of-options 400d44999d9662f3e87bd39fe57234c1085c67ff 5016222d3830a135b54fd815218dcfb029a8491f
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager check-attr -z --stdin --source=5016222d3830a135b54fd815218dcfb029a8491f linguist-generated
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager cat-file blob 5016222d3830a135b54fd815218dcfb029a8491f:internal/api/users.go
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager cat-file blob 400d44999d9662f3e87bd39fe57234c1085c67ff:internal/api/users.go
git -C /home/claude/scratch/shop -c core.quotePath=true --no-pager cat-file blob 5016222d3830a135b54fd815218dcfb029a8491f:internal/api/users.go
```

What each one is for:

1. **`rev-parse --show-toplevel`** checks that the path is a repository and
   finds its root. Everything after runs from the root, so a client can pass
   any folder inside the repository. A path that isn't one answers 1001.
2. **`rev-parse --verify ... main^{commit}`**, once per side, turns a branch,
   tag or any other revision into the full hash of a commit. `^{commit}` makes
   an annotated tag resolve to the commit it points at. From here on the
   server uses only hashes, so the review keeps describing the same code even
   if someone pushes to `main` or `feature` while it's open. A revision that
   doesn't resolve answers 1003.
3. **`merge-base`** finds where the branch forked: `400d449`. See
   [why the merge base](#why-the-merge-base).
4. **`diff`** from the merge base to the head, with the flags explained in
   [diff.md](diff.md#the-command).
5. **`check-attr`** and a **`cat-file blob`** of each Go file at the head
   find generated files, which are left out like ignored ones: those
   `.gitattributes` at the head marks `linguist-generated`, and Go files whose
   header says `// Code generated ... DO NOT EDIT.`. The paths go on stdin,
   so none reaches the command line. This repository has neither.
6. **`cat-file blob`**, twice per Go file: the merge base at the old path and
   the head at the new one. These are the two versions the changed functions
   are found in. `README.md` isn't read, since no language claims it, and
   `vendor/lib/lib.go` isn't read either, since it's ignored.

The options on every command, and the environment, keep the user's setup from
changing the output:

- `-C <dir>` runs git in the repository, whatever the server's working folder.
- `-c core.quotePath=true` makes git quote unusual file names the way the
  parser expects, even when the user's config turns quoting off.
- `--no-pager` keeps git from ever starting a pager, whatever the config says.
- Every inherited `GIT_*` variable is dropped. When the server is started from
  a git hook, `GIT_DIR` and friends would point git at the hook's repository
  instead of the one asked for.
- `GIT_TERMINAL_PROMPT=0` makes git fail instead of waiting for a password no
  one can type. `GIT_OPTIONAL_LOCKS=0` stops git from taking locks it doesn't
  need, so the server never makes the user's own git commands wait.

### The answer

```json
<-- {"jsonrpc":"2.0","id":2,"result":{...}}
```

The result, formatted:

```json
{
  "review": "r1",
  "commits": {
    "base": "7a2edba5aea03cbdd6d42c1f87b1926d8f590912",
    "head": "5016222d3830a135b54fd815218dcfb029a8491f",
    "mergeBase": "400d44999d9662f3e87bd39fe57234c1085c67ff"
  },
  "files": [
    {"path": "README.md", "status": "modified", "hunks": ["h230e679d55904334"], "test": false},
    {"path": "internal/api/users.go", "status": "modified", "language": "go",
     "hunks": ["hceb957c1cc979565", "h2e145b223151ec46"], "test": false}
  ],
  "hunks": [
    {"id": "h230e679d55904334", "path": "README.md",
     "old": {"start": 1, "count": 0}, "new": {"start": 2, "count": 2}},
    {"id": "hceb957c1cc979565", "path": "internal/api/users.go",
     "old": {"start": 3, "count": 0}, "new": {"start": 4, "count": 3}},
    {"id": "h2e145b223151ec46", "path": "internal/api/users.go",
     "old": {"start": 7, "count": 2}, "new": {"start": 10, "count": 2}}
  ],
  "nodes": [
    {"id": "go:internal/api.CreateUser", "short": "CreateUser", "package": "api", "kind": "function",
     "status": "changed", "path": "internal/api/users.go", "lines": [3, 8],
     "baseLines": [3, 5], "hunks": ["hceb957c1cc979565"], "test": false},
    {"id": "go:internal/api.NewUser", "short": "NewUser", "package": "api", "kind": "function",
     "status": "added", "path": "internal/api/users.go", "lines": [10, 12],
     "hunks": ["h2e145b223151ec46"], "test": false},
    {"id": "go:internal/api.DeleteUser", "short": "DeleteUser", "package": "api", "kind": "function",
     "status": "deleted", "path": "internal/api/users.go", "lines": [7, 9],
     "baseLines": [7, 9], "hunks": ["h2e145b223151ec46"], "test": false}
  ],
  "ignored": ["vendor/lib/lib.go"]
}
```

## Reading the answer

### `commits`

The three full hashes the review is about. The client keeps them: every later
request about this review reads code at these commits, and comparing a new
head against `commits.head` tells the client when the author has pushed and
the review should be reopened.

### `files`, `hunks` and `nodes`

Three flat lists that point at each other: a file lists its hunk ids, and
every hunk and node carries its file's path. A client can draw the file list,
jump from a node to its file, or look up a hunk by id, without walking a
nested tree.

- `README.md` has hunks but no `language`, and so no nodes. It's still in the
  review: every changed file is, whether or not trail understands its code.
- `CreateUser` is `changed`: the name check is three new lines inside it.
- `NewUser` is `added` and `DeleteUser` is `deleted`, from the same hunk.
  `DeleteUser`'s `lines`, 7 to 9, are in the base, the only version it exists
  in.

Why each of these fields exists is in [diff.md](diff.md) for files and hunks,
and [changed-functions.md](changed-functions.md) for nodes.

### `ignored`

`vendor/**` dropped `vendor/lib/lib.go` from `files`, `hunks` and `nodes`, and
the file wasn't even read. It's listed in `ignored` instead of disappearing, so
a client can say "1 file hidden" and the reviewer knows something was left
out.

Without the pattern, the same request (here with `"languages": ["go"]`) brings
the vendored code into the review:

```json
{"path": "vendor/lib/lib.go", "status": "modified", "language": "go", "hunks": ["h60b93a9bba9a93d4"], "test": false}
...
{"id": "go:vendor/lib.Helper", "short": "Helper", "package": "lib", "kind": "function",
 "status": "changed", "path": "vendor/lib/lib.go", "lines": [3, 3],
 "baseLines": [3, 3], "hunks": ["h60b93a9bba9a93d4"], "test": false}
```

Generated and vendored code is rarely what a reviewer wants to read, and once
paths exist, its functions would join the call graph and make it larger.

## Why the merge base

The client asked for `main` against `feature`, but the server diffed
`400d449`, the merge base, against `feature`. Diffing `main` itself against
`feature` gives one more hunk:

```diff
@@ -12 +15 @@ func Keep() int {
-	return 2
+	return 1
```

That hunk says the feature branch changes `Keep` back from 2 to 1. It doesn't:
the branch never touched `Keep`. `main` changed it after the fork, and comparing
against `main` shows that change backwards, as if the branch had undone it.
From the merge base, the review shows exactly what the branch adds, which is
what a pull request is. `Keep` isn't in the answer at all.

The client still gets `main`'s own hash in `commits.base`, so it can show what
it asked for. Two commits with no shared history, such as an orphan branch,
have no merge base and answer 1003.

## Review ids and closing

The review is `r1`. Every later request about it passes that id.

```json
--> {"jsonrpc":"2.0","id":3,"method":"review/close","params":{"review":"r1"}}
<-- {"jsonrpc":"2.0","id":3,"result":null}
--> {"jsonrpc":"2.0","id":4,"method":"review/close","params":{"review":"r1"}}
<-- {"jsonrpc":"2.0","id":4,"error":{"code":1004,"message":"no open review r1"}}
```

Ids are never reused within a session: the next review opened in this session
was `r2`, not `r1` again. A client still holding a stale `r1`, say in a request
sent just before the close, gets 1004 instead of an answer about a different
review.

A session holds at most 100 open reviews by default (`Config.MaxReviews`).
Past that, `review/open` answers 1006 until one is closed. Reviews hold the
diff and, later, the call graph in memory, so the limit keeps a client that
forgets to close them from growing the server without bound. The limit is
checked after the diff is read, so a request turned away with 1006 has still
cost one diff.

## When it fails

Real answers from the same session:

```json
--> {"jsonrpc":"2.0","id":5,"method":"review/open","params":{"repo":{"path":"/home/claude/scratch/shop"},"base":"main","head":"nope"}}
<-- {"jsonrpc":"2.0","id":5,"error":{"code":1003,"message":"head not found: nope"}}

--> {"jsonrpc":"2.0","id":6,"method":"review/open","params":{"repo":{"path":"/tmp"},"base":"main","head":"feature"}}
<-- {"jsonrpc":"2.0","id":6,"error":{"code":1001,"message":"not a git repository: /tmp"}}

--> {"jsonrpc":"2.0","id":7,"method":"review/open","params":{"repo":{"url":"https://github.com/example/shop"},"base":"main","head":"feature"}}
<-- {"jsonrpc":"2.0","id":7,"error":{"code":1002,"message":"repo must be {\"path\": ...}"}}

--> {"jsonrpc":"2.0","id":8,"method":"review/open","params":{"repo":{"path":"/home/claude/scratch/shop"},"base":"main","head":"feature","languages":["rust"]}}
<-- {"jsonrpc":"2.0","id":8,"error":{"code":-32602,"message":"unknown language rust"}}
```

Each failure has its own code so a client can react without reading the
message: 1003 can offer to fetch, 1001 to pick another folder, and 1002 says
this server only reads local repositories for now. The message is for the
person, and names what was wrong. The full list is in
[protocol.md](protocol.md#errors).

## Ending the session

```json
--> {"jsonrpc":"2.0","id":10,"method":"shutdown"}
<-- {"jsonrpc":"2.0","id":10,"result":null}
```

`shutdown` releases every review the session still holds. Closing stdin does
the same, and also cancels requests still running: a `review/open` cut off
while git runs answers -32800. A client that wants every answer waits for them
before it closes stdin.
