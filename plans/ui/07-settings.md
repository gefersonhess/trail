# 07 · Settings

## Today (`settings.go`)

```
╭─ settings ───────────────╮┏━ github.acme.internal  5/26 · ● connected · 10:42 ━━━━━━━┓
│ hosts                    │┃   sign in      env $ACME_GITHUB_PAT                      ┃
│ ▸ github.acme.internal 22│┃   check every  2m                                       ┃
│   + add a host           │┃   repository                      watch     notify      ┃
│ general                  │┃ ▸ accounts/api                    all       all         ┃
│   appearance             │┃   + add a repository                                    ┃
│   review                 │┃                                                         ┃
│   ai                     │┃                                                         ┃
╰──────────────────────────╯┗━ w watch · N notify · a add · d remove ━━━━━━━━━━━━━━━━━┛
  sign in: gh · keychain · [env]  read from $ACME_GITHUB_PAT once, when trail starts
```

- The layout is already the ADR 0021 pattern, so it changes the least.
- `h` and `esc` go back to the categories; `q` quits even inside a category.
- The help leaves out `D` (drafts), which `usage.md` documents.
- The instructions text area and the add/rename inputs take the keys
  (`a.typing()`).

## Target

```
 trail │ inbox  review  [settings] │ github.acme.internal › accounts/api
╭─ settings ───────────────╮┏━ github.acme.internal  5/26 · ● connected · 10:42 ━━━━━━━┓
│ hosts                    │┃   sign in      env $ACME_GITHUB_PAT                      ┃
│ 1 github.acme.internal 22│┃   check every  2m                                       ┃
│   + add a host           │┃   repository                      watch     notify      ┃
│ general                  │┃ ▸ accounts/api                    all       all         ┃
│ 2 appearance             │┃   + add a repository                                    ┃
│ 3 review                 │┃                                                         ┃
│ 4 ai                     │┃                                                         ┃
╰──────────────────────────╯┗━ w watch · D drafts · N notify · a add · d remove ━━━━━━━┛
  sign in: gh · keychain · [env]  read from $ACME_GITHUB_PAT once, when trail starts
 settings  w watch  D drafts  N notify  a add  d remove                 tab box · ? keys
```

- Categories are numbered through the shared `sideRow`. A digit opens one
  from either box (hosts first, then appearance, review, ai).
- The breadcrumb names the category, then the row under the cursor when it
  is a repository.
- The choices line under the boxes stays. It describes the value, not the
  keys, so it doesn't break the "keys only in the bottom edge" rule.

## Keys

| Box | Key | Does |
| --- | --- | --- |
| any | `1`–`9` | Open that category, focusing the settings box |
| any | `[` `]` | Previous and next category |
| categories | `j` `k` | Move |
| categories | `⏎` `l` | Focus the settings box |
| settings | `⏎` `space` | Change the value |
| settings | `w` `D` `N` `a` `d` | As today |
| settings | `h` `esc` `-` `q` | Focus the categories |
| categories | `esc` `-` `q` | Leave settings (back to the previous screen), or quit at the top |
| text box | `ctrl+s` `esc` | Save, cancel (as today; the nav stack is bypassed while typing) |

On narrow windows (one box at a time) this works as today, with `q` added.

## Changes (`settings.go`)

- `settingsKeys` and `settingsPanes` become `keymap`s; the help is generated
  from them, which fixes the missing `D`.
- `settingsBack` replaces `settings.go:269-271`.
- Number the categories in `settingsLines`.
- Leaving settings: there's no "previous screen" today. Decide in ADR 0023
  whether `q` from the top of settings goes back to the last screen (needs a
  screen history) or quits. **Recommended:** go back to the last screen,
  since you usually open settings from another screen.

## Tests (`settings_test.go`)

- From the inbox, `alt+3`, then `3`, opens review settings.
- `q` inside a category focuses the categories; `q` again goes back to the
  screen you came from.
- `?` lists `D drafts`.
- The header shows `github.acme.internal › accounts/api` on a repository
  row.

## PR

`feat(tui): number settings categories and add the settings breadcrumb`.
