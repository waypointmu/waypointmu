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

local PART_KINDS = { log = true, text = true, bars = true, list = true, buttons = true, stats = true, card = true, form = true }
local FORM_KINDS = { log = true, text = true, list = true, stats = true, card = true, form = true }

local function checkId(what, id, seen, letter)
  if type(id) ~= "string" or not string.find(id, letter and "^%a[%w_%-]*$" or "^[%w_%-]+$") then
    fail(what .. ' id "' .. tostring(id) .. '" must be ' .. (letter and "a letter then " or "") .. "letters, digits, _ or -")
  end
  if seen[id] then fail(what .. ' id "' .. id .. '" is used twice') end
  seen[id] = true
end

local function isHex(v)
  if type(v) ~= "string" then return false end
  local h = string.match(v, "^#(%x+)$")
  return h ~= nil and (#h == 3 or #h == 6)
end

-- A colour of a bar or a stat: a style role name or a hex value.
local function checkColour(v)
  if v == nil or v == "" or isHex(v) then return end
  if type(v) ~= "string" or not string.find(v, "^[a-z][a-z0-9 %-]*$") then
    fail('colour "' .. tostring(v) .. '" must be the name of a style role such as "mana" or "danger", or a hex colour such as "#a03030"')
  end
end

local function roleAttr(colour)
  if colour == nil or colour == "" or isHex(colour) then return "" end
  return ' style="' .. esc(colour) .. '"'
end

-- The bars of a bars widget or a card (`bar` is the one-bar form of `bars`).
local function barList(s)
  if s.bars then return s.bars end
  if s.bar then
    local b = {}
    for k, v in pairs(s.bar) do b[k] = v end
    if b.id == nil then b.id = "bar" end
    return { b }
  end
  return {}
end

local function columnsOf(s)
  local n = s.columns
  if n == nil then return 3 end
  if type(n) ~= "number" or n ~= math.floor(n) or n < 1 or n > 12 then fail("columns is a whole number from 1 to 12") end
  return n
end

local function formFields(f)
  if type(f) ~= "table" or type(f.fields) ~= "table" or #f.fields == 0 then fail("a form needs fields") end
  return f.fields
end

-- The content of one body: the widget itself (P.id and P.data empty), or one tab of a tabs widget.
local function bodyXml(kind, s, P, add)
  local title = P.title
  local function eid(x) return P.id .. x end
  local function bound(path) return "{@" .. P.dn .. ":" .. P.data .. path .. "}" end
  local function gauges(bars, seen)
    add('      <vbox id="' .. eid("bars") .. '" gap="4px" style="meters">')
    for _, b in ipairs(bars) do
      checkId("bar", b.id, seen)
      checkColour(b.colour)
      if b.min ~= nil and type(b.min) ~= "number" then fail("bar min is a number") end
      local min = b.min ~= nil and (' min="' .. core.numstr(b.min) .. '"') or ""
      add('        <gauge id="' .. eid("bar-" .. b.id) .. '" text="' .. esc(b.label or b.id) .. '"' .. roleAttr(b.colour) .. min
        .. ' value="' .. bound("bars." .. b.id .. ".value") .. '" max="' .. bound("bars." .. b.id .. ".max") .. '"/>')
    end
    add("      </vbox>")
  end
  local function statGrid(stats, seen)
    add('      <grid id="' .. eid("stats") .. '" cols="' .. columnsOf(s) .. '" gap="4px" style="stats">')
    for _, st in ipairs(stats) do
      checkId("stat", st.id, seen, true)
      checkColour(st.colour)
      add('        <vbox id="' .. eid("stat-" .. st.id) .. '" gap="0px">')
      add('          <label id="' .. eid("stat-" .. st.id .. "-label") .. '" text="' .. esc(st.label or st.id) .. '"/>')
      add('          <label id="' .. eid("stat-" .. st.id .. "-value") .. '"' .. roleAttr(st.colour) .. ' text="' .. bound("stats." .. st.id) .. '"/>')
      add("        </vbox>")
    end
    add("      </grid>")
  end

  if s.form ~= nil or kind == "form" then
    if not FORM_KINDS[kind] then fail("a " .. kind .. " widget takes no form") end
    local f = kind == "form" and s or s.form
    local fields = formFields(f)
    local box = #fields == 1 and "hbox" or "vbox"
    add("      <" .. box .. ' id="' .. eid("form") .. '" gap="4px" style="actions">')
    local seen = {}
    for _, fl in ipairs(fields) do
      checkId("field", fl.id, seen, true)
      local label = fl.label and (' label="' .. esc(fl.label) .. '"') or ""
      local hint = fl.placeholder and (' placeholder="' .. esc(fl.placeholder) .. '"') or ""
      local secret = fl.secret and ' secret="true"' or ""
      add('        <input id="' .. eid("field-" .. fl.id) .. '" weight="1"' .. label .. hint .. secret .. "/>")
    end
    if f.button ~= false then
      add('        <button id="' .. eid("submit") .. '" text="' .. esc(f.button or "Send") .. '"/>')
    end
    add("      </" .. box .. ">")
  end

  if kind == "log" then
    add('      <log id="' .. eid("lines") .. '" weight="1" style="messages" label="' .. esc(title) .. '" rows="' .. bound("rows") .. '"/>')
  elseif kind == "text" then
    add('      <label id="' .. eid("text") .. '" weight="1" label="' .. esc(title) .. '" text="' .. bound("text") .. '"/>')
  elseif kind == "bars" then
    gauges(s.bars or {}, {})
  elseif kind == "list" then
    local cols = s.columns or {}
    if #cols == 0 then
      add('      <list id="' .. eid("rows") .. '" weight="1" label="' .. esc(title) .. '" rows="' .. bound("rows") .. '"/>')
    else
      add('      <table id="' .. eid("rows") .. '" weight="1" style="members" label="' .. esc(title) .. '" rows="' .. bound("rows") .. '" selectable="true">')
      for _, c in ipairs(cols) do
        if type(c.key) ~= "string" or not string.find(c.key, "^[%w_%-]+$") then fail('column key "' .. tostring(c.key) .. '" must be letters, digits, _ or -') end
        add('        <column key="' .. c.key .. '" title="' .. esc(c.title or c.key) .. '"/>')
      end
      add("      </table>")
    end
  elseif kind == "buttons" then
    local d = P.dock
    local box = (d == "top" or d == "bottom" or d == "float" or d == nil or d == "") and "hbox" or "vbox"
    add("      <" .. box .. ' id="' .. eid("items") .. '" gap="4px" style="actions">')
    for i, it in ipairs(s.items or {}) do
      if type(it.label) ~= "string" or it.label == "" then fail("button " .. i .. " needs a label") end
      local tip = (it.tip and it.tip ~= "") and (' tip="' .. esc(it.tip) .. '"') or ""
      add('        <button id="' .. eid("item-" .. i) .. '" text="' .. esc(it.label) .. '"' .. tip .. "/>")
    end
    add("      </" .. box .. ">")
  elseif kind == "stats" then
    if type(s.stats) ~= "table" or #s.stats == 0 then fail("stats needs stats = { {id, label, value} }") end
    statGrid(s.stats, {})
  elseif kind == "card" then
    add('      <hbox id="' .. eid("head") .. '" gap="8px">')
    if s.picture ~= nil then
      local alt = s.alt or s.name or title
      add('        <image id="' .. eid("picture") .. '" size="' .. esc(s.pictureSize or "64px") .. '" fit="contain" alt="' .. esc(alt) .. '" src="' .. bound("picture") .. '"/>')
    end
    add('        <vbox id="' .. eid("who") .. '" weight="1" gap="2px">')
    add('          <label id="' .. eid("name") .. '" style="strong" text="' .. bound("name") .. '"/>')
    add('          <label id="' .. eid("subtitle") .. '" style="dim" text="' .. bound("subtitle") .. '"/>')
    add("        </vbox>")
    add("      </hbox>")
    local seen = { name = true, subtitle = true, picture = true }
    local bars = barList(s)
    if #bars > 0 then gauges(bars, seen) end
    if s.stats and #s.stats > 0 then statGrid(s.stats, seen) end
  end
end

local function tabList(s)
  if type(s.tabs) ~= "table" or #s.tabs == 0 then fail("tabs needs tabs = { {id, title, kind, ...} }") end
  local seen = {}
  for _, t in ipairs(s.tabs) do
    if type(t) ~= "table" then fail("a tab is a table {id, title, kind, ...}") end
    checkId("tab", t.id, seen, true)
    if not PART_KINDS[t.kind or "log"] then fail('tab kind "' .. tostring(t.kind) .. '" is not one of log, text, bars, list, buttons, stats, card, form') end
  end
  return s.tabs
end

--- @internal The layout XML of a widget of this kind.
local function widgetXml(kind, s)
  local lid = layoutId(s.id)
  local dn = dataName(s.id)
  local title = (s.title == nil or s.title == "") and s.id or s.title
  local r = roleOf(kind, s)
  local lines = { '    <vbox id="body" weight="1" gap="6px" style="widget ' .. r .. '" label="' .. esc(title) .. '">' }
  local function add(l) lines[#lines + 1] = l end
  if kind == "tabs" then
    add('      <tabs id="tabs" weight="1">')
    for _, t in ipairs(tabList(s)) do
      local tt = (t.title == nil or t.title == "") and t.id or t.title
      add('      <vbox id="tab-' .. t.id .. '" gap="6px" label="' .. esc(tt) .. '">')
      bodyXml(t.kind or "log", t, { dn = dn, data = "tabs." .. t.id .. ".", id = t.id .. ".", title = tt, dock = "float" }, add)
      add("      </vbox>")
    end
    add("      </tabs>")
  else
    bodyXml(kind, s, { dn = dn, data = "", id = "", title = title, dock = s.dock }, add)
  end
  add("    </vbox>")
  return '<?xml version="1.0" encoding="UTF-8"?>\n<layout xmlns="http://waypointmu.net/gmcp-plus/1" format="1" id="' .. lid
    .. '" version="1.0.0">\n  <screen id="' .. lid .. '" title="' .. esc(title) .. '">\n' .. table.concat(lines, "\n")
    .. "\n  </screen>\n</layout>\n"
end

local function barDocs(list)
  local bars = {}
  for _, b in ipairs(list) do
    bars[b.id] = { value = type(b.value) == "number" and b.value or 0, max = type(b.max) == "number" and b.max or 100 }
  end
  return bars
end

local function statDocs(list, gmcp)
  local stats = {}
  for _, st in ipairs(list) do
    local v = st.value
    if v == nil then v = "" end
    stats[st.id] = v
  end
  return stats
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
  if kind == "stats" then return { stats = statDocs(s.stats or {}) } end
  if kind == "card" then
    local d = { name = s.name or "", subtitle = s.subtitle or "" }
    if s.picture ~= nil then d.picture = s.picture end
    local bars = barList(s)
    if #bars > 0 then d.bars = barDocs(bars) end
    if s.stats and #s.stats > 0 then d.stats = statDocs(s.stats) end
    return d
  end
  if kind == "tabs" then
    local tabs = {}
    for _, t in ipairs(s.tabs or {}) do
      local d = widgetDoc(t.kind or "log", t)
      if next(d) ~= nil then tabs[t.id] = d end
    end
    return { tabs = tabs }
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
local EVENTS = { click = true, close = true, show = true, hide = true, submit = true, tab = true }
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
-- Package colours. A script may give its widgets hex colours; the player can turn them off for the whole package.

local COLOURS_KEY = "cairn.widget.colours"
local COLOUR_COMMAND = "widgetcolours"
local coloursOn = true
local coloursSet = false -- the player or the script chose in this run: a late store answer does not override it
local coloursReady = false
local STYLE_KEYS = { background = true, text = true, accent = true, border = true, caption = true, smallCaps = true }

local function checkStyle(st)
  if st == nil then return end
  if type(st) ~= "table" then fail("style is a table {background, text, accent, border, caption, smallCaps}") end
  local keys = {}
  for k in pairs(st) do keys[#keys + 1] = tostring(k) end
  table.sort(keys)
  for _, k in ipairs(keys) do
    if not STYLE_KEYS[k] then fail('style has no "' .. k .. '"') end
    if k ~= "smallCaps" and not isHex(st[k]) then fail('style.' .. k .. ' must be a hex colour such as "#a03030"') end
  end
end

local function hasHex(o)
  local st = o.style
  if st and (st.background or st.text or st.accent or st.border or st.caption) then return true end
  for _, list in ipairs({ barList(o), o.stats or {}, o.tabs or {} }) do
    for _, x in ipairs(list) do
      if isHex(x.colour) or (x.kind ~= nil and hasHex(x)) then return true end
    end
  end
  return false
end

local function restyle()
  for _, key in ipairs(regOrder) do
    local w = reg[key]
    if w and w._win and w._coloured then
      w:_shut(false)
      w:_open()
    end
  end
end

local function applyColours(on)
  if on == coloursOn then return end
  coloursOn = on
  restyle()
end

--- Whether the colours a script gave its widgets are used (default true). With an argument it sets that, keeps the
--- choice in the package's store and redraws the widgets. Theme roles and small caps are not affected.
--- @param on boolean|nil The new setting.
--- @return boolean The setting.
function M.colours(on)
  if on ~= nil then
    coloursSet = true
    local ok, err = pcall(services.store.set, COLOURS_KEY, on and "on" or "off", function() end)
    if not ok then client.log("warn", "cairn.widget: store: " .. text(err)) end
    applyColours(on and true or false)
  end
  return coloursOn
end

-- The first coloured widget: read the player's choice and give them the command that changes it.
local function readyColours()
  if coloursReady then return end
  coloursReady = true
  local ok, err = pcall(services.store.get, COLOURS_KEY, function(v)
    if not coloursSet and v == "off" then applyColours(false) end
  end)
  if not ok then client.log("warn", "cairn.widget: store: " .. text(err)) end
  local okc, errc = pcall(client.command.add, COLOUR_COMMAND, function(rest)
    local word = string.lower(string.match(rest or "", "^%s*(%S*)") or "")
    if word == "on" then M.colours(true)
    elseif word == "off" then M.colours(false)
    else M.colours(not coloursOn) end
  end)
  if not okc then client.log("warn", "cairn.widget: no " .. COLOUR_COMMAND .. " command: " .. text(type(errc) == "table" and errc.message or errc)) end
end

-- ---------------------------------------------------------------------------------------------
-- The widget.

--- A widget a script made. Make one with `cairn.widget.log`, `text`, `bars`, `list`, `buttons` or `fromLayout`.
--- The same id again replaces it. Fields: `id`, `kind`.
local Widget = {}
Widget.__index = Widget
M.Widget = Widget

-- One tab of a tabs widget: the content methods of a widget over its own part of the data.
local Part = {}
Part.__index = Part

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
  checkStyle(o.style)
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
  w._form = {}
  w._parts = {}
  w._partOrder = {}
  if kind == "tabs" then
    for _, t in ipairs(o.tabs) do
      if t.gag then fail("gag is not for a tab") end
      local part = setmetatable({ id = t.id, kind = t.kind or "log", _o = t, _doc = w._doc.tabs[t.id] or {}, _parent = w, _form = {} }, Part)
      w._doc.tabs[t.id] = part._doc
      if next(part._doc) == nil then w._doc.tabs[t.id] = nil end
      w._parts[t.id] = part
      w._partOrder[#w._partOrder + 1] = part
    end
    if o.selected ~= nil and not w._parts[o.selected] then fail('no tab "' .. tostring(o.selected) .. '"') end
    w._sel = o.selected or w._partOrder[1].id
  end
  for _, p in ipairs(w._partOrder[1] and w._partOrder or { w }) do
    local po = p._o
    local f = (p.kind == "form" and po) or po.form
    if type(f) == "table" then
      for _, fl in ipairs(f.fields or {}) do p._form[fl.id] = tostring(fl.value == nil and "" or fl.value) end
    end
  end
  w._coloured = kind ~= "layout" and hasHex(o)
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

-- The game lines and GMCP messages of the widget, or of one of its tabs (`part`).
function Widget:_wireSources(part)
  local o = part._o
  if o.match ~= nil then
    local test = matcher(o.match)
    local function feed(t)
      local r = test(t)
      if r == nil then return end
      if part.kind == "log" then
        part:add(r)
      elseif part.kind == "text" then
        part:set(type(r) == "string" and r or r.text)
      end
    end
    local h = client.game.on("line", self:_cb(function(t) feed(t) end))
    self._offs[#self._offs + 1] = function() client.game.off(h) end
  end
  if o.gmcp ~= nil then
    local name = type(o.gmcp) == "string" and o.gmcp or o.gmcp.name
    local h = services.gmcp.on(name, self:_cb(function(v) part:_fromGmcp(v) end))
    self._offs[#self._offs + 1] = function() services.gmcp.off(h) end
  end
end

function Widget:_wire()
  local o = self._o
  self:_wireSources(self)
  for _, part in ipairs(self._partOrder) do self:_wireSources(part) end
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
        self:_addMany(r)
      else
        self:add(r)
      end
    elseif self.kind == "text" then
      self:set(tostring(r))
    elseif self.kind == "list" then
      self:rows(r)
    elseif self.kind == "bars" or self.kind == "stats" or self.kind == "card" then
      self:set(r)
    end
    return
  end
  local tv = type(v)
  if self.kind == "log" and (tv == "string" or tv == "number") then
    self:add(tostring(v))
  elseif self.kind == "log" and tv == "table" and v[1] ~= nil then
    local lines = {}
    for i, x in ipairs(v) do lines[i] = tostring(x) end
    self:_addMany(lines)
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
  elseif (self.kind == "stats" or self.kind == "card") and tv == "table" then
    local patch, bars, stats = {}, {}, {}
    if self.kind == "card" then
      for _, k in ipairs({ "name", "subtitle", "picture" }) do
        local field = o.fields and o.fields[k]
        if field and v[field] ~= nil then patch[k] = v[field] end
      end
      for _, b in ipairs(barList(o)) do
        if type(b.value) == "string" and type(v[b.value]) == "number" then
          local max = type(b.max) == "string" and v[b.max] or b.max
          bars[b.id] = { value = v[b.value], max = type(max) == "number" and max or nil }
        end
      end
    end
    for _, st in ipairs(o.stats or {}) do
      local x = v[st.field or st.id]
      if x ~= nil then stats[st.id] = x end
    end
    if self.kind == "stats" then
      if next(stats) ~= nil then self:set(stats) end
    else
      if next(bars) ~= nil then patch.bars = bars end
      if next(stats) ~= nil then patch.stats = stats end
      if next(patch) ~= nil then self:set(patch) end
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
  elseif (self.kind == "bars" or self.kind == "stats" or self.kind == "card") and type(v) == "table" then
    self:set(v)
  elseif self.kind == "tabs" and type(v) == "table" then
    for _, part in ipairs(self._partOrder) do
      if v[part.id] ~= nil then part:_restore(v[part.id]) end
    end
  end
end

-- What the store keeps of a widget or a tab; nil for nothing.
local function content(p)
  if p.kind == "log" or p.kind == "list" then return p._doc.rows
  elseif p.kind == "text" then return p._doc.text
  elseif p.kind == "bars" then return p._doc.bars
  elseif p.kind == "stats" then return p._doc.stats
  elseif p.kind == "card" then return p._doc
  end
  return nil
end

function Widget:_save()
  local key = self._o.store
  if key == nil or self._closed then return end
  local v
  if self.kind == "tabs" then
    v = {}
    for _, part in ipairs(self._partOrder) do v[part.id] = content(part) end
  else
    v = content(self)
    if v == nil then return end
  end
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

-- Up to this many lines from the game are added one by one (the vectors shared with cairn-js); more are
-- published and stored once, or the game decides how much work one message is.
local BATCH = 16

function Widget:_addMany(lines)
  if #lines <= BATCH then
    for _, x in ipairs(lines) do self:add(x) end
    return
  end
  for i = math.max(1, #lines - (self._o.max or 200) + 1), #lines do self:_addRow(lines[i]) end
  self:_push()
  self:_save()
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
  elseif self.kind == "stats" then
    if type(a) == "string" then
      self:_putStat(a, b)
    elseif type(a) == "table" then
      local ids = {}
      for id in pairs(a) do ids[#ids + 1] = id end
      table.sort(ids)
      for _, id in ipairs(ids) do self:_putStat(id, a[id]) end
    end
  elseif self.kind == "card" then
    if type(a) == "string" then
      self:_putCard(a, b, c)
    elseif type(a) == "table" then
      for _, k in ipairs({ "name", "subtitle", "picture" }) do
        if a[k] ~= nil then self:_putCard(k, a[k]) end
      end
      for _, group in ipairs({ "bars", "stats" }) do
        local ids = {}
        for id in pairs(a[group] or {}) do ids[#ids + 1] = id end
        table.sort(ids)
        for _, id in ipairs(ids) do
          local x = a[group][id]
          if group == "bars" then self:_putCard(id, x.value, x.max) else self:_putCard(id, x) end
        end
      end
    end
  elseif self.kind == "form" then
    return self:fill(type(a) == "string" and { [a] = b } or a)
  elseif self.kind == "tabs" then
    fail('a tabs widget is set tab by tab: w:tab("id"):set(...)')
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

function Widget:_putBar(id, value, max)
  local cur = self._doc.bars and self._doc.bars[id]
  if not cur then fail('no bar "' .. tostring(id) .. '" in widget ' .. self.id) end
  cur.value = tonumber(value)
  if max ~= nil then cur.max = tonumber(max) end
end

function Widget:_putStat(id, value)
  if not self._doc.stats or self._doc.stats[id] == nil then fail('no stat "' .. tostring(id) .. '" in widget ' .. self.id) end
  if value == nil then value = "" end
  self._doc.stats[id] = value
end

function Widget:_putCard(key, value, max)
  if key == "name" or key == "subtitle" then
    self._doc[key] = tostring(value == nil and "" or value)
  elseif key == "picture" then
    if self._o.picture == nil then fail("this card has no picture: give picture = \"\" when you make it") end
    self._doc.picture = tostring(value == nil and "" or value)
    if string.find(self._doc.picture, "^https?:") then client.log("warn", "cairn.widget " .. self.id .. ": the client does not load web pictures; give a data:image/ URL") end
  elseif self._doc.bars and self._doc.bars[key] then
    self:_putBar(key, value, max)
  elseif self._doc.stats and self._doc.stats[key] ~= nil then
    self:_putStat(key, value)
  else
    fail('no field, bar or stat "' .. tostring(key) .. '" in widget ' .. self.id)
  end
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

-- -- forms and tabs ---------------------------------------------------------------------------

local function formOf(p)
  if p.kind == "form" then return p._o end
  return p._o.form
end

--- A form (a form widget, or the `form` of a widget): the values of its fields as the player last left them.
--- @return table Field id to text.
function Widget:values()
  if not formOf(self) then fail(self.id .. " has no form") end
  local out = {}
  for k, v in pairs(self._form) do out[k] = v end
  return out
end

--- Puts text into fields of the form.
--- @param values table Field id to text.
--- @return table This widget.
function Widget:fill(values)
  if not formOf(self) then fail(self.id .. " has no form") end
  local ids = {}
  for id in pairs(values or {}) do ids[#ids + 1] = id end
  table.sort(ids)
  for _, id in ipairs(ids) do
    if self._form[id] == nil then fail('no field "' .. tostring(id) .. '" in ' .. self.id) end
    self._form[id] = tostring(values[id])
    local top = self._parent or self
    local el = top._layout and top._layout.root:find(layoutId(top.id) .. ":" .. (self._parent and (self.id .. ".") or "") .. "field-" .. id)
    if el then el:set({ value = self._form[id] }) end
  end
  return self
end

--- Tabs: the content of one tab, with the methods of its kind (`add`, `clear`, `set`, `rows`, `values`, `fill`).
--- @param id string The tab's id.
--- @return table The tab.
function Widget:tab(id)
  local p = self._parts[id]
  if not p then fail('no tab "' .. tostring(id) .. '" in widget ' .. self.id) end
  return p
end

--- Tabs: shows a tab.
--- @param id string The tab's id.
--- @return table This widget.
function Widget:select(id)
  self:tab(id)
  self._sel = id
  local el = self._layout and self._layout.root:find(layoutId(self.id) .. ":tabs")
  if el then el:set({ selected = layoutId(self.id) .. ":tab-" .. id }) end
  return self
end

--- The id of the tab shown, for a tabs widget.
--- @return string|nil
function Widget:selected()
  return self._sel
end

function Widget:_submit(part)
  local top = part._parent
  local f = formOf(part)
  local values = {}
  for k, v in pairs(part._form) do values[k] = v end
  local send = nil
  if type(f.send) == "string" then
    send = string.gsub(f.send, "{([%w_%-]+)}", function(k) return (string.gsub(values[k] or "", "%c+", " ")) end)
    send = string.match(send, "^%s*(.-)%s*$")
    if send == "" then send = nil end
  end
  local e = { values = values }
  if top then e.tab = part.id end
  self:_emitSend("submit", e, send)
end

-- -- window ---------------------------------------------------------------------------------

local function checkSize(size)
  if type(size) ~= "table" or (size.w == nil and size.h == nil) then fail("a size is {w, h} as lengths") end
  return size
end

--- Sets the window's size, now and each time it is opened. For a docked window it is a proposal: the player's own
--- dock depth wins.
--- @param size table `{ w = "26%", h = "40%" }`; a side left out stays.
--- @return table This widget.
function Widget:setSize(size)
  checkSize(size)
  local old = self._o.size or self:_defaultSize()
  self._o = shallow(self._o)
  self._o.size = { w = size.w or old.w, h = size.h or old.h }
  if self._win then self._win:resize(self._o.size) end
  if not self._closed and self._handle then self._handle.update(self:info()) end
  if not self._closed then emitChange("info", self) end
  return self
end

--- Moves the window: to a dock edge, or `"float"`. It leaves its tab group.
--- @param dock string `"left"`, `"right"`, `"top"`, `"bottom"` or `"float"`.
--- @return table This widget.
function Widget:setDock(dock)
  if not DOCKS[dock] then fail('dock "' .. tostring(dock) .. '" is not one of left, right, top, bottom, float') end
  local stacked = self._o.stack ~= nil or self._o.tab ~= nil
  self._o = shallow(self._o)
  self._o.dock = dock
  self._o.stack, self._o.tab = nil, nil
  if self._win then
    if stacked then
      -- the window manager keeps a window's tab group through dock and float: open it afresh
      self:_shut(false)
      self:_open()
    elseif dock == "float" then
      self._win:float()
    else
      self._win:dockTo(dock)
    end
  end
  if not self._closed and self._handle then self._handle.update(self:info()) end
  if not self._closed then emitChange("info", self) end
  return self
end

--- Puts this widget's window in the same spot as another widget's: the client draws them as one stack with tabs.
--- It takes the other's dock. The `stack` option does the same from the start.
--- @param other table|string The other widget, or its id.
--- @return table This widget.
function Widget:stackWith(other)
  local o = type(other) == "table" and other or reg[self._world .. "/" .. tostring(other)]
  if not o or o == self or o._closed or self._closed then fail('no widget "' .. tostring(type(other) == "table" and other.id or other) .. '" to stack with') end
  local group = o._o.stack or o._o.tab
  if group == nil or group == "" then
    group = "tabs:" .. windowId(o.id) -- the name the window manager gives
    o._o = shallow(o._o)
    o._o.stack = group
  end
  self._o = shallow(self._o)
  self._o.stack, self._o.tab = group, nil
  self._o.dock = o._o.dock
  if self._win and o._win then self._win:tabWith(o._win) end
  if self._handle then self._handle.update(self:info()) end
  emitChange("info", self)
  return self
end

--- Takes this widget out of its stack; it keeps its dock.
--- @return table This widget.
function Widget:unstack()
  if self._o.stack == nil and self._o.tab == nil then return self end
  return self:setDock(self._o.dock or "right")
end

function Widget:_defaultSize()
  local dock = self._o.dock or "right"
  if dock == "float" then return { w = "30%", h = "30%" } end
  return { w = "26%", h = "30%" }
end

function Widget:_winSpec()
  local o = self._o
  local dock = o.dock or "right"
  local spec = { id = windowId(self.id), title = self._title, role = o.role or self.kind, label = self._title, size = o.size or self:_defaultSize() }
  -- A stack is the client's own: windows with one tab group share a dock slot and it draws their tabs.
  local group = o.stack or o.tab
  if group ~= nil and group ~= "" then
    spec.tabGroup = tostring(group)
    if dock == "float" then
      spec.surface = "tab"
    else
      spec.surface = "dock"
      spec.dock = dock
    end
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
  self:_decorate(l)
  return l
end

-- Sends the command (if any) and tells the listeners of `ev`.
function Widget:_emitSend(ev, e, send)
  depth = depth + 1
  if send then
    local ok, err = pcall(client.game.send, send)
    if not ok then client.log("warn", "cairn.widget " .. self.id .. ": not sent: " .. text(err)) end
  end
  self:_fire(ev, e)
  depth = depth - 1
end

function Widget:_wireBody(l, part)
  local top = part._parent
  local prefix = layoutId(self.id) .. ":" .. (top and (part.id .. ".") or "")
  local o = part._o
  local function find(x) return l.root:find(prefix .. x) end
  local function tagged(e)
    if top then e.tab = part.id end
    return e
  end
  local f = formOf(part)
  if f then
    for _, fl in ipairs(f.fields) do
      local el = find("field-" .. fl.id)
      if el then
        local function keep(e) if type(e.value) == "string" then part._form[fl.id] = e.value end end
        el:on("change", keep)
        el:on("submit", function(e)
          keep(e)
          self:_submit(part)
          -- the client empties the box after Enter; `keep = true` puts the text back
          if f.keep then el:set({ value = part._form[fl.id] }) end
        end)
      end
    end
    local b = find("submit")
    if b then b:on("click", function() self:_submit(part) end) end
  end
  if part.kind == "buttons" then
    for i, it in ipairs(o.items or {}) do
      local el = find("item-" .. i)
      if el then
        el:on("click", function() self:_emitSend("click", tagged({ id = it.id or tostring(i), index = i, label = it.label, send = it.send }), it.send) end)
      end
    end
  elseif part.kind == "list" then
    local el = find("rows")
    if el then
      el:on("select", function(e)
        local v = e and e.value
        local idx = type(v) == "number" and v or nil
        local row = type(v) == "table" and v or (idx and (part._doc.rows[idx]) or nil)
        local tpl = o.send
        local send = nil
        if type(tpl) == "string" and row then
          send = string.gsub(tpl, "{(%w+)}", function(k) return tostring(row[k] == nil and "" or row[k]) end)
        end
        self:_emitSend("click", tagged({ index = idx, row = row }), send)
      end)
    end
  end
end

function Widget:_wireElements(l)
  if self.kind ~= "tabs" then
    self:_wireBody(l, self)
    return
  end
  for _, part in ipairs(self._partOrder) do self:_wireBody(l, part) end
  local el = l.root:find(layoutId(self.id) .. ":tabs")
  if el then
    el:on("select", function(e)
      local v = e and e.value
      local part = type(v) == "table" and self._partOrder[(tonumber(v.index) or -1) + 1] or nil
      if not part then return end
      self._sel = part.id
      self:_emitSend("tab", { id = part.id, index = v.index + 1, label = v.label })
    end)
  end
end

-- The text templates, form values, selected tab and colours: what the XML does not carry.
function Widget:_decorate(l)
  local lid = layoutId(self.id) .. ":"
  local theme = self._o.style or {}
  local colours = coloursOn
  local function styled(node, style)
    if next(style) == nil then return end
    local el = l.root:find(lid .. node)
    if el then el:set({ style = style }) end
  end
  if colours then
    local body = {}
    if theme.background then body["color.bg"] = theme.background end
    if theme.text then body["color.text"] = theme.text end
    if theme.accent then body["color.accent"] = theme.accent end
    if theme.caption then body["color.dim"] = theme.caption end
    if theme.border then
      body["color.border"] = theme.border
      body.border = { w = 1, style = "solid", color = theme.border }
    end
    styled("body", body)
  end
  local function caption(node)
    local style = {}
    if colours and theme.caption then style.color = theme.caption end
    if theme.smallCaps then style.css = { ["font-variant"] = "small-caps" } end
    styled(node, style)
  end
  local parts = self.kind == "tabs" and self._partOrder or { self }
  for _, part in ipairs(parts) do
    local prefix = part._parent and (part.id .. ".") or ""
    local o = part._o
    local bars = (part.kind == "bars" and (o.bars or {})) or (part.kind == "card" and barList(o)) or {}
    for _, b in ipairs(bars) do
      local el = l.root:find(lid .. prefix .. "bar-" .. b.id)
      if el and b.text then el:set({ text = b.text }) end
      local style = {}
      if colours and isHex(b.colour) then style.fill = b.colour end
      if theme.smallCaps then style.css = { ["font-variant"] = "small-caps" } end
      styled(prefix .. "bar-" .. b.id, style)
    end
    if part.kind == "stats" or part.kind == "card" then
      for _, st in ipairs(o.stats or {}) do
        caption(prefix .. "stat-" .. st.id .. "-label")
        if colours and isHex(st.colour) then styled(prefix .. "stat-" .. st.id .. "-value", { color = st.colour }) end
      end
    end
    if part.kind == "card" then caption(prefix .. "subtitle") end
    local f = formOf(part)
    if f then
      for _, fl in ipairs(f.fields) do
        local el = l.root:find(lid .. prefix .. "field-" .. fl.id)
        if el and part._form[fl.id] ~= "" then el:set({ value = part._form[fl.id] }) end
      end
    end
  end
  if self.kind == "tabs" then
    local el = l.root:find(lid .. "tabs")
    if el then el:set({ selected = lid .. "tab-" .. self._sel }) end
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
  local group = o.stack or o.tab
  if group ~= nil and group ~= "" then i.stack = tostring(group) end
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
  if self._coloured then readyColours() end
  self:_wire()
  emitChange("add", self)
  if self._o.show ~= false then self:show() end
end

-- A tab has the content methods of a widget; publishing and saving are its widget's.
for _, name in ipairs({ "add", "clear", "set", "rows", "values", "fill", "_addRow", "_addMany", "_setLines", "_fromGmcp", "_restore", "_putBar", "_putStat", "_putCard" }) do
  Part[name] = Widget[name]
end
function Part:_push() self._parent:_push() end
function Part:_save() self._parent:_save() end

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
--- A grid of labelled values: `stats = { {id, label, value, colour} }`, `columns`; `w:set("str", 18)`.
M.stats = make("stats")
--- A picture, a name, a subtitle, bars and stats: `w:set({ name = ..., bars = { xp = { value = 1 } } })`.
M.card = make("card")
--- Tabbed panels: `tabs = { {id, title, kind, ...} }`; `w:tab("chat"):add("hi")`.
M.tabs = make("tabs")
--- Input fields with a button: `fields = { {id, placeholder} }`, `send = "who {q}"`.
M.form = make("form")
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
