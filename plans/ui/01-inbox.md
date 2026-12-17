# 01 · Inbox

## Today

```
╭─ inbox ──────────────╮┏━ requested ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
│▸ requested         4 │┃   #     event      title                repo     size  ✓  age ┃
│  waiting           1 │┃▸ #412  new        Fix tenant routing   acc/api       ✓  2h ┃
│  yours             3 │┃  #398  2 replies  Add retry to fetch   acc/web       ●  1d ┃
│  watching         12 │┃                                                          ┃
│  done                │┃                                                          ┃
╰──────────────────────╯┃                                                          ┃
╭─ repositories ───────╮┃                                                          ┃
│▸ github.acme      22 │┃                                                          ┃
│   accounts         9 │┃                                                          ┃
╰──────────────────────╯┗━ ⏎ open · s size · d done · m mute · o github · / filter ━┛
```

- `h` `l` and `[` `]` switch sections from any box; `J` `K` switch
  repositories from any box.
- `j` `k` in the sections box are rewritten as `l` `h` (`inbox.go:162`).
- `⏎` in either sidebar only moves the focus to the list.
- `esc` clears the filter; `q` quits.
- The sidebars use `toneContext` and the list `toneStructure`.
- Without a store, the screen shows plain text with an `Inbox` title
  (`view.go`, `screenLines`).

## Target

```
 trail │ [inbox]  review  settings │ requested › github.acme/accounts           polled 2m ago
╭─ inbox ──────────────╮┏━ requested  4 ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
│ 1 requested        4 │┃   #     event      title                repo     size  ✓  age ┃
│ 2 waiting          1 │┃▸ #412  new        Fix tenant routing   acc/api       ✓  2h ┃
│ 3 yours            3 │┃  #398  2 replies  Add retry to fetch   acc/web       ●  1d ┃
│ 4 watching        12 │┃                                                          ┃
│ 5 done               │┃                                                          ┃
╰──────────────────────╯┃                                                          ┃
╭─ repositories ───────╮┃                                                          ┃
│▸ github.acme      22 │┃                                                          ┃
│   accounts         9 │┃                                                          ┃
╰──────────────────────╯┗━ ⏎ open · s size · d done · m mute · o github · / filter ━┛
 pull requests  ⏎ open  s size  d done  m mute  / filter                tab box · ? keys
```

The breadcrumb is `<section>` plus ` › <repo filter>` when one is set, plus
` › /query` while a filter is on.

## Keys

| Box | Key | Does |
| --- | --- | --- |
| any | `1`–`5` | Pick a section; the focus stays where it is |
| any | `[` `]` | Previous and next section |
| any | `J` `K` | Previous and next repository, owner or host (as today) |
| any | `/` | Filter |
| sections | `j` `k` | Move through the sections (no more rewriting to `h` `l`) |
| sections | `⏎` `l` | Focus the pull request list |
| repositories | `j` `k`, `za`, `a` | As today |
| repositories | `⏎` `l` | Focus the pull request list |
| pull requests | `j` `k` `gg` `G` | Move |
| pull requests | `⏎` `l` | Open the review (pushes the review screen) |
| pull requests | `h` | Focus the sections box |
| pull requests | `s` `d` `m` `o` | As today |
| any | `esc` `-` `q` | Pop: filter › repository filter › list focus › quit |

`esc` peels one layer at a time, so `q` never quits while a filter or a
repository is narrowing the list.

## Changes (`inbox.go`)

- Move `inboxKeys` and the `inboxPanes` keys to a `keymap` per pane.
- `sideRow` takes an index and draws `1 requested`. The settings and the
  review rail reuse it.
- Delete the `h` / `l` → section mapping and the `j` / `k` → `l` / `h`
  rewrite; digits pick a section instead.
- Push and pop crumbs: the repository filter (`J` `K`) and the search push
  one each, and `inboxBack` pops in the order above.
- Without a store: a `box{title: "inbox"}` holding the two muted lines,
  using 08's empty-state helper.

## Tests (`inbox_test.go`)

- With the list focused, `2` shows waiting and the list keeps the focus.
- `]` from done wraps to requested (or stops; decide during implementation
  and document it).
- `h` from the list focuses the sections; `l` from the sections focuses the
  list.
- `esc` with a filter and a repository set: the first press clears the
  filter, the second the repository; `q` then quits.
- The header shows `requested › github.acme/accounts`.
- Update existing tests that press `h` / `l` to switch sections.

## Docs

`usage.md` › Inbox, the keys table.

## PR

`feat(tui)!: number the inbox sections and make h l move the focus`.
