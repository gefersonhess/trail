# The impact walk

[`ChangedNodes`](changed-functions.md) says which functions a review changes.
A reviewer also needs to know how those changes are reached: which handler,
job or command leads to them, and which unchanged functions sit on the way.
The impact walk answers that. Its result is the paths of
[ADR 0010](adr/0010-paths-by-entry-point.md): one call tree per entry point,
down to every change it reaches.

`core.Walk(ctx, changed, finder, opts)` does the walk. It's pure apart from
the `CallFinder` it's given, which in the server is the language server
([ADR 0014](adr/0014-always-a-language-server.md)).

`CallFinder` has one method, `Callers(ctx, fn)`. It returns what reaches
`fn`: for a function or method, each call into it; for a type, constant or
variable, each line of a function that mentions it. Each comes with the
calling function, the line inside it, its kind (`call` or `use`) and, when
known, the interface method a call goes through. A use climbs like a call:
the function that uses a changed type is walked up to its own callers. A Java
field or initializer block can be a caller too
([ADR 0039](adr/0039-code-outside-methods.md)). The walk never asks
for callees. The call lines are enough to order each function's children the
way its body calls them.

## How it walks

1. **Climb.** Starting from the changed nodes, ask for the callers of each
   function the walk has found, breadth first, until every function found has
   been asked once. Deleted nodes are skipped: nothing in the head can call
   them. So are changed tests: a client lists them with the changed tests,
   and they still count as reaching what they call. A function calling
   itself is ignored. A call from a test file
   (`opts.IsTest`) doesn't make a caller: it's kept as a test call, and the
   walk never asks for a test's own callers. When the finder answers
   `ErrNotInBuild` for a change, no path has it and `Impact.NotInBuild` lists
   it. The finder first opens the file in gopls, which then loads the build of
   the system the file is for, so only a file no such build has is left.
2. **Entry points.** A walked function nothing calls is an entry point. They're
   ordered by file and line. A change that no entry point reaches is inside a
   cycle of calls, and it becomes an entry point itself.
3. **Trees.** Each entry point's tree goes depth first through the calls found
   in step 1, children in call order. A function reached from several callers
   appears under each. A call back into a function already on the way down is
   left out, so a cycle ends.
4. **Merge.** Entry points whose trees reach the same set of changes share one
   path. Its rows are each entry point's tree in turn. A later tree stops at a
   function an earlier tree showed, in a row marked as a join, so the path
   shows every way in without repeating what's below. The row limit covers
   all of a path's trees.
5. **Order.** Paths with more changes come first.
6. **Tests.** Each path lists the test calls into its rows, in row order, and
   the changes no test reaches. A test reaches every change below the function
   it calls, so one walk down from all the functions tests call finds them.

Every node in a tree leads to a change, because the walk only ever found
functions by climbing up from one.

## Limits

One change to a widely used function could otherwise make the walk visit most
of the repository, or lay out a tree no one can read. `opts.Limits` bounds it:

| Limit | Default | When it's hit |
| --- | --- | --- |
| `MaxNodes` | 2000 functions | The climb stops adding callers, and every path is marked `truncated`, because a function whose callers were dropped can look like an entry point. |
| `MaxRows` | 1000 rows per path | That path's tree stops growing and is marked `truncated`. |

A change must never go missing. If the row limit cuts every tree before it
reaches some change, that change starts a path of its own, marked `truncated`.
Time is bounded by `ctx`: the walk checks it before each question.

`opts.Progress` hears how many functions have been asked, out of how many
found so far, for the client's `review/progress`.

## A full example

The shop service from ADR 0010. The calls, as a language server would report
them (caller, callee, and the line of the call in the caller):

```text
api.CreateUser       (api/users.go)      calls svc.Service.Create   at 12
api.AdminCreateUser  (api/admin.go)      calls svc.Service.Create   at 11
api.TestCreateUser   (api/users_test.go) calls svc.Service.Create   at 5
api.UpdateUser       (api/users.go)      calls svc.Service.Update   at 42
svc.Service.Create                       calls svc.validateEmail    at 21
svc.Service.Create                       calls svc.hashPassword     at 22
svc.Service.Create                       calls store.Store.Save     at 24
svc.Service.Update                       calls svc.validateEmail    at 51
svc.Service.Update                       calls store.Store.Save     at 53
jobs.SyncJob         (jobs/sync.go)      calls store.Store.Save     at 7
store.Store.Save                         calls store.buildInsert    at 13
```

The review changes `Service.Create`, `Service.Update`, `validateEmail`,
`hashPassword` and `buildInsert`. What `Walk` returns, from a run of exactly
this graph:

```text
path 1 entries=[go:api.AdminCreateUser go:api.CreateUser]
       changes=[go:svc.Service.Create go:svc.validateEmail go:svc.hashPassword go:store.buildInsert]
  go:api.AdminCreateUser
    go:svc.Service.Create
      go:svc.validateEmail
      go:svc.hashPassword
      go:store.Store.Save
        go:store.buildInsert
  go:api.CreateUser
    go:svc.Service.Create  (join)
       tests=[go:api.TestCreateUser calls go:svc.Service.Create at [5]]
       untested=[]
path 2 entries=[go:api.UpdateUser]
       changes=[go:svc.Service.Update go:svc.validateEmail go:store.buildInsert]
  go:api.UpdateUser
    go:svc.Service.Update
      go:svc.validateEmail
      go:store.Store.Save
        go:store.buildInsert
       tests=[]
       untested=[go:svc.Service.Update]
path 3 entries=[go:jobs.SyncJob]
       changes=[go:store.buildInsert]
  go:jobs.SyncJob
    go:store.Store.Save
      go:store.buildInsert
       tests=[]
       untested=[]
context: go:api.AdminCreateUser, go:api.CreateUser, go:store.Store.Save,
         go:api.UpdateUser, go:jobs.SyncJob, go:api.TestCreateUser
```

What to notice:

- `CreateUser` and `AdminCreateUser` reach the same four changes, so they
  share path 1. `api/admin.go` sorts before `api/users.go`, so
  `AdminCreateUser`'s tree comes first and goes all the way down.
  `CreateUser`'s stops at `Service.Create`, a join.
- `TestCreateUser` is in a test file, so its call doesn't make a caller:
  `Service.Create` still has its two real callers, and the test is no entry
  point. It's path 1's test instead, and it's in `context` so a client can
  name it.
- `TestCreateUser` reaches every change below `Service.Create`, including
  `validateEmail` and `buildInsert`. So path 3's only change is tested too,
  though no test calls into path 3's rows. Path 2's `Service.Update` is the one
  change no test reaches.
- `Store.Save` is unchanged, but it's on the way to `buildInsert`, so it's a
  row, and it's in `context` so the client can show it.
- Under `Service.Create`, the children follow its body: `validateEmail` at line
  21, `hashPassword` at 22, `Store.Save` at 24.
- `buildInsert` appears in all three paths. Progress is per function (ADR
  0010), so reviewing it once marks it done in each.
- The walk asked for callers 10 times: the five changes, then `Store.Save` and
  the four entry points.

## What it doesn't do yet

- Stream paths as they finish. `Walk` returns them together; the server sends
  them as one final `review/paths` batch ([review-paths.md](review-paths.md)).
