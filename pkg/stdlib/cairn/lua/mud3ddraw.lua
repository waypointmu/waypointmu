-- SPDX-License-Identifier: GPL-3.0-or-later
-- mud3ddraw: one view of a model as an SVG document. The only part of mud3d that knows how a model is drawn.
--
-- The interface cairn.mud3d uses is `begin`, `step` and `result`, so this file can be replaced without touching
-- the caching, scheduling or elements. A drawing is made in slices: `step` does a bounded amount of work, so a large
-- model never holds the client. The BSP tree gives the order, so nothing is sorted.
-- It writes exactly what cairn-js writes (tests/vectors/mud3d/render.json): trigonometry is cut to nine places and
-- numbers are written from integers, so the two languages cannot differ in the last digit.

local M = {}

local floor, sin, cos, sqrt, pi, max, min = math.floor, math.sin, math.cos, math.sqrt, math.pi, math.max, math.min
local format, concat = string.format, table.concat

--- The levels of detail, 0 (smallest) to 3 (full). `width` and `height` are the drawing's own units; the host
--- scales the picture to its place. `from` is the on-screen width in pixels from which a level is used; `turn` the
--- step, in degrees, a view's angles are rounded to.
M.LEVELS = {
  [0] = { from = 0, width = 240, height = 180, turn = 15, tenths = false, shade = 8, gradients = false,
    outline = false, lines = 0, small = 2, glow = 3, ghost = false },
  [1] = { from = 96, width = 320, height = 240, turn = 10, tenths = false, shade = 6, gradients = false,
    outline = true, lines = 0, small = 1, glow = 2, ghost = false },
  [2] = { from = 200, width = 640, height = 480, turn = 5, tenths = false, shade = 3, gradients = true,
    outline = true, lines = 2, small = 0.4, glow = 0, ghost = true },
  [3] = { from = 420, width = 640, height = 480, turn = 5, tenths = true, shade = 1, gradients = true,
    outline = true, lines = 3, small = 0, glow = 0, ghost = true },
}

-- What a client takes as one picture (WaypointMU: 2,000,000 characters and 20,000 elements; a contained package's
-- strings are cut at 1 MiB). A drawing past these is made again one level down.
M.MAX_BYTES, M.MAX_ELEMENTS = 1000000, 15000

-- gopher-lua's table.concat takes its pieces on the VM stack, so long lists are joined in slices.
local function join(t)
  while #t > 200 do
    local nxt = {}
    for i = 1, #t, 200 do nxt[#nxt + 1] = concat(t, "", i, min(i + 199, #t)) end
    t = nxt
  end
  return concat(t)
end

local function round(v) return floor(v + 0.5) end

-- An integer count of tenths as text: 125 is "12.5", -5 is "-0.5". The small ones, which are most of a path, are
-- written once.
local written = {}
local function writeTenths(n)
  local sign = ""
  if n < 0 then sign, n = "-", -n end
  local r = n % 10
  if r == 0 then return sign .. ((n - r) / 10) end
  return sign .. ((n - r) / 10) .. "." .. r
end

local function tenths(n)
  local t = written[n]
  if not t then
    t = writeTenths(n)
    if n > -4096 and n < 8192 then written[n] = t end
  end
  return t
end

local function hundredths(n)
  if n >= 100 then return "1" end
  if n % 10 == 0 then return "." .. (n / 10) end
  if n < 10 then return ".0" .. n end
  return "." .. n
end

local DAMAGE = { { 255, 160, 128 }, { 232, 56, 42 }, { 116, 16, 16 } }

local function ramp(c, t)
  local a, b, k = c[3], c[2], t * 2
  if t >= 0.5 then a, b, k = c[2], c[1], (t - 0.5) * 2 end
  return a[1] + (b[1] - a[1]) * k, a[2] + (b[2] - a[2]) * k, a[3] + (b[3] - a[3]) * k
end

