# One terminal app

- Feature Name: `one_terminal_app`
- Start Date: 2026-12-12
- RFC PR: [gefersonhess/trail#74](https://github.com/gefersonhess/trail/pull/74)
- Tracking Issue: [gefersonhess/trail#72](https://github.com/gefersonhess/trail/issues/72)

## Summary
[summary]: #summary

trail becomes one terminal app, written in Go with Bubble Tea, in this
repository: an inbox of the pull requests that need you, a resume card for each,
the review itself, and settings. It is one binary, `trail`, that runs
trail-server in the same process and talks to it in protocol v1 over an
in-memory pipe. The Neovim plugin
([gefersonhess/trail.nvim](https://github.com/gefersonhess/trail.nvim)) is
retired once the app reviews as well as it does.

## Motivation
[motivation]: #motivation

trail started as a way to review one change at a time. The problems it has to
solve now are wider:

- You comment on a pull request, the author answers, and you never come back.
- You open a review days later and no longer remember why you were asked, or
  where you stopped.
- The pull requests you care about are spread over several on-prem GitHub
  hosts.
- You want vim motions in the code, and an AI overview that helps you orient
  without reading the code for you.

The first two need something that keeps watching while you aren't reviewing,
and a screen that lists what needs you across every host. We first drew those
screens as part of the Neovim plugin. They aren't editor work: an inbox,
settings, polling and notifications would be a large amount of Lua for screens
that only list things, and the plugin would still need a background process for
the watching.

Splitting the work, a TUI for the inbox and Neovim for the review, means two
programs with two keymaps and two themes, and a hand-off between them every time
you open a review. One app avoids both.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

You run `trail`. It opens on the inbox: the pull requests waiting on you, the
ones asking for your review, your own, and the repositories you watch, across
every host in your config. `⏎` on one opens its resume card, and `r` continues
the review where you stopped. `trail '#123'`, a pull request URL or
`main..feature` opens a review directly.

The review keeps what the plugin had: the overview, the path's tree, the diff
with Vim motions (`j` `k` with counts, `gg` `G`, `ctrl-d` `ctrl-u`, `/`, `V`),
the `]s` and `]]` steps, comments, threads and the send screen. Two things work
differently:

- `gd` shows the definition in a popup, from `review/peek`, instead of opening
  it in your own Neovim.
- `e` opens your editor (`$VISUAL`, then `$EDITOR`) at the file and line, and
  the app redraws when it closes.

Inside the code, `internal/tui` is a protocol client like any other. It sends
`review/open` and reads `review/paths` notifications exactly as the plugin did;
it just reaches the server over a pipe instead of a child process's stdio.

Colors are named tokens (`accent`, `warn`, `danger`, `ai`, and the rest on the
design canvas). The app ships Solarized dark, Solarized light and night, and can
follow the terminal's 16 colors instead.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Binary.** `cmd/trail` builds `trail`. It starts `internal/server` on one end
  of a pair of in-memory pipes and hands the other end to `internal/tui`.
  `cmd/trail-server` stays, unchanged, for other clients and for the tests that
  drive the server binary.
- **Subcommands.** `trail` with no argument opens the inbox; with a review
  argument it opens that review. `trail watch` is the background service decided
  in ADR 0016.
- **Packages.** `internal/tui` holds the screens and imports
  `internal/protocol`, `internal/logging` and `internal/guard`, and the store and
  forge client once they exist. It never imports `internal/core`,
  `internal/git` or `internal/server`: what it knows about a review comes through
  the protocol. Only `cmd/trail` imports both sides. depguard enforces this.
- **stdout.** The app owns the terminal, so AGENTS.md's rule that stdout carries
  protocol messages only applies to `cmd/trail-server`. In `cmd/trail` the
  server writes to its pipe, the app draws to the terminal, and logs go to a file
  under `~/.local/state/trail/`, since stderr is the screen too.
- **Panics.** Bubble Tea runs commands in goroutines it starts. Every command the
  app returns runs its work through `guard`, so a panic fails that one action,
  shows an error, and leaves the terminal usable. A bare `go` statement still
  fails the check.
- **Tests.** Screens are tested through teatest at 120 by 40 against golden
  output, with the real server behind the pipe, under the same rules as the
  rest: black-box, table-driven, `-race`, goleak.
- **Retiring the plugin.** When the app covers the plugin's review (tracked in
  [gefersonhess/trail#72](https://github.com/gefersonhess/trail/issues/72)), the
  plugin's README points here, its remaining issues move here where they still
  apply, and its repository is archived.

## Drawbacks
[drawbacks]: #drawbacks

- Vim motions are reimplemented, and only the ones the review needs. Your own
  Neovim config, plugins and language-server features don't come along.
- The plugin's review screens, about 7,200 lines of Lua, are rewritten rather
  than moved. Until the app catches up, the plugin is the better reviewer.
- Text editing in the comment box is a Bubble Tea text area, not Vim.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Everything in the Neovim plugin.** Keeps Vim and your config in the review.
  Rejected because the inbox, settings and notifications aren't editor work, and
  a background service would be needed anyway.
- **A TUI for the inbox, Neovim for the review.** Keeps Vim where it matters
  most. Rejected because of the two keymaps, two themes and the hand-off between
  programs on every review.
- **A web UI served locally.** Easier to make look good and to draw graphs in.
  Rejected because trail is meant to be terminal native, and a browser tab is
  one more place to switch to.
- **Spawning `trail-server` as a child process.** Matches how the plugin works.
  Rejected because it is a second binary to install and find on `PATH`; the
  in-memory pipe keeps the protocol as the contract without that.
- **tview or gocui instead of Bubble Tea.** Both are mature. Bubble Tea's model
  of messages and updates is easier to test without a terminal, and teatest
  gives golden-screen tests.

## Prior art
[prior-art]: #prior-art

- gh-dash is a Bubble Tea dashboard of GitHub pull requests and issues, close to
  the inbox, though without review threads or open loops.
- lazygit and k9s show how far a keyboard-driven terminal app can go, with Vim
  motions where they help.
- tuicr reviews a change in the terminal; trail's review differs in following
  paths through the code instead of files.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Which Vim motions beyond the list above the diff needs, settled while
  building it.
- Whether side by side fits at 120 columns with the tree open, or hides the tree
  as the plugin's app layout does.

## Future possibilities
[future-possibilities]: #future-possibilities

- A web UI against the same server, for reviewing on a machine without a
  terminal.
- Opening a definition in an editor running elsewhere, such as a Neovim server
  socket, instead of a popup.
