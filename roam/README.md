# Trail

[trail](https://github.com/gefersonhess/trail) in Pi Roam: the pull requests waiting on you, reviewed by following their
calls. It's the same app as in a terminal, with the same keys, for everyone on a Pi Roam server.

## Install

On the machine that runs Pi Roam, these have to be on the `PATH` it starts with:

- `trail` and `git`.
- `difft`, for diffs that ignore formatting.
- The language servers of the code you review: `gopls`, `rust-analyzer` or `jdtls`. Without its language server, a
  language has no paths.

```sh
npm install --ignore-scripts
pi-roam plugin install "$PWD"
```

Each person then opens **Trail** from Home and adds a GitHub token. To follow a repository, open settings (`alt+3`, or
`gt` until you're there) and press `a`.

## Discuss a change with an agent

In a session, press **+** next to Chat and pick **Trail**. Open a pull request there, put the cursor on a line, a
function, a path or a review thread, and press `i`. What you type goes to the session's agent as your message, with the
code you're on. The agent answers in the chat.

- First allow it for the host: Trail's settings, the host, **ai allowed**.
- Anyone who can open the session can read the code you send, whatever their own GitHub token allows. Trail asks before
  it sends to a session others can open, and reminds you when you share one you sent code to.
- The agent sees only what you send. It can't comment on GitHub: you do that in Trail.

[ADR 0042](https://github.com/gefersonhess/trail/blob/main/docs/adr/0042-discussing-a-review-in-a-roam-session.md) has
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
  "trail": "/usr/local/bin/trail",           // default: trail on the PATH
  "hosts": ["github.com", "github.acme.com"], // default: github.com
  "maxLanguageServers": 4                     // default: 4, shared by everyone
}
```

People can add tokens only for these hosts. A change takes effect after `pi-roam restart`.

## What differs from the terminal

- `e` and `E` don't open an editor, Trail starts no AI agent of its own, and it never runs a repository's own build. All three would
  run commands on a machine you share. Without builds, Gradle and Maven projects have no paths, and Rust misses calls in
  macros and generated code.
- Diagrams and pictures show as text.
- Hold Shift to select text with the mouse.
- The browser keeps some keys for itself, such as `ctrl+w` and `ctrl+t`. `ctrl+h` `ctrl+j` `ctrl+k` `ctrl+l` move between
  boxes.
- On a phone, a row of buttons has the keys its keyboard lacks. Swipe to scroll.

Settings, drafts and progress are kept on the server, apart from those of your own terminal. A screen goes on for ten
minutes without a page, so a reload or a phone that slept returns to where you were.

## Develop

```sh
npm run format
npm run check
npm test            # needs trail and git
npm run test:page
pi-roam apply       # load an edit into the running Pi
```

Only `screen.tsx`, `keys.ts` and `sgr.ts` know that trail is a terminal app
([ADR 0041](https://github.com/gefersonhess/trail/blob/main/docs/adr/0041-the-terminal-app-in-pi-roam.md)).
