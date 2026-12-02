@AGENTS.md

## Claude Code

Hooks in `.claude/settings.json` run clippy after every edit to Rust code or a
manifest, and `scripts/check` before you finish when Rust files changed. Treat
their output as part of the task: fix what they report rather than working
around it.
