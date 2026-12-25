# Messages show in the corner and stay in a list

- Feature Name: `messages`
- Start Date: 2026-12-24
- RFC PR: [gefersonhess/trail#200](https://github.com/gefersonhess/trail/pull/200)
- Tracking Issue: none

## Summary
[summary]: #summary

Everything the app tells the reviewer shows in the top right corner, over any
screen, without taking keys. Errors stay there until hidden. `gm` opens a list
of the errors and warnings so far, to read one in full and copy it.

## Motivation
[motivation]: #motivation

Errors were shown in whatever way each screen picked: a notice the next key
cleared, a gray line in a pane, a red one with or without `error:` before it.
A send that failed could be gone before it was read, with no way back to it.
Some never showed: when the saved drafts or the projections didn't load, only
the log said so, or nothing did.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Pick the call by what happened:

- `a.fail("send the review", err)`: it was tried and failed. "couldn't" goes
  before the first part. From a command, return a `failedMsg`.
- `a.refuse("open the file", "set $VISUAL or $EDITOR first")`: an error with no
  error value, because nothing will work until the reviewer changes something.
- `a.warn("no call on this line")`: the key had nothing to do, or not yet. From
  a command, return a `warningMsg`.
- `a.done("posted")`: it worked. From a command, return a `noticeMsg`.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `internal/tui/messages.go` holds all of it. `fail` also logs, so callers
  don't.
- The corner shows the three newest errors, each reason cut at three lines, and
  under them the last warning or `done`, which the next key clears.
- `esc` hides the errors before it goes back a level. In a text box `esc` is
  the box's, and the errors stay.
- The list keeps the last 200 errors and warnings of this run. A message that
  comes again moves to the top instead of being listed twice.
- What repeats by itself shows once, when it starts to fail: a host's polls,
  reading the inbox, saving the review.
- A pane left empty by an error shows the reason through `styles.failed`.
- An image that can't be drawn shows why in its place and nowhere else: a
  README can have many.
- Failing to close a review the reviewer already left is only logged.

## Drawbacks
[drawbacks]: #drawbacks

- The corner covers the end of the first lines of the pane under it.
- With an error showing, going back with `esc` takes one more press.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **A box in the middle that has to be closed.** Impossible to miss, but it
  stops the reviewer for a background failure that can wait.
- **Errors that leave after some seconds.** They go unread when the reviewer
  looks away, which is the problem to solve.
- **Rows at the top of the pane, as notices had.** They move the code under the
  reviewer's eyes.

## Prior art
[prior-art]: #prior-art

Neovim's notification plugins show messages in the top right corner, and
`:messages` lists the past ones.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

A key in the list that tries a failed action again.
