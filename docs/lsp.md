# Asking a language server for callers

The [impact walk](impact-walk.md) needs to know who calls each function.
ADR 0009 says the language server answers that first, because it resolves
calls the way the compiler does. `internal/lsp` is the one client that talks
to any language server: a language describes its server as data
(`core.ServerSpec`, gopls for Go) and the client does the rest.

```go
client, err := lsp.Start(ctx, golang.Language{}.Server(), workspace)
callers, err := client.IncomingCalls(ctx, "svc/svc.go", lsp.Position{Line: 3, Column: 5})
err = client.Close(ctx)
```

## How it's built

The client is an actor, as AGENTS.md requires:

- **One goroutine owns the process** and is the only one that writes to it.
  `IncomingCalls` and the rest send it messages over a channel, so a `Client`
  can be used from any goroutine without locks.
- **A second goroutine reads** the server's output, one framed message at a
  time (`Content-Length` header, then JSON), and hands each to the actor.
- **The actor matches answers to requests** by id. It also **answers the
  server's own requests**, such as `workspace/configuration`: a server waits
  for those, and one left unanswered can stall it.

Both goroutines start through `guard.Go`, and `Close` waits for both.

## Starting

`Start` runs the command with the workspace as its directory, then:

1. Sends `initialize`. It offers UTF-8 positions, since tree-sitter and Go
   count bytes, and accepts UTF-16 too, converting columns when the server
   insists. It refuses a server with no call hierarchy.
2. Sends `initialized`.
3. Waits for the workspace to load. Servers announce loading with
   `$/progress` notifications. The workspace counts as loaded once no work has
   been in progress for one second (`settle`), so a server that announces
   loading a moment after `initialized` is still waited for.

A server gets five minutes (`loadTimeout`) to get there, for every language,
as decided for the first engine: gopls and rust-analyzer take minutes on large
work repositories, and a review that waits is better than one that guesses by
name. If it isn't there by then, or
the command isn't installed, or it exits, `Start` returns an error. The
language gets no paths, and the review says why
([ADR 0033](adr/0033-a-language-fails-alone.md)).

A server that never got ready is killed at once, since one that didn't answer
`initialize` won't answer `shutdown`. `Close` on a working server is polite:
`shutdown`, then `exit`, then up to five seconds before a kill.

## What goes over the wire

A real session with gopls v0.20.0, on a module where `api.CreateUser` and
`api.AdminCreateUser` call `svc.Create`. These are the client's debug logs,
with `TRAIL_LOG=debug` (long params cut):

```text
msg=lsp.sent     method=initialize id=1
msg=lsp.received method="" id=1
msg=lsp.sent     method=initialized
msg=lsp.received method=window/workDoneProgress/create id=1
msg=lsp.received method=$/progress params={"token":"2144977544430403517","value":{"kind":"begin","title":"Setting up workspace","message":"Loading packages..."}}
msg=lsp.received method=workspace/configuration id=2 params={"items":[{"scopeUri":"file:///tmp/.../001","section":"gopls"}]}
msg=lsp.received method=window/logMessage params={"type":3,"message":"... Created View (#1) ..."}
msg=lsp.received method=window/logMessage params={"type":3,"message":"... go/packages.Load #1 ..."}
msg=lsp.received method=$/progress params={"token":"2144977544430403517","value":{"kind":"end","message":"Finished loading packages."}}
msg=lsp.settled
msg=lsp.sent     method=textDocument/prepareCallHierarchy id=2
msg=lsp.received method="" id=2
msg=lsp.sent     method=callHierarchy/incomingCalls id=3
msg=lsp.received method="" id=3
msg=lsp.sent     method=shutdown id=4
msg=lsp.received method="" id=4
msg=lsp.sent     method=exit
```

What to notice:

- gopls asks the client two things before it loads: a progress token, and its
  configuration. The client answers both (`null`, and one `null` per item).
- Loading is the `begin`/`end` pair. `lsp.settled` comes one `settle` after
  `end`.
- Ids are per direction: the client's request 2 and gopls's request 2 are
  different messages.

And what `IncomingCalls` returned for `svc.Create`:

```text
{File:api/users.go Name:CreateUser      Line:5 Calls:[5]}
{File:api/users.go Name:AdminCreateUser Line:7 Calls:[9]}
```

## Callers

`IncomingCalls(ctx, file, at)` asks two questions:
`textDocument/prepareCallHierarchy` at the function's name, then
`callHierarchy/incomingCalls` for what that returns. Each caller has:

- `File`, relative to the workspace. Callers outside it, such as in the
  module cache, are left out.
- `Line`, where the server says the caller starts. Servers disagree:
  gopls gives only the line with the name (`AdminCreateUser` above spans
  lines 7 to 10, and gopls reports line 7), while rust-analyzer starts at a
  `#[test]` attribute above the function.
- `Calls`, the lines of each call inside the caller, sorted. The walk orders
  children by them, and the server finds the caller from the first, since a
  call is always inside its caller.

Tests calling a function show up as callers too (`TestCreate` in
`svc/svc_test.go`). The walk leaves them out with the language's test rule.

Calls through an interface are callers too: gopls counts `s.Save()` on a
`Saver` as an incoming call of every `Save` method behind it, so a change to
one implementation is reached from the code calling the interface. In the
test module, `Handle(s Saver)` (`svc/store.go`, line 11) comes back as a
caller of `(*Store).Save`.

## References

