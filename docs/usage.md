# Using trail

trail is one terminal app with three screens: the **inbox** of pull requests
you follow, the **review** of one change, and **settings**. `trail watch`
runs in the background, polls your GitHub hosts and fills the inbox. `?`
shows the keys of the screen you're on.

## Moving around

> **Changed keys.** `h` `l` in the inbox now move the focus between the
> sections and the pull requests, instead of switching sections: use `1`–`5`
> or `[` `]`. `q` goes back a level before it quits, and `alt+1` `alt+2`
> `alt+3` pick a screen ([ADR 0023](adr/0023-one-navigation-grammar.md)).

The header names the three screens and, after `│`, where you are on the
current one: `#412 Fix routing › paths › Open → walk`. Each screen is made
of boxes, and one has the focus: its border is heavy and its keys are written
in its bottom edge. The status line names it and repeats its keys. The same
key can mean different things in different boxes
([ADR 0023](adr/0023-one-navigation-grammar.md)).

| Keys | What they do |
| --- | --- |
| `esc` `-` `q` | Back one level: the last part of the header goes. At the top of a screen, back to the screen you came from; `q` with nowhere left quits |
| `ctrl+c` | Quit from anywhere; twice when an editor is hidden |
| `tab` `shift+tab` | Next and previous box |
| `ctrl+h` `ctrl+j` `ctrl+k` `ctrl+l` | The box to the left, below, above, to the right |
| `alt+1` `alt+2` `alt+3` | Inbox, review, settings |
| `gt` `gT` | Next and previous screen |
| `gm` | The errors and warnings so far, to read and copy |
| `?` | The keys of the screen you're on, over it: the focused box's first, then the screen's other boxes, then these. `j` `k` scroll, `/` filters |

While a text box has the keys, it answers Vim's (see [Typing](#typing)).
`esc` and `q` close the read-only popups, such as a function's text from
`K`. Every popup is a box with its keys in its bottom edge. `alt+N` needs a terminal that sends Option as Meta (on macOS:
iTerm2's "Esc+", Terminal's "Use Option as Meta key", or Ghostty's
`macos-option-as-alt`); `gt` `gT` work everywhere.

### Errors and warnings

What the app has to tell you shows in the top right corner, over whatever
screen you're on, and never takes your keys:

- A red `✗` is an error: what couldn't be done, and why. It stays until you
  hide it with `esc`, or `esc` goes to the text if you're typing.
- A yellow `⚠` is a warning: a key had nothing to do there, such as
  `no call on this line`. The next key clears it.
- A green `✓` says what was done, such as `posted`. The next key clears it.

`gm`, or a click on an error, opens the messages box: the errors and warnings
since the app started, the newest first. `j` `k` or a click pick one, which
shows all of its text, `ctrl+d` `ctrl+u` scroll a long one, `y` copies it and
`esc` closes the box. The same message is listed once, with its last time.

A pane that has nothing to show because of an error keeps the reason too, after
a red `✗`, and so does an image that can't be drawn. A host whose polls keep
failing says so once, and stays marked in the inbox until a poll works. The
same goes for a review that can't be saved. Errors also go to `trail.log`.

When a review's saved drafts and progress can't be read, it opens without them
and nothing you do in it is saved, so what is stored stays as it was. Sending
to GitHub still works. Open the review again to retry.

### Mouse

The mouse works everywhere, next to the keys. It acts on the box under the
pointer.

| Mouse | What it does |
| --- | --- |
| Click | Focus the box and select the row; on a diff line, put the cursor there; on a comment under a line, focus it. In the header, open that screen |
| Double click | Open the row, as `⏎` does; in settings, change the value |
| Click a `▸` or a `☑` | Fold or unfold the path, the file group or the owner; include or leave out the comment |
| Drag | Select lines in the diff, a conversation or a discussion's body, as `V` does |
| Wheel | Scroll the text, three lines at a time, or move through the list |

A click never closes a popup or a text box, so it can't lose what you typed.

While trail runs, the terminal leaves the mouse to it. To select text with
the terminal instead, hold `shift` as you drag (`option` in iTerm2 and
Terminal).

### Typing

Every text box has Vim's modes: comments, replies and notes, the AI's
instructions, questions to the AI, searches, filters and the values in
settings. The status line names the mode.

A box opens in insert mode, so you can type at once; one opened on text of
several lines that you wrote before opens in normal mode, at its end.

| Keys | What they do |
| --- | --- |
| `esc` | From insert or visual to normal mode. In normal mode, close the box, unless it has several lines and unsaved changes |
| `q` | In normal mode, close the box; with unsaved changes, a second `q` drops them |
| `i` `a` `I` `A` `o` `O` | Type: before or after the cursor, at the line's start or end, on a new line below or above |
| `h` `j` `k` `l` `w` `b` `e` `0` `^` `$` `gg` `G` | Move, with a count: `3w` |
| `d` `c` `y` | Delete, change or copy with a move, such as `dw` or `c$`; `dd` `cc` `yy` take the line, `3dd` three |
| `x` `D` `C` | Delete the character; delete, or change, to the line's end |
| `p` `P` | Paste what was last deleted or copied, after or before |
| `v` `V` | Select characters or lines, then `y` `d` or `c` |
| `u` `ctrl+r` | Undo, redo |
| `ctrl+t` | While typing, indent the line: a tab where the text has tabs, four spaces otherwise |

