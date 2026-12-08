-- SPDX-License-Identifier: GPL-3.0-or-later
-- mudart: reads compiled art (<name>.mudart, gmcpkg standard document 14) and works out what to draw.
--
-- Self-contained: it needs only the pure Lua libraries and no other part of cairn, so it can be used, or
-- shipped, on its own. It draws nothing. `frame` turns a document and the changes made to its parts into a
-- list of layers (complete SVG documents or pictures, each with a rectangle), the click areas and the places
-- of the named groups. Whoever shows them needs only to put a picture in a rectangle and report clicks.
-- It reads the 0.2 additions (tags, free slot names, `basic`, clip paths, masks, filters, click paths, states,
-- animations); a document is never refused for one of them.
-- The exact rules are in docs/mudart.md, and tests/vectors/mudart holds the expected results.

local M = {}

--- Limits on one drawing.
M.MAX_LAYERS, M.MAX_ROWS, M.MAX_KEYS = 2000, 200, 1000

local function slotName(k) return type(k) == "string" and k:find("^%a[%w_%.%-]*$") ~= nil end

-- A string member that says something, else nil.
local function given(v) return type(v) == "string" and v ~= "" and v or nil end

--- A value as it is written into SVG: numbers as %.14g.
local function text(v)
  if type(v) == "number" then return string.format("%.14g", v) end
  if v == nil then return "" end
  return tostring(v)
end

--- Text made safe to stand inside an SVG element or attribute.
function M.escape(v)
  local s = text(v):gsub("[%z\1-\8\11\12\14-\31]", "")
  return (s:gsub("&", "&amp;"):gsub("<", "&lt;"):gsub(">", "&gt;"):gsub('"', "&quot;"):gsub("'", "&#39;"))
end

local function numbers(v, n)
  if type(v) ~= "table" then return false end
  for i = 1, n do
    if type(v[i]) ~= "number" or v[i] ~= v[i] or v[i] > 1e9 or v[i] < -1e9 then return false end
  end
  return true
end

local function fail(why) error("mudart: " .. why, 0) end

