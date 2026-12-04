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
  -- pending() inside a running test marks that test pending and ends it, as busted does
  pending = function(name)
    if __inTest then error({ __pending = name or true }, 0) end
    table.insert(current.children, { kind = "pending", name = name })
  end,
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

-- unwind is the clean-up of the test running now: its finally() callbacks, the after_each chain
-- and the snapshot revert. The harness calls it through __abortTest when it had to stop the test
-- (a timeout), so a test cut off half way still restores what its before_each changed, as busted
-- runs after_each for a test that errored, and the tests after it start from the same state.
local unwind

-- runIt runs one test: the before_each chain, the test, the after_each chain, inside a luassert
-- snapshot. A block whose setup failed fails its tests without running them.
local function runIt(b, child)
  local name = fullname(b, child.name)
  local p = b
  while p do
    if p.failed then
      record(name, "fail", p.failed)
      return
    end
    p = p.parent
  end
  local snap = assert:snapshot()
  finals = {}
  unwind = function()
    unwind = nil
    __inTest = false
    for _, f in ipairs(finals) do pcall(f) end
    for _, f in ipairs(chain(b, "after_each", false)) do pcall(f) end
    snap:revert()
  end
  local ok, err = true, nil
  for _, f in ipairs(chain(b, "before_each", true)) do
    ok, err = xpcall(f, trace)
    if not ok then break end
  end
  local isPending = false
  if ok then
    __inTest = true
    ok, err = xpcall(child.fn, function(e)
      if type(e) == "table" and e.__pending then
        isPending = true
        return e
      end
      return trace(e)
    end)
    __inTest = false
  end
  unwind = nil
  -- busted runs a test's finally() callbacks as the test ends, before the after_each blocks
  for _, f in ipairs(finals) do pcall(f) end
  for _, f in ipairs(chain(b, "after_each", false)) do
    local aok, aerr = xpcall(f, trace)
    if ok and not aok then ok, err = aok, aerr end
  end
  snap:revert()
  if isPending then record(name, "pending")
  elseif ok then record(name, "pass") else record(name, "fail", err) end
end

-- plan flattens the tree into steps run in busted's order: a block's setup, its children, its
-- teardown. Each step is a function the harness calls on its own (spec_test.go), so each test
-- gets its own time and memory budget and a hung test fails alone.
local function plan(b, steps)
  table.insert(steps, { name = fullname(b, "(setup)"), fn = function()
    for _, f in ipairs(b.setup) do
      local ok, err = xpcall(f, trace)
      if not ok then
        b.failed = "setup failed: " .. tostring(err)
        return
      end
    end
  end })
  for _, c in ipairs(b.children) do
    if c.kind == "describe" then plan(c.block, steps)
    elseif c.kind == "it" then
      table.insert(steps, { name = fullname(b, c.name), test = true, fn = function() runIt(b, c) end })
    elseif c.kind == "pending" then
      table.insert(steps, { name = fullname(b, c.name), fn = function() record(fullname(b, c.name), "pending") end })
    elseif c.kind == "error" then
      table.insert(steps, { name = fullname(b, c.name), fn = function() record(fullname(b, c.name), "error", c.err) end })
    end
  end
  table.insert(steps, { name = fullname(b, "(teardown)"), fn = function()
    for _, f in ipairs(b.teardown) do pcall(f) end
  end })
end

-- __planSpec(source, chunkname): load one spec file, collect its tree and return the steps
-- ({name, fn, test}); __results() returns what the steps recorded, __record(name, status, err)
-- records a step the harness had to abort (a timeout), after __abortTest() has cleaned up after it.
function __planSpec(src, chunk)
  local steps = {}
  local fn, err = loadstring(src, chunk)
  if not fn then
    table.insert(steps, { name = chunk, fn = function() record(chunk, "error", err) end })
    return steps
  end
  local ok, lerr = xpcall(fn, trace)
  if not ok then record(chunk .. " (file body)", "error", lerr) end
  plan(root, steps)
  return steps
end

function __results() return results end

function __record(name, status, err) record(name, status, err) end

-- __abortTest() runs the clean-up of a test the harness stopped (unwind); nothing when no test
-- was cut off.
function __abortTest()
  if unwind then unwind() end
end
