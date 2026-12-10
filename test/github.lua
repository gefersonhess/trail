-- Run from the repo root: nvim --headless -u NONE -l test/github.lua
-- GitHub and checkout calls, against fake gh scripts and real git.
vim.opt.rtp:prepend(vim.fn.getcwd())
local github = require("trail.github")
local worktree = require("trail.worktree")

local failed = 0
local function check(cond, msg)
  if not cond then
    failed = failed + 1
    io.stderr:write("FAIL: " .. msg .. "\n")
  end
end

local function sh(dir, cmd)
  local result = vim.system({ "sh", "-c", cmd }, { cwd = dir, text = true }):wait()
  assert(result.code == 0, cmd .. ": " .. (result.stderr or ""))
  return vim.trim(result.stdout or "")
end

local function new_repo()
  local dir = vim.fn.tempname()
  vim.fn.mkdir(dir, "p")
  sh(dir, "git init -q -b main && git config user.email t@example.com && git config user.name t && git config commit.gpgsign false")
  return dir
end

local function write(dir, path, content)
  vim.fn.mkdir(vim.fs.dirname(dir .. "/" .. path), "p")
  local file = assert(io.open(dir .. "/" .. path, "w"))
  file:write(content)
  file:close()
end

local function commit(dir, message)
  sh(dir, "git add -A && git commit -q --allow-empty -m '" .. message .. "'")
  return sh(dir, "git rev-parse HEAD")
end

local function script(path, body)
  write(vim.fs.dirname(path), vim.fs.basename(path), "#!/bin/sh\n" .. body)
  vim.fn.setfperm(path, "rwxr-xr-x")
  return path
end

local function read_json(path)
  return vim.json.decode(table.concat(vim.fn.readfile(path), "\n"))
end

---Calls a request and waits for its answer.
local function call(fn, method, params)
  local done, err, result = false, nil, nil
  local function cb(e, r)
    done, err, result = true, e, r
  end
  if fn == worktree.checkout then
    fn(params, cb)
  else
    fn(method, params, cb)
  end
  assert(vim.wait(20000, function()
    return done
  end), method .. " never answered")
  return err, result
end

local function same(got, want, msg)
  check(vim.deep_equal(got, want), msg .. "\n  got:  " .. vim.inspect(got) .. "\n  want: " .. vim.inspect(want))
end

-- A gh that answers the calls a review makes: GitHub's diff of pull request 7,
-- and the review or comment posted, which it keeps for the test to read.
local function fake_gh_for_reviews(dir, host)
  local files = [=[["a.go","@@ -1,4 +1,6 @@\n x\n-y\n+y2\n+z\n@@ -20,2 +22,3 @@\n m\n+n"]
["gone.go",""]]=]
  return script(dir .. "/gh", string.format([[case "$*" in
  'api --hostname %s repos/owner/repo/pulls/7/files --paginate'*) printf '%%s\n' '%s' ;;
  'api --hostname %s --method POST repos/owner/repo/pulls/7/reviews --input -') cat > "%s/payload.json"; echo '{"id":1,"html_url":"https://%s/owner/repo/pull/7#pullrequestreview-1"}' ;;
  'api --hostname %s --method POST repos/owner/repo/pulls/7/comments --input -') cat > "%s/comment.json"; echo '{"id":2,"html_url":"https://%s/owner/repo/pull/7#discussion_r2"}' ;;
  *) echo "HTTP 401: Bad credentials (unexpected: $*)" >&2; exit 1 ;;
esac
]], host, files, host, dir, host, host, dir, host))
end

