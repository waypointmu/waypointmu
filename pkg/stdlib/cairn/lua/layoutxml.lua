-- SPDX-License-Identifier: GPL-3.0-or-later
-- layoutxml: Layer 2 of the layout loader: converts the neutral XML DOM (xml.lua) to the compiled form, and
-- parses the binding syntax. The output equals the reference compiler's (waypointmu-studio
-- internal/preview/compile.go) and cairn-js's (src/layoutxml.ts); the shared vectors in tests/vectors/xml
-- check it. Written without regular expressions beyond Lua patterns, so it ports to any language.
--
-- Lua forms of the compiled data: JSON objects are tables with string keys, arrays are 1-based sequences,
-- and a JSON null (or a missing field) is nil.

local errors = require("cairn.errors")
local xml = require("cairn.xml")
local json = require("cairn.json")

local M = {}

local find, sub, byte = string.find, string.sub, string.byte

-- ---------------------------------------------------------------------------------------------
-- Elements as the conversion reads them.

-- The reference reader keeps only the local part of a prefixed name (`a:b` is `b`); a name with more than one
-- colon, or an empty side, is kept whole.
local function localName(name)
  local c = find(name, ":", 1, true)
  if not c or c == 1 or c == #name or find(name, ":", c + 1, true) then return name end
  return sub(name, c + 1)
end

