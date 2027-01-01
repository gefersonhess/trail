# trail sessions: a review as questions and answers

`trail sessions` runs reviews for the web page in Pi Roam
([ADR 0044](adr/0044-one-set-of-rules-two-screens.md)). It reads and writes one
JSON object per line. A line names the screen it is about, so one process serves
everybody. This page covers a review. The lines that draw the older page are in
[ADR 0043](adr/0043-a-page-for-pi-roam.md).

Only the plugin talks to it. It says who the person is and has checked it, so
nothing here may come from a browser unchecked.

## Opening a review

```json
{"screen": "r1", "review": {"person": "p1", "tokens": [{"host": "github.com", "token": "…"}], "pull": {"host": "github.com", "repo": "acme/shop", "number": 12}}}
```

`folder` takes the place of `pull` to review a folder's own changes. `"own": true`
uses the sign-in and the settings of whoever runs the process.

`{"screen": "r1", "end": true}` closes it, and the last line of a screen is
`{"screen": "r1", "end": true}`, with `error` when it couldn't go on.

## What the page is told

A part comes when it changes, whole:

```json
{"screen": "r1", "parts": {"about": {"title": "Double the total", "status": "walking", "done": 3, "total": 9, "newer": false, "problems": []}}}
```

| Part | What is in it |
| --- | --- |
| `about` | Title, the pull request (with `state`: `OPEN`, `CLOSED` or `MERGED`) or the folder, and `status`: `opening`, `loading` (the language server), `walking` (finding callers, `done` of `total`), `ready` or `failed` with `error`. `newer` is true while a newer version opens behind this one. `problems` are sentences for the reader. |
| `outline` | The change: `files`, `hunks`, `nodes`, `paths` with the rows of the call tree, `groups` of files on no path, `hidden` files, `stops` and `callers`. `review` is its id. |
| `marks` | `seen`, the ids of the hunks seen, and `place`, the line the reviewer was last on. |
| `threads` | `viewer`, who the token belongs to, and the pull request's `threads` with their `comments`. Only for a pull request, once GitHub answered. |
| `drafts` | `drafts`, the comments and replies not sent yet, in the order they go out; `verdict` and `body` of the review; `sending` while GitHub takes something; `reviewed` once a review went out at the commit on screen. A draft has `thread` when it is a reply, `leftOut` when the next send skips it, and `adrift` when its line's text is gone. |

`stops` are the changes in the order of their numbers. Number 1 is the first.
`callers` are who calls each function, in the order the tree shows them:

```json
{"stops": [{"path": 0, "row": 2, "node": "go:shop.total", "file": "main.go"}, {"path": -1, "row": -1, "file": "notes.txt", "group": "unpathed"}],
 "callers": {"go:shop.total": [{"path": 0, "node": "go:shop.checkout", "lines": [8]}, {"path": 0, "node": "go:shop.refund", "lines": [10]}]}}
```

A push, or an edit in the folder, opens the new version behind the one on screen.
It takes its place once its call paths are in, as a new `outline`. What was seen
stays seen, by hunk. A change made in the terminal app or another tab comes as
`marks`.

## What the page asks

```json
{"screen": "r1", "call": {"id": 7, "method": "names", "params": {"path": "main.go"}}}
{"screen": "r1", "result": {"id": 7, "value": {"review": "r-1", "names": {"go:shop.total": {"side": "head", "line": 12, "at": 5, "end": 10}}, "calls": [{"from": "go:shop.checkout", "to": "go:shop.total", "line": 8, "at": 29, "end": 34}]}}}
```

A call that can't be answered has `error` in place of `value`. Answers come in any
order.

| Method | Params | Answer |
| --- | --- | --- |
| `lines` | `path` | The file from top to bottom. Each line has `k` (`same`, `add`, `del`), `o` and `n` its numbers, `t` its text, `r` its pair side by side, `c` when it has changed words and `s` where they are. |
| `names` | `path` | Where the file's functions are named, and the calls it makes into the review. `at` is -1 when the line doesn't name the function. |
| `seen` | `hunks`, `seen` | Marks them. |
| `place` | `node`, `file`, `side`, `line` | Remembers where the reviewer is. |
| `draft` | `id` to change one, else `path`, `side`, `line` and `endLine`, or `thread` for a reply; `kind`, `body`, `leftOut` | Keeps a comment for the review. Answers with its `id`. |
| `undraft` | `ids` | Takes drafts away. |
| `summary` | `verdict`: `comment`, `approve`, `request-changes` or `draft`; `body` | What the review says as a whole. |
| `send` | | Sends the review to GitHub: the replies, then everything else as one review. Answers with its `url` and how many comments were `sent`. |
| `post` | as `draft`, and `resolve`: `true` or `false` | Posts one comment or reply now, and resolves its thread or opens it again. |
| `resolve` | `thread`, `resolved` | Resolves a thread, or opens it again. |
| `markdown` | | The review as `text` to paste anywhere. |
| `scope` | `scope`: `uncommitted` or `branch` | Changes what a folder's review covers. |
| `refresh` | | Asks GitHub, or reads the folder, now. |

Only `send`, `post` and `resolve` write to GitHub, one at a time. What GitHub
took leaves the drafts. When it took a review without saying so, trail looks for
it on the pull request before it says that sending failed.

Positions in a line count UTF-16 units, as JavaScript does.
