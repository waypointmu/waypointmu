-- SPDX-License-Identifier: GPL-3.0-or-later
-- expr: the computed-value language ("=<expr>" bindings) for a host that has no native one. It follows
-- the WaypointMU engine's ui/expr.go: numbers, 'strings', true/false/null, dotted names, + - * / %,
-- comparisons, && || !, ?: and the functions listed in FUNCTIONS. Nothing here runs Lua code from the
-- expression.

local casing = require("cairn.text")

local M = {}

local floor, ceil, abs = math.floor, math.ceil, math.abs

local function finiteNumber(x) return x == x and x ~= math.huge and x ~= -math.huge end

local function num(v)
  local t = type(v)
  if t == "number" then return v end
  if t == "boolean" then return v and 1 or 0 end
  if t == "string" then
    local s = v:match("^%s*(.-)%s*$")
    if s:find("^[%+%-]?%d*%.?%d+[eE]?[%+%-]?%d*$") or s:find("^[%+%-]?%d+%.$") then return tonumber(s) end
  end
  return nil
end

local function truthy(v)
  if v == nil or v == false or v == 0 or v == "" then return false end
  return true
end

--- A value as text: whole numbers without a decimal point, nil as "".
function M.format(v)
  if v == nil then return "" end
  if type(v) == "number" then
    if v == floor(v) and abs(v) < 1e15 then return string.format("%.0f", v) end
    return string.format("%.6g", v)
  end
  return tostring(v)
end
local format = M.format

local function equal(a, b)
  local x, y = num(a), num(b)
  if x and y and (type(a) == "string") == (type(b) == "string") then return x == y end
  return format(a) == format(b) and (a == nil) == (b == nil)
end

local function round(x) if x >= 0 then return floor(x + 0.5) end return ceil(x - 0.5) end

local function finite(v)
  if type(v) == "boolean" then return nil end
  local x = num(v)
  if x and finiteNumber(x) then return x end
  return nil
end

local function mathFn(f)
  return function(a) local x = num(a[1]) if x then return f(x) end return nil end
end

local function fold(f)
  return function(a, n)
    local acc = num(a[1])
    if n == 0 or not acc then return nil end
    for i = 2, n do
      local x = num(a[i])
      if not x then return nil end
      acc = f(acc, x)
    end
    return acc
  end
end

local PREFIXES = { "", "k", "M", "G", "T", "P" }

local function utf8len(s)
  local n = 0
  for _ in s:gmatch("[^\128-\191]") do n = n + 1 end
  return n
end

local FUNCS = {
  min = fold(math.min),
  max = fold(math.max),
  floor = mathFn(floor),
  ceil = mathFn(ceil),
  abs = mathFn(abs),
  round = function(a)
    local x = num(a[1])
    if not x then return nil end
    local p = 10 ^ (num(a[2]) or 0)
    return round(x * p) / p
  end,
  pct = function(a)
    local x, y = num(a[1]), num(a[2])
    if not x or not y or y == 0 then return nil end
    return round(x / y * 100)
  end,
  str = function(a) return format(a[1]) end,
  upper = function(a) return casing.upper(format(a[1])) end,
  lower = function(a) return casing.lower(format(a[1])) end,
  len = function(a)
    local v = a[1]
    if type(v) == "string" then return utf8len(v) end
    if type(v) == "table" then
      local n = 0
      for _ in pairs(v) do n = n + 1 end
      return n
    end
    return 0
  end,
  fmt = function(a)
    if a[1] == nil then return "" end
    local x = finite(a[1])
    if not x then return format(a[1]) end
    local d = num(a[2])
    local n = (d and d > 0) and floor(math.min(d, 20)) or 0
    if n == 0 then return string.format("%.0f", round(x)) end
    return string.format("%." .. n .. "f", x)
  end,
  si = function(a)
    if a[1] == nil then return "" end
    local x = finite(a[1])
    if not x then return format(a[1]) end
    local i = 1
    -- the prefix is chosen after rounding: 999.96 is "1 k", not "1000"
    while i < #PREFIXES and abs(tonumber(string.format("%.1f", x))) >= 1000 do x, i = x / 1000, i + 1 end
    local s = string.format("%.1f", x):gsub("%.0$", "")
    local suffix = PREFIXES[i] .. format(a[2])
    if suffix == "" then return s end
    return s .. " " .. suffix
  end,
  has = function(a) return a[1] ~= nil and a[1] ~= "" end,
  coalesce = function(a, n)
    for i = 1, n do
      if a[i] ~= nil and a[i] ~= "" then return a[i] end
    end
    return nil
  end,
}

