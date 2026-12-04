@AGENTS.md

## Claude Code

Hooks in `.claude/settings.json` turn on the repo's git hooks when a session
starts, block pushes to `main`, run golangci-lint after every edit to Go code,
`go.mod` or `.golangci.yml`, and run `scripts/check` before you finish when Go
files changed.
Treat their output as part of the task: fix what they report rather than
working around it.
