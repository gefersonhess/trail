# Discussions are watched and reviewed like pull requests

- Feature Name: `discussions`
- Start Date: 2026-12-21
- RFC PR: [gefersonhess/trail#0000](https://github.com/gefersonhess/trail/pull/0000)
- Tracking Issue: none

## Summary
[summary]: #summary

trail watch can follow a repository's GitHub Discussions, turned on per
repository and off by default. A discussion is an inbox row like a pull
request, in the same sections and under the same rules, and it notifies the
same way. Opening one shows the review screen without code: the rail lists
the discussion's threads, and the body and the selected thread sit side by
side. Replies and comments are drafts that `S` posts. In every conversation,
pull requests' included, `j` `k` move between comments, `Y` copies a
comment's link and `V` selects lines to copy or quote.

## Motivation
[motivation]: #motivation

trail exists so a reviewer stops losing conversations: they comment, forget
to come back, and lose why they were there ([ADR 0016](0016-trail-watch.md)).
Repositories we watch also decide things in Discussions, such as release
plans, RFCs and deprecations, and those have the same problem. Today they
live only in the browser, with GitHub's notifications mixed in with
everything else.

Discussions differ from pull requests in ways that matter here: no code, no
review to submit, threads that can't be resolved, and replies nested one
level deep. Handled as a separate tool they would need their own inbox and
screens, and the reviewer would have two places to check. Handled as pull
requests, nearly everything is already there.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Turn discussions on for a repository in `config.toml`:

```toml
[[host.repo]]
name = "accounts/api"
watch = "all"
discussions = true
```

From the next poll, the repository's discussions appear in the inbox next to
its pull requests, in the same list, marked `¶` before the title:

```
▌ #418  2 replies   ¶ Release plan for 4.2        accounts/api        12m
▌ #412  1 reply     Add hash cache to VerifyHash  accounts/api  3p 12c ✓  2h
```

They follow the pull request rules. Someone answering you, or mentioning
you, puts a discussion in **waiting on you**. A discussion you started goes
in **yours**, the section that used to be called "your pull requests". The
rest go in **watching**. You get a desktop notification for each new
discussion, comment or reply from someone else. Size and checks stay empty:
a discussion has no code and no CI. `ignore_titles`, `ignore_labels` and
`ignore_authors` apply to discussions too, and `ignore_categories` leaves out
whole categories, such as Announcements.

`⏎` opens the review screen. The rail lists the discussion's threads, one
per top-level comment, grouped as new, read and answered. Moving the cursor
shows that thread on the right, next to the discussion's body, which stays
in view:

```
┏━ discussion ━━━━━━━━━━━━━━━━━━━━━┓ ╭─ Release plan for 4.2 ─────╮ ╭─ alice · Do we cut on Friday? ─╮
┃   overview                       ┃ │ We want 4.2 out before…    │ │ alice · Dec 18 10:02           │
┃ new (2)                          ┃ │                            │ │ Friday the 23rd is the last…   │
┃ ▸ alice · Do we cut on Friday? 2 ┃ │   • when do we cut…        │ │                                │
┃ ● carol · Token migration:     1 ┃ │                            │ │ carol · Dec 20 16:12 · new     │
┃ read (3)                         ┃ │                            │ │ If we cut on Thursday…         │
┃ ✓ bo · Who owns the changelog?   ┃ │                            │ │                                │
```

- `j` `k` in the rail pick a thread; `]n` goes to the next thread with
  comments you haven't read; `gg` goes back to the overview.
- `l` moves into the thread. There `j` `k` move between comments, `Y` copies
  the comment's GitHub link, `gY` copies it as a Markdown link, `⏎` opens it
  in the browser and `V` selects lines.
- `r` replies to the comment under the cursor and `c` starts a top-level
  comment. With lines selected, both start with the selection quoted, and
  `y` copies it as Markdown.
- Replies and comments are drafts until `S` posts them; `ctrl+p` in the
  comment box posts one at once.
- `\` hides the rail. The thread list then moves under the body, so `j` `k`
  still pick threads. In a window too narrow for three columns, the thread
  takes the body's place.

Opening a thread marks it read. A discussion leaves waiting on you once
you've read every comment newer than your own last one; `d` and `m` work as
they do for pull requests.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Config.** `config.Repo` gets `Discussions *bool` (off when missing) and
  `IgnoreCategories []string` in its `Ignore`, which the shared `[inbox]`
  ignore rules take too.
- **Polling** (`internal/watch`, `internal/forge`). Repositories with the
  flag on cost one more GraphQL query per poll:
  `discussions(first: 50, orderBy: {field: UPDATED_AT, direction: DESC})`
  with id, number, title, url, category, author, `closed`, `locked`,
  `updatedAt` and comment counts. Reading stops at the first discussion
  whose `updatedAt` the store already has. Only changed discussions get
  their comments read, to tell who wrote last and whether you were
  mentioned. `hasDiscussionsEnabled` false, or a token that can't read
  discussions, is the repository's poll error in `trail watch status`, shown
  once, not retried every poll.
- **Store.** A discussion is a `store.Pull` with `Kind` `discussion`; the
  `pulls` table gets a `kind` column (default `pull`). Discussions share
  their numbers with issues and pull requests, so `(host, repo, number)`
  still names one row. Its review state is kept under a new
  `DiscussionKey` (`discussion:host/repo#418`).
- **Inbox rules.** `watch = "involved"` counts discussions you started,
  commented in or were mentioned in. Closed discussions drop out of the
  inbox, as merged pull requests do. The new event word is `mentioned`,
  ranked after the existing ones.
- **What is read.** The review state keeps, per thread, the id of the last
  comment you've seen. "N new" counts comments after it; opening a thread
  moves it to the newest.
- **Opening a discussion** (`internal/tui`). The app doesn't call
  `review/open`: there is nothing for the server to analyse. The review
  screen gets a mode with no code, where `r.opened` is nil: no paths, files,
  commits, seen hunks or progress bar, and no AI section or `a` key, since
  the AI orients you in a change's code
  ([ADR 0020](0020-the-ai-orients-it-never-reviews.md)). `forge` reads the
  whole discussion, paging past 100 comments and past 100 replies on one
  comment, as a `Discussion` with `Threads []Thread`: each top-level comment
  and its replies is one thread with no path and line 0. `x` (resolve) does
  nothing; a Q&A answer shows `✓ answer`.
- **Comments.** `forge.Comment` gets `URL` (GraphQL `url`, for review
  comments and discussion comments alike), `Edited` (from `lastEditedAt`)
  and `Minimized`. Minimized comments fold to one line. A deleted comment
  that has replies stays as a placeholder so its replies keep their parent.
  Bodies render as Markdown; images on a GitHub Enterprise host are fetched
  with the token, or shown as a placeholder.
- **Writing.** Drafts are `store.Comment`s with `ReplyTo` set to
  `discussion:<threadID>[:<commentID>]`. `S` posts them in order with
  `addDiscussionComment`, `replyToId` set for replies. GitHub nests one
  level, so a reply to a reply goes under its top-level comment and starts
  with `@author`. Each draft is marked sent as soon as its post succeeds; a
  failed one stays a draft with the error shown. A locked discussion takes
  no drafts, and `r` and `c` say why.
- **Pull requests too.** The comment cursor, `Y` and `gY`, `V` selection and
  quoting work in pull request threads as well. The comment boxes under diff
  lines render Markdown like the threads pane (`pathbox.go`, which wraps
  plain text today).

## Drawbacks
[drawbacks]: #drawbacks

- The review screen gains a mode without code, and much of the workbench
  assumes `r.opened`. Each of those places needs a check, and a missed one
  is a crash or an empty box.
- One more GraphQL query per poll for each repository with the flag on.
- A busy discussion notifies on every comment. `ignore_categories` and mute
  are the only controls at first.
- Posting drafts one by one can leave some sent and some not, which a pull
  request review, submitted in one call, never does.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Discussions in their own inbox section and screens.** Considered first.
  It splits the reviewer's attention across two lists and duplicates the
  inbox rules, the notifications and the threads pane. Mixed in, a
  discussion that needs you sits next to a pull request that needs you,
  ranked by the same events.
- **A separate `discussions` table.** Considered and dropped once
  discussions became inbox rows: done, mute and seen already exist on
  `pulls`, and the shared number space keeps the key unique.
- **Switching between the body and a thread.** Mocked up three ways: threads
  in the rail with the thread replacing the body; one scrolling page like
  GitHub's, with `}` `{` between threads; and the body and thread side by
  side. The rail plus the side-by-side columns was chosen: the body stays in
  view while threads change under `j` `k`, and the rail works as it does for
  pull requests.
- **Posting at once instead of drafts.** The old plugin posted replies at
  once (#39). The app made thread replies drafts sent with the review, and
  discussions follow the app so there is one rule for everything you write;
  `ctrl+p` covers the urgent case.
- **`◆` as the mark.** Already used for the AI section and for findings.
  `¶` is in every monospace font, unlike `❝`.

## Prior art
[prior-art]: #prior-art

- GitHub's own discussion page: the body, then each top-level comment with
  its replies, nested one level, and "Quote reply" for the selection.
- trail's threads pane and needs-you rail rows, which this reuses for
  discussion threads.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- The exact token permissions for reading and commenting on discussions on
  github.concur.com, to be documented next to the other scopes.
- Whether edits to a comment should notify. Not at first.

## Future possibilities
[future-possibilities]: #future-possibilities

- Marking a comment as the answer in Q&A categories.
- Starting a new discussion, editing or deleting your own comments,
  reactions and upvotes.
- Issues as a third kind of inbox row, on the same model.
