# JSON-RPC 2.0 over stdio and WebSocket

Clients talk to the server with JSON-RPC 2.0: newline-delimited over stdio for the plugin and TUI, one message per frame over WebSocket for the web UI. It is two-way, so the server can push progress and paths as notifications, it is what trail already spoke, and it follows the same model as LSP.

## Considered options

- gRPC: a typed schema and streaming, but browsers need grpc-web and a proxy, and Lua clients need a library.
- HTTP with server-sent events: familiar for the web, awkward over stdio.
