# Notes are their own list, never comments

- Feature Name: `local_notes`
- Start Date: 2026-12-24
- RFC PR: [gefersonhess/trail#189](https://github.com/gefersonhess/trail/pull/189)
- Tracking Issue: none

## Summary
[summary]: #summary

A reviewer can write notes on lines that only they see. Notes are kept in the
review state in a list of their own, apart from comments, and they find their
line again by its text after new commits.

## Motivation
[motivation]: #motivation

While reading a change, a reviewer wants to write down things that aren't for
the author: a question to check later, what a function turned out to do. The
only private text trail had was "why you're here", one per review. The `note`
comment kind looks private but is sent to GitHub like any other comment.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

`gn` in the diff writes a note on the cursor's line or the selected lines, and
on a line with a note edits it. Saving it empty deletes it. The note shows
under its line, and the overview lists every note of the review.

Code that sends, posts, copies or counts comments never needs to think about
notes, because it never sees them.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `store.ReviewState.Notes` holds them, under the same key as the rest of the
  review state. The server and the protocol don't change
  ([ADR 0003](0003-clients-own-review-state.md)).
- A note stores its lines and the text of its last line. When the file's diff
  loads, the app looks for that text, nearest to the saved line, on the note's
  side. The saved line is not rewritten.
- When the text is gone, the note shows at its old line, or the file's last
  line if that is shorter, marked `its line changed`.
- Notes are not part of any prompt sent to the AI.

## Drawbacks
[drawbacks]: #drawbacks

- Text that repeats, such as `}`, can match a different line than the one the
  note was written on.
- A note on a file that later leaves the change is listed on the overview but
  has no line to edit or delete it from.
- An older trail that saves the same review drops its notes, since it doesn't
  know the field.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **A private flag or kind on `Comment`.** Less code, but every place that
  sends, posts or copies comments would have to check it, and missing one
  posts a private note to GitHub.
- **A separate table in the store.** Useful for searching notes across
  reviews, which nothing needs yet.

## Prior art
[prior-art]: #prior-art

GitHub's pending review comments are private only until the review is
submitted, which is the confusion this avoids.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

- Notes on functions, files, threads, AI findings and discussions.
- A mark on inbox rows that have notes.
