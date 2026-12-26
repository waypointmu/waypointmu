-- SPDX-License-Identifier: GPL-3.0-or-later
-- layout: Builds complete GMCP+ layouts from the compiled form, and the builder calls they are made of:
-- local data, palettes, art with parts and hit regions, package-drawn widgets, slots and actions. The twin
-- of cairn-js's src/layout.ts; docs/layout.md lists the (few) differences.
--
-- Lua forms: the compiled form is a table (JSON objects are tables with string keys, arrays are 1-based
-- sequences, null is nil). Methods take a colon: `layout:mount(win)`. `repeat` is a Lua keyword, so the art
-- element's method is `repeatGroup` (also reachable as `a["repeat"]`). `gnext` is called with colons too:
-- `gnext:on("data", pkg, fn)`, `gnext:send(verb, args)`, `gnext:data(pkg)`.
--
-- There is no microtask in this runtime. Work that cairn-js defers to the end of the turn (a layout's
-- refresh after `publish`, art calls after a mount) is deferred with `core.defer`: it runs when the
-- outermost `cairn.batch` ends, or at once outside a batch.

local core = require("cairn.core")
local abi = require("cairn.host")
local errors = require("cairn.errors")
local data = require("cairn.data")
local element = require("cairn.element")
local containers = require("cairn.containers")
local widgets = require("cairn.widgets")
local report = require("cairn.report")
local lx = require("cairn.layoutxml")
local json = require("cairn.json")
local tpl = require("cairn.template")
local reader = require("cairn.mudart")
local ease = require("cairn.ease")
local client = require("cairn.client")
local anim = require("cairn.anim")
local casing = require("cairn.text")
local fit = require("cairn.fit")

local M = {}
local Container = element.Container

-- The compiled form's readers and the XML layers, re-exported as the layout module's own names.
M.parseXML = lx.parseXML
M.parseXMLChunked = lx.parseXMLChunked
M.fromDOM = lx.fromDOM
M.parseWidgetDefsXML = lx.parseWidgetDefsXML
M.parseCatalogueXML = lx.parseCatalogueXML
M.parseGmcpXML = lx.parseGmcpXML
M.fnv1a = lx.fnv1a
M.parseValue = lx.parseValue
M.parseDefValue = lx.parseDefValue

--- Evaluates a filtered binding or a template (amendment A11) in Lua: the reference semantics, used for action
--- arguments and as the degrade path of a prop the host cannot evaluate natively.
--- @param v table A compiled value: `{ bind, filters }` or `{ tpl }`.
--- @param read function Reads `(pkg, path)` from the data; nil when missing.
--- @return string The text.
--- @usage cairn.layout.renderTemplate({ tpl = { "SHLD ", { bind = { pkg = "S", path = "p" }, filters = { "%d" } }, "%" } }, function(p, x) return doc[p][x] end)
function M.renderTemplate(v, read)
  return tpl.render(v, read)
end

--- The native expression of a filtered binding or a template, as `load` binds it: `{ expr, vars }` for
--- `computed(expr, vars)`, or nil when the host's expression language lacks a function the value needs.
--- @param v table A compiled value: `{ bind, filters }` or `{ tpl }`.
--- @param funcs table|nil The function names of the host's expression language (defaults to the base set).
--- @param source function|nil Maps `(pkg, path)` to a source string; defaults to `gmcp:` for every package.
--- @return table|nil The expression and its vars, or nil.
--- @usage cairn.layout.templateExpr({ bind = { pkg = "Space.Power", path = "w" }, filters = { "si:W" } }, { "si" })
function M.templateExpr(v, funcs, source)
  source = source or function(pkg, path) return "gmcp:" .. pkg .. ((path ~= nil and path ~= "") and ("." .. path) or "") end
  return tpl.nativeExpr(v, funcs or tpl.BASE_FUNCTIONS, source)
end

-- ---------------------------------------------------------------------------------------------
-- Small helpers.

local find, sub = string.find, string.sub
local unpack_ = core.unpack

local function isArray(t)
  return type(t) == "table" and #t > 0 and next(t, #t) == nil
end
local function isObj(v)
  return type(v) == "table" and v ~= json.null and not isArray(v)
end
local function isBound(v)
  return type(v) == "table" and v ~= json.null and not isArray(v)
end

