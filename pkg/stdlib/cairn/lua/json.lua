-- SPDX-License-Identifier: GPL-3.0-or-later
-- json: A small strict JSON decoder, for the `args` attributes of a layout and for compiled layouts given as
-- text, and a canonical encoder (RFC 8785, integers only) for data that is hashed or compared. Pure Lua 5.1. An object's null value reads as nil (the key is absent); a null inside an
-- array reads as `json.null`, so the array keeps its length.

local M = {}

local find, sub, byte = string.find, string.sub, string.byte

-- table.concat that survives gopher-lua's register limit: long lists are joined in slices of 200.
local function concatAll(t)
  while #t > 200 do
    local nxt = {}
    for i = 1, #t, 200 do nxt[#nxt + 1] = table.concat(t, "", i, math.min(i + 199, #t)) end
    t = nxt
  end
  return table.concat(t)
end

--- The value a JSON null has inside an array.
M.null = setmetatable({}, { __tostring = function() return "null" end })

local function utf8char(cp)
  if cp < 0x80 then return string.char(cp) end
  if cp < 0x800 then return string.char(0xC0 + math.floor(cp / 64), 0x80 + cp % 64) end
  if cp < 0x10000 then
    return string.char(0xE0 + math.floor(cp / 4096), 0x80 + math.floor(cp / 64) % 64, 0x80 + cp % 64)
  end
  return string.char(0xF0 + math.floor(cp / 262144), 0x80 + math.floor(cp / 4096) % 64, 0x80 + math.floor(cp / 64) % 64, 0x80 + cp % 64)
end

local ESC = { n = "\n", t = "\t", r = "\r", b = "\b", f = "\f", ["/"] = "/", ["\\"] = "\\", ['"'] = '"' }

--- The metatable that marks a table as a JSON array, so that `[]` and `{}` stay different.
M.arrayMeta = { __jsonarray = true }

--- Marks a table as a JSON array.
--- @param t table|nil The items; a new table when nil.
--- @return table The same table, marked.
function M.array(t) return setmetatable(t or {}, M.arrayMeta) end

--- Whether a table is encoded as a JSON array: it is marked, or it is a non-empty sequence.
--- @param t table The table.
--- @return boolean
function M.isArray(t)
  if getmetatable(t) == M.arrayMeta then return true end
  local n = 0
  for _ in pairs(t) do n = n + 1 end
  return n > 0 and n == #t
end

-- Whether "[1,-2,3]", made only of digits, commas and minus signs, is exactly a list of integers.
local function wellFormed(body)
  return not (find(body, ",,", 1, true) or find(body, "[,", 1, true) or find(body, ",]", 1, true) or find(body, "%-%D")
    or find(body, "%d%-") or find(body, "[%[,%-]0%d"))
end

local function addInts(a, body)
  local n = #a
  for word in string.gmatch(body, "%-?%d+") do
    n = n + 1
    a[n] = tonumber(word)
  end
  return a
end

-- The numbers of such a list, or nil when it is not one.
local function intList(body)
  if not wellFormed(body) then return nil end
  return addInts({}, body)
end

