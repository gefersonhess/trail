# trail server

A long-running server that analyses git changes for code review and serves the
results over JSON-RPC 2.0 to trail's clients (Neovim plugin, TUI, web UI).
Written in Go ([ADR 0012](docs/adr/0012-write-the-server-in-go.md)).

## Check before calling anything done

```sh
scripts/check
```

It runs `go mod tidy -diff`, gofmt and goimports, golangci-lint, nilaway, a
check that every goroutine starts through `guard.Go`, the tests with `-race`
and `-tags=integration`, and govulncheck. The integration tests run `git`,
`gopls`, `rust-analyzer`, `jdtls`, `gradle` and difftastic's `difft`, so all six must be on `PATH`. CI runs the same script. Never weaken a lint to make it pass: fix
the code, or use `//nolint:<linter> // <reason>` where the lint is genuinely
wrong.

The Pi Roam plugins in `roam/` are TypeScript: `roam/trail` ([ADR 0040](docs/adr/0040-trail-in-pi-roam.md))
and `roam/review` ([ADR 0044](docs/adr/0044-one-set-of-rules-two-screens.md)). They share one check: `npm run check`, `npm test` and `npm run test:page` in that folder.

## Commits and pull requests

- **Never commit or push to `main`.** Every change is a branch and a pull
  request, merged by squash. One concern per PR.
- **Conventional Commits** for every commit and every PR title:
  `<type>(<scope>): <summary>`, at most 72 characters.
  - types: `feat` `fix` `docs` `style` `refactor` `perf` `test` `build` `ci`
    `chore` `revert`
  - scopes, optional: the package (`core`, `protocol`, `git`, `difftastic`,
    `lsp`, `lang-go`, `lang-rust`, `lang-java`, `mermaid`, `server`, `tui`, `watch`, `forge`, `store`, `team`, `reviewing`, `roam`), or `deps`, `repo`
  - `!` after the scope marks a breaking change, such as a protocol change
- **Branch names** follow the type: `feat/hunk-ids`, `fix/empty-diff`.
- **PR description** fills the template: what changed, why, and how it was
  verified, with the command and its result at the PR's head commit.
- `scripts/conventional` checks a message. CI runs it on the PR title and every
  commit. Locally, `git config core.hooksPath .githooks` turns on the git hook
  that runs it and refuses commits on `main`; Claude Code sessions do this
  automatically.

## Packages and import direction

