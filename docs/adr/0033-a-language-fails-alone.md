# A language server's failure costs only its language's paths

- Feature Name: `a_language_fails_alone`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#225](https://github.com/gefersonhess/trail/pull/225)
- Tracking Issue: none
- Amends: [ADR 0014](0014-always-a-language-server.md)

## Summary
[summary]: #summary

When one language's server doesn't start or stops answering, the review still
gets the other languages' paths, and `review/paths` names the language that has
none and why. `review/failed` is left for when every changed language failed.

## Motivation
[motivation]: #motivation

ADR 0014 fails the whole walk when a language server fails. With one language in
a pull request that is the same thing. With two, a missing jdtls threw away Go
paths that gopls had already found, and Java made that likely: a reviewer who
works in Go may not have jdtls at all.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

A pull request that changes Go and Java, on a machine without jdtls, gets:

```json
{"review": "r1", "final": true, "paths": ["the Go paths"],
 "failed": [{"language": "java",
   "reason": "language server didn't start: finding language server: exec: \"jdtls\": executable file not found in $PATH"}]}
```

A client has to keep that in view for as long as it shows the paths. They look
like the whole change, and a reviewer who misses the reason would take the Java
part as reaching nothing. The app says it in the corner and in red above the
paths, and doesn't measure the pull request's size.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- Only a language server's failure is kept to its language. Anything else that
  goes wrong, such as an export that fails, still stops the walk with -32603.
- With every changed language failed, the client gets `review/failed` with code
  1012 as before, now with each one's reason.
- A failed language isn't cached, and its server is stopped. Opening the review
  again takes the others from the cache and tries that one again.
- `failed` is apart from `incomplete` (ADR 0031): there, paths came and may lack
  callers. Here none came.

## Drawbacks
[drawbacks]: #drawbacks

- A client that doesn't know `failed` shows some languages' paths without saying
  that others are missing. The app is the only client today.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Keep failing the whole review.** Nobody mistakes part of a change for all of
  it, but the reviewer loses paths that are right, over a language they may not
  even be reviewing.
- **Put it in `incomplete`.** No new field, but a client couldn't tell "some
  callers may be missing" from "nothing was looked for", and measuring a size
  needs to.
- **One `review/failed` per language,** beside `review/paths`. Clients take
  `review/failed` as the end of the walk.

## Prior art
[prior-art]: #prior-art

Editors run a server for each language, and one that is missing doesn't affect
the others.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

Sending each language's paths as its walk ends, so a slow server doesn't hold
back the others.
