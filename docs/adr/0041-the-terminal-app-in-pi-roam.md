# The terminal app in Pi Roam

- Feature Name: `terminal_app_in_roam`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#253](https://github.com/gefersonhess/trail/pull/253)
- Tracking Issue: [#244](https://github.com/gefersonhess/trail/issues/244) to [#250](https://github.com/gefersonhess/trail/issues/250)
- Superseded in part by: [ADR 0043](0043-a-page-for-pi-roam.md) and [ADR 0044](0044-one-set-of-rules-two-screens.md). The terminal is no longer shown in the browser. One process for everybody, the tokens and who may see what still hold
- Supersedes: the screens, the process and the messages of [ADR 0040](0040-trail-in-pi-roam.md). Its rules on who may see what still hold.
- Amended by: [ADR 0042](0042-discussing-a-review-in-a-roam-session.md), which lets the app send a message to a session's agent.

## Summary
[summary]: #summary

Pi Roam shows trail's terminal app itself, not a second set of screens in
React. `trail sessions` runs one app per person inside one process, and the
plugin draws each one in the browser as rows of text. The app is a client of that
person's session and nothing under it knows it is a terminal, so a web UI can
take its place later.

## Motivation
[motivation]: #motivation

ADR 0040 planned React screens for the diff, then the path tree, then phones.
The terminal app has more than that already: the inbox, paths, threads, drafts,
sending a review, Vim keys. Writing all of it again would take months, and
until it was done Roam would have the worse trail.

We still want a web UI one day. What we build now has to carry over to it.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```
browser          draws rows of text, sends keys and clicks
   │  a Roam socket, opened with an address that works once
server.ts        picks the person Roam signed in
   │  stdin and stdout, each line marked with its screen
trail sessions   one process
   ├─ Ana        app, session, settings, store, tokens
   ├─ Bruno      app, session, settings, store, tokens
   └─ shared     clones, paths, language servers
```

People see the app they know from the terminal, with the same keys. Four
things differ, because the program runs on a machine they share:

- `e` and `E` don't open an editor. An editor can run commands, and they would
  run as the user that holds everyone's tokens.
- The AI agent is off, for the same reason.
- Copying and opening links happen in the browser.
- Images show as their text. The app draws them only in a terminal with the
  kitty graphics protocol.

`trail` in a terminal doesn't change.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

### Layers

| Layer | Where | Knows about the terminal app |
| --- | --- | --- |
| Drawing and keys | `roam/screen.tsx`, `keys.ts`, `sgr.ts`, `cmd/trail/sessions.go` | yes |
| Who is asking, tokens, starting the process | `roam/server.ts` and its settings page | no |
| A person: settings, store, GitHub, inbox polling | `internal/team` | no |
| Reviews, access checks, clones, language servers | `internal/server` | no |

A web UI replaces the first row. `internal/team` gives it the same protocol v1
session the app talks to, so `trail sessions` gains one kind of line that
carries a protocol message, and `screen.tsx` gives way to the new screens.
Tokens, settings, the inbox's data and drafts stay where they are.

### Lines

One JSON object per line. `screen` is a name the plugin makes up.

To `trail sessions`:

```json
{"screen": "s1", "start": {"person": "p1", "cols": 120, "rows": 40, "tokens": [{"host": "github.com", "token": "..."}]}}
{"screen": "s1", "size": [100, 30]}
{"screen": "s1", "input": "j"}
{"screen": "s1", "end": true}
```

From it:

```json
{"screen": "s1", "rows": {"0": [["func ", "38;2;133;153;0"], ["Total", "1"]]}, "height": 40}
{"screen": "s1", "copy": "internal/api/handler.go:42"}
{"screen": "s1", "open": "https://github.com/acme/api/pull/412"}
{"screen": "s1", "end": true, "error": "..."}
```

`rows` has the rows that changed. A row is stretches of text, each with the
parameters of its style's SGR sequences, and with a width in cells when a font
may not draw it one cell wide. `input` is what a terminal would send for a key,
a paste or a click.

`size` also brings every row, so a page that comes back after a reload sends its
size and has its screen again. A line that can't be read ends the screen it
names, if any, and never the others.

### People

- `internal/team` keeps `config.toml` and `trail.db` for each person under
  `$XDG_STATE_HOME/trail/team/people/<person>/`. Screens of one person share
  them.
- Their inbox is polled while they have a screen open, and once when they open
  the first.
- GitHub is reached only with a token the person entered. The fallbacks of the
  terminal app (`gh`, the keychain, environment variables) belong to whoever
  runs the server, so they are never used here. A host without a token has no
  GitHub.

### Reviews

- A session made for a person opens pull requests only, as
  `{"repo": {"host", "name"}, "pull": 412}`. The base and head come from
  GitHub's answer to that person's token, before a clone or a cached path is
  looked at. A folder is error 1002, and `runBuild` is refused.
- The check runs again on the first request more than 15 minutes after the last
  one, as in ADR 0040.
- Clones live under `$XDG_STATE_HOME/trail/team/clones/`. One clone is fetched
  by one person at a time.
- When two people open the same version at once, the second waits for the
  language server and then finds the first one's paths. If the first one closed
  the review, the second walks it.

### The plugin

- A person's screens are found by who Roam says they are, together with an id
  the browser tab made up. That id only picks among their own screens.
- The browser gets a socket through a call as the signed-in person. Its address
  works once and for that person. The page can send keys, clicks and its size,
  nothing else.
- A screen goes on for ten minutes without a page, so a reload or a phone that
  slept returns to the same place.
- Tokens are encrypted with Roam's vault and leave it only for `start`. They
  can be replaced or removed in the person's settings, never read back.
- The app also comments and submits reviews, so a person's token needs Contents
  read-only and Pull requests read and write. Read-only is enough just to read.
- `gefersonhess.trail.json` names the `trail` program, the hosts people may add
  a token for, and `maxLanguageServers`.

## Drawbacks
[drawbacks]: #drawbacks

- It looks like a terminal inside Roam. A selection takes whole rows across the
  app's boxes, and a screen reader finds text without structure.
- On a phone the app shows one box at a time and needs a row of buttons for the
  keys a phone doesn't have.
- Every key goes to the server and back. A slow connection feels slow.
- Everyone's app runs in one process, so a crash ends all of them. Panics are
  recovered, running out of memory isn't. Drafts and progress are on disk.
- As in ADR 0040, whoever runs the Roam server can reach everyone's tokens, and
  so can anyone who can message an agent there.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **The React screens of ADR 0040.** Better in a browser, and still where this
  may go. Rejected for now because of the time it takes to match the app.
- **`trail` in Roam's own Terminals pane.** Works today with nothing to build,
  for someone with a shell on the machine. Rejected for a team because it needs
  that shell, and because everyone would share the owner's sign-in.
- **A process per person.** Rejected for the reason in ADR 0040: each one would
  run its own language servers.
- **[xterm.js](https://xtermjs.org).** It would handle keys, the mouse, wide
  characters and phone keyboards for us. Rejected because it adds `<style>`
  elements to the page and Pi Roam's content policy blocks them. Allowing them
  would weaken that policy for all of Roam.

## Prior art
[prior-art]: #prior-art

- Roam's Terminals pane keeps a program running on the server and gives a page
  that attaches a fresh screen. Its sockets and one-time addresses are the ones
  we use.
- [ADR 0019](0019-one-terminal-app.md) made the app a protocol client with its
  settings, store and GitHub handed in. That is why it can run for someone else
  without a change to its screens.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether the app is usable on a phone for more than reading.
- How much memory open reviews take. Twenty idle screens take about 80 MB.

## Future possibilities
[future-possibilities]: #future-possibilities

- The web UI, built on the same people and sessions.
- Images, which the page could draw itself.
- Builds and an AI agent in a sandbox.
- Sending review comments to a Roam session, so its agent can fix them.
