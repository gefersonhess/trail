# One navigation grammar for every screen

- Feature Name: `one_navigation_grammar`
- Start Date: 2026-12-16
- RFC PR: [gefersonhess/trail#0000](https://github.com/gefersonhess/trail/pull/0000)
- Tracking Issue: none

## Summary
[summary]: #summary

Every screen of the trail app answers the same keys for the same jobs. `esc`,
`-` and `q` go back one level; past the top of a screen they return to the
screen it was opened from, and only then does `q` quit. `alt+1` `alt+2`
`alt+3` pick a screen, so bare digits belong to the screen: a sidebar's
numbered items, or a count. A header names the screens and where the reviewer
is inside the current one. The status line always names the focused box, its
keys, and `tab box · ? keys`. Each pane declares its keys once, in a
`keymap`, which drives the bottom edge, the status line and the `?` overlay.
This supersedes `1` `2` `3` as screen keys
([ADR 0019](0019-one-terminal-app.md)), and the separate threads, commits and
send views of [ADR 0022](0022-review-workbench.md), which become workbench
panes.

## Motivation
[motivation]: #motivation

The screens grew one at a time, and so did their keys:

- `q` closed threads, send and commits, but quit the app from the review
  rail one level up. Pressing it twice out of habit left trail.
- Back was `-` in the diff and the list views, `esc` and `h` in settings,
  and `esc` in the inbox only cleared the filter. Five places in the code
  handled it, each a little differently.
- `1` `2` `3` switched screens, except in the review rail, where `1`–`9`
  picked paths.
- The status line had two formats: one with the focused box's keys, and one
  hand-written per screen when a layout had a single box, such as the
  workbench with its rail hidden.
- Keys were typed four times: a pane's keys, the status line, the `?` screen
  and `docs/usage.md`. They drifted: the settings help left out `D`, and the
  commits view had no help at all.
- The top line showed which screen was active, but not where inside it.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

The app looks like this on every screen:

```
 trail  inbox  review  settings  │ #412 Fix routing › paths › Open → walk
┏━ review ━━━━━━━━━━━━━━┓╭─ diff · difftastic · step 2/3 ─────────────────╮
┃ …                     ┃│ …                                             │
┗━ ⏎ diff · za fold ━━━━┛╰───────────────────────────────────────────────╯
 review  ⏎ diff  za fold  mr seen                              tab box  ? keys
```

The header's breadcrumb is what `esc`, `-` and `q` peel: each press leaves
one level, the rightmost part of the breadcrumb.

| Keys | Everywhere |
| --- | --- |
| `esc` `-` `q` | Back one level. At the top of a screen, back to the previous screen; `q` with nowhere left to go quits. |
| `ctrl+c` | Quit from anywhere. |
| `alt+1` `alt+2` `alt+3`, `gt` `gT` | Pick a screen, or the next and previous one. |
| `tab` `shift+tab`, `ctrl+h j k l` | Move the focus between boxes. |
| `?` | The keys of the screen. |

While a text box or a popup has the keys, they go to it: `esc` closes the
popup, and `q` is a letter.

To add a key to a pane, add a `binding` to its `keymap`: the keys that run
it, how the key is shown, a word for the bottom edge and a sentence for `?`.
Never write a key hint into a box's title or body. One exception: with
`review.jump_hints` on, the diff's top edge can name where `]s` goes
(`]s → G`). That names a jump target, not a key to learn, and the reviewer
turns it on.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **`App.back(key)`** (`internal/tui/nav.go`) is the only place back is
  handled. It asks the current screen to leave one level
  (`inboxBack`, `review.back`, `settingsBack`). When the screen is at its top,
  it pops `App.history`, the screens left for another, each kept once so
  going back never loops. With nothing left, `q` quits and `esc` and `-` do
  nothing.
- **Levels.** Inbox: the filter, then the repository, then the focus back to
  the pull requests. Settings: the settings box, then the categories. Review:
  a list view, then (on `esc` only) a `V` selection and **this line**, then
  the diff or preview, then the rail.
- **`App.crumbs()`** builds the breadcrumb from the same state, so it always
  names what back will leave. It is cut from the front with `clipLeft`, and
  the screen names shrink to their numbers under `narrowBelow`.
- **`keymap`** (`internal/tui/keymap.go`) holds `binding`s: `keys` for
  `keyseq`, `label` for `?`, `short` for the bottom edge and the status line,
  `chip` when the label is too long for an edge, and `long` for `?`.
  `globalKeys` is the "everywhere" table. Each pane's keymap is in
  `internal/tui/keymaps.go`, and its key handler reads only the keys the
  keymap names (`keymap.commands()`), so a key can't work without being in
  `?`. The `?` overlay (`help.go`) lists the focused pane's keymap, then the
  screen's other panes, then `globalKeys`.
- **Digits.** `alt+N` picks screen N, from anywhere a text box doesn't have
  the keys. Bare digits reach the screen: paths in the review rail, counts in
  the diff, and, next, numbered sidebar items in the inbox and settings.
- **Status line.** Always the focused pane's name and keys, then the global
  keys with a `short` word. A screen with no panes names itself.

## Drawbacks
[drawbacks]: #drawbacks

- `alt+N` doesn't reach the app in terminals that don't send Option as Meta,
  such as macOS Terminal by default. `gt` `gT` still work there.
- Leaving a review from deep inside takes several presses of `q`; `ctrl+c`
  quits at once.
- `q` going back is a change for anyone used to it quitting from the rail.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **`q` always quits, `esc` goes back**, as lazygit, gh-dash and yazi do.
  Simple, but trail's own list views already used `q` to go back, and one
  stray `q` deep in a review would end the session.
- **`q` never quits, `ZZ` or `ctrl+c` does.** No accidental exits, but
  harder to discover and three keys for back.
- **Keep `1` `2` `3` for screens.** It blocks numbering sidebar items, which
  is what lets a reviewer jump from the pull request list straight to another
  section.
- **`gi` `gr` `gS` for screens.** No terminal setup needed, but `g`
  sequences already mean motions and toggles (`gg`, `gs`, `gd`).

## Prior art
[prior-art]: #prior-art

- lazygit: `quit: [q, <ctrl+c>]`, `return: <esc>`; `quitOnTopLevelReturn`
  (off by default) lets `esc` quit at the top. `1`–`5` jump to a panel, and
  its keybinding docs and `?` are generated from one table.
- k9s: `esc` goes back and `:q` or `ctrl-c` quits. Users asked for `q` to go
  back ([#625](https://github.com/derailed/k9s/issues/625),
  [#832](https://github.com/derailed/k9s/issues/832)); k9s added it in
  [#3663](https://github.com/derailed/k9s/pull/3663) on screens without
  input.
- yazi: `h` and `l` leave and enter a directory, `esc` escapes a mode, and
  `q` quits.
- Bubble Tea's `bubbles/help` renders short and full help from the same
  `key.Binding` values that the update loop matches.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None. `h` doesn't go back in the diff, which was open here: it stays free
for scrolling sideways, and `esc` `-` `q` leave the diff
(`plans/ui/03-review-diff.md`).

## Future possibilities
[future-possibilities]: #future-possibilities

- The screen plans in `plans/ui/`: numbered sidebars, threads, commits and
  send as workbench panes, a generated `?` overlay, and a test that draws
  every screen at several widths.
