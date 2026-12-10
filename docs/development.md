# Development

```sh
cd engine && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test
nvim --headless -u NONE -l test/plugin.lua   # needs a built engine and difft
nvim --headless -u NONE -l test/github.lua   # GitHub calls against fake gh scripts
```

The engine, `trail serve`, speaks JSON-RPC 2.0 over stdio, one message per line, logging to stderr. Methods: `open` (files, hunks, nodes, call edges), `impact` (paths), `file_diff` (aligned rows and changed tokens for one file), `peek` (find a function by name) and `commits`. What `open` and `impact` return is described in [design.md](design.md).

GitHub is the plugin's: `lua/trail/github.lua` runs `gh` with the reviewer's login to fetch a pull request, list them, read and reply to threads, post a comment and submit a review. `lua/trail/worktree.lua` checks the head out for `gd`. Both run their commands with `vim.system` inside a coroutine (`lua/trail/run.lua`), so the code reads in order without blocking Neovim, and both honour `TRAIL_GH` to point at a fake `gh` in tests.
