# JSON-RPC 2.0 over stdio and WebSocket

- Feature Name: `json_rpc_transport`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none

## Summary
[summary]: #summary

Clients talk to the server with JSON-RPC 2.0: one message per line over stdio for the plugin and the TUI, one message per text frame over WebSocket for the web UI. The server pushes progress and results as notifications.

## Motivation
[motivation]: #motivation

The impact walk can run for minutes, so the server must push progress and finished paths while the client keeps working; request and answer alone are not enough. The clients are written in Lua, Rust and the browser's JavaScript, so the protocol must be easy in all three. The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) already spoke JSON-RPC over stdio.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

A request, its answer, and a notification on the same connection:

```json
{"jsonrpc": "2.0", "id": 2, "method": "review/open", "params": {"repo": {"path": "."}, "base": "main", "head": "HEAD"}}
{"jsonrpc": "2.0", "id": 2, "result": {"review": "r1", "hunks": [], "nodes": []}}
{"jsonrpc": "2.0", "method": "review/progress", "params": {"review": "r1", "phase": "walking", "done": 40, "total": 120}}
```

Requests have an `id` and get exactly one answer. Notifications have none and get no answer.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

Everything is specified in [`docs/protocol.md`](../protocol.md): lifecycle (`initialize` first), versioning (`MAJOR.MINOR`, additive minors), cancellation with `$/cancelRequest`, notifications and error codes. Message types are defined once, in `trail-protocol`.

stdio framing is a newline after each message. JSON encoders escape newlines inside strings, so a message never contains a raw one.

## Drawbacks
[drawbacks]: #drawbacks

- Nothing checks messages against a schema on the wire.
- JSON is verbose for large reviews.
- Newline framing differs from LSP's `Content-Length` headers, so LSP libraries can't be reused as they are.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **gRPC.** A typed schema and streaming, but browsers need grpc-web and a proxy, and the Lua client needs a gRPC library.
- **HTTP with server-sent events.** Familiar on the web, awkward over stdio.
- **`Content-Length` framing, as in LSP.** Sturdier against stray output, but newline framing is simpler in Lua and stdout already carries nothing but messages.

## Prior art
[prior-art]: #prior-art

- The Language Server Protocol, the Debug Adapter Protocol and the Model Context Protocol all build on JSON-RPC 2.0, with notifications for server-initiated messages.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Generating JSON Schema from `trail-protocol`, and TypeScript types for the web UI.

## Future possibilities
[future-possibilities]: #future-possibilities

- A compact encoding for large reviews, negotiated at `initialize`, if payload size becomes a problem.
