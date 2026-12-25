# trail

A code review tool that follows calls instead of files. `trail` is a terminal
app; behind it, the server reads a git change, finds the changed functions,
walks the call graph with each language's server, and streams review paths to
the app, and to any other client, over JSON-RPC 2.0.

Written in Go, MIT licensed. See `AGENTS.md` for the packages, the rules
they follow and the design documents.

```sh
brew install gefersonhess/tap/trail
```

If brew reports no formula, nothing has been released yet:
[build from source](docs/usage.md#install).

[`docs/usage.md`](docs/usage.md#install) covers other ways to install, the app's
screens and keys, `config.toml`, signing in to each GitHub host, and
`trail watch`.

To work on trail itself:

```sh
go run ./cmd/trail                 # the inbox of pull requests trail watch follows
go run ./cmd/trail main..feature   # review feature against main, in the repository you're in
go run ./cmd/trail watch run       # poll your hosts and fill the inbox
go run ./cmd/trail-server          # the server alone: JSON-RPC on stdin and stdout
scripts/check                      # format, lint, nilaway, race tests, govulncheck: the gate CI runs
```

The app picks its colors from `TRAIL_THEME`: `solarized-dark` (the default),
`solarized-light`, `night`, or `terminal` for the terminal's own 16 colors, or
[a theme of your own](docs/usage.md#themes). It logs to `trail.log` under
`$XDG_STATE_HOME/trail`, or `~/.local/state/trail`.

## Configuration

The server, alone or inside the app, reads its environment once, at startup.

| Variable | What it does |
| --- | --- |
| `TRAIL_LOG` | Log level: `debug`, `info` (the default), `warn` or `error`. The server logs to stderr, the app to its log file. |
| `TRAIL_GITHUB_TOKEN` | A GitHub personal access token, used only to fetch from private repositories on `github.com` over HTTPS when a client opens a review with `fetch`. Optional: public repositories and SSH remotes need none. The server removes it from its environment at startup, so nothing it starts inherits it. |

### The token's scopes

Create a fine-grained personal access token with:

| Setting | Value |
| --- | --- |
| Repository access | Only select repositories: the ones you review |
| Contents | Read-only |
| Metadata | Read-only (GitHub adds it automatically) |
| Every other permission | No access |
| Expiration | Set one |

That reads code, branches and pull request refs, and can't push, comment or
approve. A classic token needs the `repo` scope, which can read and write
every repository you can reach; use one only where a fine-grained token can't
reach the repository, such as an outside collaborator's access to an
organization's repository. [ADR 0013](docs/adr/0013-fetch-with-a-read-only-token.md)
explains the choice.