local function colour(ramps, slot, level, i, hurt, flat)
  local t = max(0, min(1, 0.5 + level / 48 + (2 - i) * 0.2))
  if flat then t = 0.5 end
  local r, g, b = ramp(ramps[slot], t)
  if hurt then
    local x, y, z = ramp(DAMAGE, t)
    r, g, b = r + (x - r) * 0.82, g + (y - g) * 0.82, b + (z - b) * 0.82
  end
  return format("#%02x%02x%02x", max(0, min(255, round(r))), max(0, min(255, round(g))), max(0, min(255, round(b))))
end

-- Node numbers back to front for a viewing direction; no recursion, so a deep tree cannot overflow.
local function order(m, dx, dy, dz)
  local out, n = {}, 0
  local stack, top = { 1 }, 1
  local normals, plane, front, back, count = m.normals, m.plane, m.front, m.back, m.count
  while top > 0 do
    local i = stack[top]
    stack[top] = nil
    top = top - 1
    if i < 0 then
      n = n + 1
      out[n] = -i
    else
      local p = plane[i]
      local toward = p < 0 or normals[p + 1] * dx + normals[p + 2] * dy + normals[p + 3] * dz > 0
      local far, near = back[i], front[i]
      if not toward then far, near = front[i], back[i] end
      if near > 0 then
        top = top + 1
        stack[top] = near
      end
      if count[i] > 0 then
        top = top + 1
        stack[top] = -i
      end
      if far > 0 then
        top = top + 1
        stack[top] = far
      end
    end
  end
  return out
end

local function snap(v) return floor(v * 1e9 + 0.5) / 1e9 end

--- Starts a drawing.
--- @param m table A model from `mud3dmodel.parse`.
--- @param view table `az` and `el` in degrees, `lod` 0 to 3, `palette` (a name the model has, or nil) and
--- `damage` (a set of zone names).
--- @return table The work, for `step` and `result`.
function M.begin(m, view)
  local lod = M.LEVELS[view.lod]
  local a, e = view.az * pi / 180, view.el * pi / 180
  local ca, sa, ce, se = snap(cos(a)), snap(sin(a)), snap(cos(e)), snap(sin(e))
  local rx, ry, rz = sa, -ca, 0
  local ux, uy, uz = -se * ca, -se * sa, ce
  local dx, dy, dz = ce * ca, ce * sa, se
  local s = 0.48 * min(lod.width, lod.height * m.aspect) / m.radius
  local lx, ly, lz = -0.42 * rx + 0.6 * ux + 0.68 * dx, -0.42 * ry + 0.6 * uy + 0.68 * dy, -0.42 * rz + 0.6 * uz + 0.68 * dz
  local ll = sqrt(lx * lx + ly * ly + lz * lz)
  local own = m.faction and m.palettes[m.faction] or {}
  local pal = view.palette and m.palettes[view.palette] or {}
  local ramps = {}
  for i, name in ipairs(m.slotNames) do
    ramps[i] = type(pal[name]) == "table" and pal[name] or m.slots[i]
  end
  local k = lod.tenths and 10 or 1
  return {
    m = m, view = view, lod = lod, s = s, k = k, ramps = ramps, pal = pal, own = own,
    cx = lod.width / 2, cy = lod.height / 2,
    rx = rx, ry = ry, rz = rz, ux = ux, uy = uy, uz = uz, dx = dx, dy = dy, dz = dz,
    lx = lx / ll, ly = ly / ll, lz = lz / ll,
    lw = max(0.55, min(3, m.lineWidth * s)),
    X = {}, Y = {}, nodes = order(m, dx, dy, dz), node = 1, at = 0,
    out = {}, defs = {}, seen = {}, rims = {}, outline = {}, ghost = {},
    fill = nil, path = {}, drawn = 0, bytes = 0, elements = 0, lines = {}, held = {}, shades = {},
  }
end