| Package | Owns | May import |
| --- | --- | --- |
| `internal/core` | Domain types, analysis (diff, impact walk, paths), and the interfaces below. No I/O. | nothing trail-specific |
| `internal/protocol` | Every JSON-RPC message and error code clients see | nothing trail-specific |
| `internal/logging` | Carrying a logger in a `context.Context` | nothing trail-specific |
| `internal/guard` | Recovering panics; the only place a goroutine starts | `internal/logging` |
| `internal/git` | Reading repositories; implements core's repository interface | `internal/core`, `internal/guard`, `internal/logging` |
| `internal/difftastic` | Lining up a file's two versions with difftastic's `difft` | `internal/core`, `internal/guard`, `internal/logging` |
| `internal/lsp` | One generic language-server client: starts a server, waits for its workspace, asks for callers by file and line; `internal/server` turns its answers into core's `CallFinder` | `internal/core`, `internal/guard`, `internal/logging` |
| `internal/lang/<language>` | One language each: grammar, rules, language-server spec; satisfies the `language` interface `internal/server` defines | `internal/core`, `internal/guard`, `internal/logging` |
| `internal/server` | Transports (stdio, WebSocket), sessions, wiring | all of the above |
| `internal/config` | Reading and writing `config.toml`: hosts, repositories, the app's settings | nothing trail-specific |
| `internal/store` | The SQLite file the app and trail watch share: review state, the inbox's pull requests, polls ([ADR 0016](docs/adr/0016-trail-watch.md)) | nothing trail-specific |
| `internal/forge` | GitHub and GitHub Enterprise Server with the reviewer's own token: reading pull requests and threads, posting comments and reviews | nothing trail-specific |
| `internal/watch` | trail watch: polling each host, the inbox rules, bare clones, notifications ([ADR 0016](docs/adr/0016-trail-watch.md)) | `internal/config`, `internal/store`, `internal/forge`, `internal/guard`, `internal/logging` |
| `internal/team` | Several people on one machine: each one's settings, store, tokens and inbox polling, and what GitHub lets them open; knows nothing of screens ([ADR 0041](docs/adr/0041-the-terminal-app-in-pi-roam.md)) | `internal/server`, `internal/protocol`, `internal/git`, `internal/watch`, `internal/config`, `internal/store`, `internal/forge`, `internal/guard`, `internal/logging` |
| `internal/mermaid` | Drawing Mermaid diagrams as PNG images, with nothing installed ([ADR 0030](docs/adr/0030-mermaid-diagrams-as-images.md)) | `internal/guard` |
| `internal/reviewing` | The rules of a review that every screen shares, with nothing drawn: seen, the order of changes, the call tree, comments ([ADR 0044](docs/adr/0044-one-set-of-rules-two-screens.md)) | `internal/protocol`, `internal/store`, `internal/forge`, `internal/config`, `internal/guard`, `internal/logging` |
| `internal/tui` | The terminal app's screens; a protocol v1 client that knows a review only through the protocol ([ADR 0019](docs/adr/0019-one-terminal-app.md)) | `internal/protocol`, `internal/reviewing`, `internal/guard`, `internal/logging`, `internal/config`, `internal/store`, `internal/forge`, `internal/mermaid`, `internal/tui/markdown`, `internal/tui/terminal`, `internal/tui/vim` |
| `internal/tui/markdown` | Laying out GitHub-flavoured markdown as styled terminal rows | nothing trail-specific |
| `internal/tui/terminal` | Running a program in a terminal of its own and drawing it as rows, for the floating editor ([ADR 0036](docs/adr/0036-floating-editor.md)) | `internal/guard` |
| `internal/tui/vim` | The text box every screen types in, with Vim's modes ([ADR 0028](docs/adr/0028-vim-modes-in-text-boxes.md)) | nothing trail-specific |
| `cmd/trail-server` | Builds the server and runs it | `internal/server` |
| `cmd/trail` | Builds the app: runs `internal/server` in-process and connects `internal/tui` to it over an in-memory pipe; opens the config, the store and GitHub; `trail watch`; `trail sessions`, which answers the pages of Pi Roam ([sessions](docs/sessions.md)) | `internal/server`, `internal/team`, `internal/reviewing`, `internal/tui`, `internal/mermaid`, `internal/watch`, `internal/config`, `internal/store`, `internal/forge` |

golangci-lint's `depguard` rejects any other import between these packages. A
language package never imports `internal/lsp`: it describes its server as data
in core's types, and `internal/server` hands that spec to the client.

## Rules that always hold

- **Never crash a session.** Return errors; `panic` is denied outside tests.
  Start every goroutine with `guard.Go`, which recovers panics; a bare `go`
  statement fails the check. Requests run through `guard.Call`, so a panic
  inside one fails only that request, with -32603.
- **stdout carries protocol messages only** in `cmd/trail-server`. Log with
  `log/slog` to stderr there; `cmd/trail` owns the terminal and logs to
  `trail.log` under `$XDG_STATE_HOME/trail`. `fmt.Print*`, `print` and
  `println` are denied. The logger travels in the context:
  `logging.From(ctx)`, never a struct field.
- **Errors:** wrap with `fmt.Errorf("...: %w", err)`; sentinel or typed errors
  only for what callers branch on. A handler returns a `protocol.ErrorObject`
  to choose the code the client sees; `internal/server` answers anything else
  with -32603 and logs it. Log or return an error, never both.
