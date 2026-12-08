-- SPDX-License-Identifier: GPL-3.0-or-later
-- data: Computed values, verbs and package data bindings.

local core = require("cairn.core")
local abi = require("cairn.host")

local M = {}

-- ---------------------------------------------------------------------------------------------
-- Computed values and verbs.

--- A computed value: an expression evaluated natively (never Lua). Build one with `computed`.
--- Fields: `expr` (the expression text) and `vars` (name to source).
local Computed = core.class(nil)
M.Computed = Computed

function Computed:_init(expr, vars)
  self.expr = expr
  self.vars = vars or {}
end

--- A computed value. Names without a source resolve to the element's own props and the vars of
--- its frame or ancestors.
--- @param expr string The expression, such as `"hp / maxhp * 100"`.
--- @param vars table|nil Name to source, such as `{ hp = "gmcp:Char.Vitals.hp" }`.
--- @return Computed The computed value.
--- @usage
--- el:bind("value", cairn.computed("hp / maxhp * 100", { hp = "gmcp:Char.Vitals.hp", maxhp = "gmcp:Char.Vitals.maxhp" }))
function M.computed(expr, vars)
  return Computed.new(expr, vars or {})
end

--- A verb: a command sent as player input when pressed. Fields: `template` and `args`.
local Verb = core.class(nil)
M.Verb = Verb

function Verb:_init(template, args)
  self.template = template
  self.args = args or {}
end

--- Makes a verb, a command sent as typed input when pressed.
--- @param template string The command template, with `{name}` placeholders read when pressed.
--- @param args table|nil Values for the placeholders.
--- @return Verb The verb.
--- @usage local v = cairn.verb("look {id}", { id = 7 })
function M.verb(template, args)
  return Verb.new(template, args or {})
end

-- ---------------------------------------------------------------------------------------------
-- Package data.

--- Package data, bound with "data:" sources. The namespace `cairn.data`.
M.data = {}

--- Writes package data at a path.
--- @param path string The data path, such as `"ops.target"`.
--- @param v any The value to store.
--- @usage cairn.data.set("ops.target", 7)
function M.data.set(path, v)
  core.flush()
  abi.wm.data.set(path, v)
end

--- Reads package data at a path.
--- @param path string The data path.
--- @return any The stored value.
--- @usage local t = cairn.data.get("ops.target")
function M.data.get(path)
  return abi.wm.data.get(path)
end

return M
