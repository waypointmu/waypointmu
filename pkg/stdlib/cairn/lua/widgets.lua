-- SPDX-License-Identifier: GPL-3.0-or-later
-- widgets: The widget set: Console, Label, Gauge, Button, Input, List, Tree, Table, Map, Radar,
-- Image, Scene, Editor, Menubar, Statusbar, Elbow, Band; and the spec's core and optional widgets
-- (Bar, Toggle, Log, Textport, Graph, Slider, Joystick, Lights, Viewscreen).

local abi = require("cairn.host")
local core = require("cairn.core")
local data = require("cairn.data")
local element = require("cairn.element")
local report = require("cairn.report")

local M = {}
local Element = element.Element
local Container = element.Container

-- ---------------------------------------------------------------------------------------------
-- Widgets.

-- The props a composite widget (slider, joystick, lights) hands to its own root: its id and layout hints.
local function frameProps(p)
  local out = {}
  for _, k in ipairs({ "id", "layout", "visible" }) do
    if p[k] ~= nil then out[k] = p[k] end
  end
  return out
end

--- A console element. Adds `append` and `clear` to the base element.
local ConsoleElement = core.class(Element)
M.ConsoleElement = ConsoleElement

function ConsoleElement:_init(kind, widget, props, map)
  self._lines = {}
  Element._init(self, kind, widget, props, map)
end

