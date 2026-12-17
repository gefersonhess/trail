# One review workbench

- Feature Name: `review_workbench`
- Start Date: 2026-12-15
- RFC PR: [gefersonhess/trail#0000](https://github.com/gefersonhess/trail/pull/0000)
- Tracking Issue: none

## Summary
[summary]: #summary

> Back keys and the threads, commits and send views are superseded by
> [ADR 0023](0023-one-navigation-grammar.md).

The review screen becomes one persistent two-pane workbench instead of a resume
card, an overview, an AI triage screen, a path map, and a path view with its
own two-box sidebar. A single rail on the left holds `overview`, `needs you`
(answered threads, commits since the last review, open AI findings), and
`paths` (with changed tests and unpathed files folded at the end). The box on
the right previews whatever the rail's cursor rests on, and `⏎` enters the
code. Every review opens with the cursor on `overview`. This supersedes the
separate resume card, overview, AI triage and path-sidebar screens in
[ADR 0019](0019-one-terminal-app.md), while keeping
[ADR 0020](0020-the-ai-orients-it-never-reviews.md) and
[ADR 0021](0021-one-layout-for-every-screen.md).

## Motivation
[motivation]: #motivation

As features arrived, the review screen grew to eight sub-views (`viewResume`,
`viewOverview`, `viewPath`, `viewAI`, `viewThreads`, `viewCommits`, `viewMap`
and `viewSend`) and two stacked landing screens:

- Opening a pull request landed on the resume card, four boxes tall, and `r`,
  `R` or `q` moved to the overview, up to four more boxes repeating the AI
  findings and the paths.
- When someone answered a reply in a review thread, `why you're here` printed
  the sentence as plain text. Reaching the reply took leaving the card, opening
  `T`, and scanning open threads, which were not ordered by who spoke last.
- Inside a path, the sidebar split its height between the open path's graph and
  a `tests` box, hiding the other paths and `needs you` until the reviewer
  backed out with `-`.
- Borders, disclaimers, bottom-edge hints, free-standing hint lines and the
  status bar repeated the same keys three times.

Reviewing comes down to three questions: why am I back (`overview` and
`needs you`), what changed (`Δ since review` and the diff), and how does the
code reach it (`paths` and the AI's orientation). One spatial layout answers
all three without changing screens.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Opening any review, local or pull request, shows the workbench with the cursor
on `overview` at the top of the left rail:

- **`overview`** draws one clean summary on the right: failing CI checks (with
  `o` to open), why you're here and your note (`N`), the pull request's
  description and the AI's overview (`a` to run), commits pushed since your
  last review, and public API or dependency changes when there are any.
- **`needs you`** appears right under `overview` whenever something waits on
  you, and disappears when nothing does:
  - threads where someone else wrote last, or where you have an unsent reply:
    the right pane shows the diff hunk above the conversation, and `r` replies
    or `x` resolves in place;
  - commits pushed since your last sent review: the right pane lists those
    commits and the functions they touched, and `⏎` narrows the paths to them;
  - open AI findings: the right pane shows the finding above its diff context,
    and `y` turns it into your draft comment while `n` dismisses it.
- **`paths`** lists the paths through the change (`1`–`9` jump to one from
  anywhere in the rail, `gs` switches between everything and only what changed
  since your last review). `za` unfolds a path's call tree in the rail. Moving
  across paths or steps previews the `difftastic` diff on the right without
  marking hunks seen; `⏎` or `l` focuses the diff so scrolling marks hunks seen
  and Vim motions (`]s`, `]c`, `]]`, `cc`, `t`, `o`) take over. Changed tests
  and files on no path sit as folded groups at the bottom of `paths`.

Inside the diff, test coverage for the current step sits in the diff box's top
edge instead of a separate sidebar box, `\` hides or shows the rail when wide
lines or side-by-side diffs need the whole window, and `-` returns the focus to
the rail. `C` (commits range picker), `T` (all and resolved threads) and `S`
(send review) stay on their keys.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Failing checks.** `internal/forge` reads the head commit's
  `statusCheckRollup.contexts` (`CheckRun` and `StatusContext`) and keeps the
  checks that failed or errored on `PullRequest.FailingChecks`. `trail watch`
  copies them onto `store.Pull.Failing` so `overview` can list failing actions
  before the live GitHub read finishes.
- **Views.** `viewWorkbench` replaces `viewResume`, `viewOverview`, `viewPath`,
  `viewAI` and `viewMap`. `viewThreads`, `viewCommits` and `viewSend` remained
  until [ADR 0023](0023-one-navigation-grammar.md) made them panes of the
  workbench, opened from the rail's `review` group; the workbench is now the
  review's only view.
- **Seen hunks.** Previewing a file or step from the rail does not call
  `markSeen`. Hunks are marked seen only while the `diff` (or `this line`) box
  has the focus, preserving [ADR 0020](0020-the-ai-orients-it-never-reviews.md).
- **Proportions.** The rail uses `reviewSidebar(a.width)` from
  [ADR 0021](0021-one-layout-for-every-screen.md), resizable with `<`, `>` and
  `=`, and hidden on demand with `\`. Below `narrowBelow` (80 columns), one box
  shows at a time and `tab`, `⏎` or `-` moves between the rail and the right
  pane.

## Drawbacks
[drawbacks]: #drawbacks

- Alongside the rail at 120 columns, the diff has about 87 columns until `\`
  hides the rail, instead of the full 120 columns the old `viewPath` had below
  120 columns.
- The package-grouped path map (`gm`) is retired rather than kept as one more
  sub-screen; the unfolded path trees in the rail carry the call structure.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Route `⏎` from the inbox straight into the diff or thread ("zero-lobby").**
  Fastest when returning to one reply, but skips orientation when both commits
  and replies arrived while you were away. Starting on `overview` with
  `needs you` visible one `j` below gives orientation and one-key access.
- **Merge the resume card and overview into one full-width dashboard, keeping a
  separate path screen.** Cuts one screen, but still hides `needs you` and the
  other paths as soon as you open code.
- **Auto-hide the rail whenever the diff is focused.** Gives 100% width by
  default, but loses your place in the call tree on wide monitors; keeping the
  rail visible with `\` to toggle keeps context by default and full width in
  one key.

## Prior art
[prior-art]: #prior-art

- `lazygit` and `gh-dash` pair a narrow navigation rail with a live right-hand
  pane whose content and keys follow the selection.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

- Streaming failing check logs on demand from `overview`.
