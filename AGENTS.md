# trail server

A long-running server that analyses git changes for code review and serves the
results over JSON-RPC 2.0 to trail's clients (Neovim plugin, TUI, web UI).

## Check before calling anything done

```sh
scripts/check
```

It runs `cargo fmt --check`, clippy with `-D warnings`, the tests and
`cargo deny`. CI runs the same script. Never weaken a lint to make it pass:
fix the code, or use `#[expect(lint, reason = "...")]` where the lint is
genuinely wrong.

## Commits and pull requests

- **Never commit or push to `main`.** Every change is a branch and a pull
  request, merged by squash. One concern per PR.
- **Conventional Commits** for every commit and every PR title:
  `<type>(<scope>): <summary>`, at most 72 characters.
  - types: `feat` `fix` `docs` `style` `refactor` `perf` `test` `build` `ci`
    `chore` `revert`
  - scopes, optional: the crate without `trail-` (`core`, `protocol`, `git`,
    `lsp`, `lang-go`, `lang-rust`, `server`), or `deps`, `repo`
  - `!` after the scope marks a breaking change, such as a protocol change
- **Branch names** follow the type: `feat/hunk-ids`, `fix/empty-diff`.
- **PR description** fills the template: what changed, why, and how it was
  verified, with the command and its result at the PR's head commit.
- `scripts/conventional` checks a message. CI runs it on the PR title and every
  commit. Locally, `git config core.hooksPath .githooks` turns on the git hook
  that runs it and refuses commits on `main`; Claude Code sessions do this
  automatically.

## Crates and dependency direction

| Crate | Owns | May depend on |
| --- | --- | --- |
| `trail-core` | Domain types, analysis (diff, impact walk, paths), and the ports below. No I/O. | nothing trail-specific |
| `trail-protocol` | Every JSON-RPC message and error code clients see | nothing trail-specific |
| `trail-git` | Reading repositories; implements core's repository port | `trail-core` |
| `trail-lsp` | One generic language-server client; implements core's call-finding port | `trail-core` |
| `trail-lang-*` | One language each: grammar, rules, language-server spec; implements core's `Language` port | `trail-core` |
| `trail-server` | Transports (stdio, WebSocket), sessions, wiring | all of the above |

`cargo deny` rejects any other edge between these crates. A language crate
never talks to `trail-lsp`: it describes its server as data in core's types,
and `trail-server` hands that spec to the client.

## Rules that always hold

- **Never panic.** `unwrap`, `expect`, `panic!`, indexing, `unreachable!` and
  friends are denied outside tests. Return an error instead. Each request runs
  in its own tokio task, so a panic inside a dependency fails only that request.
- **stdout carries protocol messages only.** Log with `tracing`, which writes to
  stderr. `print!` and `eprint!` are denied.
- **Errors:** `thiserror` types in library crates; `trail-server` maps them to
  protocol error codes. `anyhow` only inside `trail-server`.
- **Async:** tokio. Each language server is an actor: one task owns it and serves
  requests from a channel. Blocking work (git reads, parsing) goes to
  `spawn_blocking`.
- **Language server first.** If it fails, fall back to name matching only with the
  review marked degraded and the reason sent to the client. Never silently.
- **Tests** drive public interfaces: the server binary over stdio, or a crate's
  public API. Mock only at system boundaries. A bug fix starts with a test that
  fails without it.
- **No comments that narrate code.** Comment only non-obvious reasons.

## Design documents

- [`docs/architecture.md`](docs/architecture.md): the crates, a review end to end, paths by entry point, the runtime
- [`docs/protocol.md`](docs/protocol.md): protocol v1, the contract every client codes against
- [`docs/adr/`](docs/adr/): why the design is this way, as RFCs in the Rust RFC format. These decisions are
  settled: don't reopen one in code; write a new one from `docs/adr/0000-template.md` that supersedes it.

A change to the protocol updates `docs/protocol.md` in the same PR.

Detailed Rust conventions live in `.claude/rules/rust.md`.
