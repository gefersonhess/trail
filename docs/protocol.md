# Protocol v1

JSON-RPC 2.0 between the trail server and its clients. A client opens a review
and gets a handle back at once; the diff arrives in the answer, and paths stream
in as notifications while the impact walk runs. Everything a client shows comes
through the protocol, file contents included.

Message types are defined in `internal/protocol`; this document and that package must
agree.

## A review session

```mermaid
sequenceDiagram
  participant C as Client
  participant S as trail server
  C->>S: initialize
  S-->>C: languages: go ready, rust ready, java ready
  C->>S: review/open: repo, base, head
  S-->>C: review r1, hunks, nodes
  S--)C: review/progress: walking 40 of 120
  C->>S: review/fileDiff: r1, path
  S-->>C: rows and changed tokens
  S--)C: review/paths: 2 paths
  S--)C: review/paths: 1 path, final
  C->>S: review/close: r1
  S-->>C: null
```

## Transport and lifecycle

- **stdio**: one JSON message per line. The plugin and TUI start the server as a
  child process; closing stdin ends the session.
- **WebSocket**: one JSON message per text frame. The server listens on
  127.0.0.1 only and accepts a connection only if its `Origin` header is on an
  allowlist, because any web page in a browser can try to reach `localhost`. No
  token while the server runs locally; a remote deployment adds one.
- **initialize first**: the client's first request is `initialize`. Anything
  else before it fails with -32002. The server answers `initialize` before it
  reads the next message, and a session initializes once: a second
  `initialize` fails with -32600. A failed `initialize` can be retried.
- **Versioning**: `protocolVersion` is `MAJOR.MINOR`. A minor version only adds
  optional fields, methods and notifications, and clients ignore fields they
  don't know. A different major version is refused at `initialize`.
- **Cancellation**: `$/cancelRequest` with the request's id, as in LSP. The
  cancelled request answers -32800.
- **Ending**: `shutdown`, or the connection closing, releases every review the
  session opened. Closing the connection also cancels requests still running;
  on stdio their answers, -32800, are still written. A client that wants every
  answer waits for them before it closes.

## Methods

All requests go from client to server. After `initialize`, every method about a
review passes its `review` id.

| Method | Params | Result |
| --- | --- | --- |
| `initialize` | `protocolVersion`, `client` (name, version) | `protocolVersion`, `server` (name, version), `languages`: each with its id and its language server's state (`ready`, `missing`, `failed` with a message) |
| `shutdown` | none | `null`; the session's reviews are released |
| `review/open` | `repo` (`{"path": "..."}`), `base`, `head`, or a pull request (`{"host": "...", "name": "..."}` and `pull`); optional `fetch` (a remote to fetch `base` and `head` from first), `languages` (narrow to these), `ignore` patterns, `previous` (`{"head": ...}`, the last reviewed head) and `runBuild` | `review` id, `commits` (base, head, merge base), `files`, `hunks`, `nodes`, `ignored`. Answers as soon as the diff is read; paths follow as notifications. Edges come only from the language server. |
| `folder/read` | `repo` (`{"path": "..."}`) | Where a work tree stands: `head`, `snapshot` (a commit of its files as they are now), `branch` and `trunk` |
| `review/close` | `review` | `null`; cancels the review's running work |
| `review/fileDiff` | `review`, `path` | Both versions lined up row by row, changed tokens marked, and the engine that produced it (difftastic or line diff) |
| `review/file` | `review`, `side` (`base` or `head`), `path`, optional `lines` range | The file's lines, or the range asked for, with the first line's number and the file's line count |
| `review/image` | `review`, `side` (`base` or `head`), `path` | An image's bytes, its format (`png`, `jpeg` or `gif`) and its size in pixels |
| `review/peek` | `review`, `side`, `name`, optional `qualifier`, `fromPath` | The functions and methods with that name, best first, each with its id, path, lines and text |
| `review/hover` | `review`, `side`, `path`, `line`, `column` | What the language server says about the name there, as markdown |
| `review/definition` | `review`, `side`, `path`, `line`, `column` | Where the name there is declared, libraries included |
| `review/projections` | `review` | What the change does to the public API and the dependencies, each kind a list of entries ([ADR 0017](adr/0017-projections.md)) |
| `review/commits` | `review` | The branch's commits, from the merge base to the head, oldest first. Reviewing a range of them means opening a new review. |

