-- SPDX-License-Identifier: GPL-3.0-or-later
-- scope: runs other people's code and takes back everything it made.
--
-- A scope owns the listeners, timers, commands and panels created through it, and `release` removes
-- them all. A CONTAINED scope also gives code an environment with only the pure Lua libraries listed
-- below; what it may do is what the owner passes in, checked against `allow`. An uncontained scope
-- gives code the client's own globals. A client that cannot contain code says so: asking for a
-- contained scope there raises UNSUPPORTED rather than pretending.
--
-- Containment is isolation of names only. It does not limit time or memory: a loop that never ends
-- still stops the client.

local abi = require("cairn.host")
local core = require("cairn.core")
local errors = require("cairn.errors")
local client = require("cairn.client")
local report = require("cairn.report")

local M = {}

--- The version of cairn.
M.VERSION = "0.9.10"

-- Listed one by one: clients add their own functions to these libraries, and some of them read,
-- write or run files (Mudlet's table.save and table.load).
local BASE = { "assert", "error", "ipairs", "next", "pairs", "pcall", "rawequal", "rawget", "rawset", "select",
  "setmetatable", "tonumber", "tostring", "type", "unpack", "xpcall", "_VERSION" }
local LIBRARIES = {
  string = { "byte", "char", "find", "format", "gmatch", "gsub", "len", "lower", "match", "rep", "reverse", "sub", "upper" },
  table = { "concat", "insert", "maxn", "remove", "sort" },
  math = { "abs", "acos", "asin", "atan", "atan2", "ceil", "cos", "cosh", "deg", "exp", "floor", "fmod", "frexp", "huge",
    "ldexp", "log", "log10", "max", "min", "modf", "pi", "pow", "rad", "random", "sin", "sinh", "sqrt", "tan", "tanh" },
  coroutine = { "create", "resume", "running", "status", "wrap", "yield" },
}

local PERMISSION = { line = "lines", prompt = "lines", input = "input" }
local MIN_TIMER = 50
-- A contained scope's panels are few and small, and say whose they are, so none can pass for a window
-- of the client or of another script.
local PANEL = { count = 4, w = 480, h = 240, at = 4000, text = 2000 }

-- A number held within bounds; nil stays nil so that a missing one is still reported.
local function within(v, low, high)
  v = tonumber(v)
  if v == nil then return nil end
  if v ~= v or v < low then return low end
  if v > high then return high end
  return v
end

local function now() return os and os.time and os.time() or 0 end

--- A group of things one piece of code made, and the environment it runs in. Make one with
--- `cairn.scope(options)`. Field `contained` says whether it restricts what code can see.
local Scope = core.class(nil)
M.Scope = Scope

--- @internal
function Scope:_init(options)
  options = options or {}
  local contain = options.contain ~= false
  if contain and not client.client.can("contain") then
    error(errors.CairnUnsupported("scope with contain", "contain"), 0)
  end
  self.name = tostring(options.name or "script")
  self.contained = contain
  self._allow = {}
  for k, v in pairs(options.allow or {}) do self._allow[k] = v and true or nil end
  self._log = options.log or client.log
  self._onError = options.onError
  self._files = options.files
  self._alive = true
  self._made = {} -- id -> undo
  self._byKind = {} -- "kind:client id" -> id, for things made through the client's own functions
  self._seq = 0
  self._envs = {}
  self._panels = 0
end

--- @internal Raises unless the scope is running and, when contained, was allowed `permission`.
function Scope:_need(permission)
  if not self._alive then error(self.name .. " is stopped", 3) end
  if permission and self.contained and not self._allow[permission] then
    error(self.name .. " did not declare the '" .. permission .. "' permission", 3)
  end
end

--- @internal
function Scope:_record(undo)
  self._seq = self._seq + 1
  self._made[self._seq] = undo
  return self._seq
end

--- Wraps a callback so that it does nothing after `release`, and its errors are logged instead of
--- raised. Three errors within ten seconds turn it off.
--- @param fn function The callback.
--- @param what string What it is, for the log.
--- @return function The guarded callback; it returns what `fn` returns.
--- @raise when `fn` is not a function.
function Scope:guard(fn, what)
  if type(fn) ~= "function" then error("pass a function; code as text is refused", 3) end
  local failures, off = {}, false
  return function(...)
    if off or not self._alive then return nil end
    local ok, result = pcall(fn, ...)
    if ok then return result end
    self._log("error", self.name .. ": " .. (what or "callback") .. ": " .. client.text(result))
    if self._onError then pcall(self._onError, what or "callback", client.text(result)) end
    failures[#failures + 1] = now()
    if #failures >= 3 and now() - failures[#failures - 2] <= 10 then
      off = true
      self._log("error", self.name .. ": " .. (what or "callback") .. " failed three times and is turned off")
    end
    return nil
  end
end

--- Listens for a game event (`cairn.game.on`). A contained scope needs "lines" for "line" and
--- "prompt", and "input" for "input".
--- @param event string The event.
--- @param fn function The listener.
--- @return number A handle for `off`.
--- @raise when not allowed, stopped, or the client lacks the event.
function Scope:on(event, fn)
  self:_need(PERMISSION[event])
  local guarded = self:guard(fn, tostring(event))
  local listener = client.game.on(event, function(text) return guarded(text) end)
  return self:_record(function() client.game.off(listener) end)
end

--- @internal
function Scope:_timer(kind, ms, fn)
  self:_need(nil)
  if type(ms) ~= "number" or ms < MIN_TIMER then error("a timer is at least " .. MIN_TIMER .. " ms", 3) end
  local guarded = self:guard(fn, "timer")
  local id
  local handle = client.timer[kind](ms, function()
    if kind == "after" then self._made[id] = nil end
    guarded()
  end)
  id = self:_record(function() client.timer.cancel(handle) end)
  return id
end

--- Calls `fn()` once after `ms` milliseconds, at least 50.
--- @return number A handle for `off`.
function Scope:after(ms, fn) return self:_timer("after", ms, fn) end

--- Calls `fn()` every `ms` milliseconds, at least 50.
--- @return number A handle for `off`.
function Scope:every(ms, fn) return self:_timer("every", ms, fn) end

--- Sends a command to the game. A contained scope needs "send".
function Scope:send(command)
  self:_need("send")
  client.game.send(command)
end

--- Adds a typed command (`cairn.command.add`). A contained scope needs "commands".
--- @return number A handle for `off`.
function Scope:command(name, fn)
  self:_need("commands")
  local guarded = self:guard(fn, "command " .. tostring(name))
  local handle = client.command.add(name, function(rest) guarded(rest) end)
  return self:_record(function() client.command.remove(handle) end)
end

--- Shows a panel (`cairn.overlay`). A contained scope may have 4 at once, each at most 480 by 240
--- pixels, and each begins with a line naming the scope.
--- @return table With `text(s)` and `close()`, called with a dot or a colon. It gives no way to reach
--- the client's own objects.
function Scope:overlay(spec)
  self:_need(nil)
  local limit = nil
  if self.contained and type(spec) == "table" then
    if self._panels >= PANEL.count then error(self.name .. " may show " .. PANEL.count .. " panels at once", 2) end
    limit = function(v) return client.text(v):sub(1, PANEL.text) end
    local text = nil
    if spec.text ~= nil then text = limit(spec.text) end
    spec = { x = within(spec.x, 0, PANEL.at), y = within(spec.y, 0, PANEL.at), w = within(spec.w, 1, PANEL.w),
      h = within(spec.h, 1, PANEL.h), align = spec.align, text = text, label = "panel of " .. self.name }
  end
  local panel = client.overlay(spec)
  self._panels = self._panels + 1
  local id = self:_record(function()
    self._panels = self._panels - 1
    panel:close()
  end)
  local view = {}
  view.text = function(a, b)
    if a == view then a = b end
    if limit then a = limit(a) end
    if self._alive then panel:text(a) end
  end
  view.close = function() return self:off(id) end
  return view
end

--- A library for the code in this scope. The only one is "cairn": uncontained code gets the whole
--- library. Contained code gets a copy of its own with the same names: windows, widgets, containers,
--- menus, themes, layouts, workspaces, data bindings and animation, plus `log`, `client`, `timer`,
--- `game`, `command`, `overlay` and `fs.read` (its own files). Every call is held to what the scope
--- allows, and `release` removes everything it made. `contained` and `limited` are true in it. `fs`
--- writing, `native`, `scope`, `game.feed` and dropped files raise UNSUPPORTED (docs/contained.md).
--- A client that cannot give contained code windows gives it the services alone, and says so.
--- @param name string "cairn".
--- @return table|nil The library, or nil for any other name.
function Scope:library(name)
  if name ~= "cairn" then return nil end
  self:_need(nil)
  if not self.contained then return require("cairn") end
  if self._library then return self._library end
  local contained = require("cairn.contained")
  if contained.available() then
    local library, shutdown = contained.build(self, M.VERSION, { base = BASE, libraries = LIBRARIES })
    self:_record(shutdown)
    self._library = library
    return library
  end
  report.reportDegraded("feature", "windows for contained scripts", "not_implemented")
  local function off(handle) return self:off(handle) end
  self._library = {
    version = M.VERSION,
    limited = true,
    contained = true,
    log = function(level, text) self._log(level, self.name .. ": " .. client.text(text)) end,
    client = {
      can = function(ability) return client.client.can(ability) end,
      capability = function(what) return client.client.capability(what) end,
      info = function()
        local info = client.client.info()
        return { name = info.name, version = info.version }
      end,
    },
    timer = {
      after = function(ms, fn) return self:after(ms, fn) end,
      every = function(ms, fn) return self:every(ms, fn) end,
      cancel = off,
    },
    game = {
      on = function(event, fn) return self:on(event, fn) end,
      off = off,
      send = function(command) self:send(command) end,
    },
    command = { add = function(word, fn) return self:command(word, fn) end, remove = off },
    overlay = function(spec) return self:overlay(spec) end,
    fs = { read = function(path)
      path = contained.relative(path)
      return path and self._files and self._files.read and self._files.read(path) or nil
    end },
  }
  return self._library
end

--- Takes charge of something with a `destroy` or `release` method (a `cairn.mud3d` view, stage or model), which
--- `release` and `off` then call.
--- @param thing table The thing.
--- @return table The same thing, so that the call can stand where the thing would.
function Scope:own(thing)
  self:_need(nil)
  local undo = type(thing) == "table" and (thing.destroy or thing.release)
  if type(undo) ~= "function" then error("pass something with destroy or release", 2) end
  self:_record(function() undo(thing) end)
  return thing
end

--- Removes one thing this scope made. It cannot remove anything else.
--- @param handle number From `on`, `after`, `every` or `command`.
--- @return boolean False when it is not this scope's, or is already gone.
function Scope:off(handle)
  local undo = handle ~= nil and self._made[handle] or nil
  if not undo then return false end
  self._made[handle] = nil
  pcall(undo)
  return true
end

--- A fresh environment for one module. Contained: only the pure libraries. Uncontained: reads fall
--- through to the client's globals, and the client's own functions that create things (where the host
--- can follow them) are recorded so `release` removes those too.
--- @return table The environment; `_G` in it is itself.
function Scope:env()
  local env = {}
  if self.contained then
    for _, name in ipairs(BASE) do env[name] = _G[name] end
    env.unpack = env.unpack or core.unpack
    for lib, names in pairs(LIBRARIES) do
      if _G[lib] then
        local t = {}
        for _, name in ipairs(names) do t[name] = _G[lib][name] end
        env[lib] = t
      end
    end
  else
    setmetatable(env, { __index = _G })
    if abi.code and abi.code.track then
      local function add(kind, id, undo)
        if id == nil then return end
        self._byKind[kind .. ":" .. tostring(id)] = self:_record(undo)
      end
      local function forget(kind, id)
        local key = kind .. ":" .. tostring(id)
        local made = self._byKind[key]
        if made then
          self._byKind[key] = nil
          self._made[made] = nil
        end
      end
      for name, fn in pairs(abi.code.track(add, forget)) do env[name] = fn end
    end
  end
  env._G = env
  self._envs[#self._envs + 1] = env
  return env
end

--- Compiles source text to run in an environment. Bytecode is refused.
--- @param source string Lua source text.
--- @param chunkname string The name used in error messages.
--- @param env table From `env()`.
--- @return function The compiled chunk.
--- @raise UNSUPPORTED when the client cannot run source text, or a compile error.
function Scope:load(source, chunkname, env)
  self:_need(nil)
  if not client.client.can("load") then error(errors.CairnUnsupported("scope:load", "load"), 0) end
  if type(source) ~= "string" or source:byte(1) == 27 then error(chunkname .. ": bytecode is refused", 0) end
  local chunk, err = abi.code.load(source, chunkname, env)
  if not chunk then error(err, 0) end
  return chunk
end

--- Stops the scope: removes everything it made and empties its environments. Safe to call twice.
--- @return number How many things were removed.
function Scope:release()
  self._alive = false
  local n = 0
  local ids = {}
  for id in pairs(self._made) do ids[#ids + 1] = id end
  table.sort(ids)
  for i = #ids, 1, -1 do
    local undo = self._made[ids[i]]
    if undo then
      self._made[ids[i]] = nil
      local ok, err = pcall(undo)
      if not ok then self._log("error", self.name .. ": " .. client.text(err)) end
      n = n + 1
    end
  end
  self._byKind = {}
  self._library = nil
  for _, env in ipairs(self._envs) do
    setmetatable(env, nil)
    for k in pairs(env) do env[k] = nil end
  end
  self._envs = {}
  return n
end

--- Makes a scope.
--- @param options table `name` (for messages), `contain` (default true), `allow` (what contained code
--- may do: lines, input, send, commands), `log(level, text)` (default `cairn.log`), `onError(what, message)`,
--- called for every callback error so the owner can act on repeated failures, and `files`, how its own files
--- are read: `read(path)` gives the bytes and `path(path)` the place on disk of a picture, both nil for
--- anything that is not one of them.
--- @return table A `Scope`.
--- @raise UNSUPPORTED when `contain` is wanted and the client cannot contain code.
--- @usage
--- local s = cairn.scope({ name = "guest", allow = { lines = true } })
--- local env = s:env()
--- env.on = function(fn) return s:on("line", fn) end
--- s:load(source, "@guest", env)()
--- s:release()
function M.scope(options)
  return Scope.new(options)
end

return M
