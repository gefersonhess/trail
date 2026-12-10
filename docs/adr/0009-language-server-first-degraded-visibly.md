# Language server first, degraded visibly

- Feature Name: `language_server_first`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none
- Superseded by: [ADR 0014](0014-always-a-language-server.md)

## Summary
[summary]: #summary

Calls between functions come from each language's server. If it fails, that language falls back to matching calls by name, the review is marked degraded with the reason, and every edge records where it came from. `review/open` sends no edges at all; they arrive with the paths.

## Motivation
[motivation]: #motivation

Paths are only as good as the call graph behind them. In the [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine), matching calls by name joined unrelated changes: on chi it linked them through every `ServeHTTP` and `String` method, and it was slower there too (67 s against 38 s with the language server). Language servers also fail in ordinary ways: not installed, a workspace that won't load, a timeout. When they do, the reviewer needs to know that the paths in front of them are weaker, not discover it later.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

When gopls can't load the workspace, the client receives:

```json
{"jsonrpc": "2.0", "method": "review/degraded",
 "params": {"review": "r1", "language": "go", "reason": "gopls failed to load the workspace: ..."}}
```

and should show it, for example as a banner: "Go calls found by name only; results are limited." Paths still arrive, and each edge says how it was found:

```json
{"from": "go:api.CreateUser", "to": "go:svc.Service.Create", "source": "name_match"}
```

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- For each language in a review, the server starts or reuses its language server and waits for the workspace to load, up to a timeout.
- If starting, loading or a request fails, that language switches to name matching, and `review/degraded` is sent once with the reason.
- Edges carry `source`: `lsp` or `name_match`.
- A degraded result is cached separately and never served in place of a full one.
- `review/open` answers with hunks and nodes only; edges come with `review/paths`.

## Drawbacks
[drawbacks]: #drawbacks

- Paths wait for the language server to load, which can take minutes on a large workspace.
- Full results need the language servers installed on the reviewer's machine.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Language server only; fail the review without it.** Honest, but a missing gopls would leave nothing to review.
- **Names first, corrected by the language server.** Shows something sooner, but the first paths can be wrong and then change under the reviewer.
- **The client chooses,** as in the first engine. Pushes a decision every reviewer would make the same way into every client.

## Prior art
[prior-art]: #prior-art

- The first engine marked name-matched edges as uncertain and let clients turn the language server off.
- Editors show indexing and degraded states from their language servers rather than hiding them.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- The load timeout per language; the first engine waited up to 5 minutes.

## Future possibilities
[future-possibilities]: #future-possibilities

- Better name matching per language, so degraded reviews are less degraded.
