# Review handles, reopened on new commits

`review/open` returns a handle that later requests use, and `review/close` releases it; streaming, cancellation and caching all hang off the handle. When new commits arrive, the client closes the review and opens a new one rather than asking the server to refresh it, which keeps the server simple; stable hunk ids let the client carry its progress over.