A session holds at most a configured number of open reviews, 100 by default.
New commits on the branch mean closing the review and opening a new one; stable
hunk ids let a client carry its progress across.

In `initialize`, a language server is `ready` when its command is on the
server's `PATH`. Once the server starts language servers itself, `ready` will
also mean it started.

## review/open

```json
{
  "review": "r1",
  "commits": {"base": "9f1c...", "head": "4be2...", "mergeBase": "77a0..."},
  "files": [
    {"path": "api/users.go", "status": "modified", "language": "go",
     "hunks": ["h3f2a9c1d0b7e6a5f", "h0c4e1b2a9f8d7c6e"], "test": false},
    {"path": "docs/new.md", "oldPath": "docs/old.md", "status": "renamed", "hunks": [], "test": false},
    {"path": "logo.png", "status": "added", "binary": true, "hunks": [], "test": false}
  ],
  "hunks": [
    {"id": "h3f2a9c1d0b7e6a5f", "path": "api/users.go",
     "old": {"start": 4, "count": 1}, "new": {"start": 4, "count": 1}}
  ],
  "nodes": [
    {"id": "go:api.CreateUser", "short": "CreateUser", "package": "api", "kind": "function",
     "status": "changed", "path": "api/users.go", "lines": [3, 5], "baseLines": [3, 5],
     "hunks": ["h3f2a9c1d0b7e6a5f"], "test": false}
  ],
  "ignored": ["vendor/lib/lib.go"]
}
```

- **`repo.path`** is any directory of a work tree, or a bare repository's
  directory (or one inside it), such as the clones trail watch keeps
  ([ADR 0016](adr/0016-trail-watch.md)). Everything is read from commits, so
  a work tree is never needed.
- **`repo.host`, `repo.name` and `pull`** open a pull request in place of
  `repo.path` and `fetch`:
  `"repo": {"host": "github.com", "name": "acme/api"}, "pull": 412`. Only a
  server that several people share takes this form. There a folder is error
  1002, unless it is the one the session was started for
  ([ADR 0043](adr/0043-a-page-for-pi-roam.md)). A pull request is error 1002 on
  a server that opens folders.
  `base` and `head` beside it narrow the review to some of its commits, such as
  `"base": "4f1c9e2^", "head": "4f1c9e2"` for one. They come together or not at all.
  The host names the pull request's two commits, asked with the person's own token before
  anything on disk is looked at. When it doesn't show them the pull request the
  answer is error 1014, and error 1011 when it can't be reached. `runBuild` is
  error -32602 there.
  The host is asked again on the first request about the review more than 15
  minutes later. A refusal closes the review and answers 1014. When the host
  can't be reached the request is error 1011 and the review stays open
  ([ADR 0041](adr/0041-the-terminal-app-in-pi-roam.md)).
- **The diff runs from the merge base to the head**, so the review shows what
  the head adds, not what the base gained since they forked.
- **`fetch`**, optional, names a remote of the repository, such as `origin`.
  The server fetches `base` and `head` from it before resolving them, so a
  client can open a pull request the repository hasn't fetched:
  `"fetch": "origin", "base": "main", "head": "refs/pull/123/head"`. A full
  commit id is fetched as is; any other name lands in a ref of the server's
  own under `refs/trail/fetch/` just long enough to be resolved, then is
  deleted. No branch, remote-tracking ref, tag or `HEAD` changes, and no ref
  is left behind. A private GitHub repository over HTTPS needs the server's
  token ([ADR 0013](adr/0013-fetch-with-a-read-only-token.md)); a failed
  fetch is error 1011. [review-fetch.md](review-fetch.md) follows a real
  session.
- **`previous`**, optional, is the head of the reviewer's last review:
  `"previous": {"head": "a41c9e2"}`. Each file and node then carries `since`:
  `new` (not there at the previous head), `changed` (different text) or
  `unchanged`. A node is compared by its declaration's text, a file by its
  content, so a rebase onto a newer base in between doesn't count
  ([ADR 0018](adr/0018-since-a-previous-review.md)). A file and its nodes are
  also `unchanged` when the review changes the same lines of it as at the
  previous head, or when its two versions differ in formatting only
  ([ADR 0043](adr/0043-a-page-for-pi-roam.md)). A deleted node is
  `changed` if it still existed at the previous head. An unknown previous head
  is error 1003. Without `previous`, no `since` appears.