-- A review is submitted with inline comments and the rest in its body.
do
  local tools = new_repo()
  vim.env.TRAIL_GH = fake_gh_for_reviews(tools, "github.com")
  local function submit(event)
    local err, result = call(github.request, "submit_review", {
      repo = tools,
      url = "https://github.com/owner/repo/pull/7",
      number = 7,
      commit = "abc123",
      event = event,
      body = "Looks close.",
      comments = {
        { path = "a.go", side = "new", line = 2, body = "**nit:** name" },
        { path = "a.go", side = "new", line = 2, last = 3, body = "**question:** why?" },
        { path = "a.go", side = "old", line = 2, body = "**blocking:** keep" },
        { path = "a.go", side = "new", line = 10, body = "**nit:** far away" },
        { path = "a.go", side = "new", line = 6, last = 22, body = "**nit:** spans hunks" },
        { path = "other.go", side = "new", line = 1, last = 2, body = "**nit:** not in the PR" },
      },
    })
    return err, result, read_json(tools .. "/payload.json")
  end
  local err, result, payload = submit("REQUEST_CHANGES")
  check(err == nil, "submit_review: " .. vim.inspect(err))
  same(result, { url = "https://github.com/owner/repo/pull/7#pullrequestreview-1", inline = 3, in_body = 3,
    inline_comments = { 0, 1, 2 } }, "a review counts what went inline and what went in the body")
  check(payload.commit_id == "abc123" and payload.event == "REQUEST_CHANGES", "the review is on the head, with its event")
  same(payload.comments, {
    { path = "a.go", body = "**nit:** name", line = 2, side = "RIGHT" },
    { path = "a.go", body = "**question:** why?", line = 3, side = "RIGHT", start_line = 2, start_side = "RIGHT" },
    { path = "a.go", body = "**blocking:** keep", line = 2, side = "LEFT" },
  }, "comments on lines GitHub's diff has go inline")
  same(payload.body,
    "Looks close.\n\nComments on lines outside the diff:\n\n- `a.go` line 10: **nit:** far away\n- `a.go` line 6-22: **nit:** spans hunks\n- `other.go` line 1-2: **nit:** not in the PR",
    "the rest are listed in the body")
  _, _, payload = submit(nil)
  check(payload.event == nil, "a draft is a pending review, with no event: " .. vim.inspect(payload))
end

-- A comment written on an earlier commit is submitted on its line at the head.
do
  local repo = new_repo()
  write(repo, "a.go", "x\ny\nq\nw\n")
  commit(repo, "base")
  sh(repo, "git checkout -q -b feature")
  write(repo, "a.go", "x\nT\nq\nw\n")
  commit(repo, "first")
  write(repo, "a.go", "x\ny2\nz\nT\nq\nw\n")
  local head = commit(repo, "second")
  vim.env.TRAIL_GH = fake_gh_for_reviews(repo, "github.com")
  local err = call(github.request, "submit_review", {
    repo = repo,
    url = "https://github.com/owner/repo/pull/7",
    number = 7,
    commit = head,
    base = "main",
    event = "COMMENT",
    body = "",
    comments = {
      { path = "a.go", side = "new", line = 2, text = "T", body = "**nit:** moved down" },
      { path = "a.go", side = "old", line = 1, text = "y", body = "**nit:** on the base" },
      { path = "a.go", side = "new", line = 3, text = "only in the first", body = "**nit:** gone" },
    },
  })
  check(err == nil, "submit_review on a later head: " .. vim.inspect(err))
  local payload = read_json(repo .. "/payload.json")
  same(payload.comments, {
    { path = "a.go", body = "**nit:** moved down", line = 4, side = "RIGHT" },
    { path = "a.go", body = "**nit:** on the base", line = 2, side = "LEFT" },
  }, "lines are found again by their text at the pull request's head and base")
  check(payload.body:find("- `a.go` line 3: **nit:** gone", 1, true) ~= nil,
    "a line the head no longer has goes to the body: " .. payload.body)
end

-- A comment is posted on its own at once.
do
  local repo = new_repo()
  write(repo, "a.go", "x\ny\nq\nw\n")
  commit(repo, "base")
  sh(repo, "git checkout -q -b feature")
  write(repo, "a.go", "x\ny2\nz\nT\nq\nw\n")
  local head = commit(repo, "change")
  vim.env.TRAIL_GH = fake_gh_for_reviews(repo, "github.com")
  local function post(c)
    return call(github.request, "post_comment", { repo = repo, url = "https://github.com/owner/repo/pull/7",
      number = 7, commit = head, base = "main", comment = c })
  end
  local err, result = post({ path = "a.go", side = "new", line = 2, text = "T", body = "**nit:** now" })
  check(err == nil and result.url == "https://github.com/owner/repo/pull/7#discussion_r2", "post_comment: " .. vim.inspect(err))
  same(read_json(repo .. "/comment.json"),
    { commit_id = head, path = "a.go", body = "**nit:** now", line = 4, side = "RIGHT" },
    "found again by its text at the head")
  err = post({ path = "a.go", side = "new", line = 30, body = "**nit:** far" })
  check(err and err.message:find("not in the pull request's diff", 1, true),
    "a line GitHub's diff lacks can only go in a review: " .. vim.inspect(err))
