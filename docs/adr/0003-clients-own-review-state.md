# Clients own review state

Seen hunks, comments and drafts live in each client, not in the server. The server works out everything from git and keeps nothing about a reviewer's progress, so it can restart at any time and never has to merge state between clients. The cost is accepted: a review started in Neovim does not carry its progress into the web UI.
