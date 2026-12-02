# Language server first, degraded visibly

Call edges come from the language server. If it fails to start, load or answer, that language falls back to matching calls by name, the server sends `review/degraded` with the reason, and every edge records its source. In the first engine, name matching joined unrelated changes (on chi, through every `ServeHTTP` and `String` method), and a silent fallback to it would hide that from the reviewer. `review/open` sends no edges at all; they arrive with the paths, so nothing name-matched is shown first and corrected later.