end

-- A review on GitHub Enterprise goes to that host.
do
  local tools = new_repo()
  vim.env.TRAIL_GH = fake_gh_for_reviews(tools, "ghe.example.com")
  local err, result = call(github.request, "submit_review", { repo = tools, url = "https://ghe.example.com/owner/repo/pull/7",
    number = 7, commit = "abc123", body = "From the company host." })
  check(err == nil and result.url == "https://ghe.example.com/owner/repo/pull/7#pullrequestreview-1",
    "gh api defaults to github.com, so the pull request's own host is passed: " .. vim.inspect(err))
end

-- Review threads are read page by page from the pull request's host.
do
  local tools = new_repo()
  local function page(cursor, more, nodes)
    return vim.json.encode({ data = { repository = { pullRequest = { reviewThreads = {
      pageInfo = { hasNextPage = more, endCursor = cursor }, nodes = nodes } } } } })
  end
  write(tools, "page1.json", page("c1", true, { {
    id = "T1", isResolved = false, isOutdated = false, path = "a.go", line = 12, startLine = 10, originalLine = 12,
    diffSide = "RIGHT", comments = { nodes = {
      { author = { login = "alice" }, body = "why?", createdAt = "2026-11-17T10:00:00Z",
        url = "https://ghe.example.com/owner/repo/pull/7#discussion_r1", diffHunk = "@@ -1,2 +1,3 @@\n a\n+b" },
      { author = vim.NIL, body = "because", createdAt = "2026-11-17T11:00:00Z",
        url = "https://ghe.example.com/owner/repo/pull/7#discussion_r2", diffHunk = "@@" },
    } },
  } }))
  write(tools, "page2.json", page("c2", false, { {
    id = "T2", isResolved = true, isOutdated = true, path = "b.go", line = vim.NIL, startLine = vim.NIL, originalLine = 4,
    diffSide = "LEFT", comments = { nodes = {
      { author = { login = "bob" }, body = "old", createdAt = "2026-11-16T09:00:00Z",
        url = "https://ghe.example.com/owner/repo/pull/7#discussion_r3", diffHunk = "@@ -4 +4 @@\n-x" },
    } },
  } }))
  vim.env.TRAIL_GH = script(tools .. "/gh", string.format([[case "$*" in
  'api graphql --hostname ghe.example.com -F owner=owner -F name=repo -F number=7 -f after=c1 -f query='*) cat "%s/page2.json" ;;
  'api graphql --hostname ghe.example.com -F owner=owner -F name=repo -F number=7 -f query='*) cat "%s/page1.json" ;;
  *) echo "HTTP 401: Bad credentials (unexpected: $*)" >&2; exit 1 ;;
esac
]], tools, tools))
  local err, result = call(github.request, "review_threads",
    { repo = tools, url = "https://ghe.example.com/owner/repo/pull/7", number = 7 })
  check(err == nil, "review_threads: " .. vim.inspect(err))
  same(result, {
    { id = "T1", path = "a.go", side = "new", line = 12, start_line = 10, original_line = 12, resolved = false,
      outdated = false, diff_hunk = "@@ -1,2 +1,3 @@\n a\n+b", comments = {
        { author = "alice", body = "why?", created_at = "2026-11-17T10:00:00Z",
          url = "https://ghe.example.com/owner/repo/pull/7#discussion_r1" },
        { author = "ghost", body = "because", created_at = "2026-11-17T11:00:00Z",
          url = "https://ghe.example.com/owner/repo/pull/7#discussion_r2" },
      } },
    { id = "T2", path = "b.go", side = "old", original_line = 4, resolved = true, outdated = true,
      diff_hunk = "@@ -4 +4 @@\n-x", comments = {
        { author = "bob", body = "old", created_at = "2026-11-16T09:00:00Z",
          url = "https://ghe.example.com/owner/repo/pull/7#discussion_r3" },
      } },
  }, "both pages, a deleted author as ghost, and null lines left out")
