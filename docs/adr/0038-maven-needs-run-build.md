# Maven projects need run_build too

- Feature Name: `maven_run_build`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#0000](https://github.com/gefersonhess/trail/pull/0000)
- Tracking Issue: none
- Amends: [ADR 0031](0031-java-through-jdtls.md), [ADR 0034](0034-run-a-repositorys-build.md)

## Summary
[summary]: #summary

jdtls starts only in reviews that may run the repository's build. Without
`run_build`, a Maven project gets no Java paths, as a Gradle one doesn't.

## Motivation
[motivation]: #motivation

ADR 0031 noted that jdtls loads the build extensions and annotation processors a
`pom.xml` names. That is code from the pull request. A pull request can add a
small jar and a dependency with `<scope>system</scope>` whose `systemPath` points
at it. Opening that review ran the jar's annotation processor, with `run_build`
off and nothing published or downloaded.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Repositories listed in `config.toml` see no change. For one that isn't listed,
or has `run_build = false`, the changed Java files are under *not in this build*,
with this reason:

```
pom.xml is only read with run_build on
```

The diff, the changed functions and peek still work.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- Java's `ServerSpec` has no `Command`, only a `RunBuild` server. A language
  like that has every changed file reported and starts nothing.
- A file with no build file above it says so either way, since `run_build`
  wouldn't help it.

## Drawbacks
[drawbacks]: #drawbacks

- A Maven repository that isn't in `config.toml` loses the paths it had, local
  ranges in it included. Listing it brings them back.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Turn annotation processing off in jdtls.** It stops this jar, but not a build
  extension, and the next way in would need its own setting.
- **Give jdtls a cleaned `pom.xml`.** Parents, profiles and `.mvn` can bring the
  same things in, so it means rewriting Maven's model and keeping up with it.
- **Leave it and warn.** `run_build = false` would mean one thing for Gradle and
  Rust and another for Maven, and the difference is what gets someone hurt.

## Prior art
[prior-art]: #prior-art

- ADR 0034 does this for Gradle, and ADR 0035 for Rust.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

None.

## Future possibilities
[future-possibilities]: #future-possibilities

- Finding callers in Java without reading the project, where the build may not
  run.