- **`runBuild`**, optional and false when absent, lets a language server run
  the repository's own build, which jdtls needs to read a project and
  rust-analyzer needs to see into macros and generated code. The
  build is code from `head` and runs as the server's user, so a client sends
  `true` only for a repository its reader trusts
  ([ADR 0034](adr/0034-run-a-repositorys-build.md)).
- **Files** come in git's order. `status` is `added`, `modified`, `deleted`,
  `renamed` or `copied`. `oldPath` appears only when it differs from `path`; a
  deleted file's `path` is where it was. `language` appears when a supported
  language claims the file; only those files have nodes. A binary file has no
  hunks.
- **Hunks** carry no context lines. `old` is in the base and `new` in the
  head. A `count` of 0 means the hunk has no lines on that side, and `start`
  is then the line before the change, 0 at the top of the file.
- **Hunk ids** come from the file's path and the lines the hunk removes and
  adds, not its position, so the same change has the same id in a review
  reopened on newer commits. Identical hunks in one file get `-2`, `-3` and so
  on.
- **Nodes** are the declarations a hunk touches, on either side: functions,
  methods, and top-level types, constants and variables, one node per name.
  `kind` says which: `function`, `method`, `type`, `const` or `var`. A Java
  initializer block is a `method`, and a `const` or `var` can be the `from` of a
  `call` edge when its value holds the call. A node is
  `changed` if it is in both versions, `added` if only in the head, `deleted` if only
  in the base. A deleted node's `path` and `lines` are in the base; any other's
  are in the head. Paths add unchanged nodes with `status` `context`.
- **A node's `lines`** are where it is: in the head, or in the merge base for a
  deleted node. **`baseLines`** are where a changed or deleted node was in the
  merge base, so a client can show it on both sides; an added or context node
  has none.
- **`test`** is true for a file its language calls a test file, such as
  `_test.go` in Go, and for every node in one.
- **A node's `hunks`** are the hunks that touch it, on either side, in diff
  order: what a reviewer must see before the node counts as reviewed. One hunk
  can touch several nodes, such as a hunk that removes one function and adds
  another. Context nodes have none.
- **Node ids** are the language, the function's directory and its name:
  `go:internal/api.CreateUser`, or `go:api.Service.Create` for a method. At the
  repository root the package name stands in for the directory. Repeated
  `init` functions are `init@file.go#1`, `#2` and so on. A function only some
  builds have says which it is, since its name can be declared once for each:
  `go:dup.set@set_windows.go` in a Go file with a `//go:build` line or a system
  in its name, `rust:src/lib.set@cfg(windows)` under a Rust `#[cfg(...)]`.
- **`condition`** on a node is what a build needs to have it (`windows`,
  `!legacy`), and is left out for a node every build has.
- **`languages`** narrows the review to those language ids; an unknown id is
  invalid params.
- **`ignore`** patterns drop files from `files`, `hunks` and `nodes` and list
  their paths in `ignored`. A pattern is matched against the path from the
  repository root with Go's `path.Match`; one with no slash also matches the
  file name in any directory (`*.pb.go`), and a trailing `/**` matches
  everything under a directory (`vendor/**`).
- **Generated files** are left out the same way and listed in `ignored`, with
  no pattern needed. A file is generated when `.gitattributes` at the head
  marks it `linguist-generated`, as GitHub does to fold it, or when it is a Go
  file with Go's `// Code generated ... DO NOT EDIT.` line before its package
  clause (read at the merge base for a deleted file). Unmark a file with
  `-linguist-generated` in `.gitattributes`.

## review/fileDiff

Both versions of one file in a review, lined up row by row for a side-by-side
view. [file-diff.md](file-diff.md) follows a real request through both
engines.

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/fileDiff",
 "params": {"review": "r1", "path": "api/users.go"}}
