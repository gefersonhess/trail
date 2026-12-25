# Rust builds need run_build too

- Feature Name: `rust_run_build`
- Start Date: 2026-12-25
- RFC PR: [gefersonhess/trail#228](https://github.com/gefersonhess/trail/pull/228)
- Tracking Issue: none
- Amends: [ADR 0034](0034-run-a-repositorys-build.md)

## Summary
[summary]: #summary

Reviews run a Rust repository's build scripts and macros only where
`run_build` allows it, as for Gradle. Elsewhere rust-analyzer still finds
callers, except those inside macros and generated code, and the review says so.

## Motivation
[motivation]: #motivation

rust-analyzer runs a crate's `build.rs`, loads its procedural macros and runs
`cargo check`. All of it is code a pull request can change, and it ran in every
Rust review. ADR 0034 made that a choice for Gradle. A reviewer who set
`run_build = false` would expect it to cover Rust as well.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Repositories listed in `config.toml` see no change. For one that isn't listed,
or has `run_build = false`, a Rust review shows its paths and this reason:

```
macros, build scripts and .cargo/config.toml need run_build on
```

Measured on a crate where four functions call the changed one:

| Caller | With the build | Without |
| --- | --- | --- |
| A plain call | found | found |
| A call in a function with an attribute macro, as `#[tokio::main]` is | found | found |
| A call inside a procedural macro's `call!(...)` | found | missing |
| A call under a `cfg` that `build.rs` turns on | found | missing |

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Three settings go off:** `cargo.buildScripts.enable`, `procMacro.enable`
  and `checkOnSave`. The last one matters because `cargo check` runs the build
  script and the macros whatever the other two say.
- **Some files never reach the workspace** (`ServerSpec.LeaveOut`), because
  they name a program to start and settings don't stop them:

  | File | What it started |
  | --- | --- |
  | `.cargo/config.toml`, `.cargo/config` | its `rustc`, `rustc-wrapper` or `credential-provider` |
  | `rust-toolchain.toml`, `rust-toolchain` | the `rustc` under its `path` |
  | `rust-project.json`, `.rust-project.json` | the `rustc` under its `sysroot` |

  `rust-analyzer.toml` is left out too. It started nothing when tried, but its
  purpose is to change rust-analyzer's settings. Names match in any folder, and
  in every spelling a file system may take for the same name: another case, or
  on macOS a character such as `\ufb06`, which it treats as `st`.
- **`ServerSpec.Unseen`** is the reason that goes in `incomplete`, or beside
  the error when the server can't answer at all.

## Drawbacks
[drawbacks]: #drawbacks

- The reason shows in every Rust review without the build, even of a crate
  with no macros. trail can't tell which crates lose callers without running
  what it is avoiding.
- A crate that gets a private registry's address from `.cargo/config.toml` has
  no paths without the build. The review says why.
- Without its toolchain file, a crate is read with the default toolchain.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Only the settings.** Simpler, but each file in the table above still ran a
  program from the pull request.
- **Override cargo's config through the environment.** `RUSTC` and the two
  wrapper variables win over the file, but `credential-provider` has no such
  variable, and a future key would be missed.
- **Keep the safe keys of `.cargo/config.toml`.** It would save private
  registries, at the price of a list of safe keys to keep right.

## Prior art
[prior-art]: #prior-art

- ADR 0034 does this for Gradle.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Maven projects are still read whatever `run_build` says. ADR 0031 notes that
  a `pom.xml` can name build extensions and annotation processors for jdtls to
  load.

## Future possibilities
[future-possibilities]: #future-possibilities

- Telling macros of the repository's own from those of its dependencies.
