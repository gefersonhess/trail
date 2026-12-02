# One server, many clients

- Feature Name: `one_server_many_clients`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none

## Summary
[summary]: #summary

trail's analysis runs in one long-running server, `trail-server`. The Neovim plugin, the TUI and the web UI are clients: they draw, navigate and keep the reviewer's state, and ask the server for everything else. The server is rebuilt from scratch and knows nothing about any particular client.

## Motivation
[motivation]: #motivation

The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) grew around the Neovim plugin. The plugin starts it for a session, its answers are shaped for the plugin's screens, and some review logic lives in Lua, such as checking that every hunk lands in a path. A TUI and a web UI were then built against the same engine.

With three clients, any behaviour that lives in a client has to be written three times and will drift. The cases this decision serves:

- A reviewer uses the TUI on one day and the web UI on another and sees the same paths.
- A new client needs no change to the server.
- A fix to how paths are built lands once and reaches every client.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Think of `trail-server` the way you think of a language server: clients send requests, the server does the analysis and streams results, and clients render them.

When adding a feature, ask whether it is analysis or presentation:

- Working out which functions changed, how they connect, or how a path is laid out: server.
- Key bindings, folding, colours, remembering which hunks were seen: client.

If two clients would need the same logic, it belongs in the server.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

The server is the `trail-server` binary. It serves the protocol in [`docs/protocol.md`](../protocol.md) over stdio and WebSocket (see [0005](0005-json-rpc-over-stdio-and-websocket.md)). The protocol has no client-specific methods or fields; a field only one client reads is still described for all.

## Drawbacks
[drawbacks]: #drawbacks

- A rewrite costs more than evolving the first engine, and its 70 tests don't carry over as they are: they drive the old protocol.
- Every client has to move to the new protocol before the old engine can go.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Refactor the first engine in steps.** Keeps its tests green throughout, but carries its plugin-shaped protocol and its module cycles forward, and the protocol changes anyway (review handles, streaming).
- **Keep the engine inside one client.** Rules out the TUI and the web UI sharing it.

Not doing this leaves each new client to re-implement parts of the review.

## Prior art
[prior-art]: #prior-art

- The Language Server Protocol made one server per language serve every editor.
- The first engine already ran as a separate process, `trail serve`; this keeps that and removes its ties to the plugin.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- The order in which clients move to the new server, and whether the first engine keeps running alongside it meanwhile.

## Future possibilities
[future-possibilities]: #future-possibilities

- A remote server shared by a team ([0004](0004-local-first-remote-ready.md)).
- Forge features: listing pull requests, review threads, submitting reviews.
