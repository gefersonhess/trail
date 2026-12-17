# 08 · Overlays: help, popups, Ask AI, empty states

## Today

- `?` replaces the whole screen with `helpLines()`, which is written by hand
  for each screen. It has no section for commits, and it leaves out `D` in
  settings.
- The popups (`popups.go`: text, compose, search, find, choice; `ai.go`:
  Ask AI) are drawn by `overlay()` at the bottom, 4 columns in. Closing
  differs:
  - text: `esc`, `q` or `⏎`;
  - find / choice: `esc`;
  - compose: `esc`, after confirming a discard? (check);
  - Ask AI: `esc`, while the answer keeps running.
- Each empty or loading state is styled its own way: `"No review open…"`,
  the inbox without a store, `"reading the commits"`, `"reading the pull
  request"`, `"Threads come with a pull request"`.

## Target

### `?` help overlay

```
 trail │ inbox  [review]  settings │ #412 › paths › diff › step 2/3
┏━ review ━━━━━━━━━━━┓╭─ diff ──────────────────────────────────────────────────────────────╮
┃ …    ╭─ keys · diff ───────────────────────────────────────────────────────╮            │
┃      │ diff                                                                 │            │
┃      │  ]s [s      next and previous step                                   │            │
┃      │  ]c [c      next and previous change, across steps                   │            │
┃      │  …                                                                   │            │
┃      │ this line                                                            │            │
┃      │  e d        edit or delete your comment                              │            │
┃      │ everywhere                                                           │            │
┃      │  tab        next box          alt+1-3 / gt gT   screens              │            │
┃      │  esc - q    back              ctrl+c            quit                 │            │
┗━━━━━━╰─ j k scroll · / filter · esc close ───────────────────────────────╯━━━━━━━━━━━━┛
```

- An overlay, centred, at most `proseMax` wide, scrollable with `j` `k`.
- Built from the `keymap`s: the focused pane first, then the screen's other
  panes, then "everywhere".
- `/` filters the keys by text.

### Popups

- Every popup is a box with a title and its keys in the bottom edge.
- `esc` closes it; `q` closes the read-only ones (text, help). Popups with
  input (compose, search, find, Ask AI) take `q` as text.
- Compose with unsaved text: `esc` keeps the draft in the store, as today if
  it already does (check `composeKey`), so there's never a confirm prompt.

### Empty and loading states

One helper, `a.emptyBox(title, tone, w, h, line)`: a box whose body is one
muted line centred vertically. Every case above uses it.

## Changes

- `view.go`: delete `helpLines()`, add `helpOverlay()`, and render it
  through `overlay()`, centred.
- `popups.go` and `ai.go`: give `popupView` the same `render(box{…})` path,
  with `keys` per popup kind. Make closing follow the rules above.
- Add `emptyBox`; use it in `screenLines`, `threads`, `commits`, `send` and
  the inbox.

## Tests

- `?` in the diff lists `]s` and `e`; `?` in settings lists `D`.
- `esc` closes every popup kind (table-driven: text, find, choice, compose,
  search, ask).
- **Coverage test:** every command in a `keymap` has a non-empty `long`.
  Every `case` command the screen's key handler answers is in its `keymap`
  (keep a list per screen in the test, or derive it from the `commands()`
  passed to `keyseq.feed`).
- **Size test** (ADR 0021's future work): draw every screen and pane at 70,
  120 and 200 columns. No line is wider than the window, and the header and
  status line are present. This needs the test helper to take a size.

## PR

Two PRs:
- `feat(tui): generate the keys overlay from each pane's keymap`
- `test(tui): draw every screen at three widths`
