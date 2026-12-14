# Projections are computed by the server

- Feature Name: `projections`
- Start Date: 2026-12-12
- RFC PR: [gefersonhess/trail#83](https://github.com/gefersonhess/trail/pull/83)
- Tracking Issue: [gefersonhess/trail#72](https://github.com/gefersonhess/trail/issues/72)

## Summary
[summary]: #summary

A projection is a deterministic view of what a change does to one aspect of
the system: its public API, its dependencies, its schema. The server computes
projections, one extractor per kind and language, by extracting the aspect at
the merge base and at the head and comparing the two. `review/projections`
returns them. Clients only draw them, and the AI only narrates them.

## Motivation
[motivation]: #motivation

A reviewer opening a pull request days later wants to know what it changes in
the system before reading a line: does it break a public function, add a
dependency, change the schema? GitHub Next's Projections showed that this is
best answered by deterministic extractors, not by a model guessing from the
diff: an extractor's answer can be trusted and checked, and the same change
always gives the same answer.

The answer needs the repository and each language's parser, which the server
has and clients don't.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

After `review/open`, a client asks:

```json
{"jsonrpc": "2.0", "id": 3, "method": "review/projections", "params": {"review": "r1"}}
```

and gets each kind with its entries:

```json
{"kinds": [{"kind": "api", "entries": [
  {"change": "changed", "subject": "NewUser", "detail": "func NewUser(name, email string) User",
   "breaking": true, "path": "users/user.go", "line": 12}]}]}
```

The resume card draws them beside the change graph; the AI's overview is told
them and asked to explain, never to find new ones.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **Three parts, as in Projections.** Extract each side, compare, render. The
  server does the first two; the client renders.
- **Public API (`api`).** A declaration is public as its language says: a Go
  name starting with a capital letter (a method also needs an exported
  receiver type), Rust's `pub`. Its signature is its declaration's text up to
  the body. A public declaration added is `added`; removed, `removed` and
  breaking; with a different signature, `changed` and breaking. A body-only
  change is not an API change.
- **Dependencies (`dependencies`).** The module files (`go.mod`'s require
  lines, `Cargo.toml`'s dependency tables) compared base to head: `added`,
  `removed`, `changed` with both versions.
- **Repository projections.** A repository can add its own kinds as commands
  printing JSON in the entry shape, run on each side's export, only in
  repositories the reviewer trusts, and only the base's command, since running
  a pull request's command runs its author's code. This comes later
  ([gefersonhess/trail#47](https://github.com/gefersonhess/trail/issues/47)).
- **Cost.** Projections read only the review's changed files and module files,
  so they answer as fast as `review/open`.

## Drawbacks
[drawbacks]: #drawbacks

- A text signature can call a formatting change a signature change. It errs
  toward showing too much, which a reviewer can dismiss at a glance.
- Each language needs its own extractor for each kind.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **The AI finds the API changes.** Fast to build, but a reviewer can't trust a
  list that may miss a breaking change or invent one.
- **The client extracts.** Every client would need parsers and git access, and
  a remote client has neither (ADR 0004).

## Prior art
[prior-art]: #prior-art

- GitHub Next's Projections: extractors, comparators and renderers.
- `apidiff` and `cargo-semver-checks` compare a package's API precisely; they
  are candidates for a more exact Go and Rust extractor later.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Whether `apidiff` should replace the text signature for Go.

## Future possibilities
[future-possibilities]: #future-possibilities

- A schema kind for SQL migrations.
- Configuration and CI changes as kinds.
