# 06 · Review: send

## Today (`views.go:298`)

```
  send the review
   comment  [approve]  request-changes  draft

  no overall comment (b to write one)

  ☑ blocking  walk.go:41   should this be >= ?
  ☐ nit       open.go:12   rename to …
```

The view is plain lines with no box, a hint sits in the body ("b to write
one"), and the verdict pills are the only styled part.

## Target: the right pane of the workbench

```
 trail │ inbox  [review]  settings │ #412 › review › send
╭─ review ───────────╮┏━ send  2 of 3 comments · approve ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
│ …                  │┃  verdict   comment  [approve]  request-changes  draft           ┃
│  threads   3 open  │┃  overall   no overall comment                                   ┃
│  commits  12       │┃                                                                 ┃
│▸ send      2       │┃▸ ☑ blocking  walk.go:41   should this be >= ?                   ┃
│                    │┃  ☐ nit       open.go:12   rename to …                           ┃
╰────────────────────╯┗━ v verdict · b comment · space include · S send · esc rail ━━━━━━━┛
```

- The verdict and the overall comment are rows labelled like the settings
  rows (ADR 0021's label and value columns).
- The empty state ("no comments waiting to be sent") uses 08's helper inside
  the box.
- After `S` succeeds, the notice says `sent · approve · 2 comments`, and the
  rail's send count drops to 0.

## Keys

| Key | Does |
| --- | --- |
| `j` `k` `gg` `G` | Move through the comments |
| `v` | Cycle the verdict |
| `b` | Write the overall comment (compose popup) |
| `space` | Include or leave out the comment |
| `d` | Delete the comment |
| `⏎` | Go to the comment's line in the diff (`esc` comes back) |
| `y` | Copy as markdown |
| `S` | Send to GitHub |
| `esc` `-` `q` `h` | Focus the rail |

## Changes

- `sendLines` becomes `renderSendPane`, with `columns()` for the kind,
  location and text.
- The text "(b to write one)" goes; `b` is in the bottom edge.
- `sendKey` takes a `keymap`.

## Tests (`review_integration_test.go`)

- `S` from the rail focuses the send pane, and `v` cycles the verdict in
  the title tag.
- `⏎` on a comment opens its line; `esc` returns to send with the same
  comment selected.
- With no drafts, the box shows the empty message and the bottom edge still
  shows `v` and `b`.

## PR

`feat(tui): show the send review pane in the workbench`.
