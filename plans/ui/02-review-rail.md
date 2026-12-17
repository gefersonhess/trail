# 02 · Review: rail and preview

The workbench frame that 03 to 06 build on.

## Today

- The rail has `overview`, `needs you` (threads, `Δ since`, findings) and
  `paths` (paths, steps, test and unpathed file groups). `1`–`9` jump to
  paths.
- The rail box uses `toneStructure`; the other sidebars use `toneContext`.
- `T` `C` `S` replace the whole workbench with `viewThreads`, `viewCommits`
  and `viewSend` (`workbench.go:426-432`).
- `q` on the rail quits the app (`views.go:77`); `-` there does something
  (`workbench.go:367`).
- Some box titles carry key hints: the since preview's `"⏎ review changes
  since"` (`workbench.go:1167`) and the finding preview's `"y draft comment ·
  n dismiss"` (`:1188`).

## Target

```
 trail │ inbox  [review]  settings │ accounts/api #412 › paths › Open → walk
┏━ review ━━━━━━━━━━━━━━━┓╭─ Open → walk  3 steps ─────────────────────────────────────╮
┃  overview        ✗ 1   ┃│  preview of the selection                                 │
┃  needs you             ┃│                                                           │
┃    ● ana · walk.go:42  ┃│                                                           │
┃    Δ 3 commits since…  ┃│                                                           │
┃  review                ┃│                                                           │
┃    threads   3 open    ┃│                                                           │
┃    commits  12         ┃│                                                           │
┃    send      2 drafts  ┃│                                                           │
┃  paths                 ┃│                                                           │
┃▸ 1 Open → walk    ○○●  ┃│                                                           │
┃  2 Fetch → clone       ┃│                                                           │
┗━ ⏎ diff · za fold ━━━━━┛╰───────────────────────────────────────────────────────────╯
 review  ⏎ diff  za fold  mr seen                                       tab box · ? keys
```

- A new **review** group in the rail (`railThreads`, `railCommits`,
  `railSend`). Selecting an item previews it on the right; `⏎` / `l` focuses
  it. 04, 05 and 06 plan each pane.
- `T` `C` `S` select the item and focus its pane, from anywhere in the
  workbench.
- Paths are numbered in the row (`1 Open → walk`) through the shared
  `sideRow`.
- The rail box uses `toneContext`.

Breadcrumb: `<review label>` plus ` › <rail section> › <item>`; the
inner panes extend it (`› diff › step 2/3`, `› threads › ana · walk.go:42`).

## Keys

| Where | Key | Does |
| --- | --- | --- |
| rail | `1`–`9` | Path 1–9, as today |
| rail | `⏎` `l` | Focus the right pane (diff, threads, commits, send, overview scroll) |
| rail | `h` | Fold the current tree node, or go to its parent row (yazi-like) |
| rail | `esc` `-` `q` | Back to the inbox, or quit when the review was opened from the command line |
| any pane | `T` `C` `S` | Threads, commits, send |
| any pane | `\` `<` `>` `=` | As today |
| right pane | `esc` `-` `q` `h`* | Focus back to the rail; *`h` only where it isn't a motion |

## Changes (`workbench.go`, `views.go`, `review.go`)

- Add the three rail item kinds and include them in `railItems()`; render
  them with counts in `renderRailBox`.
- `renderRightBox` dispatches to `renderThreadsPane`, `renderCommitsPane`
  and `renderSendPane` (04–06). Until those land, they reuse the current
  `*Lines` bodies wrapped in a box.
- `railPaneKeys()` and `rightPaneKeys()` return `keymap`s.
- Move the hint tags at `:1167` and `:1188` into the pane's keys.
- `reviewBack`: right pane → rail → leave the review. Replace
  `views.go:73-79` and `workbench.go:367`.
- Remove `viewThreads`, `viewCommits` and `viewSend` once 04–06 land.
  Remove `review.view` if only the workbench is left.

## Tests (`review_integration_test.go`, `graph_test.go`)

- The rail lists threads, commits and send, with counts.
- `T` from the diff focuses the threads pane, and `esc` returns to the rail
  with its cursor on threads.
- `q` on the rail goes back to the inbox (with a store) and doesn't quit.
- The finding preview's title has no key hint; the hint is in its bottom
  edge.

## Docs

`usage.md` › The review rail; update ADR 0022's view list (pointing to
0023).

## PR

`feat(tui): add threads, commits and send to the review rail`.
