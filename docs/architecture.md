# Architecture

trail is a code review tool that follows calls instead of files. This repository
is its server: a long-running process that reads a git change, finds the changed
functions, walks the call graph with each language's server, and streams review
paths to clients over [JSON-RPC 2.0](protocol.md). The Neovim plugin, the TUI and
the web UI are clients; they draw the screens and keep their own review state.

## Packages

```mermaid
flowchart TD
  clients["Clients: TUI, Neovim plugin, web UI"] -->|JSON-RPC: stdio, WebSocket| cmd
  cmd[cmd/trail-server] --> server
  server[internal/server] --> protocol[internal/protocol]
  server --> git[internal/git]
  server --> difft[internal/difftastic]
  server --> lsp[internal/lsp]
  server --> go[internal/lang/golang]
  server --> rust[internal/lang/rust]
  server --> java[internal/lang/java]
  server --> core
  git --> core[internal/core]
  difft --> core
  lsp --> core
  go --> core
  rust --> core
  java --> core
```

Arrows point from a package to what it imports.

| Package | Owns |
| --- | --- |
| `internal/core` | The domain (reviews, hunks, nodes, edges, paths), the analysis (diffing into hunks, the impact walk, paths by entry point) and the interfaces the other packages implement. No I/O. |
| `internal/protocol` | Every request, answer, notification and error code clients see. |
| `internal/git` | Reading repositories: commits, merge bases, trees, file contents. Implements the repository interface. |
| `internal/difftastic` | Lining up a file's two versions for the side-by-side view with difftastic, which marks the syntax that changed. `internal/server` falls back to core's line diff when it can't run. |
| `internal/lsp` | One generic language-server client: starting servers, LSP framing, waiting for a workspace to load, call hierarchy, timeouts, restarts. Implements the call-finding interface. |
| `internal/lang/<language>` | One language each: tree-sitter grammar, qualified names, test-file rules, what is public, its dependency files, and its language server described as data. Satisfies the `language` interface `internal/server` defines where it uses it. |
| `internal/logging` | Carrying a logger in a `context.Context`. |
| `internal/guard` | Recovering panics. The only package that starts goroutines. |
| `internal/server` | Transports, sessions, review handles, the per-request goroutines, and wiring adapters into core. Maps errors to protocol codes. |
| `internal/team` | Several people on one machine: each one's settings, store, tokens and inbox, and what GitHub lets them open. |
| `cmd/trail-server` | Builds the server, sets up logging, and runs it on stdio. |

Go rejects import cycles. golangci-lint's `depguard` stops `internal/core` and
`internal/protocol` from importing any other trail package, and stops the
adapter packages from importing each other: only `internal/server` may use
them. `internal/guard` and `internal/logging` are small leaves any adapter may
use. A language package never imports `internal/lsp`; it fills core's
language-server spec, and the server hands that spec to the client.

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
4. While the walk runs, the client asks for `review/fileDiff`, `review/file`,
   `review/image` and `review/peek` as the reviewer moves around.
5. `review/close`, `shutdown` or the connection closing releases the review and
   cancels its work.

Paths come only from the language servers
([ADR 0014](adr/0014-always-a-language-server.md)). If one doesn't start or
stops answering, its language has no paths and `review/paths` says why, with the
other languages' paths. If they all fail, the walk sends `review/failed` with
code 1012 instead
([ADR 0033](adr/0033-a-language-fails-alone.md)). The rest of the review keeps
working.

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

- **A goroutine per request**, each with its own `context`, so a request can be
  cancelled. Every goroutine starts through `guard.Go` and every request runs
  through `guard.Call`, which recover a panic: a panic in a dependency fails
  that request (answered with -32603) and never the server.
- **Shutdown.** End of input, SIGINT or SIGTERM cancels the running requests;
  their answers are written before the process exits.
- **Actors for language servers.** One goroutine owns each language server and
  serves requests from a channel; there is one server per language and
  worktree.
- **One writer.** A single goroutine owns stdout, so answers never interleave.
  Answers go to it over an unbuffered channel: when a client stops reading,
  requests wait instead of piling up in memory.
- **Never panic.** `panic` is denied outside tests, nilaway looks for nil
  dereferences, and tests run with the race detector.
- **stdout is the protocol.** Logs go through `log/slog` to stderr.
- **Long jobs** can be cancelled, and a finished walk is cached for the
  server, across its sessions, by repository, merge base, head, language and
  `ignore` patterns
  ([ADR 0015](adr/0015-reuse-language-servers-and-cache-walks.md)).

## Where it runs

Locally, next to the reviewer's repositories, but nothing assumes the client and
server share a filesystem: repositories are named by a `repo` object, and every
file a client shows comes through the protocol. The exception is a session that
belongs to a person ([ADR 0041](adr/0041-the-terminal-app-in-pi-roam.md)): it
names pull requests, and the server clones them. The WebSocket transport listens
on loopback only and checks the `Origin` header. A remote deployment would add
authentication, isolation between users, and sandboxing for language servers,
which run the build of the code under review when a client asks for `runBuild`.

## Several people in one process

`trail sessions` runs the app for several people, for Pi Roam, whose
plugin draws each screen as a web page
([ADR 0043](adr/0043-a-page-for-pi-roam.md)):

```
stdin, stdout      one JSON object per line, marked with its screen
cmd/trail          sessions.go: an app per screen, its keys and mouse in, its page out
internal/tui       the app, with Shared and Page set
internal/team      Person: settings, store, tokens, inbox polling, access
internal/server    a session per screen, and one set of language servers
```

- **A screen** is one app. A person can have several, and they share the
  person's settings and store.
- **Nothing under `cmd/trail` knows there is a terminal.** `Person.Serve` is a
  protocol v1 session and `Person` hands out the settings, the store and
  GitHub, so a web UI needs those and not the app.
- **Access** is asked of GitHub with the person's own token by
  `Person.Commits`, before a clone or a cached path is looked at. A token is
  taken only for the hosts `-hosts` lists, and is kept in memory.
- **Files** are in `$XDG_STATE_HOME/trail/team`: `people/<person>/` has each
  one's `config.toml` and `trail.db`, and `clones/` what they share.
- **Beside a session's chat** a screen starts with `discuss`, and `discuss.go`
  passes what the person says about the review to the plugin, which gives it to
  the session's agent
  ([ADR 0042](adr/0042-discussing-a-review-in-a-roam-session.md)).

- **Pages** come from `App.Page`: boxes, rows and spans that name their style.
  `pages.go` sends the parts that changed. The state, the keys and the rules are
  the app's, so a web page and a terminal can't drift apart.
- **`follow.go`** tells what needs a person without an app, for Pi Roam's inbox.
- **`agent.go` in `internal/tui`** answers the tools of the session's agent.
- **With `-own`**, whoever runs the server has the config, store and sign-in of
  their terminal, through `team.JoinOwn`.

## Decisions

The reasons behind this shape are in [`adr/`](adr/).