A type, constant or variable has no callers: gopls answers
`prepareCallHierarchy` on a type with nothing. `References(ctx, file, at)`
asks `textDocument/references` at its name instead, with
`includeDeclaration` false, and returns each `File` and `Line`, sorted and
once per line. In the test module, `Café` (declared on line 3 of
`svc/cafe.go`) comes back as lines 5 and 7: the receiver of `Brew`, and
`Order` building one. The server's finder maps each line to the function
declared around it, the same way as a caller's, and leaves out lines outside
any function.

## Hovers and definitions

`Hover(ctx, file, at)` asks `textDocument/hover` and returns markdown, whichever
of the protocol's shapes the server used: gopls and rust-analyzer send markup,
jdtls a list of strings and code. `Definitions(ctx, file, at)` asks
`textDocument/definition`. A definition outside the workspace, such as
`strings.Fields` in the standard library, has its whole path and `Outside`.
`internal/server` reads such a file only when it's in one of the folders the
language names in `ServerSpec.Libraries`, since a `replace` in `go.mod` can point
gopls at any folder of the machine.

A lookup doesn't wait for a walk to finish. The pool keeps one server per
repository and language, and a walk has it to itself for its whole turn, which
can be a minute. A lookup at the same head asks between two of the walk's
questions; what it holds is only the workspace, which can't move or go away
until the answer is there. One for another commit, the merge base of a removed
line above all, gets a second server, which counts toward the limit like any
other. Both may need the same file open, for a build gopls loads only then, so
the client counts who has it open and sends one `didOpen`.

## Files that change

A server kept between reviews works in a workspace that moves from one head
to the next (`git.Repo.MoveExport`). `FilesChanged(ctx, changes)` sends
`workspace/didChangeWatchedFiles` with each file created, changed or deleted,
then waits for the server to settle, as `Start` does, before it returns.
gopls reloads the files before its next answer, but rust-analyzer reloads them
in the background: asked at once, it answers `content modified`, or looks for
the function where it was before the move. It announces no progress for this,
so the one-second `settle` is what covers it. The client offers
`workspace.didChangeWatchedFiles` with dynamic registration, so a server
that could watch the disk itself, as rust-analyzer can, relies on these
notifications instead of a watcher that might still be catching up. Without
the notification, gopls goes on answering from the files it read before: a
deleted caller is still reported.

## Servers that need more

A language can say more about its server in `core.ServerSpec`. jdtls
([ADR 0031](adr/0031-java-through-jdtls.md)) and rust-analyzer
([ADR 0035](adr/0035-rust-builds-need-run-build.md)) need these:

- `InitOptions` is sent as `initializationOptions`.
- `DataFlag` is the flag that takes a folder for the server's own data. The
  client makes a temporary one and removes it when the server stops.
- `BuildFiles` are the names of the files the server learns a project from.
  `BuildErrors()` lists the errors it has published for them, such as
  `pom.xml: Missing artifact com.acme:client:jar:1`. With any, an answer can
  leave callers out without saying so. An error on a project's folder counts
  too, which is where jdtls puts a Gradle build script that failed.
- `ReloadFiles` are patterns for other files, such as `*.gradle`, that need a
  fresh server when they change.
- `ListProjects` is the command that lists the projects the server read.
  `Projects()` runs it, since jdtls reports no error for a project it couldn't
  get a Gradle for.
- `LeaveOut` are names of files and folders the workspace is exported without,
  such as `.cargo`, whose config can name a program to start.
- `Unseen` says what the server misses in any repository, for the review to
  show.
- `Agent` is a library the server must be started with, such as Lombok for
  jdtls. Once the workspace has loaded, the client asks the server where the
  projects' own copy is, and restarts it with that. The data folder is kept, so
  the second load is short.
- `Exit` finds why the server stopped in the log it names, for one that doesn't
  say so on stderr.
- `RunBuild` is the server to use instead where the reviewer lets trail run
  the repository's build ([ADR 0034](adr/0034-run-a-repositorys-build.md)).

A server with `BuildFiles` that finds no function at a position is asked once
more after it settles. jdtls has given that answer for a function it knew, twice,
on a busy CI machine. The cause isn't known.

The client asks every server one question at a time: `IncomingCalls` and
`References` wait for the one before to finish. When questions overlap, jdtls
sometimes leaves callers out without an error: 30 wrong answers in 2,880 on a
busy machine, and none in 2,880 asked one at a time. A walk already asks from
one goroutine and has its server to itself, so this costs a review nothing.

## Testing it

The tests run real servers, so they're integration tests. CI installs gopls
v0.25.0, rust-analyzer and jdtls 1.64; locally, all three must be on `PATH`.
With gopls (`client_integration_test.go`) they cover:

- callers across packages, tests included
- two calls from one caller
- a method whose line has non-ASCII text before its name
- an entry point with no callers
- a call through an interface, as a caller of the method behind it
- references to a type, without its declaration, and to a function
- callers after a file is added and another deleted on disk, with
  `FilesChanged`
- a position that isn't on a function, and a cancelled request
- a command that isn't installed (`no-such-language-server`), one that exits
  at once (`false`), and one that never answers (`sleep`)
- a polite close, logged without any failed write, and closing twice

With rust-analyzer, callers right after files change. With jdtls
(`jdtls_integration_test.go`), callers through an interface, overloads,
lambdas and method references, files that change, a dependency that is
missing, and the data folder being removed.

goleak checks that every goroutine the client started has ended.
