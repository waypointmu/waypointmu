-- SPDX-License-Identifier: GPL-3.0-or-later
-- mud3dmodel: reads a model (experimental; not part of any package standard) into flat arrays. Two forms of one
-- model: .mud3d (JSON, what a project edits) and .m3b (binary, what a package ships; gmcpkg's mud3d/FORMAT.md).
--
-- A model file is untrusted input. Everything in it is checked and bounded here, nothing in it is run, and the only
-- text from it that reaches a drawing is a colour that matched #rrggbb. The result is never written to again.
-- Pure: it needs cairn.json and the standard string and math libraries.

local json = require("cairn.json")

local M = {}

local byte, find, format = string.byte, string.find, string.format
local floor, sqrt, abs, max, min = math.floor, math.sqrt, math.abs, math.max, math.min

--- The largest model this reader takes.
M.LIMITS = {
  bytes = 1048576, vertices = 20000, normals = 12000, faces = 12000, corners = 100000, sides = 64,
  nodes = 24000, parts = 512, glows = 512, slots = 64, palettes = 16, name = 64,
}
local L = M.LIMITS

--- A content hash in steps, for a file read ahead of time.
--- @param s string The bytes.
--- @return function `step(units)` hashes about `units` blocks of 12 bytes; true and the hash when done.
function M.hashing(s)
  local a, b, n, i = 7, 11, #s, 1
  return function(units)
    local last = min(n, i + units * 12 - 1)
    while i <= last do
      local c1, c2, c3, c4, c5, c6, c7, c8, c9, c10, c11, c12 = byte(s, i, i + 11)
      local w = c1 * 65536 + (c2 or 0) * 256 + (c3 or 0)
      a, b = (a * 1000003 + w) % 2147483647, (b * 65599 + w) % 2147483629
      w = (c4 or 0) * 65536 + (c5 or 0) * 256 + (c6 or 0)
      a, b = (a * 1000003 + w) % 2147483647, (b * 65599 + w) % 2147483629
      w = (c7 or 0) * 65536 + (c8 or 0) * 256 + (c9 or 0)
      a, b = (a * 1000003 + w) % 2147483647, (b * 65599 + w) % 2147483629
      w = (c10 or 0) * 65536 + (c11 or 0) * 256 + (c12 or 0)
      a, b = (a * 1000003 + w) % 2147483647, (b * 65599 + w) % 2147483629
      i = i + 12
    end
    if i <= n then return false end
    return true, format("%08x%08x-%d", a, b, n)
  end
end

--- A content hash: two 31-bit polynomial hashes over three bytes at a time, and the length. It tells models apart
--- for the cache; it is not a security check.
--- @param s string The bytes.
--- @return string Such as "1a2b3c4d5e6f7081-195313".
function M.hash(s)
  local _, h = M.hashing(s)(floor(#s / 12) + 1)
  return h
end

--- The first bytes of a .m3b.
M.BINARY = "\137M3B\13\10\26\10"

--- Whether these are the bytes of a .m3b.
function M.isBinary(s) return type(s) == "string" and s:sub(1, 8) == M.BINARY end

local function bad(what) error("mud3d: " .. what, 0) end

local function number(v, low, high, what)
  if type(v) ~= "number" or not (v >= low and v <= high) then bad(what) end
  return v
end

local function integer(v, low, high, what)
  if type(v) ~= "number" or not (v >= low and v <= high) or v ~= floor(v) then bad(what) end
  return v
end

local function list(v, low, high, what)
  if type(v) ~= "table" then bad(what) end
  local n = #v
  if n < low or n > high or (n == 0 and next(v) ~= nil) then bad(what) end
  return n
end

local function isColour(c) return type(c) == "string" and find(c, "^#%x%x%x%x%x%x$") ~= nil end
local function isName(k) return type(k) == "string" and #k <= L.name and find(k, "^[a-z_][a-z0-9_]*$") ~= nil end

local function ramp(v)
  if type(v) ~= "table" or #v < 3 or #v > 4 then return nil end
  for i = 1, #v do
    if not isColour(v[i]) then return nil end
  end
  local r = {}
  for i = 1, 3 do
    r[i] = { tonumber(v[i]:sub(2, 3), 16), tonumber(v[i]:sub(4, 5), 16), tonumber(v[i]:sub(6, 7), 16) }
  end
  r.rim = (v[4] or v[1]):lower()
  return r
end

local function glowColour(c)
  if isColour(c) then return c:lower() end
  if type(c) == "string" and c:sub(1, 1) == "@" and isName(c:sub(2)) then return c end
  return nil
end

-- The size of a face in model units, for skipping what is too small to see.
local function area(corner, used, k, vx, vy, vz)
  local ax, ay, az = 0, 0, 0
  for j = 1, k do
    local a, b = corner[used + j], corner[used + j % k + 1]
    ax = ax + (vy[a] - vy[b]) * (vz[a] + vz[b])
    ay = ay + (vz[a] - vz[b]) * (vx[a] + vx[b])
    az = az + (vx[a] - vx[b]) * (vy[a] + vy[b])
  end
  return sqrt(ax * ax + ay * ay + az * az) / 2
end

-- The BSP tree, from its preorder form. 0 in front or back is "no child".
local function tree(nn, nf, fk, fn, first, count, plane, front, back)
  local waiting, face = {}, 0
  return {
    add = function(i, items, children)
      if i > 1 then
        local slot = table.remove(waiting)
        if not slot then bad("bad bsp") end
        if slot > 0 then front[slot] = i else back[-slot] = i end
      end
      items = integer(items, -nn, nf, "bad bsp node")
      children = integer(children, 0, 3, "bad bsp node")
      first[i], count[i], plane[i], front[i], back[i] = face + 1, max(0, items), -1, 0, 0
      face = face + count[i]
      if face > nf then bad("bsp does not match the faces") end
      if items < 0 then
        plane[i] = (-items - 1) * 3
      elseif children > 0 and count[i] > 0 and fk[first[i]] > 0 then
        plane[i] = fn[first[i]]
      end
      if children >= 2 then waiting[#waiting + 1] = -i end
      if children % 2 == 1 then waiting[#waiting + 1] = i end
    end,
    done = function()
      if face ~= nf or #waiting > 0 then bad("bsp does not match the faces") end
    end,
  }
end

-- What both forms leave to the reader: the radius, how wide a frame the shape may use, and the line width.
local function fit(m, radius, lineWidth, mx, my, mz)
  if radius == 0 then radius = sqrt(mx * mx + my * my + mz * mz) end
  if radius == 0 then radius = 1 end
  m.radius = radius
  -- Long flat ships may use a wide frame's width; round or tall things must fit its height.
  m.aspect = 1
  if not (min(mx, my) > 0.75 * radius or mz > 0.5 * radius) then
    m.aspect = min(1.5, max(1, radius / max(min(mx, my), mz * 1.3, 1)))
  end
  m.lineWidth = lineWidth == 0 and 0.8 or lineWidth
end

-- A list of tasks done about `units` items at a time.
local function runner(tasks, result)
  local at, i = 1, 0
  return function(units)
    while units > 0 do
      local task = tasks[at]
      if not task then return true, result() end
      if task.repeating then
        -- a reader of its own, which takes the whole of this turn and says when it is done
        if task.repeating(units) then at = at + 1 end
        units = 0
      elseif task.count then
        local n = task.count()
        while units > 0 and i < n do
          i = i + 1
          units = units - 1
          task.fn(i)
        end
        if i >= n then
          at, i = at + 1, 0
        end
      else
        task.fn()
        units = units - 1
        at = at + 1
      end
    end
    if not tasks[at] then return true, result() end
    return false
  end
end

-- ---------------------------------------------------------------------------------------------
-- .m3b: a 20-byte header, a small JSON head with what is named (colours, zones, palettes) and the counts, then the
-- geometry as little-endian columns. Everything the source reader checks is checked here, with the words of
-- gmcpkg's reader (gmcpkg/mud3d). The header's CRC-32 is not checked: the format lets a reader leave it out where it
-- is dear, and without bit operators it doubles the reading. It only finds damage (a package's signature finds
-- tampering), and a damaged file that passes every check here draws wrongly and does no more.

local function u16(s, i)
  local a, b = byte(s, i, i + 1)
  return a + b * 256
end

local function i16(s, i)
  local a, b = byte(s, i, i + 1)
  if b >= 128 then return a + b * 256 - 65536 end
  return a + b * 256
end

local function u32(s, i)
  local a, b, c, d = byte(s, i, i + 3)
  return a + b * 256 + c * 65536 + d * 16777216
end

local function utf8(s)
  if not find(s, "[\128-\255]") then return true end
  local i, n = 1, #s
  while i <= n do
    local a = byte(s, i)
    local more, low, high = 0, 128, 191
    if a >= 194 and a <= 223 then
      more = 1
    elseif a >= 224 and a <= 239 then
      more = 2
      if a == 224 then low = 160 elseif a == 237 then high = 159 end
    elseif a >= 240 and a <= 244 then
      more = 3
      if a == 240 then low = 144 elseif a == 244 then high = 143 end
    elseif a >= 128 then
      return false
    end
    for j = 1, more do
      local b = i + j <= n and byte(s, i + j)
      if not b or b < low or b > high then return false end
      low, high = 128, 191
    end
    i = i + more + 1
  end
  return true
end

-- The head into the parts of a model that have names.
local function readHead(d, m)
  local function pair(v, what)
    list(v, 2, 2, what)
    return v[1], v[2]
  end
  local function key(v, what)
    if not isName(v) then bad(what) end
    return v
  end
  local function text(v, limit, what)
    if type(v) ~= "string" or #v > limit or not utf8(v) then bad(what) end
    return v
  end
  local function optional(v, high, what)
    if v == nil then return 0 end
    return number(v, 0, high, what)
  end
  local function items(v, low, high, what)
    if v == nil and low == 0 then return {}, 0 end
    local n = list(v, low, high, what)
    return v, n
  end

  list(d.counts, 5, 5, "bad counts")
  local n = {
    integer(d.counts[1], 1, L.vertices, "bad vertices"), integer(d.counts[2], 1, L.normals, "bad normals"),
    integer(d.counts[3], 1, L.faces, "bad faces"), integer(d.counts[4], 0, L.corners, "too many corners"),
    integer(d.counts[5], 1, L.nodes, "bad bsp"),
  }
  m.name = text(d.name, L.name, "bad name")
  m.title = text(d.title, 200, "bad title")
  local q = number(d.q, 1, 10000, "bad q")
  local radius = optional(d.radius, 1e7, "bad radius")
  local lineWidth = optional(d.line_width, 10, "bad line_width")
  optional(d.size_m, 1e12, "bad size")
  local heading, elevation = pair(d.view, "bad view")
  m.view = { number(heading, -360, 360, "bad view"), number(elevation, -90, 90, "bad view") }
  if d.halo ~= nil then
    local r, c = pair(d.halo, "bad halo")
    if not isColour(c) then bad("bad halo") end
    m.halo = { number(r, 0, 1e7, "bad halo"), c:lower() }
  end
  local slotNames, slots = {}, {}
  local from, count = items(d.slots, 1, L.slots, "bad slots")
  for i = 1, count do
    local v = from[i]
    list(v, 5, 5, "bad slot")
    slots[i] = ramp({ v[2], v[3], v[4], v[5] })
    if not slots[i] or v[5] == nil then bad("bad slot") end
    slotNames[i] = key(v[1], "bad slot")
  end
  local zones = {}
  from, count = items(d.zones, 1, L.parts, "bad part")
  for i = 1, count do
    local z = from[i]
    if type(z) ~= "string" or #z > L.name or not find(z, "^[A-Za-z0-9_%.%-]+$") or (i > 1 and not (zones[i - 1] < z)) then
      bad("bad part")
    end
    zones[i] = z
  end
  local palettes, paletteNames = {}, {}
  from, count = items(d.palettes, 0, L.palettes, "bad palettes")
  for i = 1, count do
    local name, entries = pair(from[i], "bad palette")
    key(name, "bad palette")
    if i > 1 and not (paletteNames[i - 1] < name) then bad("bad palette") end
    local out = {}
    local values, many = items(entries, 0, L.slots, "bad palette")
    for j = 1, many do
      local k, v = pair(values[j], "bad palette entry")
      key(k, "bad palette entry")
      local value
      if type(v) == "table" then value = #v == 4 and ramp(v) or nil else value = glowColour(v) end
      if not value then bad("bad palette entry") end
      out[k] = value
    end
    paletteNames[i], palettes[name] = name, out
  end
  if d.faction ~= nil then
    local faction = text(d.faction, L.name, "bad faction")
    if faction ~= "" then
      if not palettes[faction] then bad("bad faction") end
      m.faction = faction
    end
  end
  local glowRadius, glowColours = {}, {}
  from, count = items(d.glows, 0, L.glows, "bad glows")
  for i = 1, count do
    local r, c = pair(from[i], "bad glow")
    glowColours[i] = glowColour(c)
    if not glowColours[i] then bad("bad glow") end
    glowRadius[i] = number(r, 0, 10000, "bad glow")
  end
  m.slotNames, m.slots, m.palettes, m.paletteNames, m.zones = slotNames, slots, palettes, paletteNames, zones
  m.glowRadius, m.glowColours = glowRadius, glowColours
  return n, q, radius, lineWidth
end

local HEADER = 20

local function readingBinary(s)
  if #s < HEADER + 4 or not M.isBinary(s) then bad("not a compiled model") end
  if u16(s, 9) ~= 1 then bad("not a version 1 model") end
  local flags = u16(s, 11)
  if flags > 1 then bad("unknown flags") end
  if u32(s, 13) ~= #s - HEADER then bad("the file is cut short") end
  local wide = flags == 1 and 4 or 2

  local tasks = {}
  local function once(fn) tasks[#tasks + 1] = { fn = fn } end
  local function each(count, fn) tasks[#tasks + 1] = { count = count, fn = fn } end

  -- The head, read as JSON in steps.
  local headLength = u32(s, HEADER + 1)
  local d, decode
  once(function()
    if headLength > #s - HEADER - 4 then bad("the file is cut short") end
    local head = s:sub(HEADER + 5, HEADER + 4 + headLength)
    if not utf8(head) then bad("not JSON") end
    decode = json.steps(head)
  end)
  local headDone = false
  tasks[#tasks + 1] = { repeating = function(units)
    local ok, finished, value = pcall(decode, units)
    if not ok then bad("not JSON") end
    if finished then d, headDone = value, true end
    return headDone
  end }

  local m = {}
  local nv, nn, nf, nc, nt, q, radius, lineWidth
  local zones, slots, glows
  local vx, vy, vz, normals = {}, {}, {}, {}
  local mx, my, mz = 0, 0, 0
  local fzone, fslot, fn, fk, fat, farea = {}, {}, {}, {}, {}, {}
  local corner, code, used = {}, {}, 0
  local first, count, plane, front, back = {}, {}, {}, {}, {}
  local vAt, normalsAt, kAt, slotAt, zoneAt, normalAt, cornerAt, codeAt, itemsAt, childrenAt, node

  once(function()
    if type(d) ~= "table" or d[1] ~= nil then bad("bad head") end
    local n
    n, q, radius, lineWidth = readHead(d, m)
    nv, nn, nf, nc, nt = n[1], n[2], n[3], n[4], n[5]
    zones, slots, glows = m.zones, #m.slots, #m.glowRadius
    -- the arrays' size is known from the counts: a file that does not match is refused before anything is made
    vAt = HEADER + 5 + headLength
    if 3 * nv * wide + 6 * nn + 7 * nf + 4 * nc + 3 * nt ~= #s - vAt + 1 then bad("the arrays do not match the counts") end
    normalsAt = vAt + 3 * nv * wide
    kAt = normalsAt + 6 * nn
    slotAt = kAt + nf
    zoneAt = slotAt + 2 * nf
    normalAt = zoneAt + 2 * nf
    cornerAt = normalAt + 2 * nf
    codeAt = cornerAt + 2 * nc
    itemsAt = codeAt + 2 * nc
    childrenAt = itemsAt + 2 * nt
  end)

  local columns = { vx, vy, vz }
  each(function() return 3 * nv end, function(u)
    local axis, i = floor((u - 1) / nv) + 1, (u - 1) % nv + 1
    local v
    if wide == 4 then
      v = u32(s, vAt + 4 * (u - 1))
      if v >= 2147483648 then v = v - 4294967296 end
    else
      v = i16(s, vAt + 2 * (u - 1))
    end
    if v < -1e7 or v > 1e7 then bad("bad vertex") end
    v = v / q
    columns[axis][i] = v
    if axis == 1 then mx = max(mx, abs(v)) elseif axis == 2 then my = max(my, abs(v)) else mz = max(mz, abs(v)) end
  end)
  each(function() return 3 * nn end, function(u)
    -- stored by column, kept as x, y, z for each normal
    local axis, i = floor((u - 1) / nn), (u - 1) % nn
    local v = i16(s, normalsAt + 2 * (u - 1))
    if v < -2000 or v > 2000 then bad("bad normal") end
    normals[3 * i + axis + 1] = v / 1000
  end)
  each(function() return nf end, function(i)
    local o = 2 * (i - 1)
    local k, slot, zone, normal = byte(s, kAt + i - 1), u16(s, slotAt + o), u16(s, zoneAt + o), u16(s, normalAt + o)
    if k > L.sides then bad("bad face size") end
    if zone >= #zones then bad("face part out of range") end
    if normal >= nn then bad("face normal out of range") end
    if k == 0 and slot >= glows then bad("glow out of range") end
    if k > 0 and slot >= slots then bad("slot out of range") end
    fzone[i], fslot[i], fn[i], fk[i], fat[i], farea[i] = zones[zone + 1], slot + 1, normal * 3, k, used, 0
    used = used + max(k, 1)
  end)
  once(function()
    if used ~= nc then bad("bad face length") end
  end)
  each(function() return nc end, function(i)
    local o = 2 * (i - 1)
    local v, c = u16(s, cornerAt + o), i16(s, codeAt + o)
    if v >= nv then bad("vertex out of range") end
    if c < -(nn + 9) or c > nn then bad("edge code out of range") end
    corner[i], code[i] = v + 1, c
  end)
  each(function() return nf end, function(i)
    local k = fk[i]
    if k == 0 then code[fat[i] + 1] = 0 else farea[i] = area(corner, fat[i], k, vx, vy, vz) end
  end)
  once(function() node = tree(nn, nf, fk, fn, first, count, plane, front, back) end)
  each(function() return nt end, function(i) node.add(i, i16(s, itemsAt + 2 * (i - 1)), byte(s, childrenAt + i - 1)) end)
  once(function()
    node.done()
    fit(m, radius, lineWidth, mx, my, mz)
    m.vx, m.vy, m.vz, m.normals = vx, vy, vz, normals
    m.faces, m.fzone, m.fslot, m.fn, m.fk, m.fat, m.farea, m.corner, m.code = nf, fzone, fslot, fn, fk, fat, farea, corner, code
    m.first, m.count, m.plane, m.front, m.back = first, count, plane, front, back
    m.vertices = nv
  end)
  return runner(tasks, function() return m end)
end

--- Reads and checks a model a little at a time. The text is read as JSON in steps and then checked and laid out
--- in flat arrays, also in steps, so that a large file never holds the client for long. (Coroutines cannot be
--- used for this: on WaypointMU one cannot be carried from one timer to the next.)
--- @param text string The file's content.
--- @return function `step(units)` does about `units` items of work and returns true and the model when done, else
--- false. It raises a string starting "mud3d:" for anything that is not a model within the limits.
function M.reading(text)
  if type(text) ~= "string" or #text > L.bytes then bad("the file is too large") end
  -- No JSON text starts with this byte, so a damaged .m3b is called one.
  if byte(text, 1) == 137 then return readingBinary(text) end
  local tasks = {}
  local function once(fn) tasks[#tasks + 1] = { fn = fn } end
  local function each(count, fn) tasks[#tasks + 1] = { count = count, fn = fn } end

  local order = {}
  local decode = json.steps(text, order)
  local d, q, m
  local nv, nn, nf, nt, nparts, nglows, node
  local vx, vy, vz, normals = {}, {}, {}, {}
  local mx, my, mz = 0, 0, 0
  local slotNames, slots, palettes, paletteNames = nil, {}, {}, {}
  local partZone, zones, zoneAt = {}, {}, {}
  local glowRadius, glowColours = {}, {}
  local fzone, fslot, fn, fk, fat, farea = {}, {}, {}, {}, {}, {}
  local corner, code, used = {}, {}, 0
  local first, count, plane, front, back = {}, {}, {}, {}, {}

  once(function()
    if type(d) ~= "table" or d.mud3d ~= 1 then bad("not a version 1 model") end
    q = number(d.q, 1, 10000, "bad q")
    m = { name = "model", faction = nil }
    if type(d.name) == "string" then m.name = d.name:sub(1, L.name) end
    m.title = m.name
    if type(d.title) == "string" then m.title = d.title:sub(1, 200) end
    nv = list(d.v, 3, 3 * L.vertices, "bad vertices")
    if nv % 3 ~= 0 then bad("bad vertices") end
    nv = nv / 3
  end)
  each(function() return nv end, function(i)
    local x = integer(d.v[3 * i - 2], -1e7, 1e7, "bad vertex") / q
    local y = integer(d.v[3 * i - 1], -1e7, 1e7, "bad vertex") / q
    local z = integer(d.v[3 * i], -1e7, 1e7, "bad vertex") / q
    vx[i], vy[i], vz[i] = x, y, z
    mx, my, mz = max(mx, abs(x)), max(my, abs(y)), max(mz, abs(z))
  end)
  once(function()
    nn = list(d.n, 3, 3 * L.normals, "bad normals")
    if nn % 3 ~= 0 then bad("bad normals") end
    nn = nn / 3
  end)
  each(function() return 3 * nn end, function(i) normals[i] = integer(d.n[i], -2000, 2000, "bad normal") / 1000 end)

  once(function()
    slotNames = type(d.slots) == "table" and order[d.slots] or nil
    if not slotNames or #slotNames == 0 or #slotNames > L.slots then bad("bad slots") end
    for i, name in ipairs(slotNames) do
      slots[i] = isName(name) and ramp(d.slots[name]) or nil
      if not slots[i] then bad("bad slot") end
    end

    if d.palettes ~= nil then
      if type(d.palettes) ~= "table" or #(order[d.palettes] or {}) > L.palettes or d.palettes[1] ~= nil then bad("bad palettes") end
      for _, id in ipairs(order[d.palettes] or {}) do
        local from = d.palettes[id]
        if not isName(id) or type(from) ~= "table" or #(order[from] or {}) > L.slots then bad("bad palette") end
        local out = {}
        for _, k in ipairs(order[from] or {}) do
          local v = from[k]
          local value = ramp(v) or glowColour(v)
          if not isName(k) or not value then bad("bad palette entry") end
          out[k] = value
        end
        palettes[id] = out
        paletteNames[#paletteNames + 1] = id
      end
    end
    table.sort(paletteNames)
    if type(d.faction) == "string" and palettes[d.faction] then m.faction = d.faction end

    nparts = list(d.parts, 1, L.parts, "bad parts")
    for i = 1, nparts do
      local p = d.parts[i]
      local zone = type(p) == "table" and p[2] or nil
      if type(zone) ~= "string" or #zone > L.name or not find(zone, "^[A-Za-z0-9_%.%-]+$") then bad("bad part") end
      if not zoneAt[zone] then
        zoneAt[zone] = true
        zones[#zones + 1] = zone
      end
      partZone[i] = zone
    end
    table.sort(zones)

    nglows = 0
    if d.glows ~= nil then nglows = list(d.glows, 0, L.glows, "bad glows") end
    for i = 1, nglows do
      local g = d.glows[i]
      if type(g) ~= "table" then bad("bad glow") end
      glowRadius[i] = number(g[1], 0, 10000, "bad glow")
      glowColours[i] = glowColour(g[2])
      if not glowColours[i] then bad("bad glow") end
    end
    nf = list(d.f, 1, L.faces, "bad faces")
  end)

  -- Faces: part, colour slot (or glow), normal, number of corners; then where its corners start in `corner` and
  -- `code`. `area` is its size in model units, for skipping what is too small to see.
  each(function() return nf end, function(i)
    local f = d.f[i]
    if type(f) ~= "table" or #f < 5 then bad("bad face") end
    local part = integer(f[1], 0, nparts - 1, "face part out of range")
    local normal = integer(f[3], 0, nn - 1, "face normal out of range")
    local k = integer(f[4], 0, L.sides, "bad face size")
    fzone[i], fn[i], fk[i], fat[i], farea[i] = partZone[part + 1], normal * 3, k, used, 0
    if k == 0 then
      fslot[i] = integer(f[2], 0, nglows - 1, "glow out of range") + 1
      if #f ~= 5 then bad("bad glow face") end
      corner[used + 1] = integer(f[5], 0, nv - 1, "vertex out of range") + 1
      code[used + 1] = 0
      used = used + 1
    else
      -- The builder leaves a few faces of one or two corners (slivers); they are taken and draw as nothing much.
      if #f ~= 4 + 2 * k then bad("bad face length") end
      fslot[i] = integer(f[2], 0, #slots - 1, "slot out of range") + 1
      if used + k > L.corners then bad("too many corners") end
      for j = 1, k do
        corner[used + j] = integer(f[4 + j], 0, nv - 1, "vertex out of range") + 1
        local c = integer(f[4 + k + j], -(nn + 9), nn, "edge code out of range")
        code[used + j] = c
      end
      farea[i] = area(corner, used, k, vx, vy, vz)
      used = used + k
    end
  end)

  -- The BSP tree, from its preorder form. 0 in front or back is "no child".
  once(function()
    nt = list(d.bsp, 2, 2 * L.nodes, "bad bsp")
    if nt % 2 ~= 0 then bad("bad bsp") end
    nt = nt / 2
    node = tree(nn, nf, fk, fn, first, count, plane, front, back)
  end)
  each(function() return nt end, function(i) node.add(i, d.bsp[2 * i - 1], d.bsp[2 * i]) end)
  once(function()
    node.done()

    local radius = 0
    if d.radius ~= nil then radius = number(d.radius, 0, 1e7, "bad radius") end
    local lineWidth = 0
    if d.line_width ~= nil then lineWidth = number(d.line_width, 0, 10, "bad line_width") end
    fit(m, radius, lineWidth, mx, my, mz)
    if d.halo ~= nil then
      if type(d.halo) ~= "table" or not isColour(d.halo[2]) then bad("bad halo") end
      m.halo = { number(d.halo[1], 0, 1e7, "bad halo"), d.halo[2]:lower() }
    end
    m.view = { 35, 28 }
    if type(d.view) == "table" and type(d.view[1]) == "number" and type(d.view[2]) == "number" then
      m.view = { number(d.view[1], -360, 360, "bad view"), number(d.view[2], -90, 90, "bad view") }
    end

    m.vx, m.vy, m.vz, m.normals = vx, vy, vz, normals
    m.slotNames, m.slots, m.palettes, m.paletteNames, m.zones = slotNames, slots, palettes, paletteNames, zones
    m.glowRadius, m.glowColours = glowRadius, glowColours
    m.faces, m.fzone, m.fslot, m.fn, m.fk, m.fat, m.farea, m.corner, m.code = nf, fzone, fslot, fn, fk, fat, farea, corner, code
    m.first, m.count, m.plane, m.front, m.back = first, count, plane, front, back
    m.vertices = nv
  end)

  local work, read = runner(tasks, function() return m end), false
  return function(units)
    if not read then
      local ok, finished, value = pcall(decode, units)
      if not ok then bad("not JSON") end
      if finished then
        d, read = value, true
      end
      return false
    end
    return work(units)
  end
end

--- Reads and checks a model in one go.
--- @param text string The file's content.
--- @return table The model: flat geometry arrays, colours, zones and the BSP tree.
--- @raise A string starting "mud3d:" for anything that is not a model within the limits.
function M.parse(text)
  local step = M.reading(text)
  while true do
    local done, m = step(100000)
    if done then return m end
  end
end

return M
