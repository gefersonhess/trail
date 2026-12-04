# Languages are compiled in

- Feature Name: `languages_compiled_in`
- Start Date: 2026-12-02
- RFC PR: [gefersonhess/trail-server#2](https://github.com/gefersonhess/trail-server/pull/2)
- Tracking Issue: none
- Mechanism replaced by: [0012](0012-write-the-server-in-go.md), with build tags instead of cargo features

## Summary
[summary]: #summary

Each language is a crate that implements core's `Language` port and is selected at build time with a cargo feature. The server detects each file's language from its path, and clients can narrow the set. Every language server is driven by the one generic client in `trail-lsp`, with each language describing its server as data.

## Motivation
[motivation]: #motivation

trail starts with Go and Rust and will add more. Each language has its own rules: what a test file is, how qualified names are built, which language server to start and how it behaves. In the [first engine](https://github.com/gefersonhess/trail/tree/f436104/engine), those rules leaked into shared code as checks like `if language == "rust"` in `impact.rs`, while its language-server client differed between languages only in the command it ran.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

Adding a language means a new `trail-lang-<language>` crate that implements `Language`:

- which paths it claims, and which of them are tests;
- how to parse a file with tree-sitter and find its functions and calls;
- how to build a function's qualified name;
- its language server as data: command, arguments, settings, how to tell it finished loading, and any quirks to work around.

Shared code never asks which language it is handling; it asks the `Language` for the answer.

At `initialize`, the server reports the languages it was built with and whether each one's language server is available. A client can send `languages` with `review/open` to analyse only some of them.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- `Language` and the language-server spec are defined in `trail-core`. Language crates depend on core only ([0002](0002-ports-and-adapters-in-seven-crates.md)).
- `trail-server` enables each language through a cargo feature and registers it at startup.
- Each file's language comes from its path, by asking each registered `Language`.
- `trail-lsp` starts and drives a language server from its spec alone.

## Drawbacks
[drawbacks]: #drawbacks

- A new language needs a new release.
- Every grammar is compiled into the binary, which grows with each language.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **Runtime plugins (WASM).** Third parties could add languages without a release, at the cost of a plugin host and a stable plugin interface.
- **Languages as configuration only** (grammar, queries, a command). Simple, but can't express rules like Go's interface handling.
- **The client declares the language.** Duplicates detection in every client, and a single review often mixes languages.
- **One language-server client per language.** Duplicates the hardest code, process handling, framing and timeouts, once per language.

## Prior art
[prior-art]: #prior-art

- Zed loads languages as WASM extensions.
- Helix describes languages in configuration.
- difftastic compiles its tree-sitter grammars in.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- Where per-language options live and who may override them (deferred).

## Future possibilities
[future-possibilities]: #future-possibilities

- WASM plugins, if people outside the project want to add languages.
