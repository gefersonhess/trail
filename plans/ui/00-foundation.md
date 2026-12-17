# 00 · Shared foundation

Everything the screen plans build on. Build this first. It changes no
screen's layout yet, only the frame around the screens and the plumbing.

## Today

- `tabBar()` (`view.go`) draws ` trail  inbox  review  settings ` plus the
  notice. It shows nothing about where you are inside a screen.
- The status line has two formats. `focusLine` is used with two or more
  panes; `statusKeys()` with one pane, e.g. when `\` hides the rail.
- Keys are written separately in `pane.keys`, `statusKeys()`, `helpLines()`
  and `docs/usage.md`.
- Back is handled in at least five places: `views.go:73-79`,
  `settings.go:269`, `pathview.go:533-541`, `workbench.go:367` and
  `app.go:316`.
- `1` `2` `3` switch screens (`app.go`), except in the review rail, where
  they pick paths.

## Target

```
 trail │ inbox  [review]  settings │ accounts/api #412 › paths › Open → walk          ● ai reviewing…
 ┏━ review ━━━━━━━━━━━━━━┓╭─ diff · difftastic · step 2/3 ──────────────────────────────╮
 ┃ …                     ┃│ …                                                          │
 ┗━ ⏎ diff · za fold ━━━━┛╰────────────────────────────────────────────────────────────╯
 review  ⏎ diff  za fold  mr seen                                        tab box · ? keys
```

## Changes

1. **ADR 0023** `docs/adr/0023-one-navigation-grammar.md`, from the template.
   It covers the decisions table in `../consistent-navigation.md` and the
   prior art (lazygit, k9s #3663, yazi, gh-dash, bubbles/help). It
   supersedes ADR 0022's separate threads, commits and send views and the
   `1` `2` `3` screen keys from ADR 0019.
2. **Key table type** (`internal/tui/keymap.go`):
   ```go
   type binding struct {
       keys  []string // what keyseq matches: "j", "down"
       label string   // the key as shown: "j k", "⏎"
       short string   // bottom edge and status line: "open"
       long  string   // ? overlay: "open the pull request's review"
       edge  bool     // shown in the bottom edge, not only in ?
   }
   type keymap []binding
   func (m keymap) commands() []string // for keyseq.feed
   func (m keymap) edge() [][2]string  // for box.keys and pane.keys
   ```
   `pane.keys` becomes a `keymap`. The existing `[][2]string` call sites keep
   working through `edge()` until each screen plan moves its keys over.
3. **Navigation stack** (`internal/tui/nav.go`). Each screen keeps a
   `[]crumb{label string}` that it pushes and pops as it goes in and out. The
   app reads it for the header. One function handles back:
   ```go
   // back pops one level of the current screen and reports whether there
   // was one; q at an empty stack quits.
   func (a *App) back() (tea.Cmd, bool)
   ```
   Each screen registers what a pop does (`inboxBack`, `reviewBack`,
   `settingsBack`), so the five scattered `esc` / `-` / `q` cases become one
   dispatch in `App.key`. Typing (`a.typing()`) bypasses it.
4. **Header.** `tabBar()` becomes `header()`: the brand, the screen tabs
   (active one in `activeTab`), `│`, the breadcrumb and the notice at the
   right. The breadcrumb is cut from the front with `clipLeft`; the tabs
   shrink to their initials below `narrowBelow`.
5. **Status line.** Always `focusLine`'s format; a one-pane layout passes its
   single pane. Delete `statusKeys()` and `context()`: the header now does
   their job.
6. **Screen keys.** `alt+1` `alt+2` `alt+3` and `gt` `gT`. Bare `1` `2` `3`
   go to the screen's own handler.

## Tests (`app_test.go`)

- `header` names the active tab and the breadcrumb on each screen.
- `alt+3` opens settings and `alt+1` the inbox; bare `3` in the inbox doesn't
  switch screens.
- `q` on the inbox's top level quits; `ctrl+c` quits from inside a popup.
- With the rail hidden, the status line still has the `tab box · ? keys`
  right side.
- Move `settings_test.go`'s `runes("3")` (×8) and `app_test.go:65` to
  `alt+3` and `alt+2`.

## Docs

`usage.md` › Moving around: the rules table from `README.md`.

## PR

`feat(tui)!: add an app header, one back key and alt+N screens`. The ADR
goes in the same PR or just before it as `docs(tui): …`.
