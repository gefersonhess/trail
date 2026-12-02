# One server, many clients

trail's analysis runs in this long-running server, and the Neovim plugin, the TUI and the web UI are clients that only draw and navigate. The first engine grew around the Neovim plugin; it was rebuilt from scratch as a server that knows nothing about any client, so a new client needs no engine change.
