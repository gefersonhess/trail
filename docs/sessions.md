# trail sessions: a review as questions and answers

`trail sessions` runs reviews for the web page in Pi Roam
([ADR 0044](adr/0044-one-set-of-rules-two-screens.md)). It reads and writes one
JSON object per line. A line names the screen it is about, so one process serves
everybody. A screen is a review, a person's list of pull requests, or a
discussion. One that only follows what needs a person is in
[ADR 0043](adr/0043-a-page-for-pi-roam.md#the-inbox-row).

Only the plugin talks to it. It says who the person is and has checked it, so
nothing here may come from a browser unchecked.

## Opening a review

```json
{"screen": "r1", "review": {"person": "p1", "tokens": [{"host": "github.com", "token": "…"}], "pull": {"host": "github.com", "repo": "acme/shop", "number": 12}}}
```

`"discuss": true` says that the plugin has an agent to talk to
([Talking to the agent](#talking-to-the-agent)). `folder` takes the place of `pull` to review a folder's own changes. `"own": true`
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
| `notes` | What the reviewer wrote for themself on lines, each with its `id`, `path`, `side`, `line`, `endLine` and `body`. `gone` says that the line's text isn't there any more. |
| `facts` | What to know before reading any code: `checks`, the ones that failed, with `name` and `url`; `reason`, why the pull request is in the inbox; `why`, what the reviewer wrote about it; `untested`, the names of changed functions no test reaches; `quiet` when what was pushed since the last review left the change as it was; and the entries of `api` and `dependencies` that [`review/projections`](protocol.md) lists. |
| `commits` | The `commits` of the whole change, oldest first, as `review/commits` lists them. `since` is how many came after the last review, when it was of one of them. `run` is the `first` and `last` commit on screen when it isn't all of them; a thread then has a `line` only when `last` is the newest. |
| `ai` | What is between the reviewer and the agent, which nobody else sees: `findings`, what the agent suggests, each with its `state` (`kept`, `dismissed` or none yet); `asked`, the questions with their answers; the agent's `overview`, `older` when it is about an earlier commit. `blocked` says why no agent gets this code, and `canAllow` that the reviewer can change that. `missed` has the commits and comments `since` a last visit more than 7 days ago, without commits that only merge the base. |
| `settings` | What the reviewer set for every review and for their list: `layout` (`unified` or `side-by-side`), `tint`, `seenOnScroll`, the `instructions` for an AI review, the patterns of `files` left out of reviews, and the `titles`, `labels` and `authors` left out of the list. |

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
| `hover` | `path`, `side`, `line`, `at` | What the language server says about the name there, as markdown `text`; empty when it says nothing. |
| `image` | `path`, `side` | A picture of the repository as a PNG: `data` in base64, `width` and `height`. |
| `definition` | `path`, `side`, `line`, `at` | The `places` that declare the name, each as `path`, `side`, `line` and `at`. One outside the repository has `library`, and its whole `text` when trail reads it. |
| `seen` | `hunks`, `seen` | Marks them. |
| `place` | `node`, `file`, `side`, `line` | Remembers where the reviewer is. |
| `draft` | `id` to change one, else `path`, `side`, `line` and `endLine`, or `thread` for a reply; `kind`, `body`, `leftOut` | Keeps a comment for the review. Answers with its `id`. |
| `undraft` | `ids` | Takes drafts away. |
| `note` | `id` to change one, else `path`, `side`, `line` and `endLine`; `body` | Keeps a note that only the reviewer sees. An empty `body` takes it away. |
| `summary` | `verdict`: `comment`, `approve`, `request-changes` or `draft`; `body` | What the review says as a whole. |
| `send` | | Sends the review to GitHub: the replies, then everything else as one review. Answers with its `url` and how many comments were `sent`. |
| `post` | as `draft`, and `resolve`: `true` or `false` | Posts one comment or reply now, and resolves its thread or opens it again. |
| `resolve` | `thread`, `resolved` | Resolves a thread, or opens it again. |
| `markdown` | | The review as `text` to paste anywhere. |
| `scope` | `scope`: `uncommitted` or `branch` | Changes what a folder's review covers. |
| `commits` | `first`, `last`, or neither | Reviews only the commits from one to the other, or the whole change again. What was seen and written stays. `send`, and `post` on the base side, wait for the whole change. |
| `refresh` | | Asks GitHub, or reads the folder, now. |
| `why` | `text` | Keeps the reviewer's own line on why they review this. An empty one takes it away. |
| `question` | `text`; what it is about: `path`, `side`, `line` and `endLine`, or a `thread`, a `draft` or a `finding`, or nothing for the whole change; `kind`: none, `review`, `note`, `fix`, `comments`, or `draw` with the id of a path in `route`; `othersMayRead` | Asks the agent. Answers with the question's `id` and the `session` of the chat, or with `othersCanRead` when nothing was sent because others can open that chat. |
| `chat` | | Opens the chat without a word. Answers with its `session`. |
| `answered` | `id`, `answer` or `failed` | Brings the agent's answer from the chat. |
| `deeper` | `id` | The reviewer went on with a question in the chat. |
| `forget` | `id` | Takes a question away. |
| `finding` | `id`, `state`: `dismissed` or empty | Discards what the agent suggested, or brings it back. `draft` and `post` take the id as `finding`, which keeps it. |
| `settings` | any of the part's settings | Changes those, in `config.toml`. Every open review and the terminal app follow within seconds; a changed list of files opens the review anew behind the one on screen. |
| `allow` | | Lets the host's code go to an agent. Kept in `config.toml`. |

Only `send`, `post` and `resolve` write to GitHub, one at a time. What GitHub
took leaves the drafts. When it took a review without saying so, trail looks for
it on the pull request before it says that sending failed.

Positions in a line count UTF-16 units, as JavaScript does.

## The list of pull requests

```json
{"screen": "l1", "list": {"person": "p1", "tokens": [{"host": "github.com", "token": "…"}]}}
```

It is told and asked like a review, and has these parts:

| Part | What is in it |
| --- | --- |
| `list` | `pulls`, in order of how pressing they are, each with its `section` (`waiting`, `requested`, `yours`, `watching` or `done`), the `event` that brought it there with its `tone` (`urgent`, `new`, `bad` or `quiet`) and a `reason` in words, its `checks` with the names of the `failing` ones, the `commits` since the last review, the `answers` it got, and its `size` once measured. `problem` says why there is no list. |
| `hosts` | The hosts with their `repos`, and for each what to `watch` (`all` or `involved`), what to `notify` about (`requests`, `replies`, `pushes`), and whether `drafts` and `discussions` are listed. `ai` allows the host's code to go to an agent. `listed` is false for a host nothing was set for, `polled` is when GitHub was last asked, and `error` why it didn't answer. |
| `settings` | As in a review. |

| Method | Params | What it does |
| --- | --- | --- |
| `done` | `host`, `repo`, `number`, `done` | Takes it off the list until it changes. |
| `mute` | `host`, `repo`, `number`, `muted` | Stops its alerts. |
| `size` | `host`, `repo`, `number` | Opens it to count its paths, its changed functions and the changes no test reaches. |
| `settings` | any of the part's settings | Changes those. |
| `follow`, `unfollow` | `host`, `repo` | Adds or removes a repository. Its pull requests go with it. |
| `repo` | `host`, `repo`, and any of `watch`, `notify`, `drafts`, `discussions` | Changes what is listed of it. An empty `notify` means no alerts. |
| `host` | `host`, `ai` | Lets its code go to an agent, or not. |
| `forgetHost` | `host` | Removes it with its repositories. |

What is changed here is in the person's `config.toml`, which the terminal app
reads again when it changes.

## A discussion

```json
{"screen": "d1", "discussion": {"person": "p1", "tokens": [{"host": "github.com", "token": "…"}], "discuss": true, "pull": {"host": "github.com", "repo": "acme/shop", "number": 418}}}
```

`pull` names the GitHub discussion. It has one part, `discussion`:

| Field | What is in it |
| --- | --- |
| `read`, `problem` | Whether GitHub gave it, and why not when it didn't. |
| `title`, `url`, `author`, `body`, `at`, `category`, `labels`, `closed`, `locked` | The discussion itself. |
| `viewer` | Who the token belongs to. |
| `threads` | Each top-level comment with its replies as `comments`, how many are `unread`, whether it is the `answer`, and `canAnswer` when the viewer may make it one. A comment can be `edited`, `hidden` or `deleted`. |
| `drafts` | What isn't sent yet, in the order it goes out. It has the `thread` it replies to, or starts one. `suggested` ones are the agent's and never go out as they are. |
| `sending` | True while GitHub takes something. |
| `ai` | `blocked` and `canAllow`, as in a review. |

| Method | Params | What it does |
| --- | --- | --- |
| `draft` | `id` to change one, else `thread` or nothing; `body` | Keeps a reply or a comment. Changing a suggested one makes it the person's. |
| `undraft` | `ids` | Takes them away. |
| `send` | | Posts the person's drafts in order, and stops at the first that fails. |
| `post` | as `draft` | Posts one now. |
| `read` | `thread`, or empty to only clear the list's mark | Marks the thread read. |
| `answer` | `thread`, `answer` | Makes it the answer, or no longer. |
| `question` | `thread` or nothing, `text`, `othersMayRead` | Asks the agent for an answer, which comes as a suggested draft. |
| `chat`, `allow`, `refresh` | | As in a review. |

## Talking to the agent

The agent is the one of a Pi Roam session: the pull request's own chat, or the
session whose folder is reviewed. trail says what the reviewer asks, and the
plugin puts it in that chat in their name:

```json
{"screen": "r1", "discuss": {"id": 3, "host": "github.com", "repo": "acme/shop", "number": 12, "title": "Retry", "url": "…", "head": "4f1c…", "about": "main.go:26 to 31", "material": "The code there: …", "text": "Why three times?", "folder": "/…/checkouts/shop-12", "ask": "q9"}}
{"screen": "r1", "discussed": {"id": 3, "session": "s1"}}
```

`folder` is the pull request's checkout, where its chat works. Without it the line
is for the session under review. An empty `text` only opens the chat. `discussed`
has `othersCanRead` when nothing was said, or `error`.

`ask` names the question. The plugin keeps it on the message, so the page finds
the answer in the chat: what the agent ended that turn with. It sends it back
with `answered`.

The agent reads the review the same way, while it is open:

```json
{"screen": "r1", "ask": {"id": "a1", "diff": "main.go", "othersCanRead": false}}
{"screen": "r1", "answer": {"id": "a1", "text": "  12 func total() int {\n…"}}
```

`read` gives the whole review as text, `diff` one file, and `suggest` adds
findings, which only the reviewer turns into comments.