local function emit(w, text)
  w.out[#w.out + 1] = text
  w.bytes = w.bytes + #text
  w.elements = w.elements + 1
end

local function flush(w)
  if #w.path > 0 then
    emit(w, '<path d="' .. join(w.path) .. '" fill="' .. w.fill .. '" stroke="' .. w.fill .. '"/>')
    w.path = {}
  end
  w.fill = nil
end

local function point(w, v)
  local x = w.X[v]
  if x then return x, w.Y[v] end
  local m, s = w.m, w.s
  local px, py, pz = m.vx[v], m.vy[v], m.vz[v]
  x = floor((w.cx + s * (w.rx * px + w.ry * py + w.rz * pz)) * w.k + 0.5) + 0
  local y = floor((w.cy - s * (w.ux * px + w.uy * py + w.uz * pz)) * w.k + 0.5) + 0
  w.X[v], w.Y[v] = x, y
  return x, y
end

local function number(w, n)
  if w.k == 1 then return "" .. n end
  return tenths(n)
end

local function segment(w, a, b)
  local x1, y1 = point(w, a)
  local x2, y2 = point(w, b)
  local sx, sy = x2 - x1, y2 - y1
  return "M" .. number(w, x1) .. " " .. number(w, y1) .. "l" .. number(w, sx) .. (sy < 0 and "" or " ") .. number(w, sy)
end

-- The lines of a node's faces, drawn after all of them: the faces of one node lie in one plane and never overlap, so
-- nothing of the node can cover them, and its fills of one colour stay one path.
local function strokes(w)
  if #w.lines == 0 then return end
  flush(w)
  for _, style in ipairs(w.lines) do
    emit(w, '<path d="' .. join(w.held[style]) .. style)
  end
  w.lines, w.held = {}, {}
end

local function hold(w, d, rim, width, alpha)
  local style = '" fill="none" stroke="' .. rim .. '" stroke-width="' .. tenths(round(width * 10)) .. '"'
    .. (alpha and (' stroke-opacity="' .. alpha .. '"') or "") .. "/>"
  local list = w.held[style]
  if not list then
    list = {}
    w.held[style] = list
    w.lines[#w.lines + 1] = style
  end
  list[#list + 1] = d
  w.bytes = w.bytes + #d
end

local function paint(w, slot, level, hurt)
  local key = slot .. (hurt and "d" or "_") .. (level + 99)
  local found = w.seen[key]
  if found then return found end
  local halo = w.m.halo ~= nil
  if w.lod.gradients then
    local c = {}
    for i = 0, 4 do c[i] = colour(w.ramps, slot, level, i, hurt, halo) end
    -- A stop equal to both its neighbours says nothing; five equal stops are a plain colour; and shades that come
    -- out the same share one gradient. None of this changes a pixel.
    local stops = {}
    for i = 0, 4 do
      if not (i > 0 and i < 4 and c[i] == c[i - 1] and c[i] == c[i + 1]) then
        stops[#stops + 1] = '<stop offset="' .. (i == 0 and "0" or hundredths(i * 25)) .. '" stop-color="' .. c[i] .. '"/>'
      end
    end
    local all = join(stops)
    if c[0] == c[1] and c[1] == c[2] and c[2] == c[3] and c[3] == c[4] then
      found = c[0]
    else
      found = w.shades[all]
    end
    if not found then
      local id = "s" .. key
      local reach = w.m.radius * w.s * 0.7
      local x1, y1 = tenths(round((w.cx - reach) * 10)), tenths(round((w.cy - reach) * 10))
      local x2, y2 = tenths(round((w.cx + reach) * 10)), tenths(round((w.cy + reach) * 10))
      local def = '<linearGradient id="' .. id .. '" gradientUnits="userSpaceOnUse" x1="' .. x1 .. '" y1="' .. y1
        .. '" x2="' .. x2 .. '" y2="' .. y2 .. '">' .. all .. "</linearGradient>"
      w.defs[#w.defs + 1] = def
      w.bytes = w.bytes + #def
      found = "url(#" .. id .. ")"
      w.shades[all] = found
    end
  else
    found = colour(w.ramps, slot, level, 2, hurt, halo)
  end
  w.seen[key] = found
  return found
end

local function glow(w, i, nd)
  local m, lod = w.m, w.lod
  local g = m.fslot[i]
  local radius = m.glowRadius[g] * w.s
  local alpha = max(0, min(1, 0.55 + 0.75 * nd))
  if alpha <= 0.02 or radius < lod.glow then return end
  local c = m.glowColours[g]
  if w.view.damage[m.fzone[i]] then
    c = "#ff2a1a"
  elseif c:sub(1, 1) == "@" then
    local name = c:sub(2)
    c = w.pal[name] or w.own[name]
    if type(c) ~= "string" or c:sub(1, 1) ~= "#" then c = "#9fd8ff" end
  end
  local id = "g" .. c:sub(2)
  if not w.seen[id] then
    w.seen[id] = true
    w.defs[#w.defs + 1] = '<radialGradient id="' .. id .. '"><stop offset="0" stop-color="#fff"/><stop offset=".28" stop-color="'
      .. c .. '" stop-opacity=".95"/><stop offset="1" stop-color="' .. c .. '" stop-opacity="0"/></radialGradient>'
  end
  strokes(w)
  flush(w)
  local x, y = point(w, m.corner[m.fat[i] + 1])
  emit(w, '<circle cx="' .. number(w, x) .. '" cy="' .. number(w, y) .. '" r="' .. tenths(round(radius * 10))
    .. '" fill="url(#' .. id .. ')" opacity="' .. hundredths(round(alpha * 100)) .. '"/>')
end

local function face(w, i)
  local m, lod = w.m, w.lod
  local normals, n = m.normals, m.fn[i]
  local nx, ny, nz = normals[n + 1], normals[n + 2], normals[n + 3]
  local nd = nx * w.dx + ny * w.dy + nz * w.dz
  local k = m.fk[i]
  if k == 0 then return glow(w, i, nd) end
  if nd <= 0.0005 or m.farea[i] * w.s * w.s * nd < lod.small then return end
  w.drawn = w.drawn + 1
  local level = 0
  if not m.halo then
    level = floor((nx * w.lx + ny * w.ly + nz * w.lz - 0.66) * 0.8 * 48 / lod.shade + 0.5) * lod.shade + 0
  end
  local zone, slot, at, corner = m.fzone[i], m.fslot[i], m.fat[i], m.corner
  local hurt = w.view.damage[zone] == true
  local fill = paint(w, slot, level, hurt)
  if fill ~= w.fill then
    flush(w)
    w.fill = fill
  end
  local pieces, p = {}, 0
  local lx, ly
  -- The first corner, then the steps from one to the next, which is much shorter. (Whole units are written as
  -- they are: a call for each number is dear.)
  local whole = w.k == 1
  for j = 1, k do
    local x, y = point(w, corner[at + j])
    if j == 1 then
      pieces[1] = whole and ("M" .. x .. " " .. y .. "l") or ("M" .. tenths(x) .. " " .. tenths(y) .. "l")
      p = 1
    elseif x ~= lx or y ~= ly then
      local sx, sy = x - lx, y - ly
      p = p + 1
      if whole then
        pieces[p] = ((sx < 0 or p == 2) and "" or " ") .. sx .. (sy < 0 and "" or " ") .. sy
      else
        pieces[p] = ((sx < 0 or p == 2) and "" or " ") .. tenths(sx) .. (sy < 0 and "" or " ") .. tenths(sy)
      end
    end
    lx, ly = x, y
  end
  pieces[#pieces + 1] = "z"
  local piece = concat(pieces)
  w.path[#w.path + 1] = piece
  if hurt and zone ~= "hull" and lod.ghost then w.ghost[#w.ghost + 1] = piece end
  if not lod.outline then return end
  local code = m.code
  local hard, crease, panel
  for j = 1, k do
    local c = code[at + j]
    if c ~= 0 then
      local silhouette = false
      if c > 0 or c <= -10 then
        local o = ((c > 0) and (c - 1) or (-c - 10)) * 3
        silhouette = normals[o + 1] * w.dx + normals[o + 2] * w.dy + normals[o + 3] * w.dz <= 0.0005
      end
      local a, b = corner[at + j], corner[at + j % k + 1]
      if silhouette then
        hard = (hard or "") .. segment(w, a, b)
      elseif c == -2 then
        if lod.lines >= 3 then panel = (panel or "") .. segment(w, a, b) end
      elseif c < 0 then
        if lod.lines >= 2 then crease = (crease or "") .. segment(w, a, b) end
      end
    end
  end
  if not (hard or crease or panel) then return end
  local rim = hurt and "#ffc8b8" or w.ramps[slot].rim
  if hard then
    local list = w.outline[rim]
    if not list then
      list = {}
      w.outline[rim] = list
      w.rims[#w.rims + 1] = rim
    end
    list[#list + 1] = hard
    w.bytes = w.bytes + #hard
  end
  if lod.lines == 0 then return end
  if hard then hold(w, hard, rim, w.lw, nil) end
  if crease then hold(w, crease, rim, w.lw * 0.7, ".72") end
  if panel then hold(w, panel, rim, w.lw * 0.6, ".45") end
end

--- Does up to `faces` faces of work.
--- @return boolean True when the drawing is complete.
function M.step(w, faces)
  local m, nodes = w.m, w.nodes
  local first, count = m.first, m.count
  while faces > 0 do
    local node = nodes[w.node]
    if not node then return true end
    face(w, first[node] + w.at)
    faces = faces - 1
    w.at = w.at + 1
    if w.at >= count[node] then
      w.node, w.at = w.node + 1, 0
      if w.lines[1] then strokes(w) end
    end
    if (w.bytes > M.MAX_BYTES or w.elements > M.MAX_ELEMENTS) and w.view.lod > 0 then
      local down = {}
      for key, v in pairs(w.view) do down[key] = v end
      down.lod = down.lod - 1
      local again = M.begin(m, down)
      for key in pairs(w) do w[key] = nil end
      for key, v in pairs(again) do w[key] = v end
      return false
    end
  end
  return nodes[w.node] == nil
end

--- The finished drawing: `svg`, its `width` and `height` in its own units, and the number of faces drawn.
--- @raise "mud3d: the drawing is too large" for a model that cannot be drawn within the limits at any level.
function M.result(w)
  strokes(w)
  flush(w)
  local m, lod = w.m, w.lod
  if m.halo then
    local r = tenths(round(m.halo[1] * w.s * 10))
    local at = '<circle cx="' .. tenths(round(w.cx * 10)) .. '" cy="' .. tenths(round(w.cy * 10)) .. '" r="' .. r .. '"'
    w.defs[#w.defs + 1] = '<radialGradient id="globe" cx=".34" cy=".3" r=".8"><stop offset="0" stop-color="#ffffff" stop-opacity=".34"/>'
      .. '<stop offset=".38" stop-color="#ffffff" stop-opacity="0"/><stop offset=".62" stop-color="#000000" stop-opacity=".12"/>'
      .. '<stop offset="1" stop-color="#000000" stop-opacity=".78"/></radialGradient>'
    emit(w, at .. ' fill="url(#globe)"/>')
    emit(w, at .. ' fill="none" stroke="' .. m.halo[2] .. '" stroke-width="' .. tenths(round(2.2 * w.s * 10)) .. '" stroke-opacity=".9"/>')
  end
  if #w.ghost > 0 then emit(w, '<path d="' .. join(w.ghost) .. '" fill="#ff3a28" stroke="none" fill-opacity=".3"/>') end
  local under = {}
  for _, rim in ipairs(w.rims) do
    under[#under + 1] = '<path d="' .. join(w.outline[rim]) .. '" fill="none" stroke="' .. rim .. '" stroke-width="'
      .. tenths(round(w.lw * 17)) .. '"/>'
  end
  local seam = "1"
  if lod.gradients then seam = tenths(round(max(0.5, min(1, 0.22 * w.s)) * 10)) end
  local svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ' .. lod.width .. " " .. lod.height .. '">'
    .. "<defs>" .. join(w.defs) .. '</defs><g stroke-linejoin="round" stroke-linecap="round" stroke-width="' .. seam .. '">'
    .. join(under) .. join(w.out) .. "</g></svg>"
  if #svg > M.MAX_BYTES + 100000 then error("mud3d: the drawing is too large", 0) end
  return { svg = svg, width = lod.width, height = lod.height, faces = w.drawn, lod = w.view.lod }
end

return M
