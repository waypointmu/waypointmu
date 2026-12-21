-- SPDX-License-Identifier: GPL-3.0-or-later
-- m3b: reads the 3D model container (<name>.m3b, gmcpkg mud3de/M3B.md): the recipe, baked views, a thumbnail, maps.
--
-- Self-contained, plain Lua 5.1: it needs no other part of cairn and no bit library. It draws nothing. A client
-- without 3D asks for the view nearest a heading and elevation and gives its art to mudart; with no view it
-- shows `alt` and the thumbnail. The recipe is returned as it is, for a client that can draw it.
--
-- What it checks: the header, the manifest's CRC-32, every section's bounds, codec and size, the limits. What
-- it does not check unless asked (`verify = true`): the SHA-256 of the file and of each section. Plain Lua has no
-- fast bit operations, so hashing costs seconds for a large file; a host that installed the file from a signed
-- package has checked it already. Every refusal is an error string starting "m3b: ".
-- The format grows by minor versions and features (M3B.md, "Versions"): a manifest of any minor is read, unknown
-- fields are ignored, an unknown optional section is skipped, and an unknown required feature, flag or section
-- is refused by name. `plan` chooses how to draw a file from the header and manifest alone; `mesh` decodes the
-- baked polygons of a client with no engine.

local M = {}

M.VERSION = 1
--- The renderer interface version this library implements (m3b.RenderAPI in Go).
M.RENDER_API = 1
--- Limits, as the reference reader's.
M.MAX_BYTES, M.MAX_MANIFEST, M.MAX_SECTIONS, M.MAX_SECTION = 16 * 1048576, 256 * 1024, 256, 8 * 1048576
M.MAX_VIEWS, M.MAX_MAPS = 64, 64

local HEADER = 20 -- magic 8, version 2, flags 2, manifest length 4, manifest CRC-32 4
local MAGIC = "\137M3E\r\n\26\n"

local floor, byte, char, sub = math.floor, string.byte, string.char, string.sub
local unpack = table.unpack or unpack

local function fail(why) error("m3b: " .. why, 0) end

-- 32-bit logic -----------------------------------------------------------------------------------------------
-- Native operators or a library when there are some; else tables of 8-bit results.

local xor32, and32

do
  local native
  local lib = rawget(_G, "bit32")
  if lib and lib.bxor then
    native = { function(a, b) return lib.bxor(a, b) end, function(a, b) return lib.band(a, b) end }
  else
    local ok, bit = pcall(require, "bit")
    if ok and type(bit) == "table" and bit.bxor then
      native = {
        function(a, b) return bit.bxor(a, b) % 4294967296 end,
        function(a, b) return bit.band(a, b) % 4294967296 end,
      }
    end
  end
  if native then
    xor32, and32 = native[1], native[2]
  else
    local X, A
    local function build()
      X, A = {}, {}
      local nx, na = {}, {}
      for a = 0, 15 do
        for b = 0, 15 do
          local x, n, p, aa, bb = 0, 0, 1, a, b
          for _ = 1, 4 do
            local ba, bb2 = aa % 2, bb % 2
            if ba ~= bb2 then x = x + p end
            if ba == 1 and bb2 == 1 then n = n + p end
            aa, bb, p = (aa - ba) / 2, (bb - bb2) / 2, p * 2
          end
          nx[a * 16 + b], na[a * 16 + b] = x, n
        end
      end
      for a = 0, 255 do
        local ah, al = floor(a / 16), a % 16
        for b = 0, 255 do
          local bh, bl = floor(b / 16), b % 16
          X[a * 256 + b] = nx[ah * 16 + bh] * 16 + nx[al * 16 + bl]
          A[a * 256 + b] = na[ah * 16 + bh] * 16 + na[al * 16 + bl]
        end
      end
    end
    local function op(T)
      return function(a, b)
        if not X then build() end
        local t = T == "x" and X or A
        local a0, b0 = a % 256, b % 256
        a, b = (a - a0) / 256, (b - b0) / 256
        local a1, b1 = a % 256, b % 256
        a, b = (a - a1) / 256, (b - b1) / 256
        local a2, b2 = a % 256, b % 256
        local a3, b3 = (a - a2) / 256, (b - b2) / 256
        return t[a0 * 256 + b0] + 256 * t[a1 * 256 + b1] + 65536 * t[a2 * 256 + b2] + 16777216 * t[a3 * 256 + b3]
      end
    end
    xor32, and32 = op("x"), op("a")
  end
end

-- CRC-32 (IEEE) ---------------------------------------------------------------------------------------------
local crcTable
local function crc32(s)
  if not crcTable then
    crcTable = {}
    for i = 0, 255 do
      local c = i
      for _ = 1, 8 do
        if c % 2 == 1 then c = xor32(floor(c / 2), 0xEDB88320) else c = floor(c / 2) end
      end
      crcTable[i] = c
    end
  end
  local crc = 0xFFFFFFFF
  for i = 1, #s do
    crc = xor32(crcTable[xor32(crc % 256, byte(s, i))], floor(crc / 256))
  end
  return xor32(crc, 0xFFFFFFFF)
end
M.crc32 = crc32

-- SHA-256 -------------------------------------------------------------------------------------------------
local K = {
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
}

local function rotr(x, n) return floor(x / 2 ^ n) + (x % 2 ^ n) * 2 ^ (32 - n) end

