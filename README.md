# trail server

The engine behind trail, a code review tool that follows calls instead of files.
It reads a git change, finds the changed functions, walks the call graph with
each language's server, and streams review paths to trail's clients over
JSON-RPC 2.0.

Work in progress, written in Go. See `AGENTS.md` for the packages, the rules
they follow and the design documents.

```sh
go run ./cmd/trail-server   # speaks JSON-RPC on stdin and stdout
scripts/check               # format, lint, nilaway, race tests, govulncheck: the gate CI runs
```
