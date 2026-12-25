# ctrl+z hides the floating editor

- Feature Name: `hiding_the_editor`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#230](https://github.com/gefersonhess/trail/pull/230)
- Tracking Issue: none

## Summary
[summary]: #summary

`ctrl+z` hides the floating editor's window without ending the editor, and
brings it back as it was. This replaces what
[ADR 0033](0033-floating-editor.md) says about every key going to the editor:
every key but `ctrl+z` does.

## Motivation
[motivation]: #motivation

You look something up in the editor, go back to the diff, and need the editor
again a minute later. Quitting it loses your place, your splits and your undo
history. An editor that hangs also kept its window on top of the review.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

`ctrl+z` in the window hides it. While it is hidden the status line shows the
file and the key, such as `shop.go · ctrl+z`, and the review has its keys
back. `ctrl+z` on any screen shows the window again.

One editor is open at a time. With one hidden, `e` and `E` bring that one back,
whatever file you are on, and the status line says to quit it to open another.

Quitting trail with an editor hidden asks for the key a second time, because
the editor closes too and may have changes you haven't saved.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- The program keeps running and trail keeps reading what it prints, so the
  window is up to date when it comes back. It follows the window's size while
  it is hidden.
- An editor that ends while hidden goes from the status line, with an error if
  it failed.
- A signal that ends trail doesn't ask. The editor is told its terminal is gone
  and can save its recovery files.

## Drawbacks
[drawbacks]: #drawbacks

- A `ctrl+z` mapped in the editor never reaches it in the window. It does with
  `E`.
- trail can't tell whether the editor has unsaved changes, so it asks even when
  there are none.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **`ctrl+z`** puts a program aside in a shell. In the window it did nothing
  useful: Neovim and Vim can't suspend there, as no shell is waiting for them.
- **Several editors at once** need a list to pick from. One is enough until
  somebody misses it.
- **`e` replacing the hidden editor** could lose unsaved changes.

## Prior art
[prior-art]: #prior-art

Job control in a shell: `ctrl+z`, then `fg`.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

- Opening another file in the editor that is already running.
