-- SPDX-License-Identifier: GPL-3.0-or-later
-- core: Shared state: the class helper, the batching queue, the element registry, the dispatch of
-- UI events and the host hooks. Every other module imports from here.
--
-- Lua 5.1 (gopher-lua) and Lua 5.4 (GMCP+ 3.3.12) differ in a few library functions. The
-- differences are handled here and nowhere else (docs/conformance.md, "Language").

local abi = require("cairn.host")

local M = {}

-- ---------------------------------------------------------------------------------------------
-- Compatibility (see docs/conformance.md).

--- @internal Table unpacking: `unpack` in Lua 5.1, `table.unpack` in Lua 5.4.
M.unpack = unpack or table.unpack

--- @internal A number as text, the way JavaScript writes it: `%.14g`, with no `.0` on whole numbers
--- (Lua 5.4's tostring adds one, Lua 5.1's does not).
function M.numstr(n)
  return string.format("%.14g", n)
end

--- @internal A nullish default: `v` unless it is nil, then `d`. Unlike `v or d`, a false or zero
--- `v` is kept.
function M.nullish(v, d)
  if v == nil then return d end
  return v
end

--- @internal A shallow copy of a table.
function M.copy(t)
  local r = {}
  for k, v in pairs(t) do r[k] = v end
  return r
end

--- @internal A shallow copy of `t` without the listed keys.
function M.omit(t, ...)
  local drop = {}
  local n = select("#", ...)
  local keys = { ... }
  for i = 1, n do drop[keys[i]] = true end
  local r = {}
  for k, v in pairs(t) do
    if not drop[k] then r[k] = v end
  end
  return r
end

--- @internal `a` with the keys of `b` copied over it (b wins), as `{...a, ...b}` in JavaScript.
function M.merge(a, b)
  local r = M.copy(a)
  for k, v in pairs(b or {}) do r[k] = v end
  return r
end

--- @internal A function that does nothing, for handlers that stop nothing.
function M.noop() end

-- ---------------------------------------------------------------------------------------------
-- Classes. A class is a table; its instances carry it as their metatable. Properties are
-- accessors: `_getters[name]` and `_setters[name]` run on reads and writes, as JavaScript's get
-- and set do. Methods are looked up through the `super` chain.

local function accessor(cls, field, k)
  local c = cls
  while c do
    local t = rawget(c, field)
    if t then
      local f = t[k]
      if f then return f end
    end
    c = rawget(c, "super")
  end
  return nil
end

local function method(cls, k)
  local c = cls
  while c do
    local v = rawget(c, k)
    if v ~= nil then return v end
    c = rawget(c, "super")
  end
  return nil
end

--- @internal Makes a class. Instances are made with `Class.new(...)`, which calls `_init`.
function M.class(parent)
  local C = { super = parent, _getters = {}, _setters = {} }
  C.__index = function(obj, k)
    local g = accessor(C, "_getters", k)
    if g then return g(obj) end
    return method(C, k)
  end
  C.__newindex = function(obj, k, v)
    local s = accessor(C, "_setters", k)
    if s then
      s(obj, v)
    else
      rawset(obj, k, v)
    end
  end
  C.new = function(...)
    local obj = setmetatable({}, C)
    obj:_init(...)
    return obj
  end
  if parent then setmetatable(C, { __index = parent }) end
  return C
end

--- @internal True when `obj` is an instance of `cls` or of a subclass of it.
function M.isa(obj, cls)
  if type(obj) ~= "table" then return false end
  local c = getmetatable(obj)
  while c do
    if c == cls then return true end
    c = rawget(c, "super")
  end
  return false
end

-- ---------------------------------------------------------------------------------------------
-- Batching. Patches for one tree go to the host as one list. There is no microtask in this
-- runtime, so a patch is sent at the end of the call that queued it, unless the caller wraps
-- several changes in `batch`, which sends them together (docs/conformance.md, "Batching").

local pending = {} -- tree -> list of patches
local order = {} -- tree names, in the order they were first queued
local batchDepth = 0
local scheduled = false -- a flush is already waiting in `deferred`
local deferred = {} -- functions to run when the outermost batch ends, first in first out (see `defer`)

