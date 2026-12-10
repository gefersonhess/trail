# Name matching

When the language server can't run (it isn't installed, it crashes, or it
takes longer than [five minutes](lsp.md) to load), ADR 0009 says the review
falls back to name matching, marked degraded, and the client is told. Name
matching finds callers by reading code, not by resolving it: a function named
`Create` is called wherever the code says `Create(`. A client can also ask for
it: `review/open` with `"languageServer": false` starts no language server and
matches names from the start, with no degraded notice, since nothing failed.

Two parts take part:

- `lang/golang` reads each Go file with tree-sitter: `Functions` lists its
  functions, now with where each name is (`NameAt`), and `CallSites` lists the
  calls inside each function by the name they call.
- `core.NameIndex` holds those for the whole head and implements the walk's
  `CallFinder`. Every call it returns has the source `name_match`.

## What a call site is

`CallSites(path, src)` returns, for each call inside a function: the calling
function's id, the name called, whether the call goes through a selector, and
the line.

| Code | Name | Qualified |
| --- | --- | --- |
| `validate()` | `validate` | no |
| `store.Save()` | `Save` | yes |
| `s.store.Insert()` | `Insert` | yes |
| `(validate)()` | `validate` | no |
| `Map[int](nil)` | `Map` | no |
| `slices.Sorted[int](nil)` | `Sorted` | yes |

Calls inside arguments, `defer`, `go` and function literals all count, and
belong to the function that holds them. A function literal called on the spot
has no name, so it doesn't count. Neither do calls outside any function, such
as in a package-level `var`.

tree-sitter can't tell `Map[int](x)`, a generic call, from a conversion to a
generic type, and parses both as a conversion. Conversions to generic types
are rare, so they count as calls.

## How a call is matched

`NameIndex.Callers(fn)` takes the last part of the function's short name
(`Service.Create` is called as `Create`) and keeps the call sites with that
name, with two rules that keep the guess close:

- **A method is only called through a selector**, as `x.Create()`. Go has no
  implicit receiver, so a bare `Create()` is never a method call.
- **A bare `Create()` only reaches a function in the same directory.** In Go
  that's the same package; another package has to write `pkg.Create()`.

Beyond that, any call of that name matches, whatever its receiver or package.

## How close it gets

Run on this repository, name matching against gopls for the same functions.
"Callers" counts distinct calling functions; name matching lists one call per
call site, and the walk merges them.

| Function | Name matching | gopls |
| --- | --- | --- |
| `core.ParseDiff` | 5 | 5 |
| `protocol.NewError` | 14 | 14 |
| `lsp.Client.request` | 3 | 3 |
| `core.walker.tree` | 1 | 1 |
| `server.session.send` | 2 | 2 |
| `git.Repo.Resolve` | 3 | 1 |
| `lsp.Client.Close`, outside tests | 3 | 0 |
| `lsp.tail.String`, outside tests | 6 | 1 |

What to notice:

- **Distinctive names match exactly.** The first five agree caller for
  caller.
- **`Repo.Resolve`'s two extra callers are tests** behind the `integration`
  build tag, which gopls doesn't load by default. The walk drops test callers
  either way.
- **Common names are where it guesses wrong.** Every `.Close()` and
  `.String()` call looks the same by name: closing a file, a pipe or the
  workspace root all count as calling `Client.Close`. That's why a degraded
  review must say so, and why each of its edges says `name_match`.

## Name positions

`Functions` now records `NameAt`, the line and byte column of each function's
name: column 5 for `func Plain()`, 19 for `func (s *Stack[T]) Push`, 16 for
`func (c *Café) Brew` (`é` is two bytes). That's where the language server is
asked about a function. The [client](lsp.md) converts it to UTF-16 when a
server needs that.

## Testing it

- `CallSites`: bare, package and method calls; arguments, `defer`, `go` and
  function literals; generic and parenthesized calls; methods as callers;
  calls outside functions; an immediately called literal.
- `FuzzCallSites`: every call site is inside a function `Functions` found, and
  has a name. It found that broken code such as `()()` produced a call with an
  empty name. That input is kept in `testdata/fuzz` as a regression case.
- `NameIndex`: the two rules, a name nothing calls, cancellation, and a full
  walk driven by name matching, with `name_match` on its edges.
