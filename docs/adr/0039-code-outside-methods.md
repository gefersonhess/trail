# Code outside methods can be a caller

- Feature Name: `code_outside_methods`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#236](https://github.com/gefersonhess/trail/pull/236)
- Tracking Issue: [#220](https://github.com/gefersonhess/trail/issues/220)
- Amends: [ADR 0014](0014-always-a-language-server.md), [ADR 0024](0024-changed-types-are-steps-after-the-tree.md), [ADR 0031](0031-java-through-jdtls.md)

## Summary
[summary]: #summary

A Java field whose value calls a method, and a `static { }` or `{ }` block that
does, are callers in the paths. A block is also a change to review.

## Motivation
[motivation]: #motivation

Only methods could be callers, so trail dropped these without a word:

```java
private final Handler onSave = name -> service.create(name);
static { registry.load(); }
```

`service.create` looked like it had one caller fewer, or none. A change inside
a block wasn't in the review's list of changes either.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```
◇ Wiring.save
└◇ Wiring.onSave
 └○ Service.create
```

- **A field that holds code**, as a lambda, a method reference or an anonymous
  class, is called by what uses the field.
- **Any other field value, and a block,** starts a path. It runs when the class
  loads or an object is made, and nothing in the program calls it.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `core.Function.Runs` says when a declaration's code runs: `RunsWhenCalled`,
  `RunsWhenUsed` or `RunsOnItsOwn`. Java sets it from the syntax. An enum
  constant is a field here, with its arguments or its body as the value.
- jdtls reports the call's file and line. The finder maps them to the
  declaration around them: methods, as before, and now anything whose `Runs` isn't
  `RunsWhenCalled`.
- The finder doesn't ask what uses a `RunsOnItsOwn` field, unless the field
  itself changed. What reads `store` in `Store store = new Store()` doesn't call
  the constructor.
- A block is a `method` in the protocol, `A.static {}` or `A.{}`, with the id
  `java:a.A.static{}`. The second one of a type ends in `2`, and so on.
- The app's tree shows a type, constant or variable when it calls something on
  the path. The rest stay after the tree, as in ADR 0024.
- A type mentioned in a field is still not a use.

## Drawbacks
[drawbacks]: #drawbacks

- A block added before another takes its number, so both show as changed.
- `Store s = make(x -> load(x))` counts as holding code, though `make` runs once.
  What uses `s` is then on the path to `make`.
- A field used only in another field's value starts a path.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Always climb to what uses the field.** A changed constructor would then
  have every method that touches the object above it.
- **Never climb.** The path to a lambda would start at the field, and hide the
  handler that runs it.

## Prior art
[prior-art]: #prior-art

- An IDE's call hierarchy lists the field or the block, and stops there.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

- Go's package-level variables and Rust's statics can hold code too. They only
  need to set `Runs`.