--- @internal Shared between modules; not part of the public API.
function M.queue(tree, patches)
  local l = pending[tree]
  if not l then
    l = {}
    pending[tree] = l
    order[#order + 1] = tree
  end
  for _, p in ipairs(patches) do l[#l + 1] = p end
  if batchDepth == 0 then
    M.flush()
  elseif not scheduled then
    -- inside a batch the flush is one more step of the end-of-batch queue, as a microtask is in cairn-js
    scheduled = true
    deferred[#deferred + 1] = M.flush
  end
end

--- Sends every queued patch now, one batch per tree.
--- @usage cairn.flush()
function M.flush()
  scheduled = false
  if #order == 0 then return end
  local trees, lists = order, pending
  order = {}
  pending = {}
  for _, tree in ipairs(trees) do
    local ok, err = pcall(function() abi.wm.patch(tree, lists[tree]) end)
    if not ok then abi.log("error", "cairn: " .. tostring(err)) end
  end
end

--- Runs `fn`, then sends all the changes it queued as one batch per tree. Nests safely. Work that
--- was deferred with `cairn.layout`'s helpers (a layout's refresh, art calls after a mount) runs when
--- the outermost batch ends, in the order it was deferred, before the last flush.
--- @param fn function The changes to make.
--- @usage
--- cairn.wm:batch(function() a.text = "x"; b.text = "y" end)
function M.batch(fn)
  batchDepth = batchDepth + 1
  local ok, err = pcall(fn)
  batchDepth = batchDepth - 1
  if batchDepth == 0 then M.drain() else M.flush() end
  if not ok then error(err, 0) end
end

--- @internal Runs `fn` after the current turn: when the outermost `batch` ends (in order, with the
--- flush of the patches queued before it), or at once when no batch is running. This is cairn-js's
--- `queueMicrotask`, which a runtime without an event loop does not have.
function M.defer(fn)
  if batchDepth > 0 then
    deferred[#deferred + 1] = fn
  else
    fn()
  end
end

--- @internal Runs the deferred functions, first in first out, then sends what is left. Called at the end
--- of the outermost batch; patches queued by a deferred function are sent together at the end.
function M.drain()
  batchDepth = batchDepth + 1
  local i = 1
  while i <= #deferred do
    local fn = deferred[i]
    i = i + 1
    local ok, err = pcall(fn)
    if not ok then abi.log("error", "cairn: " .. tostring(err)) end
  end
  deferred = {}
  batchDepth = batchDepth - 1
  M.flush()
end

-- ---------------------------------------------------------------------------------------------
-- Events.

--- @internal Shared between modules; not part of the public API.
M.uiToApi = { click = "click", pick = "pick", select = "select", change = "change", submit = "submit", toggle = "toggle", resize = "resize", key = "key", link = "link" }

--- @internal Shared between modules; not part of the public API.
M.byNode = {} -- "tree|node" -> element
--- @internal Shared between modules; not part of the public API.
M.registry = {} -- user and generated ids -> element (this package only)

local dispatcherId = nil
--- @internal Shared between modules; not part of the public API.
function M.dispatcher()
  if dispatcherId == nil then dispatcherId = abi.callback(M.onUIEvent) end
  return dispatcherId
end

local catalogue = nil
--- @internal Shared between modules; not part of the public API.
function M.eventsOf(widget)
  if catalogue == nil then catalogue = abi.catalogue() end
  return catalogue[widget] or {}
end

--- @internal Shared between modules; not part of the public API.
function M.onUIEvent(e)
  local el = M.byNode[tostring(e.tree) .. "|" .. tostring(e.node)]
  local stopped = false
  -- A host click is a "click" event. "press" is the older name for the same gesture, so a click
  -- also reaches the listeners that asked for "press". Each name gets its own event table.
  local types = { M.uiToApi[e.name] or e.name }
  if e.name == "click" then types[2] = "press" end
  local function eventOf(t)
    local evt = { type = t, target = el, value = e.value }
    function evt:stopPropagation()
      stopped = true
    end
    if t == "pick" then evt.contact = e.value end
    if t == "select" then evt.item = e.value end
    return evt
  end
  local cur = el
  while cur and not stopped do
    for _, t in ipairs(types) do
      if stopped then break end
      cur:_emit(eventOf(t))
    end
    cur = cur.parent
  end
  for _, t in ipairs(types) do
    if stopped then break end
    M.hooks.wm:_emit(eventOf(t))
  end
end

--- @internal Filled in by the modules that own these: label by widgets, wm by wm.
M.hooks = { label = nil, wm = nil }

return M
