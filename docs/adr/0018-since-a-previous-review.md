# "Since your review" is a status per declaration and file

- Feature Name: `since_a_previous_review`
- Start Date: 2026-12-12
- RFC PR: [gefersonhess/trail#83](https://github.com/gefersonhess/trail/pull/83)
- Tracking Issue: [gefersonhess/trail#72](https://github.com/gefersonhess/trail/issues/72)

## Summary
[summary]: #summary

A reviewer coming back to a pull request wants to read only what changed since
their last review. `review/open` takes the head they last reviewed as
`previous`, and each node and file gains `since`: `new`, `changed` or
`unchanged`, from comparing the declaration's text, or the file's blob, at the
previous head and at the head. The review itself, its diff and its paths, is
unchanged.

## Motivation
[motivation]: #motivation

The obvious answer is a diff from the previous head to the new one. It breaks
on the commonest workflow: the author rebases the branch onto a newer main.
That diff then shows everything main gained in between as if the author wrote
it, and a force-push makes the previous head hard to relate to the new one at
all.

Comparing each declaration on its own doesn't care how the branch got from one
head to the other.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```json
{"method": "review/open", "params": {"repo": {"path": "/src/api"}, "base": "main",
  "head": "feature", "previous": {"head": "a41c9e2"}}}
```

Each node and file in the answer then says whether it is `new` since
`a41c9e2`, `changed` since, or `unchanged`. The app filters the tree and the
steps to new and changed ones, and folds the rest as "unchanged since your
review".

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- A node is `new` when no declaration with its id was in its file at the
  previous head, `changed` when one was with different text, and `unchanged`
  when the text is the same. A deleted node is `changed` if it still existed at
  the previous head, `unchanged` if it was already gone.
- A file is `new` when it didn't exist at the previous head, `changed` when its
  content differs, `unchanged` otherwise.
- An unknown `previous.head` is error 1003, as for `base` and `head`.
- Without `previous`, no `since` appears.

## Drawbacks
[drawbacks]: #drawbacks

- A declaration that moved to another file counts as new.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Diff previous head to head.** Wrong after a rebase, as above.
- **Range-diff.** Handles rebases of commit series, but answers per commit,
  not per declaration, and fails on squashed or rewritten history.

## Prior art
[prior-art]: #prior-art

- GitHub's "changes since your last review" diffs heads and shares the rebase
  problem.
- `git range-diff` compares commit series.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Following a declaration across a rename.

## Future possibilities
[future-possibilities]: #future-possibilities

- The same comparison for comments: which of a reviewer's comments sit on
  lines that changed since.
