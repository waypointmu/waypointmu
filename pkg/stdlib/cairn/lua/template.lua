-- SPDX-License-Identifier: GPL-3.0-or-later
-- template: filters and text templates (amendment A11), the two ways cairn.layout evaluates them. The twin of
-- cairn-js src/template.ts; the reference is waypointmu-studio internal/preview/template.go.
--
--   native   `nativeExpr` turns a filtered binding or a template into ONE native expression plus the vars it
--            reads, for `computed(expr, vars)`. No Lua runs; the host's expression engine evaluates it.
--   script   `render` evaluates the same value in Lua, from a document reader. It serves action arguments,
--            `to`, `show`, `when`, widget-definition attributes, and any prop whose native form needs a
--            function the host's expression language lacks (the degrade path).
--
-- Both follow the reference: filters apply left to right, a missing value is the empty string, and `default:`
-- replaces a missing or empty value. Pure Lua 5.1 (no bit operators, no utf8 library).

local json = require("cairn.json")
local casing = require("cairn.text")

local M = {}

local find, sub, format = string.find, string.sub, string.format

--- @internal The functions of the expression language every host has (waypointmu/ui/expr.go).
M.BASE_FUNCTIONS = { "min", "max", "round", "floor", "ceil", "abs", "pct", "str", "upper", "lower", "len" }

local function isArray(t)
  return #t > 0 and next(t, #t) == nil
end

--- @internal True for a value that is a filtered binding or a template.
--- @param v any A compiled value.
--- @return boolean Whether it is one.
function M.isTemplate(v)
  if type(v) ~= "table" or v == json.null then return false end
  if type(v.tpl) == "table" then return true end
  return v.bind ~= nil and type(v.filters) == "table" and #v.filters > 0
end

-- ---------------------------------------------------------------------------------------------
-- Script evaluation

local ESC = { ['"'] = '\\"', ["\\"] = "\\\\", ["\n"] = "\\n", ["\r"] = "\\r", ["\t"] = "\\t", ["\b"] = "\\b", ["\f"] = "\\f" }
local function jsonString(s)
  return '"' .. string.gsub(s, '[%c"\\]', function(c) return ESC[c] or format("\\u%04x", string.byte(c)) end) .. '"'
end

