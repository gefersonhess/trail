# trail watch keeps the inbox, with the reviewer's own sign-in

- Feature Name: `trail_watch`
- Start Date: 2026-12-12
- RFC PR: [gefersonhess/trail#75](https://github.com/gefersonhess/trail/pull/75)
- Tracking Issue: [gefersonhess/trail#72](https://github.com/gefersonhess/trail/issues/72)

## Summary
[summary]: #summary

`trail watch` is a background service on the reviewer's machine, a subcommand of
the `trail` binary ([ADR 0019](0019-one-terminal-app.md)). It polls each GitHub
host in the reviewer's config with the reviewer's own credentials, works out
which pull requests need them, keeps bare clones of the watched repositories,
and sends desktop notifications. It keeps everything in one SQLite file that the
app reads and writes too, including the review state the plugin kept in
`.git/trail/`. trail-server itself still never talks to a forge.

## Motivation
[motivation]: #motivation

Two of the problems trail has to solve happen while you aren't reviewing:

- The author answers your comment and you never come back to it.
- A push lands after your review and nobody tells you.

Something has to notice those while the app is closed, and remember enough to
tell an answer you haven't read from one you have. That is a long-running
process with its own state.

It can't be the server. [ADR 0013](0013-fetch-with-a-read-only-token.md) keeps
forge features in clients, because listing pull requests and reading threads is
the reviewer acting as themselves, and the server's token can only read code.
It also can't be the app alone, which is closed most of the day.

Review state has a related problem. The plugin keys it by `main..feature` or
`pr-123` under the repository's `.git/trail/`. A key that names commits changes
on every push, so a new push starts the review from nothing, and the inbox can't
know where you stopped without opening every repository.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

You list your hosts and repositories once, in `~/.config/trail/config.toml`:

```toml
[[host]]
name = "github.acme.internal"
sign_in = "gh"            # or "keychain", or "env" with token_env
poll = "2m"

[[host.repo]]
name = "accounts/api"
watch = "all"             # or "involved"
notify = ["requests", "replies", "pushes"]
```

`trail watch install` sets it up as a user service. From then on it polls each
host, and the app's inbox shows what it found:

- **waiting on you**: someone replied on a thread you are in, a push landed after
  your review, or your review was requested again
- **review requested**
- **your pull requests**: new comments, failing checks, changes requested
- **watching**: updated since you last looked

When a pull request reaches "waiting on you", you get a desktop notification.

Opening one from the inbox reviews it in trail watch's bare clone of the
repository, so your own working copies are never touched. Your review state
(seen hunks, positions, comments, verdict, your note) is kept per pull request,
so it survives pushes and rebases.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Process.** `trail watch run` polls; `trail watch install` writes a systemd
  user unit or a launchd agent; `trail watch status` reports when each host was
  last polled. Only one `trail watch run` runs at a time, held by a lock file
  next to the store.
- **Store.** SQLite at `~/.local/state/trail/trail.db`, mode 0600, in WAL mode,
  through a pure-Go driver so the binary needs no cgo. It holds hosts and
  repositories as last read, pull requests, your review threads and their last
  comment, your last reviewed head, review state, notes and AI findings you kept
  or dismissed. Review state is keyed by host, repository and pull request
  number, and by base and head for a review of two local refs. The schema is
  versioned and migrated on open.
- **Sharing.** The app opens the same file. Each writes in short transactions;
  the app notices the daemon's writes by polling SQLite's `data_version` and
  redraws. There is no socket or protocol between them.
- **Credentials.** For each host, the token comes from `gh auth token --hostname
  <host>`, from the system keychain, or from an environment variable the
  config names (`sign_in = "env"`, `token_env = "ACME_GITHUB_PAT"`), as the
  config says. It is held only in memory, and never written to the store, a
  log, an error or a command line. An environment variable is read once when
  trail starts and removed from its environment, as ADR 0013 does for the
  server's token, so the programs trail starts (git, the language servers,
  the AI agent, the editor) don't inherit it.
- **Forge.** `internal/forge` speaks GitHub's REST and GraphQL APIs at
  `api.github.com`, or `https://<host>/api/v3` and `/api/graphql` for GitHub
  Enterprise Server. One GraphQL query per repository per poll reads what the
  inbox needs; ETags and rate-limit headers are respected, and polling slows down
  when the remaining budget runs low. The app uses the same package to post
  comments and submit reviews.
- **Clones.** One bare clone per watched repository, under
  `~/.local/share/trail/repos/<host>/<owner>/<repo>.git`, fetched when a pull
  request's head moves. The fetch uses the reviewer's token for that host,
  through a credential helper scoped to that host that reads it from the git
  process's environment, as ADR 0013 does for the server's token. The server
  then opens reviews there, which needs bare repositories to be supported
  ([gefersonhess/trail#41](https://github.com/gefersonhess/trail/issues/41)).
- **Notifications.** `notify-send` on Linux, `osascript` on macOS. One per pull
  request per change of state, never one per comment.
- **Packages.** `internal/watch` (polling, the inbox rules, notifications),
  `internal/forge` (GitHub) and `internal/store` (SQLite), each added to the
  import table in AGENTS.md and to depguard in the PR that creates it. The inbox
  rules are pure functions over what the forge read and the store holds, so they
  are tested without a network.
- **Server.** trail-server is unchanged: no forge calls, no per-user state, as
  [ADR 0003](0003-clients-own-review-state.md) and ADR 0013 decided. trail watch
  and the app are clients.

## Drawbacks
[drawbacks]: #drawbacks

- A background service is one more thing to install and keep running, and a
  stopped one means a silent inbox. `trail watch status` and a warning in the app
  when the last poll is old are the mitigation.
- Polling costs API calls and arrives minutes late. Webhooks can't reach a
  laptop.
- State moves out of `.git/trail/`, so the plugin's saved reviews don't carry
  over.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **The server watches.** One process instead of two, but it would need the
  reviewer's credentials and a forge client, against ADR 0013, and a remote
  server would watch with someone else's sign-in.
- **The app watches only while it's open.** No service to install, but the
  first problem above, never coming back, happens exactly when the app is
  closed.
- **A socket between the app and the daemon.** A protocol of its own to design,
  document and version. Sharing the SQLite file gives the app the same data with
  no protocol, and both are one binary.
- **Keep review state in `.git/trail/`.** Works per repository, but the inbox
  would have to open every repository to answer "where did I stop", and the key
  still changes on every push.
- **GitHub's notifications API.** Says something changed, not whether the last
  comment in your thread is someone else's. Kept as a possible cheap first
  check per poll.

## Prior art
[prior-art]: #prior-art

- gh-dash shows a dashboard of pull requests from GitHub, but only while it's
  open.
- Mail clients that sync in the background and keep a local store are the model
  for the inbox: the store is the truth the UI reads, and syncing is separate.
- The plugin's `.git/trail/<review>.json` is what review state looked like
  before.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- How often to poll by default: a first guess is 2 minutes for repositories with
  open loops and 10 for the rest.
- Whether reviews of two local refs (`main..feature`), which have no pull
  request, keep their state in the store or stay where they are.

## Future possibilities
[future-possibilities]: #future-possibilities

- GitLab and Gitea as further forges behind the same package.
- Sizing a requested review in the background before you open it
  ([gefersonhess/trail#54](https://github.com/gefersonhess/trail/issues/54)).
