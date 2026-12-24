# Errors open one box

- Feature Name: `error_box`
- Start Date: 2026-12-24
- RFC PR: [gefersonhess/trail#200](https://github.com/gefersonhess/trail/pull/200)
- Tracking Issue: none

## Summary
[summary]: #summary

Every failure in the app opens the same box, over any screen, and stays until
the reviewer closes it. Notices only say what was done, or that a key has
nothing to do.

## Motivation
[motivation]: #motivation

Errors were shown in whatever way each screen picked: a notice the next key
cleared, a gray line in a pane, a red one with or without `error:` before it.
A send that failed could be gone before it was read. Some never showed: when
the saved drafts or the projections didn't load, only the log said so, or
nothing did.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Call `a.fail("send the review", err)` in `Update`, or return a `failedMsg` from
a command. The box puts "couldn't" before the first part. Use `a.refuse` when
there is no error value but nothing will work until the reviewer changes
something, such as choosing an AI agent.

Use a notice for the rest: `posted`, `no call on this line`, `not found: foo`.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `internal/tui/failures.go` holds all of it. `fail` also logs, so callers
  don't.
- `esc`, `⏎`, `q`, `-` and a click close the box, `y` copies it, and other keys
  do nothing. While a text box has the keys it keeps them, except `esc`.
- Errors that arrive while the box is open join it. The same one isn't added
  twice.
- What repeats by itself interrupts once, when it starts to fail: a host's
  polls, reading the inbox, saving the review.
- A pane left empty by an error shows the reason through `styles.failed`.
- An image that can't be drawn shows why in its place and opens no box: a
  README can have many.
- Failing to close a review the reviewer already left is only logged.

## Drawbacks
[drawbacks]: #drawbacks

A box interrupts, even for a failure in the background that can wait.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **A notice that stays until dismissed.** It has room for two lines, and
  looks like the notices that aren't errors.
- **A list of errors on a screen of its own.** One more place to look, when the
  problem is not seeing them.

## Prior art
[prior-art]: #prior-art

lazygit shows every error in a panel over the screen that `esc` closes.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

A key in the box that tries again.
