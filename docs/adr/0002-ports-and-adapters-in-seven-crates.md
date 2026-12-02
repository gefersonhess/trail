# Ports and adapters in seven crates

`trail-core` holds the domain and analysis and defines ports; `trail-git`, `trail-lsp` and one `trail-lang-*` crate per language implement them; `trail-server` wires them together and owns the transports; `trail-protocol` holds the messages. Separate crates rather than modules because Rust allows cycles between modules but not between crates: the first engine had two module cycles nothing caught. `cargo deny` wrappers keep adapters from depending on each other, which the compiler alone would allow.