--- The SHA-256 of a string as 64 lower-case hex digits.
function M.sha256(s)
  local h = { 0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19 }
  local n = #s
  local pad = "\128" .. string.rep("\0", (55 - n) % 64)
  local bits = n * 8
  local len = {}
  for i = 8, 1, -1 do len[i] = char(bits % 256); bits = floor(bits / 256) end
  s = s .. pad .. table.concat(len)
  local w = {}
  for blk = 1, #s, 64 do
    for i = 0, 15 do
      local a, b, c, d = byte(s, blk + 4 * i, blk + 4 * i + 3)
      w[i] = ((a * 256 + b) * 256 + c) * 256 + d
    end
    for i = 16, 63 do
      local x, y = w[i - 15], w[i - 2]
      local s0 = xor32(xor32(rotr(x, 7), rotr(x, 18)), floor(x / 8))
      local s1 = xor32(xor32(rotr(y, 17), rotr(y, 19)), floor(y / 1024))
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) % 4294967296
    end
    local a, b, c, d, e, f, g, hh = h[1], h[2], h[3], h[4], h[5], h[6], h[7], h[8]
    for i = 0, 63 do
      local S1 = xor32(xor32(rotr(e, 6), rotr(e, 11)), rotr(e, 25))
      local ch = xor32(g, and32(e, xor32(f, g)))
      local t1 = (hh + S1 + ch + K[i + 1] + w[i]) % 4294967296
      local S0 = xor32(xor32(rotr(a, 2), rotr(a, 13)), rotr(a, 22))
      local maj = xor32(and32(a, b), and32(c, xor32(a, b)))
      local t2 = (S0 + maj) % 4294967296
      hh, g, f, e, d, c, b, a = g, f, e, (d + t1) % 4294967296, c, b, a, (t1 + t2) % 4294967296
    end
    h[1], h[2], h[3], h[4] = (h[1] + a) % 4294967296, (h[2] + b) % 4294967296, (h[3] + c) % 4294967296, (h[4] + d) % 4294967296
    h[5], h[6], h[7], h[8] = (h[5] + e) % 4294967296, (h[6] + f) % 4294967296, (h[7] + g) % 4294967296, (h[8] + hh) % 4294967296
  end
  local out = {}
  for i = 1, 8 do out[i] = string.format("%08x", h[i]) end
  return table.concat(out)
end

-- inflate (RFC 1950 and 1951) -------------------------------------------------------------------------------
local P2 = {}
for i = 0, 32 do P2[i] = 2 ^ i end

local LBASE = { 3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 15, 17, 19, 23, 27, 31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258 }
local LEXT = { 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0 }
local DBASE = { 1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577 }
local DEXT = { 0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13 }
local ORDER = { 16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15 }

local function bits(st, n)
  local v, c = st.buf, st.cnt
  while c < n do
    local b = byte(st.s, st.pos)
    if not b then fail("a compressed section ends too soon") end
    st.pos = st.pos + 1
    v = v + b * P2[c]
    c = c + 8
  end
  local m = P2[n]
  local r = v % m
  st.buf, st.cnt = (v - r) / m, c - n
  return r
end

