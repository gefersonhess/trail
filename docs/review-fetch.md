# Opening a pull request

`review/open` with `fetch` reviews commits the repository doesn't have yet,
such as a pull request: the server fetches `base` and `head` from a remote
before resolving them. This document follows a real session: the git
commands the server runs, where the fetched refs land, how a token reaches
git, and the errors. [ADR 0013](adr/0013-fetch-with-a-read-only-token.md) has
the reasons; [`protocol.md`](protocol.md#reviewopen) is the reference.

A client finds the pull request on GitHub with the reviewer's own
credentials, such as `gh pr view 123 --json baseRefName`, and then asks the
server to fetch and open it. Everything after the fetch is the same as any
review, described in [review-open.md](review-open.md).

## The example

A repository playing GitHub has `main` and pull request 123's head, which
like on GitHub is a ref under `refs/pull/` that no branch points at:

```
4a9d551 commit  refs/heads/main
83fad65 commit  refs/pull/123/head
```

The reviewer's clone has it as `origin` and has only `main`:

```
4a9d551 commit  refs/heads/main
4a9d551 commit  refs/remotes/origin/main
```

The server runs with a token, as it would for a private repository:

```sh
TRAIL_GITHUB_TOKEN=github_pat_... trail-server
```

and logs, without the token:

```
level=INFO msg=server.started version=... github_token=true
```

## The session

```json
{"jsonrpc": "2.0", "id": 2, "method": "review/open",
 "params": {"repo": {"path": "/home/you/work/api"}, "fetch": "origin",
            "base": "main", "head": "refs/pull/123/head"}}
```

### The git commands it runs

First, that `origin` is a remote of the repository:

```sh
git -C <repo> -c core.quotePath=true --no-pager remote
```

Then, for each name, that git can store it where it will go. A name starting
with `-` or `+` is refused before this, since git would read it as an option or
a forced refspec:

```sh
git -C <repo> ... check-ref-format refs/trail/fetch/origin/main
git -C <repo> ... check-ref-format refs/trail/fetch/origin/pull/123/head
```

Then one fetch for both:

```sh
git -C <repo> -c core.quotePath=true --no-pager \
  -c credential.helper= \
  -c 'credential.https://github.com.helper=!f() { test "$1" = get || return 0; echo username=x-access-token; echo "password=$TRAIL_GIT_TOKEN"; }; f' \
  fetch --quiet --no-tags --no-write-fetch-head --refmap= --end-of-options origin \
  +main:refs/trail/fetch/origin/main \
  +refs/pull/123/head:refs/trail/fetch/origin/pull/123/head
```

- **The refspecs** store each name under `refs/trail/fetch/origin/`, with a
  leading `refs/` dropped. `+` lets a later fetch move them when the pull
  request is pushed again.
- **`--refmap=`**, empty, stops git from also updating
  `refs/remotes/origin/main`, which it otherwise does for a name the remote's
  configured refspec covers. **`--no-tags`** fetches no tags, and
  **`--no-write-fetch-head`** leaves `FETCH_HEAD` alone.
- **The credential arguments** appear only when the server has a token.
  `credential.helper=` empties the list of helpers git would use, and the next
  one adds a helper for `https://github.com` alone. It answers with the token
  from `TRAIL_GIT_TOKEN`, a variable set in this one git process's
  environment: the token isn't on the command line, which other users of the
  machine can see. GitHub takes any username with a token as the password.
  For any other remote, here a directory on disk, the helper isn't asked.

Then the review resolves the fetched refs and goes on as usual:

```sh
git -C <repo> ... rev-parse --verify --quiet --end-of-options refs/trail/fetch/origin/main^{commit}
git -C <repo> ... rev-parse --verify --quiet --end-of-options refs/trail/fetch/origin/pull/123/head^{commit}
```

### The answer

The same as any `review/open`, here:

```json
{"review": "r1",
 "commits": {"base": "4a9d551ee399ea0c78737920aef06400810d0371",
             "head": "83fad654aefddca648cb28706babaaa24dc04421",
             "mergeBase": "4a9d551ee399ea0c78737920aef06400810d0371"},
 "files": [{"path": "api/users.go", ...}],
 "nodes": [{"id": "go:api.CreateUser", ...}], ...}
```

### What changed in the repository

```
4a9d551 commit  refs/heads/main
4a9d551 commit  refs/remotes/origin/main
4a9d551 commit  refs/trail/fetch/origin/main
83fad65 commit  refs/trail/fetch/origin/pull/123/head
```

Two refs under `refs/trail/fetch/`, and the objects they need. The branch,
the remote-tracking ref, the tags, the work tree and `HEAD` are as they were.
The refs stay until removed: `git for-each-ref refs/trail/` lists them, and
`git update-ref -d <ref>` removes one.

## The token

The server reads `TRAIL_GITHUB_TOKEN` once at startup and removes it from its
environment, so gopls, difftastic and git don't inherit it. Git gets it only
for a fetch, as above. It never appears in a command line, a log, an error or
an answer: in this session, the token's text is in neither the server's log
nor the list of git commands it ran.

Without the token, the fetch runs with git's own credentials: a credential
helper or SSH keys the machine has. That's enough for public repositories and
SSH remotes. The scopes the token needs are in the
[README](../README.md#the-tokens-scopes) and ADR 0013: a fine-grained token
with read-only Contents on the reviewed repositories, and nothing else.

## When it fails

The real answers from the same session:

```json
{"jsonrpc":"2.0","id":3,"error":{"code":1011,"message":"fetching from upstream: no such remote"}}
{"jsonrpc":"2.0","id":4,"error":{"code":1011,"message":"fetching from origin: fetch failed: git: exit status 128: fatal: couldn't find remote ref refs/pull/999/head"}}
{"jsonrpc":"2.0","id":5,"error":{"code":1011,"message":"fetching from origin: fetch failed: not a name git can fetch"}}
```

| Request | Answer | Runs git |
| --- | --- | --- |
| A remote the repository doesn't have | 1011 | only `git remote` |
| A ref the remote doesn't have | 1011, with git's message | the fetch, which stops before storing anything |
| A name that isn't a ref, such as `main:refs/heads/main` or `a..b` | 1011 | `git remote` and `check-ref-format`, never the fetch |
| A name starting with `-` or `+`, such as `--upload-pack=...` or `+main` | 1011 | only `git remote` |
| Credentials the remote refuses, or none for a private repository | 1011, with git's message | the fetch |
| A fetched ref that isn't a commit | 1003, commit not found | |

A fetch is bounded by the request: a client that disconnects or a server
shutting down cancels it.
