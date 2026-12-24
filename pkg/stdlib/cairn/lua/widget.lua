-- SPDX-License-Identifier: GPL-3.0-or-later
-- widget: cairn.widget, real widgets in a few lines (design: plans/cairn-widget-set-20261222.md). The twin of cairn-js
-- src/widget.ts: the same options, methods and WidgetInfo. Each call builds the widget's layout from the layout-core
-- templates (transcribed below: cairn cannot require layout-core, and tests/vectors/widget/templates.json, the golden file
-- of layout-core, holds the two to the same bytes), opens a window for it with cairn.wm:window, feeds it from its sources
-- (game lines, GMCP, the store, a timer) and owns its lifecycle.
--
-- Lua differences: `cairn.widget.log{...}` takes a table, methods take a colon (`w:set(...)`), a log's `match` is words (a
-- list), a Lua pattern (a string) or a function, `gag` raises UNSUPPORTED (no cairn.triggers.add on this host), and a store
-- source loads through a callback.

local core = require("cairn.core")
local abi = require("cairn.host")
local errors = require("cairn.errors")
local client = require("cairn.client")
local services = require("cairn.services")
local layoutmod = require("cairn.layout")
local wmmod = require("cairn.wm")
local json = require("cairn.json")

local M = {}

local KINDS = { log = true, text = true, bars = true, list = true, buttons = true }

local function bad(message)
  return errors.CairnError("BAD_OPTION", message)
end

local function fail(message)
  error(bad(message), 0)
end

local function text(v)
  return client.text(v)
end

local function warn(...)
  client.log("warn", table.concat({ ... }))
end

-- ---------------------------------------------------------------------------------------------
-- The templates (a transcription of layout-core src/widgets.ts).

local function safeId(id)
  return (string.gsub(tostring(id), "[^%w_%-]", "_"))
end
local function layoutId(id) return "cw-" .. safeId(id) end
local function dataName(id) return "CW_" .. safeId(id) end
local function windowId(id) return "widget." .. safeId(id) end

local function esc(s)
  s = tostring(s)
  s = string.gsub(s, "&", "&amp;")
  s = string.gsub(s, "<", "&lt;")
  s = string.gsub(s, ">", "&gt;")
  s = string.gsub(s, '"', "&quot;")
  s = string.gsub(s, "'", "&apos;")
  return s
end

local function roleOf(kind, s)
  local r = (s.role == nil or s.role == "") and "chat" or tostring(s.role)
  if not string.find(r, "^[a-z][a-z0-9%-]*$") then
    fail('role "' .. r .. '" is not a style role name (lower-case letters, digits, -)')
  end
  return r
end

