# Fetch a review's commits with a read-only token

- Feature Name: `fetch_with_a_read_only_token`
- Start Date: 2026-12-10
- RFC PR: [gefersonhess/trail-server#26](https://github.com/gefersonhess/trail-server/pull/26)
- Tracking Issue: none

## Summary
[summary]: #summary

`review/open` can fetch the commits it's asked to review from a remote before
it resolves them, so a client can open a pull request the repository hasn't
fetched yet. The server fetches with git alone. For a private repository on
GitHub over HTTPS it uses a personal access token from its environment,
`TRAIL_GITHUB_TOKEN`, which needs read access to repository contents and
nothing else. Everything else about GitHub, such as listing pull requests,
posting comments and submitting a review, stays in the clients, with the
reviewer's own credentials.

## Motivation
[motivation]: #motivation

To review pull request #123, the server needs its commits in the repository it
reads. On the reviewer's machine a client could run `git fetch` itself, but
[ADR 0004](0004-local-first-remote-ready.md) keeps every feature remote-ready:
a client talking to a server on another machine can't fetch into the server's
repository. Fetching has to be the server's job.

A private repository needs credentials to fetch over HTTPS. The server can't
borrow the reviewer's: on a remote server they aren't there, and locally
asking `gh` or a credential helper for them would tie the server to whatever
the reviewer happens to have set up. A token the server is configured with is
the same everywhere.

The forge features the old engine had (listing pull requests, threads,
comments, submitting a review) are the reviewer acting as themselves on
GitHub. A client already has everything they need: paths, sides and line
numbers from `review/fileDiff`, which is what GitHub's review API takes. They
stay out of the server and out of protocol v1, as `protocol.md` says.

## Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

A client opening pull request #123 asks GitHub for it, with the reviewer's
credentials, and then asks the server to fetch and open it:

```json
{"jsonrpc": "2.0", "id": 2, "method": "review/open",
 "params": {"repo": {"path": "/home/you/work/api"}, "fetch": "origin",
            "base": "main", "head": "refs/pull/123/head"}}
```

`fetch` names a remote of the repository. Before resolving `base` and `head`,
the server fetches both from it. The answer and everything after are the same
as for any review.

### Configuring the token

The server reads the token once, at startup:

```sh
TRAIL_GITHUB_TOKEN=github_pat_... trail-server
```

It's needed only to fetch from a private repository on `github.com` over
HTTPS. Public repositories, and remotes over SSH, which use the machine's SSH
keys, fetch without it.

### The scopes it needs

Use a **fine-grained personal access token**, which GitHub recommends over
classic tokens:

| Setting | Value |
| --- | --- |
| Resource owner | The user or organization that owns the repositories |
| Repository access | Only select repositories: the ones you review |
| Repository permissions: Contents | **Read-only** |
| Repository permissions: Metadata | Read-only, which GitHub adds automatically |
| Every other permission | No access |
| Expiration | Set one, and renew the token before it lapses |

Contents read-only is what `git fetch` over HTTPS needs: it can read the code,
branches and pull request refs, and can't push, comment or approve. If the
organization requires approval for fine-grained tokens, the token reads only
public repositories until an owner approves it.

A **classic token** works too, but it needs the `repo` scope, which grants full
read and write access to every repository the account can reach. Classic
tokens have no read-only scope for private code. Use one only where a
fine-grained token can't reach the repository, such as for an outside
collaborator on an organization's repository, which GitHub allows only with
classic tokens.

The server never needs write access, and never needs any permission for pull
requests, issues or checks: those calls are the client's.

## Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

- **`fetch`** is optional and names a remote, such as `origin`. It must be a
  remote the repository has (`git remote`); anything else is error 1011, fetch
  failed. Without `fetch`, `review/open` resolves `base` and `head` locally, as
  before.
- **What is fetched.** Each of `base` and `head`:
  - a full 40-character commit id is fetched as is;
  - any other name is fetched into the server's own namespace,
    `+<name>:refs/trail/fetch/<remote>/<name>`, with a leading `refs/` dropped
    from `<name>`, and resolved from there.
  The fetch runs with `--no-tags`. It writes objects and refs under
  `refs/trail/` only: never a branch, a remote-tracking ref, the work tree or
  `HEAD`.
- **The token reaches git only for a fetch,** through a credential helper
  scoped to `https://github.com` that reads it from that one git process's
  environment. It's never in a command line, which other users on the machine
  can see, never logged, never in an error message, and never sent to a
  client. Other remotes' credentials are git's usual ones.
- **Errors.** A fetch that fails, such as an unknown remote, a ref the remote
  doesn't have, or credentials it refuses, is error 1011 with git's message.
  A ref the fetch found but that doesn't resolve to a commit is the usual
  1003, commit not found.
- **Limits.** A fetch is bounded by the request's context, like every git
  command. A missing token doesn't stop the server from starting.

## Drawbacks
[drawbacks]: #drawbacks

- On a shared remote server, one token reads code for everyone who can reach
  the server. The token's repository list is then the server's reach, which
  has to be chosen with that in mind.
- `review/open` now writes to the repository, under `refs/trail/`. Those refs
  stay until something removes them. `git for-each-ref refs/trail/` lists them,
  and `git update-ref -d` removes one.
- Each client implements its own GitHub calls.

## Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

- **The client fetches.** Simplest locally, and wrong once the server is
  remote, against ADR 0004.
- **The server talks to GitHub with `gh`.** It would tie the server to a tool
  and a login on its machine, and a remote server has neither.
- **The server does the forge features too, with a broader token.** It would
  need write permissions for pull requests and act on GitHub as one identity
  for every reviewer. Comments and approvals belong to the person making them.
- **Fetch by commit id only.** GitHub serves reachable commits by id, but other
  hosts may not. Fetching by name works everywhere, and a client that has the
  ids can still send them.

## Prior art
[prior-art]: #prior-art

trail's first engine ran on the reviewer's machine and did both halves itself.
For pull request #123 it asked `gh pr view` for the base branch and head, then
fetched them with plain git, `git fetch --no-tags <url>
+refs/pull/123/head:refs/trail/pull/123/head` and the base branch likewise, and
reviewed the fetched commits like any branches. It did the forge features
through `gh` too, with the reviewer's own login. That worked because engine and
client always shared a machine. This ADR keeps the git half in the server,
with the same `refs/trail/` namespace and `--no-tags`, and moves the `gh` half
to the clients.

## Unresolved questions
[unresolved-questions]: #unresolved-questions

- GitHub Enterprise Server hosts: the helper is scoped to `github.com`. A
  `TRAIL_GITHUB_HOST` can come when someone needs it.
- Removing old `refs/trail/fetch/` refs, such as when a review closes.

## Future possibilities
[future-possibilities]: #future-possibilities

- A `{"url": ...}` repository, which ADR 0004 leaves room for, would clone with
  the same token.
- Tokens for other hosts, such as GitLab, whose fine-grained tokens have an
  equivalent read-only code permission.
