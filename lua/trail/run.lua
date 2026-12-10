---Running commands from Lua as plain sequential code: `async` runs a function
---in a coroutine, and `exec` inside it waits for a command without blocking
---Neovim.
local M = {}

---Runs `cmd` in `cwd` and waits for it inside the coroutine that called it.
---@return vim.SystemCompleted
function M.exec(cmd, cwd, stdin)
  local co = coroutine.running()
  vim.system(cmd, { cwd = cwd, text = true, stdin = stdin }, function(result)
    vim.schedule(function()
      coroutine.resume(co, result)
    end)
  end)
  return coroutine.yield()
end

---Runs `fn(params)` in a coroutine and calls `cb(err, result)` with what it
---returned, or `{ message = ... }` when it raised an error.
---@param cb fun(err: table|nil, result: any)
function M.async(fn, params, cb)
  local co = coroutine.create(function()
    local ok, result = pcall(fn, params)
    if ok then
      cb(nil, result)
    else
      cb({ message = tostring(result) })
    end
  end)
  local ok, err = coroutine.resume(co)
  if not ok then
    vim.schedule(function()
      cb({ message = tostring(err) })
    end)
  end
end

---Runs git in `repo`, raising its message when it fails.
function M.git(repo, args)
  local result = M.exec(vim.list_extend({ "git", "-C", repo }, args), repo)
  if result.code ~= 0 then
    error(string.format("git %s: %s", args[1], vim.trim(result.stderr or "")), 0)
  end
  return result.stdout
end

---The commit `rev` names in `repo`.
function M.commit(repo, rev)
  return vim.trim(M.git(repo, { "rev-parse", "--verify", "--quiet", "--end-of-options", rev .. "^{commit}" }))
end

return M
