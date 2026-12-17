# 04 · Review: threads

## Today (`threads.go`)

```
  review threads   3 open · 2 resolved · showing open
╭─ threads ──────────────────────╮┏━ ana · walk.go:42 ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
│▸ ● ana · walk.go:42  2         │┃ 42  if depth > max {                                  ┃
│  ● bo  · open.go:12  1 ✎       │┃ ana: should this be >= ?                              ┃
╰────────────────────────────────╯┗━ r reply · x resolve · f filter · ctrl+d/u scroll ━━━━━┛
```

- A full screen that replaces the workbench. Its title is a plain text
  line, not a box.
- The list is always `boxPlain`, the conversation always `boxFocused`; you
  can't focus the list.
- On a narrow window the two stack.
- `-` `esc` `q` return to the workbench.

## Target: the right pane of the workbench

```
 trail │ inbox  [review]  settings │ #412 › review › threads › ana · walk.go:42
╭─ review ───────────╮┏━ threads  3 open · 2 resolved · open ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
│ …                  │┃▸ ● ana · walk.go:42   2                                         ┃
│▸ threads   3 open  │┃  ● bo  · open.go:12   1 ✎                                       ┃
│  commits  12       │┃─ ana · walk.go:42 · question ──────────────────────────────────┃
│  send      2       │┃ 42  if depth > max {                                           ┃
│ …                  │┃ ana: should this be >= ?                                       ┃
│                    │┃ you (draft): yes, fixed in …                                   ┃
╰────────────────────╯┗━ ⏎ open line · r reply · x resolve · f filter · esc rail ━━━━━━━━━┛
```

- One box with the list on top and the conversation below, split by a rule
  (`split` by height, 2:3). With `\` hiding the rail and the window at least
  `narrowBelow` wide, the list and the conversation sit side by side again,
  as today.
- Preview without focus: the rail cursor on threads shows this box dimmed;
  `⏎` / `l` focuses it.
- The counts and the filter go in the title's tag.

## Keys

| Key | Does |
| --- | --- |
| `j` `k` `gg` `G` | Move in the list; the conversation follows |
| `ctrl+d` `ctrl+u` | Scroll the conversation |
| `⏎` | Open the thread's line in the diff (pushes `diff`; `esc` comes back here) |
| `r` `x` `u` `f` `o` | As today |
| `esc` `-` `q` `h` | Focus the rail |

## Changes

- `threadsLines` becomes `renderThreadsPane(a, w, height, state)`, which
  returns box rows; the plain title line goes away.
- The `-` `esc` `q` handling moves into `reviewBack` (02).
- `⏎` remembers that it came from threads, so going back from the diff
  returns here and not to the rail item.

## Tests (`threads_integration_test.go`)

- `T` shows the threads pane next to the rail, and the rail cursor is on
  threads.
- `⏎` on a thread opens the diff; `esc` returns to threads with the same
  thread selected.
- At 70 columns the pane shows on its own, and `esc` shows the rail.
- Update the existing tests that expect `viewThreads`' title line.

## PR

`feat(tui): show review threads in the workbench`.
