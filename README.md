# trail server

The engine behind trail, a code review tool that follows calls instead of files.
It reads a git change, finds the changed functions, walks the call graph with
each language's server, and streams review paths to trail's clients over
JSON-RPC 2.0.

Work in progress. See `AGENTS.md` for the crates, the rules they follow and the
design documents.

```sh
scripts/check   # fmt, clippy, tests, cargo deny: the same gate CI runs
```
