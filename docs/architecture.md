# Architecture

trail is a code review tool that follows calls instead of files. This repository
is its server: a long-running process that reads a git change, finds the changed
functions, walks the call graph with each language's server, and streams review
paths to clients over [JSON-RPC 2.0](protocol.md). The Neovim plugin, the TUI and
the web UI are clients; they draw the screens and keep their own review state.

## Crates

```mermaid
flowchart TD
  clients["Clients: TUI, Neovim plugin, web UI"] -->|JSON-RPC: stdio, WebSocket| server
  server[trail-server] --> protocol[trail-protocol]
  server --> git[trail-git]
  server --> lsp[trail-lsp]
  server --> go[trail-lang-go]
  server --> rust[trail-lang-rust]
  server --> core
  git --> core[trail-core]
  lsp --> core
  go --> core
  rust --> core
```

Arrows point from a crate to what it depends on.

| Crate | Owns |
| --- | --- |
| `trail-core` | The domain (reviews, hunks, nodes, edges, paths), the analysis (diffing into hunks, the impact walk, paths by entry point) and the ports the other crates implement. No I/O. |
| `trail-protocol` | Every request, answer, notification and error code clients see. |
| `trail-git` | Reading repositories: commits, merge bases, trees, file contents. Implements the repository port. |
| `trail-lsp` | One generic language-server client: starting servers, LSP framing, waiting for a workspace to load, call hierarchy, timeouts, restarts. Implements the call-finding port. |
| `trail-lang-*` | One language each: tree-sitter grammar and queries, qualified names, test-file rules, and its language server described as data. Implements the `Language` port. |
| `trail-server` | Transports, sessions, review handles, the per-request tasks, and wiring adapters into core. Maps errors to protocol codes. |

The compiler stops `trail-core` from reaching up. `cargo deny` stops the adapter
crates from depending on each other: only `trail-server` may use them. A language
crate never talks to `trail-lsp`; it fills core's language-server spec, and the
server hands that spec to the client.

## A review, end to end

1. The client sends `initialize` and learns which languages this build supports
   and whether each one's language server is available.
2. `review/open` names the repo and two commits. The server reads the merge base,
   diffs the trees into hunks, finds the changed functions with each file's
   language, and answers with the review handle, files, hunks and nodes.
3. The impact walk starts in the background. For each changed function it asks
   the language server for callers up to the entry points and for callees down
   from it, then lays the result out as paths by entry point. Paths stream to the
   client as `review/paths` notifications, with `review/progress` along the way.
4. While the walk runs, the client asks for `review/fileDiff`, `review/file` and
   `review/peek` as the reviewer moves around.
5. `review/close`, `shutdown` or the connection closing releases the review and
   cancels its work.

If a language server fails, that language falls back to matching calls by name.
The server sends `review/degraded` with the reason, and every edge carries its
source, so a degraded result can never pass for a full one.

## Paths by entry point

A path is the call tree from one entry point down to every change it reaches,
including the unchanged functions on the way. An entry point is a function
nothing outside test files calls: `main`, an HTTP handler, a background job.

- A change reached from several entry points appears in each of their paths.
  Progress is per function, so reviewing it once marks it done everywhere.
- Entry points that reach exactly the same changes merge into one path.
- When one change is reached from very many entry points, the client groups
  those paths rather than listing each.

## Runtime

- **tokio.** Each request runs in its own task, so a panic in a dependency fails
  that request (answered with -32603) and never the server.
- **Actors for language servers.** One task owns each language server and serves
  requests from a channel; there is one server per language and worktree.
- **Blocking work** (git reads, tree-sitter parsing, diffing) runs in
  `spawn_blocking`.
- **Never panic.** Every way our code can panic is denied by lint outside tests.
- **stdout is the protocol.** Logs go through `tracing` to stderr.
- **Long jobs** can be cancelled, stream their results, and are cached by repo,
  base and head, together with the engine version and the options in effect.

## Where it runs

Locally, next to the reviewer's repositories, but nothing assumes the client and
server share a filesystem: repositories are named by a `repo` object, and every
file a client shows comes through the protocol. The WebSocket transport listens
on loopback only and checks the `Origin` header. A remote deployment would add
authentication, isolation between users, and sandboxing for language servers,
which run build scripts and proc macros from the code under review.

## Decisions

The reasons behind this shape are in [`adr/`](adr/).
