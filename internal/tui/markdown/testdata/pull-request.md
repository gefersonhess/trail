## What changed

`review/peek` now ranks definitions by **distance** from the caller, and the
TUI shows them in a popup. See [ADR 0019](https://github.com/gefersonhess/trail/blob/main/docs/adr/0019-one-terminal-app.md).

- ranks same-package definitions first
- caps the search at 300 files
  - and says so when it does
- [x] tests
- [ ] docs

## Why

> Peeking took a second on large repositories, and the first result was
> often from a vendored copy.

## How it was verified

<!-- The command you ran and what it showed, at this PR's head commit. -->

```sh
scripts/check
ok  	github.com/gefersonhess/trail/internal/server	4.210s
```

| check | result |
| --- | --- |
| lint | ok |
| race | ok |

---

Closes #42, cc @someone. ~~Old approach~~ dropped.