In a box of one line, `⏎` accepts from either mode, and in normal mode `j`
`k` move through what it lists. A new line starts with the indent of the one
it comes from. What `y` copies stays in the box. Text pasted
from the terminal always goes in as text.

Colors keep one meaning: blue is the change itself, yellow is what waits on
you, violet is only ever the AI, and cyan is why and where.

## Install

With [Homebrew](https://brew.sh), on macOS or Linux:

```sh
brew install gefersonhess/tap/trail
```

That installs `trail`, `trail-server` and everything a review needs: `git`,
difftastic, `gopls` and `rust-analyzer`. `brew services start trail` runs
`trail watch` in the background; `trail watch install` does the same without
Homebrew. Reviewing Rust also needs the standard library's source:
`rustup component add rust-src`. If brew reports no formula, nothing has been
released yet: build from source, below.

Without Homebrew, download the archive for your platform from the
[releases](https://github.com/gefersonhess/trail/releases), check it against
`checksums.txt`, and put `trail` and `trail-server` on `PATH`:

```sh
tar -xzf trail_*_linux_amd64.tar.gz
sudo install trail_*_linux_amd64/trail* /usr/local/bin/
```

Or build from source, which needs Go and a C compiler:

```sh
go install github.com/gefersonhess/trail/cmd/trail@latest
```

Outside Homebrew, put the tools a review needs on `PATH` yourself: `git`, a
language server for the change's language (`gopls` for Go, `rust-analyzer` for
Rust, `jdtls` for Java) and difftastic's `difft`. Without
`difft`, diffs fall back to plain line diffs. Without a language's server,
that language has no paths: the review says why above the paths it did find,
and still lists the files
([ADR 0014](adr/0014-always-a-language-server.md)). Its size can't be measured
from the inbox either. `trail --version` prints the version you have.

Java paths need a Maven or Gradle project, and `jdtls`, which trail's formula
doesn't install: `brew install jdtls`, or any copy with Java 25 to run it.
Projects that use Lombok need nothing more. Reading either can run the project's own code, so trail does that only for the
repositories in `config.toml` that don't
[turn it off](#run-a-repositorys-build). In any other, Java files are listed
under *not in this build*. When some callers may be missing,
such as after a dependency couldn't be downloaded, the review says why in the
corner ([ADR 0031](adr/0031-java-through-jdtls.md)).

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
- `trail` in the user's cache directory (`$XDG_CACHE_HOME`, or
  `~/Library/Caches` on macOS): the compiled diagram renderer, about 10 MB.
  Deleting it only makes the next first diagram take a few seconds.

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
theme = "solarized-dark"   # any built-in theme or one of your own: see Themes

[ai]
agent = "claude"           # or "pi"; leave out for no AI
model = ""                 # optional model override (e.g. "gateway/heavy-1" or "sonnet")
thinking = ""              # optional pi reasoning level: off, minimal, low, medium, high, xhigh, max
instructions = """
You help a person review a change. Look hard at error handling.
"""                        # leave out for trail's own; the answer's format is always added

[graph]
limit = 30                 # functions the path graph draws

[editor]
size = 90                  # percent of the screen e's window takes, from 30 to 100

[review]
layout = "unified"         # or "side-by-side"
fold_unchanged = true
seen_on_scroll = true
line_tint = false          # true puts changed lines on a red or green background
render_markdown = true     # open Markdown files rendered; p switches to the source
images = true              # draw diagrams and a Markdown file's images where the terminal can
sidebar_width = 40         # the review sidebar; < > change it, = fits it to the window
path_at = "left"           # where the rail is: left, top or bottom; |h |k |j move it
path_at_side_by_side = "top"  # the same, for side by side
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
notify = ["requests", "replies", "pushes"]   # ["none"] for no alerts
ignore_titles = ["release(*"]     # added to [inbox]'s rules
ignore_labels = ["no-review"]
ignore_authors = ["release-bot"]
discussions = true         # follow the repository's GitHub Discussions too; default false
ignore_categories = ["Announcements"]   # discussion categories to leave out
run_build = false          # reviews don't run the repository's build; default true, read below
```

With `discussions = true`, `trail watch` follows the repository's GitHub
Discussions as well as its pull requests (ADR 0026). They are rows of the
same inbox, marked `¶` before the title, in the same sections: one where
someone answered you or mentioned you is in **waiting**, one you started in
**yours**, and the rest in **watching**, with how many comments are new. Every
new discussion, and every new comment or reply from someone else, sends a
notification, whatever `notify` lists; the first poll after turning them on
only learns what is there. Closed discussions leave the inbox. Each poll
reads the 50 most recently updated, and reads a discussion's comments only
when it changed. If the repository has discussions turned off on GitHub, the
inbox shows only its pull requests. `ignore_categories` leaves whole
categories out, case-insensitively, on top of `[inbox]`'s; the title, label
and author rules apply to discussions too.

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

### Run a repository's build

Reviews of a repository listed in `config.toml` may run its build. Java changes
need this to get paths: jdtls runs a Gradle project's `build.gradle`
([ADR 0034](adr/0034-run-a-repositorys-build.md)), and loads what a Maven
project's `pom.xml` names ([ADR 0038](adr/0038-maven-needs-run-build.md)). Rust
changes get paths either way, but callers inside macros and generated code are
only found by running the crate's macros and build scripts
([ADR 0035](adr/0035-rust-builds-need-run-build.md)).

**Opening or measuring a pull request of a Java or Rust project runs code its
author wrote, before you have read it.** It runs as you: it can read your files, use
your network and change what you can change. Set `run_build = false` on every
repository where you don't trust everyone who can open a pull request, which
means every public one.

A repository that isn't in `config.toml` never runs its build, such as one you
open by its pull request's URL. List it to change that.

`trail watch` doesn't run builds. A local range such as `main..feature` uses
the setting of the repository its `origin` names.

The build uses the Gradle its wrapper names, downloaded the first time. If
that fails, or the build script does, the review says so in the corner, and
opening it again tries again.

## Themes

trail comes with these themes:

- `solarized-dark` (the default) and `solarized-light`
- `night`
- `tokyonight-moon`, `catppuccin-mocha` and `gruvbox-dark`, with some colors
  lightened so text is readable on every background
- `terminal`, which uses your terminal's own 16 colors

`⏎` on **theme**, in settings under appearance, goes to the next one and saves
it as `theme` in `config.toml`. `TRAIL_THEME` picks one for a single run:

```sh
TRAIL_THEME=night trail
```

For a theme of your own, write `themes/<name>.toml` next to `config.toml`. It
starts from a built-in theme and lists only the colors it changes:

```toml
# ~/.config/trail/themes/pink.toml
extends = "night"          # solarized-dark when left out

[colors]
accent = "#FF79C6"
accent-soft = "#3A1D30"
```

Then pick `pink` like any other theme. A color is `"#RRGGBB"`, a terminal color
from `"0"` to `"255"`, or `""` for the terminal's own.

| Colors | What they draw |
| --- | --- |
| `bg` `text` | The screen and its text |
| `panel` | The header, the status line, the cursor's row and code in Markdown |
| `muted` `faint` | Secondary text |
| `border` | The edges of boxes and rules |
| `accent` `on-accent` `accent-soft` | The focus and keys, text on top of the accent, and the background of a selected row |
| `info` | The change's structure: its paths, the graph, the diff's box; also links |
| `ok` `warn` `danger` | Good, needs attention, wrong |
| `warn-soft` `danger-soft` | The background of warnings and of errors |
| `ai-accent` `ai-text` `ai-muted` `ai-bg` | What the AI agent wrote |
| `add-text` `del-text` | Added and removed code |
| `add-soft` `del-soft` | The background of added and removed lines, with `line_tint` |
| `dim-text` `dim-add` `dim-del` | The same code outside the function you're reading |

[`themes.json`](../internal/tui/themes.json) has the built-in themes' values.

A file with the name of a built-in theme replaces it. trail reads the files when
it starts and each time you change the theme. A mistake in the theme you start
with stops trail with the file and the reason; in settings, a theme that doesn't
load is skipped and the reason shows in the corner.

## Inbox

The inbox has three boxes. **inbox** lists the sections, numbered 1 to 5:
waiting (your threads have replies), requested (your review is asked for),
yours, watching and done. **repositories** lists your repositories by host, then by owner,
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
repositories changes what the list shows. While the pull requests have the
focus, the sections' bottom edge names `[ ]` and the repositories' names
`J K`: the keys that move them from there.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move in the focused box; in the sections, the next or previous section |
| `1`–`5` | Pick a section, from any box; the focus stays where it is |
| `[` `]` | Previous and next section, from any box, wrapping around |
| `⏎` `l` | In the sections or the repositories, focus the pull requests |
| `h` | In the pull requests, focus the sections |
| `J` `K` | Previous and next repository, owner or host, from any box |
| `za` | In the repositories, fold or unfold an owner |
| `a` | In the repositories, show or hide the ones with no open pull requests |
| `⏎` | In the pull requests, review the one under the cursor in trail watch's clone; a discussion opens to read |
| `d` | Done: out of the inbox until it changes |
| `m` | Mute: no notifications |
| `/` | Filter by title, repository or author |
| `esc` `-` `q` | Clear the filter, then the repository, then focus the pull requests; then back to the screen you came from, and `q` quits |
| `o` | Open it on GitHub |
| `s` | Measure it: the line then shows its paths, changed functions and changes no test reaches |

Measuring runs the same analysis as opening the review, language server
included, so it happens only when you press `s`. The counts stay on the line;
once the pull request is pushed again they're marked as older.

A repository with `discussions = true` adds its discussions to the same list,
marked `¶` before the title, with no size or checks. `⏎` opens one on the
review screen without code, described below, and marks its newest comment
seen.

## Discussions

A discussion opens on the review screen without code (ADR 0026): no paths,
files, commits or AI. The rail lists its threads, one per top-level comment
with its replies, grouped as **new** (comments you hadn't read when you
opened it) and **read**, with `✓` on a Q&A answer and how many comments are
still new; **send** below them counts your drafts. Beside the rail, the
discussion's body stays in view and the thread under the cursor shows next
to it; on a window narrower than 130 columns, the thread takes the body's
place while the cursor is on a thread. Showing a thread marks it read, and
trail keeps what you read for the next time. `\` hides the rail and lists
the threads under the body.

`l` on the overview moves into the body, with a `▸` on the line under the
cursor; `j` `k` move it and `ctrl+d` `ctrl+u` ten lines at a time. `V`
selects lines there: `y` copies them, and `c` starts a new top-level comment
that quotes them, to open a thread on part of the body. Without a selection,
`y` copies the whole body. `esc` drops the selection, then goes back to the
rail; `tab` goes from the rail to the body to the thread.
`l` on a thread moves into it, with the threads pane's conversation keys: `j`
`k` move a line, `Y` `gY` copy the comment's link, `V` selects, `y` copies.
`r` replies to the comment under the cursor; GitHub nests replies one level,
so a reply to a reply goes under the thread's first comment and starts with
`@` and the name it answers. `c` starts a new top-level comment. Both quote
the selection when there is one. Replies and comments are drafts until `S`
posts them, in the order you wrote them; each is marked sent once GitHub
takes it, so a failure leaves only the rest. `ctrl+y` in the comment box
posts one at once. A locked discussion takes no comments and says so.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move in the rail; in a thread, a line |
| `]n` | The next thread with comments you haven't read |
| `l` `⏎` | Into the thread, or on the overview into the body; on send, post the drafts |
| `tab` `shift+tab` | The next box: rail, body, thread |
| `h` `esc` | From the body or the thread back to the rail |
| `r` `c` | Reply; a new top-level comment, quoting the selection |
| `V` `y` | In the body or a thread: select lines; copy them |
| `S` | Post the drafts |
| `Y` `gY` | The discussion's link, or in a thread the comment's; as Markdown |
| `ctrl+d` `ctrl+u` | Scroll the body; in a thread, ten lines |
| `o` `R` | Open the discussion on GitHub; read it again |
| `\` | Hide or show the rail |
| `\|` | Hide or show the thread beside the body; `l` on a thread brings it back |
| `<` `>` `=` | Narrow or widen the body beside the thread five percent at a time, or put it back at two fifths |

## Review

Every review opens as one two-pane workbench ([ADR 0022](adr/0022-review-workbench.md)):
the **review** rail on the left and a live preview or **diff** box on the
right. The cursor always starts on **overview** at the top of the rail.

The review always says which commits it covers: the overview's first row
reads `scope  all 12 commits`, or `scope  Δ 3 commits since <sha>` once `gs`
narrows it to what changed since your last review, and says what `gs`
switches to. The rail's top edge carries the same (`all 12` or `Δ 3`) beside
the seen count.

### The review rail

The rail has up to four sections, and moving `j` `k` updates the box on the
right immediately:

- **overview** (`✗ N` when CI checks are failing): the scope and progress,
  then one section each, under a ruled header, for whatever there is: failing
  checks (`o` opens the check or pull request), why you're here and your note
  (`N`), your notes on lines, public API changes, dependency changes, the AI's overview with its
  first open findings, the pull request's description, and commits pushed
  since your last sent review. `}` and `{` jump to the next and previous
  section.
- **needs you** (shown only when something waits on you):
  - unresolved threads where someone else spoke last, or where you have an
    unsent reply (`● author · file:line`): the right box shows the diff hunk
    above the conversation, `r` replies, `x` resolves, and `⏎` opens the line
    in the diff;
  - commits since your last review (`Δ N commits since <sha>`): lists those
    commits and touched functions, `⏎` narrows the paths to them, and `C`
    opens the commits pane with them marked;
  - open blocking AI findings (`!`): shows the finding above its diff
    context, `y` turns it into your draft comment, `n` dismisses it, and `u`
    undoes. Questions and nits wait only in the ai pane.
- **review**: `ai` (open findings by severity), `threads` (how many are
  open), `commits` (how many the branch has) and `send` (how many drafts
  wait). The right box shows each one, and `⏎` or `l` gives it the focus;
  `A`, `T`, `C` and `S` do both from anywhere in the review. `esc`, `-` or `q` there gives the focus back to the rail, its cursor
  where it was.
- **paths**: each path named by its first changed function (`1`–`9` jump to one
  from anywhere in the rail, `gs` toggles between everything and only what
  changed since your last review). `za` unfolds a path's call tree: `●` a
  change you've seen, `○` one you haven't, `◇` an unchanged caller on the way,
  and `▶` the step open in the diff. A violet `◆` after a name means an open AI
  finding on that function. Unchanged callers that all reach the same
  function fold into one group (`4 callers → newKeyBackupObject`): each caller
  chain starts with a `◇` row and lists the functions it goes through on the
  lines under it, one per line; the cursor moves over a chain as one step.
  Changed types, constants and variables are listed once after the tree,
  under `changed types`, as steps of their own. Changed tests and files on no
  path sit as folded groups at the bottom of `paths`. A function only some
  builds have shows what it needs after its name, such as `set (windows)`. When
  the build trail reads leaves a changed file out (`//go:build legacy`), nothing
  can be said about who calls it, and it goes under `not in this build`. The
  files of each group are listed
  as a tree, folders before files: `●` when every hunk of the file is seen,
  `○` otherwise, and the lines it adds and removes. A review with no paths (a
  change to Markdown only, or a language with no server) opens the group,
  named `files`, so the tree is what the rail shows.

Previewing a path or step from the rail never marks hunks as seen; pressing `⏎`
or `l` focuses the diff so scrolling marks visible hunks seen.

When scrolling marks the last change of a path seen, a notice says so
(`✓ path 1 reviewed: Total · ]u for what is left`) and the diff stays where it
is. Once nothing is left it says `all paths reviewed · S to send`. A review with
a single path doesn't show the notice.

The changes are numbered from first to last, and the title says where you are
(`change 3/10`), what comes next and how it hangs together with this function
(`]s → refund, another branch`), and what came before. `]s` and `[s` follow
these numbers, whatever you have seen.

The AI never reviews for you ([ADR 0020](adr/0020-the-ai-orients-it-never-reviews.md)).
Its findings become comments only through `y`, and you edit them first.
Nothing it does marks code as seen. For a pull request, its host needs
`ai = true`.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move in the rail; the right box previews the selection |
| `ctrl+d` `ctrl+u` | Scroll the preview on the right; its bottom edge says so while the rail has the focus |
| `}` `{` | Jump to the overview's next or previous section |
| `⏎` `l` `1`-`9` | Start reviewing from `overview`, enter the selected path/step/file, or jump to path `1`–`9` |
| `za` | Unfold or fold a path's call tree or a file group |
| `h` | Fold the row's call tree or file group, or go up to the row it is under |
| `gs` | Only what changed since your last review, or everything |
| `r` `R` | Reply on a thread in `needs you`, or resume review; `R` reviews all from the start |
| `x` `u` | Resolve a thread in `needs you`; undo the last resolve or finding triage |
| `y` `n` | Make a blocking AI finding in `needs you` your draft comment, or dismiss it |
| `mr` `ctrl+p` | Mark the path reviewed; find a changed function |
| `N` `o` `Y` | Edit your note; open a failing check or the pull request on GitHub; copy its link |
| `a` `A` `i` | Run an AI review in the background, open the ai pane, ask the AI a question |
| `\` `<` `>` `=` | Hide or show the rail; narrow, widen or fit the sidebar |
| `T` `C` `S` `A` | The threads, commits, send and ai panes |
| `esc` `-` `q` | Back to the inbox, or quit when trail opened on this review |

### Inside the diff

Each step is a function on the path, shown in the **diff** box beside the
rail (`\` hides the rail when wide lines or side-by-side diffs need the full
window). The diff box's top edge names the engine (`· difftastic`, or
`· line diff` when the server fell back), the step (`step 2/3`), and any tests
calling this step (`+TestFoo`, or `untested` when no test reaches it).

Opening a path asks for all its files at once, so later steps are ready. A
step shows its whole file, scrolled to its function: the function in full,
the rest faded; `o` folds the faded code away. Only the tokens difftastic marks
are in colour, bold green or red, and only lines with some get `+` or `-`; a
change that is only formatting shows as unchanged. The unified view numbers the
old and the new line. Side by side (`t`, or `layout = "side-by-side"`) pairs
the lines as difftastic matched them, with `╱` where a side has no line.

Your comments, the pull request's threads and the AI's findings sit in
boxes under the line they're on: yellow `●` for yours, violet `◆` for the
AI's. When the cursor's line has one, `tab` focuses **this line**, where
`e` `d` edit and delete your comment, `r` `x` reply to and resolve a
thread, and `y` `n` make a finding your draft comment or dismiss it.
`za` folds the comment and thread boxes away for the rest of the review,
leaving the `●` in the gutter and `comments folded` on the diff box's top
edge; the cursor's line still shows its boxes, so `]t` lands on one to read
it. AI findings stay unfolded. `za` again unfolds them.

The comment box offers three things for what you typed: `ctrl+s` keeps it as
a comment for the review, `ctrl+y` starts a thread on GitHub at once, and
`ctrl+e` asks the agent, which only you see; `ctrl+s` on its answer brings it
back to the box, to edit and keep as your comment.

To suggest other code, press `ctrl+g` in the comment box. It adds a
` ```suggestion ` block with the comment's line, or the lines `V` selected, and
puts you on its first line in normal mode to edit it. GitHub shows the author a
button that applies it. A comment takes one suggestion, on lines of the new
version only, and what `y` copies from **comments** keeps the block as it is.