--- Reads a document.
--- @param source table|string The decoded table, or its JSON text.
--- @param decode function|nil Reads JSON text; needed for a string.
--- @return table The document, checked, for `frame`.
--- @raise A string starting "mudart:" for anything that is not a compiled drawing.
function M.read(source, decode)
  local doc = source
  if type(source) == "string" then
    if not decode then fail("no JSON reader was given") end
    local ok, result = pcall(decode, source)
    if not ok then fail("not JSON") end
    doc = result
  end
  if type(doc) ~= "table" or doc.format ~= 1 then fail("not a compiled drawing of format 1") end
  if not numbers(doc.viewBox, 4) or doc.viewBox[3] <= 0 or doc.viewBox[4] <= 0 then fail("bad viewBox") end
  if type(doc.layers) ~= "table" or #doc.layers > M.MAX_LAYERS then fail("bad layers") end
  local layers, byId = {}, {}
  for i, l in ipairs(doc.layers) do
    if type(l) ~= "table" or not numbers(l.box, 4) then fail("layer " .. i .. " has no box") end
    if type(l.svg) ~= "string" and type(l.png) ~= "string" then fail("layer " .. i .. " has neither svg nor png") end
    local layer = { index = i, id = type(l.id) == "string" and l.id or nil, box = l.box, svg = type(l.svg) == "string" and l.svg or nil,
      png = type(l.png) == "string" and l.png or nil, slots = type(l.slots) == "table" and l.slots or {},
      origin = numbers(l.origin, 2) and l.origin or nil, transform = numbers(l.transform, 6) and l.transform or nil,
      parent = type(l.parent) == "string" and l.parent or nil, repeated = l["repeat"] == true,
      clip = numbers(l.clip, 4) and l.clip or nil, visible = l.visible ~= false,
      clipPath = type(l.clip) == "table" and given(l.clip.path) or nil, basic = given(l.basic), mask = given(l.mask),
      filter = given(l.filter), pngBox = numbers(l.png_box, 4) and l.png_box or nil, hitPath = type(l.hit) == "table" and given(l.hit.path) or nil, tags = {} }
    for _, t in ipairs(type(l.tags) == "table" and l.tags or {}) do
      if type(t) == "string" then layer.tags[#layer.tags + 1] = t end
    end
    layers[i] = layer
    if layer.id and not byId[layer.id] then byId[layer.id] = layer end
  end
  -- Each layer's enclosing parts, outermost first.
  for _, layer in ipairs(layers) do
    local chain, at = { layer }, layer
    while at.parent do
      local up = byId[at.parent]
      if not up then break end
      if #chain > 16 then fail("parts nested too deeply at " .. tostring(layer.id)) end
      table.insert(chain, 1, up)
      at = up
    end
    layer.chain = chain
    for _, l in ipairs(chain) do
      if l.repeated then layer.template = l break end
    end
  end
  local out = { viewBox = doc.viewBox, defs = type(doc.defs) == "string" and doc.defs or "", layers = layers, byId = byId,
    states = type(doc.states) == "table" and doc.states or {}, animations = {}, animationIds = {}, fonts = {} }
  for _, a in ipairs(type(doc.animations) == "table" and doc.animations or {}) do
    if type(a) == "table" and type(a.id) == "string" and type(a.target) == "string" and slotName(a.slot) and type(a.keys) == "table" then
      local keys = {}
      for i, k in ipairs(a.keys) do
        if i > M.MAX_KEYS then break end
        if type(k) == "table" and type(k[1]) == "number" and k[2] ~= nil then keys[#keys + 1] = { k[1], k[2] } end
      end
      if #keys > 0 and not out.animations[a.id] then
        out.animations[a.id] = { target = a.target, slot = a.slot, keys = keys, repeats = a["repeat"] == true, ease = given(a.ease),
          start = (a.start == "load" or a.start == "click") and a.start or "script" }
        out.animationIds[#out.animationIds + 1] = a.id
      end
    end
  end
  for _, font in ipairs(type(doc.fonts) == "table" and doc.fonts or {}) do
    if type(font) == "table" and given(font.family) and given(font.file) then out.fonts[#out.fonts + 1] = font end
  end
  return out
end

-- Affine matrices { a, b, c, d, e, f }, as SVG writes them.
local IDENTITY = { 1, 0, 0, 1, 0, 0 }
local function times(m, n)
  return { m[1] * n[1] + m[3] * n[2], m[2] * n[1] + m[4] * n[2], m[1] * n[3] + m[3] * n[4], m[2] * n[3] + m[4] * n[4],
    m[1] * n[5] + m[3] * n[6] + m[5], m[2] * n[5] + m[4] * n[6] + m[6] }
end
local function inverse(m)
  local det = m[1] * m[4] - m[2] * m[3]
  if det == 0 then return IDENTITY end
  return { m[4] / det, -m[2] / det, -m[3] / det, m[1] / det,
    (m[3] * m[6] - m[4] * m[5]) / det, (m[2] * m[5] - m[1] * m[6]) / det }
end

local function number(v, default)
  local n = tonumber(v)
  if n == nil or n ~= n or n > 1e9 or n < -1e9 then return default end
  return n
end

local function round(v)
  local r = math.floor(v * 10000 + 0.5) / 10000
  if r == 0 then return 0 end
  return r
end

local function colour(v)
  if type(v) ~= "string" then return nil end
  local h = v:match("^#(%x+)$")
  if not h then return nil end
  if #h == 3 or #h == 4 then h = h:gsub("%x", "%0%0") end
  if #h == 6 then h = h .. "ff" end
  if #h ~= 8 then return nil end
  return { tonumber(h:sub(1, 2), 16), tonumber(h:sub(3, 4), 16), tonumber(h:sub(5, 6), 16), tonumber(h:sub(7, 8), 16) }
end

local function between(a, b, f)
  if type(a) == "number" and type(b) == "number" then return round(a + (b - a) * f) end
  local x, y = colour(a), colour(b)
  if not (x and y) then return a end
  local c = {}
  for i = 1, 4 do c[i] = math.max(0, math.min(255, math.floor(x[i] + (y[i] - x[i]) * f + 0.5))) end
  if c[4] == 255 then return string.format("#%02x%02x%02x", c[1], c[2], c[3]) end
  return string.format("#%02x%02x%02x%02x", c[1], c[2], c[3], c[4])
end

--- The value an animation gives its slot. Numbers and `#` colours move between keys; anything else holds a
--- key until the next.
--- @param animation table From a document's `animations[id]`.
--- @param ms number|nil Milliseconds since it started; nil is the last key, for what cannot animate.
--- @param ease function|nil `ease(name, f)` for an animation that names an easing; without it, linear.
--- @return any The value.
--- @return boolean True once it has finished (never, for one that repeats).
function M.sample(animation, ms, ease)
  local keys = animation.keys
  local last = keys[#keys]
  if ms == nil then return last[2], true end
  if animation.repeats and last[1] > 0 then ms = ms % last[1] end
  if ms >= last[1] then return last[2], not animation.repeats end
  for i = #keys - 1, 1, -1 do
    local a, b = keys[i], keys[i + 1]
    if ms >= a[1] then
      local f = b[1] > a[1] and (ms - a[1]) / (b[1] - a[1]) or 1
      if ease and animation.ease then f = ease(animation.ease, f) end
      return between(a[2], b[2], f), false
    end
  end
  return keys[1][2], false
end

-- The values of one layer now: its slots, then what `part` set, what a row set, the states in the order they
-- were set, and running animations. In each, what names a tag of the layer comes before what names the layer.
local function valuesOf(layer, ctx, extra)
  local out, set = {}, {}
  for k, v in pairs(layer.slots) do out[k] = v end
  local function over(t)
    if type(t) ~= "table" then return end
    for k, v in pairs(t) do
      if slotName(k) then out[k], set[k] = v, true end
    end
  end
  local function apply(changes)
    if type(changes) ~= "table" then return end
    for _, t in ipairs(layer.tags) do over(changes["tag:" .. t]) end
    if layer.id then over(changes[layer.id]) end
  end
  apply(ctx.parts)
  apply(extra)
  for _, changes in ipairs(ctx.states) do apply(changes) end
  apply(ctx.animated)
  return out, set
end

-- Whether a layer shows, its transforms, its opacity, and where its box has moved to.
local function placed(layer, ctx, extra)
  local transforms, opacity = {}, 1
  local now, authored = IDENTITY, IDENTITY
  for _, l in ipairs(layer.chain) do
    local v = valuesOf(l, ctx, extra)
    local shown = v.visible
    if shown == nil then shown = l.visible end
    if shown == false or shown == "false" or shown == 0 then return nil end
    opacity = opacity * math.max(0, math.min(1, number(v.opacity, 1)))
    local m = l.transform
    if m then
      transforms[#transforms + 1] = "matrix(" .. text(m[1]) .. " " .. text(m[2]) .. " " .. text(m[3]) .. " " .. text(m[4])
        .. " " .. text(m[5]) .. " " .. text(m[6]) .. ")"
      now, authored = times(now, m), times(authored, m)
    end
    local x, y = number(v.x, 0), number(v.y, 0)
    if x ~= 0 or y ~= 0 then
      transforms[#transforms + 1] = "translate(" .. text(x) .. " " .. text(y) .. ")"
      now = times(now, { 1, 0, 0, 1, x, y })
    end
    local turn, scale = number(v.rotate, 0), number(v.scale, 1)
    local sx, sy = scale * number(v.scaleX, 1), scale * number(v.scaleY, 1)
    local kx, ky = number(v.skewX, 0), number(v.skewY, 0)
    if turn ~= 0 or sx ~= 1 or sy ~= 1 or kx ~= 0 or ky ~= 0 then
      local o = l.origin
      if not o then
        -- Without one, the centre of the box taken back into the parent's coordinates.
        local back = inverse(authored)
        local cx, cy = l.box[1] + l.box[3] / 2, l.box[2] + l.box[4] / 2
        o = { back[1] * cx + back[3] * cy + back[5], back[2] * cx + back[4] * cy + back[6] }
      end
      local parts_ = { "translate(" .. text(o[1]) .. " " .. text(o[2]) .. ")" }
      now = times(now, { 1, 0, 0, 1, o[1], o[2] })
      if turn ~= 0 then
        parts_[#parts_ + 1] = "rotate(" .. text(turn) .. ")"
        local c, s = math.cos(math.rad(turn)), math.sin(math.rad(turn))
        now = times(now, { c, s, -s, c, 0, 0 })
      end
      if kx ~= 0 then
        parts_[#parts_ + 1] = "skewX(" .. text(kx) .. ")"
        now = times(now, { 1, 0, math.tan(math.rad(kx)), 1, 0, 0 })
      end
      if ky ~= 0 then
        parts_[#parts_ + 1] = "skewY(" .. text(ky) .. ")"
        now = times(now, { 1, math.tan(math.rad(ky)), 0, 1, 0, 0 })
      end
      if sx ~= 1 or sy ~= 1 then
        parts_[#parts_ + 1] = "scale(" .. text(sx) .. (sy ~= sx and " " .. text(sy) or "") .. ")"
        now = times(now, { sx, 0, 0, sy, 0, 0 })
      end
      parts_[#parts_ + 1] = "translate(" .. text(-o[1]) .. " " .. text(-o[2]) .. ")"
      now = times(now, { 1, 0, 0, 1, -o[1], -o[2] })
      transforms[#transforms + 1] = table.concat(parts_, " ")
    end
  end
  -- The authored box, moved by the difference between the transforms now and as authored.
  local d = times(now, inverse(authored))
  local function moved(b)
    local xs, ys = {}, {}
    for _, c in ipairs({ { b[1], b[2] }, { b[1] + b[3], b[2] }, { b[1], b[2] + b[4] }, { b[1] + b[3], b[2] + b[4] } }) do
      xs[#xs + 1] = d[1] * c[1] + d[3] * c[2] + d[5]
      ys[#ys + 1] = d[2] * c[1] + d[4] * c[2] + d[6]
    end
    local x1, y1 = math.min(xs[1], xs[2], xs[3], xs[4]), math.min(ys[1], ys[2], ys[3], ys[4])
    local x2, y2 = math.max(xs[1], xs[2], xs[3], xs[4]), math.max(ys[1], ys[2], ys[3], ys[4])
    return { round(x1), round(y1), round(x2 - x1), round(y2 - y1) }
  end
  local box = moved(layer.box)
  return {
    transform = table.concat(transforms, " "),
    opacity = opacity,
    box = box,
    picture = layer.pngBox and moved(layer.pngBox) or box,
  }
end

-- A mask or a filter: markup (which gets an id if it has none) or a reference into defs. Returns what to
-- refer to it by and the markup to put with the definitions.
local function effect(value, name)
  if not value:find("^%s*<") then
    if value:find("^url%(") then return value, "" end
    return "url(#" .. value:gsub("^#", "") .. ")", ""
  end
  local id = value:match("^%s*<[^>]-%sid%s*=%s*[\"']([^\"']+)")
  if not id then
    id = name
    value = value:gsub("^(%s*<[%w:]+)", '%1 id="' .. id .. '"', 1)
  end
  return "url(#" .. id .. ")", value
end

-- What to show for one layer on a host that draws `draws`: "full" SVG, "simple" SVG or "pictures" only.
-- What had to be left out is noted in `skipped`. Returns nil when there is nothing it can show.
local function compose(doc, layer, ctx, extra, where, draws, skipped)
  local rect = layer.clip or doc.viewBox
  local source = layer.svg
  if draws == "pictures" then
    source = nil
    if not layer.png then skipped.drawing = true return nil end
  elseif draws == "simple" then
    source = layer.basic or (not layer.png and layer.svg) or nil
  end
  if not source then
    if not layer.png then return nil end
    local b = where.picture
    return { png = layer.png, x = b[1], y = b[2], w = b[3], h = b[4] }
  end
  local v, set = valuesOf(layer, ctx, extra)
  local used = {}
  local function fill(markup)
    return (markup:gsub("{{(%a[%w_%.%-]*)}}", function(name)
      used[name] = true
      return M.escape(v[name])
    end))
  end
  local body, defs, clipped = fill(source), doc.defs, false
  if draws == "full" then
    if layer.mask then
      local ref, markup = effect(layer.mask, "mudart-mask")
      body, defs = '<g mask="' .. M.escape(ref) .. '">' .. body .. "</g>", defs .. fill(markup)
    end
    if layer.filter then
      local ref, markup = effect(layer.filter, "mudart-filter")
      body, defs = '<g filter="' .. M.escape(ref) .. '">' .. body .. "</g>", defs .. fill(markup)
    end
    if layer.clipPath then
      clipped = true
      defs = defs .. '<clipPath id="mudart-clip"><path d="' .. M.escape(layer.clipPath) .. '"/></clipPath>'
    end
  elseif not layer.basic then
    -- `basic` is the author's own stand-in; without one the part is drawn bare.
    if layer.mask then skipped.mask = true end
    if layer.filter then skipped.filter = true end
    if layer.clipPath then skipped["clip path"] = true end
  end
  local attrs = ""
  if where.transform ~= "" then attrs = attrs .. ' transform="' .. where.transform .. '"' end
  if where.opacity < 1 then attrs = attrs .. ' opacity="' .. text(round(where.opacity)) .. '"' end
  -- A colour set on a part that has no placeholder for it is inherited by what does not state its own.
  for _, name in ipairs({ "fill", "stroke" }) do
    if set[name] and not used[name] then attrs = attrs .. " " .. name .. '="' .. M.escape(v[name]) .. '"' end
  end
  if attrs ~= "" then body = "<g" .. attrs .. ">" .. body .. "</g>" end
  -- The clip is given in drawing units, so it goes outside what moves the part.
  if clipped then body = '<g clip-path="url(#mudart-clip)">' .. body .. "</g>" end
  local view = text(rect[1]) .. " " .. text(rect[2]) .. " " .. text(rect[3]) .. " " .. text(rect[4])
  return {
    svg = '<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="' .. view .. '">'
      .. defs .. body .. "</svg>",
    x = rect[1], y = rect[2], w = rect[3], h = rect[4],
  }
end

local function merge(a, b)
  local out = {}
  for k, v in pairs(a or {}) do out[k] = v end
  for k, v in pairs(b or {}) do out[k] = v end
  return out
end

--- What to draw now.
--- @param doc table From `read`.
--- @param state table|nil `parts` (id or `tag:<name>` to slot values), `rows` (template id to rows `{ key, value,
--- self, parts = { { ref, attrs } }, clickable }`), `hits` (id or `tag:<name>` to `{ value, name }`, the parts
--- that can be clicked), `states` (names of the document's states, in the order they were set), `animations`
--- (`{ id, at }`, `at` in milliseconds, nil for the last key, or `{ id, stop = true }`; one that starts on load is
--- shown without being listed, at its last key), `ease` (see `sample`) and `draws` ("full", the
--- default, "simple" or "pictures").
--- @return table `viewBox`; `layers` in painting order, each `{ key, x, y, w, h, svg | png }` in drawing units;
--- `hits` in the same order, each `{ ref, key, x, y, w, h, value, name, rows }`, with `path` and `transform` where
--- the click area is a shape and the host draws full SVG, and `play` where a click starts animations; `boxes`, id to `{ x, y, w, h }`; `skipped`, only when
--- something could not be drawn, the sorted names of what was left out.
function M.frame(doc, state)
  state = state or {}
  local rows, hits, draws = state.rows or {}, state.hits or {}, state.draws or "full"
  local ctx = { parts = state.parts or {}, states = {}, animated = {} }
  for _, name in ipairs(state.states or {}) do
    if doc.states[name] then ctx.states[#ctx.states + 1] = doc.states[name] end
  end
  local runs, listed = {}, {}
  for _, run in ipairs(state.animations or {}) do listed[run.id or ""] = true end
  for _, id in ipairs(doc.animationIds) do
    if doc.animations[id].start == "load" and not listed[id] then runs[#runs + 1] = { id = id } end
  end
  for _, run in ipairs(state.animations or {}) do runs[#runs + 1] = run end
  for _, run in ipairs(runs) do
    local a = doc.animations[run.id]
    if a and not run.stop then
      ctx.animated[a.target] = ctx.animated[a.target] or {}
      ctx.animated[a.target][a.slot] = (M.sample(a, run.at, state.ease))
    end
  end
  local skipped = {}
  local out = { viewBox = { doc.viewBox[1], doc.viewBox[2], doc.viewBox[3], doc.viewBox[4] }, layers = {}, hits = {}, boxes = {} }

  local function hit(layer, ref, key, where, more)
    local h = { ref = ref, key = key, x = where.box[1], y = where.box[2], w = where.box[3], h = where.box[4] }
    for k, v in pairs(more or {}) do h[k] = v end
    if layer.hitPath then
      if draws == "full" then
        h.path = layer.hitPath
        if where.transform ~= "" then h.transform = where.transform end
      else
        skipped["hit path"] = true
      end
    end
    out.hits[#out.hits + 1] = h
  end

  local function draw(layer, extra, suffix, row, template)
    local where = placed(layer, ctx, extra)
    if not where then return end
    local item = compose(doc, layer, ctx, extra, where, draws, skipped)
    if item then
      item.key = (layer.id or ("#" .. layer.index)) .. suffix
      out.layers[#out.layers + 1] = item
    end
    if layer.id and suffix == "" then out.boxes[layer.id] = where.box end
    local h = layer.id and hits[layer.id]
    local ref = layer.id
    for _, t in ipairs(layer.tags) do
      if not h and hits["tag:" .. t] then h, ref = hits["tag:" .. t], "tag:" .. t end
    end
    -- What a click on it starts.
    local play, clicked = {}, nil
    for _, id in ipairs(doc.animationIds) do
      local a = doc.animations[id]
      local mine = a.target == layer.id
      for _, t in ipairs(layer.tags) do mine = mine or a.target == "tag:" .. t end
      if a.start == "click" and mine then
        play[#play + 1] = id
        if not clicked or a.target == layer.id then clicked = a.target end
      end
    end
    if #play == 0 then play = nil end
    if row and layer == template and row.clickable then
      hit(layer, template.id, row.key, where, { value = row.value, rows = template.id, name = h and h.name, play = play })
    elseif row and layer == template and not play then
      return
    elseif h or clicked then
      if not h then ref = clicked end
      local value = nil
      if h then value = h.value end
      hit(layer, ref, row and row.key or (value ~= nil and value or layer.id or ref), where,
        { name = h and h.name, rows = row and template.id, play = play })
    end
  end

  for _, layer in ipairs(doc.layers) do
    local template = layer.template
    if not template then
      draw(layer, nil, "", nil, nil)
    elseif layer == template then
      -- The template and what is inside it, once for each row.
      local inside = {}
      for _, l in ipairs(doc.layers) do
        if l.template == template then inside[#inside + 1] = l end
      end
      for i, row in ipairs(rows[template.id] or {}) do
        if i > M.MAX_ROWS then break end
        local extra = {}
        extra[template.id] = row.self
        for _, p in ipairs(row.parts or {}) do
          if p.ref then extra[p.ref] = merge(extra[p.ref], p.attrs) end
        end
        local r = { key = row.key ~= nil and row.key or tostring(i - 1), value = row.value, clickable = row.clickable }
        for _, l in ipairs(inside) do draw(l, extra, "@" .. text(r.key), r, template) end
      end
    end
  end
  local left = {}
  for name in pairs(skipped) do left[#left + 1] = name end
  if #left > 0 then
    table.sort(left)
    out.skipped = left
  end
  return out
end

return M
