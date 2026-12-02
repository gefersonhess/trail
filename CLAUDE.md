@AGENTS.md

## Claude Code

Hooks in `.claude/settings.json` turn on the repo's git hooks when a session
starts, block pushes to `main`, run clippy after every edit to Rust code or a
manifest, and run `scripts/check` before you finish when Rust files changed.
Treat their output as part of the task: fix what they report rather than
working around it.