--- The function names, sorted: what a host reports as `abi.expr.functions`.
M.FUNCTIONS = {}
for name in pairs(FUNCS) do M.FUNCTIONS[#M.FUNCTIONS + 1] = name end
table.sort(M.FUNCTIONS)

local OPS = { "||", "&&", "==", "!=", "<=", ">=", "<", ">", "+", "-", "*", "/", "%", "!", "?", ":", "(", ")", "," }
local LEVELS = { { "||" }, { "&&" }, { "==", "!=" }, { "<", "<=", ">", ">=" }, { "+", "-" }, { "*", "/", "%" } }

local function lex(s)
  local out, i, n = {}, 1, #s
  while i <= n do
    local c = s:sub(i, i)
    if c:find("%s") then
      i = i + 1
    elseif c:find("%d") or (c == "." and s:sub(i + 1, i + 1):find("%d")) then
      local text = s:match("^%d*%.?%d+", i) or s:match("^%d+", i)
      local exp = s:match("^[eE][%+%-]?%d+", i + #text)
      if exp then text = text .. exp end
      out[#out + 1] = { kind = "num", value = tonumber(text), text = text }
      i = i + #text
    elseif c == "'" or c == '"' then
      local parts, j = {}, i + 1
      while true do
        local d = s:sub(j, j)
        if d == "" then error("expression: unterminated string", 0) end
        if d == c then break end
        if d == "\\" then
          j = j + 1
          d = s:sub(j, j)
        end
        parts[#parts + 1] = d
        j = j + 1
      end
      out[#out + 1] = { kind = "str", value = table.concat(parts), text = c }
      i = j + 1
    elseif c:find("[%a_]") then
      local text = s:match("^[%a_][%w_%.]*", i)
      out[#out + 1] = { kind = "name", text = text }
      i = i + #text
    else
      local found
      for _, op in ipairs(OPS) do
        if s:sub(i, i + #op - 1) == op then
          found = op
          break
        end
      end
      if not found then error("expression: unexpected " .. c, 0) end
      out[#out + 1] = { kind = "op", text = found }
      i = i + #found
    end
  end
  out[#out + 1] = { kind = "end", text = "" }
  return out
end

local function compare(op, x, y)
  if op == "<" then return x < y end
  if op == "<=" then return x <= y end
  if op == ">" then return x > y end
  return x >= y
end

local function binary(op, a, b)
  if op == "&&" then return function(l) return truthy(a(l)) and truthy(b(l)) end end
  if op == "||" then
    return function(l)
      local x = a(l)
      if truthy(x) then return x end
      return b(l)
    end
  end
  return function(l)
    local p, q = a(l), b(l)
    if op == "==" then return equal(p, q) end
    if op == "!=" then return not equal(p, q) end
    if op == "+" and (type(p) == "string" or type(q) == "string") then return format(p) .. format(q) end
    local x, y = num(p), num(q)
    if not x or not y then
      if type(p) == "string" and type(q) == "string" and (op == "<" or op == "<=" or op == ">" or op == ">=") then
        return compare(op, p, q)
      end
      return nil
    end
    if op == "+" then return x + y end
    if op == "-" then return x - y end
    if op == "*" then return x * y end
    if op == "/" then if y == 0 then return nil end return x / y end
    if op == "%" then if y == 0 then return nil end return math.fmod(x, y) end
    return compare(op, x, y)
  end
end

--- Compiles an expression to a function of `lookup(name) -> value` (the first part of a dotted name).
--- @raise A string error for text that is not an expression.
function M.compile(source)
  local toks = lex(tostring(source))
  local at = 1
  local function is(op) return toks[at].kind == "op" and toks[at].text == op end
  local function take() local t = toks[at] at = at + 1 return t end
  local function expect(op)
    if not is(op) then error("expression: expected " .. op, 0) end
    take()
  end
  local ternary, unary

  local function primary()
    local t = toks[at]
    if t.kind == "num" or t.kind == "str" then
      take()
      local v = t.value
      return function() return v end
    end
    if t.kind == "name" then
      take()
      if t.text == "true" then return function() return true end end
      if t.text == "false" then return function() return false end end
      if t.text == "null" then return function() return nil end end
      if is("(") then
        local f = FUNCS[t.text]
        if not f then error("expression: unknown function " .. t.text, 0) end
        take()
        local args = {}
        while not is(")") do
          args[#args + 1] = ternary()
          if is(",") then take() elseif not is(")") then error("expression: expected , or )", 0) end
        end
        take()
        return function(l)
          local values = {}
          for i, a in ipairs(args) do values[i] = a(l) end
          return f(values, #args)
        end
      end
      local parts = {}
      for p in t.text:gmatch("[^%.]+") do parts[#parts + 1] = p end
      return function(l)
        local v = l(parts[1])
        for i = 2, #parts do
          if type(v) ~= "table" then return nil end
          v = v[parts[i]]
        end
        return v
      end
    end
    if is("(") then
      take()
      local inner = ternary()
      expect(")")
      return inner
    end
    error("expression: unexpected " .. (t.text == "" and "end" or t.text), 0)
  end

  unary = function()
    if is("!") or is("-") then
      local op = take().text
      local x = unary()
      if op == "!" then return function(l) return not truthy(x(l)) end end
      return function(l) local v = num(x(l)) if v then return -v end return nil end
    end
    return primary()
  end

  local function level(i)
    if i > #LEVELS then return unary() end
    local a = level(i + 1)
    while true do
      local op
      for _, o in ipairs(LEVELS[i]) do
        if is(o) then op = o end
      end
      if not op then return a end
      take()
      a = binary(op, a, level(i + 1))
    end
  end

  ternary = function()
    local c = level(1)
    if not is("?") then return c end
    take()
    local a = ternary()
    expect(":")
    local b = ternary()
    return function(l)
      if truthy(c(l)) then return a(l) end
      return b(l)
    end
  end

  local root = ternary()
  if toks[at].kind ~= "end" then error("expression: unexpected " .. toks[at].text, 0) end
  return root
end

--- Evaluates an expression with a table of names.
--- @usage cairn_expr.eval("pct(hp, max) .. ''", { hp = 5, max = 10 })
function M.eval(source, names)
  return M.compile(source)(function(n) return names[n] end)
end

return M
