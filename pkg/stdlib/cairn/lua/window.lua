-- SPDX-License-Identifier: GPL-3.0-or-later
-- window: Windows: surfaces, z-order and focus, managed by the window manager.

local core = require("cairn.core")
local abi = require("cairn.host")
local element = require("cairn.element")

local M = {}
local Container = element.Container
local len = element.len

--- The windows of this package, by window id.
--- @internal Shared between modules; not part of the public API.
local windows = {}
M.windows = windows

--- @internal The spec of a window as the host reads it: sizes and positions as wire lengths.
local function specOf(o)
  local function size(s)
    if s then return { w = len(s.w), h = len(s.h) } end
    return nil
  end
  local spec = core.copy(o)
  spec.size = size(o.size)
  spec.min = size(o.min)
  spec.max = size(o.max)
  if o.at then spec.at = { x = len(o.at.x), y = len(o.at.y) } end
  if o.variants then
    spec.variants = {}
    for k, v in pairs(o.variants) do spec.variants[k] = specOf(v) end
  end
  return spec
end
M.specOf = specOf

--- A window: a container with a surface, z-order and focus, managed by the WindowManager.
--- Fields: `windowId` (its id in the window manager). Properties: `title`, `surface` (read and
--- write), `z` (read).
local Window = core.class(Container)
M.Window = Window

--- @internal
function Window:_init(opts, existing)
  -- The root's id is unique per window: animation and element calls name nodes by id alone. The
  -- key is the window's id when given, else a generated one (the host assigns the id later, in
  -- wm.window, after the node is built).
  local key
  if existing then
    key = existing.id
  else
    key = opts.id or ("w" .. element.nextSeq())
  end
  Container._init(self, "window", "stack", { id = "root:" .. key })
  core.registry[self.id] = nil
  self._layout.dir = "col"
  self._opts = core.copy(opts)
  if existing then
    self.windowId = existing.id
  else
    self.windowId = opts.id or ""
  end
  if existing then self:_mount(existing.tree) end
end

--- @internal Opens the window in the window manager and mounts its tree.
function Window:_open()
  core.flush()
  local r = abi.wm.window(specOf(self._opts), self:_node())
  self.windowId = r.id
  self:_mount(r.tree)
  windows[self.windowId] = self
  return self
end

function Window:_info()
  for _, w in ipairs(abi.wm.info().windows) do
    if w.id == self.windowId then return w end
  end
  return {}
end

--- The window's title. Setting it changes the title bar.
Window._getters.title = function(self) return self:_info().title end
Window._setters.title = function(self, t)
  self._opts.title = t
  abi.wm.op(self.windowId, "title", t)
end

--- The window's surface: tile, dock, float, tab, overlay, fullscreen or window.
Window._getters.surface = function(self) return self:_info().surface end
Window._setters.surface = function(self, s)
  self._opts.surface = s
  abi.wm.op(self.windowId, "surface", s)
end

--- The window's stacking order. Read-only.
Window._getters.z = function(self) return self:_info().z end

--- Minimises the window.
function Window:minimise()
  abi.wm.op(self.windowId, "minimise")
end

--- Restores a minimised or maximised window.
function Window:restore()
  abi.wm.op(self.windowId, "restore")
end

--- Maximises the window.
function Window:maximise()
  abi.wm.op(self.windowId, "maximise")
end

--- Raises the window above the others.
function Window:raise()
  abi.wm.op(self.windowId, "raise")
end

--- Gives the window the focus on a head.
--- @param head string|nil The head, optional.
function Window:focus(head)
  abi.wm.focus(self.windowId, head or "")
end

--- Docks the window to an edge of its screen.
--- @param edge string `"left"`, `"right"`, `"top"` or `"bottom"`.
--- @param size table|nil A size `{ w = ..., h = ... }` to set as well (see `resize`).
function Window:dockTo(edge, size)
  self._opts.surface, self._opts.dock = "dock", edge
  abi.wm.op(self.windowId, "dock", edge)
  if size then self:resize(size) end
end

--- Floats the window at a position, or where it is.
--- @param at table|nil The position `{ x = ..., y = ... }`, or nil to float where it is.
function Window:float(at)
  local pos = nil
  if at then pos = { x = len(at.x), y = len(at.y) } end
  self._opts.surface = "float"
  if at then self._opts.at = at end
  abi.wm.op(self.windowId, "float", pos)
end

--- Sets the window's size. A side left out stays. For a docked window the host takes it as a proposal: a depth the
--- player set wins. Where the window is now (surface, dock, tab group) is kept.
--- @param size table `{ w = "26%", h = "40%" }`.
--- @return Window This window.
function Window:resize(size)
  local now = self:_info()
  local spec = now.spec or {}
  local o = self._opts
  o.surface = spec.surface or now.surface or o.surface
  o.dock = spec.dock or now.dock or o.dock
  o.tabGroup = spec.tabGroup or o.tabGroup
  local old = o.size or {}
  o.size = { w = size.w or old.w, h = size.h or old.h }
  abi.wm.op(self.windowId, "spec", specOf(o))
  return self
end

--- Puts the window in a tab group with another window.
--- @param other Window The other window.
function Window:tabWith(other)
  abi.wm.op(self.windowId, "tab", other.windowId)
end

--- Closes the window.
function Window:close()
  core.flush()
  abi.wm.op(self.windowId, "close")
end

--- Window variants change its surface, dock or size per display.
--- @param v table Variant name to window options.
--- @return Window This window.
function Window:variants(v)
  self._opts.variants = v
  abi.wm.op(self.windowId, "spec", specOf(self._opts))
  return self
end

--- @internal The window was closed by the host: forget it and tell its listeners.
function Window:_closed()
  windows[self.windowId] = nil
  self:_unmount()
  self:_emit({ type = "close", target = self, value = nil, stopPropagation = core.noop })
end

return M