-- An element as { name, attrs = { {k, v}, ... }, children = { element, ... } }: text nodes dropped, names local.
local function view(d)
  local el = { name = localName(d.name), attrs = {}, children = {} }
  for _, k in ipairs(d.attrOrder) do el.attrs[#el.attrs + 1] = { localName(k), d.attrs[k] } end
  for _, c in ipairs(d.children) do
    if c.name ~= nil then el.children[#el.children + 1] = view(c) end
  end
  return el
end

local function attr(e, name)
  for _, a in ipairs(e.attrs) do
    if a[1] == name then return a[2] end
  end
  return ""
end

-- ---------------------------------------------------------------------------------------------
-- FNV-1a over the UTF-8 bytes, 32 bits, 8 lower-case hex digits (the compiler's `sourceFnv`).

-- XOR of two bytes by nibbles: a 16 x 16 table built once (no bit operators, so it runs on 5.1 and 5.4).
local XF, HI, LO = {}, {}, {}
for i = 0, 15 do
  for j = 0, 15 do
    local r, p, x, y = 0, 1, i, j
    for _ = 1, 4 do
      local xb, yb = x % 2, y % 2
      if xb ~= yb then r = r + p end
      x = (x - xb) / 2
      y = (y - yb) / 2
      p = p * 2
    end
    XF[i * 16 + j] = r
  end
end
for b = 0, 255 do
  HI[b] = (b - b % 16) / 16
  LO[b] = b % 16
end

-- FNV-1a over bytes i..j of the text, from state h; returns the new state. The inner loop is inlined: this is
-- the hot path of loadSource on a large layout.
local function fnvRun(text, h, i, j)
  local byte = string.byte
  for k = i, j do
    local b = byte(text, k)
    local lo = h % 256
    local x = XF[HI[lo] * 16 + HI[b]] * 16 + XF[LO[lo] * 16 + LO[b]]
    -- (h - lo + x) * 16777619 mod 2^32, with 16777619 = 403 + 2^24 and (h - lo + x) mod 256 = x
    h = ((h - lo + x) * 403 + x * 16777216) % 4294967296
  end
  return h
end

--- The 32-bit FNV-1a of the bytes of a text, as 8 lower-case hex digits. The staleness check of
--- `loadSource`: it compares a compiled layout with the XML it is meant to come from. It uses no bit
--- operators, so it gives the same digits on Lua 5.1 and 5.4 (and in cairn-js).
--- @param text string The text.
--- @return string The hash.
--- @usage local h = cairn.layout.fnv1a(xmlText)
function M.fnv1a(text)
  return string.format("%08x", fnvRun(text, 2166136261, 1, #text))
end

-- ---------------------------------------------------------------------------------------------
-- Values: the binding syntax, parsed exactly as the reference compiler's ParseValue / ParseDefValue.

local function isIdStart(c) return (c >= 65 and c <= 90) or (c >= 97 and c <= 122) or c == 95 or c == 36 end
local function isIdChar(c) return isIdStart(c) or (c >= 48 and c <= 57) end
local function isWord(c) return (c >= 65 and c <= 90) or (c >= 97 and c <= 122) or c == 95 or (c >= 48 and c <= 57) end

local function trim(s)
  return (string.gsub(s, "^%s*(.-)%s*$", "%1"))
end

-- --- amendment A11: filters and text templates (the reference is authoring/template.go) ---

--- True when a filter is in the closed list of version 1: `upper`, `lower`, `%d`, `%.Nf` (N 0 to 6),
--- `si:UNIT`, `default:TEXT`, `map:KEY=VALUE,...,*=VALUE`.
--- @param f string The filter text.
--- @return boolean Whether it is a known filter.
function M.validFilter(f)
  if f == "upper" or f == "lower" or f == "%d" then return true end
  if sub(f, 1, 4) == "map:" then
    for pair in string.gmatch(sub(f, 5) .. ",", "([^,]*),") do
      if not find(pair, "^[^=|{}]*=[^=|{}]*$") then return false end
    end
    return true
  end
  if find(f, "^%%%.[0-6]f$") then return true end
  if find(f, "^si:[A-Za-z/]+$") and #f <= 11 then return true end
  return sub(f, 1, 8) == "default:"
end
local validFilter = M.validFilter

-- The reference's ParseTemplate: only `{@pkg:path|filter...}` forms are looked at, any other braces stay
-- literal, and an unknown filter fails the whole string (returns nil).
local function parseTemplate(s)
  local segs = {}
  while #s > 0 do
    local i = find(s, "{@", 1, true)
    if not i then
      segs[#segs + 1] = { lit = s }
      break
    end
    local j = find(s, "}", i, true)
    if not j then
      segs[#segs + 1] = { lit = s }
      break
    end
    if i > 1 then segs[#segs + 1] = { lit = sub(s, 1, i - 1) } end
    local body = sub(s, i + 2, j - 1)
    s = sub(s, j + 1)
    local parts = {}
    local from = 1
    while true do
      local bar = find(body, "|", from, true)
      if not bar then
        parts[#parts + 1] = sub(body, from)
        break
      end
      parts[#parts + 1] = sub(body, from, bar - 1)
      from = bar + 1
    end
    local colon = find(parts[1], ":", 1, true)
    local pkg = colon and sub(parts[1], 1, colon - 1) or ""
    if not colon or pkg == "" then
      segs[#segs + 1] = { lit = "{@" .. body .. "}" }
    else
      local filters = {}
      for k = 2, #parts do
        if not validFilter(parts[k]) then return nil end
        filters[#filters + 1] = parts[k]
      end
      segs[#segs + 1] = { pkg = pkg, path = sub(parts[1], colon + 1), filters = filters }
    end
  end
  return segs
end

local function bindOf(g)
  local v = { bind = { pkg = g.pkg, path = g.path } }
  if #g.filters > 0 then v.filters = g.filters end
  return v
end

--- Parses the text of an attribute into a value: `{@pkg:path}`, `{fn:name}`, `{$event.a.b}`, `@color.x`, or a
--- fixed string (returned as written, not trimmed). A bound value is a table: `{ bind = { pkg, path } }`,
--- `{ fn = name }`, `{ event = path }` or `{ token = name }`. A filtered binding `{@pkg:path|upper}` adds
--- `filters = { "upper" }`; a template that mixes text with bindings is `{ tpl = { "text ", { bind = ... }, ... } }`
--- (amendment A11). An unknown filter is not an error: the text stays fixed.
--- @param s string The attribute text.
--- @return string|table A string or a value table.
--- @usage local v = cairn.layout.parseValue("{@Space.Nav:warp.factor}")
function M.parseValue(s)
  local t = trim(s)
  local n = #t
  if n >= 4 and byte(t, 1) == 123 and byte(t, n) == 125 then
    local inner = sub(t, 2, n - 1)
    if byte(inner, 1) == 64 then
      -- {@pkg:path}: pkg is one or more characters other than ':', '}' and '|', then ':', then the path (no '}' or '|')
      local colon = find(inner, ":", 1, true)
      if colon and colon > 2 and not find(inner, "}", 1, true) and not find(inner, "|", 1, true) then
        return { bind = { pkg = sub(inner, 2, colon - 1), path = sub(inner, colon + 1) } }
      end
    elseif sub(inner, 1, 3) == "fn:" then
      local id = sub(inner, 4)
      local ok = #id > 0 and isIdStart(byte(id, 1))
      local k = 2
      while ok and k <= #id do
        if not isIdChar(byte(id, k)) then ok = false end
        k = k + 1
      end
      if ok then return { fn = id } end
    elseif sub(inner, 1, 7) == "$event." then
      local path = sub(inner, 8)
      local ok = #path > 0
      local k = 1
      while ok and k <= #path do
        local c = byte(path, k)
        if not isWord(c) and c ~= 46 then ok = false end
        k = k + 1
      end
      if ok then return { event = path } end
    end
  end
  if find(t, "{@", 1, true) then
    local segs = parseTemplate(t)
    if segs then
      if #segs == 1 and segs[1].pkg then return bindOf(segs[1]) end
      local out = {}
      for i, g in ipairs(segs) do out[i] = g.pkg and bindOf(g) or g.lit end
      return { tpl = out }
    end
  end
  if n > 1 and byte(t, 1) == 64 then
    if sub(t, 1, 7) == "@color." then return { token = sub(t, 2) } end
    if not find(t, "[ {}:]") then return { token = sub(t, 2) } end
  end
  return s
end

--- `parseValue` for the attributes of a widget definition, which also read `{@prop:x}` and `{@row:x}`.
--- @param s string The attribute text.
--- @return string|table A string or a value table (`{ prop = name }` and `{ row = field }` are added).
function M.parseDefValue(s)
  local t = trim(s)
  local n = #t
  if n > 7 and byte(t, 1) == 123 and byte(t, n) == 125 then
    local inner = sub(t, 2, n - 1)
    local kind = (sub(inner, 1, 6) == "@prop:" and "prop") or (sub(inner, 1, 5) == "@row:" and "row")
    if kind and not find(inner, "}", 1, true) and not find(inner, "{", 1, true) then
      local parts = {}
      for p in string.gmatch(sub(inner, #kind + 3) .. "|", "([^|]*)|") do parts[#parts + 1] = p end
      local out, filters = { [kind] = parts[1] }, {}
      for i = 2, #parts do
        if not validFilter(parts[i]) then return s end -- an unknown filter: literal text
        filters[#filters + 1] = parts[i]
      end
      if #filters > 0 then out.filters = filters end
      if parts[1] ~= "" then return out end
    end
  end
  local v = M.parseValue(s)
  -- `row` and `prop` are not data packages: inside a longer text they stay literal.
  if type(v) == "table" then
    local function own(x) return type(x) == "table" and x.bind and (x.bind.pkg == "row" or x.bind.pkg == "prop") end
    if own(v) then return s end
    for _, x in ipairs(v.tpl or {}) do
      if own(x) then return s end
    end
  end
  return v
end

local parseValue = M.parseValue
local parseDefValue = M.parseDefValue

local function isArray(t)
  return #t > 0 and next(t, #t) == nil
end

-- A value of an action. `{@row:}` is not defined there (the row arrives as `$event.value`): it stays text.
local function actionValue(s)
  local p = parseValue(s)
  if type(p) == "table" then
    local function row(x) return type(x) == "table" and x.bind and x.bind.pkg == "row" end
    if row(p) then return s end
    for _, x in ipairs(p.tpl or {}) do
      if row(x) then return s end
    end
  end
  return p
end

local function walkArgs(v)
  if type(v) == "string" then
    local p = actionValue(v)
    if type(p) == "string" then return v end
    return p
  end
  if type(v) == "table" and v ~= json.null then
    local out = {}
    if isArray(v) then
      for i, x in ipairs(v) do out[i] = walkArgs(x) end
    else
      for k, x in pairs(v) do out[k] = walkArgs(x) end
    end
    return out
  end
  return v
end

-- The args attribute: a whole-string value, or JSON with every whole-string placeholder replaced by a value.
local function compileArgs(raw)
  local t = trim(raw)
  if t == "" then return nil end
  local whole = actionValue(t)
  -- only a lone {fn:x} or plain {@p:x} makes the whole argument object computed (a filtered one is not JSON either)
  if type(whole) ~= "string" and (whole.fn ~= nil or (whole.bind and not whole.filters)) then return whole end
  local ok, j = pcall(json.decode, t)
  if not ok then return { error = "args are not valid JSON", raw = t } end
  return walkArgs(j)
end

-- ---------------------------------------------------------------------------------------------
-- Elements to the compiled form.

local function val(s)
  if s == "" then return nil end
  return parseValue(s)
end

local function intAttr(e, name)
  local v = attr(e, name)
  if v == "" then return 0 end
  if not find(v, "^[+-]?%d+$") then return 0 end
  local n = tonumber(v)
  if n == nil or n ~= n or math.abs(n) > 9007199254740991 then return 0 end
  return n
end

local function action(e)
  local a = { event = attr(e, "event") }
  local cmd = attr(e, "cmd")
  if cmd ~= "" then a.cmd = cmd end
  local args = compileArgs(attr(e, "args"))
  if args ~= nil then a.args = args end
  local set = attr(e, "set")
  if set ~= "" then a.set = set end
  local to = attr(e, "to")
  if to ~= "" then a.to = actionValue(to) end
  local show = attr(e, "show")
  if show ~= "" then a.show = actionValue(show) end
  local emit = attr(e, "emit")
  if emit ~= "" then a.emit = emit end
  local sound = attr(e, "sound")
  if sound ~= "" then a.sound = sound end
  return a
end

local function sortedKeys(t)
  local ks = {}
  for k in pairs(t) do ks[#ks + 1] = k end
  table.sort(ks)
  return ks
end

local function words(s)
  local out = {}
  for w in string.gmatch(s, "%S+") do out[#out + 1] = w end
  return out
end

local function has(e, name)
  for _, a in ipairs(e.attrs) do
    if a[1] == name then return true end
  end
  return false
end

local function plainNumber(s)
  if find(s, "^-?%d+$") or find(s, "^-?%d*%.%d+$") then return tonumber(s) end
  return s
end

-- "opacity:0,y:14" as an object, property to value.
local function propList(s)
  local out, n = {}, 0
  for item in string.gmatch(s .. ",", "([^,]*),") do
    local k, v = string.match(item, "^%s*([^:%s]+)%s*:%s*(.-)%s*$")
    if k then
      out[k] = plainNumber(v)
      n = n + 1
    end
  end
  if n > 0 then return out end
  return nil
end

local function condition(a, into)
  local when = val(attr(a, "when"))
  if when ~= nil then into.when = when end
  local whenIn = words(attr(a, "when-in"))
  if #whenIn > 0 then into.whenIn = whenIn end
  return into
end

local function hit(e)
  local h = { ref = attr(e, "ref") }
  local value = attr(e, "value")
  if value ~= "" then h.value = value end
  local key = attr(e, "key")
  if key ~= "" then h.key = key end
  local hover = val(attr(e, "hover-fill"))
  if hover ~= nil then h.hoverFill = hover end
  local down = attr(e, "down-scale")
  if down ~= "" then h.downScale = down end
  local name = attr(e, "accessible-name")
  if name ~= "" then h.name = name end
  local on = {}
  for _, ch in ipairs(e.children) do
    if ch.name == "on" then on[#on + 1] = action(ch) end
  end
  if #on > 0 then h.on = on end
  return h
end

local STATE_OWN = { ref = true, on = true, ms = true, ease = true, delay = true }

-- The elements a layout collects wherever the XML puts them (GMCP+ 3.2.22), by element name:
-- { list member, converter }.
local COLLECT = {
  hit = { "hits", hit },
  ["svg-part"] = { "parts", function(n)
    local p = { ref = attr(n, "ref") }
    local fill = val(attr(n, "fill"))
    if fill ~= nil then p.fill = fill end
    local stroke = val(attr(n, "stroke"))
    if stroke ~= nil then p.stroke = stroke end
    return p
  end },
  animate = { "animate", function(a)
    local an = condition(a, { ref = attr(a, "ref"), effect = attr(a, "effect") })
    local period = intAttr(a, "period")
    if period ~= 0 then an.period = period end
    local on = attr(a, "on")
    if on ~= "" then an.on = on end
    local dur = intAttr(a, "for")
    if dur ~= 0 then an["for"] = dur end
    return an
  end },
  transition = { "transitions", function(e)
    local t = { ref = attr(e, "ref") }
    for _, k in ipairs({ "id", "after", "on", "ease" }) do
      if attr(e, k) ~= "" then t[k] = attr(e, k) end
    end
    t.to = propList(attr(e, "to"))
    t.from = propList(attr(e, "from"))
    for _, k in ipairs({ "ms", "delay", "loop" }) do
      if has(e, k) then t[k] = intAttr(e, k) end
    end
    if has(e, "yoyo") then t.yoyo = attr(e, "yoyo") == "true" or attr(e, "yoyo") == "1" end
    if attr(e, "on-finish") ~= "" then t.onFinish = attr(e, "on-finish") end
    return t
  end },
  state = { "states", function(e)
    local t = { ref = attr(e, "ref"), on = attr(e, "on"), set = {} }
    for _, a in ipairs(e.attrs) do
      if not STATE_OWN[a[1]] and a[1] ~= "xmlns" then t.set[a[1]] = plainNumber(a[2]) end
    end
    if attr(e, "ease") ~= "" then t.ease = attr(e, "ease") end
    for _, k in ipairs({ "ms", "delay" }) do
      if has(e, k) then t[k] = intAttr(e, k) end
    end
    return t
  end },
  ["art-state"] = { "artStates", function(e) return condition(e, { name = attr(e, "name") }) end },
  play = { "plays", function(e) return condition(e, { animation = attr(e, "animation") }) end },
}
local COLLECTED = { "parts", "hits", "animate", "transitions", "states", "artStates", "plays" }

local SKIP = { on = true, tokens = true, token = true, panels = true, panel = true, art = true, column = true }

local function collect(e, lists)
  local c = COLLECT[e.name]
  if not c then return false end
  local l = lists[c[1]]
  if l then l[#l + 1] = c[2](e) end
  return true
end

local function newLists()
  local lists = {}
  for _, k in ipairs(COLLECTED) do lists[k] = {} end
  return lists
end

local function node(e, lists)
  if collect(e, lists) then return nil end
  if SKIP[e.name] then
    -- An <art> inside a node still carries its parts and animations.
    if e.name == "art" then
      for _, ch in ipairs(e.children) do collect(ch, lists) end
    end
    return nil
  end
  local c = { w = e.name }
  local id = attr(e, "id")
  if id ~= "" then c.id = id end
  local anchor = attr(e, "anchor")
  if anchor ~= "" then c.anchor = anchor end
  local raw = {}
  local nraw = 0
  for _, a in ipairs(e.attrs) do
    if a[1] ~= "id" and a[1] ~= "anchor" and a[1] ~= "xmlns" then
      if raw[a[1]] == nil then nraw = nraw + 1 end
      raw[a[1]] = a[2]
    end
  end
  if nraw > 0 then
    local props = {}
    for _, k in ipairs(sortedKeys(raw)) do props[k] = parseValue(raw[k]) end
    c.props = props
  end
  local cols, on, kids = {}, {}, {}
  for _, ch in ipairs(e.children) do
    if ch.name == "column" then
      cols[#cols + 1] = { key = attr(ch, "key"), title = attr(ch, "title") }
    elseif ch.name == "on" then
      on[#on + 1] = action(ch)
    else
      local k = node(ch, lists)
      if k then kids[#kids + 1] = k end
    end
  end
  if #cols > 0 then c.columns = cols end
  if #on > 0 then c.on = on end
  if #kids > 0 then c.children = kids end
  return c
end

local function compileLayoutXML(root, source, fnv)
  if root.name ~= "layout" then
    error(errors.CairnError("BAD_LAYOUT", (source ~= "" and source or "layout") .. ": root is not <layout>"), 0)
  end
  local out = { format = 1, kind = "layout", id = attr(root, "id"), version = attr(root, "version"), source = source }
  if fnv ~= "" then out.sourceFnv = fnv end
  local art = ""
  local tokens = nil
  local palettes = nil
  local lists, screens = newLists(), {}
  for _, c in ipairs(root.children) do
    if c.name == "art" then
      art = attr(c, "src")
      for _, ch in ipairs(c.children) do collect(ch, lists) end
    elseif c.name == "palettes" then
      local sets, edge = {}, {}
      local nedge = 0
      for _, ps in ipairs(c.children) do
        if ps.name == "palette" then
          local set = {}
          for _, t in ipairs(ps.children) do
            if t.name == "token" then
              set[attr(t, "name")] = attr(t, "value")
              if attr(t, "edge") == "true" then
                if not edge[attr(t, "name")] then nedge = nedge + 1 end
                edge[attr(t, "name")] = true
              end
            end
          end
          sets[attr(ps, "for")] = set
        end
      end
      local by = parseValue(attr(c, "by"))
      palettes = { default = attr(c, "default"), sets = sets }
      if type(by) == "table" and by.bind then palettes.by = by.bind end
      if nedge > 0 then palettes.edge = sortedKeys(edge) end
    elseif c.name == "tokens" then
      tokens = tokens or {}
      for _, t in ipairs(c.children) do
        if t.name == "token" then tokens[attr(t, "name")] = attr(t, "value") end
      end
    elseif c.name == "screen" then
      local sc = { id = attr(c, "id") }
      local title = attr(c, "title")
      if title ~= "" then sc.title = title end
      if attr(c, "textport") == "none" then sc.textport = "none" end
      local rootNodes = {}
      for _, n in ipairs(c.children) do
        local k = node(n, lists)
        if k then rootNodes[#rootNodes + 1] = k end
      end
      sc.root = rootNodes
      screens[#screens + 1] = sc
    else
      collect(c, lists)
    end
  end
  if art ~= "" then out.art = art end
  if tokens and next(tokens) ~= nil then out.tokens = tokens end
  if palettes then out.palettes = palettes end
  for _, k in ipairs(COLLECTED) do
    if #lists[k] > 0 then out[k] = lists[k] end
  end
  out.screens = screens
  return out
end

--- Converts an XML DOM (layer 1, `cairn.xml.parse`, or any parser that makes the same shape) to the compiled
--- form, as the reference compiler does.
--- @param dom table The root element of the DOM.
--- @param source string|nil The file path to record, if known.
--- @param fnv string|nil The FNV-1a of the XML, if known.
--- @return table The compiled layout.
--- @raise `BAD_LAYOUT` for a root that is not `<layout>`.
function M.fromDOM(dom, source, fnv)
  return compileLayoutXML(view(dom), source or "", fnv or "")
end

--- Parses a layout's XML into the compiled form. The result equals what the reference compiler writes for the
--- same file (`sourceFnv` included, `source` taken from `opts.source`).
--- @param text string The layout XML.
--- @param opts table|nil `source`: the file path to record.
--- @return table The compiled layout.
--- @raise `BAD_XML` for malformed XML (with `line` and `col`); `BAD_LAYOUT` for a root that is not `<layout>`.
--- @usage
--- local spec = cairn.layout.parseXML(xmlText)
--- cairn.layout.load(spec, opts)
function M.parseXML(text, opts)
  opts = opts or {}
  return M.fromDOM(xml.parse(text), opts.source or "", M.fnv1a(text))
end

--- A parse that can be resumed: each `step` reads for at most the budget. The twin of cairn-js's handle;
--- in Lua `done` is a method.
local Chunked = {}
Chunked.__index = Chunked

--- Reads for up to the budget (default: the one given at the start): the scan, then the hash, then the
--- conversion. The conversion of a large layout runs whole in the last step.
--- @param ms number|nil The time this step may take, in milliseconds.
--- @return boolean True when the result is ready.
function Chunked:step(ms)
  if self.compiled then return true end
  local budget = ms or self.budget
  local t0 = os.clock()
  if not self.scanned then
    if not self.scanner:run(budget) then return false end
    self.scanned = true
  end
  local text = self.text
  while self.pos <= #text do
    local stop = math.min(self.pos + 1023, #text)
    self.h = fnvRun(text, self.h, self.pos, stop)
    self.pos = stop + 1
    if (os.clock() - t0) * 1000 >= budget and self.pos <= #text then return false end
  end
  self.compiled = M.fromDOM(self.scanner:result(), self.source, string.format("%08x", self.h))
  return true
end

--- True when the result is ready.
--- @return boolean Whether the parse has finished.
function Chunked:done()
  return self.compiled ~= nil
end

--- The compiled layout.
--- @return table The compiled layout.
--- @raise `BAD_LAYOUT` until `done`.
function Chunked:result()
  if not self.compiled then error(errors.CairnError("BAD_LAYOUT", "the parse has not finished"), 0) end
  return self.compiled
end

--- Parses a layout's XML in slices, for a script that must stay under its callback budget (50 ms,
--- GMCP+ 3.3.12 rule 5). Call `step` from a timer until `done`.
--- @param text string The layout XML.
--- @param budgetMs number|nil The time one `step` may take (default 10).
--- @param opts table|nil `source`: the file path to record.
--- @return table A handle with `step(ms)`, `done()` and `result()`.
--- @usage
--- local h = cairn.layout.parseXMLChunked(text, 10)
--- while not h:step() do end
--- local spec = h:result()
function M.parseXMLChunked(text, budgetMs, opts)
  opts = opts or {}
  return setmetatable({ scanner = xml.Scanner(text), text = text, budget = budgetMs or 10, source = opts.source or "", h = 2166136261, pos = 1 }, Chunked)
end

-- ---------------------------------------------------------------------------------------------
-- Widget definitions (amendment A5).

local function defPart(e)
  local attrs = {}
  local ref = ""
  for _, a in ipairs(e.attrs) do
    if a[1] == "ref" then ref = a[2] else attrs[a[1]] = parseDefValue(a[2]) end
  end
  local p = { attrs = attrs }
  if ref ~= "" then p.ref = ref end
  return p
end

--- Parses a widget-definitions file into the compiled form, as the reference compiler does: definitions sorted
--- by id, art paths and fallbacks kept as written.
--- @param text string The `<widget-defs>` XML.
--- @param opts table|nil `source`: the file path to record.
--- @return table `{ format, kind = "widget-defs", source, defs }`.
--- @raise `BAD_XML` for malformed XML; `BAD_LAYOUT` for a root that is not `<widget-defs>`.
function M.parseWidgetDefsXML(text, opts)
  opts = opts or {}
  local root = view(xml.parse(text))
  if root.name ~= "widget-defs" then error(errors.CairnError("BAD_LAYOUT", "root is not <widget-defs>"), 0) end
  local byId = {}
  for _, d in ipairs(root.children) do
    if d.name == "widget-def" then
      local def = { id = attr(d, "id") }
      local fb = attr(d, "fallback")
      if fb ~= "" then def.fallback = fb end
      local artSrc = ""
      for _, c in ipairs(d.children) do
        if c.name == "art" then
          artSrc = attr(c, "src")
          break
        end
      end
      def.art = artSrc
      local props, parts, hits, repeats = {}, {}, {}, {}
      for _, c in ipairs(d.children) do
        if c.name == "prop" then
          local p = { name = attr(c, "name") }
          local dv = attr(c, "default")
          if dv ~= "" then p.default = dv end
          props[#props + 1] = p
        elseif c.name == "part" then
          parts[#parts + 1] = defPart(c)
        elseif c.name == "hit" then
          hits[#hits + 1] = hit(c)
        elseif c.name == "repeat" then
          local r = { ref = attr(c, "ref"), rows = parseDefValue(attr(c, "rows")) }
          local sx, sy = tonumber(attr(c, "step-x")), tonumber(attr(c, "step-y"))
          if sx then r.stepX = sx end
          if sy then r.stepY = sy end
          local rp, on = {}, {}
          for _, rc in ipairs(c.children) do
            if rc.name == "part" then rp[#rp + 1] = defPart(rc) elseif rc.name == "on" then on[#on + 1] = action(rc) end
          end
          if #rp > 0 then r.parts = rp end
          if #on > 0 then r.on = on end
          repeats[#repeats + 1] = r
        end
      end
      if #props > 0 then def.props = props end
      if #parts > 0 then def.parts = parts end
      if #repeats > 0 then def.repeats = repeats end
      if #hits > 0 then def.hits = hits end
      byId[def.id] = def
    end
  end
  local ids = sortedKeys(byId)
  local defs = {}
  for i, id in ipairs(ids) do defs[i] = byId[id] end
  return { format = 1, kind = "widget-defs", source = opts.source or "", defs = defs }
end

-- ---------------------------------------------------------------------------------------------
-- The widget catalogue (GMCP+ 3.2.15) and gmcp.xml (3.3.3).

--- Parses a widget catalogue into the compiled form: `{ format, kind = "widget-catalogue", widgets }`. A widget
--- written without `<style>` has one style with the id `default`.
--- @param text string The `<widgets>` XML.
--- @param opts table|nil `source`: the file path to record.
--- @return table The compiled catalogue.
--- @raise `BAD_XML` for malformed XML; `BAD_LAYOUT` for a root that is not `<widgets>`.
function M.parseCatalogueXML(text, opts)
  opts = opts or {}
  local root = view(xml.parse(text))
  if root.name ~= "widgets" then error(errors.CairnError("BAD_LAYOUT", "root is not <widgets>"), 0) end
  local widgets = json.array()
  local function only(e)
    for _, c in ipairs(e.children) do
      local n = node(c, newLists())
      if n then return n end
    end
    return nil
  end
  for _, w in ipairs(root.children) do
    if w.name == "widget" then
      local out = { id = attr(w, "id"), name = attr(w, "name") }
      if attr(w, "group") ~= "" then out.group = attr(w, "group") end
      if has(w, "default") then out.default = attr(w, "default") == "true" or attr(w, "default") == "1" end
      local places = words(attr(w, "places"))
      if #places > 0 then out.places = places end
      if attr(w, "zone") ~= "" then out.zone = attr(w, "zone") end
      local styles = {}
      for _, st in ipairs(w.children) do
        if st.name == "style" then
          local one = { id = attr(st, "id"), root = { only(st) } }
          if attr(st, "name") ~= "" then one.name = attr(st, "name") end
          local requires = words(attr(st, "requires"))
          if #requires > 0 then one.requires = requires end
          if one.root[1] then styles[#styles + 1] = one end
        end
      end
      if #styles == 0 then
        local n = only(w)
        if n then styles[1] = { id = "default", root = { n } } end
      end
      out.styles = styles
      if #styles > 0 then widgets[#widgets + 1] = out end
    end
  end
  return { format = 1, kind = "widget-catalogue", source = opts.source or "", widgets = widgets }
end

--- Parses a package's `gmcp.xml` into the compiled form of `gmcp.json`.
--- @param text string The `<gmcp>` XML.
--- @param opts table|nil `compiledNames`: write file names ending `.json`, as a packing tool does. Without it
--- the names are kept, for a client reading a package that has only the XML (3.3.3, the transition).
--- @return table The compiled form.
--- @raise `BAD_XML` for malformed XML; `BAD_LAYOUT` for a root that is not `<gmcp>`.
function M.parseGmcpXML(text, opts)
  opts = opts or {}
  local root = view(xml.parse(text))
  if root.name ~= "gmcp" then error(errors.CairnError("BAD_LAYOUT", "root is not <gmcp>"), 0) end
  local function file(path)
    if opts.compiledNames then return (string.gsub(path, "%.xml$", ".json")) end
    return path
  end
  local out = { format = 1, kind = "gmcp" }
  local subscribe, listen, views, panels, routes = {}, {}, {}, {}, {}
  for _, c in ipairs(root.children) do
    if c.name == "subscribe" then
      subscribe[#subscribe + 1] = attr(c, "pkg")
    elseif c.name == "listen" then
      listen[#listen + 1] = attr(c, "name")
    elseif c.name == "look" then
      out.look = { id = attr(c, "id") }
      if attr(c, "title") ~= "" then out.look.title = attr(c, "title") end
    elseif c.name == "widgets" then
      out.widgets = file(attr(c, "file"))
    elseif c.name == "widget-defs" then
      out.widgetDefs = file(attr(c, "file"))
    elseif c.name == "panels" then
      for _, p in ipairs(c.children) do
        if p.name == "panel" then panels[#panels + 1] = { id = attr(p, "id"), title = attr(p, "title"), bind = attr(p, "bind") } end
      end
    elseif c.name == "routes" then
      for _, r in ipairs(c.children) do
        if r.name == "route" then
          local one = { kind = attr(r, "kind"), view = attr(r, "view") }
          if attr(r, "id") ~= "" then one.id = attr(r, "id") end
          if attr(r, "region") ~= "" then one.region = attr(r, "region") end
          if has(r, "priority") then one.priority = intAttr(r, "priority") end
          routes[#routes + 1] = one
        end
      end
    elseif c.name == "views" then
      for _, v in ipairs(c.children) do
        if v.name == "view" then
          local one = { name = attr(v, "name"), layouts = {} }
          local reads = words(attr(v, "reads"))
          if #reads > 0 then one.reads = reads end
          for _, l in ipairs(v.children) do
            if l.name == "layout" then
              local alt = { requires = json.array(words(attr(l, "requires"))) }
              if attr(l, "file") ~= "" then
                alt.file = file(attr(l, "file"))
              else
                local inline = { name = "layout", attrs = l.attrs, children = l.children }
                alt.layout = compileLayoutXML(inline, "", "")
                alt.layout.source = nil
              end
              for _, k in ipairs({ "kind", "audience", "for" }) do
                if attr(l, k) ~= "" then alt[k] = attr(l, k) end
              end
              one.layouts[#one.layouts + 1] = alt
            end
          end
          views[#views + 1] = one
        end
      end
    end
  end
  if #subscribe > 0 then out.subscribe = subscribe end
  if #listen > 0 then out.listen = listen end
  if #views > 0 then out.views = views end
  if #panels > 0 then out.panels = panels end
  if #routes > 0 then out.routes = routes end
  return out
end

return M
