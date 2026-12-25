# The editor opens in a floating window

- Feature Name: `floating_editor`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#0000](https://github.com/gefersonhess/trail/pull/0000)
- Tracking Issue: none

## Summary
[summary]: #summary

`e` in the diff opens the reviewer's editor in a window over the review, and
`E` gives it the whole screen. This replaces what
[ADR 0019](0019-one-terminal-app.md) says about `e`, which took the whole
screen.

## Motivation
[motivation]: #motivation

You open a file in the middle of a review to look around it, and then want to
be back where you were. An editor that takes the whole screen hides the
review. trail.nvim opened definitions in a floating Neovim, and that worked
well.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

`e` opens `$VISUAL`, or else `$EDITOR`, at the cursor's line, in a window that
takes 90% of the screen. Its title says which version you are looking at: your
file, the version under review, or the old one.

Every key goes to the editor, `esc` and `ctrl+c` included, and so does the
mouse inside the window. Quitting the editor closes the window. `E` opens the
same file with the whole screen, for an editor or a key that doesn't work in
the window.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `internal/tui/terminal` starts the program on a pty and feeds what it prints
  to Charm's `cvt`, a terminal emulator. `Rows` draws the emulator's cells.
- **Colors.** Cells the editor leaves alone take the theme's colors, and an
  editor that asks for the background is told the theme's. One that picks dark
  or light by itself matches trail.
- **Input.** Bubble Tea has already read the keys, so `Key` turns each one back
  into what a terminal sends. What the editor hasn't read yet waits in a queue,
  so an editor that hangs doesn't hang trail.
- **Cursor.** Bubble Tea hides the real one, so it is drawn: reversed for a
  block, underlined for a bar or an underline.
- **Ending.** When trail stops, the editor is told its terminal is gone, as
  when you close a terminal window. If it hasn't exited after 2 seconds, it is
  killed.

## Drawbacks
[drawbacks]: #drawbacks

- Keys Bubble Tea doesn't report, such as `ctrl+shift` and a letter, can't
  reach the editor in the window. They work with `E`.
- An editor that copies through the terminal (OSC 52), as Neovim can over SSH,
  doesn't reach the clipboard from the window.
- With the `terminal` theme trail doesn't know the background color, so the
  editor is told it is dark.
- An editor that hangs keeps the window until you kill it from another
  terminal, since no key is left for closing it.
- trail needs Go 1.26 to build, up from 1.25, because `cvt` does.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **tmux's `display-popup`** is a floating window for free, but only for people
  inside tmux.
- **A pane beside the diff** leaves too little room for code on a laptop.
- **`github.com/charmbracelet/x/vt`** is `cvt`'s older name, and is deprecated.
- **A key of trail's own to close the window** would be one the editor can
  never use.

## Prior art
[prior-art]: #prior-art

trail.nvim's `gd` ran a separate Neovim in a floating terminal, and sent it
`esc` too. lazygit suspends itself for the editor, as `E` does.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

- Passing OSC 52 on to trail's own clipboard.
- Opening a definition from `gd` in the same window.
