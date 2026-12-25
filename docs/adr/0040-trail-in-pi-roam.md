# trail in Pi Roam, one server for a team

- Feature Name: `trail_in_pi_roam`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#240](https://github.com/gefersonhess/trail/pull/240)
- Tracking Issue: [#241](https://github.com/gefersonhess/trail/issues/241) to [#250](https://github.com/gefersonhess/trail/issues/250), one per pull request
- Superseded in part by: [ADR 0041](0041-the-terminal-app-in-pi-roam.md), which shows the terminal app instead of screens of its own. The rules on access, tokens and sharing still hold.

## Summary
[summary]: #summary

trail gets a second client, a review-only plugin for
[Pi Roam](https://pi.dev/roam), in `roam/` in this repository. The plugin
starts one `trail-server` for everyone on that Roam server and gives each
signed-in person a session of their own over the same stdin and stdout. A
session carries that person's GitHub tokens, and the server checks them against
GitHub each time it opens a pull request. Clones, finished paths and language
servers are shared, so there is one language server per repository and language
however many people review.

## Motivation
[motivation]: #motivation

trail can only be used in a terminal, by one person. We want anyone on a team's
Roam server to open a pull request and review it by paths, from a browser or a
phone, with their own access to the code.

`trail-server` can't do that as it is:

- `Serve` runs one session, and that session owns the language servers and the
  path cache. Ten people would mean ten sets of language servers, each able to
  hold a gigabyte.
- The GitHub token is read once at startup and works for `github.com` alone.
- `review/open` takes a folder. Someone sharing a server could name any
  repository on its disk.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```
Roam server
  roam/server.ts          the plugin: knows who is signed in
    trail-server          one process
      session: Ana        her tokens, her open reviews
      session: Bruno      his tokens, his open reviews
      shared              clones, paths, language servers
```

The plugin has two parts. `web.tsx` draws the screens and handles keys.
`server.ts` runs inside the Roam server: it starts `trail-server`, opens a
session for each person and passes messages through. Neither holds review
logic. If one of them needs to know how a path is built, that code belongs in
the server ([ADR 0001](0001-one-server-many-clients.md)).

Nobody signs in to trail. Roam signs people in and tells the plugin who is
calling. The plugin never takes a name from the page, and it refuses agents.

Each person adds a token for each GitHub host in Roam's settings. The person
who runs the Roam server lists the hosts trail may use in
`gefersonhess.trail.json`:

```json
{
  "server": "/usr/local/bin/trail-server",
  "hosts": ["github.com", "github.acme.com"],
  "maxLanguageServers": 4
}
```

`config.toml` stays the terminal app's. It names one person's hosts and
sign-in, so a shared server never reads it.

When you write server code, ask who may see a value. A review, a token and
anything read with that token belong to a session. A clone, a finished walk and
a language server belong to the process, and a session may use them only after
GitHub has said its person can read that repository.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Process and session.** `internal/server` splits in two. The process-wide
  part owns the language-server pool, the walk cache and the clones. A session
  owns its open reviews, its tokens and its running requests. The terminal app
  makes one of each, and nothing changes for it.
- **Many sessions on one pipe.** `trail-server -sessions` wraps every line:

  ```json
  {"session": "s1", "message": {"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {}}}
  {"session": "s1", "end": true}
  ```

  An id the server hasn't seen starts a session. `end` closes it, cancels its
  requests and releases its reviews, and the server answers with its own `end`.
  The messages inside are protocol v1. Without the flag, stdio carries bare
  messages as today. Nothing listens on a port or a socket, so there is no
  second login to protect.
- **Whose session.** `trail-server` trusts the plugin to say which session a
  message belongs to, so the plugin follows two rules:
  - It picks the session only from the person Roam signed in. A session id sent
    by the page is ignored.
  - The page can call only a fixed list of review actions, which the plugin
    turns into protocol messages. It can't send a raw message to
    `trail-server`.

  A review id is looked up only in the session it came with, so another
  person's id finds nothing.
- **Tokens.** `initialize` takes an optional `tokens`, a list of
  `{"host", "token"}`. They stay in memory for the session, under the rules of
  [ADR 0013](0013-fetch-with-a-read-only-token.md): never on a command line, in
  a log, in an error or in an answer. `TRAIL_GITHUB_TOKEN` keeps working for a
  server without `-sessions`, and is ignored with it, so one person's token is
  never used for another.
- **Opening a pull request.** `review/open` takes a second form of `repo`, which
  [ADR 0004](0004-local-first-remote-ready.md) left room for:

  ```json
  {"repo": {"host": "github.com", "name": "acme/api"}, "pull": 412}
  ```

  The server asks GitHub for the pull request with the session's token. The
  answer proves the person can read the repository, and gives the base branch
  and the head. This happens on every open, before the server looks at a clone
  or a cached path. Then it clones the repository if it has to and fetches the
  two commits. A refused token gets an error of its own, which doesn't say
  whether the repository is already cloned.
- **Checking again.** An open review is checked again on the first request that
  comes more than 15 minutes after its last check, with the same call to
  GitHub. If GitHub refuses, the server closes the review and answers with the
  same error as a refused open. If GitHub can't be reached, the request fails
  and the review stays open, so the next request tries again.
- **Folders are refused.** With `-sessions`, `{"path": ...}` is error 1002.
- **The token's permissions.** Contents and Pull requests, both read-only. The
  server only reads from GitHub. Commenting and submitting a review stay in the
  clients, as ADR 0013 decided.
- **Walks.** When two sessions open the same version of a pull request, the
  second waits for the first one's walk and uses its result. If the first
  person closes their review, the walk goes on while someone still waits for
  it. Walks of different versions in one repository take turns on its language
  server ([ADR 0015](0015-reuse-language-servers-and-cache-walks.md)).
- **Builds are off.** With `-sessions`, `runBuild` is refused. A build is code
  from the pull request, and it would run as the user whose process holds
  everyone's tokens.
- **Review state** stays with the client
  ([ADR 0003](0003-clients-own-review-state.md)): the plugin keeps progress and
  draft comments in each person's browser.
- **Packages.** `internal/server` may import `internal/forge`, to read pull
  requests. The clone code moves out of `internal/watch` so both can use it.
- **Tokens at rest** are the plugin's job. It keeps them in Roam's encrypted
  secrets and hands them over when the session starts.

## Drawbacks
[drawbacks]: #drawbacks

- Whoever runs the Roam server can get at everyone's tokens. Roam doesn't
  sandbox its agents either: their commands run as the same system user, so a
  person who can message an agent could reach those tokens too. This is for
  trusted teammates only.
- With builds off, Java projects that need one have no paths, and Rust loses
  calls inside macros and generated code.
- Reviews of different pull requests in one repository wait for each other's
  paths. The diff doesn't wait.
- Pi Roam is a public alpha, and its plugin API can break.
- The screens exist twice, in Bubble Tea and in React.
- Progress doesn't follow a person to another browser or to the terminal app.
- Someone who loses access to a repository can keep reading a review they have
  open for up to 15 minutes.
- When GitHub is down, a review open for longer than that can't be read.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **A `trail-server` per person.** It needs far less change here, and keeps
  people apart. Rejected because each one would run its own language servers
  for the same repositories.
- **A local socket with a connection per person.** No envelope around the
  messages. Rejected because any program on the machine could connect, so the
  socket would need a login of its own.
- **The browser talks to `trail-server` over WebSocket.** Rejected because it
  loses Roam's sign-in and its access from a phone.
- **Rewrite the analysis in TypeScript inside the plugin.** Rejected because
  the diff and the paths would exist twice. git and the language servers would
  still be separate processes.
- **One token for the server.** Rejected because everyone would read code with
  one person's access.
- **A web UI of our own.** [ADR 0019](0019-one-terminal-app.md) turned it down
  as one more place to switch to. Roam is a place the team already has open,
  and it brings sign-in, sharing and phone access that we would have to build.

## Prior art
[prior-art]: #prior-art

- Language servers are started by the editor and speak over stdio. The plugin
  does the same with `trail-server`.
- Pi Roam's own Changes pane shows a session's local diff and takes line
  comments for its agent. We don't rebuild that. trail's plugin is for pull
  requests, reviewed by call paths.
- [ADR 0015](0015-reuse-language-servers-and-cache-walks.md) expected the walk
  cache to move to the process once a transport had several sessions.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- How the plugin stores a token per person. Roam ties a secret to a thing in a
  workspace, so each person probably needs a private one. A throwaway plugin
  will try this before the settings page is built.
- Whether reviewing in Roam is good enough to go on. The first three plugin
  changes work with today's server, for one person. If they don't hold up in
  real reviews, the sessions, tokens and settings aren't built.

## Future possibilities
[future-possibilities]: #future-possibilities

- Progress and drafts on the server, so a person can move between Roam and the
  terminal app. That would supersede ADR 0003.
- The inbox, and replying and submitting reviews from Roam.
- Builds in a sandbox, which would bring back paths for Gradle and Maven
  projects.
- Sending review comments to a Roam session, so its agent can fix them.