local function sortedKeys(t)
  local ks = {}
  for k in pairs(t) do ks[#ks + 1] = k end
  table.sort(ks, function(a, b) return tostring(a) < tostring(b) end)
  return ks
end

local function clone(v)
  if type(v) ~= "table" or v == json.null then return v end
  local out = {}
  for k, x in pairs(v) do out[k] = clone(x) end
  return out
end

-- A canonical text of a value (sorted keys), for change detection.
local function ser(v)
  local t = type(v)
  if v == nil or v == json.null then return "null" end
  if t == "string" then return string.format("%q", v) end
  if t == "number" then return string.format("%.14g", v) end
  if t == "boolean" then return v and "true" or "false" end
  if t == "table" then
    local parts = {}
    if isArray(v) then
      for i = 1, #v do parts[i] = ser(v[i]) end
      return "[" .. table.concat(parts, ",") .. "]"
    end
    for _, k in ipairs(sortedKeys(v)) do parts[#parts + 1] = string.format("%q", tostring(k)) .. ":" .. ser(v[k]) end
    return "{" .. table.concat(parts, ",") .. "}"
  end
  return tostring(v)
end

local function same(a, b)
  return ser(a) == ser(b)
end

local function split(s)
  local out = {}
  for w in string.gmatch(s, "%S+") do out[#out + 1] = w end
  return out
end

--- Reads a dotted path (`warp.factor`, `pools.0.name`) from a document. Array indexes count from 0 in a path, as
--- in cairn-js, and from 1 in the Lua table.
--- @param doc any The document.
--- @param path string The path; an empty path is the document.
--- @return any The value, or nil.
--- @usage local v = cairn.layout.lookup({ pools = { { name = "a" } } }, "pools.0.name")
function M.lookup(doc, path)
  if path == nil or path == "" then return doc end
  local cur = doc
  for part in string.gmatch(tostring(path) .. ".", "([^.]*)%.") do
    if cur == nil or cur == json.null then return nil end
    if type(cur) ~= "table" then return nil end
    if isArray(cur) then
      local i = tonumber(part)
      if i == nil or i ~= math.floor(i) then return nil end
      cur = cur[i + 1]
    else
      cur = cur[part]
    end
  end
  if cur == json.null then return nil end
  return cur
end
local lookup = M.lookup

local function assign(doc, path, v)
  local parts = {}
  for part in string.gmatch(tostring(path) .. ".", "([^.]*)%.") do parts[#parts + 1] = part end
  local cur = doc
  for i = 1, #parts - 1 do
    if not isObj(cur[parts[i]]) then cur[parts[i]] = {} end
    cur = cur[parts[i]]
  end
  cur[parts[#parts]] = v
end

local function truthy(v)
  return v == true or (type(v) == "number" and v ~= 0) or (type(v) == "string" and v ~= "" and v ~= "false" and v ~= "0")
end

-- A condition of <animate>, <art-state> and <play> (3.2.17): true, or a number other than zero. With
-- `whenIn`, the value's text is one of the words, ignoring case. Filtered values are text, so "true" and a
-- non-zero number written as text hold too.
local function holds(value, whenIn)
  if whenIn and #whenIn > 0 then
    if value == nil then return false end
    local text = casing.lower(tpl.valueText(value))
    for _, w in ipairs(whenIn) do
      if casing.lower(w) == text then return true end
    end
    return false
  end
  if value == true or value == "true" then return true end
  local n = tonumber(value)
  return n ~= nil and n ~= 0
end

local NUMERIC = "^-?%d+$"
local function numeric(s)
  return find(s, NUMERIC) ~= nil or find(s, "^-?%d+%.%d+$") ~= nil
end

--- Rows of an array or an object keyed by id, as `{ key, value }`; an array's key is a row's `name`, else its
--- 0-based index as text, as in cairn-js.
--- @param v any The rows.
--- @return table A sequence of `{ key = text, value = row }`.
function M.rowList(v)
  local out = {}
  if isArray(v) then
    for i, r in ipairs(v) do
      local key = tostring(i - 1)
      if isObj(r) and type(r.name) == "string" and r.name ~= "" then key = r.name end
      out[i] = { key = key, value = r }
    end
  elseif isObj(v) then
    local keys = {}
    for k in pairs(v) do keys[#keys + 1] = tostring(k) end
    table.sort(keys, function(a, b)
      if numeric(a) and numeric(b) then return tonumber(a) < tonumber(b) end
      return a < b
    end)
    for _, k in ipairs(keys) do out[#out + 1] = { key = k, value = v[k] } end
  end
  return out
end
local rowList = M.rowList

-- ---------------------------------------------------------------------------------------------
-- Client-local data (amendment A1): `UI`, `Nav`, and the packages a script publishes.

local localDocs = {}
local liveList = {}
local liveSet = {}
local refreshQueued = false

local function scheduleRefreshAll()
  if refreshQueued then return end
  refreshQueued = true
  core.defer(function()
    refreshQueued = false
    local copy = {}
    for i, l in ipairs(liveList) do copy[i] = l end
    for _, l in ipairs(copy) do l:refresh() end
  end)
end

--- Publishes a client-local data package (amendment A1): the document is readable by every layout's
--- bindings as `{ bind = { pkg, path } }` and by functions in their `data` snapshot. It is never sent to the
--- game. Every live layout recomputes once, after the current turn (the end of the batch, or at once).
--- @param pkg string The package name. It must not be a package the script subscribes to.
--- @param doc any The whole document; it replaces the previous one.
--- @usage cairn.layout.publish("View", { hullText = "HULL 92%" })
function M.publish(pkg, doc)
  local copy = clone(doc)
  localDocs[pkg] = copy
  data.data.set(pkg, copy)
  for _, l in ipairs(liveList) do l._local[pkg] = true end
  scheduleRefreshAll()
end
local publish = M.publish

--- The client's UI state, the local package `UI` (amendment A1). `set` is what the `set` action of a layout does.
M.ui = {}

--- Sets a value of the `UI` package and republishes it.
--- @param path string A dotted path, such as `cid` or `tab.command`.
--- @param value any The value.
--- @usage cairn.layout.ui.set("cid", "11")
function M.ui.set(path, value)
  local doc = isObj(localDocs.UI) and localDocs.UI or {}
  assign(doc, path, value)
  publish("UI", doc)
end

--- Reads a value of the `UI` package.
--- @param path string A dotted path.
--- @return any The value, or nil.
function M.ui.get(path)
  return lookup(localDocs.UI, path)
end

--- Clears the UI state.
function M.ui.reset()
  publish("UI", {})
end

-- ---------------------------------------------------------------------------------------------
-- Palettes (amendment A7).

--- The token sets of a layout, chosen by a bound value, and the colours resolved from them. Static tokens
--- apply under every palette; a palette overrides only the tokens it names. `recolour` is the player's
--- `alert_recolour`: `"full"` applies the whole set, `"edge"` only the tokens marked as edge tokens, `"off"` none.
--- Fields: `spec` (the compiled `palettes` entry), `tokens` (the static tokens), `recolour`, `key` (the name
--- of the palette in force).
local Palette = core.class(nil)
M.Palette = Palette

function Palette:_init(spec, tokens)
  self.spec = spec
  self.tokens = tokens or {}
  self.recolour = "full"
  self._key = spec.default
  self._regs = {}
end

--- The name of the palette in force.
Palette._getters.key = function(self) return self._key end

--- The palettes' names.
--- @return table A sequence of names, sorted.
function Palette:keys()
  return sortedKeys(self.spec.sets)
end

--- Chooses a palette by name; an unknown name chooses the default.
--- @param key string The palette name, such as `"red"`.
--- @return boolean True if the colours changed.
function Palette:use(key)
  local nxt = key
  if self.spec.sets[key] == nil then nxt = self.spec.default end
  if nxt == self._key then return false end
  self._key = nxt
  return true
end

--- Every token with its colour now.
--- @return table Token names to colours.
function Palette:resolved()
  local out = {}
  for k, v in pairs(self.tokens) do out[k] = v end
  for k, v in pairs(self.spec.sets[self.spec.default] or {}) do out[k] = v end
  local set = self.spec.sets[self._key] or {}
  if self.recolour == "full" then
    for k, v in pairs(set) do out[k] = v end
  elseif self.recolour == "edge" then
    for _, t in ipairs(self.spec.edge or {}) do
      if set[t] ~= nil then out[t] = set[t] end
    end
  end
  return out
end

--- The colour of one token now.
--- @param name string A token name, such as `color.accent`.
--- @return string|nil The colour.
function Palette:token(name)
  return self:resolved()[name]
end

--- Registers something that follows a token: `apply` is called now and whenever the colour changes.
--- @param token string The token name.
--- @param apply function Called with the colour.
function Palette:follow(token, apply)
  self._regs[#self._regs + 1] = { token = token, apply = apply }
  local v = self:token(token)
  if v ~= nil then apply(v) end
end

--- @internal Re-applies every registration; called after the palette or the mode changes.
function Palette:_apply()
  local r = self:resolved()
  for _, reg in ipairs(self._regs) do
    if r[reg.token] ~= nil then reg.apply(r[reg.token]) end
  end
end

--- Makes a palette from the compiled `palettes` entry.
--- @param spec table `{ by, default, sets, edge }`.
--- @param tokens table|nil The layout's static tokens.
--- @return Palette The palette.
function M.palette(spec, tokens)
  return Palette.new(spec, tokens)
end

-- ---------------------------------------------------------------------------------------------
-- Art, parts and hit regions (amendments A4, A5, A7).

--- The attributes a part takes (version 1).
M.PART_ATTRS = { "fill", "stroke", "opacity", "text", "x", "y", "rotate", "scale", "scaleX", "scaleY", "skewX", "skewY",
  "visible", "width", "height" }

--- An SVG drawing, a container: its children are placed on the drawing's named groups (a child with an
--- `anchor` takes that group's bounds). On a host that draws art (`abi.art.available`) its groups can be
--- recoloured with `part`, repeated with `repeatGroup`, made clickable with `hit` and animated with
--- `groupEffect`. On a host without art it degrades: it is a plain stack, the drawing is not shown, and each
--- part, hit and effect is kept and reported once (`feature art`, reason `not_implemented`).
--- Fields: `native` (true when the host draws the art itself).
local ArtElement = core.class(Container)
M.ArtElement = ArtElement

local function nativeArt()
  return abi.art ~= nil and abi.art.available == true
end

-- Compiled art is worked out by the host's own reader (abi.mudart) when it has one, else by cairn.mudart's.
-- The host's takes the document's text; a document given as a table is read here. For a host-read drawing only
-- its text and the names it declares are kept (`source` marks it).
local function readArt(source)
  if abi.mudart and type(source) == "string" and find(source, "^%s*{") then
    local info = abi.mudart.info(source)
    local doc = { source = source, states = {}, animations = {}, names = {} }
    for _, id in ipairs(info.ids or {}) do doc.names[id] = true end
    for _, t in ipairs(info.tags or {}) do doc.names["tag:" .. t] = true end
    for _, name in ipairs(info.states or {}) do doc.states[name] = true end
    for _, a in ipairs(info.animations or {}) do doc.animations[a.id] = a end
    doc.cells = info.cells and #info.cells > 0 or nil
    doc.define = info.define == true
    return doc
  end
  return reader.read(source, json.decode)
end

-- A standard effect as an animation of a part's opacity: `{ time, opacity }` keys for a period of 1. The last
-- key is the part as drawn, which is what a player who asked for no motion sees.
local EFFECT_KEYS = {
  pulse = { { 0, 1 }, { 0.5, 0.2 }, { 1, 1 } },
  shimmer = { { 0, 1 }, { 0.5, 0.5 }, { 1, 1 } },
  sweep = { { 0, 0.2 }, { 1, 1 } },
  blink = { { 0, 1 }, { 0.5, 1 }, { 0.5, 0.2 }, { 1, 0.2 }, { 1, 1 } },
}
local function steps(levels)
  local keys = {}
  for i, v in ipairs(levels) do
    keys[#keys + 1] = { (i - 1) / #levels, v }
    keys[#keys + 1] = { i / #levels, v }
  end
  keys[#keys + 1] = { 1, 1 }
  return keys
end
EFFECT_KEYS.scan = steps({ 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9 })
EFFECT_KEYS.flicker = steps({ 1, 0.4, 0.9, 0.3, 0.8, 1, 0.5, 0.9, 0.4, 1, 0.6, 0.8, 0.3, 0.9, 0.7, 1 })

local function jsonText(v)
  return '"' .. (v:gsub('[%z\1-\31"\\]', function(c) return string.format("\\u%04x", string.byte(c)) end)) .. '"'
end

local function jsonValue(v)
  if type(v) == "number" then return string.format("%.14g", v) end
  if type(v) == "boolean" then return tostring(v) end
  return jsonText(tostring(v))
end

-- The drawing's text with animations added to its own, for a host's reader that takes no definitions.
local function withAdded(source, added, order)
  local list = {}
  for _, id in ipairs(order) do
    local a, keys = added[id], {}
    for _, k in ipairs(a.keys) do
      if k[2] ~= nil then keys[#keys + 1] = "[" .. jsonValue(k[1]) .. "," .. jsonValue(k[2]) .. "]" end
    end
    list[#list + 1] = '{"id":' .. jsonText(id) .. ',"target":' .. jsonText(a.target) .. ',"slot":' .. jsonText(a.slot)
      .. ',"repeat":' .. tostring(a.repeats == true) .. (a.ease and (',"ease":' .. jsonText(a.ease)) or "")
      .. ',"keys":[' .. table.concat(keys, ",") .. ']}'
  end
  local text = table.concat(list, ",")
  local _, at = source:find('"animations"%s*:%s*%[')
  if at then
    local rest = source:sub(at + 1)
    return source:sub(1, at) .. text .. (rest:find("^%s*%]") and "" or ",") .. rest
  end
  -- No list: a later key wins over an earlier one.
  return (source:gsub("}%s*$", function() return ',"animations":[' .. text .. "]}" end))
end

-- `added` are the animations made while the script runs (effects, tweens, `define`), in the order of `order`.
local function artFrame(doc, state, added, order)
  local some = order and #order > 0
  if doc.source then
    local source = doc.source
    if some and doc.define then
      local list = {}
      for i, id in ipairs(order) do
        local a = added[id]
        list[i] = { id = id, target = a.target, slot = a.slot, keys = a.keys, ["repeat"] = a.repeats == true,
          ease = a.ease, start = a.start }
      end
      state.define = list
    elseif some then
      source = withAdded(source, added, order)
    end
    return abi.mudart.frame(source, state)
  end
  if some then
    local copy = core.copy(doc)
    copy.animations = core.copy(doc.animations)
    copy.animationIds = core.copy(doc.animationIds or {})
    for _, id in ipairs(order) do
      if not copy.animations[id] then copy.animationIds[#copy.animationIds + 1] = id end
      copy.animations[id] = added[id]
    end
    doc = copy
  end
  return reader.frame(doc, state)
end

-- Whether the drawing has a part or a tag of this name.
local function hasName(doc, ref)
  if doc.names then return doc.names[ref] == true end
  for _, l in ipairs(doc.layers or {}) do
    if l.id == ref then return true end
    for _, t in ipairs(l.tags or {}) do
      if "tag:" .. t == ref then return true end
    end
  end
  return false
end

-- Milliseconds between the frames of an animation cairn runs.
local TICK = 50

local function easeBy(name, f)
  local ok, v = pcall(ease.ease, name, f)
  if ok and type(v) == "number" then return v end
  return f
end

-- Whether this host can show a drawing that has been read: as pictures (abi.canvas), or in a terminal as the
-- character art the drawing carries (abi.cells).
local function showable(doc)
  return abi.canvas == true or (abi.cells == true and doc ~= nil and doc.cells == true)
end

-- The compiled drawing <src> names, for a host that draws pictures but not parts (abi.canvas) or characters
-- (abi.cells); nil when there is none to be had. Art is shipped compiled only; an older name ending .svg means the one beside it.
local function compiledArt(src, read)
  if nativeArt() or not (abi.canvas or abi.cells) or type(src) ~= "string" then return nil end
  local path = (src:gsub("%.svg$", ".mudart"))
  if not path:find("%.mudart$") then return nil end
  local ok, bytes = pcall(read or client.fs.read, path)
  if not ok or type(bytes) ~= "string" then return nil end
  local good, doc = pcall(readArt, bytes)
  if not good then
    abi.log("error", "cairn: " .. path .. ": " .. tostring(doc))
    return nil
  end
  if not showable(doc) then return nil end
  return doc
end

function ArtElement:_init(props)
  props = props or {}
  local native = nativeArt()
  local doc = nil
  if not native then
    if props.doc then
      if showable(props.doc) then doc = props.doc end
    else
      doc = compiledArt(props.src, props.read)
    end
  end
  local p = core.omit(props, "src", "doc", "read")
  -- The engine refuses an `alt` on the stack that stands where a drawing cannot be shown.
  if not native and not doc and abi.strictProps then p.alt = nil end
  if native and props.src ~= nil then p.src = props.src end
  self._parts = {}
  self._pendingList = {}
  self._pendingSet = {}
  self._hits = {}
  self._deferred = {}
  self._rows = {}
  self._states = {}
  self._playing = {}
  self._stopped = {} -- animations that start with the drawing and were stopped
  self._playOn = {} -- click area to the animations a click on it starts
  self._fx = {} -- effects and tweens on the drawing's parts, as animations
  self._fxOrder = {}
  self._own = {} -- animations the script defined, kept until `undefine`
  self._ownOrder = {}
  self._tweens = {} -- the tween of each moving slot, by its id
  self._waiting = {} -- animation id to the handles that finish with it
  self._doc = doc
  Container._init(self, "art", native and "art" or (doc and "canvas" or "stack"), p)
  self.native = native
  self.compiled = doc ~= nil
  if not native and not doc then self._layout.dir = "col" end
  if doc then
    -- A host that reads the drawing loads its fonts too (`_redraw`).
    if doc.fonts and #doc.fonts > 0 then report.reportDegraded("feature", "art fonts", "not_implemented") end
    self:_redraw()
  end
  self:on("hit", function(e)
    local v = e.value or {}
    for _, id in ipairs(self._playOn[tostring(v.ref) .. "\0" .. tostring(v.key)] or {}) do self:play(id) end
    local h = self._hits[v.ref]
    if h then h.handler(e) end
  end)
end

-- A compiled drawing is worked out again, once per turn, and handed to the host as the pictures to show.
function ArtElement:_redraw()
  if self._dirty then return end
  self._dirty = true
  core.defer(function()
    self._dirty = false
    local hits = {}
    for ref, h in pairs(self._hits) do hits[ref] = { value = h.opts.value, name = h.opts.name } end
    local playing = {}
    for _, p in ipairs(self._playing) do playing[#playing + 1] = { id = p.id, at = p.at, play = p.play } end
    for id in pairs(self._stopped) do playing[#playing + 1] = { id = id, stop = true } end
    local added, order = {}, {}
    for _, list in ipairs({ { self._own, self._ownOrder }, { self._fx, self._fxOrder } }) do
      for _, id in ipairs(list[2]) do
        added[id] = list[1][id]
        order[#order + 1] = id
      end
    end
    local frame = artFrame(self._doc, { parts = self._parts, rows = self._rows, hits = hits, states = self._states,
      animations = playing, ease = (not self._doc.source) and easeBy or nil, draws = abi.draws }, added, order)
    for _, what in ipairs(frame.skipped or {}) do report.reportDegraded("feature", "art " .. what, "not_implemented") end
    self._playOn = {}
    for _, h in ipairs(frame.hits or {}) do
      if h.play then self._playOn[tostring(h.ref) .. "\0" .. tostring(h.key)] = h.play end
    end
    core.batch(function()
      if not abi.canvas then
        -- A terminal: the character grids, and where the parts are for the widgets anchored to them. With no
        -- grid (a change characters cannot show) or none that fits, the children are drawn instead.
        self:_set("viewBox", frame.viewBox)
        self:_set("boxes", frame.boxes)
        self:_set("cells", frame.cells or {})
        return
      end
      if not self._fonts and frame.fonts and #frame.fonts > 0 then
        self._fonts = true
        self:_set("fonts", frame.fonts)
      end
      self:_set("viewBox", frame.viewBox)
      self:_set("layers", frame.layers)
      self:_set("hits", frame.hits)
      self:_set("boxes", frame.boxes)
    end)
  end)
end

-- Runs a host art call once the element is mounted, after the patches that mount it.
function ArtElement:_art(fn)
  if not self.native then return end
  if self._tree then core.defer(fn) else self._deferred[#self._deferred + 1] = fn end
end

function ArtElement:_mount(tree)
  Container._mount(self, tree)
  if not self._wasMounted and self.compiled then
    -- What the drawing says starts when it is shown.
    local onLoad = {}
    for id, a in pairs(self._doc.animations or {}) do
      if a.start == "load" and not self._stopped[id] then onLoad[#onLoad + 1] = id end
    end
    table.sort(onLoad)
    for _, id in ipairs(onLoad) do self:play(id) end
  end
  self._wasMounted = true
  -- At mount: every part set so far, merged per group, then the other calls in the order they were made.
  local refs = self._pendingList
  self._pendingList = {}
  self._pendingSet = {}
  local todo = self._deferred
  self._deferred = {}
  if #refs > 0 or #todo > 0 then
    core.defer(function()
      for _, ref in ipairs(refs) do abi.art.part(self.id, ref, clone(self._parts[ref])) end
      for _, f in ipairs(todo) do f() end
    end)
  end
end

--- Sets attributes of the named group `ref`: `fill`, `stroke`, `opacity`, `text`, `x`, `y`, `rotate`, `scale`,
--- `visible`, `width`, `height`. The call is remembered, so a part set before the element is mounted is applied
--- at mount.
--- @param ref string The group's id in the drawing.
--- @param attrs table The attributes to set.
--- @return ArtElement This element.
--- @degrades Kept and reported once; nothing is drawn.
function ArtElement:part(ref, attrs)
  self._parts[ref] = core.merge(self._parts[ref] or {}, attrs)
  if self.compiled then
    self:_redraw()
  elseif not self.native then
    report.reportDegraded("feature", "art", "not_implemented")
  elseif self._tree then
    local copy = clone(attrs)
    core.defer(function() abi.art.part(self.id, ref, copy) end)
  elseif not self._pendingSet[ref] then
    self._pendingSet[ref] = true
    self._pendingList[#self._pendingList + 1] = ref
  end
  return self
end

--- The attributes set on a group so far (what `part` remembered).
--- @param ref string|nil The group; omit for all groups.
--- @return table A copy.
function ArtElement:parts(ref)
  if ref == nil then return clone(self._parts) end
  return clone(self._parts[ref])
end

--- Repeats the group `ref` once per row (the group is the template; it is not drawn itself). Each row
--- carries its key, its value, the attributes of its clone (`self`), attributes of groups inside the clone
--- (`parts`), and whether a click on it raises a `hit` event. `repeat` is a Lua keyword: the method is also
--- reachable as `a["repeat"]`.
--- @param ref string The template group's id.
--- @param rows table `{ { key, value, self, parts = { { ref, attrs } }, clickable } }`.
--- @return ArtElement This element.
--- @degrades Reported once; nothing is drawn.
function ArtElement:repeatGroup(ref, rows)
  if self.compiled then
    self._rows[ref] = clone(rows)
    self:_redraw()
  elseif not self.native then
    report.reportDegraded("feature", "art", "not_implemented")
  else
    local copy = clone(rows)
    self:_art(function() abi.art["repeat"](self.id, ref, copy) end)
  end
  return self
end
ArtElement["repeat"] = ArtElement.repeatGroup

--- Makes the group `ref` a clickable region with hover feedback and keyboard operation. The handler gets
--- the `hit` event: `value` is `{ ref, key, value, x, y }` with the click's position in the drawing's units.
--- A second call for the same `ref` replaces the first.
--- @param ref string The group's id.
--- @param opts table|nil `hoverFill`, `downScale`, `name` (the accessible name), `key` (the keyboard letter), `value` (the key the hit raises).
--- @param handler function|nil Called on a hit.
--- @return function A function that removes the region.
--- @degrades The handler is kept, `fire` can run it, and `hit` is reported once as not implemented.
function ArtElement:hit(ref, opts, handler)
  opts = opts or {}
  handler = handler or core.noop
  self._hits[ref] = { opts = opts, handler = handler }
  if self.compiled then
    self:_redraw()
  elseif not self.native then
    report.reportDegraded("feature", "hit", "not_implemented")
  else
    local o = core.copy(opts)
    self:_art(function() abi.art.hit(self.id, ref, o, core.dispatcher()) end)
  end
  return function()
    self._hits[ref] = nil
    if self.compiled then self:_redraw() end
  end
end

--- Runs a hit region's handler as if it was clicked: the way a script (or a keyboard fallback on a host
--- without art) operates a region.
--- @param ref string The group's id.
--- @param extra table|nil Extra fields of the event value, such as `x` and `y`.
function ArtElement:fire(ref, extra)
  local h = self._hits[ref]
  if not h then return end
  local value = { ref = ref, key = core.nullish(h.opts.value, ref) }
  for k, v in pairs(extra or {}) do value[k] = v end
  h.handler({ type = "hit", target = self, value = value, stopPropagation = function() end })
end

-- An effect on a part of a compiled drawing: an animation of its opacity, run as the drawing's own are.
function ArtElement:_effect(ref, name, opts)
  local keys = EFFECT_KEYS[name]
  if not keys then
    report.note("EFFECT_UNKNOWN", tostring(name))
    return function() end
  end
  if not hasName(self._doc, ref) then
    report.note("EFFECT_NO_TARGET", tostring(ref))
    return function() end
  end
  local period = tonumber(opts and opts.period) or 1000
  if period <= 0 then period = 1000 end
  local id = "cairn-fx:" .. ref .. ":" .. name
  if not self._fx[id] then self._fxOrder[#self._fxOrder + 1] = id end
  local timed = {}
  for i, k in ipairs(keys) do timed[i] = { k[1] * period, k[2] } end
  self._fx[id] = { target = ref, slot = "opacity", keys = timed, repeats = true }
  self:play(id)
  return function() self:stop(id) end
end

--- Plays a standard effect on the group `ref` (`pulse`, `blink`, ...). Named `groupEffect` because `effect`
--- plays an effect on the element itself.
--- @param ref string The group's id.
--- @param name string One of the six standard effects.
--- @param opts table|nil `period` in milliseconds.
--- @return function A function that stops the effect.
--- On a compiled drawing the effect is an animation of the part's opacity.
--- @degrades Reported once on a host that draws no art; nothing plays.
function ArtElement:groupEffect(ref, name, opts)
  if self.compiled then return self:_effect(ref, name, opts) end
  if not self.native then
    report.reportDegraded("feature", "art", "not_implemented")
    return function() end
  end
  local id = nil
  local stopped = false
  local o = core.copy(opts or {})
  self:_art(function()
    if not stopped then id = abi.art.effect(self.id, ref, name, o) end
  end)
  return function()
    stopped = true
    if id ~= nil then abi.art.stop(id) end
  end
end

local function indexOf(list, value, key)
  for i, v in ipairs(list) do
    if (key and v[key] or v) == value then return i end
  end
end

--- Sets one of the drawing's own states (compiled art, `states`): all its changes at once. States apply over
--- what `part` set, in the order they were set; a layer whose picture does not change is not drawn again.
--- @param name string The state.
--- @param on boolean|nil False clears it instead.
--- @return ArtElement This element.
--- @degrades Reported once on a drawing cairn does not draw itself.
function ArtElement:setState(name, on)
  if not self.compiled then
    report.reportDegraded("feature", "art states", "not_implemented")
    return self
  end
  local i = indexOf(self._states, name)
  if on == false then
    if not i then return self end
    table.remove(self._states, i)
  else
    if i then return self end
    if not self._doc.states[name] then abi.log("warn", "cairn: the drawing has no state " .. tostring(name)) end
    self._states[#self._states + 1] = name
  end
  self:_redraw()
  return self
end

--- Clears a state.
--- @param name string The state.
--- @return ArtElement This element.
function ArtElement:clearState(name)
  return self:setState(name, false)
end

--- The states that are set, in the order they were set.
--- @return table The names.
function ArtElement:states()
  return core.copy(self._states)
end

function ArtElement:_stopClock()
  if self._clock ~= nil then client.timer.cancel(self._clock) end
  self._clock = nil
end

function ArtElement:_tick()
  -- A drawing that has been taken off the screen stops counting.
  if self._wasMounted and not self._tree then return self:_stopClock() end
  local running = false
  for _, p in ipairs(self._playing) do
    if not p.done then
      p.at = p.at + TICK
      local _, done = reader.sample(self:_animationOf(p.id), p.at)
      p.done = done
      running = running or not done
    end
  end
  if not running then self:_stopClock() end
  self:_redraw()
end

--- Runs one of the drawing's own animations (compiled art, `animations`) from its start. One that does not
--- repeat stays on its last key until `stop`. A host with its own reader of compiled art runs it; elsewhere it
--- moves on the client's timers, and on a client without timers it is shown on its last key.
--- @param id string The animation.
--- @return function A function that stops it.
--- @degrades Reported once on a drawing cairn does not draw itself.
function ArtElement:play(id)
  local function stop() self:stop(id) end
  if not self.compiled then
    report.reportDegraded("feature", "art animation", "not_implemented")
    return stop
  end
  if not self:_animationOf(id) then
    abi.log("warn", "cairn: the drawing has no animation " .. tostring(id))
    return stop
  end
  self._stopped[id] = nil
  local i = indexOf(self._playing, id, "id")
  if i then table.remove(self._playing, i) end
  local p = { id = id, at = 0 }
  if self._doc.source then
    -- The host runs it for as long as it is listed; a new number starts it again.
    self._runs = (self._runs or 0) + 1
    p.at, p.play = nil, self._runs
  elseif not client.client.can("timers") then
    report.reportDegraded("feature", "art animation", "not_implemented")
    p.at, p.done = nil, true
  elseif self._clock == nil then
    self._clock = client.timer.every(TICK, function() self:_tick() end)
  end
  self._playing[#self._playing + 1] = p
  self:_redraw()
  return stop
end

--- Stops an animation; what it moved goes back to what it was. A tween stopped this way leaves the part
--- where it started. Handles waiting on it are done.
--- @param id string|nil The animation; omit to stop all.
--- @return ArtElement This element.
function ArtElement:stop(id)
  local changed, running = false, false
  for name, a in pairs(self._doc and self._doc.animations or {}) do
    if a.start == "load" and (id == nil or id == name) and not self._stopped[name] then
      self._stopped[name], changed = true, true
    end
  end
  for i = #self._fxOrder, 1, -1 do
    local name = self._fxOrder[i]
    if id == nil or id == name then
      table.remove(self._fxOrder, i)
      self._fx[name] = nil
      changed = true
    end
  end
  for i = #self._playing, 1, -1 do
    if id == nil or self._playing[i].id == id then
      table.remove(self._playing, i)
      changed = true
    elseif not self._playing[i].done then
      running = true
    end
  end
  if not running then self:_stopClock() end
  if changed and self.compiled then self:_redraw() end
  local done = {}
  for name, handles in pairs(self._waiting or {}) do
    if id == nil or id == name then done[#done + 1] = name end
  end
  table.sort(done)
  for _, name in ipairs(done) do
    local handles = self._waiting[name]
    self._waiting[name] = nil
    if self._tweens[name] then
      if self._tweens[name].timer ~= nil then client.timer.cancel(self._tweens[name].timer) end
      self._tweens[name] = nil
    end
    for _, h in ipairs(handles) do h:_finish() end
  end
  return self
end

-- --- animations a script makes (gmcpkg standard document 14, section 3) ---

local MAX_DEFINED, MAX_DEFINED_KEYS, MAX_LOOPS = 64, 256, 50

function ArtElement:_animationOf(id)
  return self._fx[id] or self._own[id] or (self._doc and self._doc.animations[id])
end

-- The value a part's slot has with nothing moving it, for a drawing cairn reads itself (a host that reads the
-- drawing works this out itself, from a key that has only a time).
local DEFAULTS = { x = 0, y = 0, rotate = 0, skewX = 0, skewY = 0, scale = 1, scaleX = 1, scaleY = 1, opacity = 1, visible = true }
function ArtElement:_resting(ref, slot)
  local set = self._parts[ref]
  if set and set[slot] ~= nil then return set[slot] end
  for _, l in ipairs(self._doc.layers or {}) do
    local mine = l.id == ref
    for _, t in ipairs(l.tags or {}) do mine = mine or "tag:" .. t == ref end
    if mine then
      local tagged
      for _, t in ipairs(l.tags or {}) do
        local p = self._parts["tag:" .. t]
        if p and p[slot] ~= nil then tagged = p[slot] end
      end
      local own = l.id and self._parts[l.id]
      if own and own[slot] ~= nil then return own[slot] end
      if tagged ~= nil then return tagged end
      if l.slots and l.slots[slot] ~= nil then return l.slots[slot] end
      break
    end
  end
  return DEFAULTS[slot]
end

-- Keys as they are kept: for a host that reads the drawing as written; else with each key that has no value
-- given the part's value now.
function ArtElement:_keys(target, slot, keys)
  if self._doc.source then return keys end
  local rest = self:_resting(target, slot)
  local out = {}
  for i, k in ipairs(keys) do
    local v = k[2]
    if v == nil then
      v = rest
      if v == nil then
        for _, other in ipairs(keys) do
          if other[2] ~= nil then v = other[2]; break end
        end
      end
    end
    if type(v) == "string" and tonumber(v) then v = tonumber(v) end
    out[i] = { k[1], v }
  end
  return out
end

local function room(self)
  return #self._ownOrder + #self._fxOrder < MAX_DEFINED
end

--- Makes an animation of the drawing, in the form a compiled file declares them. `play`, `run` and `stop`
--- take its id; one with the id of a declared animation takes its place. At most 64 per drawing, with the
--- tweens and effects running, and 256 keys each.
--- @param spec table `id`, `target` (a part, or `tag:<name>`), `slot`, `keys` (`{ { ms, value }, ... }` in time
--- order; `{ ms }` alone is the part's own value), `ease`, `loop` (or `["repeat"]`) true to run for ever, and
--- `start` (`"load"` to start now, `"click"` to start when its target is clicked).
--- @return string The id.
--- @raise `BAD_ART` for a definition that is not one, `LIMIT_EXCEEDED` beyond the limits.
--- @degrades Reported once on a drawing cairn does not draw itself.
--- @usage a:define({ id = "spin", target = "tag:fan", slot = "rotate", keys = { { 0, 0 }, { 800, 360 } }, loop = true })
function ArtElement:define(spec)
  local function bad(why) error(errors.CairnError("BAD_ART", "animation: " .. why), 0) end
  if type(spec) ~= "table" or type(spec.id) ~= "string" or spec.id == "" then bad("it needs an id") end
  if type(spec.target) ~= "string" or type(spec.slot) ~= "string" then bad("it needs a target and a slot") end
  if not spec.slot:find("^[A-Za-z_][A-Za-z0-9_.-]*$") then bad("not a slot: " .. spec.slot) end
  if type(spec.keys) ~= "table" or #spec.keys == 0 then bad("it needs keys") end
  if #spec.keys > MAX_DEFINED_KEYS then error(errors.CairnError("LIMIT_EXCEEDED", "more than 256 keys"), 0) end
  local keys, last = {}, 0
  for i, k in ipairs(spec.keys) do
    local t = type(k) == "table" and k[1]
    local kind = type(t) == "number" and type(k[2])
    if not t or type(t) ~= "number" or t < last or t > 3600000 or not (kind == "nil" or kind == "number" or kind == "string" or kind == "boolean") then
      bad("key " .. i .. " is not { milliseconds, value } in time order")
    end
    last = t
    keys[i] = { t, k[2] }
  end
  if spec.ease ~= nil and not pcall(ease.ease, spec.ease, 0) then bad("unknown easing " .. tostring(spec.ease)) end
  if not self.compiled then
    report.reportDegraded("feature", "art animation", "not_implemented")
    return spec.id
  end
  if not hasName(self._doc, spec.target) then report.note("EFFECT_NO_TARGET", spec.target) end
  if not self._own[spec.id] then
    if not room(self) then error(errors.CairnError("LIMIT_EXCEEDED", "more than 64 animations on one drawing"), 0) end
    self._ownOrder[#self._ownOrder + 1] = spec.id
  end
  local start = (spec.start == "load" or spec.start == "click") and spec.start or "script"
  self._own[spec.id] = { target = spec.target, slot = spec.slot, keys = self:_keys(spec.target, spec.slot, keys),
    repeats = spec.loop == true or spec["repeat"] == true, ease = spec.ease, start = start }
  if start == "load" then self:play(spec.id) else self:_redraw() end
  return spec.id
end

--- Removes an animation made with `define`.
--- @param id string The animation.
--- @return ArtElement This element.
function ArtElement:undefine(id)
  if not self._own[id] then return self end
  self:stop(id)
  self._own[id] = nil
  for i, name in ipairs(self._ownOrder) do
    if name == id then
      table.remove(self._ownOrder, i)
      break
    end
  end
  self:_redraw()
  return self
end

-- Plays `id` and finishes `h` when it has played through (a repeating one: when stopped).
function ArtElement:_run(id, h)
  local a = self.compiled and self:_animationOf(id)
  self:play(id)
  if not a then return h:_finish() end
  local list = self._waiting[id] or {}
  self._waiting[id] = list
  list[#list + 1] = h
  h._stopper = function() self:stop(id) end
  local repeats = a.repeats or a["repeat"] == true
  if repeats then return end
  local ms = a.duration or (a.keys and a.keys[#a.keys][1]) or 0
  local function over()
    local waiting = self._waiting[id]
    if not waiting then return end
    for i, other in ipairs(waiting) do
      if other == h then
        table.remove(waiting, i)
        h:_finish()
        break
      end
    end
  end
  if not client.client.can("timers") then return over() end
  client.timer.after(ms, over)
end

--- Runs an animation and says when it is over: `play` as a handle, for `cairn.anim.sequence` and `parallel`.
--- @param id string A declared or defined animation.
--- @param opts table|nil `onDone`.
--- @return AnimHandle The handle.
function ArtElement:run(id, opts)
  return anim.play(self, id, opts)
end

-- The tween keys of one slot: `{ ms }` is where the part is. Returns the keys and whether they end at `value`.
local function tweenKeys(value, o)
  local keys, t = { { 0 } }, o.delay
  if t > 0 then keys[#keys + 1] = { t } end
  local passes = o.loop < 0 and (o.yoyo and 2 or 1) or o.loop + 1
  local there = false
  for pass = 1, passes do
    local back = o.yoyo and pass % 2 == 0
    if pass > 1 and not o.yoyo then keys[#keys + 1] = { t } end
    t = t + o.ms
    keys[#keys + 1] = back and { t } or { t, value }
    there = not back
  end
  return keys, there, t
end

-- A tween of a part: each slot an animation from where it is to its new value, run by the drawing. One timer
-- ends it and leaves the part there.
function ArtElement:_tween(ref, to, opts, h)
  local o = { ms = opts.ms, ease = opts.ease, yoyo = opts.yoyo and true or false,
    delay = math.max(0, math.min(60000, tonumber(opts.delay) or 0)),
    loop = opts.loop == true and -1 or math.floor(tonumber(opts.loop) or 0) }
  if o.loop > MAX_LOOPS then error(errors.CairnError("LIMIT_EXCEEDED", "tween loop is at most 50, or -1 for ever"), 0) end
  local function jump()
    self:part(ref, to)
    h:_finish()
  end
  if not self.compiled then return jump() end
  if not hasName(self._doc, ref) then
    report.note("EFFECT_NO_TARGET", tostring(ref))
    return h:_finish()
  end
  if not client.client.can("timers") or (self._doc.source and not self._doc.define) then
    report.reportDegraded("feature", "art animation", "not_implemented")
    return jump()
  end
  local slots = {}
  for k in pairs(to) do slots[#slots + 1] = k end
  table.sort(slots)
  local ids, ends, total = {}, {}, 0
  for _, slot in ipairs(slots) do
    local id = "cairn-tween:" .. ref .. ":" .. slot
    self:_settle(id)
    if not self._fx[id] then
      if not room(self) then error(errors.CairnError("LIMIT_EXCEEDED", "more than 64 animations on one drawing"), 0) end
      self._fxOrder[#self._fxOrder + 1] = id
    end
    local keys, there, over = tweenKeys(to[slot], o)
    self._fx[id] = { target = ref, slot = slot, keys = self:_keys(ref, slot, keys), repeats = o.loop < 0, ease = o.ease }
    if there then ends[slot] = to[slot] end
    ids[#ids + 1] = id
    total = over
  end
  local left = #ids
  local function one() -- a slot's tween is over, or gave way to another
    left = left - 1
    if left == 0 then h:_finish() end
  end
  local waiter = { _finish = one }
  for _, id in ipairs(ids) do
    self._tweens[id] = { ref = ref, slot = self._fx[id].slot, to = ends[self._fx[id].slot] }
    self._waiting[id] = { waiter }
    self:play(id)
  end
  h._stopper = function(s)
    if s and s.finish then self:part(ref, to) end
    for _, id in ipairs(ids) do
      if self._waiting[id] and self._waiting[id][1] == waiter then self:stop(id) end
    end
  end
  if o.loop >= 0 then
    client.timer.after(total, function()
      for _, id in ipairs(ids) do
        if self._waiting[id] and self._waiting[id][1] == waiter then
          local t = self._tweens[id]
          if t.to ~= nil then self:part(t.ref, { [t.slot] = t.to }) end
          self:stop(id)
        end
      end
    end)
  end
end

-- Before a slot's tween is replaced, the part is left where it is now (exactly where cairn runs the frames,
-- else where it was going), so the next one starts from there.
function ArtElement:_settle(id)
  local t = self._tweens[id]
  if not t then return end
  local value = t.to
  if not self._doc.source then
    for _, p in ipairs(self._playing) do
      if p.id == id and p.at then value = (reader.sample(self._fx[id], p.at, easeBy)) end
    end
  end
  if value ~= nil then self:part(t.ref, { [t.slot] = value }) end
  self:stop(id)
end

--- A part of the drawing (a group's id, or `tag:<name>`) as something to animate: it takes `animate` and
--- `effect` as an element does, and `cairn.anim.tween` and `cairn.anim.effect`.
--- @param ref string The part.
--- @return table The target.
--- @usage a:target("needle"):animate({ rotate = 90 }, { ms = 600, ease = "outBack" })
function ArtElement:target(ref)
  local art = self
  local t = { ref = ref, art = art }
  function t:animate(to, opts) return anim.tween(self, to, opts or {}) end
  function t:effect(name, opts) return anim.effect(self, name, opts or {}) end
  function t:_artTween(to, opts, h) art:_tween(ref, to, opts, h) end
  function t:_artEffect(name, opts, h)
    local stop = art:groupEffect(ref, name, opts)
    h._stopper = function() stop() end
    local ms = tonumber(opts.ms) or 0
    if not art.compiled and not art.native then return h:_finish() end
    if ms > 0 and client.client.can("timers") then
      client.timer.after(ms, function() if not h.done then h:stop() end end)
    end
  end
  function t:_tweenFallback(to) art:part(ref, to) end
  return t
end

--- Removes the drawing, and stops its animations.
function ArtElement:dispose()
  self:_stopClock()
  self._waiting, self._tweens = {}, {} -- what is still timed finds nothing to do
  return Container.dispose(self)
end

--- Adds the drawing to a container.
--- @param target Container A window, container or slot.
--- @return ArtElement This element.
function ArtElement:show(target)
  target:add(self)
  return self
end

--- With a child, removes that child, as any container does; with none, removes the drawing itself.
--- @param child Element|nil A child, or nil.
function ArtElement:remove(child)
  if child == nil then
    self:dispose()
    return self
  end
  return Container.remove(self, child)
end

--- Makes an art element.
--- @param props table|nil `src`, `alt`, and layout hints.
--- @return ArtElement The element.
function M.art(props)
  return ArtElement.new(props or {})
end

--- Makes a hit region on an art element: sugar for `artElement:hit`.
--- @param a ArtElement The art element.
--- @param ref string The group's id.
--- @param opts table|nil See `ArtElement:hit`.
--- @param handler function|nil Called on a hit.
--- @return function A function that removes the region.
function M.hit(a, ref, opts, handler)
  return a:hit(ref, opts, handler)
end

-- ---------------------------------------------------------------------------------------------
-- Compiled art on its own (gmcpkg standard document 14), the namespace `cairn.mudart`.

--- Compiled art: `load`, `show`, and on what they return `part` (a group, or `tag:<name>` for every layer with
--- that tag), `repeatGroup` (also `["repeat"]`), `hit`, `setState`, `clearState`, `states`, `play`, `stop`,
--- `show` and `remove`.
M.mudart = {}

--- Loads a drawing.
--- @param source string|table The path of a `.mudart` file, its JSON text, or the decoded table.
--- @param opts table|nil `read(path)` (default `cairn.fs.read`, which for a contained package reads its own
--- files), `alt`, `id` and layout hints.
--- @return ArtElement The drawing, not yet shown.
--- @raise `BAD_ART` when it cannot be read.
--- @degrades On a host that draws neither art nor pictures: an empty element, and its changes are reported.
--- @usage local a = cairn.mudart.load("art/bridge.mudart"):show(window)
function M.mudart.load(source, opts)
  opts = opts or {}
  local props = core.omit(opts, "read")
  if type(source) == "string" and not find(source, "^%s*{") then
    if nativeArt() then
      props.src = source
      return ArtElement.new(props)
    end
    local ok, bytes = pcall(opts.read or client.fs.read, source)
    if not ok or type(bytes) ~= "string" then
      error(errors.CairnError("BAD_ART", "cannot read " .. source), 0)
    end
    source = bytes
  end
  local ok, doc = pcall(readArt, source)
  if not ok then error(errors.CairnError("BAD_ART", tostring(doc)), 0) end
  props.doc = doc
  return ArtElement.new(props)
end

--- Loads a drawing, if it is not one already, and adds it to a container.
--- @param source ArtElement|string|table As for `load`, or a loaded drawing.
--- @param target Container A window, container or slot.
--- @param opts table|nil As for `load`.
--- @return ArtElement The drawing.
function M.mudart.show(source, target, opts)
  local a = core.isa(source, ArtElement) and source or M.mudart.load(source, opts)
  return a:show(target)
end

-- ---------------------------------------------------------------------------------------------
-- A script's own SVG.

local function viewBoxOf(svg)
  local head = svg:match("<svg[^>]*>") or ""
  local box = head:match("viewBox%s*=%s*[\"']([^\"']+)")
  if box then
    local v = {}
    for n in box:gmatch("[%-%d%.eE]+") do v[#v + 1] = tonumber(n) end
    if #v == 4 and v[3] > 0 and v[4] > 0 then return v end
  end
  local w = tonumber((head:match("%swidth%s*=%s*[\"'](%d+)")) or "")
  local h = tonumber((head:match("%sheight%s*=%s*[\"'](%d+)")) or "")
  return { 0, 0, w or 100, h or 100 }
end

--- A script's own SVG on screen, made with `cairn.svg`.
local SvgElement = core.class(element.Element)
M.SvgElement = SvgElement

--- Shows other SVG text in place of the old.
--- @param svg string A whole SVG document.
--- @return SvgElement This element.
function SvgElement:update(svg)
  svg = tostring(svg)
  if self.widget ~= "canvas" then return self end
  local box = viewBoxOf(svg)
  core.batch(function()
    self:_set("viewBox", box)
    self:_set("layers", { { key = "svg", svg = svg, x = box[1], y = box[2], w = box[3], h = box[4] } })
  end)
  return self
end

--- A picture made of SVG text the script has, kept in proportion.
--- @param props string|table The SVG, or `{ svg = ..., alt = ..., ... }` with layout hints.
--- @return SvgElement The element; `update(svg)` changes it.
--- @degrades A label with the alternative text, on a host that cannot show SVG text.
function M.svg(props)
  if type(props) == "string" then props = { svg = props } end
  props = props or {}
  local rest = core.omit(props, "svg")
  if not abi.canvas then
    report.reportDegraded("widget", "svg", "unsupported_widget")
    rest.text = rest.alt or "[picture]"
    return SvgElement.new("label", "label", rest)
  end
  local el = SvgElement.new("svg", "canvas", rest)
  if props.svg then el:update(props.svg) end
  return el
end

-- ---------------------------------------------------------------------------------------------
-- Slots and regions (amendment A6).

--- A place in a chrome layout where another layout is drawn (`<slot region>`). `fill` puts a layout's root
--- inside; `clear` empties it. Fields: `region` (the region this slot shows, `"main"` unless the layout says
--- otherwise) and `content` (the layout drawn in it, or nil).
local Slot = core.class(Container)
M.Slot = Slot

function Slot:_init(props)
  props = props or {}
  local region = props.region
  Container._init(self, "slot", "stack", core.omit(props, "region"))
  self.region = region and tostring(region) or "main"
  self._layout.dir = "col"
  self._filled = nil
end

--- The layout drawn in the slot, or nil.
Slot._getters.content = function(self) return self._filled end

--- Draws a layout inside the slot, replacing what was there.
--- @param l Layout|nil The layout, or nil to empty the slot.
--- @return Slot This slot.
function Slot:fill(l)
  self:clear()
  self._filled = l
  if l then self:add(l.root) end
  return self
end

--- Draws a layout in the slot: the method `Slot:fill`. Every element has a `fill` colour property, whose getter
--- would hide the method on a slot; a slot has no colour of its own, so the getter answers with the method.
Slot._getters.fill = function() return Slot.fill end

--- Makes a slot.
--- @param props table|nil `region` and layout hints.
--- @return Slot The slot.
function M.slot(props)
  return Slot.new(props or {})
end

-- ---------------------------------------------------------------------------------------------
-- Package-drawn widgets (amendment A5).

local defs = {}
local defOrder = {}

--- Registers a package-drawn widget: SVG art with named parts driven by the instance's props, by rows and by
--- functions. A layout node whose widget name is `def.id` is then drawn from it; on a host without art it is
--- drawn as the first of `def.fallback` that cairn can draw.
--- @param def table The definition (see docs/layout.md for its fields).
--- @raise `BAD_WIDGET_DEF` when the definition has no id.
function M.defineWidget(def)
  if type(def) ~= "table" or type(def.id) ~= "string" or def.id == "" then
    error(errors.CairnError("BAD_WIDGET_DEF", "a widget definition needs an id"), 0)
  end
  if defs[def.id] == nil then defOrder[#defOrder + 1] = def.id end
  defs[def.id] = def
end

--- The registered widget definitions' ids.
--- @return table The ids, in registration order.
function M.widgetDefs()
  local out = {}
  for i, id in ipairs(defOrder) do out[i] = id end
  return out
end

--- Registers every definition of a widget-definitions file: its compiled form (`{ kind = "widget-defs", defs }`),
--- its JSON text, or its XML (parsed in script).
--- @param src table|string The compiled table, its JSON text, or the XML text.
--- @return table The ids registered.
function M.defineWidgets(src)
  local doc = src
  if type(src) == "string" then
    if find(src, "^%s*{") then doc = json.decode(src) else doc = lx.parseWidgetDefsXML(src) end
  end
  local ids = {}
  for _, d in ipairs(doc.defs or {}) do
    M.defineWidget(d)
    ids[#ids + 1] = d.id
  end
  return ids
end

-- ---------------------------------------------------------------------------------------------
-- Building elements from compiled nodes.

local MAKERS
local function makers()
  if MAKERS then return MAKERS end
  MAKERS = {
    vbox = function(p, k) return containers.Stack(core.merge(p, { dir = "col" }), unpack_(k)) end,
    hbox = function(p, k) return containers.Stack(core.merge(p, { dir = "row" }), unpack_(k)) end,
    stack = function(p, k) return containers.Stack(p, unpack_(k)) end,
    grid = function(p, k) return containers.Grid(p, unpack_(k)) end,
    tabs = function(p, k) return containers.Tabs(p, unpack_(k)) end,
    frame = function(p, k) return containers.Frame(p, unpack_(k)) end,
    slot = function(p) return M.slot(p) end,
    label = function(p) return widgets.Label(p) end,
    button = function(p) return widgets.Button(p) end,
    bar = function(p) return widgets.Bar(p) end,
    gauge = function(p) return widgets.Gauge(p) end,
    graph = function(p) return widgets.Graph(p) end,
    table = function(p) return widgets.Table(p) end,
    list = function(p) return widgets.List(p) end,
    log = function(p) return widgets.Log(p) end,
    slider = function(p) return widgets.Slider(p) end,
    toggle = function(p) return widgets.Toggle(p) end,
    joystick = function(p) return widgets.Joystick(p) end,
    lights = function(p) return widgets.Lights(p) end,
    radar = function(p) return widgets.Radar(p) end,
    viewscreen = function(p) return widgets.Viewscreen(p) end,
    textport = function(p) return widgets.Textport(p) end,
    console = function(p) return widgets.Console(p) end,
    input = function(p) return widgets.Input(p) end,
    select = function(p) return widgets.Select(p) end,
    checkbox = function(p) return widgets.Checkbox(p) end,
    tree = function(p) return widgets.Tree(p) end,
    editor = function(p) return widgets.Editor(p) end,
    elbow = function(p) return widgets.Elbow(p) end,
    band = function(p) return widgets.Band(p) end,
    image = function(p) return widgets.Image(core.merge({ alt = p.id or "image" }, p)) end,
    scene = function(p) return widgets.Scene(p) end,
  }
  return MAKERS
end

local NUMBER_PROPS = { gap = true, pad = true, size = true, weight = true, min = true, max = true, step = true, samples = true, value = true, cols = true, range = true, scale = true, period = true }
local BOOL_PROPS = { selectable = true, enabled = true, readonly = true, vertical = true, follow = true, wrap = true, visible = true }

local function coerce(prop, v)
  if NUMBER_PROPS[prop] and numeric(v) then return tonumber(v) end
  if BOOL_PROPS[prop] and (v == "true" or v == "false") then return v == "true" end
  return v
end

local function unit(n)
  if type(n) == "number" then return core.numstr(n) .. "u" end
  return tostring(n)
end

local function fnPath(layoutId, name)
  return "_fn." .. layoutId .. "." .. name
end

local function fallbackNames(f)
  if not f or f == "" then return { "label" } end
  if type(f) == "table" then return f end
  return split(tostring(f))
end

-- A widget standing in for another is given what it can use. These are the props each maker takes and,
-- where that differs, those that can be bound on what it makes. A host with `abi.strictProps` refuses a whole
-- window for one prop a widget lacks, so there nothing else is passed on. A widget not listed gets everything.
local function set(names)
  local t = {}
  for _, n in ipairs(split(names)) do t[n] = true end
  return t
end
local LABEL, GAUGE, ROWS = "text runs image align hover click", "value max text orientation vertical gradient fill", "rows items columns selectable sort"
local CONSOLE = "lines wrap max font follow scrollback rows kinds"
local TAKES = {
  label = set(LABEL), button = set("text enabled hold_ms key state"), gauge = set(GAUGE), bar = set(GAUGE .. " min"),
  list = set(ROWS), table = set(ROWS), tree = set("nodes items expanded"), input = set("value placeholder secret"),
  select = set("options value"), checkbox = set("text value enabled look"),
  console = set(CONSOLE), log = set(CONSOLE), textport = set(CONSOLE), editor = set("value lang language readonly wrap tabsize"),
  image = set("src alt fit animate"), vbox = set(""), hbox = set(""), stack = set(""), grid = set(""), tabs = set("selected"),
  graph = set("samples min max"), slider = set("value min max step"), toggle = set("text value enabled"),
  joystick = set(""), lights = set("names"),
}
local BINDABLE = {
  graph = set("value"), joystick = set(LABEL), lights = set(LABEL), slider = set("value"), toggle = set("text value enabled"),
}
local ANY = set("label tone tip live a11y visible")
local KEPT = set("id layout role")

-- Widgets cairn makes of other widgets: what they cannot take is reported here, since it never reaches the host.
local COMPOSITE = set("graph slider joystick lights toggle")
local CONTAINERS = set("vbox hbox stack grid tabs frame")

-- Fits the props, bindings and followed tokens of node `n` to the widget `w` that stands in for it. `def`
-- gives the defaults of a package-drawn widget's props. Returns the bindings and tokens to wire.
local function standIn(n, def, w, props, binds, follows)
  local raw = n.props or {}
  local defaults = {}
  for _, p in ipairs(def and def.props or {}) do
    if p.default ~= nil and raw[p.name] == nil then
      defaults[p.name] = true
      props[p.name] = coerce(p.name, tostring(p.default))
    end
  end
  -- A label or a button shows text: without one of its own it shows the value, else the label.
  local shows = w == "label" or w == "button"
  if shows and raw.text == nil then
    local from
    if raw.value ~= nil then from = "value"
    elseif raw.label ~= nil then from = "label"
    elseif not defaults.text then from = (defaults.value and "value") or (defaults.label and "label") or nil end
    if from then
      if props[from] ~= nil then props.text = props[from] end
      if from == "value" then props.value = nil end
      for _, list in ipairs({ binds, follows }) do
        for i = #list, 1, -1 do
          if list[i][1] == from then
            if from == "value" then list[i][1] = "text" else table.insert(list, { "text", list[i][2] }) end
          end
        end
      end
    end
  end
  local takes = TAKES[w]
  if not takes or not abi.strictProps then return binds, follows end
  local gone = {}
  for _, k in ipairs(sortedKeys(props)) do
    if not (KEPT[k] or ANY[k] or takes[k]) then
      props[k] = nil
      if not defaults[k] then gone[k] = true end
    end
  end
  local bindable = BINDABLE[w] or takes
  local function fit(list)
    local out = {}
    for _, b in ipairs(list) do
      if ANY[b[1]] or bindable[b[1]] then out[#out + 1] = b else gone[b[1]] = true end
    end
    return out
  end
  binds, follows = fit(binds), fit(follows)
  for _, k in ipairs(sortedKeys(gone)) do report.note("PROP_DROPPED", n.w .. "." .. k) end
  return binds, follows
end

local function defaultSend(verb, args)
  local g = rawget(_G, "gnext")
  if type(g) == "table" and type(g.send) == "function" then
    g:send(verb, args)
  else
    abi.log("warn", "cairn.layout: no sender for command " .. tostring(verb))
  end
end

-- Raises an event on an element, as the host would; its actions and listeners run.
local function dispatchEvent(start, evt)
  local stopped = false
  evt.stopPropagation = function() stopped = true end
  local cur = start
  while cur and not stopped do
    cur:_emit(evt)
    cur = cur.parent
  end
  if not stopped and core.hooks.wm then core.hooks.wm:_emit(evt) end
end

-- The event an action sees: { key, value, id, x, y }, from a cairn event.
local function eventOf(e, el)
  local item = e.item
  local key = e.key
  if key == nil then
    if isObj(item) then
      key = core.nullish(item.key, core.nullish(item.id, item.name))
    elseif item ~= nil then
      key = item
    elseif type(e.value) == "string" or type(e.value) == "number" then
      key = e.value
    end
  end
  local value = e.value
  if value == nil then value = item end
  return { key = key, value = value, id = el and el.id or nil, x = e.x, y = e.y }
end

-- Collects the packages a compiled layout reads, in a stable order.
local function scan(v, out, seen)
  if type(v) ~= "table" or v == json.null then return end
  if isArray(v) then
    for _, x in ipairs(v) do scan(x, out, seen) end
    return
  end
  if isObj(v.bind) and type(v.bind.pkg) == "string" and not seen[v.bind.pkg] then
    seen[v.bind.pkg] = true
    out[#out + 1] = v.bind.pkg
  end
  if isObj(v.by) and type(v.by.pkg) == "string" and not seen[v.by.pkg] then
    seen[v.by.pkg] = true
    out[#out + 1] = v.by.pkg
  end
  for _, k in ipairs(sortedKeys(v)) do scan(v[k], out, seen) end
end

-- ---------------------------------------------------------------------------------------------
-- The loaded layout.

--- A loaded layout: the element tree built from a compiled layout, with its bindings, actions, palette, art
--- and widgets live. Call `refresh` after data changes (or let `watch` do it). Fields: `id`, `root` (the root
--- element; add it to a window or a slot with `mount`), `reads` (the packages the layout reads), `source` (where
--- the compiled layout came from: `"native"`, `"compiled"` or `"parsed"`) and `shown` (the view in the slot).
local Layout = core.class(nil)
M.Layout = Layout

local DefInstance = core.class(nil)

function Layout:_init(spec, opts)
  if type(spec) ~= "table" or spec.kind ~= "layout" or type(spec.screens) ~= "table" then
    error(errors.CairnError("BAD_LAYOUT", "cairn.layout.load needs a compiled layout"), 0)
  end
  self._spec = spec
  self._opts = opts or {}
  self.id = spec.id
  if type(self.id) ~= "string" or self.id == "" then
    self.id = "layout" .. element.nextSeq()
    report.note("LAYOUT_NO_ID", "layout")
  end
  self._ids = {}
  self.source = "compiled"
  self._local = {}
  self._byId = {}
  self._fnList = {}
  self._fnSet = {}
  self._fnLast = {}
  self._tplList = {}
  self._shows = {}
  self._palette = nil
  self._artEl = nil
  self._instances = {}
  self._animList = {}
  self._animByKey = {}
  self._art = {}
  self._slots = {}
  self._children = {}
  self._childOrder = {}
  self._shown = nil
  self._hitTokens = {}
  self._partTokens = {}
  self._partsLast = {}
  self._mounted = false
  self._dead = false
  self._paletteApplied = false
  self._refreshing = false
  for _, p in ipairs(spec["local"] or {}) do self._local[p] = true end
  self._local.UI = true
  self._local.Nav = true
  for p in pairs(localDocs) do self._local[p] = true end
  local reads = {}
  scan(spec, reads, {})
  self.reads = reads
  if spec.palettes then
    self._palette = Palette.new(spec.palettes, spec.tokens or {})
    if self._opts.recolour then self._palette.recolour = self._opts.recolour end
  end
  local screen = spec.screens[1]
  if not screen then
    screen = { root = {} }
    report.note("LAYOUT_NO_SCREEN", self.id)
  end
  screen.root = screen.root or {} -- older compiled forms wrote an empty root as null
  local rootId = self.id
  self._ids[rootId] = true
  if spec.art then
    local a = ArtElement.new({ id = rootId, src = spec.art, alt = self.id, read = self._opts.read })
    self._artEl = a
    self.root = a
    for i, n in ipairs(screen.root) do
      local el = self:_build(n, tostring(i - 1), "col", true)
      if el then a:add(el) end
    end
  else
    local root = containers.Stack({ id = rootId, dir = "col" })
    self.root = root
    for i, n in ipairs(screen.root) do
      local el = self:_build(n, tostring(i - 1), "col", false)
      if el then root:add(el) end
    end
  end
  self._byId[rootId] = self.root
  -- WaypointMU draws a tone in the colour of its theme: the layout's own colours for the tones are given to
  -- its subtree, so that a toned button is the colour the design names.
  if abi.strictProps then
    local tones = {}
    for _, name in ipairs({ "color.accent", "color.ok", "color.warn", "color.alert" }) do
      local v = spec.tokens and spec.tokens[name]
      if type(v) == "string" then tones[name] = v end
    end
    if next(tones) ~= nil then self.root:set({ style = tones }) end
  end
  self:_wireArt()
  liveList[#liveList + 1] = self
  liveSet[self] = true
  self:refresh()
end

-- --- reading values ---

-- The document of a package: local ones from this module, the rest from the host.
function Layout:_doc(pkg)
  if self._local[pkg] or localDocs[pkg] ~= nil then return localDocs[pkg] end
  if self._opts.data then return self._opts.data(pkg) end
  local g = rawget(_G, "gnext")
  -- The engine raises here when the world has no GNext: there is then no data, and the layout still loads.
  if type(g) == "table" and type(g.data) == "function" then
    local ok, doc = pcall(g.data, g, pkg)
    if ok then return doc end
  end
  return nil
end

--- The snapshot a function receives: `data[pkg]` is the current document of any package, local or wire. The
--- packages the layout names are listed up front; any other package is read when the function asks for it.
--- @return table The snapshot.
function Layout:snapshot()
  local known = {}
  for _, p in ipairs(self.reads) do known[p] = self:_doc(p) end
  for p, d in pairs(localDocs) do known[p] = d end
  for _, p in ipairs(self._opts.reads or {}) do known[p] = self:_doc(p) end
  return setmetatable(known, {
    __index = function(_, k)
      if type(k) == "string" then return self:_doc(k) end
      return nil
    end,
  })
end

--- Resolves a compiled value now.
--- @param v any The value: a fixed value or a value table.
--- @param ctx table|nil `{ event, prop, row, key, index, ref }`; the event of an action, or a widget part's context.
--- @return any The value.
function Layout:resolve(v, ctx)
  ctx = ctx or {}
  if not isBound(v) then return v end
  if tpl.isTemplate(v) then
    return tpl.render(v, function(pkg, path) return lookup(self:_doc(pkg), path) end)
  end
  if v.bind then return lookup(self:_doc(v.bind.pkg), v.bind.path) end
  if v.fn ~= nil then
    local fns = self._opts.fns
    local fn = fns and fns[v.fn]
    if not fn then return nil end
    local arg = ctx
    if ctx.event ~= nil then arg = ctx.event end
    return fn(self:snapshot(), arg)
  end
  if v.token ~= nil then return self._palette and self._palette:token(v.token) or nil end
  if v.event ~= nil then return lookup(ctx.event, v.event) end
  local raw = nil
  if v.prop ~= nil then
    raw = lookup(ctx.prop, v.prop)
  elseif v.row ~= nil then
    if v.row == "$key" then raw = ctx.key else raw = lookup(ctx.row, v.row) end
  end
  if v.filters and (v.prop ~= nil or v.row ~= nil) then return tpl.filtered(raw, v.filters) end
  return raw
end

function Layout:_resolveArgs(args, event)
  if isBound(args) and (args.fn ~= nil or args.bind or args.tpl or args.event ~= nil or args.token ~= nil) then
    return self:resolve(args, { event = event })
  end
  if type(args) == "table" and args ~= json.null then
    local out = {}
    if isArray(args) then
      for i, a in ipairs(args) do out[i] = self:_resolveArgs(a, event) end
    else
      for k, a in pairs(args) do out[k] = self:_resolveArgs(a, event) end
    end
    return out
  end
  return args
end

-- --- building ---

-- The id of a node: its own id inside this layout, or its path.
function Layout:_nid(n, path)
  local own = n.id
  if own == nil or own == "" then own = path end
  return self.id .. ":" .. own
end

function Layout:_build(n, path, parentDir, onArt)
  local id = self:_nid(n, path)
  if self._ids[id] then
    report.note("DUPLICATE_ID", id)
    id = id .. "~" .. path
  end
  self._ids[id] = true
  local props = { id = id }
  local layout = {}
  local binds = {}
  local follows = {}
  local raw = n.props or {}
  local fallback = {}
  for _, k in ipairs(sortedKeys(raw)) do
    local v = raw[k]
    if k == "fallback" then
      if type(v) == "string" then fallback = split(v) end
    elseif k == "options" and type(v) == "table" and not isBound(v) then
      -- a drop-down's options are a list, not a word
      props.options = v
    elseif isBound(v) then
      if v.bind or v.tpl or v.fn ~= nil then
        binds[#binds + 1] = { k, v }
      elseif v.token ~= nil then
        follows[#follows + 1] = { k, v.token }
      end
    else
      local val = coerce(k, tostring(v))
      if k == "weight" then
        layout.grow = val
      elseif k == "size" then
        if parentDir == "row" then layout.size = { w = unit(val) } else layout.size = { h = unit(val) } end
      elseif k == "gap" or k == "pad" then
        layout[k] = unit(val)
      elseif k == "style" then
        props.role = val
      elseif k == "show-if" then
        binds[#binds + 1] = { "visible", val }
      else
        props[k] = val
      end
    end
  end
  -- `show-if` with a fixed value hides or shows the node outright.
  if type(raw["show-if"]) == "string" then
    for i = 1, #binds do
      if binds[i][1] == "visible" then
        table.remove(binds, i)
        break
      end
    end
    if not truthy(raw["show-if"]) then props.visible = false end
  end
  if isBound(raw["show-if"]) then
    local v = raw["show-if"]
    if v.bind or v.tpl or v.fn ~= nil then binds[#binds + 1] = { "visible", v } end
  end
  -- WaypointMU has no property a bound `show-if` could bind: there `refresh` shows and hides the node.
  local shows = nil
  if abi.strictProps then
    if isBound(raw["show-if"]) then
      shows = raw["show-if"]
      for i = #binds, 1, -1 do
        if binds[i][1] == "show-if" or binds[i][1] == "visible" then table.remove(binds, i) end
      end
    end
    for _, b in ipairs(binds) do
      if b[1] == "style" then b[1] = "role" end
    end
    for _, f in ipairs(follows) do
      if f[1] == "style" then f[1] = "role" end
    end
  end
  if n.anchor and n.anchor ~= "" then layout.anchor = n.anchor end
  if next(layout) ~= nil then props.layout = layout end
  if n.columns then
    local cols = {}
    for i, c in ipairs(n.columns) do cols[i] = core.copy(c) end
    props.columns = cols
  end

  local def = defs[n.w]
  local el = nil
  local kids = {}
  local doc = nil
  if def and not nativeArt() and (abi.canvas or abi.cells) then
    if self._art[def.art] == nil then self._art[def.art] = compiledArt(def.art, self._opts.read) or false end
    doc = self._art[def.art] or nil
  end
  local art, own = nil, id
  if def and (nativeArt() or doc) then
    -- A package-drawn widget is an art element; its props are read by the layout (DefInstance), not sent to the host.
    local dp = { id = id }
    if props.layout then dp.layout = props.layout end
    if props.visible == false then dp.visible = false end
    art = self:_buildDefInstance(def, n, dp, doc)
  end
  -- In a terminal the fallback widget is made too, inside the drawing: the host draws it when no grid fits.
  local both = art ~= nil and doc ~= nil and not abi.canvas
  if art and not both then
    el = art
    for i = #binds, 1, -1 do
      if binds[i][1] ~= "visible" then table.remove(binds, i) end
    end
    follows = {}
  else
    if both then
      own = id .. ":fallback"
      props.id, props.layout = own, nil
    end
    local names
    if def then
      names = fallbackNames(def.fallback)
    else
      names = { n.w }
      for _, f in ipairs(fallback) do names[#names + 1] = f end
    end
    if def and not both then report.reportDegraded("widget", def.id, "unsupported_widget") end
    local mk = makers()
    local w = nil
    for _, x in ipairs(names) do
      if mk[x] then
        w = x
        break
      end
    end
    local children = n.children or {}
    -- An unknown widget that holds others is a column of them, where the host would refuse them in a label.
    local box = not w and abi.strictProps and #children > 0
    if box then
      report.reportDegraded("widget", n.w, "unsupported_widget")
      w = "vbox"
      props = { id = id, layout = props.layout, visible = props.visible }
      binds, follows = {}, {}
    end
    if abi.strictProps and #children > 0 and not (w and CONTAINERS[w]) then
      report.note("CHILDREN_DROPPED", tostring(n.w))
    end
    if not w then
      report.reportDegraded("widget", n.w, "unsupported_widget")
      local lp = { id = own, layout = props.layout }
      for _, p in ipairs(def and def.props or {}) do
        if p.name == "text" or p.name == "label" then lp.text = lp.text or p.default end
      end
      if type(raw.label) == "string" then lp.text = raw.label elseif type(raw.text) == "string" then lp.text = raw.text end
      binds, follows = standIn(n, nil, "label", lp, binds, follows)
      if lp.text == nil then lp.text = n.w end
      lp.layout = nil
      el = mk.label(lp, {})
    else
      if w ~= n.w and not def and not box then report.reportDegraded("widget", n.w, "unsupported_widget") end
      if CONTAINERS[w] then
        local d = w == "hbox" and "row" or "col"
        for i, c in ipairs(n.children or {}) do
          local k = self:_build(c, path .. "." .. (i - 1), d, onArt)
          if k then kids[#kids + 1] = k end
        end
      end
      if not box and (def or w ~= n.w or (abi.strictProps and COMPOSITE[w])) then
        binds, follows = standIn(n, def, w, props, binds, follows)
      end
      el = self:_make(n, w, props, kids, binds)
      if w == "slot" then self._slots[#self._slots + 1] = el end
    end
  end
  if both then
    if el then
      if abi.strictProps then el._as = n.w end
      -- what is bound feeds the fallback; only whether it shows is the drawing's. Its events reach the drawing.
      local mine = {}
      for _, b in ipairs(binds) do
        if b[1] == "visible" then mine[#mine + 1] = b else self:_bindProp(el, own, b[1], b[2]) end
      end
      for _, f in ipairs(follows) do self:_followToken(el, f[1], f[2]) end
      art:add(el)
      binds, follows = mine, {}
    end
    el = art
  end
  if not el then return nil end
  if abi.strictProps then el._as = n.w end
  if shows then self._shows[#self._shows + 1] = { el = el, when = shows } end
  self._byId[id] = el
  for _, b in ipairs(binds) do self:_bindProp(el, id, b[1], b[2]) end
  for _, f in ipairs(follows) do self:_followToken(el, f[1], f[2]) end
  if n.on and #n.on > 0 then self:_wireActions(el, n.on) end
  return el
end

-- Makes the widget `w` for node `n`. On a strict host what cairn itself would refuse is left out, and a widget
-- that still cannot be made is a label.
function Layout:_make(n, w, props, kids, binds)
  local mk = makers()
  if not abi.strictProps then
    local ok, el = pcall(mk[w], props, kids)
    if ok then return el end
    report.note("NODE_FAILED", tostring(n.w))
    abi.log("error", "cairn.layout: " .. tostring(n.w) .. ": " .. tostring(type(el) == "table" and el.message or el))
    return widgets.Label({ id = props.id, layout = props.layout, text = tostring(n.w) })
  end
  if (w == "gauge" or w == "bar") and props.orientation ~= nil and props.orientation ~= "horizontal" and props.orientation ~= "vertical" then
    report.note("VALUE_DROPPED", n.w .. ".orientation")
    props.orientation = nil
  end
  -- GMCP+ 3.2.4 gives a log its rows; the host has a widget for that, and its console has none.
  if w == "log" or w == "console" then
    local rows = props.rows ~= nil
    for _, b in ipairs(binds) do rows = rows or b[1] == "rows" end
    if rows then
      local el = element.Element.new("log", "log", { id = props.id })
      el._as = n.w
      el:set(core.omit(props, "id"))
      return el
    end
  end
  local ok, el = pcall(mk[w], props, kids)
  if ok then return el end
  report.note("NODE_FAILED", tostring(n.w))
  abi.log("error", "cairn.layout: " .. tostring(n.w) .. ": " .. tostring(type(el) == "table" and el.message or el))
  return widgets.Label({ id = props.id, layout = props.layout, text = tostring(n.w) })
end

function Layout:_bindProp(el, _, prop, v)
  if not isBound(v) then return end
  if tpl.isTemplate(v) then
    self:_bindTemplate(el, prop, v)
  elseif v.bind then
    el:bind(prop, self:_source(v.bind.pkg, v.bind.path))
  elseif v.fn ~= nil then
    if not self._fnSet[v.fn] then
      self._fnSet[v.fn] = true
      self._fnList[#self._fnList + 1] = v.fn
    end
    el:bind(prop, "data:" .. fnPath(self.id, v.fn))
  end
end

-- A filtered binding or a template (amendment A11). Native when the host's expression language has what it needs:
-- one `computed` expression over the bound sources, evaluated by the host with no script. Otherwise it degrades:
-- the value is computed in Lua on every refresh, like a `{ fn }`, and reported once.
function Layout:_bindTemplate(el, prop, v)
  local funcs = abi.expr and abi.expr.functions or tpl.BASE_FUNCTIONS
  local native = tpl.nativeExpr(v, funcs, function(pkg, path) return self:_source(pkg, path) end)
  if native then
    el:bind(prop, data.computed(native.expr, native.vars))
    return
  end
  -- `map` is not part of any host's expression language: computing it here is not a degradation.
  local mapped = false
  for _, p in ipairs(v.tpl or { v }) do
    for _, f in ipairs(type(p) == "table" and p.filters or {}) do
      if sub(f, 1, 4) == "map:" then mapped = true end
    end
  end
  if not mapped then report.reportDegraded("feature", "template", "not_implemented") end
  local name = "_t" .. #self._tplList
  self._tplList[#self._tplList + 1] = { name = name, value = v }
  el:bind(prop, "data:" .. fnPath(self.id, name))
end

function Layout:_source(pkg, path)
  local loc = self._local[pkg] or localDocs[pkg] ~= nil
  local tail = ""
  if path ~= nil and path ~= "" then tail = "." .. path end
  return (loc and "data" or "gmcp") .. ":" .. pkg .. tail
end

function Layout:_followToken(el, prop, token)
  if not self._palette then return end
  self._palette:follow(token, function(value) el:set({ [prop] = value }) end)
end

-- --- art: parts, hits and animations ---

function Layout:_wireArt()
  local a = self._artEl
  local spec = self._spec
  if not a then
    if (spec.parts and #spec.parts > 0) or (spec.hits and #spec.hits > 0) or (spec.animate and #spec.animate > 0) then
      report.reportDegraded("feature", "art", "not_implemented")
    end
    self:_wireAnimations(nil)
    return
  end
  for _, p in ipairs(spec.parts or {}) do
    for _, at in ipairs({ "fill", "stroke" }) do
      local v = p[at]
      if v ~= nil then
        if isBound(v) and v.token ~= nil then
          self._partTokens[#self._partTokens + 1] = { ref = p.ref, attr = at, token = v.token }
        elseif isBound(v) then
          self._partTokens[#self._partTokens + 1] = { ref = p.ref, attr = at, token = "" }
          self._partsLast[p.ref] = nil
        else
          a:part(p.ref, { [at] = v })
        end
      end
    end
  end
  for _, h in ipairs(spec.hits or {}) do
    self._hitTokens[#self._hitTokens + 1] = { ref = h.ref, hit = h }
    self:_registerHit(a, h)
  end
  self:_wireAnimations(a)
end

function Layout:_registerHit(a, h)
  local opts = {}
  local hover = h.hoverFill
  if isBound(hover) then hover = self:resolve(hover) end
  if hover ~= nil then opts.hoverFill = hover end
  if h.downScale ~= nil then opts.downScale = h.downScale end
  if h.name ~= nil then opts.name = h.name end
  if h.key ~= nil then opts.key = h.key end
  if h.value ~= nil then opts.value = h.value end
  a:hit(h.ref, opts, function(e)
    local v = e.value or {}
    local ev = { key = core.nullish(v.key, core.nullish(h.value, h.ref)), id = h.ref, value = v.value, x = v.x, y = v.y }
    self:_runActions(h.on or {}, ev, nil)
  end)
end

function Layout:_wireAnimations(_)
  for _, an in ipairs(self._spec.animate or {}) do
    local key = an.ref .. "|" .. an.effect
    local nodeId = self.id .. ":" .. an.ref
    local rec = { when = an.when, whenIn = an.whenIn, effect = an.effect, period = an.period, target = self._byId[nodeId] and nodeId or "", stop = nil, ref = an.ref }
    if self._animByKey[key] then
      for i, r in ipairs(self._animList) do
        if r == self._animByKey[key] then self._animList[i] = rec end
      end
    else
      self._animList[#self._animList + 1] = rec
    end
    self._animByKey[key] = rec
  end
end

-- --- widget definitions ---

function Layout:_buildDefInstance(def, n, props, doc)
  local rest = core.omit(props, "src")
  local el = ArtElement.new(core.merge(rest, { src = def.art, alt = def.id, doc = doc }))
  local inst = DefInstance.new(self, def, n, el)
  self._instances[#self._instances + 1] = inst
  for _, h in ipairs(def.hits or {}) do
    local hv = h.hoverFill
    if isBound(hv) then hv = self:resolve(hv) end
    el:hit(h.ref, { hoverFill = hv, downScale = h.downScale, key = h.key, name = h.name, value = h.value }, function(e)
      local v = e.value or {}
      local ev = { key = core.nullish(v.key, core.nullish(h.value, h.ref)), id = h.ref, value = v.value, x = v.x, y = v.y }
      for _, a in ipairs(h.on or {}) do
        if a.emit then self:_emitOn(el, a.emit, ev) else self:_runActions({ a }, ev, el) end
      end
    end)
  end
  return el
end

--- @internal Raises an event on an element, as the host would; its actions and listeners run.
function Layout:_emitOn(el, name, ev)
  local evt = { type = name, target = el, value = ev.value, key = ev.key, item = ev.value, x = ev.x, y = ev.y }
  dispatchEvent(el, evt)
end

-- --- actions (3.2.6, amendments A2 and A3) ---

function Layout:_wireActions(el, actions)
  local byEvent = {}
  local order = {}
  for _, a in ipairs(actions) do
    local l = byEvent[a.event]
    if not l then
      l = {}
      byEvent[a.event] = l
      order[#order + 1] = a.event
    end
    l[#l + 1] = a
  end
  for _, event in ipairs(order) do
    local list = byEvent[event]
    el:on(event, function(e)
      if e.target ~= el and e.key == nil and event ~= "click" then return end
      self:_runActions(list, eventOf(e, el), el)
    end)
  end
end

function Layout:_runActions(list, ev, use)
  for _, a in ipairs(list) do
    if a.emit ~= nil then
      if use then self:_emitOn(use, a.emit, ev) end
    elseif a.sound ~= nil then
      if self._opts.sound then
        self._opts.sound(a.sound)
      else
        report.reportDegraded("feature", "sound", "not_implemented")
      end
    elseif a.show ~= nil then
      self:show(tostring(self:resolve(a.show, { event = ev })))
    elseif a.set ~= nil then
      local c = find(a.set, ":", 1, true)
      local path
      if c then path = sub(a.set, c + 1) else path = (string.gsub(a.set, "^ui%.", "")) end
      M.ui.set(path, self:resolve(a.to, { event = ev }))
    elseif a.cmd ~= nil then
      local args = {}
      if a.args ~= nil then args = self:_resolveArgs(a.args, ev) end
      (self._opts.send or defaultSend)(a.cmd, args)
    end
  end
end

--- Runs an element's event programmatically: the same path a host event takes. For scripts, tests, and a
--- keyboard fallback on a host without hit regions.
--- @param node string The node's id as written in the layout (`hull`), or its path (`0.1`).
--- @param name string The event name.
--- @param payload table|nil `{ key, value, x, y }`.
function Layout:event(node, name, payload)
  local el = self._byId[self.id .. ":" .. node] or self._byId[node]
  if not el then return end
  local ev = core.copy(payload or {})
  ev.id = el.id
  self:_emitOn(el, name, ev)
end

--- Finds an element of the layout by the id written in the layout.
--- @param id string The node id.
--- @return Element|nil The element.
function Layout:element(id)
  return self._byId[self.id .. ":" .. id] or self._byId[id]
end

-- --- the recompute ---

--- Recomputes everything that depends on data: the palette, colours that follow tokens, the values of
--- `{ fn }` bindings, package-drawn widgets and effects. It runs once per call; script data changes should call it
--- once per turn (`watch` does). Values are written only when they changed.
--- @return Layout This layout.
function Layout:refresh()
  if self._dead or self._refreshing then return self end
  self._refreshing = true
  local ok, err = pcall(function() self:_refresh() end)
  self._refreshing = false
  if not ok then error(err, 0) end
  return self
end

function Layout:_refresh()
  local snap = self:snapshot()
  -- 1. the palette
  local pal = self._palette
  if pal then
    local by = self._spec.palettes.by
    local key = nil
    if by then key = lookup(self:_doc(by.pkg), by.path) end
    local changed = pal:use(key == nil and pal.spec.default or tostring(key))
    if changed or not self._paletteApplied then
      self._paletteApplied = true
      pal:_apply()
      self:_applyPartTokens()
      if self._opts.themeState and abi.wm.theme.state and not pcall(abi.wm.theme.state, pal.key) then
        report.note("THEME_STATE_DROPPED", tostring(pal.key))
      end
      local a = self._artEl
      if a then
        for _, h in ipairs(self._hitTokens) do
          if isBound(h.hit.hoverFill) then self:_registerHit(a, h.hit) end
        end
      end
    end
  end
  -- 2. derived values of { fn } bindings
  for _, name in ipairs(self._fnList) do
    local fn = self._opts.fns and self._opts.fns[name]
    if fn then
      local okf, v = pcall(fn, snap)
      if not okf then
        abi.log("error", "cairn.layout: " .. name .. ": " .. tostring(v))
      else
        local j = ser(v)
        if self._fnLast[name] ~= j then
          self._fnLast[name] = j
          data.data.set(fnPath(self.id, name), v)
        end
      end
    end
  end
  -- 2b. templates the host cannot evaluate natively (A11 degrade path)
  for _, t in ipairs(self._tplList) do
    local text = tpl.render(t.value, function(pkg, path) return lookup(self:_doc(pkg), path) end)
    if sub(text, 1, 7) == "@color." and self._palette then text = self._palette:token(sub(text, 2)) or text end
    if self._fnLast[t.name] ~= text then
      self._fnLast[t.name] = text
      data.data.set(fnPath(self.id, t.name), text)
    end
  end
  -- 2c. bound show-if on a host that cannot bind visibility
  for _, sh in ipairs(self._shows) do
    local on = truthy(self:resolve(sh.when))
    if sh.last ~= on then
      sh.last = on
      sh.el:set({ visible = on })
    end
  end
  -- 3. package-drawn widgets
  for _, inst in ipairs(self._instances) do inst:update() end
  -- 4. effects, and the drawing's states and animations
  self:_runAnimations()
  self:_runArt()
  -- 5. slots keep their content current
  for _, view in ipairs(self._childOrder) do self._children[view]:refresh() end
end

function Layout:_applyPartTokens()
  local a = self._artEl
  if not a or not self._palette then return end
  for _, pt in ipairs(self._partTokens) do
    if pt.token ~= "" then
      local value = self._palette:token(pt.token)
      if value ~= nil then
        local k = pt.ref .. "|" .. pt.attr
        if self._partsLast[k] ~= value then
          self._partsLast[k] = value
          a:part(pt.ref, { [pt.attr] = value })
        end
      end
    end
  end
end

local KNOWN_EFFECTS = {}
for _, name in ipairs(anim.EFFECTS) do KNOWN_EFFECTS[name] = true end

function Layout:_runAnimations()
  local a = self._artEl
  for _, an in ipairs(self._animList) do
    local on = holds(self:resolve(an.when), an.whenIn)
    if an.when == nil then on = an.on == nil end -- one with a trigger and no condition is a one-shot
    -- An element not yet on screen is not there for the host to animate: `mount` runs this again.
    local waits = an.target ~= "" and abi.anim.available and not self._byId[an.target]._tree
    if on and an.stop == nil and not waits then
      if not KNOWN_EFFECTS[an.effect] then
        report.note("EFFECT_UNKNOWN", tostring(an.effect))
        an.stop = function() end
      elseif an.target ~= "" then
        local el = self._byId[an.target]
        local h = el:effect(an.effect, { period = an.period })
        an.stop = function() h:stop() end
      elseif a then
        an.stop = a:groupEffect(an.ref, an.effect, { period = an.period })
      else
        report.note("EFFECT_NO_TARGET", tostring(an.ref))
        an.stop = function() end
      end
    elseif not on and an.stop ~= nil then
      an.stop()
      an.stop = nil
    end
  end
end

--- Subscribes the layout to a script's data events: every package the layout reads, and every local one,
--- refreshes it. Returns a function that removes the subscriptions.
--- @param g table|nil The script's `gnext` object (`gnext:on("data", pkg, fn)`, `gnext:off(handle)`); omitted,
--- the one the client provides, and nothing is watched where it provides none.
--- @return function Stops watching.
function Layout:watch(g)
  g = g or rawget(_G, "gnext")
  if not g then return function() end end
  local handles = {}
  local queued = false
  local function kick()
    if queued then return end
    queued = true
    core.defer(function()
      queued = false
      self:refresh()
    end)
  end
  local seen = {}
  local all = {}
  for _, p in ipairs(self.reads) do
    if not seen[p] then seen[p] = true all[#all + 1] = p end
  end
  for _, p in ipairs(self._opts.reads or {}) do
    if not seen[p] then seen[p] = true all[#all + 1] = p end
  end
  for _, p in ipairs(all) do
    if not self._local[p] then
      local ok, handle = pcall(g.on, g, "data", p, kick)
      if ok then handles[#handles + 1] = handle end
    end
  end
  return function()
    for _, h in ipairs(handles) do
      if g.off then g:off(h) end
    end
  end
end

-- <art-state> and <play> (A13): the drawing's own state is set, and its animation runs, while the condition holds.
function Layout:_runArt()
  local spec, a = self._spec, self._artEl
  if not (spec.artStates or spec.plays) then return end
  if not a or not a.compiled then
    report.reportDegraded("feature", "art states", "not_implemented")
    return
  end
  self._artOn = self._artOn or {}
  for _, st in ipairs(spec.artStates or {}) do
    local on = holds(self:resolve(st.when), st.whenIn)
    if on ~= (self._artOn["s" .. st.name] or false) then
      self._artOn["s" .. st.name] = on
      a:setState(st.name, on)
    end
  end
  for _, p in ipairs(spec.plays or {}) do
    local on = holds(self:resolve(p.when), p.whenIn)
    if on ~= (self._artOn["p" .. p.animation] or false) then
      self._artOn["p" .. p.animation] = on
      if on then a:play(p.animation) else a:stop(p.animation) end
    end
  end
end

-- Transitions on `show` run when the layout is mounted. Other triggers and <state> are not run: the node keeps
-- the look it has, and each is reported once (3.2.17, a client that does not claim `animation`).
local TWEEN_SLOT = { rotation = "rotate", w = "width", h = "height" }
function Layout:_runTransitions()
  local spec, a = self._spec, self._artEl
  if spec.states then report.reportDegraded("feature", "state", "not_implemented") end
  for _, t in ipairs(spec.transitions or {}) do
    local shows = false
    for trigger in string.gmatch(t.on or "show", "[^|]+") do shows = shows or trigger == "show" end
    local el = self._byId[self.id .. ":" .. t.ref]
    local ok = shows and (el or (a and a.compiled))
    if ok then
      local to, from = {}, {}
      for k, v in pairs(t.to or {}) do to[el and k or (TWEEN_SLOT[k] or k)] = v end
      for k, v in pairs(t.from or {}) do
        local slot = el and k or (TWEEN_SLOT[k] or k)
        from[slot] = v
        -- with no `to`, it ends where the drawing has it
        if to[slot] == nil and not el then to[slot] = a:_resting(t.ref, slot) end
      end
      local opts = { ms = t.ms or 200, ease = t.ease or "outCubic", delay = t.delay or 0, loop = t.loop or 0, yoyo = t.yoyo }
      ok = pcall(function()
        if next(from) ~= nil then
          if el then el:set(from) else a:part(t.ref, from) end
        end
        if next(to) == nil then return end
        if el then el:animate(to, opts) else a:target(t.ref):animate(to, opts) end
      end)
    end
    if not ok then report.reportDegraded("feature", "transition " .. tostring(t.on or "show"), "not_implemented") end
  end
end

-- --- views and slots (A6) ---

--- Shows another view (3.2.6): in the region of this layout's slot when it has one (`main` if one of its
--- slots is for `main`, else its first slot's region); else, for a layout drawn in a slot, in that slot's
--- region; else `onShow` alone is told, and the host of the layout replaces what it shows. The view is a layout
--- of `opts.views`; it is loaded once and kept. `Nav:views` is republished with the view marked active, in the
--- order of `opts.viewOrder` (a list of names; a Lua table has no order, so the default is alphabetical).
--- @param view string The view's name.
--- @return Layout This layout.
function Layout:show(view)
  if #self._slots == 0 and self._parent then
    self._parent:show(view)
    return self
  end
  local entry = self._opts.views and self._opts.views[view]
  self._shown = view
  if entry and #self._slots > 0 then
    local region = self._slots[1].region
    for _, s in ipairs(self._slots) do
      if s.region == "main" then region = "main" end
    end
    local child = self._children[view]
    if not child then
      local spec, fns = entry, nil
      if entry.layout then
        spec = entry.layout
        fns = entry.fns
      end
      local o = core.copy(self._opts)
      o.fns = fns or self._opts.fns
      o._inSlot = true
      child = Layout.new(spec, o)
      child._parent = self
      self._children[view] = child
      self._childOrder[#self._childOrder + 1] = view
    end
    for _, s in ipairs(self._slots) do
      if s.region == region then s:fill(child) end
    end
    child:refresh()
    child:_runTransitions()
  end
  if self._opts.views then
    -- A view's title is the title of its screen, or its name.
    local function title(name)
      local entry = self._opts.views[name]
      local spec = entry and (entry.layout or entry)
      local screen = spec and spec.screens and spec.screens[1]
      return screen and screen.title or (casing.upper(sub(name, 1, 1)) .. sub(name, 2))
    end
    local list = {}
    for _, name in ipairs(self._opts.viewOrder or sortedKeys(self._opts.views)) do
      list[#list + 1] = { name = name, title = title(name), active = name == view }
    end
    local nav = { views = list }
    if self._opts.views[view] ~= nil then
      nav.active = { name = view, title = title(view) }
    end
    publish("Nav", nav)
  end
  if self._opts.onShow then self._opts.onShow(view) end
  return self
end

--- The name of the view shown in the layout's slot, or nil.
Layout._getters.shown = function(self) return self._shown end

--- The name of the palette in force, or nil if the layout has none.
--- @return string|nil The palette's name.
function Layout:palette()
  if self._palette then return self._palette.key end
  return nil
end

--- The layout's palette object, or nil.
Layout._getters.palettes = function(self) return self._palette end

--- Adds the layout's root to a container (a window or a slot).
--- @param target Container The container.
--- @return Layout This layout.
--- A layout whose screen says `textport="none"` that is not in a slot is mounted all the same and
--- `TEXTPORT_NONE` is reported: a screen is never refused, and the client supplies the player's text pane.
function Layout:mount(target)
  local screen = self._spec.screens[1]
  if screen and screen.textport == "none" and not self._opts._inSlot and not core.isa(target, Slot) then
    report.note("TEXTPORT_NONE", self.id)
  end
  target:add(self.root)
  self._mounted = true
  core.flush()
  core.defer(function()
    if not self._dead then
      self:_runAnimations()
      self:_runTransitions()
    end
  end)
  return self
end

--- Removes the layout's root from its container.
--- @return Layout This layout.
function Layout:unmount()
  if self.root.parent then self.root.parent:remove(self.root) end
  self._mounted = false
  return self
end

--- Stops effects, removes the root and forgets the layout.
function Layout:destroy()
  self._dead = true
  for _, an in ipairs(self._animList) do
    if an.stop then an.stop() end
  end
  for _, view in ipairs(self._childOrder) do self._children[view]:destroy() end
  self.root:dispose()
  liveSet[self] = nil
  for i, l in ipairs(liveList) do
    if l == self then
      table.remove(liveList, i)
      break
    end
  end
end

-- --- a widget definition in use ---

function DefInstance:_init(layout, def, node, el)
  self.layout = layout
  self.def = def
  self.node = node
  self.el = el
  self._last = {}
  self._wired = {}
end

function DefInstance:_props()
  local out = {}
  for _, p in ipairs(self.def.props or {}) do out[p.name] = p.default end
  local raw = self.node.props or {}
  for _, k in ipairs(sortedKeys(raw)) do out[k] = self.layout:resolve(raw[k]) end
  return out
end

function DefInstance:_attrs(m, ctx)
  local out = {}
  for _, k in ipairs(sortedKeys(m)) do
    local v = self.layout:resolve(m[k], ctx)
    if type(v) == "string" and sub(v, 1, 1) == "@" then
      local t = self.layout:resolve({ token = sub(v, 2) })
      if t ~= nil then v = t end
    end
    if v ~= nil and v ~= json.null then out[k] = v end
  end
  return out
end

function DefInstance:update()
  local prop = self:_props()
  for _, p in ipairs(self.def.parts or {}) do
    local attrs = self:_attrs(p.attrs, { prop = prop, ref = p.ref })
    local k = "part|" .. tostring(p.ref)
    local j = ser(attrs)
    if self._last[k] ~= j then
      self._last[k] = j
      self.el:part(p.ref, attrs)
    end
  end
  for _, rep in ipairs(self.def.repeats or {}) do
    local rows = rowList(self.layout:resolve(rep.rows, { prop = prop }))
    local out = {}
    for i, r in ipairs(rows) do
      local ctx = { prop = prop, row = r.value, key = r.key, index = i - 1 }
      local row = { key = r.key, value = r.value, clickable = #(rep.on or {}) > 0 }
      local parts = {}
      for _, p in ipairs(rep.parts or {}) do
        local c2 = core.copy(ctx)
        c2.ref = p.ref or ""
        local attrs = self:_attrs(p.attrs, c2)
        if p.ref and p.ref ~= "" then
          parts[#parts + 1] = { ref = p.ref, attrs = attrs }
        else
          local selfAttrs = row.self or {}
          for k2, v2 in pairs(attrs) do selfAttrs[k2] = v2 end
          row.self = selfAttrs
        end
      end
      if #parts > 0 then row.parts = parts end
      -- step-x and step-y: the offset between copies, in art units (3.2.21).
      if rep.stepX or rep.stepY then
        local at = row.self or {}
        if rep.stepX then at.x = (tonumber(at.x) or 0) + (i - 1) * rep.stepX end
        if rep.stepY then at.y = (tonumber(at.y) or 0) + (i - 1) * rep.stepY end
        row.self = at
      end
      out[i] = row
    end
    local k = "rep|" .. rep.ref
    local j = ser(out)
    if self._last[k] ~= j then
      self._last[k] = j
      self.el:repeatGroup(rep.ref, out)
      self:_wireRowHits(rep)
    end
  end
end

function DefInstance:_wireRowHits(rep)
  if self._wired[rep.ref] or not (rep.on and #rep.on > 0) then return end
  self._wired[rep.ref] = true
  self.el:on("hit", function(e)
    local v = e.value or {}
    if v["repeat"] ~= rep.ref then return end
    local ev = { key = v.key, id = self.node.id, value = v.value, x = v.x, y = v.y }
    for _, a in ipairs(rep.on or {}) do
      if a.emit then self.layout:_emitOn(self.el, a.emit, ev) end
    end
  end)
end

-- ---------------------------------------------------------------------------------------------
-- Entry points.

--- Builds a layout from its compiled form.
---
--- The first screen becomes an element tree: containers (`vbox`, `hbox`, `grid`) become stacks and grids with
--- their weights, sizes, gaps and padding; widgets are made with cairn's own constructors; bound values are
--- bound natively (`gmcp:` for wire data, `data:` for local data) or, for `{ fn }`, recomputed by `refresh` and
--- written to a derived `data:` path; actions become element listeners; a palette, art with parts and hit
--- regions, package-drawn widgets and slots are wired as described in docs/layout.md.
--- @param compiled table The compiled layout.
--- @param opts table|nil What the layout needs from the script: `data`, `fns`, `send`, `views`, `viewOrder`, `onShow`, `reads`, `themeState`, `recolour`, and `read(path)`, which reads its art files (default `cairn.fs.read`).
--- @return Layout The loaded layout.
--- @raise `BAD_LAYOUT` for something that is not a compiled layout.
--- @usage
--- local l = cairn.layout.load(spec, { fns = { onAlert = onAlert }, views = views })
--- l:mount(win)
--- l:watch(gnext)
function M.load(compiled, opts)
  return Layout.new(compiled, opts or {})
end

--- Loads a layout from whichever form the package has:
---
--- 1. the compiled form, when there is one: the XML beside it is ignored (GMCP+ 3.3.3);
--- 2. else the XML, read by the host's own parser (`abi.layout.parse`) if it has one;
--- 3. else the XML parsed in script (`parseXML`).
---
--- `Layout.source` says which path was taken.
--- @param src table `{ xml, compiled }`; `compiled` may be the table or its JSON text.
--- @param opts table|nil As for `load`.
--- @return Layout The loaded layout.
--- @raise `BAD_LAYOUT` when neither form is given; `BAD_XML` for malformed XML.
function M.loadSource(src, opts)
  local compiled = src.compiled
  if type(compiled) == "string" then compiled = json.decode(compiled) end
  local xml = src.xml
  if xml == nil and compiled == nil then
    error(errors.CairnError("BAD_LAYOUT", "loadSource needs xml, compiled, or both"), 0)
  end
  local spec, how
  local native = abi.layout and abi.layout.parse
  if compiled ~= nil then
    spec, how = compiled, "compiled"
  elseif native then
    local r = native(xml)
    if type(r) == "string" then r = json.decode(r) end
    spec, how = r, "native"
  else
    spec, how = lx.parseXML(xml), "parsed"
  end
  local l = Layout.new(spec, opts or {})
  l.source = how
  return l
end

return M
