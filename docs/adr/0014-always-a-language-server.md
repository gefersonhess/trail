# Always a language server

- Feature Name: `always_a_language_server`
- Start Date: 2026-12-10
- RFC PR: [gefersonhess/trail-server#31](https://github.com/gefersonhess/trail-server/pull/31)
- Tracking Issue: none
- Supersedes: [ADR 0009](0009-language-server-first-degraded-visibly.md)
- Amended by: [ADR 0039](0039-code-outside-methods.md), which lets a field or a block call something

## Summary
[summary]: #summary

What reaches a change comes from the language's server and nothing else. The
fallback to matching calls by name is gone, along with `review/degraded` and
each edge's `source`. When the language server doesn't start or stops
answering, the walk sends `review/failed` with code 1012 and the reason; the
rest of the review (files, hunks, nodes, file diffs, peek) keeps working.

## Motivation
[motivation]: #motivation

ADR 0009 kept name matching so a review without gopls still had paths. In
practice it costs more than it gives:

- **Every way of reaching a change needs two versions.** Calls had a
  tree-sitter call-site parser and a name index beside the language server.
  The next steps are uses of types and constants, calls through interfaces,
  and Rust. Each would need a name-based version as well, and the one for
  interfaces can't work at all: a name doesn't say which implementations a
  call through an interface can reach.
- **A degraded path is a guess presented as a path.** On chi, name matching
  linked unrelated changes through every `ServeHTTP` and `String` method
  (ADR 0009's motivation). A reviewer who misses the banner reads those links
  as real.
- **The fallback was mostly exercised by tests.** The plugin's tests turn the
  language server off for speed; reviewers run with gopls installed.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

With gopls installed, nothing changes for a client, except that edges say
what they are instead of where they came from:

```json
{"from": "go:store.Store.Save", "to": "go:store.User", "kind": "use", "lines": [12]}
```

`kind` is `call` for a call into a function or method, and `use` for a
function mentioning a changed type, constant or variable, which the language
server's references find.

Without gopls, the client gets no paths and is told why:

```json
{"jsonrpc": "2.0", "method": "review/failed",
 "params": {"review": "r1", "error": {"code": 1012,
   "message": "the impact walk stopped: walking go: language server didn't start: ..."}}}
```

and should say so, for example "Paths need gopls: exec: \"gopls\": executable
file not found in $PATH". The diff can still be reviewed file by file.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- For a function or method, the walk asks for incoming calls
  (`callHierarchy/incomingCalls`); for a type, constant or variable, for
  references (`textDocument/references`, without the declaration). Each
  answer's line is mapped to the function or method declared around it. A
  reference outside any function, such as in another type or a package-level
  var, reaches no code that runs and is left out.
- Edges carry `kind`: `call` or `use`. `source` is removed.
- A language server that doesn't start, or that fails a request, fails the
  walk: `review/failed` with code 1012 (`LanguageServerFailed`). Any other
  failure stays -32603.
- `review/degraded` is removed. The `languageServer` option proposed in #29
  is not added.

## Drawbacks
[drawbacks]: #drawbacks

- No paths at all without a working language server, for a language that has
  none installed or a workspace that won't load in five minutes.
- Paths still wait for the workspace to load, with nothing quicker to show
  meanwhile.
- The plugin's tests need gopls, and get slower.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Keep the fallback (ADR 0009).** Rejected for the cost above: two versions
  of every feature, one of them unable to handle interfaces.
- **Keep name matching only as a quick first answer,** corrected when the
  language server is ready. ADR 0009 already rejected paths that change under
  the reviewer.
- **Use the language server for declarations too** (`documentSymbol`) and drop
  tree-sitter. Not possible: changed nodes need the base version of each file
  as well, and the language server only sees the head.

## Prior art
[prior-art]: #prior-art

- Editors don't guess references when their language server is down; they
  show that it is.
- The first engine's name matching is ADR 0009's evidence of how far a guess
  goes wrong.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether a client should be able to ask for paths again after the user
  installs or fixes the language server, without reopening the review.

## Future possibilities
[future-possibilities]: #future-possibilities

- Calls through interfaces from `textDocument/implementation`, filling `via`.
- Reusing one language server across reviews of the same repository, so the
  wait for a workspace is paid once.
