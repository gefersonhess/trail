# Reading a diff

Every review starts by turning two commits into a list of changed files and
hunks. Everything after that works on those hunks: the Go and Rust packages
find which functions a hunk touches, the impact walk starts from those
functions, and clients track review progress per hunk. This document explains
how that list is produced, what each field means, and why the parser is built
the way it is.

The work is split in two:

- `internal/git` runs `git diff` (`Repo.Diff` in `internal/git/repo.go`). It's
  the only part that does I/O.
- `internal/core` parses the text git prints (`ParseDiff` in
  `internal/core/parse.go`) into `[]core.File`. It reads from an `io.Reader`
  and knows nothing about processes or repositories, so it can be tested and
  fuzzed with plain strings.

## The command

```sh
git diff --no-color --no-ext-diff --no-textconv --no-relative \
  --submodule=short -U0 -M --src-prefix=a/ --dst-prefix=b/ \
  --end-of-options <base> <head>
```

`<base>` is the merge base of the two commits the client names, so the review
shows only the branch's own changes, not what landed on main since it forked.

Each flag pins something a user's git config could otherwise change. The
parser expects one exact format, and a review on someone's machine shouldn't
break because of their `.gitconfig`.

| Flag | Why |
| --- | --- |
| `--no-color` | `color.diff=always` would put escape codes in front of `+` and `-`. |
| `--no-ext-diff`, `--no-textconv` | A configured external diff tool or textconv filter would replace git's output with its own. |
| `--no-relative` | `diff.relative` would make paths relative to the current folder, and drop files outside it. |
| `--submodule=short` | `diff.submodule=log` would print commit logs instead of a hunk. |
| `--src-prefix=a/`, `--dst-prefix=b/` | `diff.noprefix` and `diff.mnemonicPrefix` change or remove the `a/` and `b/` the parser strips. |
| `-U0` | No context lines, so a hunk is exactly the lines that changed. See [Why `-U0`](#why--u0). |
| `-M` | Detect renames, so a moved file is one renamed file, not a deleted one and an added one. See [Why `-M`](#why--m). |
| `--end-of-options` | A commit argument can never be read as a flag. |

## A full example

A small repository with one commit, `db19e57`, holding `auth/hash.go`,
`auth/old_name.go`, `auth/legacy.go`, `run.sh` and `notes v1.txt`. The next
commit, `a4e1ad7`, makes one of each kind of change:

- edits two lines in `auth/hash.go`
- adds `auth/compare.go`
- deletes `auth/legacy.go`
- renames `auth/old_name.go` to `auth/salt.go` and edits one line
- adds a binary file, `logo.png`
- appends a line to `notes v1.txt`, whose name has a space
- makes `run.sh` executable, without changing its contents

### What git prints

```diff
diff --git a/auth/compare.go b/auth/compare.go
new file mode 100644
index 0000000..b6cd698
--- /dev/null
+++ b/auth/compare.go
@@ -0,0 +1,5 @@
+package auth
+
+func compare(a, b string) bool {
+	return a == b
+}
diff --git a/auth/hash.go b/auth/hash.go
index 1ad88fc..72a6ebb 100644
--- a/auth/hash.go
+++ b/auth/hash.go
@@ -4 +4 @@ func Hash(password string) string {
-	return sha1(password)
+	return bcrypt(password, Cost)
@@ -8 +8 @@ func Verify(password, hash string) bool {
-	return Hash(password) == hash
+	return compare(Hash(password), hash)
diff --git a/auth/legacy.go b/auth/legacy.go
deleted file mode 100644
index 2a098bc..0000000
--- a/auth/legacy.go
+++ /dev/null
@@ -1,3 +0,0 @@
-package auth
-
-func Legacy() {}
diff --git a/auth/old_name.go b/auth/salt.go
similarity index 77%
rename from auth/old_name.go
rename to auth/salt.go
index 847afb8..69442e7 100644
--- a/auth/old_name.go
+++ b/auth/salt.go
@@ -3 +3 @@ package auth
-const Cost = 10
+const Cost = 12
diff --git a/logo.png b/logo.png
new file mode 100644
index 0000000..f584f40
Binary files /dev/null and b/logo.png differ
diff --git a/notes v1.txt b/notes v1.txt
index a999a0c..e384805 100644
--- a/notes v1.txt<TAB>
+++ b/notes v1.txt<TAB>
@@ -1,0 +2 @@ line
+more
diff --git a/run.sh b/run.sh
old mode 100644
new mode 100755
```

`<TAB>` stands for a real tab character: git ends a `---`/`+++` path with one
when the path has a space.

### What `ParseDiff` returns

```go
[]core.File{
	{Path: "auth/compare.go", OldPath: "", Status: FileAdded, Hunks: []core.Hunk{
		{ID: "h8c77873f264c0c1a", Old: Span{Start: 0, Count: 0}, New: Span{Start: 1, Count: 5}},
	}},
	{Path: "auth/hash.go", OldPath: "auth/hash.go", Status: FileModified, Hunks: []core.Hunk{
		{ID: "heafd279c6b9ebc4b", Old: Span{Start: 4, Count: 1}, New: Span{Start: 4, Count: 1}},
		{ID: "h64c942c343476e7f", Old: Span{Start: 8, Count: 1}, New: Span{Start: 8, Count: 1}},
	}},
	{Path: "auth/legacy.go", OldPath: "auth/legacy.go", Status: FileDeleted, Hunks: []core.Hunk{
		{ID: "h0747819d3ce6cd0d", Old: Span{Start: 1, Count: 3}, New: Span{Start: 0, Count: 0}},
	}},
	{Path: "auth/salt.go", OldPath: "auth/old_name.go", Status: FileRenamed, Hunks: []core.Hunk{
		{ID: "h7f1dcc4eef458e7e", Old: Span{Start: 3, Count: 1}, New: Span{Start: 3, Count: 1}},
	}},
	{Path: "logo.png", OldPath: "", Status: FileAdded, Binary: true},
	{Path: "notes v1.txt", OldPath: "notes v1.txt", Status: FileModified, Hunks: []core.Hunk{
		{ID: "h52747ebfb6aa4b3f", Old: Span{Start: 1, Count: 0}, New: Span{Start: 2, Count: 1}},
	}},
	{Path: "run.sh", OldPath: "run.sh", Status: FileModified},
}
```

The files come back in the order git lists them.

## What each field is for

### `Path` and `OldPath`

`Path` is where the file is in the head; `OldPath` is where it was in the
base. Every later step reads file contents through one or the other: the head
side to find the functions a hunk adds or edits, the base side to find the ones
it removes, and a client's peek at removed code. A rename is the case where
they differ (`auth/old_name.go` → `auth/salt.go`), and getting it wrong means
reading the wrong file, or a file that doesn't exist at that commit.

- An added file has no `OldPath`, since there's nothing to read in the base.
- A deleted file has `Path` and `OldPath` both set to where it was. `Path` is
  never empty, so a client can always show and key a file by it.

The parser takes the paths from the most explicit header it finds: `rename
from`/`rename to` (and `copy from`/`copy to`) first, then `---`/`+++`, and the
`diff --git` line last. The last one matters because it's all git prints for a
binary file or a mode change (`logo.png`, `run.sh`), and its paths can only be
split reliably when both sides are the same, since an unquoted path can contain
a space. When they differ, a rename header always follows to name them.

Unusual names are quoted by git in C style, `"caf\303\251.go"` for `café.go`,
and the parser unquotes them.

### `Status`

One of `FileAdded`, `FileModified`, `FileDeleted`, `FileRenamed` or
`FileCopied`. Clients show it next to the file, and it tells the analysis which
sides exist. When git prints no `new file mode`, `deleted file mode`, `rename`
or `copy` line, the status comes from the paths: `--- /dev/null` means added,
`+++ /dev/null` means deleted, anything else modified. The zero value,
`FileStatusUnknown`, never leaves the parser; it only marks "not set yet".

### `Binary`

`logo.png` comes back with `Binary: true` and no hunks: git doesn't print its
lines, and there are no functions to find in it. It's still listed, so a binary
change never disappears from a review without the reviewer seeing it.

### Files with no hunks

`run.sh` only changed mode, from `100644` to `100755`. It has no hunks, but it's
listed as modified for the same reason: making a script executable is a change
a reviewer should see. A rename or copy with no edits also comes back with no
hunks.

### `Hunk.Old` and `Hunk.New`

Each `Span` says which lines of the base (`Old`) and the head (`New`) the hunk
covers, read straight from the hunk header. `@@ -4 +4 @@` gives
`{Start: 4, Count: 1}` on both sides, since a missing count means one line.

These ranges are what the language packages match against function ranges from
tree-sitter to decide which functions changed: `New` against the head's
functions, `Old` against the base's for removed code. A hunk in `hash.go` at
new line 4 falls inside `Hash`; one at line 8 falls inside `Verify`.

A `Count` of 0 means the hunk has no lines on that side, and `Start` is then
the line just before the change, 0 at the top of the file:

| Hunk header | `Old` | `New` | Meaning |
| --- | --- | --- | --- |
| `@@ -0,0 +1,5 @@` (`compare.go`) | `{0, 0}` | `{1, 5}` | Five lines added to an empty file. |
| `@@ -1,3 +0,0 @@` (`legacy.go`) | `{1, 3}` | `{0, 0}` | All three lines removed. |
| `@@ -1,0 +2 @@` (`notes v1.txt`) | `{1, 0}` | `{2, 1}` | One line inserted after base line 1; it is head line 2. |

The insertion point matters for pure additions and removals: an added line has
no base line of its own, so `Old.Start` is the only way to place it in the
base, for example to show it next to the code it was inserted after.

### `Hunk.ID`

`"h"` followed by 16 hex digits: the first 8 bytes of a SHA-256 over the file's
head path and the hunk's lines (with `-U0`, only its `-` and `+` lines). Clients key everything they store
about a hunk by this id: whether it was reviewed, where comments sit. That
state belongs to the client ([ADR 0003](adr/0003-clients-own-review-state.md)),
so the id is the only thing tying it to the code.

The position isn't part of the hash, and that's the important property. When
the author pushes again, the client opens a new review ([ADR
0011](adr/0011-review-handles-and-reopen.md)). Hunks that didn't change keep
their ids even if new code above them moved them down, so the reviewer's
progress carries over and only what's actually new shows as unreviewed.

Here the author's next commit, `5484ab8`, adds a comment at the top of
`auth/hash.go`. Diffing the same base against the new head:

```diff
@@ -2,0 +3,2 @@ package auth
+// Hashing for stored passwords.
+
@@ -4 +6 @@ func Hash(password string) string {
-	return sha1(password)
+	return bcrypt(password, Cost)
@@ -8 +10 @@ func Verify(password, hash string) bool {
-	return Hash(password) == hash
+	return compare(Hash(password), hash)
```

```go
{ID: "hecbef97545185802", Old: Span{Start: 2, Count: 0}, New: Span{Start: 3, Count: 2}},  // new
{ID: "heafd279c6b9ebc4b", Old: Span{Start: 4, Count: 1}, New: Span{Start: 6, Count: 1}},  // same id as before
{ID: "h64c942c343476e7f", Old: Span{Start: 8, Count: 1}, New: Span{Start: 10, Count: 1}}, // same id as before
```

The two edits moved from head lines 4 and 8 to 6 and 10, and kept their ids.
Only the comment is new.

Two consequences of hashing the path and the content only:

- **Identical hunks in one file** would get the same id, so the second gets
  `-2`, the third `-3`, in the order they appear. Changing `wait(3)` to
  `wait(5)` in both `Login` and `Logout` gives `h1ad320d03f4ef340` and
  `h1ad320d03f4ef340-2`.
- **Renaming a file** changes the ids of its hunks, since the head path is in
  the hash. A file renamed between two pushes comes back unreviewed.

## Why `-U0`

With git's default three lines of context, the two edits in `hash.go` are close
enough to merge into one hunk:

```diff
@@ -1,9 +1,9 @@
 package auth
 
 func Hash(password string) string {
-	return sha1(password)
+	return bcrypt(password, Cost)
 }
 
 func Verify(password, hash string) bool {
-	return Hash(password) == hash
+	return compare(Hash(password), hash)
 }
```

```go
{ID: "hf281796babf8dee7", Old: Span{Start: 1, Count: 9}, New: Span{Start: 1, Count: 9}}
```

That breaks three things trail depends on:

- **One hunk spans two functions.** Its range, lines 1 to 9, covers both `Hash`
  and `Verify`, and would cover unchanged functions in between too. With
  `-U0`, each change maps to the function it's in.
- **Progress is all or nothing.** The reviewer can't mark the edit in `Hash`
  as reviewed without marking the one in `Verify`.
- **Ids depend on unchanged code.** Context lines would be hashed into the id,
  so editing a line near a reviewed hunk would change that hunk's id and undo
  its progress, even though the hunk itself didn't change.

The parser still accepts context lines, since they're harmless to read, but
trail always asks for none.

## Why `-M`

Without rename detection (`--no-renames`), the rename of `auth/old_name.go`
comes back as two files: `old_name.go` deleted with all 7 of its lines removed,
and `salt.go` added with all 7 lines new. The reviewer would have to read the
whole file twice to find the one line that changed, `Cost` going from 10 to 12.
With `-M`, it's one renamed file with a one-line hunk. This is one of the main
complaints about plain git diffs that trail exists to fix.

## When parsing fails

`ParseDiff` returns an error instead of a partial result, so a review never
silently misses a file. The error says which line of git's output it was
reading, and every step on the way adds what it was doing. For a hunk header
that promises two added lines when only one follows:

```diff
diff --git a/auth/hash.go b/auth/hash.go
--- a/auth/hash.go
+++ b/auth/hash.go
@@ -4 +4,2 @@
-	return sha1(password)
+	return bcrypt(password, Cost)
diff --git a/run.sh b/run.sh
```

```
parsing diff at line 7: starting next file: finishing file: hunk lines don't match its header
```

Line 7 is where the parser found out (the next file began while the hunk still
expected a line), and the chain says the problem is in the file before it.

The line number is the one value an error message carries, against the usual
rule of keeping values out: it's only known inside the parser, and without it a
bad diff of thousands of lines can't be debugged.

`FuzzParseDiff` feeds the parser random input and checks that it never panics
and that every successful parse has a path, a known status and unique hunk ids.