end

-- A thread gets a reply and is resolved or reopened on the pull request's host.
do
  local tools = new_repo()
  local calls = tools .. "/calls"
  vim.env.TRAIL_GH = script(tools .. "/gh", string.format([[printf '%%s\n' "$*" >> "%s"
case "$*" in
  'api graphql --hostname ghe.example.com -f threadId=T1 -f body='*'-f query=mutation'*addPullRequestReviewThreadReply*) echo '{}' ;;
  'api graphql --hostname ghe.example.com -f threadId=T1 -f query=mutation'*'{ resolveReviewThread('*) echo '{}' ;;
  *) echo "GraphQL: unexpected ($*)" >&2; exit 1 ;;
esac
]], calls))
  local function update(body, state)
    vim.fn.delete(calls)
    local err, result = call(github.request, "update_thread", { repo = tools, url = "https://ghe.example.com/owner/repo/pull/7",
      number = 7, thread = "T1", body = body, state = state })
    local text = vim.fn.filereadable(calls) == 1 and table.concat(vim.fn.readfile(calls), "\n") or ""
    local mutations = {}
    for _, m in ipairs({ "addPullRequestReviewThreadReply", "unresolveReviewThread", "resolveReviewThread" }) do
      if text:find("{ " .. m .. "(", 1, true) or text:find(" " .. m .. "(", 1, true) then
        table.insert(mutations, m)
      end
    end
    return err, result, mutations, text
  end
  local err, result, mutations, text = update("Fixed in the next push.\nThanks!", "resolve")
  check(err == nil and vim.deep_equal(result, {}), "update_thread: " .. vim.inspect(err))
  same(mutations, { "addPullRequestReviewThreadReply", "resolveReviewThread" }, "a reply, then resolved")
  check(text:find("-f body=Fixed in the next push.\nThanks!", 1, true), "the reply is sent whole: " .. text)
  err, _, mutations = update("  ", "resolve")
  check(err == nil, "update_thread without a reply: " .. vim.inspect(err))
  same(mutations, { "resolveReviewThread" }, "an empty reply posts nothing")
  err = update("", "reopen")
  check(err and err.message:find("GraphQL: unexpected", 1, true), "GitHub's error comes back: " .. vim.inspect(err))
end

-- Open pull requests are listed with those asking for your review first.
do
  local tools = new_repo()
  local all = [=[[{"number":3,"title":"Fix docs","author":{"login":"bob"},"headRefName":"docs","isDraft":false},{"number":7,"title":"Add hashing","author":{"login":"alice"},"headRefName":"hashing","isDraft":true},{"number":9,"title":"Old","author":null,"headRefName":"old","isDraft":false}]]=]
  local mine = [=[[{"number":7,"title":"Add hashing","author":{"login":"alice"},"headRefName":"hashing","isDraft":true}]]=]
  vim.env.TRAIL_GH = script(tools .. "/gh", string.format([[case "$*" in
  'pr list --state open --limit 100 --json number,title,author,headRefName,isDraft --search review-requested:@me') echo '%s' ;;
  'pr list --state open --limit 100 --json number,title,author,headRefName,isDraft') echo '%s' ;;
  *) echo "unexpected: $*" >&2; exit 1 ;;
esac
]], mine, all))
  local err, result = call(github.request, "pull_requests", { repo = tools })
  check(err == nil, "pull_requests: " .. vim.inspect(err))
  same(result, {
    { number = 7, title = "Add hashing", author = "alice", head_ref_name = "hashing", is_draft = true, review_requested = true },
    { number = 3, title = "Fix docs", author = "bob", head_ref_name = "docs", is_draft = false, review_requested = false },
    { number = 9, title = "Old", author = "ghost", head_ref_name = "old", is_draft = false, review_requested = false },
  }, "those asking for your review first, the rest in gh's order")
