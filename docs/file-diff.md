# File diff

[`review/fileDiff`](protocol.md#reviewfilediff) gives a client both versions of
one file, lined up row by row, with what changed marked inside each line. The
client draws the side-by-side view from it. This document follows one real
request through both engines: difftastic, and the line diff the server falls
back to.

## What the server does

1. **Find the file** among the review's files by its `path`. An unknown or
   ignored path is error 1007, a binary file 1008.
2. **Read both versions** with `git cat-file`: the base side at the merge base
   and `oldPath`, the head side at the head and `path`. An added file has no
   base side and a deleted one no head side. Each side's size is checked
   first (`Repo.Stat`, as `review/file` does): a side over 16 MiB is error
   1010 and is never read. Without the limit, an 18 MiB generated file held
   the request for more than four minutes.
3. **Run difftastic** when the file exists on both sides and both versions are
   valid UTF-8. `internal/difftastic` writes them to a scratch directory as
   `old/<name>` and `new/<name>`, keeping the file's name because difftastic
   picks the grammar from it, and runs:

   ```sh
   DFT_UNSTABLE=yes difft --display json --color never old/<name> new/<name>
   ```

   The JSON display is unstable in difftastic and refused without
   `DFT_UNSTABLE`. The scratch directory is removed afterwards.
5. **Keep the answer** for the rest of the review. The review's commits never
   change, and difftastic takes over a second on a long file, so asking for
   the same file again answers from memory, without running `difft`. The
   app asks for every file of a path as the path opens, so its later steps
   are ready by the time the reviewer reaches them.
4. **Fall back** to the line diff in `internal/core` when difftastic isn't on
   `PATH`, fails, can't be decoded, or the text isn't valid UTF-8, and log
   `diff.line_fallback` with the reason. The answer's `engine` says which one
   ran. Added and deleted files always use the line diff: there is nothing to
   compare them with.

## The change

A feature branch documents `CreateUser`, changes what it returns, and deletes
`DeleteUser`. `git diff -U0 main feature`, which is what `review/open` reads:

```diff
@@ -2,0 +3 @@ package api
+// CreateUser checks the name first.
@@ -4 +5 @@ func CreateUser(name string) error {
-	return nil
+	return validate(name)
@@ -6,2 +6,0 @@ func CreateUser(name string) error {
-
-func DeleteUser() {}
```

## With difftastic

What `difft` prints for the two versions, cut to one of its three entries. Its line numbers
start at 0, and each change is a byte range in its line:

```json
{"aligned_lines": [[0,0],[1,1],[null,2],[2,3],[3,4],[4,5],[5,null],[6,null],[7,6]],
 "chunks": [[
   {"lhs": {"line_number": 3, "changes": [{"start": 8, "end": 11, "content": "nil", "highlight": "keyword"}]},
    "rhs": {"line_number": 4, "changes": [{"start": 8, "end": 16, "content": "validate", "highlight": "normal"},
                                          {"start": 16, "end": 17, "content": "(", "highlight": "delimiter"},
                                          {"start": 17, "end": 21, "content": "name", "highlight": "normal"},
                                          {"start": 21, "end": 22, "content": ")", "highlight": "delimiter"}]}}
 ]],
 "language": "Go", "status": "changed"}
```

The server's answer, one line on stdout:

```json
{"jsonrpc":"2.0","id":3,"result":{"engine":"difftastic",
 "oldLines":["package api","","func CreateUser(name string) error {","\treturn nil","}","","func DeleteUser() {}"],
 "newLines":["package api","","// CreateUser checks the name first.","func CreateUser(name string) error {","\treturn validate(name)","}"],
 "rows":[[1,1],[2,2],[null,3],[3,4],[4,5],[5,6],[6,null],[7,null]],
 "oldChanges":[{"line":4,"spans":[[8,11]]},{"line":7,"spans":[[0,4],[5,15],[15,16],[16,17],[18,19],[19,20]]}],
 "newChanges":[{"line":3,"spans":[[0,36]]},{"line":5,"spans":[[8,16],[16,17],[17,21],[21,22]]}]}}
```

- **Lines are 1-based**: difftastic's `[2,3]` is the row `[3,4]`.
- **The last aligned pair, `[7,6]`, is gone.** difftastic counts the empty
  line after each version's final newline; the answer's lines don't, so a
  row that would point past the last line drops that side, and a row with
  neither side is dropped.
- **Only what changed is marked.** In `return nil` that is `nil`, bytes 8 to
  11; `return` is the same on both sides and stays unmarked. The deleted blank
  line 6 isn't marked at all: difftastic compares syntax, and a blank line has
  none.
- **Spans for one line from several entries are merged** and sorted by start.

When difftastic finds no change in the syntax, such as a function reformatted
from one line onto three, it reports `"status": "unchanged"`. The rows are then
lined up by git's hunks, as in the line diff below, and no line is marked: the
client can show the change as formatting only.

## Without difftastic

The same request with only `git` on `PATH`. The server logs:

```
level=INFO msg=diff.line_fallback request=3 method=review/fileDiff path=api/users.go reason="running difft: exec: \"difft\": executable file not found in $PATH"
```

and answers:

```json
{"jsonrpc":"2.0","id":3,"result":{"engine":"line",
 "oldLines":["package api","","func CreateUser(name string) error {","\treturn nil","}","","func DeleteUser() {}"],
 "newLines":["package api","","// CreateUser checks the name first.","func CreateUser(name string) error {","\treturn validate(name)","}"],
 "rows":[[1,1],[2,2],[null,3],[3,4],[4,5],[5,6],[6,null],[7,null]],
 "oldChanges":[{"line":4,"spans":[[1,11]]},{"line":6,"spans":[]},{"line":7,"spans":[[0,20]]}],
 "newChanges":[{"line":3,"spans":[[0,36]]},{"line":5,"spans":[[1,22]]}]}}
```

The rows come from the hunks:

- **Lines outside hunks pair one to one**, in order.
- **Inside a hunk, removed and added lines pair in order**, and the shorter
  side gets `null`: `-4 +5` pairs old 4 with new 5; `-2,0 +3` adds new 3
  with nothing beside it.
- **An empty side starts after the line it names.** In `@@ -2,0 +3 @@` the
  old side has no lines and `2` is the line before the change, so the added
  line sits between old 2 and old 3.

Every line in a hunk is a change, marked from its first non-space byte to its
end: `\treturn nil` from byte 1. The blank line 6 is changed but has nothing
to mark, so its spans are empty.

The rows are the same here as with difftastic. They can differ elsewhere:
difftastic pairs lines by matching their syntax, git by where its hunks fall.

## Errors

| Request | Answer |
| --- | --- |
| `review` that isn't open | 1004, review not found |
| `path` the review doesn't change, or one it ignores | 1007, file not in review |
| `path` of a binary file | 1008, binary file |
| `path` of a file over 16 MiB on either side | 1010, file too large, with the side and its size |
| No `review` or no `path` | -32602, invalid params |
| git can't read a version | -32603, logged with git's message |