```

```json
{
  "engine": "difftastic",
  "oldLines": ["package api", "", "func CreateUser(name string) error {", "\treturn nil", "}", "", "func DeleteUser() {}"],
  "newLines": ["package api", "", "// CreateUser checks the name first.", "func CreateUser(name string) error {", "\treturn validate(name)", "}"],
  "rows": [[1, 1], [2, 2], [null, 3], [3, 4], [4, 5], [5, 6], [6, null], [7, null]],
  "oldChanges": [{"line": 4, "spans": [[8, 11]]},
                 {"line": 7, "spans": [[0, 4], [5, 15], [15, 16], [16, 17], [18, 19], [19, 20]]}],
  "newChanges": [{"line": 3, "spans": [[0, 36]]},
                 {"line": 5, "spans": [[8, 16], [16, 17], [17, 21], [21, 22]]}]
}
```

- **`path`** is a file's `path` from the `review/open` answer: the head path,
  or the base path for a deleted file. A file the review doesn't hold,
  including an ignored one, is error 1007; a binary file is 1008.
- **The base side is the merge base**, as in `review/open`.
- **A file over 16 MiB** on either side is error 1010; that side is never read.
- **`oldLines` and `newLines`** are each version's lines without their line
  endings (`\n` or `\r\n`). An added file has no old lines, a deleted one no
  new lines.
- **`rows`** pair a 1-based old line with a 1-based new line, `null` on a side
  with no line there. Every line of each version is in exactly one row, in
  order.
- **`oldChanges` and `newChanges`** list each version's changed lines in order,
  each with the byte ranges `[start, end)` of what changed. A changed line can
  have no ranges: it changed, but there is nothing in it to mark, such as a
  blank line or a line whose tokens moved elsewhere.
- **`engine`** is `difftastic` when [difftastic](https://difftastic.wilfred.me.uk/)
  lined the versions up and marked the syntax that changed, or `line` when the
  server fell back to git's line diff: difftastic isn't installed, failed, or
  the file isn't valid UTF-8; and always for an added or deleted file, which
  has nothing to compare. The line diff marks every line in a hunk, from its
  first non-space byte to its end.
- **A change to formatting only**, which difftastic finds no change in, has its
  rows lined up by the hunks and no changed lines.
- **Text is sent as JSON strings**, so bytes that aren't valid UTF-8 become
  U+FFFD and byte ranges on such lines may not match what the client shows.

## folder/read

A client that reviews code before it is committed asks for a commit of it, and
opens a review with that as the head:

```json
{"jsonrpc": "2.0", "id": 2, "method": "folder/read", "params": {"repo": {"path": "/home/ana/shop"}}}
{"jsonrpc": "2.0", "id": 2, "result": {"head": "7d02b1f...", "snapshot": "e91c40a...", "branch": "feat/tax", "trunk": "origin/main"}}
```

- **`snapshot`** has every file of the work tree that git doesn't ignore, with
  new ones. It is `head` when nothing is uncommitted. No branch, index or file
  changes: the commit hangs from no ref.
- **`branch`** is absent when none is checked out, and **`trunk`**, the branch
  others start from, when the repository has none.
- Ask again to see whether the files changed: the same files give the same
  `snapshot`.
- A folder with no commit yet is error 1003. On a server that several people
  share, a folder other than the session's own is error 1002.

## review/commits

[review-commits.md](review-commits.md) follows a real session. The commits the
review covers: those reachable from the head but not from the merge base,
oldest first. A commit `base` gained after the branch forked isn't one of
them. A client lists them so the reviewer can narrow the review to some, which
means opening a new review with that range.

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/commits", "params": {"review": "r1"}}
```

A real answer for a branch with two commits, while `main` moved on with a
third:

```json
{
  "commits": [
    {"id": "99bcc176881ec660fc59e9d518f1a702f251235e", "short": "99bcc17",
     "subject": "feat(api): validate user names", "author": "Ana Lima",
     "date": "2026-12-09T21:07:13+00:00"},
    {"id": "748f82cc3af38961213628471fa8756f9a51f16e", "short": "748f82c",
     "subject": "test(api): cover empty names", "author": "Ana Lima",
     "date": "2026-12-09T21:07:13+00:00"}
  ]
}
```

- **`short`** is git's abbreviation, at least 7 characters and longer when the
  repository needs it to stay unique.
- **`subject`** is the first line of the message.
- **`date`** is the committer date in strict ISO 8601, with its offset.
- Merge commits on the branch are listed too, with **`merge`** set to true. A
  client can leave them out of what is new since a visit: merging the base
  brings nothing of the branch.

## review/file

