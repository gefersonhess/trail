# Local first, remote-ready

The server runs on the reviewer's machine, but the protocol never assumes it shares a filesystem with the client: repositories are named by a `repo` object (only `{"path": ...}` for now, so a `{"url": ...}` variant can be added without breaking clients), and file contents always come through the protocol. While local, the WebSocket transport listens on loopback and checks `Origin` instead of using a token.

## Consequences

A remote deployment needs authentication, isolation between users and sandboxing for language servers, because rust-analyzer runs build scripts and proc macros and gopls runs `go list` on the code under review.
