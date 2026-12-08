-- SPDX-License-Identifier: GPL-3.0-or-later
-- screen: Screens: a named arrangement with an optional frame and a tiling root.

local core = require("cairn.core")
local abi = require("cairn.host")
local windowmod = require("cairn.window")

local M = {}
local windows = windowmod.windows

--- A named arrangement, like a space: an optional frame and a tiling root. Field: `name`.
--- Property: `frame` (read and write; nil removes it).
local Screen = core.class(nil)
M.Screen = Screen

--- @internal
function Screen:_init(name)
  self.name = name
  self._frame = nil
end

--- The screen's frame: themed chrome around its panels, or nil. Setting it replaces the frame.
Screen._getters.frame = function(self) return self._frame end
Screen._setters.frame = function(self, f)
  core.flush()
  if self._frame then self._frame:_unmount() end
  self._frame = f
  local tree = abi.wm.frame(self.name, f and f:_node() or nil)
  if f and tree then
    f:_mount(tree)
    f:_set("current", core.hooks.wm.current.name)
  end
end

--- Sets the tiling root: windows in a row or a column (the console may be one of them).
--- @param dir string `"row"` or `"column"`.
--- @param ... Window The windows, in order.
--- @return Screen This screen.
function Screen:tile(dir, ...)
  core.flush()
  local ws = { ... }
  local ids = {}
  for i = 1, select("#", ...) do ids[i] = ws[i].windowId end
  abi.wm.tile(self.name, dir == "row" and "row" or "column", ids)
  return self
end

--- The windows on this screen, in order. Read-only.
Screen._getters.windows = function(self)
  local out = {}
  for _, w in ipairs(abi.wm.info().windows) do
    if w.screen == self.name and windows[w.id] then out[#out + 1] = windows[w.id] end
  end
  return out
end

--- Removes the screen's frame. The screen and its windows are kept.
--- @usage screen:dispose()
function Screen:dispose()
  self.frame = nil
end

return M
