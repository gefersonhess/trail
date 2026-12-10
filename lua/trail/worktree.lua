---A directory with a commit checked out, for tools that need real files, such
---as the separate Neovim `gd` opens with its language servers.
local M = {}

local run = require("trail.run")

local function cache_dir()
  local dir = vim.env.XDG_CACHE_HOME
  if dir and dir ~= "" then
    return dir
  end
  if not vim.env.HOME then
    error("neither XDG_CACHE_HOME nor HOME is set", 0)
  end
  return vim.env.HOME .. "/.cache"
end

---The repository itself when its HEAD is already `commit`; otherwise one
---detached worktree per repository under the cache directory, moved to
---`commit` and reused across reviews so build caches and language server
---indexes stay warm. Local edits in that worktree are discarded.
local function checkout(p)
  local repo = p.repo
  local commit = run.commit(repo, p.commit)
  local top = vim.trim(run.git(repo, { "rev-parse", "--show-toplevel" }))
  local head = run.exec({ "git", "-C", repo, "rev-parse", "--verify", "--quiet", "HEAD^{commit}" }, repo)
  if head.code == 0 and vim.trim(head.stdout) == commit then
    return { path = top, worktree = false }
  end
  local dir = cache_dir() .. "/trail/worktrees/" .. top:gsub("[/\\:]", "-")
  if vim.uv.fs_stat(dir .. "/.git") then
    run.git(dir, { "checkout", "--quiet", "--detach", "--force", commit })
  else
    vim.fn.mkdir(vim.fs.dirname(dir), "p")
    run.git(repo, { "worktree", "prune" })
    run.git(repo, { "worktree", "add", "--quiet", "--detach", "--force", dir, commit })
  end
  return { path = dir, worktree = true }
end

---@param cb fun(err: table|nil, result: { path: string, worktree: boolean })
function M.checkout(params, cb)
  run.async(checkout, params, cb)
end

return M
