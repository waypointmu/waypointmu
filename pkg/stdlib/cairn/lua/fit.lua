-- SPDX-License-Identifier: GPL-3.0-or-later
-- fit: what a host that refuses a whole window for one thing a widget lacks (`abi.strictProps`, WaypointMU) is
-- allowed to be sent. Each thing is mapped to the host's equivalent where there is one, else left out and reported
-- under a stable code (docs/layout.md, "What a strict host is sent"). The twin of cairn-js's src/fit.ts; the
-- table is the catalogue of waypointmu/ui.

local report = require("cairn.report")

local M = {}

-- One widget's props: `name:kind`, kinds s(tring), n(umber), b(ool), l(ist), o(bject), a(ny); `=a|b` is a
-- string that must be one of these; `*` marks a prop the host requires.
local function spec(text)
  local out = {}
  for word in string.gmatch(text, "%S+") do
    local name, kind = string.match(word, "^([%w_%-]+):(.+)$")
    local required = string.sub(kind, -1) == "*"
    if required then kind = string.sub(kind, 1, -2) end
    local p = { kind = kind, required = required }
    if string.sub(kind, 1, 1) == "=" then
      p.kind, p.enum = "s", {}
      for v in string.gmatch(string.sub(kind, 2), "[^|]+") do p.enum[v] = true end
    end
    out[name] = p
  end
  return out
end

local COMMON = spec("id:s label:s tone:=ok|warn|alert|accent|dim tip:s show_if:s style:o a11y:o live:=off|polite|assertive "
  .. "vars:o scope:o variants:o role:s enabled:b anim:o drawn:o menu:l")

local LIST = "rows:a* columns:l selectable:b sort:a"
local WIDGETS = {
  stack = "", grid = "", row = "", col = "", textport = "",
  tabs = "selected:a",
  split = "dir:=row|col ratio:n resizable:b",
  frame = "elbows:l top:l bottom:l nav:l log:b expanded:b current:s",
  label = "text:a runs:l image:a align:=left|center|right hover:o click:b",
  button = "text:a* enabled:b hold_ms:n key:s state:=up|down",
  gauge = "value:a* max:n text:s orientation:=horizontal|vertical|goofy|batty gradient:a fill:a min:n frac:n dir:=ltr|rtl|btt|ttb front:o back:o",
  graph = "value:a* samples:n min:n max:n",
  console = "lines:l wrap:b max:n font:s cmdline:b stamps:b times:l",
  log = "rows:l kinds:a max:n",
  list = LIST, table = LIST,
  tree = "nodes:l expanded:a",
  input = "value:a placeholder:s secret:b",
  select = "options:l value:a",
  toggle = "text:a* value:a* look:=switch|check",
  image = "src:a alt:s* fit:s animate:b",
  canvas = "ops:l alt:s viewBox:l layers:l hits:l boxes:a fonts:l cells:l",
  editor = "value:s lang:s grammar:o completions:l diagnostics:l readonly:b wrap:b tabsize:n",
  menubar = "menus:l", statusbar = "segments:l",
  elbow = "corner:=tl|tr|bl|br color:s text:a thickness:n",
  band = "segments:l text:a color:s edge:=top|bottom",
  radar = "contacts:a rings:n kind:=dish|square range:n heading:n",
  scene = "layers:l entities:a alt:s size:o",
  map = "rooms:a links:a here:a zoom:n",
}
for name, text in pairs(WIDGETS) do WIDGETS[name] = spec(text) end

--- @internal Whether the widget's props are known here. An unknown one is sent everything.
function M.known(widget)
  return WIDGETS[widget] ~= nil
end

local function propOf(widget, prop)
  return WIDGETS[widget][prop] or COMMON[prop]
end

local function name(el)
  return el._as or el.widget
end

--- @internal Reports one thing of an element under a stable code.
function M.note(code, el, what)
  report.note(code, name(el) .. "." .. tostring(what))
end

-- The prop of this widget that means the same as `prop`, or nil.
local function equivalent(el, prop)
  local w = WIDGETS[el.widget]
  local function free(to)
    return el._props[to] == nil and el._bind[to] == nil
  end
  if prop == "value" and w.text and w.value == nil and free("text") then return "text" end
  if prop == "title" and free("label") then return "label" end
  if (prop == "items" or prop == "contacts") and w.rows then return "rows" end
  if (prop == "items" or prop == "rows") and w.nodes then return "nodes" end
  return nil
