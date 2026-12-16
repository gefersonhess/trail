# Using trail

trail is one terminal app with three screens: the **inbox** of pull requests
you follow, the **review** of one change, and **settings**. `trail watch`
runs in the background, polls your GitHub hosts and fills the inbox. `?`
shows the keys of the screen you're on.

## Moving around

Each screen is made of boxes, and one has the focus: its border is heavy and
its keys are written in its bottom edge. The status line names it and
repeats its keys. The same key can mean different things in different boxes.

| Keys | What they do |
| --- | --- |
| `tab` `shift+tab` | Next and previous box |
| `ctrl+h` `ctrl+j` `ctrl+k` `ctrl+l` | The box to the left, below, above, to the right |
| `gt` `gT` | Next and previous screen |
| `1` `2` `3` | Inbox, review, settings (outside a review) |

Colors keep one meaning: blue is the change itself, yellow is what waits on
you, violet is only ever the AI, and cyan is why and where.

## Install

```sh
go install github.com/gefersonhess/trail/cmd/trail@latest
```

A review needs `git`, a language server for the change's language (`gopls`
for Go, `rust-analyzer` for Rust) and difftastic's `difft` on `PATH`. Without
`difft`, diffs fall back to plain line diffs. Without the language server
there are no paths: the review says why and still lists the files
([ADR 0014](adr/0014-always-a-language-server.md)).

## Start

| Command | What it opens |
| --- | --- |
| `trail` | The inbox |
| `trail main..feature` | A review of `feature` against `main`, in the repository you're in |
| `trail '#123'` | Pull request 123 of this repository's `origin`, fetched first |
| `trail https://github.example.com/owner/repo/pull/123` | That pull request, from a clone of its repository |
| `trail watch run` | Polls every host until stopped |
| `trail watch poll` | Polls once, then prints the status |
| `trail watch status` | When each host was last polled, and the inbox's counts |
| `trail watch install` | Installs `trail watch run` as a user service (systemd or launchd) |

A pull request's review is always its base commit against its head commit,
as GitHub has them, so it shows what GitHub's own diff shows. From the inbox
those are the commits trail watch last read; a commit the clone doesn't have
yet is fetched first.

Files trail keeps:

- `$XDG_CONFIG_HOME/trail/config.toml`: hosts, repositories and settings. The
  settings screen writes it, and `trail watch` rereads it on every poll.
- `$XDG_STATE_HOME/trail/trail.db`: review state (seen hunks, comments, notes,
  AI answers) and the inbox. It is shared by the app and `trail watch`.
- `$XDG_STATE_HOME/trail/trail.log`: the app's log.
- `$XDG_DATA_HOME/trail/repos/<host>/<owner>/<repo>.git`: `trail watch`'s bare
  clones, which the inbox opens reviews in.

## Signing in

For each host, trail asks for a token in one of three ways:

- `gh`, the default: `gh auth token --hostname <host>`. Run
  `gh auth login --hostname <host>` once. `gh` prefers `GH_TOKEN` (for
  github.com) or `GH_ENTERPRISE_TOKEN` (for other hosts) when they're set.
- `keychain`: the system keychain, service `trail`, account the host name.
  On Linux, store it with
  `secret-tool store --label=trail service trail host <host>`. On macOS, use
  `security add-generic-password -s trail -a <host> -w`.
- `env`: the environment variable `token_env` names, such as
  `token_env = "ACME_GITHUB_PAT"`. trail reads it once when it starts and
  removes it from its own environment, so git, the language servers, the AI
  agent and your editor don't inherit it. `trail watch install`'s service
  starts trail through your login shell (`$SHELL -l -i`), so a variable your
  shell's startup files export reaches it, even one set from
  `$(gh auth token)`. Run `trail watch install` again after changing shells.

The token reads pull requests, their threads and code, and posts your reviews
and replies. A fine-grained token needs Pull requests read and write,
Contents read-only, Commit statuses read-only (for the checks line) and
Metadata read-only, for the repositories you review.
It reaches git only through a credential helper scoped to its host, never on
a command line ([ADR 0016](adr/0016-trail-watch.md)).

## config.toml