--- @internal The layout XML of a widget of this kind.
local function widgetXml(kind, s)
  local lid = layoutId(s.id)
  local dn = dataName(s.id)
  local title = (s.title == nil or s.title == "") and s.id or s.title
  local r = roleOf(kind, s)
  local lines = { '    <vbox id="body" weight="1" gap="6px" style="widget ' .. r .. '" label="' .. esc(title) .. '">' }
  local function add(l) lines[#lines + 1] = l end
  if kind == "log" then
    add('      <log id="lines" weight="1" style="messages" label="' .. esc(title) .. '" rows="{@' .. dn .. ':rows}"/>')
  elseif kind == "text" then
    add('      <label id="text" weight="1" label="' .. esc(title) .. '" text="{@' .. dn .. ':text}"/>')
  elseif kind == "bars" then
    add('      <vbox id="bars" gap="4px" style="meters">')
    local seen = {}
    for _, b in ipairs(s.bars or {}) do
      if type(b.id) ~= "string" or not string.find(b.id, "^[%w_%-]+$") then fail('bar id "' .. tostring(b.id) .. '" must be letters, digits, _ or -') end
      if seen[b.id] then fail('bar id "' .. b.id .. '" is used twice') end
      seen[b.id] = true
      if b.colour ~= nil and b.colour ~= "" and not string.find(b.colour, "^[a-z][a-z0-9 %-]*$") then
        fail('colour "' .. tostring(b.colour) .. '" must be the name of a style role such as "mana" or "danger", not a colour value')
      end
      local style = (b.colour and b.colour ~= "") and (' style="' .. esc(b.colour) .. '"') or ""
      add('        <gauge id="bar-' .. b.id .. '" text="' .. esc(b.label or b.id) .. '"' .. style .. ' value="{@' .. dn .. ":bars." .. b.id .. '.value}" max="{@' .. dn .. ":bars." .. b.id .. '.max}"/>')
    end
    add("      </vbox>")
  elseif kind == "list" then
    local cols = s.columns or {}
    if #cols == 0 then
      add('      <list id="rows" weight="1" label="' .. esc(title) .. '" rows="{@' .. dn .. ':rows}"/>')
    else
      add('      <table id="rows" weight="1" style="members" label="' .. esc(title) .. '" rows="{@' .. dn .. ':rows}" selectable="true">')
      for _, c in ipairs(cols) do
        if type(c.key) ~= "string" or not string.find(c.key, "^[%w_%-]+$") then fail('column key "' .. tostring(c.key) .. '" must be letters, digits, _ or -') end
        add('        <column key="' .. c.key .. '" title="' .. esc(c.title or c.key) .. '"/>')
      end
      add("      </table>")
    end
  elseif kind == "buttons" then
    local d = s.dock
    local box = (d == "top" or d == "bottom" or d == "float" or d == nil or d == "") and "hbox" or "vbox"
    add("      <" .. box .. ' id="items" gap="4px" style="actions">')
    for i, it in ipairs(s.items or {}) do
      if type(it.label) ~= "string" or it.label == "" then fail("button " .. i .. " needs a label") end
      local tip = (it.tip and it.tip ~= "") and (' tip="' .. esc(it.tip) .. '"') or ""
      add('        <button id="item-' .. i .. '" text="' .. esc(it.label) .. '"' .. tip .. "/>")
    end
    add("      </" .. box .. ">")
  end
  add("    </vbox>")
  return '<?xml version="1.0" encoding="UTF-8"?>\n<layout xmlns="http://waypointmu.net/gmcp-plus/1" format="1" id="' .. lid
    .. '" version="1.0.0">\n  <screen id="' .. lid .. '" title="' .. esc(title) .. '">\n' .. table.concat(lines, "\n")
    .. "\n  </screen>\n</layout>\n"
end

--- @internal The data document a widget starts with.
local function widgetDoc(kind, s)
  if kind == "log" or kind == "list" then return { rows = json.array({}) } end
  if kind == "text" then return { text = s.text or "" } end
  if kind == "bars" then
    local bars = {}
    for _, b in ipairs(s.bars or {}) do
      bars[b.id] = { value = 0, max = type(b.max) == "number" and b.max or 100 }
    end
    return { bars = bars }
  end
  return {}
end

M._templates = { widgetXml = widgetXml, widgetDoc = widgetDoc, layoutId = layoutId, dataName = dataName, windowId = windowId }

-- ---------------------------------------------------------------------------------------------
-- WidgetInfo and the registration hook.

local registrar = nil

--- THE HOOK. Every widget a script makes is registered through this one function, with its WidgetInfo, so the widget
--- manager can list it, dock it and switch it on and off per world. It is a no-op until the engine fills it with
--- `setRegistrar`: it then returns a plain handle, whose `toggle` runs the function the library gave to `onToggle`.
--- The handle is `{ onToggle(fn), update(info), remove(), toggle(on, world) }`: the library calls `onToggle(fn)` once and the
--- manager calls `fn(on, world)` to switch the widget; the library calls `update(info)` and `remove()`.
--- @param info table The widget's info (see `w:info()`).
--- @return table The manager's handle for the widget.
local function registerUserWidget(info)
  local fn = nil
  local mine = registrar and registrar(info) or nil
  local h = {}
  function h.onToggle(f)
    fn = f
    if mine and mine.onToggle then mine.onToggle(f) end
  end
  function h.update(i)
    if mine and mine.update then mine.update(i) end
  end
  function h.remove()
    if mine and mine.remove then mine.remove() end
  end
  function h.toggle(on, world)
    if fn then fn(on, world) end
  end
  return h
end
M.registerUserWidget = registerUserWidget

--- Fills the registration hook (the engine does this): a function that takes the WidgetInfo and returns the manager's
--- handle (or nothing); nil puts the no-op back.
--- @param fn function|nil The registrar.
function M.setRegistrar(fn)
  registrar = fn
end

-- ---------------------------------------------------------------------------------------------
-- Helpers.

--- The `-- @widget {json}` line to put at the top of a script so the widget manager takes its name, icon, dock and
--- suggestion rules from it (the manager's header route).
--- @param info table A WidgetInfo, or the options of a widget (`title`, `icon`, `dock`, `rules`).
--- @return string The line, without a newline.
function M.header(info)
  local rules = info.rules or {}
  local region = info.region
  if region == nil then
    if info.dock == "float" then region = "" else region = info.dock or "" end
  end
  local h = { name = info.name or info.title or "", icon = info.icon or "", region = region }
  if rules.when then h.when = rules.when end
  if rules.never then h.never = rules.never end
  for k, v in pairs(h) do
    if v == "" then h[k] = nil end
  end
  return "-- @widget " .. json.encode(h)
end

local DOCKS = { left = true, right = true, top = true, bottom = true, float = true }
local EVENTS = { click = true, close = true, show = true, hide = true }
local depth = 0 -- how deep inside a callback of ours the code is
local reg = {} -- world .. "/" .. id -> widget
local regOrder = {}
local changeListeners = {}

local function emitChange(kind, w, reason)
  local e = { type = kind, id = w.id, world = w._world, info = w:info() }
  if reason then e.reason = reason end
  local copy = {}
  for i, fn in ipairs(changeListeners) do copy[i] = fn end
  for _, fn in ipairs(copy) do
    local ok, err = pcall(fn, e)
    if not ok then client.log("error", "cairn.widget.onChange: " .. text(err)) end
  end
end

local function clock()
  return os.date("%H:%M")
end

local function normRows(rows)
  local out = json.array({})
  for i, r in ipairs(rows or {}) do
    if type(r) ~= "table" then
      out[i] = { text = tostring(r) }
    elseif r.text ~= nil then
      out[i] = r
    else
      local c = {}
      for k, v in pairs(r) do c[k] = v end
      c.text = tostring(r.name or "")
      out[i] = c
    end
  end
  return out
end

local function removeFrom(list, v)
  for i, x in ipairs(list) do
    if x == v then table.remove(list, i) return end
  end
end

-- What `match` means: words (a list: any of them, any case), a pattern (a string: a Lua pattern), or a function (true takes
-- the line, a string or {text, who, before} takes that instead).
local function matcher(m)
  if type(m) == "function" then
    return function(t)
      local r = m(t)
      if r == true then return t end
      if r == false or r == nil then return nil end
      return r
    end
  end
  if type(m) == "table" then
    local words = {}
    for i, w in ipairs(m) do words[i] = string.lower(tostring(w)) end
    return function(t)
      local l = string.lower(t)
      for _, w in ipairs(words) do
        if string.find(l, w, 1, true) then return t end
      end
      return nil
    end
  end
  if type(m) == "string" then
    return function(t)
      if string.find(t, m) then return t end
      return nil
    end
  end
  fail("match is words (a list), a pattern, or a function")
end

-- ---------------------------------------------------------------------------------------------
-- The widget.

--- A widget a script made. Make one with `cairn.widget.log`, `text`, `bars`, `list`, `buttons` or `fromLayout`.
--- The same id again replaces it. Fields: `id`, `kind`.
local Widget = {}
Widget.__index = Widget
M.Widget = Widget

local function shallow(t)
  local c = {}
  for k, v in pairs(t or {}) do c[k] = v end
  return c
end

local function newWidget(kind, o)
  if type(o) ~= "table" then fail("cairn.widget." .. kind .. " takes an options table") end
  if type(o.id) ~= "string" or o.id == "" then fail("cairn.widget." .. kind .. ": id is required") end
  if o.dock ~= nil and not DOCKS[o.dock] then fail('dock "' .. tostring(o.dock) .. '" is not one of left, right, top, bottom, float') end
  if o.gag and o.match == nil then fail("gag needs match") end
  local w = setmetatable({}, Widget)
  w.id = o.id
  w.kind = kind
  w._o = o
  w._world = o.world or ""
  w._title = o.title or o.id
  w._desc = o.description or ""
  w._icon = o.icon or ""
  w._rules = o.rules or {}
  w._settings = o.settings or {}
  w._handlers = {}
  w._offs = {}
  w._on = false
  w._closed = false
  w._rebind = false
  w._warned = false
  w._bindings = {}
  w._version = o.version
  if kind == "layout" then
    if type(o.xml) ~= "string" and o.compiled == nil then fail("cairn.widget.fromLayout: xml is required") end
    w._xml = o.xml or ""
    w._doc = {}
    for k, v in pairs(o.bindings or {}) do w._bindings[k] = v end
  else
    local spec = shallow(o)
    spec.title = w._title
    w._xml = widgetXml(kind, spec)
    w._doc = widgetDoc(kind, o)
  end
  if o.timer ~= nil and type(o.tick) ~= "function" then fail("timer needs tick = function") end
  if o.gag and not client.client.can("triggers") then
    error(errors.CairnError("UNSUPPORTED", "gag needs cairn.triggers, which this host does not have (cairn-lua: not supported)"), 0)
  end
  return w
end

function Widget:_cb(fn)
  return function(...)
    if self._closed then return end
    depth = depth + 1
    local ok, err = pcall(function(...)
      self:_bindNow()
      fn(...)
    end, ...)
    depth = depth - 1
    if not ok then client.log("error", "cairn.widget " .. self.id .. ": " .. text(err)) end
  end
end

-- A window made outside any callback has no world (WaypointMU 0.1): at the first callback it is made again, bound.
function Widget:_bindNow()
  if not self._rebind then return end
  self._rebind = false
  if self._win then
    self:_shut(false)
    self:_open()
  end
end

function Widget:_wire()
  local o = self._o
  if o.match ~= nil then
    local test = matcher(o.match)
    local function feed(t)
      local r = test(t)
      if r == nil then return end
      if self.kind == "log" then
        self:add(r)
      elseif self.kind == "text" then
        self:set(type(r) == "string" and r or r.text)
      end
    end
    local h = client.game.on("line", self:_cb(function(t) feed(t) end))
    self._offs[#self._offs + 1] = function() client.game.off(h) end
  end
  if o.gmcp ~= nil then
    local name = type(o.gmcp) == "string" and o.gmcp or o.gmcp.name
    local h = services.gmcp.on(name, self:_cb(function(v) self:_fromGmcp(v) end))
    self._offs[#self._offs + 1] = function() services.gmcp.off(h) end
  end
  if o.timer ~= nil then
    local h = client.timer.every(tonumber(o.timer), self:_cb(function() o.tick(self) end))
    self._offs[#self._offs + 1] = function() client.timer.cancel(h) end
  end
  if o.store ~= nil then
    local ok, err = pcall(services.store.get, o.store, function(v)
      if not self._closed and v ~= nil then self:_restore(v) end
    end)
    if not ok then client.log("warn", "cairn.widget " .. self.id .. ": store: " .. text(err)) end
  end
end

function Widget:_fromGmcp(v)
  local o = self._o
  local fmt = type(o.gmcp) == "table" and o.gmcp.format or o.format
  if type(fmt) == "function" then
    local r = fmt(v, self)
    if r == nil then return end
    if self.kind == "log" then
      if type(r) == "table" and r[1] ~= nil then
        for _, x in ipairs(r) do self:add(x) end
      else
        self:add(r)
      end
    elseif self.kind == "text" then
      self:set(tostring(r))
    elseif self.kind == "list" then
      self:rows(r)
    elseif self.kind == "bars" then
      self:set(r)
    end
    return
  end
  local tv = type(v)
  if self.kind == "log" and (tv == "string" or tv == "number") then
    self:add(tostring(v))
  elseif self.kind == "log" and tv == "table" and v[1] ~= nil then
    for _, x in ipairs(v) do self:add(tostring(x)) end
  elseif self.kind == "text" and (tv == "string" or tv == "number") then
    self:set(tostring(v))
  elseif self.kind == "list" and tv == "table" and v[1] ~= nil then
    self:rows(v)
  elseif self.kind == "bars" and tv == "table" then
    for _, b in ipairs(o.bars or {}) do
      if type(b.value) == "string" then
        local max = type(b.max) == "string" and v[b.max] or b.max
        if type(v[b.value]) == "number" then
          self:set(b.id, v[b.value], type(max) == "number" and max or nil)
        end
      end
    end
  elseif not self._warned then
    self._warned = true
    client.log("warn", "cairn.widget " .. self.id .. ": gmcp " .. tostring(type(o.gmcp) == "string" and o.gmcp or o.gmcp.name) .. " sent a value this widget cannot show; give it a format function")
  end
end

function Widget:_restore(v)
  if self.kind == "log" and type(v) == "table" then
    self:_setLines(v)
  elseif self.kind == "text" then
    self:set(tostring(v))
  elseif self.kind == "list" and type(v) == "table" then
    self:rows(v)
  elseif self.kind == "bars" and type(v) == "table" then
    self:set(v)
  end
end

function Widget:_save()
  local key = self._o.store
  if key == nil or self._closed then return end
  local v
  if self.kind == "log" or self.kind == "list" then v = self._doc.rows
  elseif self.kind == "text" then v = self._doc.text
  elseif self.kind == "bars" then v = self._doc.bars
  else return end
  local ok, err = pcall(services.store.set, key, v, function() end)
  if not ok then client.log("warn", "cairn.widget " .. self.id .. ": store: " .. text(err)) end
end

-- -- content --------------------------------------------------------------------------------

function Widget:_push()
  if self._layout and self.kind ~= "layout" then layoutmod.publish(dataName(self.id), self._doc) end
end

function Widget:_addRow(line)
  local o = self._o
  local r = type(line) == "table" and line or { text = tostring(line) }
  local time = r.time
  if time == nil then
    if o.time then time = type(o.time) == "function" and tostring(o.time()) or clock() else time = "" end
  end
  local row = { time = time, before = r.before or "", who = r.who or "", text = tostring(r.text or "") }
  local rows = self._doc.rows
  rows[#rows + 1] = row
  local max = o.max or 200
  while #rows > max do table.remove(rows, 1) end
end

function Widget:_setLines(lines)
  self._doc.rows = json.array({})
  for _, l in ipairs(lines) do self:_addRow(l) end
  self:_push()
end

--- Log: adds a line (a string, or `{text, who, before, time}`).
--- @param line string|table The line.
--- @return table This widget.
function Widget:add(line)
  if self.kind ~= "log" then fail("add is for log widgets, not " .. self.kind) end
  self:_addRow(line)
  self:_push()
  self:_save()
  return self
end

--- Log: removes every line. List: every row. Text: the text.
--- @return table This widget.
function Widget:clear()
  if self.kind == "log" then self:_setLines({})
  elseif self.kind == "list" then self:rows({})
  elseif self.kind == "text" then self:set("") end
  self:_save()
  return self
end

--- Sets what the widget shows. Text: `set(text)`. Bars: `set(id, value, max)` or `set({id = {value =, max =}})`.
--- Log: `set(lines)` replaces the lines. List: `set(rows)` is `rows(rows)`. From a layout: `set(name, doc)`
--- republishes the local data package `name`.
--- @return table This widget.
function Widget:set(a, b, c)
  if self.kind == "text" then
    self._doc.text = tostring(a == nil and "" or a)
  elseif self.kind == "bars" then
    local function put(id, value, max)
      local cur = self._doc.bars[id]
      if not cur then fail('no bar "' .. tostring(id) .. '" in widget ' .. self.id) end
      cur.value = tonumber(value)
      if max ~= nil then cur.max = tonumber(max) end
    end
    if type(a) == "string" then
      put(a, b, c)
    elseif type(a) == "table" then
      local ids = {}
      for id in pairs(a) do ids[#ids + 1] = id end
      table.sort(ids)
      for _, id in ipairs(ids) do put(id, a[id].value, a[id].max) end
    end
  elseif self.kind == "log" then
    self:_setLines(type(a) == "table" and a or {})
    self:_save()
    return self
  elseif self.kind == "list" then
    return self:rows(a)
  elseif self.kind == "layout" then
    layoutmod.publish(tostring(a), b)
    self._bindings[tostring(a)] = b
    return self
  else
    fail("set is not for " .. self.kind .. " widgets")
  end
  self:_push()
  self:_save()
  return self
end

--- List: replaces the rows (strings, or tables with `text` and any other fields).
--- @param rows table The rows.
--- @return table This widget.
function Widget:rows(rows)
  if self.kind ~= "list" then fail("rows is for list widgets, not " .. self.kind) end
  self._doc.rows = normRows(rows)
  self:_push()
  self:_save()
  return self
end

-- -- window ---------------------------------------------------------------------------------

function Widget:_defaultSize()
  local dock = self._o.dock or "right"
  if dock == "float" then return { w = "30%", h = "30%" } end
  return { w = "26%", h = "30%" }
end

function Widget:_winSpec()
  local o = self._o
  local dock = o.dock or "right"
  local spec = { id = windowId(self.id), title = self._title, role = o.role or self.kind, label = self._title, size = o.size or self:_defaultSize() }
  if o.tab ~= nil and o.tab ~= "" then
    spec.surface = "tab"
    spec.tabGroup = tostring(o.tab)
  elseif dock == "float" then
    spec.surface = "float"
  else
    spec.surface = "dock"
    spec.dock = dock
  end
  return spec
end

function Widget:_build()
  if self.kind == "layout" then
    for k, v in pairs(self._bindings) do layoutmod.publish(k, v) end
    local src = { xml = self._xml ~= "" and self._xml or nil, compiled = self._o.compiled }
    return layoutmod.loadSource(src, self._o.layoutOptions or {})
  end
  layoutmod.publish(dataName(self.id), self._doc)
  local l = layoutmod.loadSource({ xml = self._xml })
  self:_wireElements(l)
  return l
end

function Widget:_click(e, send)
  depth = depth + 1
  if send then
    local ok, err = pcall(client.game.send, send)
    if not ok then client.log("warn", "cairn.widget " .. self.id .. ": not sent: " .. text(err)) end
  end
  self:_fire("click", e)
  depth = depth - 1
end

function Widget:_wireElements(l)
  local lid = layoutId(self.id)
  if self.kind == "buttons" then
    for i, it in ipairs(self._o.items or {}) do
      local el = l.root:find(lid .. ":item-" .. i)
      if el then
        el:on("click", function() self:_click({ id = it.id or tostring(i), index = i, label = it.label, send = it.send }, it.send) end)
      end
    end
  elseif self.kind == "list" then
    local el = l.root:find(lid .. ":rows")
    if el then
      el:on("select", function(e)
        local v = e and e.value
        local idx = type(v) == "number" and v or nil
        local row = type(v) == "table" and v or (idx and (self._doc.rows[idx]) or nil)
        local tpl = self._o.send
        local send = nil
        if type(tpl) == "string" and row then
          send = string.gsub(tpl, "{(%w+)}", function(k) return tostring(row[k] == nil and "" or row[k]) end)
        end
        self:_click({ index = idx, row = row }, send)
      end)
    end
  end
end

function Widget:_open()
  local mine
  local ok, err = pcall(function()
    local l = self:_build()
    local okw, e = pcall(wmmod.wm.window, wmmod.wm, self:_winSpec(), l.root)
    if okw then
      mine = e
    else
      if not string.find(text(e), "taken", 1, true) then error(e, 0) end
      -- a window of an earlier run of the script still holds the id: close it and take it
      pcall(function() if l.dispose then l:dispose() end end)
      pcall(abi.wm.op, windowId(self.id), "close")
      l = self:_build()
      mine = wmmod.wm:window(self:_winSpec(), l.root)
    end
    self._layout = l
  end)
  if not ok then
    client.log("error", "cairn.widget " .. self.id .. ": cannot open its window: " .. text(err))
    return
  end
  self._win = mine
  self._on = true
  mine:on("close", function()
    if self._win ~= mine then return end
    self._win = nil
    pcall(function() if self._layout and self._layout.dispose then self._layout:dispose() end end)
    self._layout = nil
    self._on = false
    self:_fire("close", { reason = "user" })
    if not self._closed then
      if self._handle then self._handle.update(self:info()) end
      emitChange("hide", self)
    end
  end)
end

function Widget:_shut(notify)
  local w = self._win
  self._win = nil
  if w then pcall(function() w:close() end) end
  pcall(function() if self._layout and self._layout.dispose then self._layout:dispose() end end)
  self._layout = nil
  self._on = false
  if notify then
    if self._handle then self._handle.update(self:info()) end
    emitChange("hide", self)
  end
end

--- Opens the window if it is closed.
--- @return table This widget.
function Widget:show()
  if self._closed or self._win then return self end
  self:_open()
  if self._win then
    if self._handle then self._handle.update(self:info()) end
    self:_fire("show", {})
    emitChange("show", self)
  end
  return self
end

--- Closes the window and keeps the widget: its sources go on feeding it, `show` opens it again.
--- @return table This widget.
function Widget:hide()
  if self._closed or not self._win then return self end
  self:_shut(true)
  self:_fire("hide", {})
  return self
end

--- Removes the widget: its window and every listener it made.
function Widget:close()
  self:_end("closed")
end

--- @internal
function Widget:_end(reason)
  if self._closed then return end
  self:_shut(false)
  self._closed = true
  local offs = self._offs
  self._offs = {}
  for _, off in ipairs(offs) do pcall(off) end
  local key = self._world .. "/" .. self.id
  if reg[key] == self then
    reg[key] = nil
    removeFrom(regOrder, key)
  end
  if reason ~= "replaced" then self:_fire("close", { reason = reason }) end
  self._handlers = {}
  if self._handle then self._handle.remove() end
  emitChange("remove", self, reason)
end

--- Listens to an event: `click` (a button, or a list row), `close` (`{reason}`: `user`, `closed`), `show` or `hide`.
--- @param ev string The event.
--- @param fn function The listener.
--- @return table This widget.
--- @raise UNKNOWN_EVENT
function Widget:on(ev, fn)
  if not EVENTS[ev] then error(errors.CairnError("UNKNOWN_EVENT", "no widget event " .. text(ev)), 0) end
  if type(fn) ~= "function" then fail("on needs a function") end
  local l = self._handlers[ev]
  if not l then
    l = {}
    self._handlers[ev] = l
  end
  l[#l + 1] = fn
  return self
end

function Widget:_fire(ev, e)
  local l = self._handlers[ev]
  if not l then return end
  local copy = {}
  for i, fn in ipairs(l) do copy[i] = fn end
  for _, fn in ipairs(copy) do
    local ok, err = pcall(fn, e)
    if not ok then client.log("error", "cairn.widget " .. self.id .. " " .. ev .. ": " .. text(err)) end
  end
end

--- The loaded layout while the window is open (its elements by id), else nil.
--- @return table|nil The layout.
function Widget:layout()
  return self._layout
end

--- The window while it is open, else nil.
--- @return table|nil The window.
function Widget:window()
  return self._win
end

--- What the widget manager is told about this widget.
--- @return table A new WidgetInfo.
function Widget:info()
  local o = self._o
  local dock = o.dock or "right"
  local rules = {}
  if self._rules.when then rules.when = self._rules.when end
  if self._rules.never then rules.never = self._rules.never end
  local i = {
    id = self.id, name = self._title, title = self._title, description = self._desc, icon = self._icon, kind = self.kind,
    owner = "script", package = "", source = "script", world = self._world, region = dock == "float" and "" or dock, dock = dock,
    size = o.size or self:_defaultSize(), version = self._version or "", createdBy = "you",
    builtIn = false, installed = true, on = self._on, onAll = false, rules = rules,
  }
  if #self._settings > 0 then
    i.settings = {}
    for k, v in ipairs(self._settings) do i.settings[k] = v end
  end
  return i
end

--- Changes what the manager shows: `title` (or `name`), `description`, `icon`, `rules`, `settings`, `version`.
--- @param patch table The fields to change.
--- @return table This widget.
function Widget:setInfo(patch)
  local keys = {}
  for k in pairs(patch or {}) do keys[#keys + 1] = k end
  table.sort(keys)
  for _, k in ipairs(keys) do
    local v = patch[k]
    if k == "title" or k == "name" then
      self._title = tostring(v)
      if self._win then pcall(function() self._win.title = self._title end) end
    elseif k == "description" then self._desc = tostring(v)
    elseif k == "icon" then self._icon = tostring(v)
    elseif k == "rules" then self._rules = v or {}
    elseif k == "settings" then self._settings = v or {}
    elseif k == "version" then self._version = tostring(v)
    else fail("setInfo cannot change " .. tostring(k)) end
  end
  if not self._closed then
    if self._handle then self._handle.update(self:info()) end
    emitChange("info", self)
  end
  return self
end

--- @internal Starts the widget: registers it, listens to its sources and opens it unless `show` is false.
function Widget:_start()
  local key = self._world .. "/" .. self.id
  local old = reg[key]
  if old then old:_end("replaced") end
  reg[key] = self
  regOrder[#regOrder + 1] = key
  self._handle = registerUserWidget(self:info())
  self._handle.onToggle(function(on)
    if on then self:show() else self:hide() end
  end)
  self._rebind = depth == 0
  self:_wire()
  emitChange("add", self)
  if self._o.show ~= false then self:show() end
end

local function make(kind)
  return function(o)
    local w = newWidget(kind, o)
    w:_start()
    return w
  end
end

local makeList = make("list")

--- Real widgets in a few lines: `log`, `text`, `bars`, `list`, `buttons` and `fromLayout` each build the layout, open a
--- window, wire the sources and own the lifecycle (the same id again replaces the widget and its listeners).
--- @usage cairn.widget.log{ id = "ooc", title = "OOC", dock = "right", match = "^%[OOC%]" }
M.log = make("log")
--- One block of text; `w:set(text)`.
M.text = make("text")
--- Gauges; `w:set("hp", 420, 500)`.
M.bars = make("bars")
--- Buttons that send a command: `items = { {label = "Look", send = "look"} }`.
M.buttons = make("buttons")
--- The declarative route: layout XML (or `compiled`) with `{@Name:path}` bindings, under the same lifecycle.
M.fromLayout = make("layout")

--- The widgets this script made, as WidgetInfo.
--- @return table A list of WidgetInfo.
function M.all()
  local out = {}
  for _, key in ipairs(regOrder) do
    local w = reg[key]
    if w then out[#out + 1] = w:info() end
  end
  return out
end

--- With options: rows, with optional columns and a click action (`{id, title, dock, columns, send, ...}`), a widget.
--- With no argument: the widgets this script made, as WidgetInfo (the same as `all`).
--- @param o table|nil The options, or nothing.
--- @return table The widget, or the list of WidgetInfo.
function M.list(o)
  if o == nil then return M.all() end
  return makeList(o)
end

--- The widget with this id.
--- @param id string The id.
--- @param world string|nil The world, "" for the script's own.
--- @return table|nil The widget.
function M.get(id, world)
  return reg[(world or "") .. "/" .. id]
end

--- Listens to widgets being added, removed or changed: `fn({type, id, world, info, reason})`, `type` being `add`,
--- `remove`, `info`, `show` or `hide`.
--- @param fn function The listener.
--- @return function A function that stops it.
function M.onChange(fn)
  changeListeners[#changeListeners + 1] = fn
  return function() removeFrom(changeListeners, fn) end
end

return M
