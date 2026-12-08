-- SPDX-License-Identifier: GPL-3.0-or-later
-- text: upper and lower case of UTF-8 text, beyond ASCII: Latin, Greek, Cyrillic, Armenian and full-width
-- letters; other letters are left as they are (GMCP+ 3.2.2 requires ASCII only). It never uses `string.upper`
-- on bytes above ASCII, which a C locale may corrupt. Pure Lua 5.1.

local M = {}

local byte, char, floor = string.byte, string.char, math.floor

local UP, DOWN = {}, {}
local function pair(u, l)
  UP[l] = u
  DOWN[u] = l
end
for c = 65, 90 do pair(c, c + 32) end
for c = 0xC0, 0xDE do
  if c ~= 0xD7 then pair(c, c + 32) end
end
-- Latin Extended-A and the paired blocks: an upper-case letter followed by its lower-case one.
local function run(first, last)
  for c = first, last, 2 do pair(c, c + 1) end
end
run(0x100, 0x12F); run(0x132, 0x137); run(0x139, 0x148); run(0x14A, 0x177); run(0x179, 0x17E)
pair(0x178, 0xFF)
UP[0x131] = 73
DOWN[0x130] = 105
for c = 0x391, 0x3AB do
  if c ~= 0x3A2 then pair(c, c + 32) end
end
pair(0x386, 0x3AC); pair(0x388, 0x3AD); pair(0x389, 0x3AE); pair(0x38A, 0x3AF)
pair(0x38C, 0x3CC); pair(0x38E, 0x3CD); pair(0x38F, 0x3CE)
UP[0x3C2] = 0x3A3
for c = 0x400, 0x40F do pair(c, c + 80) end
for c = 0x410, 0x42F do pair(c, c + 32) end
run(0x460, 0x481); run(0x48A, 0x4BF); run(0x4C1, 0x4CE); run(0x4D0, 0x52F)
for c = 0x531, 0x556 do pair(c, c + 48) end
run(0x1E00, 0x1E95); run(0x1EA0, 0x1EFF)
for c = 0xFF21, 0xFF3A do pair(c, c + 32) end

local function encode(cp)
  if cp < 0x80 then return char(cp) end
  if cp < 0x800 then return char(0xC0 + floor(cp / 64), 0x80 + cp % 64) end
  return char(0xE0 + floor(cp / 4096), 0x80 + floor(cp / 64) % 64, 0x80 + cp % 64)
end

-- Converts the ASCII letters and the two- and three-byte letters of `map`. Bytes that are not part of such a
-- sequence are kept as they are, so text that is not UTF-8 passes through.
local function convert(s, map, special)
  if not s:find("[\128-\255]") then
    return (s:gsub("%a", function(c)
      local cp = map[byte(c)]
      return cp and char(cp) or c
    end))
  end
  return (s:gsub("[%z\1-\127\194-\244][\128-\191]*", function(seq)
    local a, b, c = byte(seq, 1, 3)
    local cp
    if #seq == 1 then cp = a
    elseif #seq == 2 and a >= 194 and a < 224 then cp = (a - 192) * 64 + b - 128
    elseif #seq == 3 and a >= 224 and a < 240 then cp = (a - 224) * 4096 + (b - 128) * 64 + c - 128
    else return seq end
    if special[cp] then return special[cp] end
    local to = map[cp]
    return to and encode(to) or seq
  end))
end

local function with(map, special)
  return function(s) return convert(tostring(s), map, special) end
end

--- @internal The text in upper case. `ß` becomes `SS`, as in cairn-js.
M.upper = with(UP, { [0xDF] = "SS" })
--- @internal The text in lower case.
M.lower = with(DOWN, {})

return M
