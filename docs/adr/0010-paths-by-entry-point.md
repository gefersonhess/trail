# Paths by entry point

- Feature Name: `paths_by_entry_point`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none

## Summary
[summary]: #summary

A path is the call tree from one entry point, a function nothing outside tests calls, down to every change it reaches, including the unchanged functions on the way. A change reached from several entry points appears in each of their paths, with progress shared per function. Entry points that reach exactly the same changes merge into one path.

## Motivation
[motivation]: #motivation

A reviewer wants to read a change the way the code runs: from a request handler or `main`, down through what it calls. The [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine) grouped changes differently: two changes shared a path when one's walk reached the other. That rule failed both ways:

- Run on a small Go service, it made `DB.Save` and `Hash`, both called by the unchanged `Service.Create`, two separate paths, because neither walk reached the other.
- Worked through by hand on an example with cascading changes, where changed functions call other changed functions, the same rule puts 8 of 9 changes into one path, read as several trees pointing back at each other.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

For a service with handlers `CreateUser`, `AdminCreateUser` and `UpdateUser` and a background `SyncJob`:

```text
CreateUser, AdminCreateUser          2/7
CreateUser
└ Service.Create            changed
  ├ validateEmail           changed
  ├ hashPassword            changed
  │ └ bcryptCost            changed
  ├ Store.Save              reviewed
  │ └ buildInsert           reviewed
  └ audit.Log               changed

UpdateUser                           2/5
SyncJob                              2/2 done
```

`CreateUser` and `AdminCreateUser` reach the same seven changes, so they share a path. `SyncJob` only reaches `Store.Save` and `buildInsert`, which were reviewed in the first path, so it is already done.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Entry point**: a function with no callers outside test files, as reported by the language server. Handlers registered through a router are never called directly, so they are entry points.
- For each entry point, the walk collects every changed function it reaches through calls, and the unchanged functions on the way.
- Rows follow each function's callees in the order its body calls them; a function reached from several callers appears under each.
- Entry points with identical sets of changes merge into one path.
- A path's `changes` are its steps. Progress is per function, so a path counts changes reviewed in other paths.
- Size and time limits apply per walk; a path cut short is marked `truncated`.

## Drawbacks
[drawbacks]: #drawbacks

- Shared changes repeat across paths, which the reviewer may notice even though progress is shared.
- A small program with a single `main` gets one path covering everything.
- Functions reached only through reflection or generated code look like entry points.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Join when one change's walk reaches another** (the first engine). Splits siblings, merges cascades.
- **Join changes that share any unchanged caller.** Everything joins at `main`.
- **Join when the shared caller is within N calls.** Tunable but arbitrary, and still not organised around how the code runs.

## Prior art
[prior-art]: #prior-art

- The first engine's decision log, which records how its grouping rules evolved.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- How many paths one change may appear in before clients group them ("28 handlers reach `Store.Save`").
- Per-language rules for entry points hidden by reflection or code generation.

## Future possibilities
[future-possibilities]: #future-possibilities

- Paths proposed by an AI reviewer, built on top of this graph rather than replacing it.
