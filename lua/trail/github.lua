---GitHub, through `gh`, with the reviewer's own login: the pull request to
---review, its threads, comments and the review itself. The engine knows
---nothing of GitHub; the plugin talks to it directly.
local M = {}

local run = require("trail.run")
local exec, git, commit_of = run.exec, run.git, run.commit

---Where these calls log what they did: the same file as the engine's messages.
local function log(message)
  local file = io.open(require("trail.engine").log_path, "a")
  if file then
    file:write(os.date("!%Y-%m-%dT%H:%M:%SZ "), "github: ", message, "\n")
    file:close()
  end
end

local function gh()
  return vim.env.TRAIL_GH or "gh"
end

---Runs gh with `args`, failing with `what` and gh's message when it does.
local function run_gh(repo, args, what, stdin)
  local result = exec(vim.list_extend({ gh() }, args), repo, stdin)
  if result.code ~= 0 then
    error(string.format("%s %s: %s", gh(), what, vim.trim(result.stderr or "")), 0)
  end
  return result.stdout
end

local function decode(text, what)
  local ok, value = pcall(vim.json.decode, text, { luanil = { object = true, array = true } })
  if not ok then
    error(string.format("reading %s output: %s", gh(), value), 0)
  end
  return value
end

---A deleted account comes back without an author.
local function login(author)
  return type(author) == "table" and author.login or "ghost"
end

