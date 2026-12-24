# Text boxes have Vim's modes

- Feature Name: `vim_text_boxes`
- Start Date: 2026-12-24
- RFC PR: [gefersonhess/trail#191](https://github.com/gefersonhess/trail/pull/191)
- Tracking Issue: none

## Summary
[summary]: #summary

Every place to type in the app is one text box with insert, normal and visual
modes and a small set of Vim's keys. This replaces what
[ADR 0023](0023-one-navigation-grammar.md) says about `esc` in a text box: it
goes to normal mode first, and closes the box from there.

## Motivation
[motivation]: #motivation

Moving around a review already uses Vim's keys, and then a comment had to be
edited with arrow keys. `esc` also closed the comment box at once and lost
what was in it, which is what a Vim user presses without thinking.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

A new box opens in insert mode. `esc` goes to normal mode, where `dd`, `yy`,
`p`, `cw`, `V` and the rest do what they do in Vim. From normal mode `esc` and
`q` close the box. When it has several lines with unsaved changes, `esc` stays
and `q` asks for a second `q`.

To add a text box to a screen, use `newText` or `newTextLine`. A box made
from another component would answer other keys.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `internal/tui/vim` holds the editor: text, cursor, modes, undo and drawing.
  It knows nothing about trail. `Key` reports whether it used a key, and the
  screen answers the rest, such as `ctrl+s` or `⏎` in a box of one line.
- `textBox` in `internal/tui` adds how a box closes, its colors and its hints.
- Text pasted by the terminal is inserted in every mode, never run as
  commands.
- What `y` and `d` take stays in the box it came from.

## Drawbacks
[drawbacks]: #drawbacks

- Closing a search or a filter without accepting it takes `esc` twice.
- We maintain an editor, where `bubbles` had one.
- `ctrl+v` no longer reads the system clipboard. Pasting with the terminal's
  own key works.
- `j` and `k` move by lines of the text, not by the rows a long line wraps to.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Modes on top of `bubbles`' text area.** It can't draw a selection or
  delete a range, so visual mode and operators would each need the text set
  again and the cursor walked back into place.
- **Open `$EDITOR` for long text.** Full Vim, but it hides the code the
  comment is about, and is too much for a filter.
- **A setting to turn it off.** Two sets of keys to document and test, with
  no one asking for the other.

## Prior art
[prior-art]: #prior-art

trail's Neovim plugin wrote comments in a Neovim buffer, so it had all of this
for free. Claude Code has a similar small Vim mode for its prompt.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

`.`, text objects such as `ciw`, `f` and `t`, and `y` to the system clipboard.
