# Installing trail locally: a guide for agents

Steps an AI agent can follow to install trail on a developer's machine,
macOS or Linux, and confirm that it works. Run every command in order and
check its result before moving on. Ask the person only where a step says to.
Steps 1–3 install trail; step 4 configures the repositories it follows.

## 1. Choose a method

| Situation | Method |
| --- | --- |
| `brew` is on `PATH` | [A. Homebrew](#a-homebrew), recommended: it also installs every dependency |
| No Homebrew, and the person wants a released version | [B. Release archive](#b-release-archive) |
| The person is working on trail, or wants unreleased changes | [C. From source](#c-from-source) |

```sh
command -v brew && uname -sm
```

## A. Homebrew

```sh
brew install gefersonhess/tap/trail
```

This installs `trail`, `trail-server`, `git`, `difftastic`, `gopls` and
`rust-analyzer`. For Java reviews, also run `brew install jdtls`. Go to
[step 2](#2-rust-only).

If brew reports no formula, nothing has been released yet: use method C.

## B. Release archive

Pick the archive that matches `uname -sm`: `Darwin arm64` is `darwin_arm64`,
`Darwin x86_64` is `darwin_amd64`, `Linux x86_64` is `linux_amd64`, and
`Linux aarch64` is `linux_arm64`. The Linux binaries need glibc 2.35 or newer
(`ldd --version`).

```sh
platform=darwin_arm64   # set from uname -sm as above
tag=$(gh release view -R gefersonhess/trail --json tagName -q .tagName)
v=${tag#v}
cd "$(mktemp -d)"
gh release download "$tag" -R gefersonhess/trail -p "trail_${v}_${platform}.tar.gz" -p checksums.txt
grep "trail_${v}_${platform}.tar.gz" checksums.txt | shasum -a 256 -c -
tar -xzf "trail_${v}_${platform}.tar.gz"
mkdir -p ~/.local/bin
install "trail_${v}_${platform}/trail" "trail_${v}_${platform}/trail-server" ~/.local/bin/
```

Stop if the checksum doesn't match. If `~/.local/bin` isn't on `PATH`, tell
the person to add it. Don't edit their shell files without asking.

On macOS, Gatekeeper may block a binary that came in an unsigned archive.
Ask the person before clearing the quarantine flag:
`xattr -d com.apple.quarantine ~/.local/bin/trail ~/.local/bin/trail-server`.

Then [install the dependencies](#dependencies-for-b-and-c).

## C. From source

This needs Go 1.26 or newer and a C compiler, because the tree-sitter grammars
are C. On macOS, `xcode-select --install` provides one; on Linux, `gcc`.

```sh
go version && cc --version
```

To install the latest commit on `main`:

```sh
CGO_ENABLED=1 go install github.com/gefersonhess/trail/cmd/trail@latest
CGO_ENABLED=1 go install github.com/gefersonhess/trail/cmd/trail-server@latest
```

Or, from a checkout, the same build a release makes:

```sh
git clone https://github.com/gefersonhess/trail && cd trail
scripts/package "v0.0.0-dev"   # writes dist/trail_0.0.0-dev_<os>_<arch>.tar.gz
```

`go install` puts the binaries in `$(go env GOPATH)/bin`. That directory must
be on `PATH`.

### Dependencies for B and C

trail needs these on `PATH` at runtime:

| Tool | Why | Install |
| --- | --- | --- |
| `git` | Reads every review | Usually present already |
| `difft` | Lines up a file's two versions; without it, diffs fall back to plain line diffs | `brew install difftastic` or `cargo install --locked difftastic` |
| `gopls` | Call paths in Go reviews | `go install golang.org/x/tools/gopls@latest` |
| `rust-analyzer` | Call paths in Rust reviews | `rustup component add rust-analyzer` |
| `jdtls` | Call paths in Java reviews | `brew install jdtls`, or [Eclipse's download](https://download.eclipse.org/jdtls/milestones/). Version 1.64 needs Java 25 to run, on `PATH` or in `JAVA_HOME` |

Install only the language servers for the languages the person reviews.
Without the right language server, a review still lists its files but shows
no paths and says why.

## 2. Rust only

rust-analyzer needs the standard library's source:

```sh
rustup component add rust-src
```

## 3. Verify

```sh
trail --version
command -v trail-server git difft gopls rust-analyzer jdtls
```

`trail --version` prints `trail v<version>`. A source build prints a
pseudo-version or `(devel)`. Report any tool from the second command that is
missing.

To check a real review end to end, run this inside any git repository with a
`main` branch and a second branch:

```sh
trail main..<branch>
```

This opens the full-screen app, so hand it to the person instead of running it
yourself. `q` quits. If something fails, the log is
`${XDG_STATE_HOME:-~/.local/state}/trail/trail.log`.

## 4. Configure hosts and repositories (ask the person)

trail reads one file, `${XDG_CONFIG_HOME:-~/.config}/trail/config.toml`. If it
is missing, trail runs with no hosts: local reviews (`trail main..feature`)
work, but the inbox stays empty. `trail watch` rereads the file on every poll,
so edits take effect without a restart.

### Ask the person

Ask these before writing anything:

1. **Which GitHub hosts?** `github.com`, a GitHub Enterprise Server such as
   `github.acme.internal`, or both.
2. **Which repositories on each?** As `owner/repo`.
3. **For each repository, all open pull requests or only theirs?** `watch =
   "all"` (the default) or `"involved"`: pull requests they authored, were
   asked to review, or commented on.
4. **How do they sign in to each host?** `gh` (the default), `keychain` or
   `env`. See [sign-in](#sign-in).
5. **May each host's code go to an AI agent?** Default no.
6. **Is any repository public, or open to pull requests from people they don't
   trust?** Set `run_build = false` on it. Otherwise, opening a pull request of
   a Gradle or Rust project runs the build scripts it brings, as them
   ([ADR 0034](adr/0034-run-a-repositorys-build.md)). It doesn't cover Maven:
   tell them so if one of these is a Maven project.

A good guess from the current repository's remote is one place to start:
`git remote get-url origin` gives the host and `owner/repo`. Confirm it with
the person before using it.

### Write the file

Create the directory, and back up any existing file before changing it:

```sh
cfg="${XDG_CONFIG_HOME:-$HOME/.config}/trail/config.toml"
mkdir -p "$(dirname "$cfg")"
[ -f "$cfg" ] && cp "$cfg" "$cfg.bak"
```

If the file already exists, add to it instead of overwriting it. A host may
appear only once, so add a new `[[host.repo]]` under the host's existing
`[[host]]` block.

A minimal file, one host with two repositories:

```toml
[[host]]
name = "github.com"

[[host.repo]]
name = "acme/api"

[[host.repo]]
name = "acme/web"
watch = "involved"
```

A fuller one, with an enterprise host:

```toml
[[host]]
name = "github.acme.internal"   # the host alone: no https://, no path
sign_in = "env"                 # gh (default), keychain or env
token_env = "ACME_GITHUB_PAT"   # only with sign_in = "env"
poll = "5m"                     # default 2m; at least 30s
ai = false                      # true lets this host's code go to the AI agent

[[host.repo]]
name = "accounts/api"
watch = "all"                   # or "involved"
drafts = false                  # default true: list draft pull requests
notify = ["requests", "replies"] # default all three: requests, replies, pushes
ignore_titles = ["release(*"]
ignore_labels = ["no-review"]
ignore_authors = ["release-bot"]

[inbox]                          # rules for every repository, added to each one's own
ignore_authors = ["dependabot[bot]"]
ignore_titles = ["chore(deps):*"]
```

The rules the file must follow:

- Unknown keys are errors. Copy the key names exactly.
- `name` is the host alone, such as `github.acme.internal`.
- Host names are unique, and repository names are unique within a host.
- `token_env` is allowed only with `sign_in = "env"` and is required there. It
  holds the variable's **name**, never the token.
- Titles match as globs, where `*` also spans `/`; escape a literal `[` as
  `\[` inside a single-quoted string: `'*\[WIP\]*'`. Labels and authors match exactly. All three ignore case.

For the other settings (`theme`, `[ai]`, `[review]`, `[graph]`), see
[usage.md, config.toml](usage.md#configtoml). Add them only if the person
asks; the defaults are fine.

The person can also do all of this interactively: run `trail`, press `alt+3`
for settings, and press `a` to add a host or a repository. That screen writes
the same file.

### Sign-in

Never create, print, store or put a token in `config.toml`. For each host:

- `gh` (default): the GitHub CLI's token.
  `gh auth status --hostname <host>` must succeed. If it doesn't, the person
  runs `gh auth login --hostname <host>`.
- `keychain`: the person stores the token themselves. On macOS that is
  `security add-generic-password -s trail -a <host> -w`, and on Linux
  `secret-tool store --label=trail service trail host <host>`.
- `env`: the person exports the variable `token_env` names, in their shell's
  startup file.

A fine-grained token needs these permissions on the repositories: Pull
requests read and write, Contents read-only, Commit statuses read-only and
Metadata read-only.

### Check the config

```sh
trail watch poll
```

This loads the config, polls every host once and prints when each one was
polled, with the inbox's counts. Any error names the host or repository and
the rule it broke; fix it and run the command again. A 401 or 403 means the
sign-in or the token's permissions are wrong; that is for the person to fix.
Then `trail` opens the inbox with the pull requests it found.

## 5. Background polling (optional, ask first)

`trail watch` fills the inbox. Install it as a service only if the person
agrees:

- Homebrew: `brew services start trail`. This service doesn't read shell
  startup files, so use it with `sign_in = "gh"` or `"keychain"`, not `env`.
- Otherwise: `trail watch install`, which writes a launchd or systemd user
  service that starts through the login shell.

## Uninstall

- Homebrew: `brew services stop trail; brew uninstall trail; brew untap gefersonhess/tap`
- B: `rm ~/.local/bin/trail ~/.local/bin/trail-server`
- C: `rm "$(go env GOPATH)/bin/trail" "$(go env GOPATH)/bin/trail-server"`

The config is left in `~/.config/trail`, and the store (`trail.db`) and the log
in `~/.local/state/trail`, and clones of watched repositories in
`~/.local/share/trail/repos` (or their `XDG_*` equivalents). Delete them only if the person asks.
