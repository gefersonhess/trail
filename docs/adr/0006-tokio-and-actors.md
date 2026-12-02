# tokio, with an actor per language server

The server uses tokio: each request is a task, each language server is owned by one task that serves requests from a channel, and blocking work goes to `spawn_blocking`. rust-analyzer's own design, a main loop and a thread pool without async, suits one editor; a server with several clients, long cancellable jobs and many child processes fits tokio better.