```toml
theme = "solarized-dark"   # solarized-light, night, terminal

[ai]
agent = "claude"           # or "pi"; leave out for no AI
model = ""                 # optional model override (e.g. "gateway/heavy-1" or "sonnet")
thinking = ""              # optional pi reasoning level: off, minimal, low, medium, high, xhigh, max
instructions = """
You help a person review a change. Look hard at error handling.
"""                        # leave out for trail's own; the answer's format is always added

[graph]
limit = 30                 # functions the resume card's graph draws

[review]
layout = "unified"         # or "side-by-side"
fold_unchanged = true
seen_on_scroll = true
line_tint = false          # true puts changed lines on a red or green background
sidebar_width = 40         # the review sidebar; < > change it, = fits it to the window
jump_hints = true          # name the functions ]] and ]s enter
comment_kind = "blocking"  # what cc writes: blocking, question, nit, note
ignore = ["vendor/**", "*.pb.go"]

[inbox]
ignore_titles = ["dep(*", "chore(deps):*", '*\[WIP\]*']
ignore_labels = ["dependencies", "wip"]
ignore_authors = ["dependabot[bot]"]

[[host]]
name = "github.acme.internal"
sign_in = "gh"             # or "keychain", or "env" with token_env = "ACME_GITHUB_PAT"
poll = "2m"
ai = false                 # true lets this host's code go to the AI agent

[[host.repo]]
name = "accounts/api"
watch = "all"              # or "involved": only pull requests you're part of
drafts = false             # leave draft pull requests out; default true
notify = ["requests", "replies", "pushes"]
ignore_titles = ["release(*"]     # added to [inbox]'s rules
ignore_labels = ["no-review"]
ignore_authors = ["release-bot"]
```

With `drafts = false`, `trail watch` leaves the repository's draft pull
requests out of every section, sends no notifications for them and doesn't
count them among its open pull requests. A draft marked ready for review
shows up on the next poll, and a pull request turned back into a draft
leaves on the next poll.

`ignore_titles`, `ignore_labels` and `ignore_authors` leave pull requests
out the same way: no section, no notifications, not counted. Each
repository uses `[inbox]`'s rules together with its own. Titles match glob
patterns, and `*` also spans `/`. To match a literal `[`, escape it as `\[`;
`[abc]` is a character class. Labels and authors must match the name
exactly. All three are case-insensitive. A pull request that comes to
match, through a new label or title, leaves on the next poll and comes back
once it no longer matches. A pattern that isn't a valid glob makes the
config fail to load.

Unknown keys are errors, so a typo is reported rather than ignored.

## Inbox

The inbox has three boxes. **inbox** lists the sections: requested (your
review is asked for), waiting (your threads have replies), yours, watching
and done. **repositories** lists your repositories by host, then by owner,
each line with its open pull requests, and a host's last poll error under its
name. Hosts go by name; inside each, the owners and their repositories with
the most open pull requests come first. A line with none is hidden, unless it
is the selection or a host whose last poll failed; `a` shows them all, and
`a` again hides them. Selecting a host, an owner or a repository narrows the list to it, and
`za` folds an owner's repositories away. **pull requests** lists the section's pull requests as compact single-line rows,
sorted by what happened and then newest first. A header names the columns: the
number, the event (what happened, such as `2 replies` or `new`), the title, the
repository (and host, when there are several), the size once `s` has measured
it (`3p 5c 1u`: paths, changed functions, untested), the checks (`✓` `✗` `●`)
and the age of the last update. Moving in the sections or the
repositories changes what the list shows.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move in the focused box |
| `h` `l` `[` `]` | Previous and next section, from any box |
| `J` `K` | Previous and next repository, owner or host, from any box |
| `za` | In the repositories, fold or unfold an owner |
| `a` | In the repositories, show or hide the ones with no open pull requests |
| `⏎` | Review the pull request in trail watch's clone |
| `d` | Done: out of the inbox until it changes |
| `m` | Mute: no notifications |
| `/` | Filter by title, repository or author |
| `o` | Open it on GitHub |
| `s` | Measure it: the line then shows its paths, changed functions and changes no test reaches |

Measuring runs the same analysis as opening the review, language server
included, so it happens only when you press `s`. The counts stay on the line;
once the pull request is pushed again they're marked as older.

## Review

A review opens on its **resume card** when there's something to come back
to: always for a pull request, and for a local review once it has a note or
comments. Otherwise it opens on the overview.

### Resume card

The card shows:

