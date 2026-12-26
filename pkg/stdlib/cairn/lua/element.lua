-- SPDX-License-Identifier: GPL-3.0-or-later
-- element: Lengths, the Element base class and Container.

local core = require("cairn.core")
local anim = require("cairn.anim")
local data = require("cairn.data")
local abi = require("cairn.host")
local fit = require("cairn.fit")

local M = {}

-- ---------------------------------------------------------------------------------------------
-- Lengths, layout and props.

--- @internal A length: a number (cells, `"12c"`) or a string such as `"1fr"`, `"50%"`.
local seq = 0

--- The next number in the shared id sequence.
--- @internal
function M.nextSeq()
  seq = seq + 1
  return seq
end

--- @internal Turns a length into its wire form: a number becomes cells (`"12c"`).
function M.len(v)
  if v == nil then return nil end
  if type(v) == "number" then return core.numstr(v) .. "c" end
  return tostring(v)
end

local len = M.len

-- Bound sources: a value of the form `gmcp:...`, `data:...`, or `var:...`.
local function isBindSource(s)
  return (string.find(s, "^gmcp:") or string.find(s, "^data:") or string.find(s, "^var:")) ~= nil
end

-- Binds `prop` to `source` (a path string or a Computed). Appends the patches to `ps`.
local function bindInto(self, prop, source, ps)
  if abi.strictProps then
    prop = fit.bind(self, prop)
    if not prop then return end
  end
  local path
  if core.isa(source, data.Computed) then
    path = "=" .. source.expr
    if next(source.vars) ~= nil then
      for k, v in pairs(source.vars) do self._scope[k] = v end
      self._props.scope = core.copy(self._scope)
      ps[#ps + 1] = { op = "set_prop", node = self.id, prop = "scope", value = self._props.scope }
    end
  else
    path = source
  end
  self._bind[prop] = path
  ps[#ps + 1] = { op = "bind", node = self.id, prop = prop, value = path }
end

-- ---------------------------------------------------------------------------------------------
-- The shared base of everything inside a window.

--- The shared base of everything inside a window. Its properties (`visible`, `text`, `value`, ...)
--- are read and written with `el.name`; a write queues a patch to the host.
local Element = core.class(nil)
M.Element = Element

--- @internal
function Element:_init(kind, widget, props, map)
  props = props or {}
  self.kind = kind
  self.widget = widget
  self.parent = nil
  self._tree = nil
  self._map = map or {}
  self._props = {}
  self._layout = {}
  self._bind = {}
  self._scope = {}
  self._on = {}
  self._handlers = {}
  if props.id ~= nil then
    self.id = tostring(props.id)
  else
    self.id = "_" .. kind .. M.nextSeq()
  end
  core.registry[self.id] = self
  if abi.strictProps then
    -- In one order, so that what is reported is the same every time.
    local keys = {}
    for k in pairs(props) do keys[#keys + 1] = k end
    table.sort(keys)
    for _, k in ipairs(keys) do
      if k ~= "id" then self:_apply(k, props[k]) end
    end
  else
    for k, v in pairs(props) do
      if k ~= "id" then self:_apply(k, v) end
    end
  end
end

--- Maps an API property to node changes. Returns the patches (used when mounted, by `_set`).
--- @internal
function Element:_apply(k, v)
  local ps = {}
  local id = self.id
  local map = self._map
  local function setProp(prop, value)
    if core.isa(value, data.Computed) then
      bindInto(self, prop, value, ps)
      return
    end
    if abi.strictProps then
      prop, value = fit.prop(self, prop, value)
      if not prop then return end
    end
    self._props[prop] = value
    ps[#ps + 1] = { op = "set_prop", node = id, prop = prop, value = value }
  end
  local function setLayout()
    ps[#ps + 1] = { op = "set_layout", node = id, layout = core.copy(self._layout) }
  end

  if abi.strictProps and (k == "variants" or k == "layout") and v ~= nil and type(v) ~= "table" then
    fit.note("VALUE_DROPPED", self, k)
  elseif k == "visible" then
    self._layout.hidden = not v
    setLayout()
  elseif k == "layout" then
    for lk, lv in pairs(v or {}) do
      if lk == "dir" or lk == "x" or lk == "y" or lk == "w" or lk == "h" then
        -- placing children: dir "abs" on a container, x, y, w and h on each child
        self._layout[lk] = len(lv)
        setLayout()
      else
        for _, p in ipairs(self:_apply(lk, lv)) do ps[#ps + 1] = p end
      end
    end
  elseif (k == "min" or k == "max") and type(v) ~= "table" then
    -- A number is the widget's own range prop (a gauge's max); only a table is layout bounds.
    setProp(map[k] or k, v)
  elseif k == "size" then
    if v and v.w ~= nil then self._layout.w = len(v.w) end
    if v and v.h ~= nil then self._layout.h = len(v.h) end
    setLayout()
  elseif k == "min" then
    if v and v.w ~= nil then self._layout.min_w = len(v.w) end
    if v and v.h ~= nil then self._layout.min_h = len(v.h) end
    setLayout()
  elseif k == "max" then
    if v and v.w ~= nil then self._layout.max_w = len(v.w) end
    if v and v.h ~= nil then self._layout.max_h = len(v.h) end
    setLayout()
  elseif k == "grow" then
    self._layout.weight = tonumber(v)
    setLayout()
  elseif k == "gap" or k == "pad" then
    self._layout[k] = len(v)
    setLayout()
  elseif k == "anchor" then
    -- A node on a layout's art takes the bounds of the art group it names (GMCP+ 3.2.2, `anchor`).
    self._layout.anchor = tostring(v)
    setLayout()
  elseif k == "overflow" or k == "collapse" or k == "order" then
    if abi.strictProps then
      v = fit.hint(self, k, v)
      if v == nil then return ps end
    end
    self._layout[k] = v
    setLayout()
  elseif k == "tooltip" then
    setProp("tip", v)
  elseif k == "style" then
    local style = {}
    for sk, sv in pairs(v or {}) do
      if core.isa(sv, data.Computed) or (type(sv) == "string" and isBindSource(sv)) then
        -- computed styles bind a prop the widget has
        local prop = "style_" .. sk
        if sk == "fill" or sk == "color" then prop = sk end
        bindInto(self, prop, sv, ps)
      else
        style[sk] = sv
      end
    end
    setProp("style", style)
  elseif k == "variants" then
    local out = {}
    for vk, vv in pairs(v or {}) do
      local o = {}
      for pk, pv in pairs(vv) do o[map[pk] or pk] = pv end
      out[vk] = o
    end
    setProp("variants", out)
  elseif k == "verb" then
    if core.isa(v, data.Verb) then
      self:_setVerb(v)
    else
      setProp("verb", v)
    end
  else
    setProp(map[k] or k, v)
  end
  return ps
end

--- @internal A verb on this node: list and table rows run it on select, anything else on click.
function Element:_setVerb(v)
  local w = self.widget
  local ev = "click"
  if w == "list" or w == "tree" or w == "table" then ev = "select" end
  local args = core.copy(v.args)
  self._on[ev] = { command = v.template, args = args }
  if self._tree then self:_replace() end
end

--- @internal Replaces this node in the tree (after a change to its actions).
function Element:_replace()
  if self._tree then core.queue(self._tree, { { op = "replace", node = self.id, sub = self:_node() } }) end
end

--- @internal
function Element:_get(k)
  if k == "visible" then return not self._layout.hidden end
  if k == "tooltip" then return self._props.tip end
  return self._props[self._map[k] or k]
end

--- @internal
function Element:_set(k, v)
  local ps = self:_apply(k, v)
  if self._tree and #ps > 0 then core.queue(self._tree, ps) end
end

--- Sets several properties in one call.
--- @param props table Property names and values.
--- @return Element This node.
--- @usage label:set({ text = "Hello", align = "center" })
function Element:set(props)
  for k, v in pairs(props) do self:_set(k, v) end
  return self
end

--- Binds a property to live data (`"gmcp:Char.Vitals.hp"`, `"data:ops.target"`, `"var:x"`)
--- or to a computed value. It is evaluated natively whenever the data changes.
--- @param prop string The property name.
--- @param source string|Computed The source path, or a computed value.
--- @return Element This node.
--- @usage gauge:bind("value", "gmcp:Char.Vitals.hp")
function Element:bind(prop, source)
  local uiProp
  if prop == "items" then
    uiProp = self._map.items or "rows"
  else
    uiProp = self._map[prop] or prop
  end
  local ps = {}
  bindInto(self, uiProp, source, ps)
  if self._tree then core.queue(self._tree, ps) end
  return self
end

--- Removes a binding from a property.
--- @param prop string The property name.
--- @return Element This node.
function Element:unbind(prop)
  local uiProp = self._map[prop] or prop
  self._bind[uiProp] = nil
  if self._tree then core.queue(self._tree, { { op = "bind", node = self.id, prop = uiProp, value = "" } }) end
  return self
end

--- Listens to an event. Events bubble from the element through its containers to the window and
--- the WindowManager. Chainable.
--- @param ev string The event name, such as `"press"`, `"select"` or `"change"`.
--- @param fn function The listener, called with the event table.
--- @return Element This node.
function Element:on(ev, fn)
  local l = self._handlers[ev]
  if not l then
    l = {}
    self._handlers[ev] = l
  end
  l[#l + 1] = fn
  return self
end

--- Removes an event listener.
--- @param ev string The event name.
--- @param fn function The listener to remove.
--- @return Element This node.
function Element:off(ev, fn)
  local l = self._handlers[ev]
  if l then
    for i, f in ipairs(l) do
      if f == fn then
        table.remove(l, i)
        break
      end
    end
  end
  return self
end

--- @internal
function Element:_emit(e)
  local l = self._handlers[e.type]
  if l then
    for _, fn in ipairs(l) do fn(e) end
  end
end

--- Per-display adaptations: `{ tui = {...}, reader = {...}, narrow = {...}, gui = {...} }`,
--- chosen by the engine.
--- @param v table Variant name to property table.
--- @return Element This node.
function Element:variants(v)
  self:_set("variants", v)
  return self
end

--- Animates properties of this node from their current values to the given ones (GMCP+ section
--- 3.2.17). The renderer steps it; no script runs per frame. The legacy form
--- `el:animate(prop, value, ms, ease)` is kept for one cairn version.
--- @param to table|string The property values to reach, by name; or, legacy, a property name.
--- @param opts table|any Timing and easing (see `cairn.anim.tween`); or, legacy, the value.
--- @return AnimHandle The handle.
--- @raise `UNKNOWN_EASING` or `LIMIT_EXCEEDED`.
--- @degrades On a host without animation: the end state is set at once.
--- @usage el:animate({ opacity = 0 }, { ms = 300, ease = "outCubic" })
function Element:animate(...)
  local first = ...
  if type(first) == "string" then
    local prop, value, ms, ease = ...
    local useEase = nil
    if ease ~= nil and ease ~= "ease" then useEase = ease end
    local msv = 200
    if ms ~= nil then msv = tonumber(ms) or 200 end
    return anim.tween(self, { [prop] = value }, { ms = msv, ease = useEase })
  end
  local to, opts = ...
  return anim.tween(self, to, opts or {})
end

--- Plays a standard effect on this node (GMCP+ section 3.2.17).
--- @param name string One of the six standard effects.
--- @param opts table|nil `period`, `ms` and `onDone`.
--- @return AnimHandle The handle.
--- @raise `UNKNOWN_EFFECT`.
--- @usage el:effect("pulse", { period = 1000 })
function Element:effect(name, opts)
  return anim.effect(self, name, opts or {})
end

--- @internal Sets properties at once. Called by the animation module when the host cannot
--- animate, so the node shows its end state.
function Element:_tweenFallback(props)
  for k, v in pairs(props) do
    self:_set(self._map[k] or k, v)
  end
end

--- Unmounts and frees the element.
--- @usage el:dispose()
function Element:dispose()
  if self.parent then self.parent:remove(self) end
  self:_unmount()
  core.registry[self.id] = nil
end

--- @internal
function Element:_node()
  local on = {}
  for _, ev in ipairs(core.eventsOf(self.widget)) do
    on[ev] = { callback = core.dispatcher() }
  end
  -- every element is subscribed to a value change, show and hide (as in cairn-js)
  for _, ev in ipairs({ "change", "show", "hide" }) do
    on[ev] = { callback = core.dispatcher() }
  end
  for ev, spec in pairs(self._on) do
    local merged = core.merge(on[ev] or {}, spec)
    on[ev] = merged
  end
  local n = { id = self.id, widget = self.widget, props = core.copy(self._props), on = on }
  if next(self._bind) ~= nil then n.bind = core.copy(self._bind) end
  if next(self._layout) ~= nil then n.layout = core.copy(self._layout) end
  if abi.strictProps then return fit.node(self, n, core.eventsOf(self.widget)) end
  return n
end

--- @internal
function Element:_mount(tree)
  self._tree = tree
  core.byNode[tree .. "|" .. self.id] = self
end

--- @internal
function Element:_unmount()
  if self._tree then core.byNode[self._tree .. "|" .. self.id] = nil end
  self._tree = nil
end

-- The property accessors of every element. Each is `el.name` (read) and `el.name = v` (write).

--- Whether the node is shown. Setting it hides or shows the node.
Element._getters.visible = function(self) return self:_get("visible") end
Element._setters.visible = function(self, v) self:_set("visible", v) end

--- Whether the node takes input.
Element._getters.enabled = function(self) return self:_get("enabled") end
Element._setters.enabled = function(self, v) self:_set("enabled", v) end

--- The node's visible label.
Element._getters.label = function(self) return self:_get("label") end
Element._setters.label = function(self, v) self:_set("label", v) end

--- The node's role: a theme colour role, such as `"p"` or `"alert"`.
Element._getters.role = function(self) return self:_get("role") end
Element._setters.role = function(self, v) self:_set("role", v) end

--- The hover text.
Element._getters.tooltip = function(self) return self:_get("tooltip") end
Element._setters.tooltip = function(self, v) self:_set("tooltip", v) end

--- The node's style table.
Element._getters.style = function(self) return self:_get("style") end
Element._setters.style = function(self, v) self:_set("style", v) end

--- The node's text.
Element._getters.text = function(self) return self:_get("text") end
Element._setters.text = function(self, v) self:_set("text", v) end

--- The node's value: a number, text or boolean, by widget.
Element._getters.value = function(self) return self:_get("value") end
Element._setters.value = function(self, v) self:_set("value", v) end

--- The top of the value's range (gauges, bars).
Element._getters.max = function(self) return self:_get("max") end
Element._setters.max = function(self, v) self:_set("max", v) end

--- The node's items: rows for a list, nodes for a tree.
Element._getters.items = function(self) return self:_get("items") end
Element._setters.items = function(self, v) self:_set("items", v) end

--- The fill colour.
Element._getters.fill = function(self) return self:_get("fill") end
Element._setters.fill = function(self, v) self:_set("fill", v) end

--- The text colour.
Element._getters.color = function(self) return self:_get("color") end
Element._setters.color = function(self, v) self:_set("color", v) end

--- The hint shown in an empty input.
Element._getters.placeholder = function(self) return self:_get("placeholder") end
Element._setters.placeholder = function(self, v) self:_set("placeholder", v) end

--- The contacts a radar or viewscreen shows.
Element._getters.contacts = function(self) return self:_get("contacts") end
Element._setters.contacts = function(self, v) self:_set("contacts", v) end

--- The lines a console shows.
Element._getters.lines = function(self) return self:_get("lines") end
Element._setters.lines = function(self, v) self:_set("lines", v) end

--- The picture's source.
Element._getters.src = function(self) return self:_get("src") end
Element._setters.src = function(self, v) self:_set("src", v) end

--- The alternative text for a picture or scene.
Element._getters.alt = function(self) return self:_get("alt") end
Element._setters.alt = function(self, v) self:_set("alt", v) end

-- ---------------------------------------------------------------------------------------------
-- Containers.

--- @internal A child: an element, a string (a label), or nil or false (nothing).
local function toElement(c)
  if not c then return nil end
  if type(c) == "string" then return core.hooks.label({ text = c }) end
  return c
end
M.toElement = toElement

--- A container of elements. The child nodes are in `children`, in order.
local Container = core.class(Element)
M.Container = Container

function Container:_init(kind, widget, props, map)
  self.children = {}
  Element._init(self, kind, widget, props, map)
end

--- Adds children at the end.
--- @param ... Element|string|nil The children. Strings become labels; nil and false are skipped.
--- @return Container This container.
function Container:add(...)
  local n = select("#", ...)
  local args = { ... }
  for i = 1, n do self:insert(-1, args[i]) end
  return self
end

--- Inserts a child at a position.
--- @param i number The position (1-based); -1, or a position past the end, appends.
--- @param c Element|string|nil The child.
--- @return Container This container.
function Container:insert(i, c)
  local el = toElement(c)
  if not el then return self end
  el.parent = self
  if i == nil or i < 0 or i >= #self.children then
    table.insert(self.children, el)
  else
    table.insert(self.children, i + 1, el)
  end
  if self._tree then
    core.queue(self._tree, { { op = "insert", node = self.id, sub = el:_node(), index = i } })
    el:_mount(self._tree)
  end
  return self
end

--- Removes a child.
--- @param c Element The child.
--- @return Container This container.
function Container:remove(c)
  for i, x in ipairs(self.children) do
    if x == c then
      table.remove(self.children, i)
      c.parent = nil
      if self._tree then core.queue(self._tree, { { op = "remove", node = c.id } }) end
      c:_unmount()
      return self
    end
  end
  return self
end

--- Removes every child.
--- @return Container This container.
function Container:clear()
  local kids = {}
  for i, c in ipairs(self.children) do kids[i] = c end
  for _, c in ipairs(kids) do self:remove(c) end
  return self
end

--- @internal
function Container:_node()
  local n = Element._node(self)
  n.children = {}
  for i, c in ipairs(self.children) do n.children[i] = c:_node() end
  return n
end

--- @internal
function Container:_mount(tree)
  Element._mount(self, tree)
  for _, c in ipairs(self.children) do c:_mount(tree) end
end

--- @internal
function Container:_unmount()
  for _, c in ipairs(self.children) do c:_unmount() end
  Element._unmount(self)
end

--- Finds an element of this package by id, below this container.
--- @param id string The element's id.
--- @return Element|nil The element, or nil.
function Container:find(id)
  for _, c in ipairs(self.children) do
    if c.id == id then return c end
    if core.isa(c, Container) then
      local f = c:find(id)
      if f then return f end
    end
  end
  return nil
end

return M