[review-file.md](review-file.md) follows a real session. Any file at either side of the review, whole or a range of lines. It needn't
be one the review changes: a client shows the code around a call, or the file
a definition is in. File contents always travel this way, never by a path on
the server's disk, so a client works the same against a remote server.

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/file",
 "params": {"review": "r1", "side": "head", "path": "api/users.go", "lines": [3, 5]}}
```

A real answer:

```json
{"lines": ["// CreateUser checks the name first.", "func CreateUser(name string) error {", "\treturn validate(name)"],
 "first": 3, "total": 6}
```

- **`side`** is `base`, the merge base as in every method, or `head`.
- **`path`** is a clean path from the repository root: `api/users.go`, never
  `./api/users.go` or `../x`. Anything else is error 1009, as are a path with
  no file at that side, a directory and a submodule.
- **`lines`**, optional, is `[first, last]`, 1-based and inclusive. A range
  that runs past the end returns what the file has of it, maybe nothing;
  `total` says how many lines there are. Without `lines`, the whole file.
- **Lines** have no line endings, as in `review/fileDiff`.
- **Binary files** (a NUL byte in the first 8000, git's test) are error 1008.
  Files over 16 MiB are error 1010.

## review/image

An image at either side of the review, for a client that draws the pictures a
Markdown file shows. Like `review/file`, it reads any file at that side, not
only one the review changes, and never a path on the server's disk.

```json
{"jsonrpc": "2.0", "id": 4, "method": "review/image",
 "params": {"review": "r1", "side": "head", "path": "docs/shot.png"}}
```

```json
{"format": "png", "data": "iVBORw0KGgoAAAANSUhEUgAAAAMAAAAC…", "width": 3, "height": 2}
```

- **`side`** and **`path`** are read as in `review/file`: a path that isn't
  clean, or with no file at that side, is error 1009.
- **`data`** is the file's bytes as they are in the repository, base64 as JSON
  carries bytes. **`format`** is what the bytes are, read from them, not from
  the file's name.
- **Only PNG, JPEG and GIF** of at most 4096×4096 pixels are answered; anything
  else, or an image whose header claims more pixels, is error 1013. The limit
  keeps a small file from unpacking into gigabytes in a client. Files over
  8 MiB are error 1010.

## review/projections

```json
{"jsonrpc": "2.0", "id": 6, "method": "review/projections", "params": {"review": "r1"}}
```

```json
{"kinds": [
  {"kind": "api", "entries": [
    {"change": "changed", "subject": "NewUser", "detail": "func NewUser(name, email string) User",
     "before": "func NewUser(name string) User", "breaking": true, "path": "users/users.go", "line": 7},
    {"change": "added", "subject": "Lookup", "detail": "func Lookup(name string) (User, bool)",
     "path": "users/users.go", "line": 13},
    {"change": "removed", "subject": "Old", "before": "func Old()", "breaking": true,
     "path": "users/users.go", "line": 14}
  ]},
  {"kind": "dependencies", "entries": [
    {"change": "changed", "subject": "github.com/a/one", "detail": "v1.1.0", "before": "v1.0.0", "path": "go.mod"},
    {"change": "added", "subject": "github.com/c/three", "detail": "v0.3.0", "path": "go.mod"}
  ]}
]}
```

- **`api`** lists the review's public declarations that it adds, removes, or
  changes the signature of. Public is as the language says: a Go name with a
  capital letter, a method's type too; Rust's `pub`; Java's `public` and
  `protected`, on the types around it too. The signature is the
  declaration's text up to its body, comments and attributes left out, so a
  change to only the body isn't listed. A removed or changed one is
  `breaking`. Test code is left out.
- **`dependencies`** compares each `go.mod` (its require directives) and
  `Cargo.toml` (its dependency tables; dev and build dependencies are named
  `name (dev-dependencies)`) and `pom.xml` (its parent, dependencies and
  managed ones, as `group:name (scope)`) the review changes. `detail` is the head's
  version, `before` the base's.
- An unknown review is error 1004.

## review/peek

[review-peek.md](review-peek.md) follows a real session. The definitions of a name the reader sees in the code, so a client can show
one without leaving the review. It finds functions and methods by name, not
by type: a call `d.Save()` asks for every `Save`, ranked by what the reader
wrote and where they are.

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/peek",
 "params": {"review": "r1", "side": "head", "name": "Save", "qualifier": "store",
            "fromPath": "api/users.go"}}
```

