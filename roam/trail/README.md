# Trail

[trail](https://github.com/gefersonhess/trail) in Pi Roam: review pull requests, and the code your agent just wrote, by
following their calls.

One install brings two plugins. This one has the list of pull requests, GitHub Discussions, the settings and your sign-in.
[Trail review](../review/README.md) is the review itself.

## Install

```sh
pi-roam plugin install git:github.com/gefersonhess/trail
```

Then open **Trail** from Home. It has the settings, inbox and GitHub sign-in of the trail in your terminal, `gh` included.
To follow a repository, press `R` there and add it.

- Git signs in as it does in your terminal. With an ssh key, install `git@github.com:gefersonhess/trail` instead.
- For a branch, add its name: `git:github.com/gefersonhess/trail@some-branch`.
- To get the newest version, name what you installed: `pi-roam plugin update git:github.com/gefersonhess/trail`. Without
  a name, Pi Roam updates only what its daily check already found, and often says "nothing to update".
- An older Trail has to go first: `pi-roam plugin sources` lists it, and `pi-roam plugin remove <source>` removes it.

On the machine that runs Pi Roam, these have to be on the `PATH` it starts with:

- `git`, Go and a C compiler. The plugin builds its own trail from the source it came with when it first starts, which takes
  a minute or two.
- `difft`, for diffs that ignore formatting.
- The language servers of the code you review: `gopls`, `rust-analyzer` or `jdtls`. Without its language server, a
  language has no paths.

Anyone else you let in adds a GitHub token when they open Trail.

## Pull requests

**Trail** in the sidebar says how many reviews you have going, with an amber dot when one needs you. Unfold it to see
them. Click it for the list: what waits on you first, then what was asked of you, yours, and the rest you follow.

Enter starts a review, or goes on with it. `d` takes a pull request off the list until it changes, `m` mutes it and `s`
counts its call paths, changed functions and untested changes. `/` filters. `?` shows every key.

`R` opens the repositories you follow. For each one you choose which pull requests are listed, what alerts you, and
whether drafts and GitHub Discussions are in the list. Whether a host's code may go to an agent is there too. It is off
until you turn it on.

## Discussions

A GitHub discussion is in the same list, marked `¶`. Enter opens it with what is new first. `r` replies and `c` starts a
thread. Both stay drafts until you send them with `S`, or post one at once. `x` marks the answer of a question, or takes
the mark off.

`a` asks the agent for an answer. It reads the repository and writes a draft that only you see. Keep it, edit it or drop
it. `A` opens the chat about the discussion beside it.

## Settings

Yours are in Pi Roam's preferences, under **Trail**: one column or side by side, tinted lines, whether lines you scroll past
count as seen, what to leave out of reviews and of the list, and what you always ask of an AI review. Theme and text size
are Pi Roam's.

## Reviews in the inbox

Pi Roam's inbox has one row for all the reviews that need you, and its count goes up while it waits. **Open Reviews** takes
you to the list and closes it. **Tomorrow** brings it back the next morning. What makes a row is what trail alerts you about:
set it for each repository, under `R` in the list.

A push that only merges the base branch, rebases or reformats doesn't count.

[ADR 0043](https://github.com/gefersonhess/trail/blob/main/docs/adr/0043-a-page-for-pi-roam.md) and
[ADR 0042](https://github.com/gefersonhess/trail/blob/main/docs/adr/0042-discussing-a-review-in-a-roam-session.md) have
the details.

## Tokens

Create a fine-grained token for the repositories you review:

- **Contents**: read-only.
- **Pull requests**: read and write, to comment and submit reviews. Read-only is enough just to read.

Tokens are encrypted with Pi Roam's vault. You can replace or remove yours under your preferences, **Trail**. Trail
checks with your token that you can read a pull request before it shows one, and again every 15 minutes while it's open.

> **For trusted teammates only.** Pi Roam doesn't sandbox its agents: their commands run as the same system user as the
> server. Whoever runs the server, or can message an agent on it, could reach everyone's tokens.

## Settings for everyone

`gefersonhess.trail.json`, next to the Pi's `pi.json`:

```jsonc
{
  "trail": "/usr/local/bin/trail",           // only for a copy of this folder without trail's source
  "hosts": ["github.com", "github.acme.com"], // default: github.com
  "maxLanguageServers": 4,                    // default: 4, shared by everyone
  "onePerson": true                           // the default, see below
}
```

People can add tokens only for these hosts. A change takes effect after `pi-roam restart`.

### One person

The owner of the machine has the settings, inbox and GitHub sign-in of the trail in their terminal, and needs no token
here. What you do in one shows in the other. `hosts` is for everybody else, who adds a token of their own.

With `"onePerson": false`, the owner is like everybody else here, and their terminal's trail stays apart.

## What differs from the terminal

- No editor opens, and Trail never runs a repository's own build. Both would run commands on a machine you share. Without
  builds, Gradle and Maven projects have no paths, and Rust misses calls in macros and generated code.
- The agent is Pi Roam's, in a chat you can open. Trail starts none of its own.
- The browser keeps some keys for itself, such as `ctrl+w` and `ctrl+t`.
- It is made for a desktop's screen, not for a phone.

Settings, drafts and progress are kept on the server, apart from anyone's terminal but the owner's, unless `onePerson` is off.

## Develop

Install your clone instead: `pi-roam plugin install "$PWD"` in this folder.

```sh
npm install --ignore-scripts
npm run format
npm run check
npm test            # needs trail and git
npm run test:page
pi-roam apply       # load an edit into the running Pi
```

What counts as seen, the order of the changes, drafts and sending are in Go, in `internal/reviewing`, which the terminal app
uses too. The pages ask it through `trail sessions` ([docs/sessions.md](../../docs/sessions.md)) and draw the answers. Why is
in [ADR 0044](../../docs/adr/0044-one-set-of-rules-two-screens.md).
