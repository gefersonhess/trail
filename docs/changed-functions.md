# Finding the functions a diff changes

A diff says which lines changed. A reviewer thinks in functions, and so does
everything after this step: the impact walk asks the language server for the
callers and callees of a function, paths are trees of functions, and clients
show and track progress per function. This document explains how hunks become
those functions, which trail calls nodes, with a real example.

Three parts take part:

- `internal/lang/golang` finds the functions declared in one version of a Go
  file: `Language.Functions(path, src)`. It parses with tree-sitter and does no
  I/O.
- `internal/core` decides which of those functions the hunks touch:
  `ChangedNodes(file, base, head)`. It's a pure function over the hunks from
  [the diff](diff.md) and the two lists of functions.
- The server reads both versions of each file from git and calls the two
  (added in the next PR, `review/open`).

## The commands

For each changed file the language claims, the two versions come from git:

```sh
git cat-file blob <merge-base>:<old path>   # skipped for an added file
git cat-file blob <head>:<path>             # skipped for a deleted file
```

The base side is read at the old path, so a renamed file is read where it was.
Each version goes through `Functions`, and both lists go to `ChangedNodes`
along with the file's hunks.

## A full example

A small module, `example.com/shop`, with `internal/api/users.go`,
`internal/api/stack.go`, `internal/store/sql.go` and a `main.go` at the root.
The next commit:

- deletes the empty-name check from `CreateUser`
- replaces `DeleteUser` with a new `NewUser`
- changes the `maxName` constant, and the doc comment of `save`
- changes the body of a generic method, `(s *Stack[T]) Push`
- changes the second of two `init` functions in `main.go`
- renames `internal/store/sql.go` to `db.go`, edits `Open` and deletes `Close`

### What git prints

```diff
diff --git a/internal/api/stack.go b/internal/api/stack.go
index 5bc3d68..57e4018 100644
--- a/internal/api/stack.go
+++ b/internal/api/stack.go
@@ -6 +6 @@ func (s *Stack[T]) Push(v T) {
-	s.items = append(s.items, v)
+	s.items = append([]T{v}, s.items...)
diff --git a/internal/api/users.go b/internal/api/users.go
index 1ee6e53..269c61c 100644
--- a/internal/api/users.go
+++ b/internal/api/users.go
@@ -5 +5 @@ import "errors"
-const maxName = 32
+const maxName = 64
@@ -9,3 +8,0 @@ func CreateUser(name string) error {
-	if name == "" {
-		return errors.New("empty name")
-	}
@@ -15,3 +12,6 @@ func CreateUser(name string) error {
-// DeleteUser removes a user.
-func DeleteUser(name string) error {
-	return remove(name)
+// NewUser checks a name and stores the user.
+func NewUser(name string) error {
+	if name == "" {
+		return errors.New("empty name")
+	}
+	return CreateUser(name)
@@ -20 +20 @@ func DeleteUser(name string) error {
-// save writes a user.
+// save writes a user to the store.
diff --git a/internal/store/sql.go b/internal/store/db.go
similarity index 64%
rename from internal/store/sql.go
rename to internal/store/db.go
index 11db77f..4211ada 100644
--- a/internal/store/sql.go
+++ b/internal/store/db.go
@@ -4,5 +4 @@ func Open(dsn string) error {
-	return connect(dsn, 5)
-}
-
-func Close() error {
-	return nil
+	return connect(dsn, 3)
diff --git a/main.go b/main.go
index fa89047..3b00dc1 100644
--- a/main.go
+++ b/main.go
@@ -8 +8 @@ func init() {
-	register("b")
+	register("c")
```

### What `Functions` finds in `users.go`

The base version:

```go
[]core.Function{
	{ID: "go:internal/api.maxName", Short: "maxName", Package: "api", Kind: KindConst, Start: 5, End: 5},
	{ID: "go:internal/api.CreateUser", Short: "CreateUser", Package: "api", Kind: KindFunction, Start: 8, End: 13},
	{ID: "go:internal/api.DeleteUser", Short: "DeleteUser", Package: "api", Kind: KindFunction, Start: 16, End: 18},
	{ID: "go:internal/api.save", Short: "save", Package: "api", Kind: KindFunction, Start: 21, End: 21},
	{ID: "go:internal/api.remove", Short: "remove", Package: "api", Kind: KindFunction, Start: 23, End: 23},
}
```

The head version:

```go
[]core.Function{
	{ID: "go:internal/api.maxName", Short: "maxName", Package: "api", Kind: KindConst, Start: 5, End: 5},
	{ID: "go:internal/api.CreateUser", Short: "CreateUser", Package: "api", Kind: KindFunction, Start: 8, End: 10},
	{ID: "go:internal/api.NewUser", Short: "NewUser", Package: "api", Kind: KindFunction, Start: 13, End: 18},
	{ID: "go:internal/api.save", Short: "save", Package: "api", Kind: KindFunction, Start: 21, End: 21},
	{ID: "go:internal/api.remove", Short: "remove", Package: "api", Kind: KindFunction, Start: 23, End: 23},
}
```

A function's range runs from the `func` line to the closing brace. Top-level
types, constants and variables are listed too, one entry per name, each
spanning its own spec: `maxName` is line 5. `Kind` tells them apart. A changed
type or constant is a node like any other; the impact walk reaches it through
the functions that mention it.

### What `ChangedNodes` returns