A real answer, for a module with a method `store.DB.Save`, a function
`cache.Save`, and a function `api.Save` in the reader's own file:

```json
{
  "definitions": [
    {"id": "go:store.DB.Save", "short": "DB.Save", "package": "store", "kind": "method", "path": "store/db.go",
     "lines": [5, 10],
     "text": ["func (d *DB) Save() error {", "\tif d == nil {", "\t\treturn nil", "\t}", "\treturn nil", "}"]},
    {"id": "go:api.Save", "short": "Save", "package": "api", "kind": "function", "path": "api/users.go",
     "lines": [10, 10], "text": ["func Save() {}"]},
    {"id": "go:cache.Save", "short": "Save", "package": "cache", "kind": "function", "path": "cache/cache.go",
     "lines": [3, 3], "text": ["func Save() {}"]}
  ],
  "truncated": false
}
```

- **`name`** is an identifier: letters, digits and underscores. **`qualifier`**
  is what was written before it, such as `store` in `store.Save` or `DB` in
  `DB.Save`, if anything.
- **`fromPath`** is the file the name was read in. It picks the language, so a
  path no language of the review reads is error -32602, and it ranks nearer
  definitions first.
- **Ranking:** first the definitions the qualifier names, by the method's
  type, the package, or the package's directory; then those in `fromPath`;
  then those in its directory; then by path and line. A qualifier that names
  nothing, such as the variable `d` in `d.Save()`, changes nothing.
- **Definitions** are functions, methods, types, constants and variables,
  with `kind` as on nodes.
- **Search:** the files at that side holding `name` as a whole word, nearest
  to `fromPath` first, at most 300 of them. `truncated` is true when more had
  it, so a common name may miss definitions far away.
- **`lines`** are 1-based and inclusive, and `text` is those lines.
- **`side`** is `base`, the merge base, or `head`.

## review/hover and review/definition

What a name is, and where it's declared, from the language server and so by
type: on `d.Save()` the answer is the `Save` of `d`'s type. Both take a place in
a file at one side: `line` counts from 1 and `column` in bytes from 0.

```json
{"jsonrpc": "2.0", "id": 4, "method": "review/hover",
 "params": {"review": "r1", "side": "head", "path": "shop.go", "line": 8, "column": 24}}
{"jsonrpc": "2.0", "id": 4,
 "result": {"text": "```go\nfunc Count(s string) int\n```\n\n---\n\nCount counts the words of s."}}
{"jsonrpc": "2.0", "id": 5, "method": "review/definition",
 "params": {"review": "r1", "side": "head", "path": "shop.go", "line": 8, "column": 24}}
{"jsonrpc": "2.0", "id": 5,
 "result": {"places": [{"path": "shop.go", "outside": false, "line": 6, "column": 5, "text": null}]}}
```

- **`text`** of a hover is markdown, and empty where the server has nothing to
  say, such as on a keyword. `places` is empty there too.
- **`outside`** places are in a library, which `review/file` doesn't read. Their
  `path` is for showing, such as `strings/strings.go`, and `text` is the whole
  file. `text` is null for a file in none of the folders a language keeps its
  libraries in: a repository can point its language server anywhere on the
  machine.
- **`side`** `base` is the merge base, read by a second language server, so a
  removed line is looked up in the code it was part of.
- **No waiting for the paths:** a lookup at the head uses the server the walk is
  using. The first one after the servers stopped, and the first at the base,
  wait for a server to start.
- **Errors:** -32602 for a file no language of the review reads, 1009 for a place
  that isn't there, and 1012 when the language server can't answer: it isn't
  installed, the build leaves the file out, or it needs `runBuild`. The message
  says which.

## Notifications

After `review/open` answers, the server pushes these to the client that opened
the review. None expects an answer.

| Notification | Carries | Sent when |
| --- | --- | --- |
| `review/progress` | `review`, `phase` (loading the language server, walking), `language`, counts done and total | While the impact walk runs, a few times a second at most |
| `review/paths` | `review`, the `nodes` these paths introduce, a batch of finished `paths`, `final` | As paths finish; `final: true` on the last batch, which may be empty |
| `review/failed` | `review`, `error` | The analysis stopped after `review/open` answered. The diff stays usable; no more paths come. |

