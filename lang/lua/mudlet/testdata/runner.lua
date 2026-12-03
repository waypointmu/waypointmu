-- SPDX-License-Identifier: GPL-3.0-or-later
-- A small busted-compatible runner for Mudlet's specs (ours; busted itself is not vendored).
-- describe/context/insulate/expose, it, pending, before_each, after_each, setup/lazy_setup/
-- strict_setup, teardown/lazy_teardown/strict_teardown, finally; assert, spy, stub, mock and
-- match come from luassert. Each test runs inside a luassert snapshot, so spies and stubs it
-- made are reverted afterwards, as busted does.

local assert = require("luassert")
local spy = require("luassert.spy")
local stub = require("luassert.stub")
local mock = require("luassert.mock")
local match = require("luassert.match")

local results = {}
local finals

local function block(name, parent)
  return { name = name, parent = parent, children = {}, before_each = {}, after_each = {}, setup = {}, teardown = {} }
end

local root = block("", nil)
local current = root

local function fullname(b, name)
  local parts = { name }
  while b and b.parent do
    table.insert(parts, 1, b.name)
    b = b.parent
  end
  return table.concat(parts, " ")
end

local function trace(err)
  return debug.traceback(tostring(err), 2)
end

local function describe(name, fn)
  local b = block(name, current)
  table.insert(current.children, { kind = "describe", block = b })
  local prev = current
  current = b
  local ok, err = xpcall(fn, trace)
  current = prev
  if not ok then
    table.insert(b.children, { kind = "error", name = "(describe body)", err = err })
  end
end

local function add(list)
  return function(fn) table.insert(current[list], fn) end
end

local env = {
  describe = describe, context = describe, insulate = describe, expose = describe,
  it = function(name, fn) table.insert(current.children, { kind = "it", name = name, fn = fn }) end,
  pending = function(name) table.insert(current.children, { kind = "pending", name = name }) end,
  before_each = add("before_each"), after_each = add("after_each"),
  setup = add("setup"), lazy_setup = add("setup"), strict_setup = add("setup"),
  teardown = add("teardown"), lazy_teardown = add("teardown"), strict_teardown = add("teardown"),
  finally = function(fn) table.insert(finals, fn) end,
  assert = assert, spy = spy, stub = stub, mock = mock, match = match,
}
for k, v in pairs(env) do _G[k] = v end

local function chain(b, field, outerFirst)
  local list = {}
  while b do
    for i = #b[field], 1, -1 do table.insert(list, 1, b[field][i]) end
    b = b.parent
  end
  if not outerFirst then
    local rev = {}
    for i = #list, 1, -1 do table.insert(rev, list[i]) end
    return rev
  end
  return list
end

local function record(name, status, err)
  table.insert(results, { name = name, status = status, err = err and tostring(err) or nil })
end

local function runIt(b, child)
  local name = fullname(b, child.name)
  local snap = assert:snapshot()
  finals = {}
  local ok, err = true, nil
  for _, f in ipairs(chain(b, "before_each", true)) do
    ok, err = xpcall(f, trace)
    if not ok then break end
  end
  if ok then ok, err = xpcall(child.fn, trace) end
  for _, f in ipairs(chain(b, "after_each", false)) do
    local aok, aerr = xpcall(f, trace)
    if ok and not aok then ok, err = aok, aerr end
  end
  for _, f in ipairs(finals) do pcall(f) end
  snap:revert()
  if ok then record(name, "pass") else record(name, "fail", err) end
end

local function count(b)
  local n = 0
  for _, c in ipairs(b.children) do
    if c.kind == "it" then n = n + 1 elseif c.kind == "describe" then n = n + count(c.block) end
  end
  return n
end

local function failAll(b, err)
  for _, c in ipairs(b.children) do
    if c.kind == "it" then record(fullname(b, c.name), "fail", err)
    elseif c.kind == "describe" then failAll(c.block, err) end
  end
end

local function run(b)
  for _, f in ipairs(b.setup) do
    local ok, err = xpcall(f, trace)
    if not ok then
      failAll(b, "setup failed: " .. tostring(err))
      return
    end
  end
  for _, c in ipairs(b.children) do
    if c.kind == "describe" then run(c.block)
    elseif c.kind == "it" then runIt(b, c)
    elseif c.kind == "pending" then record(fullname(b, c.name), "pending")
    elseif c.kind == "error" then record(fullname(b, c.name), "error", c.err) end
  end
  for _, f in ipairs(b.teardown) do pcall(f) end
end

-- __runSpec(source, chunkname): collect and run one spec file; returns the results table.
function __runSpec(src, chunk)
  local fn, err = loadstring(src, chunk)
  if not fn then
    record(chunk, "error", err)
    return results
  end
  local ok, lerr = xpcall(fn, trace)
  if not ok then record(chunk .. " (file body)", "error", lerr) end
  run(root)
  return results
end