A suggestion replaces every line its comment is on. When new commits change any
of them, it can't be applied safely: the comment says `its line changed` and is
sent in the overall comment, where the block is only text to read.

`gn` writes a note on the line, or on the lines `V` selects. Only you see
notes: they stay in the store, `S` never sends them and the AI isn't given
them. A note sits in a box under its line with `✎` in the gutter, and the
overview lists them all. `gn` on its line edits it, and saving it empty
deletes it. After new commits a note finds its line again by the line's text;
when that text is gone, the note stays near where it was and says
`its line changed`.

| Keys | What they do |
| --- | --- |
| `]s` `[s` | Next and previous change, in the order of their numbers |
| `]u` | Next change you have not seen |
| `]c` `[c` | Next and previous changed line, on to the next function |
| `]h` `]t` | Next hunk, next thread, comment or note |
| `]]` `2]]` | Into the function the line calls, `2]]` its second call; on a line without one, down to the next call |
| `[[` `2[[` | Out to the line that calls this function: the caller you came by first, then the others |
| `ctrl+o` `[o` `]o` | Back to the line you were on before a jump; `]o` forward again |
| `h` `l` `w` `b` `0` `$` | Along the line: a character, a name, its start and its end; a click puts the cursor there too |
| `K` `gd` | What the name at the cursor is, from the language server; to where it is declared, and `ctrl+o` comes back. A library's file shows over the review |
| `t` `o` | Unified or side by side; fold away the code outside the step, or a whole file's unchanged runs |
| `p` | A Markdown file rendered, or as source |
| `]] H  2]] G` | The functions the keys enter: each call into the path underlined in the step's function; at the end of the cursor's line, what `]]` and `2]]` enter; `]s G` on the line that calls the next change |
| `\` `<` `>` `=` | Hide or show the rail; narrow or widen the sidebar two columns at a time, or fit it to the window again |
| `V` | Select lines |
| `cc` `cb` `cq` `cn` | Comment: your default kind, blocking, question, nit; `ctrl+g` in the box suggests other code |
| `gn` | Write a note only you see, or edit the line's; saving it empty deletes it |
| `ce` `cd` | Edit or delete your comment |
| `za` | Fold comments, threads and notes to the gutter's `●` or `✎`, or unfold them |
| `⏎`, `r` `x` | Open the thread on the line, reply, resolve; with several threads on the line, pick one |
| `mh` `mr` | Mark the hunk seen, mark the path reviewed |
| `e` | Open the file in `$VISUAL` or `$EDITOR` at this line, in a window over the diff: your own file when your checkout is at the commit under review, or else a read-only copy of the version shown; a removed line opens the old version. Every key but `ctrl+z` goes to the editor, `esc` and `ctrl+c` too, until you quit it |
| `ctrl+z` | Hide the editor's window (**editor window** in settings, under appearance, sets its size) and leave the editor running, or bring it back as it was, from any screen. One editor is open at a time: with one hidden, `e` brings it back, and quitting trail asks first |
| `E` | The same, with the whole screen for the editor |
| `i` | Open the floating Ask AI palette, anchored to the current line or visual selection |
| `A` `a` | Open the ai pane, run an AI review in the background |
| `esc` | One layer at a time: cancel the `V` selection, leave **this line**, then return focus to the rail, or to the threads or comments pane you came from |
| `-` `q` | Leave the diff at once, skipping the layers `esc` peels; `q` never quits from here |

`h` isn't a back key in the diff: it stays free for scrolling sideways.
The header ends in `diff`'s file and `step N/M`, then `this line` while that
box has the focus.

Comments are drafts kept in the store until you send them. After new commits a
draft moves with the text of its line. When that text is gone, the draft says
`its line changed`, and sending puts it in the overall comment with its file
and line, since GitHub would show it on whatever is there now.

### Markdown files

A Markdown file (`.md`, `.markdown`, `.mdx`) opens rendered, and the diff
box's top edge says `rendered`. Headings, lists, tables, code and quotes are
laid out as in a pull request's description. A block that changed shows its
old version in faded red with `-`, right over the new one with `+`; a block
that was removed shows where it was. Unchanged runs fold as in code, and `o`
unfolds them. `p` switches to the source diff and back for the rest of the
review; `render_markdown = false` opens the source first.

Every rendered row stands for a line of the file, so comments, `]h`, `mh` and
seen marks work as they do on source. A code block's rows are its own lines;
any other block's rows are its first changed line, or its first line when it
didn't change, so a comment on a paragraph lands where GitHub can show it.

A `mermaid` code block is drawn as a [diagram](#diagrams); a changed one
shows its old version over its new one, and a comment on either lands on the
first line of its source that changed.

In a terminal that has the kitty graphics protocol (kitty, Ghostty, WezTerm,
and multiplexers that pass it on), an image the file shows is drawn in
place, up to 80 columns and 20 rows, read from the same side of the review
as its block. trail asks the terminal when it starts; `images = false` turns
images off. An image's address is read as GitHub reads it: from the file's
folder, or from the repository's root with a leading `/`. PNG, JPEG and GIF
up to 8 MiB and 4096×4096 pixels are drawn. An image on another server is
never fetched, since loading it would tell that server who reviews the
change and when: it shows as `▣ alt · host, not loaded`. Without the
protocol, an image shows as its alt text, and the corner says once that the
terminal doesn't show images.

### Ask AI

`i` from any review screen opens the floating **Ask AI** palette without
leaving your screen. Inside the diff it attaches the cursor's line (or `V`
selection); on an AI finding in `needs you` it attaches that finding and its
surrounding code. `tab` toggles between that focused context and the whole
change, `ctrl+u`/`ctrl+d` scrolls past answers, and closing the palette
(`esc` twice while typing) lets an answer finish in the background.

### AI

The **ai** pane lists the AI's overview and its findings grouped under
`◆ OPEN`, `✓ KEPT` and `✗ DISMISSED`, with the questions you asked under
`? ASKED`. Below the list, the finding under the cursor shows above its code.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move between findings |
| `}` `{` | The first finding of the next or previous group |
| `y` `n` `u` | Make the finding your draft comment, dismiss it; undo that |
| `⏎` `l` | Open the finding at its line; `esc` comes back to the pane |
| `ctrl+d` `ctrl+u` | Scroll the finding's code |
| `a` `i` | Run the AI review again; ask the AI |
| `h` `esc` | Back to the rail |

### Review threads

`T`, or `threads` in the rail, lists the pull request's threads in the right
box, its top edge counting the open, outdated and resolved ones and naming
the filter. It starts on the threads still open: `── ● WAITING ON YOU` for
those where somebody else spoke last, then `── ○ WAITING ON THEM`. `◌` marks
one whose line later commits changed. `f` shows only the outdated, only the
resolved (`── ✓ RESOLVED`), or all of them, and `}` `{` jump between the
groups. Each thread shows its
first author and how many comments it has; `✎` marks one with your reply
not sent yet. Under a rule naming it, the thread under the cursor: its line of code,
every comment with its kind (`question`, `nit`, `blocking`) and your unsent
replies. With the rail showing, or on a narrow window, the list sits above
the conversation in the same box; `\` hides the rail and puts them side by
side.

The pull request's description, comments and the AI's text render as
GitHub-flavoured markdown: headings, lists and task lists, code, quotes and
tables. Links are clickable in terminals that support OSC 8 hyperlinks, and
HTML, such as a template's `<!-- -->` comments, is left out.

`l` moves into the conversation, with a `▸` on the line under the cursor;
`j` `k` move it a line at a time. There `Y` copies the link to the comment
the cursor is on, and `gY` copies it as a Markdown link,
`[alice's comment](https://…)`; `⏎` opens the comment on GitHub. `V`
selects lines: `y` copies them and `r` starts a reply that quotes them.
Without a selection, `y` copies the comment itself and `r` replies to the
thread. `esc` drops the selection, then leaves the conversation.

In the reply box, `ctrl+s` keeps the reply for the review and `ctrl+y` posts
it now. `tab` switches to reply and resolve (reopen, on a resolved thread),
which `ctrl+y` does in one go; with no text it only resolves.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move |
| `ctrl+d` `ctrl+u` | Scroll the conversation |
| `⏎` | Open the thread at its line; an outdated one opens its file, and one whose file was deleted or moved says so and leaves `o` to show it on GitHub. `esc` in the diff comes back here |
| `r` | Reply |
| `x` `u` | Resolve or reopen at once, undo that |
| `f` | Open, outdated, resolved or all threads |
| `}` `{` | The first thread of the next or previous group |
| `o` | The pull request on GitHub |
| `l` | Into the conversation; `j` `k` then move a line in it |
| `Y` `gY` | Copy the comment's link; as a Markdown link |
| `V` `y` | In the conversation: select lines; copy them, or the comment |
| `esc` `-` `q` `h` | Back to the rail; in the conversation, back to the list |

### Commits

`C`, or `commits` in the rail, lists the branch's commits in the right box,
oldest first: the short id, the author and the subject. After a review you
sent, they split under `── ✓ REVIEWED BEFORE` and `── Δ SINCE YOUR REVIEW`,
and `}` `{` jump between the two. Reviewing one commit
or a run of them reopens the review on that range, and the header names it
(`#412 Fix routing · d4e5f6a`); `a` goes back to the whole change.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move |
| `⏎` | Review this commit, or the marked run |
| `V` | Start or stop marking a run; the top edge counts it |
| `}` `{` | The first commit since your review, or the first before it |
| `a` | Back to the whole change |
| `esc` | Stop marking; then back to the rail |
| `-` `q` `h` | Back to the rail |

### Comments

`S`, or `comments` in the rail, lists your comments that are not sent, the
blocking ones first: those `to send`, then those `left out, only for you`.
The review goes out from the end of the list, where its overall comment and
its verdict are.
Its top edge counts the comments that go and names the verdict
(`comments  2 of 3 comments · approve`). Once GitHub has it, the header says
`sent · approve · 2 comments` and the rail's count drops. A comment stays a
draft until GitHub has it, here and with `ctrl+y`, so after a failure `S` sends
only what is left.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move through the comments |
| `}` `{` | The first comment to send, and the first left out |
| `v` | Cycle the verdict: comment, approve, request changes, draft |
| `b` | Write the overall comment |
| `space` | Include the comment or leave it out |
| `d` | Remove the comment, or the run `V` marked; the pane asks first, and `y` removes |
| `V` | Start or stop marking a run of comments; `esc` stops |
| `D` | Remove every comment left out with `space`, after `y` |
| `u` | Bring back what the last removal took |
| `⏎` | Go to the comment's line; `esc` in the diff comes back here |
| `y` | Copy the review as markdown |
| `S` | Send it to GitHub: the replies, then the rest as one review |
| `esc` `-` `q` `h` | Back to the rail |

## Diagrams

A `mermaid` block in a discussion, a description, a thread, a comment, an AI
answer or a Markdown file is drawn as an image in the theme's colours, in a terminal that has
the kitty graphics protocol ([ADR 0030](adr/0030-mermaid-diagrams-as-images.md)).
Every Mermaid type is drawn, up to the pane's width and 36 rows, and there is
nothing to install. In Pi Roam the page draws them. `▣ diagram · drawing` stands in its place for a moment.
Selecting its rows with `V` copies or quotes the Mermaid source.

In any other terminal, or with `images = false`, flowcharts, sequence
diagrams and entity relationships are drawn as text, and other types show
their code. The first diagram also puts a warning in the corner, unless
`images = false`. If diagrams are blank instead, the terminal or a
multiplexer says it shows images but doesn't: set `images = false`.

A diagram with a mistake shows its code and where the mistake is. So does one
with Chinese, Japanese, Korean or Arabic text, which the diagram font lacks,
unless it can be drawn as text.

## Settings

The **settings** box on the left lists the categories, numbered: each host,
then appearance, review and ai (`+ add a host` has no number). The box on
the right shows the selected
category's settings, with every value in one column. A host shows its sign
in, how often it's checked and whether its code may go to the AI agent, then
its repositories in a table, with what each watches, whether it lists draft
pull requests and GitHub Discussions, and what notifies you.
The host's box says when `trail watch` last polled it and how many API calls
are left this hour. The header names the category, then the repository
under the cursor: `github.acme.internal › accounts/api`.

A change made elsewhere, on the page in Pi Roam or in an editor, shows here
within a second.

The line under the boxes shows the selected setting's choices, with the
current one in brackets, and what it does:
`sign in: gh · keychain · [env]  read from $ACME_GITHUB_PAT once, when trail starts`.

| Keys | What they do |
| --- | --- |
| `j` `k` `gg` `G` | Move in the focused box |
| `1`–`9` | Open that category, from either box |
| `[` `]` | Previous and next category, wrapping around; the categories' bottom edge names them while a category has the focus |
| `⏎` `l` | In the categories, open one |
| `h` `esc` `-` `q` | In a category, back to the categories |
| `esc` `-` `q` | In the categories, back to the screen you came from; `q` quits when there is none |
| `⏎` `space` | Change the value: cycle or toggle it |
| `a` | Add a repository to the host, or a host |
| `d` | Remove the repository, or the host |
| `w` `D` `C` `N` | On a repository: what to watch, whether drafts and GitHub Discussions are listed, what notifies you |

In ai, **instructions** are how the review prompt opens: what you ask of
the agent. `⏎` edits them in a text box under the boxes, starting from
trail's own; `ctrl+s` saves and `q` in normal mode cancels. Saving trail's own text, or
nothing, keeps the default, and `d` goes back to it. trail always adds the
answer's format, the review's material and the diff after them, so the
findings still parse. Questions asked with `i` keep their own prompt.

Below 80 columns one box shows at a time: `⏎` opens a category and `esc`,
`-`, `q` or `h` comes back.

## In Pi Roam

A [Pi Roam](https://pi.dev/roam) server can run trail in the browser, for you or
for a team. It is the same app with the same keys, drawn as a web page.
[`roam/trail/README.md`](../roam/trail/README.md) says how to install it and what
differs from the terminal. A review can also open as a page of its own there:
[`roam/review/README.md`](../roam/review/README.md).

**The mouse.** Drag over lines of code to select them. A menu under them asks the
agent, comments, writes a note or copies. Hold Shift to select text as on any
page.

Trail also opens beside a session's chat:

| Key | What it does |
| --- | --- |
| `i` | Sends what the cursor is on to the session's agent, with what you type. `tab` sends the whole change instead |
| `a` | Asks the agent for a review of the change |
| `gw` | Opens the changes in the session's folder: what is uncommitted, then the whole branch |
| `gc` | Opens the pull request's own chat beside its review, from the inbox too. It is private, and its agent works in a checkout of the pull request |
| `gf` | On a thread of your own pull request, asks the agent of its chat to fix it |
| `gp` | Has the agent draw the path you are on, on a canvas |

- **The chat** shows the agent's answers as they arrive, and takes what you write
  next. `esc` goes back to the review and `⇧esc` closes the chat. The same
  conversation is a session in Pi Roam: **open in Pi Roam** goes there.
- **What goes with `i`**: in the diff, the cursor's line or the selection; in the
  rail, the path, function or thread; in the threads pane, the thread.
- **The agent's suggestions** show in the chat and under their lines. Keep, edit
  or discard them in either place. A kept one is a draft, and nothing goes to
  GitHub until you send your review.
- **Your comments on a session's folder** go to its agent from the comments pane.
- **After a week away**, the overview says what came since, and `a` asks for a
  catch-up note, which lands in the overview.
- **Pi Roam's inbox** has one row for all the reviews that need you. It closes when
  you open Reviews, and **Tomorrow** puts it off.

Turn on **ai allowed** for the host in settings before you send code from a pull
request. If other people can open the session, trail tells you before it sends
anything, and `⏎` sends it anyway. On Home, `i` and `a` go to the pull request's
own chat.

## Layout

Every screen sizes its boxes the same way. A sidebar is about a quarter of
the window, between 24 and 40 columns. Below 80 columns a screen shows one
box at a time and `tab` moves between them; from 80 columns the review rail
and its preview or diff share the window. `|h` puts the rail on the left, `|k`
on top and `|j` at the bottom, and `\` hides it. Side by side starts with it on
top, where the code keeps the whole width, and each layout remembers its own.
Paragraphs wrap at 100 columns however wide the window is
([ADR 0021](adr/0021-one-layout-for-every-screen.md)).
