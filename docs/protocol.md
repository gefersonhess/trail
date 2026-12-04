# Protocol v1

JSON-RPC 2.0 between the trail server and its clients. A client opens a review
and gets a handle back at once; the diff arrives in the answer, and paths stream
in as notifications while the impact walk runs. Everything a client shows comes
through the protocol, file contents included.

Message types are defined in `internal/protocol`; this document and that package must
agree.

## A review session

```mermaid
sequenceDiagram
  participant C as Client
  participant S as trail server
  C->>S: initialize
  S-->>C: languages: go ready, rust ready
  C->>S: review/open: repo, base, head
  S-->>C: review r1, hunks, nodes
  S--)C: review/progress: walking 40 of 120
  C->>S: review/fileDiff: r1, path
  S-->>C: rows and changed tokens
  S--)C: review/paths: 2 paths
  S--)C: review/paths: 1 path, final
  C->>S: review/close: r1
  S-->>C: null
```

## Transport and lifecycle

- **stdio**: one JSON message per line. The plugin and TUI start the server as a
  child process; closing stdin ends the session.
- **WebSocket**: one JSON message per text frame. The server listens on
  127.0.0.1 only and accepts a connection only if its `Origin` header is on an
  allowlist, because any web page in a browser can try to reach `localhost`. No
  token while the server runs locally; a remote deployment adds one.
- **initialize first**: the client's first request is `initialize`. Anything
  else before it fails with -32002. The server answers `initialize` before it
  reads the next message, and a session initializes once: a second
  `initialize` fails with -32600. A failed `initialize` can be retried.
- **Versioning**: `protocolVersion` is `MAJOR.MINOR`. A minor version only adds
  optional fields, methods and notifications, and clients ignore fields they
  don't know. A different major version is refused at `initialize`.
- **Cancellation**: `$/cancelRequest` with the request's id, as in LSP. The
  cancelled request answers -32800.
- **Ending**: `shutdown`, or the connection closing, releases every review the
  session opened.

## Methods

All requests go from client to server. After `initialize`, every method about a
review passes its `review` id.

| Method | Params | Result |
| --- | --- | --- |
| `initialize` | `protocolVersion`, `client` (name, version) | `protocolVersion`, `server` (name, version), `languages`: each with its id and its language server's state (`ready`, `missing`, `failed` with a message) |
| `shutdown` | none | `null`; the session's reviews are released |
| `review/open` | `repo` (`{"path": "..."}`), `base`, `head`, optional `languages` (narrow to these) and `ignore` patterns | `review` id, `commits` (base, head, merge base), `files`, `hunks`, `nodes`, `ignored`. Answers as soon as the diff is read; paths follow as notifications. Edges come only from the language server. |
| `review/close` | `review` | `null`; cancels the review's running work |
| `review/fileDiff` | `review`, `path` | Both versions lined up row by row, changed tokens marked, and the engine that produced it (difftastic or line diff) |
| `review/file` | `review`, `side` (`base` or `head`), `path`, optional line range | The text |
| `review/peek` | `review`, `side`, `name`, optional `qualifier`, `fromPath` | Matching definitions, ranked, each with path, range and text |
| `review/commits` | `review` | The commits between base and head. Reviewing a range of them means opening a new review. |

A session holds at most a configured number of open reviews, 100 by default.
New commits on the branch mean closing the review and opening a new one; stable
hunk ids let a client carry its progress across.

## Notifications

After `review/open` answers, the server pushes these to the client that opened
the review. None expects an answer.

| Notification | Carries | Sent when |
| --- | --- | --- |
| `review/progress` | `review`, `phase` (loading the language server, walking), `language`, counts done and total | While the impact walk runs, a few times a second at most |
| `review/paths` | `review`, the `nodes` these paths introduce, a batch of finished `paths`, `final` | As paths finish; `final: true` on the last batch, which may be empty |
| `review/degraded` | `review`, `language`, `reason` | A language server failed and that language fell back to name matching. Clients must show it. |
| `review/failed` | `review`, `error` | The analysis stopped after `review/open` answered. The diff stays usable; no more paths come. |

A cached review sends its paths as one `final` batch right after `review/open`
answers.

## Path shape

```json
{
  "review": "r1",
  "final": false,
  "nodes": [
    {"id": "go:api.CreateUser", "short": "CreateUser", "package": "api",
     "status": "context", "path": "api/users.go", "lines": [12, 40]}
  ],
  "paths": [
    {
      "id": "p1",
      "entries": ["go:api.CreateUser", "go:api.AdminCreateUser"],
      "changes": ["go:svc.Service.Create", "go:store.DB.Save"],
      "rows": [
        {"node": "go:api.CreateUser", "depth": 0},
        {"node": "go:svc.Service.Create", "depth": 1},
        {"node": "go:store.DB.Save", "depth": 2}
      ],
      "edges": [
        {"from": "go:api.CreateUser", "to": "go:svc.Service.Create", "source": "lsp"},
        {"from": "go:svc.Service.Create", "to": "go:store.DB.Save", "source": "lsp",
         "via": "go:svc.Store.Save"}
      ],
      "truncated": false
    }
  ]
}
```

- **Node ids** are the language plus the qualified name, for every node, changed
  or not, so the same function always has the same id.
- **Nodes are sent once per review.** `review/open` sends the changed ones; each
  batch adds the unchanged nodes its paths introduce. Clients keep one table,
  keyed by id.
- **Rows** are the tree in display order. Depth 0 is an entry point; a node may
  appear in several rows when several callers reach it.
- **`changes`** are the path's changed nodes in row order: its steps.
- **`edges`** has one entry per call. A row's edge runs from the nearest row
  above it with depth one less. `source` is `lsp`, or `name_match` in a degraded
  review; `via` names the interface or trait the call goes through.
- **`truncated`** is true when a size or time limit cut the walk short.

## Errors

Standard codes keep their JSON-RPC and LSP meanings; trail's own start at 1000.
Every error has a message a client can show, and details in `data`.

| Code | Name | When |
| --- | --- | --- |
| -32700 | Parse error | A message isn't JSON |
| -32600 | Invalid request | JSON, but not a JSON-RPC request; or a second `initialize` |
| -32601 | Method not found | Unknown method |
| -32602 | Invalid params | Params don't match the method |
| -32603 | Internal error | A bug, including a panic caught in a dependency |
| -32002 | Not initialized | Any request before `initialize` |
| -32800 | Cancelled | The client cancelled the request |
| 1001 | Repo not found | The path doesn't exist or isn't a git repository |
| 1002 | Repo kind unsupported | A `repo` variant this server can't handle, such as a URL |
| 1003 | Commit not found | `base` or `head` doesn't resolve |
| 1004 | Review not found | An unknown or closed `review` id |
| 1005 | Version mismatch | A different major `protocolVersion` at `initialize` |
| 1006 | Too many reviews | The session already holds the maximum number of open reviews |

A WebSocket connection from an origin not on the allowlist is refused before any
JSON-RPC, with HTTP 403.

## Not in v1

- Forge features (listing pull requests, review threads, posting comments,
  submitting reviews). Until then a client resolves a pull request to its base
  and head itself.
- Generated types for clients: JSON Schema from `internal/protocol`, and TypeScript
  for the web UI.
