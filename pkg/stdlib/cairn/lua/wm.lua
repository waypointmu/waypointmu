-- SPDX-License-Identifier: GPL-3.0-or-later
-- wm: The WindowManager, one per world, and the shared wm instance.

local core = require("cairn.core")
local abi = require("cairn.host")
local windowmod = require("cairn.window")
local screenmod = require("cairn.screen")
local thememod = require("cairn.theme")

local M = {}
local Window = windowmod.Window
local windows = windowmod.windows
local Screen = screenmod.Screen
local Theme = thememod.Theme

--- The screens of this package, by name.
--- @internal Shared between modules; not part of the public API.
local screens = {}

--- The WindowManager: one per world, shared by every display. Its methods are called with a colon,
--- as `cairn.wm:window(opts, ...)`.
local WindowManager = core.class(nil)
M.WindowManager = WindowManager

--- @internal
function WindowManager:_init()
  self._handlers = {}
  self._subscribed = false
  self._console = nil
end

--- The game text: always present, never removable. Read-only.
WindowManager._getters.console = function(self)
  if not self._console then
    local c = abi.wm.info().console
    self._console = Window.new({ id = c.id }, c)
    windows[c.id] = self._console
  end
  return self._console
end

--- The current theme. Read-only.
WindowManager._getters.theme = function()
  return Theme.new(abi.wm.theme.get().current)
end

--- The display heads, each with its size. Read-only.
WindowManager._getters.heads = function()
  return abi.wm.info().heads or {}
end

--- The current screen. Read-only.
WindowManager._getters.current = function()
  local name = abi.wm.info().current
  return screens[name] or Screen.new(name)
end

--- Makes a theme current.
--- @param t Theme|string The theme, or its name.
function WindowManager:setTheme(t)
  core.flush()
  if type(t) == "string" then
    abi.wm.theme.set(t)
  else
    abi.wm.theme.set(t.name)
  end
end

--- Creates or returns a screen. `build` runs once, when the screen is created.
--- @param name string The screen's name.
--- @param build function|nil Called with the new screen.
--- @return Screen The screen.
function WindowManager:screen(name, build)
  local s = screens[name]
  if not s then
    abi.wm.screen(name)
    s = Screen.new(name)
    screens[name] = s
    if build then build(s) end
  end
  return s
end

--- Switches the visible screen, for one display or for all.
--- @param s Screen|string The screen, or its name.
--- @param head string|nil The head, optional.
function WindowManager:show(s, head)
  core.flush()
  local name = s
  if type(s) ~= "string" then name = s.name end
  abi.wm.show(name, head or "")
  for _, sc in pairs(screens) do
    if sc.frame then sc.frame:_set("current", name) end
  end
end

--- Opens a window on the current screen.
--- @param opts table The window options (`id`, `title`, `surface`, `size`, ...).
--- @param ... Element|string|nil The window's children.
--- @return Window The window.
function WindowManager:window(opts, ...)
  local w = Window.new(opts)
  w:add(...)
  return w:_open()
end

--- Finds an element or window of this package by id.
--- @param id string The id.
--- @return Element|Window|nil The element or window, or nil.
function WindowManager:find(id)
  if id == "console" then return self.console end
  return windows[id] or core.registry[id]
end

--- Subscribes to window-manager events and to element events that bubble up. The events are
--- `window`, `screen`, `focus`, `theme` and `head`.
--- @param ev string The event name.
--- @param fn function The listener, called with the event table.
--- @return function A function that removes the listener.
function WindowManager:on(ev, fn)
  self:_subscribe()
  local l = self._handlers[ev]
  if not l then
    l = {}
    self._handlers[ev] = l
  end
  table.insert(l, fn)
  return function()
    for i, f in ipairs(l) do
      if f == fn then
        table.remove(l, i)
        return
      end
    end
  end
end

--- @internal
function WindowManager:_subscribe()
  if self._subscribed then return end
  self._subscribed = true
  abi.wm.on(function(e) self:_wmEvent(e) end)
end

--- @internal
function WindowManager:_wmEvent(e)
  if e.kind == "window" and e.detail == "close" then
    local w = windows[e.window]
    if w then w:_closed() end
  end
  self:_emit({ type = e.kind, target = nil, value = e, head = e.head, stopPropagation = core.noop })
end

--- @internal
function WindowManager:_emit(e)
  local l = self._handlers[e.type]
  if l then
    for _, fn in ipairs(l) do fn(e) end
  end
end

--- Runs `fn` and sends its changes as one batch now.
--- @param fn function The changes to make.
function WindowManager:batch(fn)
  core.batch(fn)
end

--- The window manager: one per world, shared by every display.
--- @usage cairn.wm:on("theme", function(e) ... end)
M.wm = WindowManager.new()
core.hooks.wm = M.wm
M.wm:_subscribe()

return M
