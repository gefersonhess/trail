# Local first, remote-ready

- Feature Name: `local_first_remote_ready`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none

## Summary
[summary]: #summary

The server runs on the reviewer's machine, but nothing in the protocol assumes the client and server share a filesystem. Repositories are named by a `repo` object, and file contents always travel through the protocol. While local, the WebSocket transport listens on loopback and checks `Origin` instead of using a token.

## Motivation
[motivation]: #motivation

The web UI may one day run against a server shared by a team. If requests carried local paths and clients read files from disk, moving the server would break every client at once.

Locally there is a different risk: any web page open in the reviewer's browser can try to open a WebSocket to `localhost`, so an unprotected local server could be driven by any site.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Never write a client or server feature that needs both sides to see the same disk. Ask the server for a file with `review/file` instead of opening the path.

```json
{"method": "review/open", "params": {"repo": {"path": "/home/you/work/api"}, "base": "main", "head": "feature"}}
```

`repo` is an object so that a `{"url": ...}` form can be added later without changing what existing clients send.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `repo` is a tagged object. Only `path` is supported; any other form fails with error 1002, repo kind unsupported.
- The WebSocket transport binds 127.0.0.1 only and refuses connections whose `Origin` header is not on an allowlist, with HTTP 403, before any JSON-RPC.
- No token while the server runs locally.

## Drawbacks
[drawbacks]: #drawbacks

- File contents go over the wire even when the client could read the disk.
- The `Origin` check stops web pages, not other local processes; those already run as the same user.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Plain path strings.** Simpler today; a breaking change in every client if a remote server comes.
- **Remote support now.** Cloning, fetching and credentials for private repositories are real work for a deployment nobody uses yet.
- **A token now.** Protects against local processes too, at the cost of creating, storing and handing a secret to the web UI.

## Prior art
[prior-art]: #prior-art

- Jupyter's local server uses a token by default for the same browser threat; trail accepts less protection while it runs only locally.
- Editors speak to language servers over stdio and never share more than the protocol.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- How the `Origin` allowlist is configured.

## Future possibilities
[future-possibilities]: #future-possibilities

- The `{"url": ...}` form of `repo`, with the server cloning and fetching.
- Authentication, isolation between users, and sandboxing for language servers. rust-analyzer runs build scripts and proc macros and gopls runs `go list`, so on a shared server, opening a review can run code from it.