- **What this changes**, in three views:
  - the graph: each path under a header named by its first changed
    function, as a tree of callers above what they call. `●` a change you've seen, `○` one
    you haven't, `◇` an unchanged function on the way; names are green when
    added and red when removed or breaking, and a new call's branch is
    green. `┄` marks a function an earlier tree already showed. Changed
    types, constants and variables aren't rows: they're named once under
    the header (`changed types: …`), and a function that only mentions one
    isn't on the path;
  - the public API;
  - the dependencies.
- **Why you're here**: the inbox's reason and your note.
- **Where you stopped**: verdict, hunks seen, and the head you last sent a
  review at.
- **Since your review**: the commits pushed after it.
- **The ai summary**: the overview and finding counts.

| Keys | What they do |
| --- | --- |
| `r` | Review what changed since your last review |
| `R` | Review from the start |
| `h` `l` | Graph, public API, dependencies |
| `za` | In the graph, fold or unfold the path |
| `N` | Write the note: why you're here |
| `A` | Open the AI review triage workbench |
| `a` | Run an AI review (overview and findings) in the background |
| `i` | Open the floating Ask AI palette |
| `o` `Y` | Open the pull request on GitHub, copy its link |
| `q` | To the overview |

The AI never reviews for you ([ADR 0020](adr/0020-the-ai-orients-it-never-reviews.md)).
Its findings become comments only through `y`, and you edit them first.
Nothing it does marks code as seen. For a pull request, its host needs
`ai = true`.

"Since your review" counts from the head you last **sent** a review at, so it
appears once you've sent one on a pull request. A local review is never sent,
so it has none.

### Overview

| Keys | What they do |
| --- | --- |
| `⏎` `1`-`9` | Open a path, or a step of its tree |
| `za` | Unfold a path or a group |
| `r` | Resume where you stopped |
| `mr` | Mark the path reviewed |
| `ctrl+p` | Find a changed function |
| `gs` | Only what changed since your last review, or everything |
| `gc` `gm` | The resume card, the map of the paths |
| `A` `a` `i` | Open AI triage, run an AI review in the background, ask the AI a question |
| `T` `C` `S` | Review threads, commits, send the review |

### Inside a path

Each step is a function on the path, shown in the **diff** box,
which takes the width the sidebar leaves. The sidebar, shown from 120
columns, holds the **graph** of the open path, `▶` on the current step,
and **tests**: the tests calling this step, and the changes no test
reaches. In the graph, `j` `k` move between functions and `⏎` shows one.

The diff is difftastic's, drawn the way `difft` draws it, and its box names
the engine (`· difftastic`, or `· line diff` when the server fell back).
Opening a path asks for all its files at once, so later steps are ready. A
step shows its whole file, scrolled to its function: the function in full,
the rest faded; `o` folds
the faded code away. Only the tokens difftastic marks are in colour, bold
green or red, and only lines with some get `+` or `-`; a change that is
only formatting shows as unchanged. The unified view numbers the old and
the new line. Side by side (`t`, or `layout = "side-by-side"`) pairs the
lines as difftastic matched them, with `╱` where a side has no line.

Your comments, the pull request's threads and the AI's findings sit in
boxes under the line they're on: yellow `●` for yours, violet `◆` for the
AI's. When the cursor's line has one, `tab` focuses **this line**, where
`e` `d` edit and delete your comment, `r` `x` reply to and resolve a
thread, and `y` `n` make a finding your draft comment or dismiss it.

| Keys | What they do |
| --- | --- |
| `]s` `[s` | Next and previous step |
| `]c` `[c` | Next and previous change, across steps |
| `]h` `]t` | Next hunk, next thread or comment |
| `]]` `2]]` `[[` | Enter the function the line's first call into the path goes into, `2]]` its second; on a line without one, go down to the next call; `[[` back |
| `K` `gd` | The step's whole function, peek a definition |
| `t` `o` | Unified or side by side; fold away the code outside the step, or a whole file's unchanged runs |
| `]] H  2]] G` | The functions the keys enter: each call into the path underlined in the step's function; at the end of the cursor's line, what `]]` and `2]]` enter; `]s G` on the line calling the next step, or `]s → G` in the title when no line does |
| `<` `>` `=` | Narrow or widen the sidebar two columns at a time, or fit it to the window again; `config.toml` keeps the width |
| `V` | Select lines |
| `cc` `cb` `cq` `cn` | Comment: your default kind, blocking, question, nit |
| `ce` `cd` | Edit or delete your comment |
| `⏎`, `r` `x` | Open the thread on the line, reply, resolve; with several threads on the line, pick one |
| `mh` | Mark the hunk seen |
| `e` | Open the file in `$EDITOR` at this line |
| `i` | Open the floating Ask AI palette, anchored to the current line or visual selection |
| `A` `a` | Open the AI triage workbench, run an AI review in the background |
| `-` | Back to the overview |