end

-- Pull requests are fetched like branches.
do
  local upstream = new_repo()
  write(upstream, "a.go", "package a\n\nfunc A() int { return 1 }\n")
  local base = commit(upstream, "base")
  sh(upstream, "git checkout -q -b feature")
  write(upstream, "a.go", "package a\n\nfunc A() int { return 2 }\n")
  local head = commit(upstream, "feature")
  sh(upstream, "git update-ref refs/pull/7/head " .. head .. " && git checkout -q main && git branch -q -D feature")
  local repo = new_repo()
  sh(repo, "git fetch -q " .. upstream .. " main && git reset -q --hard FETCH_HEAD")
  local tools = new_repo()
  vim.env.TRAIL_GH = script(tools .. "/gh", string.format([[[ "$1 $2 $3" = "pr view 7" ] || { echo "no pull request $3" >&2; exit 1; }
echo '{"baseRefName":"main","headRefName":"feature","headRefOid":"%s","title":"Add hashing","url":"file://%s/pull/7","body":"Hashes passwords.","author":{"login":"alice"}}'
]], head, upstream))
  local err, pr = call(github.request, "pull_request", { repo = repo, number = 7 })
  check(err == nil, "pull_request: " .. vim.inspect(err))
  same(pr, { number = 7, title = "Add hashing", url = "file://" .. upstream .. "/pull/7", base = base, head = head,
    author = "alice", description = "Hashes passwords.", base_branch = "main", head_branch = "feature" },
    "the pull request with its base and head fetched")
  check(sh(repo, "git rev-parse refs/trail/pull/7/head") == head and sh(repo, "git rev-parse refs/trail/pull/7/base") == base,
    "fetched into refs/trail/pull/7/")
  err = call(github.request, "pull_request", { repo = repo, number = 8 })
  check(err and err.message:find("no pull request 8", 1, true), "gh's error comes back: " .. vim.inspect(err))
end

-- Checkout uses the repository when it is already at the commit, and one
-- reusable worktree for other commits.
do
  local repo = new_repo()
  write(repo, "a.go", "package a\n")
  commit(repo, "base")
  sh(repo, "git checkout -q -b feature")
  write(repo, "a.go", "package b\n")
  commit(repo, "feature")
  local cache = vim.fn.tempname()
  vim.env.XDG_CACHE_HOME = cache
  local err, result = call(worktree.checkout, "checkout", { repo = repo, commit = "feature" })
  check(err == nil and result.worktree == false and vim.uv.fs_realpath(result.path) == vim.uv.fs_realpath(repo),
    "the repository itself when it's at the commit: " .. vim.inspect({ err, result }))

  sh(repo, "git checkout -q -b elsewhere main")
  write(repo, "other.go", "package a\n")
  commit(repo, "elsewhere")
  local first
  err, first = call(worktree.checkout, "checkout", { repo = repo, commit = "feature" })
  check(err == nil and first.worktree == true and vim.startswith(first.path, cache .. "/trail/worktrees/"),
    "a worktree under the cache: " .. vim.inspect({ err, first }))
  check(first and table.concat(vim.fn.readfile(first.path .. "/a.go"), "\n") == "package b", "at the commit asked for")
  write(first.path, "a.go", "edited\n")
  local second
  err, second = call(worktree.checkout, "checkout", { repo = repo, commit = sh(repo, "git rev-parse main") })
  check(err == nil and second.path == first.path, "the same worktree, reused: " .. vim.inspect({ err, second }))
  check(table.concat(vim.fn.readfile(first.path .. "/a.go"), "\n") == "package a", "moved, local edits discarded")
  check(#vim.split(sh(repo, "git worktree list"), "\n") == 2, "one worktree besides the repository")
  check(sh(repo, "git rev-parse HEAD") == sh(repo, "git rev-parse elsewhere"), "the user's checkout is untouched")
end

if failed > 0 then
  io.stderr:write(failed .. " failed\n")
  vim.cmd("cquit 1")
end
io.stdout:write("ok\n")
vim.cmd("quit")