end

local function isList(v)
  local n = 0
  for _ in pairs(v) do n = n + 1 end
  return n == #v
end

-- The value as the kind the host wants, or nil when it cannot be made one.
local function coerce(p, v)
  local k, t = p.kind, type(v)
  if k == "a" then return v end
  if k == "n" then
    if t == "number" then return v end
    local n = t == "string" and (string.match(v, "^-?%d+$") or string.match(v, "^-?%d+%.%d+$")) and tonumber(v)
    return n or nil
  end
  if k == "b" then
    if t == "boolean" then return v end
    if v == "true" then return true end
    if v == "false" then return false end
    return nil
  end
  if k == "s" then
    if t == "number" or t == "boolean" then v = tostring(v) elseif t ~= "string" then return nil end
    if p.enum and not p.enum[v] then return nil end
    return v
  end
  if t ~= "table" then return nil end
  if k == "l" and not isList(v) then return nil end
  return v
end

--- @internal What to send for a prop being set: the prop's name and value, or nil for nothing. A colour a widget
--- has no prop for goes into its style.
function M.prop(el, prop, value)
  if not WIDGETS[el.widget] then return prop, value end
  local p = propOf(el.widget, prop)
  if not p then
    if value == nil then return nil end
    if (prop == "color" or prop == "fill") and type(value) ~= "table" then
      el._tint = el._tint or {}
      el._tint[prop] = value
      local style = {}
      for k, v in pairs(el._props.style or {}) do style[k] = v end
      style[prop] = value
      return "style", style
    end
    local to = equivalent(el, prop)
    if to then return M.prop(el, to, value) end
    -- A console follows by itself.
    if prop == "follow" and (value == true or value == "true") and (el.widget == "console" or el.widget == "log") then return nil end
    M.note("PROP_DROPPED", el, prop)
    return nil
  end
  if value == nil then return prop, value end
  local v = coerce(p, value)
  if v == nil then
    M.note("VALUE_DROPPED", el, prop)
    return nil
  end
  if prop == "style" and el._tint then
    local style = {}
    for k, x in pairs(v) do style[k] = x end
    for k, x in pairs(el._tint) do if style[k] == nil then style[k] = x end end
    v = style
  end
  return prop, v
end

--- @internal The prop to bind, or nil when the widget has none it can be bound to.
function M.bind(el, prop)
  if not WIDGETS[el.widget] or propOf(el.widget, prop) then return prop end
  local to = equivalent(el, prop)
  if to then return to end
  M.note("BIND_DROPPED", el, prop)
  return nil
end

--- @internal A layout hint as the host reads it, or nil.
function M.hint(el, key, value)
  local v = value
  if key == "order" then
    v = tonumber(value)
    if v then v = math.floor(v) end
  elseif key == "collapse" then
    v = coerce({ kind = "b" }, value)
  elseif type(value) ~= "string" then
    v = nil
  end
  if v == nil then M.note("VALUE_DROPPED", el, key) end
  return v
end

local EMPTY = { button = "", gauge = 0 }
local ALWAYS = { change = true, show = true, hide = true, menu = true }

--- @internal Fits a node about to be sent: what the host requires is filled in, and actions on events the widget
--- does not have are left out. `events` are the widget's events.
function M.node(el, n, events)
  local w = WIDGETS[el.widget]
  if not w then return n end
  for prop, p in pairs(w) do
    if p.required and n.props[prop] == nil and not (n.bind and n.bind[prop]) then
      if prop == "text" then n.props[prop] = n.props.label or EMPTY.button
      elseif prop == "value" then n.props[prop] = EMPTY.gauge
      elseif prop == "alt" then n.props[prop] = "image"
      else n.props[prop] = {} end
      M.note("REQUIRED_FILLED", el, prop)
    end
  end
  local has = {}
  for _, ev in ipairs(events) do has[ev] = true end
  local drop = {}
  for ev in pairs(n.on) do
    if not has[ev] and not ALWAYS[ev] then drop[#drop + 1] = ev end
  end
  table.sort(drop)
  for _, ev in ipairs(drop) do
    n.on[ev] = nil
    M.note("EVENT_DROPPED", el, ev)
  end
  return n
end

return M