A cached review sends its paths as one `final` batch right after `review/open`
answers, with no `review/progress` before it. A review is cached once its walk
finished in the same session, for the same repository, merge base, head and
`ignore` patterns ([ADR 0015](adr/0015-reuse-language-servers-and-cache-walks.md)).

What the server sends today:

- **`review/open` answers first.** No notification about a review is sent
  before its answer.
- **`review/progress`**: `{"review", "phase", "language", "done", "total"}`.
  `phase` is `loading` while the language server loads, then `walking`; while
  walking, `done` counts nodes whose callers or users have been found, out of
  `total` found so far, so `total` grows. Both are 0 while loading.
- **`review/paths`**: all paths come in one `final` batch for now; streaming
  them as they finish comes later. Path ids are `p1`, `p2` and so on, per
  review. A review with no changed functions gets an empty `final` batch.
  `notInBuild` lists the changed nodes that are in no path because the build
  the language server reads leaves them out, such as a file behind
  `//go:build legacy`. A file for another system isn't one of them with gopls,
  which loads that system's build too. Rust types, constants and statics under
  a `cfg` that is off aren't listed either: rust-analyzer answers that nothing
  uses them. A Java file in no project jdtls reads is one of them: with
  no build file above it, or in a review without `runBuild`.
  `incomplete` lists why callers may be missing from the paths, each a
  `language` and a `reason` to show the reader, such as
  `pom.xml: Missing artifact com.acme:client:jar:1`
  ([ADR 0031](adr/0031-java-through-jdtls.md)). It is empty when the language
  server could read everything. A review where the server couldn't read a
  project isn't cached, so opening it again tries again.
  `failed` lists the languages with no paths because their language server
  didn't start or stopped answering, each a `language` and a `reason`
  ([ADR 0033](adr/0033-a-language-fails-alone.md)). The other languages' paths
  are complete. A client should keep saying which language is missing, since
  the paths alone look like the whole change. A failed language isn't cached
  either.
- **`review/failed`**: `{"review", "error"}`, where `error` is an error object:
  `code` 1012 when the language server of every changed language didn't start
  or stopped answering
  (paths need it; there is no guess by name, per
  [ADR 0014](adr/0014-always-a-language-server.md)), -32603 for anything
  else, and a `message` saying why.
- **Closing a review stops its walk.** A notification already on its way can
  still arrive just after `review/close` answers; clients ignore
  notifications for reviews they closed.

## Path shape

```json
{
  "review": "r1",
  "final": false,
  "nodes": [
    {"id": "go:api.CreateUser", "short": "CreateUser", "package": "api", "kind": "function",
     "status": "context", "path": "api/users.go", "lines": [12, 40],
     "hunks": []}
  ],
  "paths": [
    {
      "id": "p1",
      "entries": ["go:api.CreateUser", "go:api.AdminCreateUser"],
      "changes": ["go:svc.Service.Create", "go:store.DB.Save"],
      "rows": [
        {"node": "go:api.CreateUser", "depth": 0, "join": false},
        {"node": "go:svc.Service.Create", "depth": 1, "join": false},
        {"node": "go:store.DB.Save", "depth": 2, "join": false},
        {"node": "go:api.AdminCreateUser", "depth": 0, "join": false},
        {"node": "go:svc.Service.Create", "depth": 1, "join": true}
      ],
      "edges": [
        {"from": "go:api.CreateUser", "to": "go:svc.Service.Create", "kind": "call",
         "lines": [14], "status": "unchanged"},
        {"from": "go:svc.Service.Create", "to": "go:store.DB.Save", "kind": "call",
         "lines": [31, 40], "status": "added"},
        {"from": "go:api.AdminCreateUser", "to": "go:svc.Service.Create", "kind": "call",
         "lines": [9], "status": "unchanged"}
      ],
      "truncated": false,
      "tests": [
        {"test": "go:svc.TestServiceCreate", "calls": "go:svc.Service.Create", "lines": [18, 25]}
      ],
      "untested": ["go:store.DB.Save"]
    }
  ],
  "notInBuild": [],
  "incomplete": [],
  "failed": []
}
```

- **Node ids** are the language plus the qualified name, for every node, changed
  or not, so the same function always has the same id.
- **Nodes are sent once per review.** `review/open` sends the changed ones; each
  batch adds the unchanged nodes its paths introduce. Clients keep one table,
  keyed by id.
