# Languages are compiled in

Each language is a crate implementing core's `Language` port, selected at build time with cargo features; the server detects each file's language from its path, and clients can narrow the set. Language servers all go through one generic client in `trail-lsp`, with each language describing its server as data.

## Considered options

- Runtime plugins (WASM): third parties could add languages without a release, at the cost of a plugin host and ABI.
- One LSP client per language: would duplicate process handling, framing and timeouts, the hardest part, once per language.
