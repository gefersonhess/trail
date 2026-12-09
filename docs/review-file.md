# Reading a file

`review/file` answers with a file's lines at either side of a review, whole or
a range. A client uses it for any code the diff doesn't show: the lines around
a call in the path view, or the file a definition is in. This document follows
a real session: the git commands the server runs, the answers, and every way
it says no. [`protocol.md`](protocol.md#reviewfile) is the reference for every
field.

The server does five things:

1. `internal/protocol` parses the params (`ParseFileParams`): `side` must be
   `base` or `head`, and `lines`, when given, must be `[first, last]` with
   `1 <= first <= last`.
2. It picks the commit: the head, or the merge base for `base`.
3. `internal/git` checks what is at the path and how big it is (`Repo.Stat`).
   A path that isn't a clean path from the root is refused before git runs.
4. If it's a file of at most 16 MiB, `internal/git` reads it (`Repo.ReadFile`)
   and the server refuses it if it's binary.
5. `internal/core` splits it into lines (`SplitLines`, as in
   [`review/fileDiff`](file-diff.md)), and the server cuts the range.

File contents always travel this way. Nothing in the protocol is a path on the
server's disk, so a client works the same against a server on another machine
([ADR 0004](adr/0004-local-first-remote-ready.md)). That is also why there is
no method to check a commit out.

## The example repository

`main` moved on after `feature` forked from it. The feature branch documents
`CreateUser`, changes what it returns, and adds a 6-byte `logo.png` and a 17 MB
`big.txt`:

```
* 82f79ab main moves on
| * 34d019d feature
|/
* f9d84c3 base
```

The review was opened with `base` `main` and `head` `feature`, so its merge
base is `f9d84c3`.

## A range at the head

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/file",
 "params": {"review": "r1", "side": "head", "path": "api/users.go", "lines": [3, 5]}}
```

### The git commands it runs

Two. First a check of what is at the path, with the commit and path on stdin:

```sh
git -C <repo> -c core.quotePath=true --no-pager cat-file --batch-check='%(objecttype) %(objectsize)'
# stdin:  34d019d68cbd74d5b9e1131ef62a23eb1e3910d1:api/users.go
# stdout: blob 112
```

A `blob` is a file. What `--batch-check` says for the other paths of this
session:

| stdin | stdout | answer |
| --- | --- | --- |
| `<head>:api` | `tree 36` | a directory: 1009 |
| `<merge base>:logo.png` | `<merge base>:logo.png missing` | not at the base: 1009 |
| `<head>:big.txt` | `blob 17000000` | over 16 MiB: 1010, never read |

Then, for a file within the limit, its contents:

```sh
git -C <repo> -c core.quotePath=true --no-pager cat-file blob 34d019d68cbd74d5b9e1131ef62a23eb1e3910d1:api/users.go
```

### The answer

```json
{"lines": ["// CreateUser checks the name first.", "func CreateUser(name string) error {", "\treturn validate(name)"],
 "first": 3, "total": 6}
```

- **`first`** is the number of the first line sent, so a client can number
  them; **`total`** is the file's line count, so it knows what's beyond.
- **Lines** have no line endings: a final newline doesn't make an empty last
  line, and `\r\n` loses its `\r`.

## The whole file at the base

```json
{"jsonrpc": "2.0", "id": 4, "method": "review/file",
 "params": {"review": "r1", "side": "base", "path": "api/users.go"}}
```

```json
{"lines": ["package api", "", "func CreateUser(name string) error {", "\treturn nil", "}"],
 "first": 1, "total": 5}
```

The base is the merge base, `f9d84c3`, as in every method. `main` as it is
now has `return nil // main moved on` on line 4, which the review isn't
about.

## A range past the end

```json
{"jsonrpc": "2.0", "id": 5, "method": "review/file",
 "params": {"review": "r1", "side": "head", "path": "api/users.go", "lines": [6, 9]}}
```

```json
{"lines": ["}"], "first": 6, "total": 6}
```

A range that runs past the end returns what the file has of it. One that
starts past the end returns no lines, with `first` as asked and `total` to
say why. Neither is an error, since a client often asks for a few lines of
context around a line without knowing the file's length.

## When it says no

The real answers from the same session:

```json
{"jsonrpc":"2.0","id":6,"error":{"code":1009,"message":"no file logo.png at the review's base"}}
{"jsonrpc":"2.0","id":7,"error":{"code":1009,"message":"no file api at the review's head"}}
{"jsonrpc":"2.0","id":8,"error":{"code":1009,"message":"no file ../etc/passwd at the review's head"}}
{"jsonrpc":"2.0","id":9,"error":{"code":1008,"message":"logo.png is binary"}}
{"jsonrpc":"2.0","id":10,"error":{"code":1010,"message":"big.txt is 17000000 bytes, over the 16777216 a file may have"}}
{"jsonrpc":"2.0","id":11,"error":{"code":-32602,"message":"side must be \"base\" or \"head\", not \"main\""}}
{"jsonrpc":"2.0","id":12,"error":{"code":-32602,"message":"lines must be [first, last] with 1 <= first <= last"}}
```

| Request | Answer | Why |
| --- | --- | --- |
| A file only the head has, at the base | 1009 | `--batch-check` says `missing` |
| A directory, or a submodule | 1009 | `--batch-check` says something other than `blob`, such as `tree` for a directory |
| A path that isn't clean: `../etc/passwd`, `./a.go`, `/a.go`, or one with a newline | 1009 | refused before git runs: git reads `./` and `../` from its working directory, so `./a.go` would find a file and `../x` ends in a fatal error |
| A binary file | 1008 | a NUL byte in its first 8000 bytes, git's own test |
| A file over 16 MiB | 1010 | the size from `--batch-check`, before reading it |
| A `side` other than `base` or `head`, or a bad `lines` | -32602 | the params parser |
| A `review` that isn't open | 1004 | |
| git fails for another reason | -32603 | logged with git's message |

`<` in the last message is `<`: Go's JSON encoder escapes it, and any
JSON parser reads it back.

## Limits

- **16 MiB per file.** Source a reviewer reads is far smaller. Past that it's
  data or generated code, sent as one JSON message a client would stall
  rendering.
- **Bytes that aren't valid UTF-8** become U+FFFD in the JSON strings, so a
  line with them isn't byte-for-byte what's in the repository.
