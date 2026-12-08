-- SPDX-License-Identifier: GPL-3.0-or-later
-- workspace: Workspaces: one full-screen environment for the front ends.

local core = require("cairn.core")
local abi = require("cairn.host")
local element = require("cairn.element")

local M = {}
local Element = element.Element
local len = element.len

--- A full-screen environment with panes, a status line and menus. Methods are called with a colon.
--- Field: `elements`, the elements of the workspace's panes. Property: `title` (write).
local Workspace = core.class(nil)
M.Workspace = Workspace

--- @internal
function Workspace:_init(tree)
  self.tree = tree
  self.elements = {}
  self._handlers = {}
end

--- Subscribes to the workspace's events.
--- @param ev string The event name.
--- @param fn function The listener.
--- @return function A function that removes the listener.
function Workspace:on(ev, fn)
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
function Workspace:_event(e)
  local ty = (string.gsub(e.name, "^workspace%.", ""))
  local evt = { type = ty, value = e.value }
  if ty == "command" then evt.command = e.value end
  for _, fn in ipairs(self._handlers[ty] or {}) do fn(evt) end
end

--- Finds an element of the workspace's package by id.
--- @param id string The element's id.
--- @return Element|nil The element, or nil.
function Workspace:find(id)
  return core.registry[id]
end

--- Sets the status line text for a segment.
--- @param id string The segment id.
--- @param text string The text.
function Workspace:status(id, text)
  abi.workspace.call(self.tree, "status", id, text)
end

--- Sets the workspace's title.
--- @param t string The title.
Workspace._setters.title = function(self, t)
  abi.workspace.call(self.tree, "title", t)
end

--- Enables or disables a menu command.
--- @param command string The command.
--- @param on boolean Whether it is enabled.
function Workspace:enable(command, on)
  abi.workspace.call(self.tree, "enable", command, on)
end

--- Gives a pane the focus.
--- @param pane string The pane's id.
function Workspace:focus(pane)
  abi.workspace.call(self.tree, "focus", pane)
end

--- Closes the workspace.
function Workspace:close()
  abi.workspace.call(self.tree, "close")
end

--- Asks the player for a line of text. The answer comes to `callback`, which is called once:
--- with the text, or with nil if the player cancelled.
--- @param label string The question.
--- @param def string|nil The default answer.
--- @param callback function Called with the answer, or nil.
function Workspace:prompt(label, def, callback)
  core.flush()
  local settled = false
  local r = abi.workspace.call(self.tree, "prompt", label, def or "", function(v, ok)
    if settled then return end
    settled = true
    callback(ok and v or nil)
  end)
  -- A host that returns nothing did not show the prompt: it is cancelled at once.
  if r == nil and not settled then
    settled = true
    callback(nil)
  end
end

--- Asks the player to confirm. The answer comes to `callback`, called once with true or false.
--- @param text string The question.
--- @param callback function Called with the answer, a boolean.
function Workspace:confirm(text, callback)
  core.flush()
  local settled = false
  local r = abi.workspace.call(self.tree, "confirm", text, function(ok)
    if settled then return end
    settled = true
    callback(ok == true)
  end)
  -- A host that returns nothing did not show the confirm: it is cancelled at once.
  if r == nil and not settled then
    settled = true
    callback(false)
  end
end

-- The pane tree and the elements it holds, for `workspace`. Appends each element to `els`.
local function paneOf(p, els)
  if p.element then
    els[#els + 1] = p.element
    return { id = p.id, node = p.element:_node() }
  end
  local dir = "row"
  if p.dir == "column" then
    dir = "col"
  elseif p.dir then
    dir = p.dir
  end
  local sizes, children = {}, {}
  for i, c in ipairs(p.children or {}) do
    sizes[i] = len(c.size) or "1fr"
    children[i] = paneOf(c, els)
  end
  return { id = p.id or "", dir = dir, sizes = sizes, children = children }
end

--- Opens a workspace: full screen on WaypointMU (F2 peeks at the game), a window or tab in a GUI.
--- @param spec table `{ id, title, menus, panes, status, }`. `menus` is a list of
--- `{ label, items = { { label, key, command, sep } } }`; `panes` is a tree of
--- `{ id, dir, children = {...}, size }` with `element` on each leaf; `status` is a list of
--- `{ id, text }` or a status bar element.
--- @return Workspace The workspace.
function M.workspace(spec)
  core.flush()
  local els = {}
  local keymap = {}
  local menus = {}
  for mi, m in ipairs(spec.menus or {}) do
    local items = {}
    for ii, it in ipairs(m.items or {}) do
      if it.key and it.command then keymap[it.key] = it.command end
      items[ii] = { label = it.label, cmd = it.command or "", key = it.key or "", sep = it.sep and true or false }
    end
    menus[mi] = { label = m.label, items = items }
  end
  local status = {}
  if core.isa(spec.status, Element) then
    status = spec.status._props.segments or {}
  elseif type(spec.status) == "table" then
    status = spec.status
  end
  local segs = {}
  for i, s in ipairs(status) do segs[i] = { id = s.id or "", text = s.text or "" } end

  local ws = nil
  local tree = abi.workspace.open({
    id = spec.id or "",
    title = spec.title,
    menus = menus,
    panes = paneOf(spec.panes, els),
    status = segs,
    keymap = keymap,
  }, function(e)
    if ws then ws:_event(e) end
  end)
  ws = Workspace.new(tree)
  for _, el in ipairs(els) do
    el:_mount(tree)
    ws.elements[#ws.elements + 1] = el
  end
  return ws
end

return M
