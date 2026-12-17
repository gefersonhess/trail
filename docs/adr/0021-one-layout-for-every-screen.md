# One layout for every screen

- Feature Name: `one_layout`
- Start Date: 2026-12-14
- RFC PR: [gefersonhess/trail#102](https://github.com/gefersonhess/trail/pull/102)
- Tracking Issue: none

## Summary
[summary]: #summary

Every screen of the trail app takes its proportions from one set of rules in
`internal/tui/layout.go`, never from widths written into the screen. A
sidebar is about a quarter of the window, between 24 and 40 columns. Under 80
columns a screen shows one box at a time; from 120 every box shows. A table's
columns are as wide as their widest cell, one column takes what is left, and a
name too long to fit keeps its end. Paragraphs wrap at 100 columns. None of
this is a setting.

## Motivation
[motivation]: #motivation

The first screens were drawn at the 120 by 40 the tests run at, and each one
picked its own numbers: a sidebar 34 wide, `w-14` for a reason line,
`a.width-34` for a path's name, `%-24s` for a package, `(w-2)/2` for two
boxes side by side, about 40 in all. Each number held only for the content it
was picked with. With a real config, 22 repositories on one host, the
screens broke:

- `strat/go-tenant-routing-datasource`, 34 characters, pushed the age of a
  pull request out of the inbox's box, and the watch and notify columns of
  settings out of line.
- A narrow terminal, such as a split beside an editor, squeezed two boxes
  side by side until neither held a line of code.
- A wide one stretched comments and descriptions into lines too long to read.

Settings showed it most. It was one list with three sets of hand-typed
column widths, values written as sentences, and key hints inside the values.
Its general settings sat below the 22 repositories.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

When you draw a screen, ask the layout for widths instead of computing them:

```go
sideW := sidebarWidth(a.width)          // 24 at 80 columns, 32 at 120, 40 from 150
cols := split(w, 2, 1, 1)               // two boxes, two cells apart, filling w exactly
widths := columns(rows, inner, 0, 2)    // column 0 takes what the others leave
name := clipLeft(repo, widths[0])       // …/go-tenant-routing-datasource
```

Measure everything inside a box from the box's inside width, never from
`a.width`: `render` takes four cells for the border and padding.

Decide what the screen does under `narrowBelow` (80). Two boxes side by side
stack, through `besideOrStacked`. A sidebar and its main box show one at a
time, the focused one, and `tab` moves between them. From `fullFrom` (120)
every box shows; the path view keeps its graph and tests for that width so
the diff still has 80 columns.

Wrap prose (a pull request's description, comments, threads, AI findings) at
`proseMax`, 100 columns, however wide the window is. Diffs and tables take
the full width.

A list that needs height takes what the boxes around it leave, not a fixed
count: draw the fixed boxes first and measure them.

The settings screen is the pattern for a screen of settings:

```
╭─ settings ───────────────╮ ┏━ github.concur.com  5/26 · ● connected · 10:42 ━━━━━━━━━┓
│ hosts                    │ ┃   sign in      env $CONCUR_GITHUB_TOKEN                ┃
│ ▸ github.concur.com   22 │ ┃   check every  2m                                     ┃
│   + add a host           │ ┃   ai allowed   OFF                                    ┃
│                          │ ┃                                                       ┃
│ general                  │ ┃   repository                          watch     notify┃
│   appearance             │ ┃ ▸ strat/go-tenant-routing-datasource  all       all   ┃
│   review                 │ ┃   strat/hero-cli                      involved  all   ┃
│   ai                     │ ┃   + add a repository                                  ┃
╰──────────────────────────╯ ┗━ w watch · N notify · a add · d remove ━━━━━━━━━━━━━━━┛
  sign in: gh · keychain · [env]  read from $CONCUR_GITHUB_TOKEN once, when trail starts
```

Categories go in the sidebar and the selected one's settings in the main box.
Labels sit in one column and short values in the next; on and off are `ON`
and `OFF`. The line under the boxes lists the choices `⏎` cycles through,
the current one in brackets, and says what the setting does. Keys go in the
box's bottom edge, for the row under the cursor.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Constants.** `narrowBelow = 80`, `fullFrom = 120`, `sidebarMin = 24`,
  `sidebarMax = 40`, `proseMax = 100`, all in `internal/tui/layout.go`.
- **`sidebarWidth(w)`** is `min(max(w*27/100, 24), 40)`. 24 holds a
  section's name and its count. 40 holds a 34-character owner/name with the
  box's border, the marker and a count.
- **`split(w, gap, weights...)`** gives widths that, with the gaps, add up to
  exactly `w`. The last column takes what rounding leaves, and none is under
  one cell. The resume card's two boxes split 1:1; the overview's attention
  and AI boxes 3:2.
- **`columns(rows, avail, flex, gap)`** measures each column's widest cell
  with `lipgloss.Width`, so styling never counts. Column `flex` takes what is
  left. When the cells don't fit, `flex` shrinks first, down to one cell,
  then the widest of the others, so the total never passes `avail`. A caller
  that wants a column no wider than its content caps it after.
- **`cell(text, w, right)`** pads or cuts text to `w` cells; **`clipLeft`**
  cuts plain text keeping its end, for owner/name and paths.
- **What gives way first** is the least specific text: a pull request's host
  before its repository, a repository's owner before its name, a long title
  before the age that ends the row.
- **The footer and edges.** A box's keys are drawn in its bottom edge and the
  status line shows the focused box's. Text in a footer line is cut to the
  window, a path keeping its end.
- **Not configurable.** No `config.toml` key sets a width or a breakpoint. A
  setting can come later if someone needs one, as lazygit's `sidePanelWidth`
  did; adding it then breaks nothing.
- **Tests.** The tests run at 120 by 40 (ADR 0019), so they check alignment
  there: two rows' columns end in the same place, and no line passes the
  window. `TestApp_EveryScreenAtThreeWidths` (`widths_test.go`) draws every
  screen and pane at 70, 120 and 200 columns and checks that no line passes
  the window and that the header and the status line are there.

## Drawbacks
[drawbacks]: #drawbacks

- The widths test checks that a screen fits, not that it reads well: a
  column cut to one cell still passes.
- One box at a time under 80 columns hides context: in the inbox you need
  `tab` to see the sections.
- `ON` and `OFF` in settings are upper case where the rest of the app writes
  in lower case.
- Cutting a name from the front can hide which owner a repository belongs to
  when two owners share a name.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Fix each screen's numbers.** The smallest change, and it held for the
  content in front of us only, as the old numbers had.
- **A percentage alone for the sidebar.** Simple, but at 80 columns 27% is 21
  cells, too narrow for a section and its count, and at 200 it is 54, wider
  than any name needs. A minimum and a maximum around the percentage keep it
  readable at both ends.
- **The sources' sidebar of 16 to 22 columns.** It suits short category
  names; trail's sidebars list owner/name, which needs 40.
- **A layout engine** such as the flexbox proposal for lipgloss. More
  general, but the screens need four helpers, and a dependency for them would
  outweigh what it saves.
- **Settings in one column of boxes**, one per host. Fewer changes, but the
  general settings would still sit below every repository.
- **Making the proportions a setting now.** Nobody has asked for it, and it
  would be one more thing the settings screen must explain.

## Prior art
[prior-art]: #prior-art

- Monospace Design TUI sets the atomic unit at one cell, a navigation region
  of 8 to 20 columns beside content that takes the rest, a minimum of 80 by 24
  with 120 by 40 as the design canvas, and breakpoints at 80 and 120 where the
  sidebar collapses or widens.
- A published configuration-TUI template sizes its category pane as
  `min(22, max(16, w*0.27))`, aligns values in one column, keeps the selected
  setting's description in a footer line, and switches to one pane at a time
  below a width.
- GPUI Kit's design guide: give a sidebar a minimum, preferred and maximum
  width rather than a percentage alone, and give the detail pane the surplus.
- lazygit makes the side panel a fraction of the screen (`sidePanelWidth`,
  0.3333 by default) and stacks its panels automatically in a narrow window
  (`portraitMode: auto`, at 84 columns or fewer).

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether the tests should run screens at 70 columns too, which needs the
  test helper to take a size.
- Whether a long list in settings needs `/` to filter it, as the inbox has.

## Future possibilities
[future-possibilities]: #future-possibilities

- A test that draws every screen at 60, 80, 120 and 200 columns and checks
  that no line passes the window.
- A setting for the sidebar's fraction, if someone needs one, clamped to the
  same 24 to 40.
- The same rules for a web UI against the same server, in its own units.