---Fetches a pull request's base branch and head from its repository into
---refs/trail/pull/<n>/, after asking gh where they are. Everything after that
---is the same local review as for branches.
local function pull_request(p)
  local repo, number = p.repo, p.number
  local view = decode(run_gh(repo, { "pr", "view", tostring(number), "--json",
    "baseRefName,headRefName,headRefOid,title,url,body,author" }, "pr view " .. number), "pr view")
  local base_branch = view.baseRefName or ""
  if base_branch:sub(1, 1) == "-" or base_branch:find("%s") then
    error(string.format("unexpected base branch %q", base_branch), 0)
  end
  local suffix = "/pull/" .. number
  local url = view.url or ""
  if url:sub(-#suffix) ~= suffix then
    error("unexpected pull request url " .. url, 0)
  end
  local remote = url:sub(1, -#suffix - 1)
  log(string.format("fetching pull request %d from %s", number, remote))
  local head_ref = string.format("refs/trail/pull/%d/head", number)
  local base_ref = string.format("refs/trail/pull/%d/base", number)
  git(repo, { "fetch", "--quiet", "--no-tags", "--end-of-options", remote,
    string.format("+refs/pull/%d/head:%s", number, head_ref),
    string.format("+refs/heads/%s:%s", base_branch, base_ref) })
  local head = commit_of(repo, head_ref)
  if head ~= view.headRefOid then
    log(string.format("pull request %d head moved to %s while fetching", number, head))
  end
  return {
    number = number,
    title = view.title,
    url = url,
    base = commit_of(repo, base_ref),
    head = head,
    author = login(view.author),
    description = view.body,
    base_branch = base_branch,
    head_branch = view.headRefName,
  }
end

local function gh_list(repo, extra)
  local args = { "pr", "list", "--state", "open", "--limit", "100", "--json", "number,title,author,headRefName,isDraft" }
  local list = decode(run_gh(repo, vim.list_extend(args, extra), "pr list"), "pr list")
  return vim.tbl_map(function(pr)
    return { number = pr.number, title = pr.title, author = login(pr.author), head_ref_name = pr.headRefName,
      is_draft = pr.isDraft, review_requested = false }
  end, list)
end

---The repository's open pull requests, those asking for your review first.
local function pull_requests(p)
  local all = gh_list(p.repo, {})
  local requested = {}
  for _, pr in ipairs(gh_list(p.repo, { "--search", "review-requested:@me" })) do
    requested[pr.number] = true
  end
  for _, pr in ipairs(all) do
    pr.review_requested = requested[pr.number] == true
  end
  -- Stable: the order gh gave stays within each group.
  local first, rest = {}, {}
  for _, pr in ipairs(all) do
    table.insert(pr.review_requested and first or rest, pr)
  end
  log(string.format("listed %d open pull requests, %d asking for your review", #all, vim.tbl_count(requested)))
  return vim.list_extend(first, rest)
end

---The host and owner/repo of a pull request's url,
---https://github.com/owner/repo/pull/7. `gh api` goes to github.com unless
---told otherwise, even inside a repository on GitHub Enterprise.
local function repository_of(url, number)
  local suffix = "/pull/" .. number
  local unexpected = "unexpected pull request url " .. url
  if url:sub(-#suffix) ~= suffix then
    error(unexpected, 0)
  end
  local host, owner, name = url:sub(1, -#suffix - 1):match("^[^:]+://([^/]+)/([^/]+)/([^/]+)$")
  if not host then
    error(unexpected, 0)
  end
  return host, owner .. "/" .. name
end

---Parses `@@ -a,b +c,d @@` headers into the old and new line ranges GitHub
---accepts comments on: the hunks of its own diff, context lines included.
local function hunk_ranges(patch)
  local old, new = {}, {}
  for header in patch:gmatch("[^\n]+") do
    if header:sub(1, 3) == "@@ " then
      local o, n = header:match("^@@ %-(%S+) %+(%S+)")
      for _, pair in ipairs({ { o, old }, { n, new } }) do
        local spec, into = pair[1], pair[2]
        if spec then
          local start, len = spec:match("^(%d+),(%d+)$")
          if not start then
            start, len = spec:match("^(%d+)$"), "1"
          end
          start, len = tonumber(start), tonumber(len)
          if start and len and len > 0 then
            table.insert(into, { start, start + len - 1 })
          end
        end
      end
    end
  end
  return old, new
end

---The lines GitHub's diff of the pull request has, per file.
local function diff_ranges(repo, host, repository, number)
  local out = run_gh(repo, { "api", "--hostname", host, string.format("repos/%s/pulls/%d/files", repository, number),
    "--paginate", "--jq", '.[] | [.filename, (.patch // "")] | tojson' }, string.format("api pulls/%d/files", number))
  local ranges = {}
  for line in out:gmatch("[^\n]+") do
    local file = decode(line, "pulls files")
    local old, new = hunk_ranges(file[2] or "")
    ranges[file[1]] = { old = old, new = new }
  end
  return ranges
end

---Where a comment's lines are at `rev`: the line with its text nearest the one
---it was written on, shifted with the rest of its lines. Nil when the file at
---`rev` has no such line.
local function anchored(repo, rev, c, text)
  local result = exec({ "git", "-C", repo, "show", rev .. ":" .. c.path }, repo)
  if result.code ~= 0 then
    return nil
  end
  local lines = vim.split(result.stdout or "", "\n", { plain = true })
  if lines[#lines] == "" then
    table.remove(lines)
  end
  local found
  for i, l in ipairs(lines) do
    if l:gsub("\r$", "") == text and (not found or math.abs(i - c.line) < math.abs(found - c.line)) then
      found = i
    end
  end
  if not found then
    return nil
  end
  local last = c.last and math.max(c.last + (found - c.line), found) or nil
  return found, last
end

---Where a comment goes on GitHub: its first and last line, found again by its
---text at the head (removed lines at `left`, the merge base), and whether
---GitHub's diff has them, which it needs to take it inline.
local function place(repo, commit, left, c, ranges)
  -- A comment written on an earlier commit, or before new pushes, may sit on
  -- another line at the head.
  local rev = c.side == "old" and left or commit
  local line, last, anchored_ok
  if c.text and rev then
    line, last = anchored(repo, rev, c, c.text)
    anchored_ok = line ~= nil
  else
    line, last, anchored_ok = c.line, c.last, true
  end
  if not anchored_ok then
    line, last = c.line, c.last
  end
  last = last or line
  local fits = false
  local file = ranges[c.path]
  if anchored_ok and file then
    for _, r in ipairs(c.side == "old" and file.old or file.new) do
      if r[1] <= line and last <= r[2] then
        fits = true
        break
      end
    end
  end
  return line, last, fits
end

---The comment as GitHub's API takes it, on the lines `place` found.
local function inline_json(c, line, last)
  local side = c.side == "old" and "LEFT" or "RIGHT"
  local comment = { path = c.path, body = c.body, line = last, side = side }
  if last > line then
    comment.start_line = line
    comment.start_side = side
  end
  return comment
end

---POSTs `payload` to the GitHub API path, returning the html_url of what it
---created.
local function post(repo, host, path, payload)
  local result = exec({ gh(), "api", "--hostname", host, "--method", "POST", path, "--input", "-" }, repo,
    vim.json.encode(payload))
  if result.code ~= 0 then
    error(string.format("%s api %s: %s %s", gh(), path, vim.trim(result.stderr or ""), vim.trim(result.stdout or "")), 0)
  end
  return decode(result.stdout, "api").html_url
end

---Removed lines are on GitHub's left side: the merge base of the pull request.
local function left_side(repo, base, commit)
  if not base then
    return nil
  end
  return vim.trim(git(repo, { "merge-base", "--end-of-options", commit_of(repo, base), commit }))
end

---Submits a review: the body and event, with comments as inline comments
---where GitHub's diff has their lines. The others are listed at the end of
---the body, since GitHub refuses them inline.
local function submit_review(p)
  local repo, number, commit = p.repo, p.number, p.commit
  local host, repository = repository_of(p.url, number)
  local ranges = diff_ranges(repo, host, repository, number)
  local left = left_side(repo, p.base, commit)
  local inline, inline_comments, elsewhere = {}, {}, {}
  for index, c in ipairs(p.comments or {}) do
    local line, last, fits = place(repo, commit, left, c, ranges)
    if fits then
      table.insert(inline, inline_json(c, line, last))
      table.insert(inline_comments, index - 1)
    else
      local lines = last > line and string.format("%d-%d", line, last) or tostring(line)
      table.insert(elsewhere, string.format("- `%s` line %s%s: %s", c.path, lines, c.side == "old" and " (removed)" or "",
        c.body))
    end
  end
  local text = vim.trim(p.body or "")
  if #elsewhere > 0 then
    if text ~= "" then
      text = text .. "\n\n"
    end
    text = text .. "Comments on lines outside the diff:\n\n" .. table.concat(elsewhere, "\n")
  end
  local payload = { commit_id = commit, body = text, comments = inline }
  if p.event then
    payload.event = p.event
  end
  local url = post(repo, host, string.format("repos/%s/pulls/%d/reviews", repository, number), payload)
  log(string.format("submitted a review on pull request %d: %d inline, %d in the body", number, #inline, #elsewhere))
  return { url = url, inline = #inline, in_body = #elsewhere, inline_comments = inline_comments }
end

---Posts one comment on its line at once, outside any review, like GitHub's
---"Add single comment". GitHub takes it only on a line its diff has.
local function post_comment(p)
  local repo, number, commit = p.repo, p.number, p.commit
  local host, repository = repository_of(p.url, number)
  local ranges = diff_ranges(repo, host, repository, number)
  local left = left_side(repo, p.base, commit)
  local c = p.comment
  local line, last, fits = place(repo, commit, left, c, ranges)
  if not fits then
    error(string.format(
      "%s line %d is not in the pull request's diff on GitHub; save it for the review instead (it goes in the review's text)",
      c.path, line), 0)
  end
  local payload = inline_json(c, line, last)
  payload.commit_id = commit
  local url = post(repo, host, string.format("repos/%s/pulls/%d/comments", repository, number), payload)
  log(string.format("posted a comment on pull request %d: %s:%d", number, c.path, line))
  return { url = url }
end

local THREADS_QUERY = [[query($owner: String!, $name: String!, $number: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviewThreads(first: 100, after: $after) {
        pageInfo { hasNextPage endCursor }
        nodes {
          id isResolved isOutdated path line startLine originalLine diffSide
          comments(first: 100) {
            nodes { author { login } body createdAt url diffHunk }
          }
        }
      }
    }
  }
}]]

---The review threads of a pull request, from GitHub's GraphQL API, the only
---one that says whether a thread is resolved or outdated.
local function review_threads(p)
  local repo, number = p.repo, p.number
  local host, repository = repository_of(p.url, number)
  local owner, name = repository:match("^([^/]+)/(.+)$")
  local threads, after = {}, nil
  while true do
    local args = { "api", "graphql", "--hostname", host, "-F", "owner=" .. owner, "-F", "name=" .. name,
      "-F", "number=" .. number }
    if after then
      vim.list_extend(args, { "-f", "after=" .. after })
    end
    vim.list_extend(args, { "-f", "query=" .. THREADS_QUERY })
    local page = decode(run_gh(repo, args, string.format("api graphql (review threads of %d)", number)), "graphql")
      .data.repository.pullRequest.reviewThreads
    for _, raw in ipairs(page.nodes or {}) do
      local comments = raw.comments and raw.comments.nodes or {}
      table.insert(threads, {
        id = raw.id,
        path = raw.path,
        side = raw.diffSide == "LEFT" and "old" or "new",
        line = raw.line,
        start_line = raw.startLine,
        original_line = raw.originalLine,
        resolved = raw.isResolved,
        outdated = raw.isOutdated,
        diff_hunk = comments[1] and comments[1].diffHunk or "",
        comments = vim.tbl_map(function(c)
          return { author = login(c.author), body = c.body, created_at = c.createdAt, url = c.url }
        end, comments),
      })
    end
    if not (page.pageInfo and page.pageInfo.hasNextPage and page.pageInfo.endCursor) then
      break
    end
    after = page.pageInfo.endCursor
  end
  log(string.format("read %d review threads of pull request %d", #threads, number))
  return threads
end

local REPLY_MUTATION = [[mutation($threadId: ID!, $body: String!) {
  addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: $threadId, body: $body}) { comment { url } }
}]]
local RESOLVE_MUTATION = "mutation($threadId: ID!) { resolveReviewThread(input: {threadId: $threadId}) { thread { isResolved } } }"
local REOPEN_MUTATION = "mutation($threadId: ID!) { unresolveReviewThread(input: {threadId: $threadId}) { thread { isResolved } } }"

local function graphql(repo, host, vars, query)
  local args = { "api", "graphql", "--hostname", host }
  for _, var in ipairs(vars) do
    vim.list_extend(args, { "-f", var[1] .. "=" .. var[2] })
  end
  vim.list_extend(args, { "-f", "query=" .. query })
  run_gh(repo, args, "api graphql")
end

---Replies to a review thread, then resolves or reopens it when asked (`state`
---is `resolve` or `reopen`). An empty body posts no reply.
local function update_thread(p)
  local host = repository_of(p.url, p.number)
  local body = vim.trim(p.body or "")
  if body ~= "" then
    graphql(p.repo, host, { { "threadId", p.thread }, { "body", body } }, REPLY_MUTATION)
  end
  if p.state == "resolve" then
    graphql(p.repo, host, { { "threadId", p.thread } }, RESOLVE_MUTATION)
  elseif p.state == "reopen" then
    graphql(p.repo, host, { { "threadId", p.thread } }, REOPEN_MUTATION)
  elseif p.state ~= nil then
    error("unknown thread state " .. tostring(p.state), 0)
  end
  log(string.format("updated review thread %s of pull request %d: reply %s, %s", p.thread, p.number,
    body == "" and "none" or "posted", p.state or "state unchanged"))
  return {}
end

local methods = {
  pull_request = pull_request,
  pull_requests = pull_requests,
  submit_review = submit_review,
  post_comment = post_comment,
  review_threads = review_threads,
  update_thread = update_thread,
}

---Calls `method` like the engine's request: `cb(err, result)` on the main
---loop, with `err.message` saying what failed.
---@param cb fun(err: table|nil, result: any)
function M.request(method, params, cb)
  local fn = methods[method]
  if not fn then
    return vim.schedule(function()
      cb({ message = "unknown method " .. method })
    end)
  end
  run.async(fn, params, cb)
end

return M