```go
// internal/api/stack.go
{ID: "go:internal/api.Stack.Push", Short: "Stack.Push", Package: "api", Kind: KindMethod, Path: "internal/api/stack.go", Start: 5, End: 7, Status: NodeChanged}

// internal/api/users.go
{ID: "go:internal/api.maxName", Short: "maxName", Package: "api", Kind: KindConst, Path: "internal/api/users.go", Start: 5, End: 5, Status: NodeChanged}
{ID: "go:internal/api.CreateUser", Short: "CreateUser", Package: "api", Kind: KindFunction, Path: "internal/api/users.go", Start: 8, End: 10, Status: NodeChanged}
{ID: "go:internal/api.NewUser", Short: "NewUser", Package: "api", Kind: KindFunction, Path: "internal/api/users.go", Start: 13, End: 18, Status: NodeAdded}
{ID: "go:internal/api.DeleteUser", Short: "DeleteUser", Package: "api", Kind: KindFunction, Path: "internal/api/users.go", Start: 16, End: 18, Status: NodeDeleted}

// internal/store/db.go, renamed from sql.go
{ID: "go:internal/store.Open", Short: "Open", Package: "store", Kind: KindFunction, Path: "internal/store/db.go", Start: 3, End: 5, Status: NodeChanged}
{ID: "go:internal/store.Close", Short: "Close", Package: "store", Kind: KindFunction, Path: "internal/store/sql.go", Start: 7, End: 9, Status: NodeDeleted}

// main.go
{ID: "go:main.init@main.go#2", Short: "init", Package: "main", Kind: KindFunction, Path: "main.go", Start: 7, End: 9, Status: NodeChanged}
```

Eight nodes from eight hunks. The doc comment hunk touches no declaration and
stays a hunk without a node.

## How a hunk is matched to a function

A function is touched when a hunk overlaps its lines on either side: the
hunk's `Old` span against the base's functions, and its `New` span against the
head's. A span with `Count: 0` has no lines on that side and touches nothing
there.

Checking both sides is what catches a pure deletion. The hunk
`@@ -9,3 +8,0 @@` removes three lines from `CreateUser` and adds none. Its
`New` span is empty, so the head side finds nothing; its `Old` span, base lines
9 to 11, falls inside `CreateUser` (8 to 13) in the base. Checking only the
head would have missed the most important change in the file: the name check
is gone.

The same applies the other way for added code, and both sides together give
the status:

| Touched function exists in | Status | Example |
| --- | --- | --- |
| both versions | `NodeChanged` | `CreateUser`, `Stack.Push`, `Open` |
| the head only | `NodeAdded` | `NewUser` |
| the base only | `NodeDeleted` | `DeleteUser`, `Close` |

Matching is by id, not by position, so a function that moved down because of
an earlier hunk is still the same function. The `@@ -15,3 +12,6 @@` hunk
touches `DeleteUser` in the base and `NewUser` in the head: git lined up the
removed and added lines, but the ids say these are two different functions, so
one is deleted and the other added.

### What doesn't count

- **Doc comments.** `save`'s comment changed (base line 20) but `save` starts
  at line 21, so it isn't touched. tree-sitter keeps a comment as its own node,
  apart from the declaration. A reviewer reading a comment-only change doesn't
  need the impact walk to run on that function's callers.
- **Function literals** belong to the function they're written in: a change
  inside a closure touches the enclosing function.

## What each field is for

### `ID`

A language prefix, the file's directory, and the name:
`go:internal/api.CreateUser`. The id is how a function is followed everywhere
after this step: the base and head versions are matched by it, the impact walk
starts from it, edges and paths refer to it, and clients key per-function
progress on it.

- **Qualified by directory, not package name.** Two directories can both be
  `package api`, but no two share a path, so `internal/api.CreateUser` and
  `cmd/admin/api.CreateUser` never collide. At the repository root the
  directory is `.`, and the package name stands in: `go:main.main`.
- **The file name isn't part of it.** `Open` keeps the id
  `go:internal/store.Open` across the rename from `sql.go` to `db.go`, which is
  why it comes back changed rather than deleted and added.
- **Except behind a build condition.** Two files can define `set` for different
  builds, one with `//go:build legacy` and one with `!legacy`, or one per
  system. In such a file the id ends in the file's name: `go:dup.set@b.go`, and
  `Condition` holds what the build needs. A function whose file gained, lost or
  changed its condition is matched to its old self by `Name`, the id without
  the file (`go:dup.set`), so it still comes back changed. Any language whose
  ids tell functions of one name apart sets `Name` the same way.
- **Methods include their type:** `Stack.Push`. The receiver is unwrapped
  through pointers, parentheses and type parameters, so `(s *Stack[T]) Push`
  is the same method in every version, whatever the receiver is called.
- **`init` is numbered per file.** Go allows several `init` functions in a
  file, all with the same name, so each gets the file and its position:
  `init@main.go#1`, `init@main.go#2`. Adding an `init` above an existing one
  shifts the numbers: the new function takes the existing one's id and shows
  as changed rather than added. Blank functions, `func _()`, are skipped.

### `Short` and `Package`

What a client shows: `Stack.Push`, with `api` in a column beside it. Long
directory paths make a tree of functions hard to read, so the full id stays
behind a key and the short name is on screen. The server sends both so clients
never split names themselves, which would mean knowing each language's rules.

### `Path`, `Start` and `End`

Where to show the function, and where to read its code. A deleted function is
where it was in the base, every other one where it is in the head. That's why
`Close` has the path `internal/store/sql.go` while `Open`, in the same renamed
file, has `internal/store/db.go`: the only place `Close` still exists is the
old file at the merge base.

### Order

Nodes come in head order, deleted ones last in base order, so a client can list
a file's changes top to bottom without sorting.

## Known limitation

tree-sitter-go v0.25.0, the latest grammar, predates Go 1.26's `new(expr)`.
Its error recovery usually keeps every function in such a file, but in one file
of the Go 1.27.4 source tree (`encoding/json/v2/arshal_test.go`) it lost the
functions after the first `new(expr)`. A function lost on one side would show
as added or deleted instead of changed. This goes away when the grammar catches
up.
