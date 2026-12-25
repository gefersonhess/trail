# Changed types are steps, after the tree

- Feature Name: `changed_types_are_steps`
- Start Date: 2026-12-18
- RFC PR: [gefersonhess/trail#178](https://github.com/gefersonhess/trail/pull/178)
- Tracking Issue: none
- Amended by: [ADR 0039](0039-code-outside-methods.md), which lets a field or a block call something

## Summary
[summary]: #summary

A path's changed types, constants and variables are listed once under its
call tree, under a `changed types` header, and each one is a step: `⏎` opens
its diff, `]s` reaches it after the tree's steps, `mr` marks it seen, and it
counts toward the path's done/total. The tree itself keeps leaving them out.

## Motivation
[motivation]: #motivation

[ADR 0022](0022-review-workbench.md)'s workbench (#137) took changed types out
of the tree and named them on a plain line under the path
(`changed types: Server`). That line was text, not a rail item, so:

- a type's hunks could not be opened, and so could not be seen; a review
  could never reach all its hunks;
- the path's progress counted functions only, so a path whose only change is
  a type showed `0/0`, and `⏎` on it did nothing because it had no steps.

A review of a change that added `keyBackuper` and `KeyBackupObject` showed two
such paths, each `0/0` with nothing to enter.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```
▾ 1  Server.setupBackup · 1 change   0/2
  ◇ main
  └◇ New
   └○ Server.setupBackup
  changed types
  ○ Server
```

A changed type is reviewed like a changed function: move to its row and press
`⏎`, or walk to it with `]s` once the tree's steps are done. Its mark turns
`●` once its hunks are seen.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `callRows` (`internal/tui/callrows.go`) builds the tree from functions and
  methods only, as before, then appends one `callRowNode` per changed
  type, constant or variable at depth 0, in the order the path reaches them
  (`changedTypes`). Its `at` is the type's first row in the path, or an index
  past the path's rows when the type has none, so it is unique among the
  path's steps.
- Rail items and the path view's steps both come from `callRows`, so the
  rows are selectable and become steps with no other change.
- The rail draws a `changed types` header before the first such row.
- `pathProgress` counts every changed node, types included.

## Drawbacks
[drawbacks]: #drawbacks

- A type is read after the functions that use it, not before them.
- A type's row doesn't show which functions in the tree use it.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Types back inside the tree, under the functions that use them.** Tried
  on the kms-lite fixture with the converging-caller and repeat folding of
  #173: `Server` came back under every method that mentions it, those
  methods came back as context rows, and the path went from 3 steps to 9.
  #173 folds a repeat of the same subtree, but each function using a type is
  a different node, so nothing folded. A widely used type would add a row per
  user.
- **Keep the text line and make it openable.** One line can't hold several
  types, a seen mark per type, or a place in `]s`.

## Prior art
[prior-art]: #prior-art

None beyond trail's own Neovim plugin, which kept changed types as steps
below the functions using them.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- A type changed alongside a function that uses it should share that
  function's path. When the engine finds no use (a separate path holding only
  the type), the path is now reviewable, but whether the edge was missed is
  an engine question, not this ADR's.

## Future possibilities
[future-possibilities]: #future-possibilities

- `K` on a type's row could list the tree's functions that use it.
