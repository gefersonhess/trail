# UI consistency plans

The direction is in `../consistent-navigation.md` (approved). Each file here
plans one screen: what it does today, the target layout, its keys, its
breadcrumb, the code changes, the tests and its PR.

| # | Plan | Depends on |
| --- | --- | --- |
| 00 | ✅ [Shared foundation](00-foundation.md): ADR, header, nav stack, key tables, status line — merged in #139 | — |
| 01 | ✅ [Inbox](01-inbox.md) — merged in #147 | 00 |
| 02 | ✅ [Review: rail and preview](02-review-rail.md) — merged in #141 | 00 |
| 03 | ✅ [Review: diff and this line](03-review-diff.md) — merged in #146 | 00, 02 |
| 04 | ✅ [Review: threads](04-review-threads.md) — merged in #143 | 00, 02 |
| 05 | ✅ [Review: commits](05-review-commits.md) — merged in #144 | 00, 02 |
| 06 | ✅ [Review: send](06-review-send.md) — merged in #145 | 00, 02 |
| 07 | ✅ [Settings](07-settings.md) — merged in #148 | 00 |
| 08 | [Overlays: help, popups, Ask AI, empty states](08-overlays.md): keys overlay, popups and empty states ✅ #149; three widths test next | 00 |

01 and 07 can be built in parallel after 00, and so can 04, 05 and 06
after 02.

## The rules every screen follows

| Rule | Detail |
| --- | --- |
| Header | `trail │ inbox [review] settings │ <breadcrumb>            <notice>` |
| Status line | `<focused box>  <its keys>             tab box · ? keys` |
| Boxes | Every region is a `box`. Keys appear only in the focused box's bottom edge, never in titles or body text. |
| Sidebars | Tone `toneContext`. Items are numbered; a digit picks one from any box. `[` `]` cycle them. |
| Move | `j` `k` `gg` `G`, `ctrl+d` `ctrl+u` |
| In / out | `⏎` `l` go in; `h` goes out in trees; `esc` `-` `q` go out everywhere |
| Quit | `q` at the top of a screen; `ctrl+c` anywhere |
| Focus | `tab` `shift+tab` `ctrl+h` `ctrl+j` `ctrl+k` `ctrl+l` |
| Screens | `alt+1` `alt+2` `alt+3`, `gt` `gT` |
| Help | `?` overlay, generated from the key tables |
| Empty / loading | a box holding one muted line |
