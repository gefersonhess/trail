# Run a repository's build when the reviewer allows it

- Feature Name: `run_build`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#224](https://github.com/gefersonhess/trail/pull/224)
- Tracking Issue: [#219](https://github.com/gefersonhess/trail/issues/219)
- Amends: [ADR 0031](0031-java-through-jdtls.md)

## Summary
[summary]: #summary

`run_build = true` on a repository in `config.toml` lets reviews of it run its
own build. Java changes in a Gradle project then get paths. It is off by
default, and turning it on means that opening a pull request runs its author's
code on your machine.

## Motivation
[motivation]: #motivation

jdtls learns a Gradle project's modules and libraries by running its build
script. A pull request can change that script, so ADR 0031 left Gradle out,
and reviews of Gradle projects have no paths. For a repository where everyone
who can open a pull request is already trusted to run code, such as a team's
own, that protects little and costs the main thing trail does.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

```toml
[[host.repo]]
name = "accounts/api"
run_build = true
```

- It counts for a pull request opened or measured from the inbox, one opened
  from the command line, and a local range such as `main..feature`, whose
  repository is found through `origin`.
- `trail watch` never runs a build. One runs only after you open or measure a
  review.
- Leave it off for a public repository, where anyone can open a pull request.

Without it, a review of a Gradle project says
`build.gradle is only read with run_build on`.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **What runs.** The build script of the review's head, with its plugins and
  `buildSrc`, using the Gradle its wrapper names, which is downloaded if it
  isn't there. All of it runs as you, with your files, your network and trail's
  environment. trail takes its own GitHub tokens out of that environment, but a
  script can read whatever else you can.
- **Protocol.** `review/open` takes `runBuild`, false when absent. The server
  knows nothing of `config.toml`; each client asks its own reader.
- **The language decides.** `core.ServerSpec.RunBuild` is the server to use
  instead where builds may run. Java sets it. Go and Rust don't, and ignore
  `runBuild`.
- **Servers and cached walks are kept apart** by `runBuild`, so a review that
  may not run the build never gets a server that does.
- **A project the server didn't read.** jdtls reports no error when it can't
  get the project's Gradle. The client asks it which projects it read
  (`ServerSpec.ListProjects`). A changed file in none of them goes in
  `notInBuild`, with the reason in `incomplete`, and the walk isn't cached.
  Maven projects are checked too.
- **A build script that fails** is reported by jdtls on the project's folder,
  not on a file, so errors there count as well, unless a build file in the
  folder has one of its own.
- **A new head that changes the build** gets a fresh server: any `.gradle` or
  `.gradle.kts` file, `gradle.properties`, the wrapper's properties or a
  version catalog (`ServerSpec.ReloadFiles`).
- **The Gradle daemon** outlives jdtls, for three hours by default. trail asks
  for 20 seconds.

## Drawbacks
[drawbacks]: #drawbacks

- It is a switch that lets other people's code run, and nothing contains that
  code. The setting's documentation says so.
- The first review of a project waits for Gradle to be downloaded and to run.
- With a Gradle build at the repository's root, jdtls doesn't read Maven
  projects in the folders below it. Their files are listed as not in the build.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **One switch for every repository.** Shorter to set, but it would also cover
  the public ones.
- **Ask on each pull request.** You would be asked before reading the change,
  which is when you know least about it, and soon always say yes.
- **Only when the pull request leaves the build files alone.** A build can run
  any file in the repository, so an unchanged `build.gradle` proves nothing.
- **Run the build in a container.** It would contain the script, but trail
  would need a container runtime on every machine, and private registries
  would need their credentials passed in.

## Prior art
[prior-art]: #prior-art

- VS Code's Workspace Trust asks before a folder's own code can run.
- `discussions` (ADR 0026) is a setting per repository that is off by default.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- rust-analyzer runs build scripts and procedural macros in every Rust review
  (ADR 0031's drawbacks). Whether `run_build` should decide that too is a
  separate change, since it would take paths away from reviews that have them.
- How long a large Gradle build takes. Only small ones were tried.

## Future possibilities
[future-possibilities]: #future-possibilities

- Reading a Gradle version catalog for the list of changed dependencies, which
  needs no build.