Comments are drafts kept in the store until you send them.

### AI review triage and Ask AI

`A` (from the resume card, overview, or inside a path) opens the **AI review
triage** workbench: the overview at the top, open findings on the left, and a
live diff preview centered on the selected finding's line on the right.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move between findings; the diff preview follows |
| `ctrl+d` `ctrl+u` | Scroll the diff preview |
| `y` `n` | Make the finding your draft comment, or dismiss it |
| `u` | Undo the last keep or dismiss |
| `⏎` | Open the finding in the full path diff |
| `f` | Filter: open, all, blocking, question, nit |
| `i` | Open Ask AI anchored to the selected finding |
| `a` | Run or re-run the AI review |
| `-` `esc` | Back to where you came from |

`i` from any review screen opens the floating **Ask AI** palette without
leaving your screen. Inside a path it attaches the cursor's line (or `V`
selection); in AI triage it attaches the selected finding. `tab` toggles
between that focused context and the whole change, `ctrl+u`/`ctrl+d` scrolls
past answers, and `esc` closes the palette while an answer finishes in the
background.

### Review threads

`T` lists the pull request's threads, open ones first, then resolved, each
with its first author and how many comments it has; an outdated thread says
`outdated`, and `✎` marks one with your reply not sent
yet. Beside the list, the thread under the cursor: its line of code, every
comment with its kind (`question`, `nit`, `blocking`) and your unsent
replies. On a narrow window the two stack.

In the reply box, `ctrl+s` keeps the reply for the review and `ctrl+y` posts
it now. `tab` switches to reply and resolve (reopen, on a resolved thread),
which `ctrl+y` does in one go; with no text it only resolves.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move |
| `ctrl+d` `ctrl+u` | Scroll the conversation |
| `⏎` | Open the thread at its line; an outdated one opens its file |
| `r` | Reply |
| `x` `u` | Resolve or reopen at once, undo that |
| `f` | All, open or resolved threads |
| `o` | The pull request on GitHub |
| `-` | Back to the overview |

### Send

`S` lists your draft comments. `v` picks the verdict, `b` writes the overall
comment, space includes or leaves out a comment, `y` copies everything as
markdown, and `S` sends it to GitHub as one review.

## Settings

The **settings** box on the left lists the categories: each host, then
appearance, review and ai. The box on the right shows the selected
category's settings, with every value in one column. A host shows its sign
in, how often it's checked and whether its code may go to the AI agent, then
its repositories in a table, with what each watches, whether it lists draft
pull requests and what notifies you.
The host's box says when `trail watch` last polled it and how many API calls
are left this hour.

The line under the boxes shows the selected setting's choices, with the
current one in brackets, and what it does:
`sign in: gh · keychain · [env]  read from $ACME_GITHUB_PAT once, when trail starts`.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move in the focused box |
| `⏎` `l` | In the categories, open one |
| `h` | Back to the categories |
| `⏎` `space` | Change the value: cycle or toggle it |
| `a` | Add a repository to the host, or a host |
| `d` | Remove the repository, or the host |
| `w` `D` `N` | On a repository: what to watch, whether drafts are listed, what notifies you |

In ai, **instructions** are how the review prompt opens: what you ask of
the agent. `⏎` edits them in a text box under the boxes, starting from
trail's own; `ctrl+s` saves and `esc` cancels. Saving trail's own text, or
nothing, keeps the default, and `d` goes back to it. trail always adds the
answer's format, the review's material and the diff after them, so the
findings still parse. Questions asked with `i` keep their own prompt.

Below 80 columns one box shows at a time: `⏎` opens a category and `esc` or
`h` comes back.

## Layout

Every screen sizes its boxes the same way. A sidebar is about a quarter of
the window, between 24 and 40 columns. Below 80 columns a screen shows one
box at a time and `tab` moves between them; from 120 columns every box shows,
the path view's graph and tests included. Paragraphs wrap at 100 columns
however wide the window is ([ADR 0021](adr/0021-one-layout-for-every-screen.md)).
