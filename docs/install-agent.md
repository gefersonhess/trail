# Installing trail locally: a guide for agents

Steps an AI agent can follow to install trail on a developer's machine,
macOS or Linux, and confirm that it works. Run every command in order and
check its result before moving on. Ask the person only where a step says to.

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
`rust-analyzer`. Go to [step 2](#2-rust-only).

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

This needs Go 1.24 or newer and a C compiler, because the tree-sitter grammars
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
command -v trail-server git difft gopls rust-analyzer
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

## 4. Sign in to GitHub (ask the person)

The inbox and pull-request reviews need a token for each GitHub host. Never
create, print or store a token yourself. The default reads the token from the
GitHub CLI:

```sh
gh auth status --hostname github.com   # if this fails, the person runs: gh auth login
```

For other hosts and sign-in methods (`keychain`, `env`), point the person to
[usage.md, Signing in](usage.md#signing-in). Settings go in
`${XDG_CONFIG_HOME:-~/.config}/trail/config.toml`; see
[usage.md, config.toml](usage.md#configtoml). trail rejects unknown keys, so
copy the names exactly.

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