--- Appends a line. Spans and links are kept by the renderer.
--- @param line string The line.
--- @return ConsoleElement This console.
function ConsoleElement:append(line)
  local l = self._lines
  l[#l + 1] = tostring(line)
  local max = tonumber(self._props.max or 0) or 0
  if max == 0 then max = 1000 end
  if #l > max then
    local keep = {}
    for i = #l - max + 1, #l do keep[#keep + 1] = l[i] end
    self._lines = keep
    l = keep
  end
  self:_set("lines", core.copy(l))
  return self
end

--- Removes every line.
--- @return ConsoleElement This console.
function ConsoleElement:clear()
  self._lines = {}
  self:_set("lines", {})
  return self
end

--- A scrolling text console.
--- @param p table|nil Props: `max` (lines kept), `follow`, `wrap`, `scrollback`.
--- @return ConsoleElement The console.
function M.Console(p)
  return ConsoleElement.new("console", "console", p or {}, { scrollback = "max" })
end

--- A line of text.
--- @param p table|nil Props: `text`, `align`, `valign`.
--- @return Element The label.
function M.Label(p)
  return Element.new("label", "label", p or {})
end

--- A gauge: a value against a range.
--- @param p table|nil Props: `value`, `min`, `max`, `text`, `vertical`.
--- @return Element The gauge.
function M.Gauge(p)
  p = p or {}
  local rest = core.omit(p, "vertical", "orientation", "label")
  -- GMCP+ 3.2.4 gives a gauge a `label` that is shown on it; the host's `label` is the accessible name.
  if p.label ~= nil and rest.text == nil then rest.text = p.label end
  local orient = p.orientation
  if orient == nil and p.vertical then orient = "vertical" end
  if orient ~= nil and orient ~= "horizontal" and orient ~= "vertical" then
    error(require("cairn.errors").CairnError("UNKNOWN_ORIENTATION", "a gauge's orientation is horizontal or vertical: " .. tostring(orient)), 0)
  end
  local props = core.merge({ value = 0 }, rest)
  if p.label ~= nil then props.label = p.label end
  if orient ~= nil then props.orientation = orient end
  return Element.new("gauge", "gauge", props)
end

--- A pressable button.
--- @param p table|nil Props: `text`, `toggle`, `state`, `command` and `role`.
--- @return Element The button.
function M.Button(p)
  p = p or {}
  local rest = core.omit(p, "role")
  local b = Element.new("button", "button", rest)
  if p.role then
    b:_apply("style", core.merge(rest.style or {}, { fill = p.role }))
  end
  return b
end

--- A single-line input.
--- @param p table|nil Props: `value`, `placeholder` and `prompt`.
--- @return Element The input.
function M.Input(p)
  return Element.new("input", "input", p or {})
end

--- A drop-down list. A choice raises `change` with the chosen value.
--- @param p table|nil Props: `options` (strings, or `{ value, label }`), `value` and `label`.
--- @return Element The drop-down.
function M.Select(p)
  return Element.new("select", "select", p or {})
end

--- A checkbox. A click raises `change` with true or false.
--- @param p table|nil Props: `text`, `value` and `role`.
--- @return Element The checkbox.
function M.Checkbox(p)
  p = p or {}
  local q = core.merge({ text = "", value = false, look = "check" }, core.omit(p, "role"))
  local c = Element.new("checkbox", "toggle", q)
  if p.role then c:_apply("style", core.merge(q.style or {}, { fill = p.role })) end
  return c
end

-- Rows of a list or tree: a function `item` maps each item to a `{ text, value }` row.
local function rows(items, item)
  if type(items) ~= "table" or type(item) ~= "function" then return items end
  local out = {}
  for i, it in ipairs(items) do out[i] = { text = tostring(item(it)), value = it } end
  return out
end
M.rows = rows

--- A list. `item` is a field name (for bound items the engine shows it) or a function (static
--- items).
--- @param p table|nil Props: `items`, `item`, `verbFor` (a template such as `"look {id}"`), `title`.
--- @return Element The list.
--- @raise A string error when `verbFor` is a function: it runs natively, not as code.
function M.List(p)
  p = p or {}
  local item, verbFor, title = p.item, p.verbFor, p.title
  local merged = core.merge({ rows = rows(p.items or {}, item) }, core.omit(p, "items", "item", "verbFor", "title"))
  local l = Element.new("list", "list", merged, { items = "rows" })
  if type(item) == "string" then l:_apply("columns", { item }) end
  if title then l:_apply("label", title) end
  if type(verbFor) == "function" then
    error("List verbFor is a template like 'look {id}': it runs natively, not as code", 2)
  end
  if verbFor then l:_setVerb(data.Verb.new(tostring(verbFor))) end
  return l
end

--- A tree of expandable items.
--- @param p table|nil Props, including `items` and `item`.
--- @return Element The tree.
function M.Tree(p)
  p = p or {}
  local merged = core.merge({ nodes = rows(p.items or {}, p.item) }, core.omit(p, "items", "item"))
  return Element.new("tree", "tree", merged, { items = "nodes" })
end

--- A table of rows and columns.
--- @param p table|nil Props: `items` (the rows), `columns`, `selectable`.
--- @return Element The table.
function M.Table(p)
  p = p or {}
  local merged = core.merge({ rows = p.items or {} }, core.omit(p, "items"))
  return Element.new("table", "table", merged, { items = "rows" })
end

--- A map of the game's world.
--- @param p table|nil Props.
--- @return Element The map.
function M.Map(p)
  return Element.new("map", "map", p or {})
end

--- A radar: contacts around a point.
--- @param p table|nil Props, such as `range` and `contacts`.
--- @return Element The radar.
function M.Radar(p)
  return Element.new("radar", "radar", p or {})
end

--- A picture from the package.
--- @param p table Props: `src` and `alt` (required).
--- @return Element The image.
--- @raise A string error when `alt` is missing.
function M.Image(p)
  if not p or not p.alt then error("Image needs alt text", 2) end
  return Element.new("image", "image", p)
end

--- A drawn scene, such as a sky or a starfield.
--- @param p table|nil Props.
--- @return Element The scene.
function M.Scene(p)
  return Element.new("scene", "scene", core.merge({ alt = "" }, p or {}))
end

--- A multi-line text editor.
--- @param p table|nil Props: `value`, `lang`, `readonly`.
--- @return Element The editor.
function M.Editor(p)
  return Element.new("editor", "editor", p or {}, { language = "lang" })
end

--- A menu bar.
--- @param menus table The menus.
--- @return Element The menu bar.
function M.Menubar(menus)
  return Element.new("menubar", "menubar", { menus = menus })
end

--- A status bar of segments.
--- @param segments table The segments.
--- @return Element The status bar.
function M.Statusbar(segments)
  return Element.new("statusbar", "statusbar", { segments = segments })
end

--- The themed corner of a frame.
--- @param p table|nil Props, such as `corner`.
--- @return Element The elbow.
function M.Elbow(p)
  return Element.new("elbow", "elbow", p or {})
end

--- A themed band across a frame.
--- @param p table|nil Props, such as `role`.
--- @return Element The band.
function M.Band(p)
  return Element.new("band", "band", p or {})
end

core.hooks.label = M.Label

-- ---------------------------------------------------------------------------------------------
-- The spec's core and optional widgets that the host draws natively, or as a fallback (3.2.4).

--- A horizontal bar: one value against a maximum. A horizontal gauge on the host.
--- @param p table|nil Props: `value`, `min` (default 0), `max` (default 100), `label`.
--- @return Element The bar.
function M.Bar(p)
  local q = core.merge({ min = 0, max = 100 }, p or {})
  q.orientation = "horizontal"
  return M.Gauge(q)
end

local ToggleElement = core.class(Element)

-- A host that refuses props it does not know has no `value` on a button: a bound value is its state.
--- @internal
function ToggleElement:bind(prop, source)
  if prop == "value" and abi.strictProps then
    local computed = core.isa(source, data.Computed)
    source = data.computed((computed and ("(" .. source.expr .. ")") or "v") .. ' ? "down" : "up"',
      computed and source.vars or { v = source })
    prop = "state"
  end
  return Element.bind(self, prop, source)
end

--- A two-state toggle: a button with its toggle flag set.
--- @param p table|nil Props: `text`, `value` and the rest of the button's props.
--- @return Element The toggle.
function M.Toggle(p)
  p = p or {}
  local on = p.value ~= nil and p.value ~= false and p.value ~= 0 and p.value ~= ""
  local q = core.merge({ text = core.nullish(p.text, ""), state = on and "down" or "up" }, core.omit(p, "text", "value"))
  -- A host that refuses props it does not know has no toggle flag; the state shows which way it is.
  if not abi.strictProps then q.toggle = true end
  if not abi.strictProps then return M.Button(q) end
  local t = ToggleElement.new("button", "button", core.omit(q, "role"))
  if q.role then t:_apply("style", core.merge(q.style or {}, { fill = q.role })) end
  return t
end

--- A scrolling log of lines: a console on the host.
--- @param p table|nil Props, as `Console`.
--- @return ConsoleElement The log.
function M.Log(p)
  return M.Console(p)
end

--- The player's text pane. The client owns it (GMCP+ section 3.2.13): a package may give it
--- placement hints, not change its behaviour. A console with the id `textport`.
--- @param p table|nil Props, as `Console`.
--- @return ConsoleElement The textport.
function M.Textport(p)
  return M.Console(core.merge({ id = "textport" }, p or {}))
end

-- The block characters a graph draws with, lowest to highest.
local BARS = { "▁", "▂", "▃", "▄", "▅", "▆", "▇", "█" }

--- A line graph of recent samples. There is no native graph on the host, so it draws as a line of
--- block characters, with the newest sample last.
--- @degrades Draws as a label of block characters when the host has no graph.
local GraphElement = core.class(Element)
M.GraphElement = GraphElement

function GraphElement:_init(p)
  p = p or {}
  -- WaypointMU draws a graph itself.
  if abi.strictProps then
    Element._init(self, "graph", "graph", { value = {}, samples = tonumber(core.nullish(p.samples, 60)),
      min = tonumber(p.min), max = tonumber(p.max) })
  else
    Element._init(self, "label", "label", {})
  end
  self._samples = {}
  self._max = tonumber(core.nullish(p.samples, 60))
  self._min = tonumber(core.nullish(p.min, 0))
  if p.max ~= nil then self._maxValue = tonumber(p.max) else self._maxValue = nil end
  self:_render()
end

--- Appends a sample and drops the oldest when the graph is full.
--- @param value number The sample.
--- @return GraphElement This graph.
function GraphElement:push(value)
  local s = self._samples
  s[#s + 1] = tonumber(value)
  if #s > self._max then self._samples = self:_last(s) end
  self:_render()
  return self
end

--- Replaces the samples.
--- @param samples table The samples, oldest first.
--- @return GraphElement This graph.
function GraphElement:set(samples)
  local mapped = {}
  for i, v in ipairs(samples) do mapped[i] = tonumber(v) end
  self._samples = self:_last(mapped)
  self:_render()
  return self
end

-- The last `_max` entries of a list.
function GraphElement:_last(list)
  local keep = {}
  for i = #list - self._max + 1, #list do
    if i >= 1 then keep[#keep + 1] = list[i] end
  end
  return keep
end

function GraphElement:_render()
  if self.widget == "graph" then
    self:_set("value", core.copy(self._samples))
    return
  end
  local top = self._maxValue
  if top == nil then
    top = self._min + 1
    for _, v in ipairs(self._samples) do
      if v > top then top = v end
    end
  end
  local span = top - self._min
  if span == 0 then span = 1 end
  local parts = {}
  for _, v in ipairs(self._samples) do
    local idx = math.floor(((v - self._min) / span) * 7 + 0.5)
    if idx < 0 then idx = 0 end
    if idx > 7 then idx = 7 end
    parts[#parts + 1] = BARS[idx + 1]
  end
  self:_set("text", table.concat(parts))
end

--- A line graph of recent samples.
--- @param p table|nil Props: `samples` (kept, default 60), `min` and `max`.
--- @return GraphElement The graph.
--- @degrades Draws as a label of block characters when the host has no graph.
function M.Graph(p)
  return GraphElement.new(p or {})
end

--- A slider: a value in a range, with a minus button, the value and a plus button. Drawn from
--- buttons and a label, so it works on any host.
--- @degrades Built from a row of buttons and a label, so it always draws.
local SliderElement = core.class(Container)
M.SliderElement = SliderElement

function SliderElement:_init(p)
  p = p or {}
  self._changes = {}
  Container._init(self, "hbox", "row", frameProps(p))
  self._min = tonumber(core.nullish(p.min, 0))
  self._max = tonumber(core.nullish(p.max, 100))
  self._step = tonumber(core.nullish(p.step, 1))
  self._value = math.min(self._max, math.max(self._min, tonumber(core.nullish(p.value, self._min))))
  if p.onChange then table.insert(self._changes, p.onChange) end
  local minus = M.Button({ text = "−" })
  self._label = M.Label({ text = core.numstr(self._value) })
  local plus = M.Button({ text = "+" })
  minus:on("click", function() self:set(self._value - self._step) end)
  plus:on("click", function() self:set(self._value + self._step) end)
  self:add(minus, self._label, plus)
end

--- @internal A host that refuses props it does not know has no `value` on a row: a bound value is shown by the
--- middle label.
function SliderElement:bind(prop, source)
  if prop ~= "value" or not abi.strictProps then return Container.bind(self, prop, source) end
  local dp = math.min(3, #(core.numstr(self._step):match("%.(%d*)") or ""))
  local computed = core.isa(source, data.Computed)
  self._label:bind("text", data.computed("fmt(" .. (computed and source.expr or "v") .. ", " .. dp .. ")",
    computed and source.vars or { v = source }))
  return self
end

--- The current value. Read-only: change it with `set`.
SliderElement._getters.value = function(self) return self._value end
SliderElement._setters.value = function()
  error("slider value is read-only: call slider:set(v)", 2)
end

--- Sets the value, clamped to the range, and tells the listeners if it changed.
--- @param v number The new value.
--- @return SliderElement This slider.
function SliderElement:set(v)
  local nxt = math.min(self._max, math.max(self._min, tonumber(v)))
  if nxt == self._value then return self end
  self._value = nxt
  self._label:_set("text", core.numstr(nxt))
  for _, fn in ipairs(self._changes) do fn(nxt) end
  return self
end

--- Calls `fn` with the new value whenever it changes.
--- @param fn function The listener, called with the value.
--- @return SliderElement This slider.
function SliderElement:onChange(fn)
  table.insert(self._changes, fn)
  return self
end

--- A slider.
--- @param p table|nil Props: `value`, `min` (default 0), `max` (default 100), `step` (default 1), `onChange`.
--- @return SliderElement The slider.
--- @degrades Built from a row of buttons and a label, so it always draws.
function M.Slider(p)
  return SliderElement.new(p or {})
end

--- A two-axis joystick. There is no native joystick on the host, so it draws its two readings as
--- text. A package that needs a real joystick must give it a fallback (GMCP+ section 3.2.4).
--- @degrades Draws as the two axis readings as text.
local JoystickElement = core.class(Element)
M.JoystickElement = JoystickElement

function JoystickElement:_init(p)
  p = p or {}
  Element._init(self, "label", "label", frameProps(p))
  report.reportDegraded("widget", "joystick", "unsupported_widget")
  self._x = 0
  self._y = 0
  if p.label then self:_set("tip", tostring(p.label)) end
  self:_draw()
end

--- The horizontal reading, from -100 to 100.
JoystickElement._getters.x = function(self) return self._x end

--- The vertical reading, from -100 to 100.
JoystickElement._getters.y = function(self) return self._y end

local function clamp100(v)
  local r = math.floor(v + 0.5)
  return math.max(-100, math.min(100, r))
end

--- Sets both readings. Each is rounded and clamped to -100 to 100.
--- @param x number The horizontal reading.
--- @param y number The vertical reading.
--- @return JoystickElement This joystick.
function JoystickElement:set(x, y)
  self._x = clamp100(x)
  self._y = clamp100(y)
  self:_draw()
  return self
end

function JoystickElement:_draw()
  self:_set("text", string.format("X %4d  Y %4d", self._x, self._y))
end

--- A joystick.
--- @param p table|nil Props, such as `label`.
--- @return JoystickElement The joystick.
--- @degrades Draws as the two axis readings as text.
function M.Joystick(p)
  return JoystickElement.new(p or {})
end

--- A panel of named lights, each on or off. There is no native lights widget, so it draws each
--- light as a text marker.
--- @degrades Draws each light as `●` (on) or `○` (off) in a label.
local LightsElement = core.class(Element)
M.LightsElement = LightsElement

function LightsElement:_init(p)
  p = p or {}
  self._lights = {}
  self._order = {}
  Element._init(self, "label", "label", frameProps(p))
  report.reportDegraded("widget", "lights", "unsupported_widget")
  for _, n in ipairs(p.names or {}) do self:set(n, false) end
end

--- Turns a light on or off, adding it if it is new.
--- @param name string The light's name.
--- @param on boolean Whether it is on.
--- @return LightsElement This panel.
function LightsElement:set(name, on)
  if self._lights[name] == nil then table.insert(self._order, name) end
  self._lights[name] = on and true or false
  self:_draw()
  return self
end

--- Whether a light is on.
--- @param name string The light's name.
--- @return boolean True if the light is on.
function LightsElement:get(name)
  return self._lights[name] == true
end

function LightsElement:_draw()
  local parts = {}
  for _, n in ipairs(self._order) do
    parts[#parts + 1] = (self._lights[n] and "●" or "○") .. " " .. n
  end
  self:_set("text", table.concat(parts, "   "))
end

--- A panel of named lights.
--- @param p table|nil Props: `names`, the lights to start with, all off.
--- @return LightsElement The panel.
--- @degrades Draws each light as `●` (on) or `○` (off) in a label.
function M.Lights(p)
  return LightsElement.new(p or {})
end

--- A forward view of contacts: a table of the contacts a view's data package provides. There is no
--- native viewscreen, so the contacts draw as a table, which every host can show.
--- @param p table|nil Props: `contacts` (the rows), plus the table's props.
--- @return Element The viewscreen.
--- @degrades Draws the contacts as a table (`contacts` rows), not as a drawn view.
function M.Viewscreen(p)
  p = p or {}
  report.reportDegraded("widget", "viewscreen", "unsupported_widget")
  return M.Table(core.merge({ items = p.contacts or {}, columns = { "id", "name", "bearing", "range" } }, core.omit(p, "contacts")))
end

return M
