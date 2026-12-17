# 03 · Review: diff and this line

## Today

- The diff box's top edge names the engine, the step and the tests. Jump
  hints (`]s → G`) can also sit in its title (`hints.go`, `nextStepTag`).
- `-` and `esc` return to the rail (`pathview.go:533`, `:541`), but `esc`
  also cancels a visual selection or a search.
- `q` isn't a diff key, so it falls through to `App.key` and quits.
- `rightPaneKeys()` shows `{"-", "back"}`; the help writes "focus the review
  rail".
- **this line** is a third pane whose keys depend on what's on the line.

## Target

```
 trail │ inbox  [review]  settings │ #412 › paths › Open → walk › diff › step 2/3
┏━ review ━━━━━━━━━━━┓┏━ walk.go  · difftastic · step 2/3 · +TestWalk ━━━━━━━━━━━━━━━━━━┓
┃ …                  ┃┃ 40 40   func walk(depth int) {                                  ┃
┃                    ┃┃ 41    + if depth >= max {                         ]] Open      ┃
┃                    ┃┃ …                                                              ┃
┃                    ┃┃ ╭─ ● you · line 41 ─────────────────────────────────────╮     ┃
┃                    ┃┃ │ should this be >= ?                                  │     ┃
┃                    ┃┃ ╰──────────────────────────────────────────────────────╯     ┃
┗━━━━━━━━━━━━━━━━━━━━┛┗━ ]c change · ]] follow · cc comment · t split · esc rail ━━━━━━━━┛
 diff  ]c change  ]] follow  cc comment  t split  esc rail              tab box · ? keys
```

- Breadcrumb: `… › diff › step N/M`, then ` › this line` while that box has
  the focus.
- The `]s → G` tag stays in the title. It names a jump target, not a key
  hint, and it is opt-in (`jump_hints`); note this exception in ADR 0023.

## Keys

| Key | Does |
| --- | --- |
| `esc` | Peel one layer: visual selection › search highlight › this line › rail |
| `-` `q` | Back to the rail (skipping the layers `esc` peels) |
| `h` | Unchanged; the diff has no horizontal motion today, so `h` could be back too. Decide in review: keeping `h` free for future scrolling is safer. |
| `1`–`9` | Counts, as today (`5j`, `2]]`) |
| everything else | As today |

## Changes (`pathview.go`, `pathbox.go`, `workbench.go`)

- `pathKeys` and `lineKeys` become `keymap`s with `long` descriptions, so
  `?` lists them (08).
- `reviewBack` for the diff: implement the `esc` ladder above. `-` and `q`
  jump straight to the rail.
- Edge keys: `esc rail` replaces `- back`.

## Tests (`longfile_test.go`, `review_integration_test.go`)

- In visual mode, `esc` cancels the selection and keeps the diff focused;
  a second `esc` focuses the rail.
- `q` in the diff focuses the rail and doesn't quit.
- The breadcrumb shows `step 2/3`, then `this line` after `tab`.

## PR

`feat(tui): make esc, - and q leave the diff one layer at a time`.
