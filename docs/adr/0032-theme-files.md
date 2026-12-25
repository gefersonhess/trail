# Reviewers can add their own themes

- Feature Name: `theme_files`
- Start Date: 2026-12-24
- RFC PR: [gefersonhess/trail#214](https://github.com/gefersonhess/trail/pull/214)
- Tracking Issue: none

## Summary
[summary]: #summary

A reviewer adds a theme by writing `themes/<name>.toml` next to `config.toml`.
The file extends a built-in theme and lists only the colors it changes.

## Motivation
[motivation]: #motivation

The app has four themes, and a reviewer who uses another one in their editor and
terminal had no way to match it short of a pull request to trail.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```toml
extends = "night"

[colors]
accent = "#FF79C6"
```

Saved as `themes/pink.toml`, this is the theme `pink`, chosen like a built-in
one: in settings, with `theme` in `config.toml`, or with `TRAIL_THEME`.

The names under `[colors]` are now something reviewers write in their files.
Renaming or removing one breaks those files, so treat it as a breaking change,
and only add a color that a screen draws.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `internal/tui/theme.go` reads the files through an `fs.FS`; `cmd/trail` gives
  it the folder. A missing folder means no themes.
- `extends` takes a built-in theme only, `solarized-dark` when left out. With no
  chains there are no cycles to detect.
- A value is `#RRGGBB`, a terminal color from 0 to 255, or empty for the
  terminal's own. Anything else is an error, and so is an unknown color or key,
  as in `config.toml`.
- The reviewer's file wins over a built-in theme of the same name, so a theme
  trail adds later never changes how their app looks.
- A mistake in the chosen theme stops trail at startup, like one in
  `config.toml`. When cycling themes in settings, a file that doesn't load is
  reported in the corner and skipped.
- The files are read at startup and each time the theme changes.

## Drawbacks
[drawbacks]: #drawbacks

- The names of the colors can't change freely any more.
- The contrast tests cover the built-in themes only. A reviewer's theme can be
  hard to read, and trail doesn't warn about it.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Colors in `config.toml`.** One file less, but settings rewrites that file on
  every change and would drop the comments in it, and a theme couldn't be shared
  as a file.
- **Files that set every color.** No `extends` to explain, but every color added
  to trail would break every theme until its owner added it too.
- **Reading other tools' themes**, such as base16 or a Neovim colorscheme. They
  have no names for what trail draws, such as code outside the current step, so
  those colors would have to be guessed.

## Prior art
[prior-art]: #prior-art

Helix has a folder of TOML themes with `inherits`. trail.nvim copied the colors
from the reviewer's own Neovim, at the cost of starting it each time.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

Drawing the app again as soon as the theme's file is saved, and a list in
settings that previews each theme.
