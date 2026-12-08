-- SPDX-License-Identifier: GPL-3.0-or-later
-- containers: Stack, Grid, Split, Tabs and Frame: containers that lay out their children.

local core = require("cairn.core")
local element = require("cairn.element")
local wm = require("cairn.wm")

local M = {}
local Container = element.Container

--- A stack: children in a column, or in a row with `dir = "row"`.
--- @param props table|nil Layout and style props, plus `dir`.
--- @param ... Element|string|nil The children.
--- @return Container The container.
function M.Stack(props, ...)
  props = props or {}
  local s = Container.new("stack", "stack", core.omit(props, "dir"))
  s:_apply("layout", {})
  if props.dir == "row" then s._layout.dir = "row" else s._layout.dir = "col" end
  return s:add(...)
end

--- Pictures at places (docs/mudart.md, "The canvas"): `viewBox` and `layers`, each `{ key, x, y, w, h, svg | png }`,
--- with click areas (`hits`, which raise "hit") and boxes for anchored children. Change any of them with `set`; a
--- layer that keeps its `key` and picture is only moved.
--- @param props table|nil `viewBox`, `layers`, `hits`, `boxes`, `alt`, and layout and style props.
--- @param ... Element|nil Children; one whose layout has `anchor = id` fills `boxes[id]`.
--- @return Container The canvas.
--- @degrades Its alternative text, on a host without pictures.
--- @usage local c = cairn.Canvas({ viewBox = { 0, 0, 100, 100 }, alt = "plot" })
--- window:add(c)
--- c:set({ layers = { { key = "dot", x = 10, y = 10, w = 20, h = 20, svg = svg } } })
function M.Canvas(props, ...)
  return Container.new("canvas", "canvas", props or {}):add(...)
end

--- A grid: children flow into columns.
--- @param props table|nil Layout and style props, plus `cols` (a count, or a template string).
--- @param ... Element|string|nil The children.
--- @return Container The container.
function M.Grid(props, ...)
  props = props or {}
  local cols = props.cols
  local g = Container.new("grid", "grid", core.omit(props, "cols"))
  local n
  if type(cols) == "number" then
    n = cols
  else
    n = 0
    if cols and cols ~= 0 then
      for _ in string.gmatch(tostring(cols), "%S+") do n = n + 1 end
    end
    if n == 0 then n = 2 end
  end
  g._layout.dir = "grid"
  g._layout.cols = math.floor(n)
  return g:add(...)
end

--- Two children side by side or stacked, with a divider between them.
--- @param props table Props, including `dir` (`"row"` or `"column"`).
--- @param a Element|string|nil The first child.
--- @param b Element|string|nil The second child.
--- @return Container The container.
function M.Split(props, a, b)
  props = props or {}
  local dir = "row"
  if props.dir == "column" then
    dir = "col"
  elseif props.dir then
    dir = props.dir
  end
  local s = Container.new("split", "split", core.merge(props, { dir = dir }))
  return s:add(a, b)
end

--- Pages of which one is shown at a time.
--- @param props table|nil Props.
--- @param ... Element|string|nil The pages, in order.
--- @return Container The container.
function M.Tabs(props, ...)
  return Container.new("tabs", "tabs", props or {}):add(...)
end

--- Themed chrome around a screen: LCARS elbows, bands and nav pills, or a plain border. Strings in
--- top and bottom are templates: {name} reads the frame's vars (bind("vars", ...)).
--- @param props table|nil Props.
--- @param ... Element|string|nil The children.
--- @return Container The frame.
function M.Frame(props, ...)
  local f = Container.new("frame", "frame", props or {})
  f:on("select", function(e)
    if type(e.value) == "string" then wm.wm:show(e.value) end
  end)
  return f:add(...)
end

return M