-- Numbers as JavaScript prints them: integers without a decimal point, the shortest text that reads back.
local function numberText(v)
  if v ~= v then return "NaN" end
  if v == math.huge then return "Infinity" end
  if v == -math.huge then return "-Infinity" end
  if v == 0 then return "0" end
  if v == math.floor(v) then
    if math.abs(v) < 9007199254740992 or math.abs(v) >= 1e21 then return format("%.0f", v) end
    -- beyond 2^53 JavaScript prints the shortest digits that read back, then zeros
    local e
    for p = 15, 17 do
      e = format("%." .. (p - 1) .. "e", v)
      if tonumber(e) == v then break end
    end
    local sign, int, frac, exp = string.match(e, "^(-?)(%d)%.?(%d*)e([+-]%d+)$")
    local digits = int .. frac
    digits = string.gsub(digits, "0+$", "")
    return sign .. digits .. string.rep("0", tonumber(exp) + 1 - #digits)
  end
  local s
  for p = 15, 17 do
    s = format("%." .. p .. "g", v)
    if tonumber(s) == v then break end
  end
  if find(s, "e", 1, true) then
    -- JavaScript switches to an exponent below 1e-6; the reference prints the plain decimal
    local plain = format("%.20f", v)
    plain = string.gsub(plain, "0+$", "")
    return plain
  end
  return s
end

local sortedJSON
local function sortedKeys(t)
  local ks = {}
  for k in pairs(t) do ks[#ks + 1] = k end
  table.sort(ks, function(a, b) return tostring(a) < tostring(b) end)
  return ks
end
sortedJSON = function(v)
  local t = type(v)
  if v == nil or v == json.null then return "null" end
  if t == "string" then return jsonString(v) end
  if t == "number" then return numberText(v) end
  if t == "boolean" then return v and "true" or "false" end
  if t == "table" then
    if isArray(v) then
      local out = {}
      for i, x in ipairs(v) do out[i] = sortedJSON(x) end
      return "[" .. table.concat(out, ",") .. "]"
    end
    local out = {}
    for _, k in ipairs(sortedKeys(v)) do out[#out + 1] = jsonString(tostring(k)) .. ":" .. sortedJSON(v[k]) end
    return "{" .. table.concat(out, ",") .. "}"
  end
  return tostring(v)
end

local valueText
--- @internal The text of a data value, as the reference prints it: integers without a decimal point, `true`
--- and `false`, arrays joined with ", ", objects as JSON with sorted keys, a missing value as "". (An empty
--- Lua table is an empty array: Lua cannot tell it from an empty object.)
--- @param v any The value.
--- @return string The text.
valueText = function(v)
  local t = type(v)
  if v == nil or v == json.null then return "" end
  if t == "string" then return v end
  if t == "number" then return numberText(v) end
  if t == "boolean" then return v and "true" or "false" end
  if t == "table" then
    if next(v) == nil then return "" end
    if isArray(v) then
      local out = {}
      for i, x in ipairs(v) do out[i] = valueText(x) end
      return table.concat(out, ", ")
    end
    return sortedJSON(v)
  end
  return tostring(v)
end
M.valueText = valueText

-- Go's strconv.ParseFloat for the forms a value can take; nil when the text does not parse.
local function parseFloat64(s)
  local m = string.match(s, "^[+-]?%d+%.?%d*") or string.match(s, "^[+-]?%.%d+")
  if not m then return nil end
  local rest = sub(s, #m + 1)
  if rest ~= "" and not find(rest, "^[eE][+-]?%d+$") then return nil end
  local x = tonumber(s)
  if x == nil or x ~= x or x == math.huge or x == -math.huge then return nil end
  return x
end

-- strconv.FormatFloat(x, 'f', n, 64): C and Go both round the exact binary value, an exact tie to even.
local function fixed(x, n)
  return format("%." .. n .. "f", x)
end

--- @internal The reference's SI format: scale by 1000 up to P, one decimal with a trailing ".0" dropped, then
--- `value prefix+unit`: 6.4e9 with "W" is "6.4 GW", 150 is "150 W".
--- @param x number The value.
--- @param unit string The unit.
--- @return string The text.
function M.siFormat(x, unit)
  local prefixes = { "", "k", "M", "G", "T", "P" }
  local i = 1
  local neg = x < 0
  x = math.abs(x)
  -- the prefix is chosen after rounding: 999.96 is "1 k", not "1000"
  while i < #prefixes and tonumber(fixed(x, 1)) >= 1000 do
    x = x / 1000
    i = i + 1
  end
  local s = fixed(x, 1)
  if sub(s, -2) == ".0" then s = sub(s, 1, -3) end
  if neg then s = "-" .. s end
  return s .. " " .. prefixes[i] .. unit
end
local siFormat = M.siFormat

--- @internal Applies one filter to a value's text.
--- @param f string The filter.
--- @param v string The text so far.
--- @param present boolean False when the bound value was missing.
--- @return string The new text.
function M.applyFilter(f, v, present)
  if f == "upper" then return casing.upper(v) end
  if f == "lower" then return casing.lower(v) end
  if sub(f, 1, 4) == "map:" then
    local other = ""
    for key, value in string.gmatch(sub(f, 5) .. ",", "([^,=]*)=([^,]*),") do
      if key == v then return value end
      if key == "*" then other = value end
    end
    return other
  end
  if f == "%d" then
    local x = parseFloat64(v)
    if x == nil then return v end
    local r = math.floor(math.abs(x) + 0.5)
    if r == 0 then return "0" end
    return format("%.0f", x < 0 and -r or r)
  end
  if sub(f, 1, 2) == "%." then
    local x = parseFloat64(v)
    if x == nil then return v end
    return fixed(x, tonumber(sub(f, 3, -2)))
  end
  if sub(f, 1, 3) == "si:" then
    local x = parseFloat64(v)
    if x == nil then return v end
    return siFormat(x, sub(f, 4))
  end
  if sub(f, 1, 8) == "default:" then
    if not present or v == "" then return sub(f, 9) end
    return v
  end
  return v
end
local applyFilter = M.applyFilter

--- @internal Applies filters to a value that was read: its text, then each filter in order.
--- @param raw any The value, or nil.
--- @param filters table The filters.
--- @return string The text.
function M.filtered(raw, filters)
  local present = raw ~= nil and raw ~= json.null
  local s = present and valueText(raw) or ""
  for _, f in ipairs(filters or {}) do s = applyFilter(f, s, present) end
  return s
end

--- @internal Evaluates a filtered binding or a template in script.
--- @param v table The compiled value: `{ bind, filters }` or `{ tpl }`.
--- @param read function Reads `(pkg, path)` from the data; nil when missing.
--- @return string The text.
function M.render(v, read)
  local function one(b)
    local raw = read(b.bind.pkg, b.bind.path)
    local present = raw ~= nil and raw ~= json.null
    local s = present and valueText(raw) or ""
    for _, f in ipairs(b.filters or {}) do s = applyFilter(f, s, present) end
    return s
  end
  if v.tpl then
    local out = {}
    for i, p in ipairs(v.tpl) do out[i] = type(p) == "string" and p or one(p) end
    return table.concat(out)
  end
  return one(v)
end

-- ---------------------------------------------------------------------------------------------
-- Native expression

local function quote(s)
  local esc = string.gsub(s, "\\", "\\\\")
  esc = string.gsub(esc, "'", "\\'")
  return "'" .. esc .. "'"
end

--- @internal Builds the native expression of a filtered binding or a template, or nil when it needs a
--- function the host's expression language does not have (the caller then evaluates in script).
---
--- | filter | expression, with `E` the value so far |
--- |---|---|
--- | `upper`, `lower` | `upper(E)`, `lower(E)` |
--- | `%d` | `fmt(E, 0)`; without `fmt`, `str(round(E))` |
--- | `%.Nf` | `fmt(E, N)` (needs `fmt`) |
--- | `si:U` | `si(E, 'U')` (needs `si`) |
--- | `default:T` | `(E == null \|\| E == '' ? 'T' : E)` |
---
--- A template joins quoted literals and filtered operands with `+`, starting with `'' +` when it begins with a
--- binding so that two numbers are never added. Each distinct binding is one var `v1`, `v2`, ... .
--- @param v table The compiled value.
--- @param funcs table The function names the host's expression language has.
--- @param source function Turns `(pkg, path)` into a binding source (`gmcp:...` or `data:...`).
--- @return table|nil `{ expr, vars }` for `computed`, or nil.
function M.nativeExpr(v, funcs, source)
  local fset = {}
  for _, f in ipairs(funcs) do fset[f] = true end
  local vars = {}
  local names, count = {}, 0
  local function nameOf(pkg, path)
    local src = source(pkg, path)
    local n = names[src]
    if not n then
      count = count + 1
      n = "v" .. count
      names[src] = n
      vars[n] = src
    end
    return n
  end
  local function operand(b)
    local e = nameOf(b.bind.pkg, b.bind.path)
    for _, f in ipairs(b.filters or {}) do
      if f == "upper" or f == "lower" then
        if not fset[f] then return nil end
        e = f .. "(" .. e .. ")"
      elseif f == "%d" then
        if fset.fmt then e = "fmt(" .. e .. ", 0)"
        elseif fset.str and fset.round then e = "str(round(" .. e .. "))"
        else return nil end
      elseif sub(f, 1, 2) == "%." then
        if not fset.fmt then return nil end
        e = "fmt(" .. e .. ", " .. tostring(tonumber(sub(f, 3, -2))) .. ")"
      elseif sub(f, 1, 3) == "si:" then
        if not fset.si then return nil end
        e = "si(" .. e .. ", " .. quote(sub(f, 4)) .. ")"
      elseif sub(f, 1, 8) == "default:" then
        e = "(" .. e .. " == null || " .. e .. " == '' ? " .. quote(sub(f, 9)) .. " : " .. e .. ")"
      else
        return nil
      end
    end
    return e
  end
  if not v.tpl then
    local e = operand(v)
    if e == nil then return nil end
    return { expr = e, vars = vars }
  end
  local terms = {}
  local lit = ""
  local function flush()
    if lit ~= "" then terms[#terms + 1] = quote(lit) end
    lit = ""
  end
  for _, p in ipairs(v.tpl) do
    if type(p) == "string" then
      lit = lit .. p
    else
      flush()
      local e = operand(p)
      if e == nil then return nil end
      terms[#terms + 1] = e
    end
  end
  flush()
  if #terms == 0 then return { expr = "''", vars = vars } end
  if sub(terms[1], 1, 1) ~= "'" then table.insert(terms, 1, "''") end
  return { expr = table.concat(terms, " + "), vars = vars }
end

return M