- **Rows** are one tree per entry point, in `entries` order, each in display
  order. Depth 0 is an entry point. A later tree stops where it reaches a node
  an earlier tree of the path showed: that row has `join` true and nothing
  under it. Within one tree a node may appear in several rows when several
  callers reach it.
- **`changes`** are the path's changed nodes in row order: its steps.
- **An edge's `status`** is `added` when one of its `lines` is a line the
  change added or rewrote, and `unchanged` otherwise. A call that was already
  there, on a line the change rewrote, counts as added: telling the two apart
  would mean matching names, which paths never do
  ([ADR 0014](adr/0014-always-a-language-server.md)).
- **`edges`** has one entry per call or use. A row's edge runs from the
  nearest row above it with depth one less. `kind` is `call` when `from`
  calls `to`, a function or method, and `use` when `from` mentions `to`, a
  type, constant or variable. A call through an interface is an edge to each
  method behind it that the language server finds, the same as a direct call.
  `lines` are every line where `from` calls or uses `to`, in `from`'s file at
  the head, in order; there is at least one.
- **`truncated`** is true when a size or time limit cut the walk short.
- **`tests`** are the calls from tests into the path's rows, in row order: the
  test, the node it calls, and the lines in the test's file where it calls it.
  A test is any function in a file the language calls a test file, such as
  `_test.go` in Go. A test calling a function doesn't make it stop being an
  entry point, and tests never get trees of their own. The test functions are
  in `nodes`, with `status` `context`.
- **`untested`** are the path's changes no test reaches, directly or through
  the functions above them. A change is reached when a test calls it, or calls
  any function the change is below in the walk.

## Errors

Standard codes keep their JSON-RPC and LSP meanings; trail's own start at 1000.
Every error has a message a client can show, and details in `data`.

| Code | Name | When |
| --- | --- | --- |
| -32700 | Parse error | A message isn't JSON |
| -32600 | Invalid request | JSON, but not a JSON-RPC request; or a second `initialize` |
| -32601 | Method not found | Unknown method |
| -32602 | Invalid params | Params don't match the method |
| -32603 | Internal error | A bug, including a panic caught in a dependency |
| -32002 | Not initialized | Any request before `initialize` |
| -32800 | Cancelled | The client cancelled the request |
| 1001 | Repo not found | The path doesn't exist or isn't a git repository |
| 1002 | Repo kind unsupported | A `repo` variant this server can't handle, such as a URL |
| 1003 | Commit not found | `base` or `head` doesn't resolve |
| 1004 | Review not found | An unknown or closed `review` id |
| 1005 | Version mismatch | A different major `protocolVersion` at `initialize` |
| 1006 | Too many reviews | The session already holds the maximum number of open reviews |
| 1007 | File not in review | `review/fileDiff` names a path the review doesn't hold, such as an ignored file |
| 1008 | Binary file | `review/fileDiff` or `review/file` names a binary file, which has no lines |
| 1009 | File not found | `review/file` or `review/image` names a path with no file at that side: missing, a directory, a submodule, or not a clean path from the root |
| 1010 | File too large | `review/file` names a file over 16 MiB, `review/image` one over 8 MiB, or `review/fileDiff` one over 16 MiB on either side |
| 1011 | Fetch failed | `review/open`'s `fetch` names a remote the repository doesn't have, or the fetch fails: a ref the remote doesn't have, a name that isn't a ref, credentials it refuses. The message has git's reason. |
| 1012 | Language server failed | In `review/failed`: the language server of every changed language didn't start (not installed, exited, or its workspace didn't load within five minutes) or failed a request during the walk. The message has the reason. No paths come. Also the answer to `review/hover` and `review/definition` when the server can't answer. |
| 1013 | Not an image | `review/image` names a file that isn't a PNG, JPEG or GIF, or one over 4096×4096 pixels |
| 1014 | No access | The host doesn't show the pull request to this session's person: no token for it, a refused one, or nothing there |

A WebSocket connection from an origin not on the allowlist is refused before any
JSON-RPC, with HTTP 403.

## Not in v1

- Forge features (listing pull requests, review threads, posting comments,
  submitting reviews). Until then a client resolves a pull request to its base
  and head itself.
- Generated types for clients: JSON Schema from `internal/protocol`, and TypeScript
  for the web UI.
