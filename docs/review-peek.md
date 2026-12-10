# Peeking at a definition

`review/peek` answers with the functions and methods named like the one the
reader sees, best first, with their code. A client shows one in place, as the
old plugin's `K` did, without the reader leaving the review. This document
follows a real session: the git commands the server runs, how it ranks, and
where it stops. [`protocol.md`](protocol.md#reviewpeek) is the reference for
every field.

It finds definitions by name, not by type. The language server could say
exactly which `Save` a call `d.Save()` reaches, but only at the head, only
once it has loaded the workspace, and only for a call it can resolve. Peek
answers at either side, right away, and for any name the reader can point at;
the ranking puts the likely one first.

The server does six things:

1. `internal/protocol` parses the params (`ParsePeekParams`). `name` must be
   an identifier: letters, digits and underscores.
2. It picks the language from `fromPath`, the file the reader is in, and the
   commit from `side`: the head, or the merge base for `base`.
3. `internal/git` lists the files at that commit holding `name` as a whole
   word (`Repo.FilesContaining`).
4. The server keeps those the language reads, nearest to `fromPath` first,
   at most 300.
5. It reads each (`Repo.ReadFile`) and the language finds its functions
   (`Functions`, as for [changed functions](changed-functions.md)). A file
   that doesn't parse is skipped and logged at debug level.
6. `internal/core` keeps the definitions called `name` and ranks them
   (`RankDefinitions`), and the server adds each one's lines.

## The example repository

A Go module with three functions called `Save`: a method on `store.DB`, a
function in `cache`, and a function in `api`, next to a call `d.Save()`. The
feature branch adds a nil check to `DB.Save`, and `main` moved on with a
comment on it. The README mentions `Save` too.

```
* 80df044 feature
| * a70f2e8 main moves on
|/
* ec1b37a base
```

`api/users.go` at the head:

```go
package api

import "example.com/peek/store"

func Create() {
	var d store.DB
	_ = d.Save()
}

func Save() {}
```

## The session

The reader is in `api/users.go` and points at `Save` in `d.Save()`:

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/peek",
 "params": {"review": "r1", "side": "head", "name": "Save", "fromPath": "api/users.go"}}
```

### The git commands it runs

First a search for the name at the head:

```sh
git -C <repo> -c core.quotePath=true --no-pager grep -l -z -F -w -I --no-color -e Save 80df044aed09a0f730c4982d42897d78e83ad5fe --
```

- `-l -z`: only the names of matching files, NUL after each.
- `-F -w`: `Save` as a fixed string and a whole word, so `SaveAll` and
  `Saved` don't match.
- `-I`: skip binary files.
- `-e`: the next argument is the pattern whatever it looks like, so a name
  can never be read as an option. The params parser refuses anything but an
  identifier anyway.

What git writes, each NUL shown as `\0`:

```
80df044aed09a0f730c4982d42897d78e83ad5fe:README.md\080df044aed09a0f730c4982d42897d78e83ad5fe:api/users.go\080df044aed09a0f730c4982d42897d78e83ad5fe:cache/cache.go\080df044aed09a0f730c4982d42897d78e83ad5fe:store/db.go\0
```

The server strips the commit from each name and drops `README.md`, which Go
doesn't read. Then one read per file left, nearest to `fromPath` first:

```sh
git -C <repo> -c core.quotePath=true --no-pager cat-file blob 80df044aed09a0f730c4982d42897d78e83ad5fe:api/users.go
git -C <repo> -c core.quotePath=true --no-pager cat-file blob 80df044aed09a0f730c4982d42897d78e83ad5fe:cache/cache.go
git -C <repo> -c core.quotePath=true --no-pager cat-file blob 80df044aed09a0f730c4982d42897d78e83ad5fe:store/db.go
```

### The answer

```json
{
  "definitions": [
    {"id": "go:api.Save", "short": "Save", "package": "api", "kind": "function", "path": "api/users.go",
     "lines": [10, 10], "text": ["func Save() {}"]},
    {"id": "go:cache.Save", "short": "Save", "package": "cache", "kind": "function", "path": "cache/cache.go",
     "lines": [3, 3], "text": ["func Save() {}"]},
    {"id": "go:store.DB.Save", "short": "DB.Save", "package": "store", "kind": "method", "path": "store/db.go",
     "lines": [5, 10],
     "text": ["func (d *DB) Save() error {", "\tif d == nil {", "\t\treturn nil", "\t}", "\treturn nil", "}"]}
  ],
  "truncated": false
}
```

Without a qualifier, `api.Save` comes first because it's in the reader's own
file; the other two follow by path. The `id`s are the same node ids as in
`review/open` and the paths, so a client can tell when a definition is a
changed function.

## How it ranks

Each definition is compared on four things, in order:

1. **Does the qualifier name it?** The qualifier is what the reader wrote
   before the name. It names a definition when it's the method's type (`DB`
   in `DB.Save`), the package (`store`), or the package's directory. No
   qualifier names everything.
2. **Is it in `fromPath`?**
3. **Is it in `fromPath`'s directory?**
4. **Path, then line**, so the order is the same every time.

The same request with `"qualifier": "store"`, as for a call `store.Save()`:

```text
go:store.DB.Save   store/db.go     [5, 10]
go:api.Save        api/users.go    [10, 10]
go:cache.Save      cache/cache.go  [3, 3]
```

With `"qualifier": "d"`, what `d.Save()` has written before the name, the
order is the same as with none: `d` is a variable, and nothing is a type,
package or directory called `d`. A client that knows the variable's type
can pass that instead.

## The base side

With `"side": "base"` and `"qualifier": "DB"`, the server searches and reads
at the merge base, `ec1b37a`, and `DB.Save` is the version before the
branch:

```json
{"id": "go:store.DB.Save", "short": "DB.Save", "package": "store", "kind": "method", "path": "store/db.go",
 "lines": [5, 7], "text": ["func (d *DB) Save() error {", "\treturn nil", "}"]}
```

Not `main` as it is now, where `DB.Save` is one line under a comment.

## Where it stops

A common name, such as `New` or `String`, is in hundreds of files, and each
one is a git read and a parse. A peek parses at most 300, the 300 nearest
`fromPath`: its own file, then its
directory, then the rest by path. When more files held the name,
`truncated` is true, and a definition far from the reader may be missing.
The binary tests check this with 305 files that mention `Save` and sort
before `api/`: the answer is truncated, and the reader's own `api.Save` is
still first.

A name no function has is an empty list, not an error:

```json
{"definitions": [], "truncated": false}
```

## When it says no

```json
{"jsonrpc":"2.0","id":7,"error":{"code":-32602,"message":"no language of the review reads README.md"}}
{"jsonrpc":"2.0","id":8,"error":{"code":-32602,"message":"name must be an identifier: letters, digits and underscores"}}
```

| Request | Answer |
| --- | --- |
| A `fromPath` no language of the review reads | -32602 |
| A `name` that isn't an identifier, such as `d.Save` or `--all` | -32602 |
| A `side` other than `base` or `head`, or a missing field | -32602 |
| A `review` that isn't open | 1004 |
| git fails | -32603, logged with git's message |

None of the -32602 answers runs git.