- **Concurrency:** a `context.Context` per request, cancelled when the client
  disconnects or the server gets SIGINT or SIGTERM. Each language server is an
  actor: one goroutine owns it and serves requests from a channel.
- **Always a language server.** Paths come only from it. If it fails, the walk
  sends `review/failed` with code 1012 and the reason; never a guess by name
  ([ADR 0014](docs/adr/0014-always-a-language-server.md)).
- **Tests** are black-box: the server binary over stdio, or a package's
  exported API from `package foo_test`. Table-driven with named subtests,
  `t.Parallel()`, testify's `require` and `assert`, and goleak in any package
  that starts goroutines. Tests that run git or another program live in
  `*_integration_test.go` behind `//go:build integration`. Mock only at system boundaries. A bug fix starts with
  a test that fails without it.
- **No comments that narrate code.** Comment only non-obvious reasons.

## Design documents

- [`docs/architecture.md`](docs/architecture.md): the packages, a review end to end, paths by entry point, the runtime
- [`docs/protocol.md`](docs/protocol.md): protocol v1, the contract every client codes against
- [`docs/diff.md`](docs/diff.md): how a review's diff is read into files and hunks, with real git output and what the parser returns
- [`docs/adr/`](docs/adr/): why the design is this way, as RFCs in the Rust RFC format. These decisions are
  settled: don't reopen one in code; write a new one from `docs/adr/0000-template.md` that supersedes it.
- [`docs/changed-functions.md`](docs/changed-functions.md): how hunks become the changed functions (nodes), with real git output and what `Functions` and `ChangedNodes` return
- [`docs/review-open.md`](docs/review-open.md): one real `review/open` session, from the request through the git commands the server runs to the answer and its errors
- [`docs/review-fetch.md`](docs/review-fetch.md): `review/open` with `fetch` in one real session: the git commands, where fetched refs land, how the token reaches git, and the errors
- [`docs/review-commits.md`](docs/review-commits.md): `review/commits` in one real session: the `git log` it runs, how its output is split, a branch that merged main, and the errors
- [`docs/impact-walk.md`](docs/impact-walk.md): how the impact walk climbs callers to entry points and lays out paths, its limits, and a full example of what `Walk` returns
- [`docs/lsp.md`](docs/lsp.md): the language-server client: the actor, starting and loading, a real gopls session over the wire, and what `IncomingCalls` returns
- [`docs/file-diff.md`](docs/file-diff.md): how `review/fileDiff` lines up a file's two versions, with real difftastic output, the line-diff fallback, and what a client receives from each
- [`docs/review-file.md`](docs/review-file.md): `review/file` in one real session: the git commands it runs, ranges, the merge base, and every way it says no
- [`docs/review-peek.md`](docs/review-peek.md): `review/peek` in one real session: the `git grep` and reads it runs, how definitions are ranked, the base side, and the 300-file limit
- [`docs/rust.md`](docs/rust.md): the Rust language: declarations and their ids, how tests are told apart, and rust-analyzer
- [`docs/java.md`](docs/java.md): the Java language: declarations and their ids, overloads, tests, and what is public
- [`docs/review-paths.md`](docs/review-paths.md): what the server does after `review/open` answers, and one real review's notifications with gopls and without
- [`docs/sessions.md`](docs/sessions.md): a review, a list of pull requests and a discussion over `trail sessions`, for the pages in Pi Roam: what each is told and asks, with a real exchange
- [`docs/usage.md`](docs/usage.md): the app for its users: starting it, signing in, `config.toml`, every screen and its keys
- [`docs/install-agent.md`](docs/install-agent.md): step-by-step local install for an AI agent: Homebrew, a release archive or source, dependencies, verification

A change to the protocol updates `docs/protocol.md` in the same PR.

Detailed Go conventions live in `.claude/rules/go.md`.