--- Decodes JSON text.
--- @param s string The JSON text.
--- @param opts table|nil `exact = true` marks every array (see `array`), keeps an object's null as `json.null`,
--- and refuses numbers that are not integers within 2^53 and keys that repeat, so that re-encoding is faithful.
--- `ints = true` reads flat arrays of integers in one step, which is many times faster for large number lists
--- (not with `exact`). `order = {}` is filled with each object's keys in the order they first appear.
--- @return any The value: a table, string, number, boolean or nil.
--- @raise A string error for text that is not valid JSON.
--- @usage local v = cairn.json.decode('{"a":[1,2]}')
function M.decode(s, opts)
  local exact = opts and opts.exact
  local ints, order = opts and opts.ints, opts and opts.order
  local depth = 0
  local i = 1
  local function bad(msg) error("json: " .. msg .. " at " .. i, 0) end
  local function ws() i = find(s, "[^ \t\r\n]", i) or (#s + 1) end
  local value, parse

  local function str()
    local out = {}
    i = i + 1
    while true do
      local j = find(s, '["\\\1-\31]', i)
      if not j then bad("unterminated string") end
      out[#out + 1] = sub(s, i, j - 1)
      local c = byte(s, j)
      if c == 34 then
        i = j + 1
        return concatAll(out)
      elseif c < 32 then
        i = j
        bad("control character in string")
      end
      local e = sub(s, j + 1, j + 1)
      i = j + 2
      if e == "u" then
        local hex = sub(s, i, i + 3)
        if not find(hex, "^%x%x%x%x$") then bad("bad \\u escape") end
        local cp = tonumber(hex, 16)
        i = i + 4
        if cp >= 0xD800 and cp <= 0xDBFF and sub(s, i, i + 1) == "\\u" then
          local lo = tonumber(sub(s, i + 2, i + 5), 16)
          if lo and lo >= 0xDC00 and lo <= 0xDFFF then
            cp = 0x10000 + (cp - 0xD800) * 1024 + (lo - 0xDC00)
            i = i + 6
          end
        end
        out[#out + 1] = utf8char(cp)
      elseif ESC[e] then
        out[#out + 1] = ESC[e]
      else
        bad("bad escape")
      end
    end
  end

  local function number()
    local a, b = find(s, "^-?%d+", i)
    if not a then bad("bad number") end
    local int = sub(s, a, b)
    if find(int, "^-?0%d") then bad("leading zero") end
    local e = b
    local _, f2 = find(s, "^%.%d+", e + 1)
    if f2 then e = f2 end
    local _, x2 = find(s, "^[eE][+-]?%d+", e + 1)
    if x2 then e = x2 end
    local num = tonumber(sub(s, a, e))
    if exact and (e ~= b or num > 9007199254740992 or num < -9007199254740992) then bad("not a safe integer") end
    i = e + 1
    return num
  end

  -- A flat array of integers, read in one step (`ints`); nil for anything else, which the ordinary way reads.
  local function integers()
    local from, to = find(s, "^%[[%-%d,]+%]", i)
    if not from then return nil end
    local a = intList(sub(s, from, to))
    if a then i = to + 1 end
    return a
  end

  function value()
    depth = depth + 1
    if depth > 128 then bad("nested too deeply") end
    local v = parse()
    depth = depth - 1
    return v
  end

  function parse()
    ws()
    local c = byte(s, i)
    if c == 123 then -- {
      local o = {}
      i = i + 1
      ws()
      if byte(s, i) == 125 then i = i + 1 return o end
      local keys = nil
      if order then
        keys = {}
        order[o] = keys
      end
      while true do
        ws()
        if byte(s, i) ~= 34 then bad("a key was expected") end
        local k = str()
        ws()
        if byte(s, i) ~= 58 then bad("':' was expected") end
        i = i + 1
        if exact and o[k] ~= nil then bad("repeated key") end
        local v = value()
        if v == nil and exact then v = M.null end
        if keys and o[k] == nil then keys[#keys + 1] = k end
        o[k] = v
        ws()
        local d = byte(s, i)
        i = i + 1
        if d == 125 then return o end
        if d ~= 44 then i = i - 1 bad("',' or '}' was expected") end
      end
    elseif c == 91 then -- [
      if ints then
        local list = integers()
        if list then return list end
      end
      local a = {}
      if exact then setmetatable(a, M.arrayMeta) end
      local n = 0
      i = i + 1
      ws()
      if byte(s, i) == 93 then i = i + 1 return a end
      while true do
        n = n + 1
        local v = value()
        if v == nil then v = M.null end
        a[n] = v
        ws()
        local d = byte(s, i)
        i = i + 1
        if d == 93 then return a end
        if d ~= 44 then i = i - 1 bad("',' or ']' was expected") end
      end
    elseif c == 34 then
      return str()
    elseif sub(s, i, i + 3) == "true" then i = i + 4 return true
    elseif sub(s, i, i + 4) == "false" then i = i + 5 return false
    elseif sub(s, i, i + 3) == "null" then i = i + 4 return nil
    elseif c == 45 or (c and c >= 48 and c <= 57) then
      return number()
    end
    bad("unexpected character")
  end

  local v = value()
  ws()
  if i <= #s then bad("trailing characters") end
  return v
end

--- Decodes JSON text a little at a time, for a text too large to read in one turn. It takes and refuses what
--- `decode` does with `ints`; arrays of integers and other single values are read whole.
--- @param s string The JSON text.
--- @param order table|nil Filled with each object's keys in the order they first appear.
--- @return function `step(units)` reads about `units` values and returns true and the value when the text is done,
--- else false. It raises a string error for text that is not valid JSON.
function M.steps(s, order)
  local i, done, root = 1, false, nil
  local stack, depth = {}, 0
  local long = nil -- a long list of integers being read: { body, at, list }
  local function bad() error("json: bad text at " .. i, 0) end
  local function ws() i = find(s, "[^ \t\r\n]", i) or (#s + 1) end

  local function finish(v)
    local top = stack[depth]
    if not top then
      root, done = v, true
      ws()
      if i <= #s then bad() end
      return
    end
    if top.array then
      top.n = top.n + 1
      if v == nil then v = M.null end
      top.t[top.n] = v
    else
      if order and top.t[top.key] == nil then
        local keys = order[top.t]
        keys[#keys + 1] = top.key
      end
      top.t[top.key] = v
      top.key = nil
    end
    top.comma = true
  end

  -- Where a string that starts at i ends.
  local function quoted()
    local j = i + 1
    while true do
      j = find(s, '["\\]', j)
      if not j then bad() end
      if byte(s, j) == 34 then return j end
      j = j + 2
    end
  end

  local function value()
    local c = byte(s, i)
    if c == 91 then
      local _, to = find(s, "^%[[%-%d,]+%]", i)
      local body = to and sub(s, i, to)
      if body and wellFormed(body) then
        i = to + 1
        if #body <= 4000 then return finish(addInts({}, body)) end
        long = { body = body, at = 1, list = {} }
        return
      end
    end
    if c == 91 or c == 123 then
      local top = { array = c == 91, t = {}, n = 0 }
      if order and not top.array then order[top.t] = {} end
      i = i + 1
      ws()
      if byte(s, i) == (top.array and 93 or 125) then
        i = i + 1
        return finish(top.t)
      end
      if depth >= 127 then bad() end
      depth = depth + 1
      stack[depth] = top
      return
    end
    local to
    if c == 34 then
      to = quoted()
    else
      local _, e = find(s, "^[%+%-%.%w]+", i)
      to = e or bad()
    end
    local v = M.decode(sub(s, i, to))
    i = to + 1
    finish(v)
  end

  return function(units)
    while units > 0 and not done do
      units = units - 1
      if long then
        -- A piece of it, cut after a comma. (gopher-lua's plain find fails when it starts past the end.)
        local cut = find(long.body, ",", math.min(long.at + 2000, #long.body), true) or #long.body
        addInts(long.list, sub(long.body, long.at, cut))
        long.at = cut + 1
        if cut == #long.body then
          local list = long.list
          long = nil
          finish(list)
        end
        return false
      end
      ws()
      local top = stack[depth]
      if top and top.comma then
        local c = byte(s, i)
        i = i + 1
        if c == (top.array and 93 or 125) then
          stack[depth] = nil
          depth = depth - 1
          finish(top.t)
        elseif c == 44 then
          top.comma = false
        else
          bad()
        end
      elseif top and not top.array and top.key == nil then
        if byte(s, i) ~= 34 then bad() end
        local to = quoted()
        top.key = M.decode(sub(s, i, to))
        i = to + 1
        ws()
        if byte(s, i) ~= 58 then bad() end
        i = i + 1
      else
        value()
      end
    end
    return done, root
  end
end

local OUT = { ['"'] = '\\"', ["\\"] = "\\\\", ["\b"] = "\\b", ["\t"] = "\\t", ["\n"] = "\\n", ["\f"] = "\\f", ["\r"] = "\\r" }

local function quote(s)
  return '"' .. (s:gsub('[%z\1-\31"\\]', function(c) return OUT[c] or string.format("\\u%04x", string.byte(c)) end)) .. '"'
end

-- The UTF-16 code units of a UTF-8 string, as a comparable byte string (RFC 8785 key order).
local function utf16(s)
  local out, i, n = {}, 1, #s
  local function unit(u) out[#out + 1] = string.char(math.floor(u / 256), u % 256) end
  while i <= n do
    local c = byte(s, i)
    local cp, len = c, 1
    if c >= 240 then cp, len = c % 8, 4 elseif c >= 224 then cp, len = c % 16, 3 elseif c >= 192 then cp, len = c % 32, 2 end
    for k = 1, len - 1 do cp = cp * 64 + (byte(s, i + k) or 0) % 64 end
    if cp >= 0x10000 then
      cp = cp - 0x10000
      unit(0xD800 + math.floor(cp / 1024))
      unit(0xDC00 + cp % 1024)
    else
      unit(cp)
    end
    i = i + len
  end
  return concatAll(out)
end

-- Byte order, independent of the locale that Lua's own string comparison uses.
local function bytesLess(a, b)
  for i = 1, math.min(#a, #b) do
    local x, y = byte(a, i), byte(b, i)
    if x ~= y then return x < y end
  end
  return #a < #b
end

--- Encodes a value in the canonical form of RFC 8785, for integers only.
--- @param v any A table, string, integer, boolean or `json.null`.
--- @return string The JSON text.
--- @raise A string error for a value that is not an integer, or of another type.
--- @usage local text = cairn.json.encode({ b = 1, a = cairn.json.array() }) -- {"a":[],"b":1}
function M.encode(v)
  local t = type(v)
  if v == M.null or v == nil then return "null" end
  if t == "boolean" then return v and "true" or "false" end
  if t == "string" then return quote(v) end
  if t == "number" then
    if v ~= math.floor(v) or v > 9007199254740992 or v < -9007199254740992 then error("json: not a safe integer", 0) end
    return string.format("%.0f", v)
  end
  if t ~= "table" then error("json: cannot encode a " .. t, 0) end
  local out = {}
  if M.isArray(v) then
    for i = 1, #v do out[i] = (i > 1 and "," or "") .. M.encode(v[i]) end
    return "[" .. concatAll(out) .. "]"
  end
  local keys, order = {}, {}
  for k in pairs(v) do
    keys[#keys + 1] = k
    order[k] = utf16(k)
  end
  table.sort(keys, function(a, b) return bytesLess(order[a], order[b]) end)
  for i, k in ipairs(keys) do out[i] = (i > 1 and "," or "") .. quote(k) .. ":" .. M.encode(v[k]) end
  return "{" .. concatAll(out) .. "}"
end

return M