-- A canonical Huffman code from the lengths of its symbols (puff's way).
local function huffman(lengths, n)
  local count, offs, symbol = {}, {}, {}
  for l = 0, 15 do count[l] = 0 end
  for i = 0, n - 1 do count[lengths[i]] = count[lengths[i]] + 1 end
  local left = 1
  for l = 1, 15 do
    left = left * 2 - count[l]
    if left < 0 then fail("a compressed section has a bad code") end
  end
  offs[1] = 0
  for l = 1, 14 do offs[l + 1] = offs[l] + count[l] end
  for i = 0, n - 1 do
    local l = lengths[i]
    if l ~= 0 then symbol[offs[l]] = i; offs[l] = offs[l] + 1 end
  end
  return { count = count, symbol = symbol }
end

local function decode(st, h)
  local code, first, index = 0, 0, 0
  for l = 1, 15 do
    code = code + bits(st, 1)
    local count = h.count[l]
    if code - count < first then return h.symbol[index + (code - first)] end
    index, first = index + count, (first + count) * 2
    code = code * 2
  end
  fail("a compressed section has a bad code")
end

local fixedL, fixedD
local function fixed()
  if not fixedL then
    local l = {}
    for i = 0, 143 do l[i] = 8 end
    for i = 144, 255 do l[i] = 9 end
    for i = 256, 279 do l[i] = 7 end
    for i = 280, 287 do l[i] = 8 end
    fixedL = huffman(l, 288)
    local d = {}
    for i = 0, 29 do d[i] = 5 end
    fixedD = huffman(d, 30)
  end
  return fixedL, fixedD
end

local function codes(st, out, lc, dc, max)
  local n = #out
  while true do
    local sym = decode(st, lc)
    if sym < 256 then
      n = n + 1
      if n > max then fail("a compressed section is longer than it says") end
      out[n] = sym
    elseif sym == 256 then
      return
    else
      sym = sym - 257
      if sym > 28 then fail("a compressed section has a bad length") end
      local len = LBASE[sym + 1] + bits(st, LEXT[sym + 1])
      local ds = decode(st, dc)
      if ds > 29 then fail("a compressed section has a bad distance") end
      local dist = DBASE[ds + 1] + bits(st, DEXT[ds + 1])
      if dist > n then fail("a compressed section reaches back too far") end
      if n + len > max then fail("a compressed section is longer than it says") end
      for i = 1, len do out[n + i] = out[n + i - dist] end
      n = n + len
    end
  end
end

--- Inflates zlib data. `max` is the size it may not pass. Raises "m3b: ..." for bad data.
function M.inflate(s, max)
  max = max or M.MAX_SECTION
  local b1, b2 = byte(s, 1, 2)
  if not b2 or b1 % 16 ~= 8 or (b1 * 256 + b2) % 31 ~= 0 or b2 >= 32 and floor(b2 / 32) % 2 == 1 then
    fail("a compressed section is not zlib data")
  end
  local st, out = { s = s, pos = 3, buf = 0, cnt = 0 }, {}
  repeat
    local last, kind = bits(st, 1), bits(st, 2)
    if kind == 0 then
      st.buf, st.cnt = 0, 0
      local a, b, c, d = byte(s, st.pos, st.pos + 3)
      if not d or a + b * 256 ~= 65535 - (c + d * 256) then fail("a compressed section has a bad stored block") end
      local len = a + b * 256
      st.pos = st.pos + 4
      if st.pos + len - 1 > #s then fail("a compressed section ends too soon") end
      if #out + len > max then fail("a compressed section is longer than it says") end
      local n = #out
      for i = 1, len do out[n + i] = byte(s, st.pos + i - 1) end
      st.pos = st.pos + len
    elseif kind == 1 then
      local lc, dc = fixed()
      codes(st, out, lc, dc, max)
    elseif kind == 2 then
      local nlen, ndist, ncode = bits(st, 5) + 257, bits(st, 5) + 1, bits(st, 4) + 4
      if nlen > 286 or ndist > 30 then fail("a compressed section has a bad table") end
      local lengths = {}
      for i = 0, 18 do lengths[i] = 0 end
      for i = 1, ncode do lengths[ORDER[i]] = bits(st, 3) end
      local lencode = huffman(lengths, 19)
      local index = 0
      lengths = {}
      while index < nlen + ndist do
        local sym = decode(st, lencode)
        if sym < 16 then
          lengths[index] = sym
          index = index + 1
        else
          local len, rep = 0, 0
          if sym == 16 then
            if index == 0 then fail("a compressed section has a bad table") end
            len, rep = lengths[index - 1], 3 + bits(st, 2)
          elseif sym == 17 then
            rep = 3 + bits(st, 3)
          else
            rep = 11 + bits(st, 7)
          end
          if index + rep > nlen + ndist then fail("a compressed section has a bad table") end
          for _ = 1, rep do lengths[index] = len; index = index + 1 end
        end
      end
      if lengths[256] == 0 then fail("a compressed section has a bad table") end
      local ll, dl = {}, {}
      for i = 0, nlen - 1 do ll[i] = lengths[i] end
      for i = 0, ndist - 1 do dl[i] = lengths[nlen + i] end
      codes(st, out, huffman(ll, nlen), huffman(dl, ndist), max)
    else
      fail("a compressed section has a bad block")
    end
  until last == 1
  local parts = {}
  for i = 1, #out, 4096 do parts[#parts + 1] = char(unpack(out, i, math.min(i + 4095, #out))) end
  return table.concat(parts)
end

-- The container -----------------------------------------------------------------------------------------------
local function u16(s, i) local a, b = byte(s, i, i + 1); return a + b * 256 end
local function u32(s, i) local a, b, c, d = byte(s, i, i + 3); return ((d * 256 + c) * 256 + b) * 256 + a end
local function q(v) return string.format("%q", tostring(v)) end

local File = {}
File.__index = File

--- True when `s` starts as a .m3b does.
function M.is_container(s) return type(s) == "string" and sub(s, 1, 8) == MAGIC end

-- Features (M3B.md, Versions): the registry, and which of them this reader implements.
local FEATURES = {
  ["recipe.mud3de.v1"] = "1.0", ["views.mudart.v1"] = "1.0", ["section.thumbnail"] = "1.0", ["maps.webp"] = "1.0",
  ["planet.recipe"] = "1.0", ["star.recipe"] = "1.0", ["bake.shades"] = "1.0", ["mesh.baked"] = "1.0",
  ["sdf"] = "planned", ["lod-streaming"] = "planned", ["compressed.zstd"] = "planned",
}
M.FEATURES = FEATURES
local MAX_NAMES, MAX_NAME, MAX_RENDER, MAX_MESHES, MAX_GLOWS = 64, 80, 16, 4, 256
local MESH_ENCODING = "quant16-v1"
local KINDS = { recipe = true, view = true, thumbnail = true, map = true, mesh = true }

--- True when this code implements the feature (a name without "@since").
function M.understands(name)
  local since = FEATURES[name]
  return since ~= nil and since ~= "planned"
end

local FLAG_NAMES = { [1] = "body-zstd", [2] = "encrypted" }
local function flagNames(mask)
  local out, rest = {}, mask
  for _, bit in ipairs({ 1, 2 }) do
    if floor(rest / bit) % 2 == 1 then out[#out + 1] = FLAG_NAMES[bit]; rest = rest - bit end
  end
  if rest ~= 0 then out[#out + 1] = "not defined" end
  return string.format("%#06x (%s)", mask, table.concat(out, ", "))
end

local function splitFeature(e)
  local name, since = e:match("^([^@]*)@?(.*)$")
  return name, since
end

local function checkFeatures(man, understands)
  for _, kind in ipairs({ "requires", "optional" }) do
    local list = man[kind]
    if list ~= nil and type(list) ~= "table" then fail(kind .. " is not a list") end
    list = list or {}
    if #list > MAX_NAMES then fail(#list .. " names in " .. kind .. "; the limit is " .. MAX_NAMES) end
    for _, e in ipairs(list) do
      if type(e) ~= "string" or splitFeature(e) == "" or #e > MAX_NAME then fail("a feature in " .. kind .. " is " .. q(e)) end
    end
  end
  for _, e in ipairs(man.requires or {}) do
    local name, since = splitFeature(e)
    if not understands(name) then
      local reg = FEATURES[name]
      if reg == "planned" then
        fail("needs feature " .. q(name) .. " (reserved for a later version of the format; no reader has it yet)")
      elseif reg then
        fail("needs feature " .. q(name) .. " (added in m3b " .. reg .. ")")
      elseif since ~= "" then
        fail("needs feature " .. q(name) .. " (added in m3b " .. since .. ")")
      end
      fail("needs feature " .. q(name) .. " (from a newer version of the format)")
    end
  end
  local n = 0
  for k, h in pairs(man.render or {}) do
    n = n + 1
    if k == "" or #k > MAX_NAME or type(h) ~= "table" or type(h.api) ~= "number" or h.api < 0 then fail("the render hint " .. q(k) .. " is not right") end
  end
  if n > MAX_RENDER then fail(n .. " techniques in render; the limit is " .. MAX_RENDER) end
end

-- Reads the fixed header and the manifest at the start of `s`. Returns the manifest and its length.
local function header(s, opts, whole)
  if type(s) ~= "string" or #s < HEADER or sub(s, 1, 8) ~= MAGIC then fail("not a .m3b file") end
  local version, flags = u16(s, 9), u16(s, 11)
  if version ~= M.VERSION then
    fail("container version " .. version .. "; this reader knows version " .. M.VERSION ..
      " (a different major version changes the layout: use a reader written for it)")
  end
  local need = flags % 256 -- the low byte is required; the high byte is advisory and ignored
  if need ~= 0 then fail("needs header flag " .. flagNames(need)) end
  local mlen = u32(s, 13)
  if mlen <= 0 or mlen > M.MAX_MANIFEST or (whole and HEADER + mlen + 32 > #s) then fail("the manifest is " .. mlen .. " bytes") end
  if HEADER + mlen > #s then fail("the file ends inside the manifest") end
  return flags, mlen
end

local function manifestOf(s, mlen, opts)
  local mb = sub(s, HEADER + 1, HEADER + mlen)
  if u32(s, 17) ~= crc32(mb) then fail("the manifest is damaged") end
  local decodeJSON = opts.decode
  if not decodeJSON then
    local ok, json = pcall(require, "json")
    if not ok then fail("no JSON reader was given") end
    decodeJSON = json.decode
  end
  local ok, man = pcall(decodeJSON, mb)
  if not ok or type(man) ~= "table" then fail("the manifest is not JSON") end
  if man.format ~= "m3b" or man.version ~= M.VERSION then
    fail("the manifest says " .. q(man.format) .. " version " .. tostring(man.version))
  end
  return man, decodeJSON
end

local function hex(s) return (s:gsub(".", function(c) return string.format("%02x", byte(c)) end)) end

--- Reads a container.
--- @param s string The file's bytes.
--- @param opts table|nil `decode` (reads JSON text; default cairn's json.lua), `verify` (check the SHA-256 of the
---   file now and of each section when opened; slow in plain Lua), `understands` (function(name) for features).
--- @return table The file. @raise A string starting "m3b: " for anything that is not a good .m3b.
function M.parse(s, opts)
  opts = opts or {}
  if type(s) ~= "string" then fail("not a .m3b file") end
  if #s > M.MAX_BYTES then fail("the file is " .. #s .. " bytes; the limit is " .. M.MAX_BYTES) end
  if #s < HEADER + 32 or sub(s, 1, 8) ~= MAGIC then fail("not a .m3b file") end
  local flags, mlen = header(s, opts, true)
  if opts.verify and M.sha256(sub(s, 1, #s - 32)) ~= hex(sub(s, #s - 31)) then
    fail("the file is damaged (its hash does not match)")
  end
  local man, decodeJSON = manifestOf(s, mlen, opts)
  if type(man.minor) == "number" and man.minor < 0 then fail("minor version " .. man.minor) end
  checkFeatures(man, opts.understands or M.understands)
  local list = man.sections
  if type(list) ~= "table" or #list == 0 or #list > M.MAX_SECTIONS then
    fail((type(list) == "table" and #list or 0) .. " sections")
  end
  local blob = #s - 32 - HEADER - mlen
  local skipped = {}
  local recipes, newer, views, maps, meshes = 0, 0, 0, 0, 0
  for i, sec in ipairs(list) do
    local n = i - 1 -- the reference counts sections from 0 in its messages
    if type(sec) ~= "table" or type(sec.offset) ~= "number" or type(sec.length) ~= "number" or sec.offset < 0 or sec.length < 0 then
      fail("section " .. n .. " is not described")
    end
    if sec.offset + sec.length > blob then
      fail("section " .. n .. " (" .. tostring(sec.kind) .. " " .. q(sec.name) .. ") reaches past the end of the file")
    end
    if (sec.raw or 0) > M.MAX_SECTION then fail("section " .. n .. " is " .. sec.raw .. " bytes; the limit is " .. M.MAX_SECTION) end
    local ver = sec.version or 1
    local why
    if not KINDS[sec.kind] then
      why = "kind " .. q(sec.kind)
    elseif ver > 1 then
      why = sec.kind .. " version " .. ver
    elseif sec.kind == "mesh" and (type(sec.mesh) ~= "table" or sec.mesh.encoding ~= MESH_ENCODING) then
      why = "mesh encoding " .. q(type(sec.mesh) == "table" and sec.mesh.encoding or "")
    elseif ver < 0 then
      fail("section " .. n .. " has version " .. ver)
    elseif sec.codec ~= nil and sec.codec ~= "" and sec.codec ~= "zlib" then
      why = "codec " .. q(sec.codec)
    end
    if why then
      if not sec.optional then fail("needs section " .. why .. " (section " .. n .. ", " .. q(sec.name) .. ")") end
      skipped[i] = why
      if sec.kind == "recipe" then newer = newer + 1 end
    elseif sec.kind == "recipe" then recipes = recipes + 1
    elseif sec.kind == "view" then
      views = views + 1
      -- an angle of 0 may be left out of the manifest
      if sec.heading == nil then sec.heading = 0 end
      if sec.elevation == nil then sec.elevation = 0 end
      if type(sec.heading) ~= "number" or type(sec.elevation) ~= "number" then fail("view " .. q(sec.name) .. " has no angle") end
    elseif sec.kind == "map" then maps = maps + 1
    elseif sec.kind == "mesh" then
      meshes = meshes + 1
      local lv = sec.mesh.level or 0
      if lv < 0 or lv > 3 then fail("mesh " .. q(sec.name) .. " is of level " .. lv) end
    end
  end
  if meshes > MAX_MESHES then fail(meshes .. " meshes; the limit is " .. MAX_MESHES) end
  -- a file holds one recipe; it may hold none when it holds a mesh, for a client that never draws from the recipe
  if recipes > 1 or (recipes + newer == 0 and meshes == 0) then fail("a file holds one recipe, not " .. recipes) end
  if views > M.MAX_VIEWS or maps > M.MAX_MAPS then fail(views .. " views and " .. maps .. " maps") end
  return setmetatable({ manifest = man, size = #s, flags = flags, verify = opts.verify and true or false,
    decodeJSON = decodeJSON, skipped = skipped, _data = sub(s, HEADER + mlen + 1, #s - 32) }, File)
end

local function find(self, kind, name)
  for i, sec in ipairs(self.manifest.sections) do
    if not self.skipped[i] and sec.kind == kind and (name == nil or name == "" or sec.name == name) then return i end
  end
end

--- Sections this reader does not understand and passed over: a table of section number (from 1) to the reason.
function File:skipped_sections()
  local out = {}
  for i, why in pairs(self.skipped) do out[i] = why end
  return out
end

--- Opens section i (counted from 1): its bytes, decompressed.
function File:open(i)
  local sec = self.manifest.sections[i]
  if not sec then fail("no section " .. tostring(i)) end
  if self.skipped[i] then fail("section " .. (i - 1) .. " is not understood by this reader (" .. self.skipped[i] .. ")") end
  local raw = sub(self._data, sec.offset + 1, sec.offset + sec.length)
  local out = raw
  if sec.codec == "zlib" then out = M.inflate(raw, sec.raw or M.MAX_SECTION) end
  if sec.raw and #out ~= sec.raw then fail("section " .. (i - 1) .. " is " .. #out .. " bytes, not the " .. sec.raw .. " it says") end
  if self.verify and sec.sha256 and M.sha256(out) ~= sec.sha256 then
    fail("section " .. (i - 1) .. " (" .. tostring(sec.kind) .. " " .. q(sec.name) .. ") is damaged")
  end
  return out
end

--- The recipe (.mud3de text), for a client that can draw it. Raises when the file has none this reader understands.
function File:recipe()
  local i = find(self, "recipe")
  if not i then fail("the recipe is in a form this reader does not understand") end
  return self:open(i)
end

--- The thumbnail PNG's bytes, or nil.
function File:thumbnail()
  local i = find(self, "thumbnail")
  return i and self:open(i) or nil
end

--- The baked views, in the file's order: tables of name, heading, elevation, palette, width, height, locked, index.
function File:views()
  local out = {}
  for i, sec in ipairs(self.manifest.sections) do
    if not self.skipped[i] and sec.kind == "view" then
      out[#out + 1] = { name = sec.name, heading = sec.heading, elevation = sec.elevation, palette = sec.palette or "",
        width = sec.width, height = sec.height, locked = sec.locked and true or false, index = i }
    end
  end
  return out
end

--- The drawing of the view called `name`: its compiled art as a table (mudart.read takes it).
function File:view(name)
  local i = find(self, "view", name)
  if not i then fail("no view " .. q(name)) end
  local ok, doc = pcall(self.decodeJSON, self:open(i))
  if not ok then fail("view " .. q(name) .. " is not JSON") end
  return doc
end

--- The bytes of the map the recipe names by path.
function File:map(path)
  local i = find(self, "map", path)
  if not i then fail("no map " .. q(path)) end
  return self:open(i)
end

--- The view closest to a heading and elevation (degrees), preferring the palette asked for ("" is the model's own).
--- The first of equal ones wins. Returns nil when the file has no view.
function File:nearest(heading, elevation, palette)
  palette = palette or ""
  local best, bestd
  for _, v in ipairs(self:views()) do
    local d = math.abs(((v.heading - heading) % 360 + 180) % 360 - 180) -- the angular distance, 0 to 180
    local dist = math.sqrt(d * d + (v.elevation - elevation) ^ 2) + (v.palette == palette and 0 or 1000)
    if not bestd or dist < bestd then best, bestd = v, dist end
  end
  return best
end

-- The mesh -----------------------------------------------------------------------------------------------------
local function pad(n) return n + (4 - n % 4) % 4 end

local function decodeMesh(data, info, nslots, nzones, decodeJSON)
  if info.encoding ~= MESH_ENCODING then fail("mesh encoding " .. q(info.encoding) .. " is not known") end
  local v, t, bitsz = info.vertices, info.triangles, info.index_bits
  if type(v) ~= "number" or type(t) ~= "number" or v <= 0 or t <= 0 or v > 4194304 or t > 4194304 or (bitsz ~= 16 and bitsz ~= 32)
    or (bitsz == 16 and v > 65535) then
    fail("the mesh says " .. tostring(v) .. " vertices, " .. tostring(t) .. " triangles, " .. tostring(bitsz) .. "-bit indexes")
  end
  if #data < 4 then fail("the mesh is empty") end
  local hl = u32(data, 1)
  if hl < 2 or hl > #data - 4 then fail("the mesh's colour table is " .. hl .. " bytes") end
  local ok, head = pcall(decodeJSON, sub(data, 5, 4 + hl))
  if not ok or type(head) ~= "table" then fail("the mesh's colour table is not JSON") end
  local glows = head.glows or {}
  if #glows ~= (info.glows or 0) or #glows > MAX_GLOWS then fail("the mesh says " .. tostring(info.glows) .. " lights and holds " .. #glows) end
  for _, g in ipairs(glows) do
    if type(g.zone) ~= "number" or g.zone < -1 or g.zone >= nzones then fail("a light is in zone " .. tostring(g.zone) .. "; the file has " .. nzones) end
  end
  local off = pad(4 + hl)
  local need = off + pad(6 * v) + pad(v) + pad(v)
  if info.normals then need = need + pad(3 * v) end
  need = need + pad(t * 3 * bitsz / 8)
  if #data ~= need then fail("the mesh is " .. #data .. " bytes, not the " .. need .. " its counts make") end
  local b = info.bounds
  if type(b) ~= "table" or #b ~= 6 then fail("the mesh has no bounds") end
  local step = { (b[4] - b[1]) / 65535, (b[5] - b[2]) / 65535, (b[6] - b[3]) / 65535 }
  local m = { info = info, vertices = v, triangles = t, ramps = head.ramps or {}, colours = head.colours or {}, glows = glows }
  local pos = {}
  local o = off + 1
  for i = 0, 3 * v - 1 do
    local raw = u16(data, o + 2 * i)
    local qv = raw >= 32768 and raw - 65536 or raw
    local a = i % 3
    pos[i + 1] = b[a + 1] + (qv + 32768) * step[a + 1]
  end
  m.positions = pos
  off = off + pad(6 * v)
  local slot, zone = {}, {}
  for i = 1, v do
    slot[i] = byte(data, off + i)
    zone[i] = byte(data, off + pad(v) + i)
    if slot[i] >= nslots or zone[i] >= nzones then
      fail("vertex " .. (i - 1) .. " is in slot " .. slot[i] .. ", zone " .. zone[i] .. "; the file has " .. nslots .. " slots and " .. nzones .. " zones")
    end
  end
  m.slot, m.zone = slot, zone
  off = off + pad(v) + pad(v)
  if info.normals then
    local nrm = {}
    for i = 1, 3 * v do
      local x = byte(data, off + i)
      if x >= 128 then x = x - 256 end
      nrm[i] = x / 127
    end
    m.normals = nrm
    off = off + pad(3 * v)
  end
  local idx = {}
  for i = 0, 3 * t - 1 do
    local x = bitsz == 16 and u16(data, off + 1 + 2 * i) or u32(data, off + 1 + 4 * i)
    if x >= v then fail("triangle index " .. i .. " is " .. x .. "; the mesh has " .. v .. " vertices") end
    idx[i + 1] = x
  end
  m.indices = idx
  return m
end

--- The mesh sections this reader understands, in the file's order: tables of name, level, info (the descriptor), index.
function File:meshes()
  local out = {}
  for i, sec in ipairs(self.manifest.sections) do
    if not self.skipped[i] and sec.kind == "mesh" then
      out[#out + 1] = { name = sec.name, level = sec.mesh.level or 0, info = sec.mesh, index = i }
    end
  end
  return out
end

--- Reads the mesh of a level of detail (the lowest the file holds when `level` is negative or nil).
--- Returns nil when the file has none of that level. The result: info, vertices, triangles, positions (x, y, z for
--- each vertex, one flat array from 1), normals (same, or nil), slot and zone (one per vertex: the 0-based index into
--- the manifest's `slots` and `zones`), indices (three per triangle, 0-based vertex numbers), ramps, colours, glows.
function File:mesh(level)
  local best
  for _, m in ipairs(self:meshes()) do
    if level == nil or level < 0 then
      if not best or m.level < best.level then best = m end
    elseif m.level == level then
      best = m
      break
    end
  end
  if not best then return nil end
  local man = self.manifest
  return decodeMesh(self:open(best.index), best.info, #(man.slots or {}), #(man.zones or {}), self.decodeJSON)
end

--- Reads the file as a client would: every section and mesh, a stale mesh (made from another recipe than the file's),
--- and what the recipe names. Raises "m3b: ..." on the first fault. Returns true.
function File:check()
  local man = self.manifest
  for i = 1, #man.sections do
    if not self.skipped[i] then self:open(i) end
  end
  local recipe
  local ri = find(self, "recipe")
  if ri then recipe = man.sections[ri].sha256 end
  local levels = {}
  for _, m in ipairs(self:meshes()) do
    if levels[m.level] then fail("two meshes of level " .. m.level) end
    levels[m.level] = true
    if recipe and m.info.recipe_sha256 ~= recipe then
      fail("the mesh " .. q(m.name) .. " was made from a different recipe than the one in the file (it is stale: bake it again)")
    end
    local ok, err = pcall(decodeMesh, self:open(m.index), m.info, #(man.slots or {}), #(man.zones or {}), self.decodeJSON)
    if not ok then fail(tostring(err):gsub("^m3b: ", "") .. " (section " .. (m.index - 1) .. ", mesh " .. q(m.name) .. ")") end
  end
  if not ri then
    if next(levels) then return true end -- a file made of a mesh alone: nothing more to compare it with
    fail("the recipe is in a form this reader does not understand")
  end
  local ok, doc = pcall(self.decodeJSON, self:open(ri))
  if not ok or type(doc) ~= "table" then fail("the recipe is not JSON") end
  -- a planet's or star's recipe names its maps under planet.texture or star.texture
  local body = type(doc.planet) == "table" and doc.planet or type(doc.star) == "table" and doc.star or {}
  local tex = type(body.texture) == "table" and body.texture or {}
  for _, key in ipairs({ "albedo", "clouds", "lights", "height" }) do
    local name = tex[key]
    if type(name) == "string" and name ~= "" and not find(self, "map", name) then
      fail("the recipe names the map " .. q(name) .. " and the file does not hold it")
    end
  end
  if doc.name ~= man.name then fail("the manifest names " .. tostring(man.name) .. " and the recipe " .. tostring(doc.name)) end
  return true
end

-- Choosing how to draw (M3B.md, "Choosing how to draw") --------------------------------------------------------
-- The manifest's styles, or those worked out from its sections for a file that does not state them.
local function stylesOf(man, skipped)
  if type(man.styles) == "table" then return man.styles end
  local st = {}
  for i, sec in ipairs(man.sections or {}) do
    if not (skipped and skipped[i]) then
      local v = math.max(sec.version or 1, 1)
      if sec.kind == "recipe" then
        if not st.recipe or v > st.recipe.version then st.recipe = { version = v, maps = st.recipe and st.recipe.maps or 0 } end
      elseif sec.kind == "mesh" then
        st.mesh = st.mesh or { version = v, levels = {} }
        st.mesh.version = math.max(st.mesh.version, v)
        if sec.mesh then
          st.mesh.levels[#st.mesh.levels + 1] = sec.mesh.level or 0
          st.mesh.encoding = sec.mesh.encoding
        end
      elseif sec.kind == "view" then
        st.views = st.views or { version = v, count = 0 }
        st.views.version = math.max(st.views.version, v)
        st.views.count = st.views.count + 1
      elseif sec.kind == "thumbnail" then
        st.text = st.text or {}
        st.text.thumbnail = true
      elseif sec.kind == "map" then
        st.recipe = st.recipe or { version = 1, maps = 0 }
        st.recipe.maps = (st.recipe.maps or 0) + 1
      end
    end
  end
  if st.mesh then table.sort(st.mesh.levels) end
  if man.alt and man.alt ~= "" then st.text = st.text or {}; st.text.alt = true end
  return st
end

local TECH = { recipe = "3d", mesh = "mesh", views = "mudart" }

--- How a client draws a manifest. `caps` (what the client can do; false or absent is "cannot"): recipe3d,
--- recipe_level (0 to 3), mesh, mesh_level (0 without WebGL, up to 3 with), views, text, render_api (a table of
--- technique ("3d", "mesh", "mudart") to the renderer interface version it has; nil is the current one), understands
--- (function(name) of the features it knows; nil is this library's).
--- Returns the plan { kind, ways = { {style, version, level, count?} }, unusable = { {style, feature, since, why} } }
--- and, only when nothing at all can be shown, an error string (the plan still says why).
function M.plan_of(man, caps, skipped)
  caps = caps or {}
  local st = stylesOf(man, skipped)
  local p = { kind = man.kind, ways = {}, unusable = {} }
  local know = caps.understands or M.understands
  local minor = man.minor or 0
  local function api(tech)
    local have = M.RENDER_API
    if caps.render_api then have = caps.render_api[tech] or 0 end
    local need = M.RENDER_API
    if man.render and man.render[tech] then need = man.render[tech].api or 0 end
    return have, need
  end
  local unknown
  for _, e in ipairs(man.requires or {}) do
    local name, since = splitFeature(e)
    if not know(name) then
      local reg = FEATURES[name]
      if reg and reg ~= "planned" then since = "m3b " .. reg elseif since ~= "" then since = "m3b " .. since end
      unknown = { feature = name, since = since, why = "needs the feature " .. q(name) }
      break
    end
  end
  local function no(style, r) r.style = style; r.since = r.since or ""; p.unusable[#p.unusable + 1] = r end
  for _, style in ipairs({ "recipe", "mesh", "views" }) do
    local s = st[style]
    local can = ({ recipe = caps.recipe3d, mesh = caps.mesh, views = caps.views })[style]
    if s and can then
      local tech = TECH[style]
      local version = math.max(s.version or 1, 1)
      local have, need = api(tech)
      if unknown then
        no(style, { feature = unknown.feature, since = unknown.since, why = unknown.why })
      elseif version > 1 then
        no(style, { feature = style .. " version " .. version, why = "the " .. style .. " is in version " .. version .. "; this reader knows 1",
          since = "m3b 1." .. minor .. " or later" })
      elseif style == "mesh" and s.encoding and s.encoding ~= "" and s.encoding ~= MESH_ENCODING then
        no(style, { feature = "mesh encoding " .. s.encoding, why = "the mesh is stored as " .. q(s.encoding), since = "m3b 1." .. minor .. " or later" })
      elseif have < need then
        no(style, { feature = "renderer api " .. need .. " for " .. tech, since = "renderer api " .. need,
          why = "the file needs the " .. tech .. " renderer at api " .. need .. "; the client has " .. have })
      elseif style == "recipe" then
        p.ways[#p.ways + 1] = { style = style, version = version, level = math.min(math.max(caps.recipe_level or 0, 0), 3) }
      elseif style == "mesh" then
        if man.kind == "planet" or man.kind == "star" then
          no(style, { feature = "mesh of a " .. man.kind, why = "a " .. man.kind .. " has no polygons" })
        else
          local best = -1
          for _, l in ipairs(s.levels or {}) do
            if l <= (caps.mesh_level or 0) and l > best then best = l end
          end
          if best < 0 then
            local list = {}
            for _, l in ipairs(s.levels or {}) do list[#list + 1] = tostring(l) end
            no(style, { feature = "mesh of a level up to " .. (caps.mesh_level or 0),
              why = "the file holds mesh levels [" .. table.concat(list, " ") .. "]; the client draws up to level " .. (caps.mesh_level or 0) })
          else
            p.ways[#p.ways + 1] = { style = style, version = version, level = best }
          end
        end
      else
        p.ways[#p.ways + 1] = { style = style, version = version, level = 0, count = s.count or 0 }
      end
    end
  end
  if caps.text and st.text and (st.text.alt or st.text.thumbnail) then
    p.ways[#p.ways + 1] = { style = "text", version = 1, level = 0 }
  elseif caps.text then
    no("text", { feature = "alt text", why = "the file has no alt text and no thumbnail" })
  end
  if #p.ways == 0 then return p, "m3b: nothing in this file can be shown by this client" end
  return p
end

--- How a client draws this file (see `plan_of`).
function File:plan(caps) return M.plan_of(self.manifest, caps, self.skipped) end

--- The plan from the first `20 + manifest length` bytes of a file alone: it reads the header and the manifest,
--- checks the version, the flags and the manifest's checksum, and opens no section and checks no hash.
--- @param s string At least the fixed header and the whole manifest.
function M.plan_from_header(s, caps, opts)
  opts = opts or {}
  local _, mlen = header(s, opts, false)
  local man = manifestOf(s, mlen, opts)
  return M.plan_of(man, caps)
end

--- What the library's own backends can do on a platform with no native ABI: a baked mesh at level 0, baked views, text.
M.LIBRARY_CAPS = { recipe3d = false, mesh = true, mesh_level = 0, views = true, text = true }

--- Which backend would show this file, and how far it goes: { backend = "mesh" | "views" | "text", max_level, angles =
--- "any" | "baked" | "none", way = the first way of the plan } or nil when nothing can be shown. `caps` defaults to
--- M.LIBRARY_CAPS. (A host that offers the ABI reports backend "host" itself.)
function File:capabilities(caps)
  local p = self:plan(caps or M.LIBRARY_CAPS)
  local w = p.ways[1]
  if not w then return nil end
  if w.style == "recipe" then return { backend = "recipe", max_level = w.level, angles = "any", way = w } end
  if w.style == "mesh" then return { backend = "mesh", max_level = w.level, angles = "any", way = w } end
  if w.style == "views" then return { backend = "views", max_level = 0, angles = "baked", way = w } end
  return { backend = "text", max_level = 0, angles = "none", way = w }
end

--- What a client can show from this file: name, title, kind, alt, zones, palettes, counts, thumbnail.
function File:info()
  local m = self.manifest
  return { name = m.name, title = m.title, kind = m.kind, alt = m.alt, zones = m.zones or {}, palettes = m.palettes or {},
    slots = m.slots or {}, views = #self:views(), meshes = #self:meshes(), thumbnail = find(self, "thumbnail") ~= nil,
    size_m = m.size_m, view = m.view, minor = m.minor or 0 }
end

return M
