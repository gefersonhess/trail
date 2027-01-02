# A page for Pi Roam

- Feature Name: `roam_page`
- Start Date: 2026-12-26
- RFC PR: [gefersonhess/trail#267](https://github.com/gefersonhess/trail/pull/267)
- Tracking Issue: [#259](https://github.com/gefersonhess/trail/issues/259), [#263](https://github.com/gefersonhess/trail/issues/263), [#264](https://github.com/gefersonhess/trail/issues/264), [#265](https://github.com/gefersonhess/trail/issues/265), [#195](https://github.com/gefersonhess/trail/issues/195)
- Supersedes: the drawing in [ADR 0041](0041-the-terminal-app-in-pi-roam.md), which sent the plugin a terminal's rows. Its people, tokens and access rules stay.
- Superseded in part by: [ADR 0044](0044-one-set-of-rules-two-screens.md). The page now draws the review itself, so "One app, two ways to draw it", "The page" and "Pictures" are history, and `gw` and the send pane with them. The session's folder, the agent's tools, the chats, the inbox row, what counts as changed and installing still hold.
- Amends: [ADR 0042](0042-discussing-a-review-in-a-roam-session.md), whose steps 2 to 4 are here, and [ADR 0018](0018-since-a-previous-review.md), on what counts as changed.

## Summary
[summary]: #summary

In Pi Roam, trail is a web page with its own type, colours and mouse, and no
longer a terminal drawn in one. The terminal app still holds all the state, keys
and rules. It describes each screen as data, and the plugin draws that. Around
the page, trail uses what Pi Roam has: a session's folder, its agent, its inbox
and its canvases.

## Motivation
[motivation]: #motivation

ADR 0041 put the terminal's rows in the browser. That gave parity at once, but
it looked and felt like a terminal: no real text selection, no layout of the
browser's own, and code that couldn't be pointed at. The reviewer wants a
similar interface that isn't the terminal rendered.

They also write code in Pi Roam with an agent, and want to review it there
before it is committed. A review can use the agent that is already in the
session, and Pi Roam's inbox can say that a pull request waits.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

**One app, two ways to draw it.** `internal/tui` decides what is on screen and
what a key does. In a terminal it draws boxes with borders. With
`Options.Page` it gives a `Page`: boxes, rows and spans that name their style
("muted", "add-text") and hold no colour. A feature added to the app is in both
places. A new box needs nothing in the plugin.

**Uncommitted code.** Beside a session whose agent works in a folder, trail opens
that folder's changes: `gw` goes between what is uncommitted and the whole
branch, and the review follows the files as they change. The send pane then
sends your comments to the session's agent.

**The agent reads the review.** It has three tools: `read`, `diff` and
`suggest`. A suggestion shows in the chat and under its lines, and you keep, edit
or discard it in either place. A kept one is a draft of yours. Nothing the agent
does reaches GitHub.

**A chat per pull request.** `gc` opens the pull request's own private session,
whose agent works in a checkout of it. `gf` on a thread of your own pull request
asks that agent to fix it.

**One inbox row.** Pi Roam's inbox has at most one row from trail, "Trail: 3
reviews need you". Its count goes up while it is open. It closes when you look at
Reviews, or until tomorrow.

**A push that changes nothing isn't news.** When a push only merges the base,
rebases or reformats, the pull request doesn't come back to you, and what you
have seen stays seen.

**After a week away**, the overview says what came since, and `a` asks for a
catch-up note. `gp` asks the agent to draw the path in focus on a canvas.

**On your own machine** you have the settings, inbox and sign-in of the trail in
your terminal. `"onePerson": false` keeps the two apart.

**One command installs it**:
`pi-roam plugin install git:github.com/gefersonhess/trail`. No build and no
settings file come first.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

### The page

`trail sessions` writes the parts of a page that changed, and never one that
didn't:

```json
{"screen": "s1", "page": {"foot": {"name": "diff", "keys": [["j k", "move"]], "global": []}, "box1": {"name": "diff", "title": "total", "tone": "structure", "h": 40, "selected": -1, "rows": [{"s": [["return sum", "add-text"]]}]}}}
```

The parts are `head`, `columns`, `box0` and on, `popup`, `notes`, `foot` and
`suggestions`. `internal/tui/page.go` and `roam/screen-messages.ts` say what is in
them. The page sends its size in cells, keys as a terminal would send them, and
what the mouse did to which row of which box. The app keeps a row's meaning, so
the page never says "comment on line 14 of total.go", only "row 9 of box 1".

Styles are names of the palette. The plugin gives them Pi Roam's theme.

### A session's folder

The plugin asks Pi Roam for the folder of the session's main agent, and passes it
in `start` when that agent runs on this machine and the person may write to it:
they reach its files through it already. The page can't name a folder.

`folder/read` ([protocol](../protocol.md#folderread)) makes a commit of the files
as they are, with a temporary index, so nothing in the folder, its index or its
branches changes. The review of that commit is an ordinary one.

### Pictures

Diagrams and a repository's pictures are the PNGs of
[ADR 0030](0030-mermaid-diagrams-as-images.md). trail draws them on the server
with nothing to reach, so a page gets pixels and never a stranger's Mermaid, SVG
or HTML. A row names the slice of a picture it shows, and the picture comes once,
as a part of its own:

```json
{"screen": "s1", "page": {"box1": {"rows": [{"s": [["", "", 72, [7, 0]]]}]}, "pic7": {"png": "iVBORw0…", "cols": 72, "rows": 8}}}
```

The page says whether it is light with `{"screen": "s1", "light": true}`, and
diagrams are drawn again in colours that suit it.

### The agent's tools

They reach the screen that is open beside that session and was used last. Without
one they say so. They follow the rules of ADR 0042: "ai allowed" for the host, and
in a session others can read, nothing is read until the person has agreed to
that. A suggestion must name the review it is for, a file of the change and lines
that exist, or a thread.

### A pull request's chat

`team.Person.Checkout` makes a clone of its own under the person's files, on the
pull request's branch. It moves to a new head only while nothing in it was
changed or committed. The plugin makes the session as the person, so Pi Roam's
rules on who may start one hold, and keeps which session is whose.

The page shows it beside the review with Pi Roam's own transcript and message box,
so it reads and writes the session itself and trail keeps no copy. The session's
agent may ask about the review on that screen. After a reload the page names the
chat it showed, and the server takes only a chat of that person's. Escape in the
message box goes back to the review: in Pi Roam it would stop the agent.

### The inbox row

A `follow` line has `trail sessions` tell what needs a person, without a screen:

```json
{"screen": "f1", "follow": {"person": "p1", "tokens": []}}
{"screen": "f1", "waiting": {"count": 3, "first": [{"name": "acme/shop#7", "title": "Add tax", "reason": "review requested"}], "news": true}}
```

`news` says that the person's own settings would notify them. Only then is a row
made. The plugin keeps which row is open over a restart.

### What counts as changed

A file, and the functions in it, is unchanged since a previous review when the
review changes the same lines as it did then, or when its two versions differ
only in formatting, as difftastic sees it. `trail watch` asks the same question
before a push becomes an event. Conflicts resolved in the pull request's own code
change its lines, so they count.

### The terminal's own files

With `-own`, `trail sessions` accepts `"own": true` in `start` and `follow`. The
plugin sets it only for the person Pi Roam names as the machine's owner. That
person already runs commands as the user whose files these are. Everybody else
still brings a token, and never gets that sign-in. While `trail watch` runs in
the terminal, it keeps polling and the server reads what it finds.

### Installing from git

Pi Roam copies the whole repository. The `package.json` at its top says that the
plugin is in `roam/`. Pi Roam runs no build of a plugin, so the plugin starts
trail with `go run` in that copy: the app and the page are always of one commit,
and Go keeps what it built, so only the first start is slow. A `trail` in the
settings or on the `PATH` may be of another version, so it is only for a copy of
the plugin without the source beside it. The price is that the machine needs Go and a C compiler. A
released binary would need neither, but there is no release yet, and the plugin
could then run with a trail of another version.

## Drawbacks
[drawbacks]: #drawbacks

- The browser waits for the server on every key. On a far server you feel it.
- The page is laid out in cells, so it isn't for a phone.
- Text is selected with Shift and the mouse, since dragging selects lines of code.
- An agent's suggestion needs trail open beside the chat, or the chat open in trail.
- Canvas drawings are the agent's work: Pi Roam 1.11 gives plugins no way to draw
  on a board, and an agent may draw it differently each time.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **A client of its own over the protocol, in TypeScript.** The usual way. The
  protocol serves diffs and paths, but threads, drafts, sending, progress and the
  inbox live in the app. All of that would be written and kept twice, and the two
  would drift.
- **Move that state into the server first.** It would serve every client. It is a
  much larger change, and nothing here is in its way: `Page` can stay as it is
  while what is under it moves.
- **Go to Pi Roam's own page for a chat.** Built first. The reviewer lost their
  place in the review to read an answer.
- **Keep the terminal in the browser.** Rejected by the people who use it.
- **One inbox row per pull request.** Pi Roam's inbox has no sections or filters,
  and a busy day would bury everything else in it.
- **Ask an agent whether a push matters.** Comparing the lines answers it for
  free, and always the same way.
- **Read a terminal's sign-in for everyone on a Pi.** Simpler to set up, and
  everyone could read what its owner can.

## Prior art
[prior-art]: #prior-art

- [pi-roam-hunk](https://github.com/modem-dev/pi-roam-hunk) reviews a session's
  changes in a pane and sends comments to its agent.
- The [pull-request plugin](https://github.com/mgratzer/pi-roam-plugins/tree/main/plugins/pull-request)
  opens a session from a pull request.
- Phoenix LiveView and similar tools keep a page's state on the server and send
  what changed.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether a card should offer a review when the agent finishes, before anything
  is committed.
- Whether a pull request's chat should hear about pushes and answers by itself.

## Future possibilities
[future-possibilities]: #future-possibilities

- Drawing the path on a board directly, once Pi Roam lets plugins.
- Sharing one review with others, without the rest.
