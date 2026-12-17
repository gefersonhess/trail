# Plan: one look and one navigation grammar for every screen

The options and the research behind these choices are in
`/tmp/trail-nav-options.md`.

## Decisions

| Topic | Decision |
| --- | --- |
| `q` | Back one level. Quits only at the top of a screen. `ctrl+c` always quits. |
| Back | `esc` and `-` everywhere; `h` too in tree-like lists (rail, settings categories, inbox sidebar). |
| `h` / `l` | Out and in, on every screen. They no longer switch inbox sections. |
| Digits | Jump to a sidebar's numbered item from any box, without moving the focus: inbox sections, review paths (as today), settings categories. In the diff they stay counts. `[` `]` cycle the items. |
| Screens | `alt+1` `alt+2` `alt+3`, plus `gt` `gT`. Bare `1` `2` `3` no longer switch screens. |
| Threads, commits, send | Panes in the review workbench. The rail stays; `T` `C` `S` still open them; `esc` returns. |
| Header | Screen tabs, then a breadcrumb of where you are, then the notice or background status. |
| Keys | One table per pane drives the bottom edge, the status line and `?`. No key hints in box titles or body text. |

## Steps (one PR each, each ending with `scripts/check` green)

1. **ADR 0023 (`docs/adr/0023-one-navigation-grammar.md`).** Record the
   decisions above, with the lazygit, k9s, yazi and gh-dash prior art. It
   supersedes:
   - ADR 0022's `viewThreads`, `viewCommits` and `viewSend` staying separate
     views;
   - `1` `2` `3` as screen keys (ADR 0019 and `usage.md`).
   PR: `docs(tui): adopt one navigation grammar for every screen`.

2. **Threads, commits and send as workbench panes.** The user asked to start
   with this.
   - Add rail entries `threads N`, `commits N` and `send N` under
     `needs you`, or as a `review` group just above `paths`. Selecting one
     previews it in the right box, and `⏎` / `l` focuses it.
   - Move `threadsLines`, `commitsLines` and `sendLines` into `box`
     renderers for the right pane: list and detail stacked inside it, with
     keys in its bottom edge from one key table. Drop the hint text from the
     bodies (`views.go:439`, `views.go:313`).
   - `T` `C` `S` select the rail entry and focus the pane. `esc`, `-`, `q`
     and `h` return focus to the rail.
   - Remove `viewThreads`, `viewCommits` and `viewSend`. `review.view` then
     has only the workbench, so drop the field if nothing else needs it.
   - Tests: open each pane with its key and from the rail; `esc` returns to
     the rail with the cursor where it was; the bottom edge shows the pane's
     keys. Update `threads_integration_test.go` and
     `review_integration_test.go`.
   - Update `docs/usage.md` (Review threads, Send) and ADR 0022's view list.
   - PR: `feat(tui): open threads, commits and send in the workbench`.

3. **Navigation stack, `q` / `esc` / `-` / `h` and the header.**
   - Add a small stack type in `internal/tui` (e.g. `nav.go`). Each screen
     pushes a level when it goes in (inbox section › PR list, rail › diff ›
     this line, settings categories › category) and pops one on back.
     `q` at an empty stack quits. Replace the scattered `"-"`, `"esc"` and
     `"q"` cases in `views.go:73-79`, `settings.go:269`, `pathview.go:533-541`,
     `workbench.go:367` and `app.go:316`.
   - Replace `tabBar()` with the header: `trail │ inbox [review] settings │
     <breadcrumb>   <notice>`. The breadcrumb comes from the stack, cut from
     the front with `clipLeft` when the window is narrow.
   - `alt+1/2/3` switch screens. Remove bare `1` `2` `3` from `App.key`, and
     move the tests to `alt+N` (`app_test.go:65`, `settings_test.go` ×8).
   - Status line: always `focusLine`'s format (`<box> <keys>   tab box ·
     ? keys`), including a one-pane layout with the rail hidden. Delete
     `statusKeys()`.
   - Tests: `q` from the diff returns to the rail and from the rail to the
     inbox, and `q` at the top quits. The header names the breadcrumb on each
     screen. `alt+3` opens settings.
   - PR: `feat(tui)!: one back key grammar and an app header`.

4. **Numbered sidebars.**
   - Inbox: number the sections 1–5 in the sidebar. A digit picks one from
     any box and leaves the focus where it was. `[` `]` cycle. `h` / `l`
     become out and in (sidebar ⇄ PR list) instead of switching sections.
     `J` `K` stay for repositories.
   - Settings: number the categories. A digit picks one from either box.
     `h` / `l` are already out and in.
   - Review rail: already uses `1`–`9`; check that it follows the same
     rendering (number in the row).
   - One helper draws a numbered sidebar row (`sideRow` gets the index), so
     the three sidebars look the same, with the same tone: `toneContext`
     for every sidebar, fixing the rail's `toneStructure`.
   - Tests: in the inbox with the PR list focused, `2` shows waiting and the
     list stays focused. In settings, a digit opens a category.
   - PR: `feat(tui)!: number sidebar items and jump to them by digit`.

5. **One key table, generated help.**
   - Each pane declares its keys once: key, short label for the bottom
     edge, long description for `?`, and an optional group. `pane.keys`,
     the bottom edge and `helpLines()` all read it. `helpLines()` becomes an
     overlay listing the focused screen's panes and then "everywhere".
   - Move key hints out of box titles (`workbench.go:1167`,
     `workbench.go:1188`) into the panes' keys.
   - A test walks every pane: each command in its `*Keys` slice that
     changes state appears in its table, and every table entry is a real
     command. This catches drift such as the missing `D` in settings.
   - PR: `refactor(tui): generate the help from each pane's keys`.

6. **One empty and loading style; a test across sizes.**
   - Empty and loading states (`"No review open…"`, the inbox without a
     store, `"reading the commits"`, `"reading the pull request"`) render
     as a box holding a muted message, through one helper.
   - A test renders every screen and pane at 70, 120 and 200 columns. It
     checks that no line passes the window and that the header and status
     line are present. This closes ADR 0021's open item.
   - PR: `test(tui): draw every screen at three widths`.

`docs/usage.md` is updated in the same PR as each behaviour change: Moving
around, Inbox, Review, Settings and Layout.

## Risks

- Steps 3 and 4 change keys people use now (`q` in the rail, `1` `2` `3`,
  inbox `h` `l`). Hence the `!` in those PR titles, and the changes listed
  at the top of `usage.md`.
- `alt+N` doesn't reach the app in terminals where macOS Option isn't sent
  as Meta. `gt` `gT` remain as the fallback; `usage.md` says how to set up
  the terminal.
- Step 2 is the largest. If the rail gets crowded, threads, commits and send
  can be a folded `review` group.

## Out of scope

- Popup redesigns (Ask AI, search) beyond `esc` closing them.
- New features in threads, commits or send.
