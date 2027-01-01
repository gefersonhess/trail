# Trail

[trail](https://github.com/gefersonhess/trail) in Pi Roam: review pull requests, and the code your agent just wrote, by
following their calls. It has the terminal app's screens and keys, drawn as a web page.

## Install

```sh
pi-roam plugin install git:github.com/gefersonhess/trail
```

Then open **Trail** from Home. It has the settings, inbox and GitHub sign-in of the trail in your terminal, `gh` included.
To follow a repository, open settings (`alt+3`, or `gt` until you're there) and press `a`.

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

## Review the code of a session

In a session, press **+** next to Chat and pick **Trail**. It opens on the changes in the session's folder and follows
them as the agent works. `gw` goes between what is uncommitted and the whole branch. Comment on lines as in any review,
and send the comments to the agent from the send pane (`S`).

This works when the agent runs on the same machine as Pi Roam.

## Work on a pull request with an agent

- `gc` on a pull request opens its own private chat beside the review. The agent works in a checkout of the pull request.
- You stay in Trail: answers show there as they arrive, and you go on writing below them. `esc` goes from the message
  box back to the review, `gc` goes to it again, and `⇧esc` closes the chat. It is an ordinary session of Pi Roam, so
  nothing is lost: **open in Pi Roam** shows it there. To stop the agent, press the message box's Stop button.
- `i` sends the code, path or thread you are on, with what you type. With the mouse, drag over lines and pick
  **ask agent**.
- `a` asks for a review. The agent's comments are suggestions: keep, edit or discard each one, in the chat or under its
  lines.
- `gf` on a thread of your own pull request asks the agent to fix it.
- `gp` asks the agent to draw a path on a canvas.

Before any of this, allow it for the host: Trail's settings, the host, **ai allowed**.

- Anyone who can open the session can read the code you send, whatever their own GitHub token allows. Trail asks before
  it sends to a session others can open, and reminds you when you share one you sent code to.
- The agent reads the review that is open in Trail beside its chat, and no other. It can't write to GitHub: you do that in
  Trail.
- To start a chat, you have to be allowed to start sessions in this Pi.

## Reviews in the inbox

Pi Roam's inbox has one row for all the reviews that need you, and its count goes up while it waits. **Open Reviews** takes
you there and closes it. **Tomorrow** brings it back the next morning. What makes a row is what trail notifies you about:
set it for each repository in Trail's settings.

A push that only merges the base branch, rebases or reformats doesn't count.

[ADR 0043](https://github.com/gefersonhess/trail/blob/main/docs/adr/0043-a-page-for-pi-roam.md) and
[ADR 0042](https://github.com/gefersonhess/trail/blob/main/docs/adr/0042-discussing-a-review-in-a-roam-session.md) have
the details.

## Tokens

Create a fine-grained token for the repositories you review:

- **Contents**: read-only.
- **Pull requests**: read and write, to comment and submit reviews. Read-only is enough just to read.

Tokens are encrypted with Pi Roam's vault. You can replace or remove yours under your settings, GitHub tokens. Trail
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

- `e` and `E` don't open an editor, Trail starts no AI agent of its own, and it never runs a repository's own build. All three would
  run commands on a machine you share. Without builds, Gradle and Maven projects have no paths, and Rust misses calls in
  macros and generated code.
- Dragging selects lines of code. Hold Shift to select text.
- The browser keeps some keys for itself, such as `ctrl+w` and `ctrl+t`. `ctrl+h` `ctrl+j` `ctrl+k` `ctrl+l` move between
  boxes.
- It is made for a desktop's screen, not for a phone.

Settings, drafts and progress are kept on the server, apart from anyone's terminal but the owner's, unless `onePerson` is off. A
screen goes on for ten minutes without a page, so a reload returns to where you were.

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

The app itself is in Go, in `internal/tui`. It says what is on screen, and `page.tsx` draws that
([ADR 0043](https://github.com/gefersonhess/trail/blob/main/docs/adr/0043-a-page-for-pi-roam.md)).
