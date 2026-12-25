# Java through jdtls, without running builds

- Feature Name: `java`
- Start Date: 2026-12-24
- RFC PR: [gefersonhess/trail#212](https://github.com/gefersonhess/trail/pull/212)
- Tracking Issue: none
- Amended by: [ADR 0034](0034-run-a-repositorys-build.md), which reads Gradle projects in the repositories a reviewer lists,
  and [ADR 0038](0038-maven-needs-run-build.md), which reads Maven projects only there too
- Amended by: [ADR 0039](0039-code-outside-methods.md), which lets a field or a block call something
- Amends: [ADR 0014](0014-always-a-language-server.md), [ADR 0015](0015-reuse-language-servers-and-cache-walks.md)

## Summary
[summary]: #summary

trail reviews Java with Eclipse's jdtls as its language server. It reads Maven
projects. It doesn't import Gradle projects, because that runs the pull
request's own build script. When jdtls can't see all of a project, the client
is told that callers may be missing.

## Motivation
[motivation]: #motivation

jdtls finds callers through interfaces, overloads, lambdas and method
references, so paths work as they do for Go. It differs from gopls and
rust-analyzer in what it does when it can't read a project: it answers that
nothing calls a method, with no error. In trail that reads as "this is an
entry point", which is wrong and looks right. Measured with jdtls 1.64:

| Project | Callers of a method that has four | jdtls says |
| --- | --- | --- |
| Maven | 4 | `OK` |
| Gradle, imported | 4, after running `build.gradle` | `OK` |
| Gradle, not imported | 0 | `OK` |

A Maven dependency that can't be downloaded does the same to every method that
takes a type from it. There, jdtls reports an error on `pom.xml`.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

A Java change in a Maven project gets paths like any other. Two things can
come with them in `review/paths`:

```json
{"notInBuild": ["java:tools/src/shop.Tool.run()"],
 "incomplete": [
   {"language": "java", "reason": "pom.xml: Missing artifact com.acme:client:jar:1"},
   {"language": "java", "reason": "no pom.xml for tools/src/shop/Tool.java"}]}
```

`incomplete` says why callers may be missing. A client shows it with the
paths.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **The spec stays data.** `core.ServerSpec` gains `InitOptions`, sent with
  `initialize`; `DataFlag`, the flag that gives the server a folder for its
  data; and `BuildFiles`, the names of the files it learns a project from
  (`pom.xml`). Go and Rust set none of them.
- **Gradle import is turned off** in `InitOptions`.
- **A changed file with no build file** in its folder or one above is in no
  path. It is listed in `notInBuild`, and `incomplete` says which build file
  is missing. When that is every changed Java file, jdtls isn't started. A
  file jdtls finds no method in, because it's outside the project's source
  folders, is listed in `notInBuild` too.
- **Errors in a build file** are the errors jdtls publishes as diagnostics for
  it. Any still there when the walk ends go in `incomplete`. That walk isn't
  cached and its server is stopped, so opening the review again tries again.
- **A new head that changes a build file** gets a fresh workspace and server.
  jdtls picks up changed dependencies, but not a module added to the parent.
- **Questions go to a server one at a time,** whichever goroutines ask them.
  When they overlap, jdtls sometimes leaves callers out without an error.
- **The data folder** is a temporary one the client removes when the server
  stops. By default jdtls leaves one per workspace in the user's cache.
- **Ids carry parameter types,** as in `java:src/main/java/shop.Store.save(User,boolean)`,
  since Java overloads methods. `Function.Name` is the id without them, so a
  method whose parameters changed is still the same method.

## Drawbacks
[drawbacks]: #drawbacks

- Gradle projects get the diff and the overview, but no paths.
- Reading a Maven project can still load code that isn't the repository's own:
  the build extensions and annotation processors its `pom.xml` names.
  rust-analyzer does the same with procedural macros, and also runs the
  repository's build scripts.
- A repository whose dependencies never resolve loads its workspace on every
  open.
- jdtls needs Java 25 to run, whatever version the project uses.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Import Gradle projects.** The callers are right, but opening a review
  would run code its author wrote, before anyone read it. A setting per
  repository could allow it later.
- **Run Gradle from the base's build files.** The base is code the team
  already accepted, but a pull request that changes the build would get wrong
  paths, and `buildSrc` and included builds make "the build files" hard to
  separate from the rest.
- **Write Eclipse project files instead of importing.** Nothing runs, but
  trail would guess at modules and their dependencies, and every type from a
  library would be unknown.
- **Fail the walk when something is missing.** Never shows a partial path, but
  one unreachable library, or one Java file in a Go repository, would leave
  the review with none.
- **jdtls's own `ProjectStatus`.** It says `OK` for a Gradle project it can't
  read, and for a missing dependency only `WARNING`, and only at startup.

`incomplete` doesn't bring back the guesses ADR 0014 removed. Every path shown
still comes from the language server.

## Prior art
[prior-art]: #prior-art

- `ServerSpec.NotInBuild` already describes a gopls habit as data, and
  `notInBuild` already lists the changes a server can't see.
- VS Code's Workspace Trust keeps a folder's own code from running until the
  reader says they trust it.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- How long a large Maven repository takes to load. Only small ones were tried.

## Future possibilities
[future-possibilities]: #future-possibilities

- A setting that lets a repository run its Gradle build.
- Lombok, whose generated methods jdtls only sees with Lombok's own agent.
