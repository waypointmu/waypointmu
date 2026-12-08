-- SPDX-License-Identifier: GPL-3.0-or-later
-- from: Plain table trees: build objects from a spec.

local core = require("cairn.core")
local containers = require("cairn.containers")
local widgets = require("cairn.widgets")
local wm = require("cairn.wm")

local M = {}

--- The factory for each kind name in a tree.
--- @internal Shared between modules; not part of the public API.
local factories = {
  stack = containers.Stack,
  grid = containers.Grid,
  tabs = containers.Tabs,
  frame = containers.Frame,
  console = widgets.Console,
  label = widgets.Label,
  gauge = widgets.Gauge,
  button = widgets.Button,
  input = widgets.Input,
  list = widgets.List,
  tree = widgets.Tree,
  table = widgets.Table,
  map = widgets.Map,
  radar = widgets.Radar,
  image = widgets.Image,
  scene = widgets.Scene,
  editor = widgets.Editor,
  elbow = widgets.Elbow,
  band = widgets.Band,
}
M.factories = factories

--- Builds objects from a plain table tree, such as
--- `{ window = {...}, children = { { label = {...} } } }`, and returns the root.
--- @param spec table The tree. A `window` key makes a window; a kind key (`stack`, `label`, ...)
--- makes an element; `children` are the child specs; `bind` maps props to sources.
--- @return Element|Window The root.
--- @raise A string error for an unknown kind.
--- @usage
--- local root = cairn.from({ window = { id = "map", title = "Map" },
---   children = { { label = { text = "Hello" } } } })
function M.from(spec)
  local kids = {}
  for i, c in ipairs(spec.children or {}) do kids[i] = M.from(c) end
  if spec.window then return wm.wm:window(spec.window, core.unpack(kids)) end
  local kind = nil
  for k in pairs(spec) do
    if factories[k] then
      kind = k
      break
    end
  end
  if not kind then error("wpmu.ui.from: unknown element", 2) end
  local el = factories[kind](spec[kind] or {}, core.unpack(kids))
  for prop, src in pairs(spec.bind or {}) do el:bind(prop, src) end
  return el
end

return M
