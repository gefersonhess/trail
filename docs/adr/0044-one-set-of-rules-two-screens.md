# One set of rules, two screens

- Feature Name: `shared_review_rules`
- Start Date: 2027-01-01
- RFC PR: [#303](https://github.com/gefersonhess/trail/pull/303)
- Tracking Issue: [#268](https://github.com/gefersonhess/trail/issues/268)
- Supersedes: "One app, two ways to draw it" and "The page" in [ADR 0043](0043-a-page-for-pi-roam.md), for a review. Its rules on a session's folder, the agent's tools, sending and the terminal's own files stay.
- Keeps: people, tokens and access from [ADR 0041](0041-the-terminal-app-in-pi-roam.md), and what may reach an agent or GitHub from [ADR 0042](0042-discussing-a-review-in-a-roam-session.md).

## Summary
[summary]: #summary

The rules of a review move out of `internal/tui` into `internal/reviewing`, a
package that draws nothing. The terminal app and the page in Pi Roam both use
it. The page no longer gets rows to draw and no longer sends keys. It gets the
review as data, draws the code itself and moves its own cursor. In Pi Roam a
review is a thing with a page of its own, from a second plugin in the same
install.

## Motivation
[motivation]: #motivation

ADR 0043 had the terminal app decide every row and key, and the page draw them.
That gave parity quickly. People then used it, and what they asked for next
doesn't fit it:

- a floating window over the code, and a call tree that moves to the top, the
  bottom or Pi Roam's sidebar while you review;
- text that grows with the browser, and a cursor on a word rather than a line;
- a chat docked beside the review, and questions asked under the lines they are
  about;
- a review that is started from anywhere, and a pull request list apart from it.

Each needs the page to know what it is showing. With rows of cells it knows
nothing: every key waits for the server, and every new layout is a terminal
layout.

Moving around also lost people. `]s` skipped what was seen and `[s` didn't, so
going back took another route. `]s` and `]c` couldn't be undone.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

**Where a rule goes.** Ask whether it would be true on another screen. What
counts as seen, which changes there are and in what order, who calls a function,
where a comment sits after a push and what is sent are rules:
`internal/reviewing`. Where a box goes and what a key is called are not:
`internal/tui` for the terminal, `review/` for the page.

**The page asks and is told.** It opens a review and gets it in named parts. A
part comes again when it changes, whoever changed it. For the rest, such as a
file's lines, it asks.

**Moving.** Every change has a number, across the whole review.

| Key | Where it goes |
| --- | --- |
| `]s` `[s` | The next and previous number, also when it was seen |
| `]u` | The next one not seen |
| `]]` | Into the call on the line |
| `[[` | Out to the line that calls this function; `2[[` to its second caller |
| `ctrl+o` `ctrl+i` | Back to the line you left, and forward again, after any jump |

The cursor lands on the function's name. The terminal app has the same keys.

**Two plugins, one install.** `gefersonhess.trail` keeps its name, since sign-ins
and chats are kept under it. It runs trail, and has the pull request list and the
settings. `gefersonhess.review` is the review. It has no sign-in of its own
and asks the first one for everything.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

### `internal/reviewing`

It may import `internal/protocol`, `internal/store`, `internal/forge`,
`internal/config`, `internal/guard` and `internal/logging`. It knows a review only
through the protocol, as the terminal app does (ADR 0019).

- `Review` is the data: what the server said, the reviewer's state, the pull
  request. Its methods read and change it and do no I/O.
- `Session` is a review that is open for a page: it loads, saves, follows the pull
  request and says which parts changed.

### Saving

A reviewer can have the same review open in the terminal and in two tabs. Each
save says what changed since the last one, and the store applies that to what is
there now, in one transaction. Different changes never overwrite each other. Two
changes of the same thing, such as one comment edited twice, keep the last.

### On the wire

`trail sessions` ([sessions](../sessions.md)) starts a review with a line of its
own, beside the screens of ADR 0043, which stay until the page covers everything
they do. Text positions are in UTF-16 units there, as JavaScript counts.

### The page

It draws only the lines on screen. A file of 20,000 lines opened in 0.04 s that
way and in 2.9 s with all of them drawn. The price is that the browser's own find
sees only what is on screen, so the review has its own.

### A review as a thing

All of a person's reviews and their chats are in one private place in Pi Roam,
"Trail reviews", so the sidebar's tree gets one row and not one per review. The
thing holds which pull request or folder it is, and no code. Trail still decides
who may read it, each time it is opened.

## Drawbacks
[drawbacks]: #drawbacks

- Until the last step there are two pages, and both must keep working.
- A new box now has to be drawn twice, once for each screen.
- Moving rules under a working terminal app can break it. Its tests stay as they
  are wherever its behaviour does.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Keep one app drawn twice.** A floating window and a movable tree would be
  built as terminal layouts first, and the cursor would stay a line.
- **Write the rules again in TypeScript.** Two sets of rules drift apart. ADR
  0043 rejected this for the same reason.
- **Put the state into protocol v1.** The Neovim plugin could use it too. But the
  protocol's server holds no reviewer's state and no GitHub sign-in on purpose,
  and its contract is hard to change. `Session` can be put behind it later.
- **One plugin with both.** Pi Roam then shows one app for both, and the list and
  the review can't be opened side by side or replaced apart.

## Prior art
[prior-art]: #prior-art

- Vim's jump list, for `ctrl+o` and `ctrl+i`.
- [pi-roam-hunk](https://github.com/modem-dev/pi-roam-hunk) draws diffs in its own
  page and keeps a review beside a session.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether the terminal app should use a `trail sessions` that runs on another
  machine.

## Future possibilities
[future-possibilities]: #future-possibilities

- The reviewer's own editor beside the review.
- Calls that open in place, under the line that makes them.
