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
a7615fd commit  refs/heads/main
f73ce71 commit  refs/pull/123/head
```

The reviewer's clone has it as `origin` and has only `main`:

```
a7615fd commit  refs/heads/main
a7615fd commit  refs/remotes/origin/HEAD
a7615fd commit  refs/remotes/origin/main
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
a forced refspec. `70c10bfb9340275d` names this one fetch: it's random,
so two reviews fetching `main` at once each have their own refs:

```sh
git -C <repo> ... check-ref-format refs/trail/fetch/70c10bfb9340275d/origin/main
git -C <repo> ... check-ref-format refs/trail/fetch/70c10bfb9340275d/origin/pull/123/head
```

Then one fetch for both:

```sh
git -C <repo> -c core.quotePath=true --no-pager \
  -c credential.helper= \
  -c 'credential.https://github.com.helper=!f() { test "$1" = get || return 0; echo username=x-access-token; echo "password=$TRAIL_GIT_TOKEN"; }; f' \
  fetch --quiet --no-tags --no-write-fetch-head --refmap= --end-of-options origin \
  +main:refs/trail/fetch/70c10bfb9340275d/origin/main \
  +refs/pull/123/head:refs/trail/fetch/70c10bfb9340275d/origin/pull/123/head
```

- **The refspecs** store each name under `refs/trail/fetch/70c10bfb9340275d/origin/`,
  with a leading `refs/` dropped, only until they're resolved below.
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

Then it resolves the fetched refs to commits and deletes them, both in one
`update-ref --stdin` (`delete <ref>` per line), and the review goes on from
the commits as usual:

```sh
git -C <repo> ... rev-parse --verify --quiet --end-of-options refs/trail/fetch/70c10bfb9340275d/origin/main^{commit}
git -C <repo> ... rev-parse --verify --quiet --end-of-options refs/trail/fetch/70c10bfb9340275d/origin/pull/123/head^{commit}
git -C <repo> ... update-ref --stdin
git -C <repo> ... rev-parse --verify --quiet --end-of-options a7615fdc522dee18ba6edf82e643710a635810dd^{commit}
git -C <repo> ... rev-parse --verify --quiet --end-of-options f73ce71e4421196337ce400d872f99bbb0844fa9^{commit}
```

The refs are deleted whether the fetch worked or not; if deleting them fails,
the server logs `fetch.refs_not_deleted` and the review goes on.

### The answer

The same as any `review/open`, here:

```json
{"review": "r1",
 "commits": {"base": "a7615fdc522dee18ba6edf82e643710a635810dd",
             "head": "f73ce71e4421196337ce400d872f99bbb0844fa9",
             "mergeBase": "a7615fdc522dee18ba6edf82e643710a635810dd"},
 "files": [{"path": "api/users.go", ...}],
 "nodes": [{"id": "go:api.CreateUser", ...}], ...}
```

### What changed in the repository

```
a7615fd commit  refs/heads/main
a7615fd commit  refs/remotes/origin/HEAD
a7615fd commit  refs/remotes/origin/main
```

No refs: only the objects of the fetched commits were added. The branch,
the remote-tracking refs, the tags, the work tree and `HEAD` are as they
were. Nothing points at the pull request's commits now, but git keeps
unreachable objects for two weeks before `git gc` prunes them
(`gc.pruneExpire`), far longer than a review; reopening a review fetches
them again anyway. Servers before this change left their refs under
`refs/trail/fetch/<remote>/`; `git for-each-ref refs/trail/` lists them and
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
