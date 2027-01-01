# Listing a review's commits

`review/commits` answers with the commits a review covers, so a client can
show the branch's history and let the reviewer narrow the review to some of
it. This document follows a real session: the one git command the server
runs, what git writes, the answer, and the errors.
[`protocol.md`](protocol.md#reviewcommits) is the reference for every field.

The server does three things:

1. `internal/protocol` parses the params (`ParseReviewParams`, shared with
   `review/close`, since both take only `review`).
2. `internal/git` lists the commits from the review's merge base to its head
   (`Repo.Log`).
3. `internal/server` converts them to protocol types and answers.

## The example repository

A feature branch with two commits, while `main` moved on with a third:

```
* e702535 test(api): cover empty names
* 4096aa4 feat(api): validate user names
| * 44352cf main moves on
|/
* a858e4a initial
```

The review was opened with `base` `main` and `head` `feature`, so its merge
base is `a858e4a`.

## The session

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/commits", "params": {"review": "r1"}}
```

### The git command it runs

One, over the range from the merge base to the head, both already resolved
to full ids when the review was opened:

```sh
git -C <repo> -c core.quotePath=true --no-pager log -z --reverse --no-color \
  --format=tformat:%H%x00%h%x00%s%x00%an%x00%cI%x00%P \
  --end-of-options a858e4a1c6949f5de990fdbaae9f8a62fae5029c..e7025356d9850fc8fc68ce125bdf5357fe9a2026
```

- `A..B` is every commit reachable from B but not from A: the branch's own
  commits. `44352cf` on `main` isn't reachable from the head, so it's left out.
- `--reverse` puts the oldest first, the order the branch was written in.
- Each commit is six fields: full id, abbreviated id, subject, author name,
  committer date in strict ISO 8601, and the ids of its parents. `%x00` puts a NUL between fields, and
  `-z` puts one after each commit. A commit message can't hold a NUL, so no
  subject can break the split, whatever characters it has.

What git writes, with each NUL shown as `\0`:

```
4096aa4ed27d10bca4b0b8f4db8764466e92d7a5\04096aa4\0feat(api): validate user names\0Ana Lima\02026-12-09T22:19:38+00:00\0a858e4a1c6949f5de990fdbaae9f8a62fae5029c\0e7025356d9850fc8fc68ce125bdf5357fe9a2026\0e702535\0test(api): cover empty names\0Ana Lima\02026-12-09T22:19:38+00:00\04096aa4ed27d10bca4b0b8f4db8764466e92d7a5\0
```

`Repo.Log` splits on NUL and takes the fields six at a time. A count that
isn't a multiple of six is an error, not a shorter list.

### The answer

```json
{
  "commits": [
    {"id": "4096aa4ed27d10bca4b0b8f4db8764466e92d7a5", "short": "4096aa4",
     "subject": "feat(api): validate user names", "author": "Ana Lima",
     "date": "2026-12-09T22:19:38+00:00"},
    {"id": "e7025356d9850fc8fc68ce125bdf5357fe9a2026", "short": "e702535",
     "subject": "test(api): cover empty names", "author": "Ana Lima",
     "date": "2026-12-09T22:19:38+00:00"}
  ]
}
```

- **`short`** is git's abbreviation: at least 7 characters, longer when the
  repository needs more to keep it unique. A client shows it; `id` is what it
  sends back.
- **`subject`** is the message's first line; the body isn't sent.
- **`date`** is when the commit was made, not when it was first written: a
  rebased commit has the date of the rebase.

## A branch that merged main

If the branch merged `main` back in, the merge base moves:

```
*   c2be2ec Merge main into feature
|\
| * 44352cf main moves on
* | e702535 test(api): cover empty names
* | 4096aa4 feat(api): validate user names
|/
* a858e4a initial
```

`main`'s tip, `44352cf`, is now reachable from both sides, so it's the merge
base, and the server runs `log` over `44352cf..c2be2ec`. The answer lists
`4096aa4`, `e702535` and the merge commit `c2be2ec`, oldest first. `main moves
on` came in through the merge but belongs to `main`, so it isn't listed. Merge
commits are listed like any other.

## Narrowing a review

The answer is a list, not a new state on the server. To review only some of
the commits, a client opens a new review over that range: `base` `4096aa4` and
`head` `e702535` review only `e702535`. That review has its own id, files and
paths, and closing it leaves the first one as it was.

## When it fails

```json
{"jsonrpc": "2.0", "id": 4, "error": {"code": 1004, "message": "no open review r7"}}
{"jsonrpc": "2.0", "id": 5, "error": {"code": -32602, "message": "missing field: review"}}
```

| Request | Answer |
| --- | --- |
| A `review` that isn't open in this session | 1004, review not found |
| No `review` | -32602, invalid params |
| git fails, such as a repository deleted while the review was open | -32603, logged with git's message |
