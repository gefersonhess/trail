# 05 · Review: commits

## Today (`views.go:415`)

```
  commits  oldest first
  a1b2c3d  ana      fix: retry
▸ d4e5f6a  bo       feat: routing
  ⏎ review this commit · V then ⏎ a run of them · a all of them · - back
```

The commits are plain lines with no box, the key hints are written into the
body, and the view replaces the workbench.

## Target: the right pane of the workbench

```
 trail │ inbox  [review]  settings │ #412 › review › commits
╭─ review ───────────╮┏━ commits  12 · oldest first ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
│ …                  │┃  a1b2c3d  ana  fix: retry                                       ┃
│  threads   3 open  │┃▸ d4e5f6a  bo   feat: routing                                    ┃
│▸ commits  12       │┃  9f8e7d6  ana  test: walk depth                                 ┃
│  send      2       │┃                                                                 ┃
╰────────────────────╯┗━ ⏎ review it · V range · a all · esc rail ━━━━━━━━━━━━━━━━━━━━━━━━┛
```

- A range being marked shows in the tag: `commits  12 · marking 3`.
- Reviewing one commit or a run calls `a.reopen`, which rebuilds the
  review. The breadcrumb's label then shows the range (`#412 @ d4e5f6a`), as
  `r.reopened` does today.
- The commits and since items in `needs you` (`Δ 3 commits since…`) open
  this pane with those commits marked.

## Keys

| Key | Does |
| --- | --- |
| `j` `k` `gg` `G` | Move |
| `⏎` | Review this commit, or the marked run |
| `V` | Start or stop marking a run |
| `a` | Back to the whole change |
| `esc` | Stop marking; then focus the rail |
| `-` `q` `h` | Focus the rail |

## Changes

- `commitsLines` becomes `renderCommitsPane`, which returns box rows and
  uses `columns()` for the sha, author and subject (ADR 0021) instead of the
  hand-picked `a.width/4`.
- Delete the hint line (`views.go:439`).
- `commitsKey` takes a `keymap`.

## Tests (`review_integration_test.go`)

- `C` shows the commits pane, its bottom edge has `⏎ review it`, and its
  body has no hint text.
- `V` `j` `⏎` reopens the review on a two-commit range, and the header shows
  it.
- `esc` while marking stops marking, and a second `esc` focuses the rail.

## PR

`feat(tui): show the commit picker in the workbench`.
