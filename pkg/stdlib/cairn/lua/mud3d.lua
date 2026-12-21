-- SPDX-License-Identifier: GPL-3.0-or-later
-- mud3d: 3D models on screen (experimental: .mud3d is not part of any package standard and may change).
--
-- Load once, share everything:
--   * A model is read once for each content, however many ships, windows or paths name it. It is parsed only when
--     first drawn and never changed. Mounted views and `mud3d.model` handles hold it; the last to let go frees it
--     and its drawings.
--   * A view is one ship: angle, size, palette and damage. It holds no geometry.
--   * A drawing is cached by model, rounded angle, level of detail, palette and damage. Views that look the same
--     show the same text. Moving, panning or resizing within a level draws nothing.
--   * Drawing happens in client timer ticks of a bounded length, so many ships never stall input. A view that
--     changes again before its drawing has started gets only the newest.
--   * The most wanted drawing is made first: ships showing nothing (a plain one at once, refined after), then
--     ships that have turned, nearest first; and in idle time the next angle of a turning ship, the angles around
--     a ship asked for with `ring`, and models read ahead with `preload`.
--
-- Two backends, one set of calls:
--   * a host with its own renderer offers `abi.mud3d` (docs/mud3d.md, "Host ABI"): cairn only calls it. A ship is a
--     `mud3d` node; reading, checking, drawing and sharing are the host's.
--   * otherwise, on a host that shows pictures (abi.canvas), cairn reads and draws the model here, as below.
--
-- Here, sharing is within one copy of cairn: a client gives each package its own, so two packages cannot share a
-- model. Only a host's renderer can share one between packages.

local abi = require("cairn.host")
local camera = require("cairn.mud3dcamera")
local core = require("cairn.core")
local element = require("cairn.element")
local errors = require("cairn.errors")
local report = require("cairn.report")
local client = require("cairn.client")
local reader = require("cairn.mud3dmodel")
local draw = require("cairn.mud3ddraw")

local M = {}

local floor, max, min = math.floor, math.max, math.min

local CHUNK = 100 -- faces between two looks at the clock
local READ = 150 -- items of a model file between two looks at the clock
local PARKED = 8 -- files read for views not yet shown, kept so that they are not read again

local COARSE_FROM = 2 -- levels of detail from which a ship showing nothing gets a plain picture first
local AGED = 20 -- ticks after which waiting work goes first, whatever is nearer
local NOW, STALE, REFINE, AHEAD, RING, READING = 1, 2, 3, 4, 5, 6

local entries = {} -- hash -> { hash, text, model, error, refs, paths }; for the host's renderer { hash, source, host, info }
local byPath = {} -- path -> entry, for the entries in use
local parked = {} -- paths of entries nothing holds yet, oldest first, with the entry under each
local frames = {} -- key -> { svg, width, height, faces, bytes, used, hash }
local frameBytes, stamp, limit = 0, 0, nil
local queue, jobs = {}, {} -- work wanted, oldest first; and by key
local ticking, running = nil, false
local mounted, handles = {}, {} -- views on screen, model handles not yet released
local counts = { parses = 0, draws = 0, coarse = 0, ahead = 0, hits = 0, ticks = 0 }

local settings = { budget = 15, interval = 50, clock = abi.clock or (os and os.clock) or nil,
  paint = 150000, -- characters of new pictures a tick may hand the client, which then has to take them in
  coarse = true, ahead = true }

-- ---------------------------------------------------------------------------------------------
-- Models, shared by content.

local function badModel(why) error(errors.CairnError("BAD_MODEL", why), 0) end

-- Whether a source is a file's content rather than its name: JSON text, or the bytes of a .m3b.
local function isContent(source) return string.find(source, "^%s*{") ~= nil or string.byte(source, 1) == 137 end

-- A file's bytes. A package ships a model compiled, so a `.mud3d` that is not there is looked for as `.m3b`.
local function fetch(path, read)
  local ok, bytes = pcall(read or client.fs.read, path)
  if (not ok or type(bytes) ~= "string") and string.find(path, "%.mud3d$") then
    ok, bytes = pcall(read or client.fs.read, (string.gsub(path, "%.mud3d$", ".m3b")))
  end
  if not ok or type(bytes) ~= "string" then badModel("cannot read " .. path) end
  return bytes
end

-- The entry for a path, a file's text or a handle: the one in use when there is one, else a new one that holds
-- only the text until something takes it. With a host renderer the host reads the file, so only its name is kept;
-- `here` asks for cairn's own reading whatever the host has.
local function resolve(source, read, here, hashed)
  if type(source) == "table" and source._entry then
    if here and source._entry.host then badModel("the host holds this model; give its path or text") end
    return source._entry
  end
  if type(source) ~= "string" then badModel("a model is a path, a file's text or a mud3d.model") end
  if abi.mud3d and not here then
    local name = "host:" .. source
    return entries[name] or { hash = name, source = source, host = true, refs = 0, paths = {} }
  end
  local path, text = nil, source
  if not isContent(source) then
    if byPath[source] then return byPath[source] end
    if parked[source] then return parked[source] end
    path = source
    text = hashed and hashed.text or fetch(path, read)
  end
  if #text > reader.LIMITS.bytes then badModel("the file is too large") end
  local hash = hashed and hashed.hash or reader.hash(text)
  local entry = entries[hash]
  if entry then
    if path then
      entry.paths[path] = true
      byPath[path] = entry
    end
    return entry
  end
  entry = { hash = hash, text = text, refs = 0, paths = {} }
  if path then
    entry.paths[path] = true
    parked[path] = entry
    parked[#parked + 1] = path
    if #parked > PARKED then parked[table.remove(parked, 1)] = nil end
  end
  return entry
end

local function unpark(entry)
  for i = #parked, 1, -1 do
    local path = parked[i]
    if entry.paths[path] then
      parked[path] = nil
      table.remove(parked, i)
    end
  end
end

-- Raises when the host refuses a model.
local function acquire(entry)
  local shared = entries[entry.hash]
  if not shared then
    if entry.host then
      local ok, info = pcall(abi.mud3d.load, entry.source)
      if not ok then badModel(client.text(type(info) == "table" and info.message or info)) end
      if type(info) ~= "table" or info.id == nil then badModel("the host did not load the model") end
      entry.info = info
    end
    shared = entry
    entries[entry.hash] = entry
  elseif shared ~= entry then
    for path in pairs(entry.paths) do shared.paths[path] = true end
  end
  for path in pairs(shared.paths) do byPath[path] = shared end
  unpark(shared)
  shared.refs = shared.refs + 1
  return shared
end

local function forget(hash)
  for key, f in pairs(frames) do
    if f.hash == hash then
      frames[key] = nil
      frameBytes = frameBytes - f.bytes
    end
  end
end

local function drop(entry)
  entry.refs = entry.refs - 1
  if entry.refs > 0 then return end
  entries[entry.hash] = nil
  for path in pairs(entry.paths) do byPath[path] = nil end
  forget(entry.hash)
  local waiting = jobs["model " .. entry.hash]
  if waiting then
    jobs[waiting.key] = nil
    for i, j in ipairs(queue) do
      if j == waiting then
        table.remove(queue, i)
        break
      end
    end
  end
  if entry.info then
    pcall(abi.mud3d.unload, entry.info.id)
    entry.info = nil
  end
end

local function finished(entry, ok, result)
  counts.parses = counts.parses + 1
  entry.text, entry.reading = nil, nil
  if not ok then
    entry.error = errors.CairnError("BAD_MODEL", tostring(result))
    error(entry.error, 0)
  end
  entry.model = result
  return result
end

-- Reads a model at once, for a script that asks for it now.
local function parsed(entry)
  if entry.model then return entry.model end
  if entry.error then error(entry.error, 0) end
  return finished(entry, pcall(reader.parse, entry.text))
end

-- Reads some more of a model, so that a large file never holds the client.
local function readMore(entry)
  if entry.error then error(entry.error, 0) end
  local ok, done, model = pcall(function()
    entry.reading = entry.reading or reader.reading(entry.text)
    return entry.reading(READ)
  end)
  if not ok then
    finished(entry, false, done)
  elseif done then
    finished(entry, true, model)
  end
end

-- ---------------------------------------------------------------------------------------------
-- What a view asks for, rounded.

local function finite(v, default)
  v = tonumber(v)
  if v == nil or v ~= v or v > 1e9 or v < -1e9 then return default end
  return v
end

local function isName(v) return type(v) == "string" and #v <= 64 and string.find(v, "^[A-Za-z0-9_%.%-]+$") ~= nil end

--- The drawing a view stands for.
--- @param spec table `heading`, `elevation` (degrees), `size` (width on screen in pixels), `palette`, `damage`
--- (zone names), and to override what the size chooses `lod` (0 to 3) and `step` (1 to 45 degrees).
--- @return table `az`, `el`, `lod`, `palette`, `damage` (sorted zone names) and `key`, the part of a cache key
--- that follows the model's hash.
function M.quantise(spec)
  spec = spec or {}
  local lod = finite(spec.lod, nil)
  if lod then
    lod = max(0, min(3, floor(lod)))
  else
    local size = finite(spec.size, 320)
    lod = 0
    for i = 1, 3 do
      if size >= draw.LEVELS[i].from then lod = i end
    end
  end
  local step = finite(spec.step, nil)
  step = step and max(1, min(45, floor(step))) or draw.LEVELS[lod].turn
  local heading = finite(spec.heading, 35)
  heading = heading - floor(heading / 360) * 360 -- as cairn-js writes it
  local az = floor(heading / step + 0.5) * step
  az = (az - floor(az / 360) * 360) + 0
  local el = floor(max(-90, min(90, finite(spec.elevation, 28))) / step + 0.5) * step
  el = max(-90, min(90, el)) + 0
  local palette = isName(spec.palette) and spec.palette or nil
  local damage, seen = {}, {}
  if type(spec.damage) == "table" then
    for _, zone in ipairs(spec.damage) do
      if isName(zone) and not seen[zone] and #damage < 64 then
        seen[zone] = true
        damage[#damage + 1] = zone
      end
    end
  end
  table.sort(damage)
  return { az = az, el = el, lod = lod, palette = palette, damage = damage,
    key = core.numstr(az) .. "|" .. core.numstr(el) .. "|" .. lod .. "|" .. (palette or "") .. "|" .. table.concat(damage, ",") }
end

local function drawing(q)
  local damage = {}
  for _, zone in ipairs(q.damage) do damage[zone] = true end
  return { az = q.az, el = q.el, lod = q.lod, palette = q.palette, damage = damage }
end

-- ---------------------------------------------------------------------------------------------
-- Drawings, shared by key. No limit unless one is set; then the least recently used go first. A view keeps what
-- it shows whether or not the cache still has it.

local function trim()
  while limit and frameBytes > limit do
    local oldest, key = nil, nil
    for k, f in pairs(frames) do
      if not oldest or f.used < oldest.used then oldest, key = f, k end
    end
    if not oldest then return end
    frames[key] = nil
    frameBytes = frameBytes - oldest.bytes
  end
end

local function touch(f)
  stamp = stamp + 1
  f.used = stamp
end

local function store(key, entry, result)
  local f = { svg = result.svg, width = result.width, height = result.height, faces = result.faces, bytes = #result.svg,
    hash = entry.hash }
  touch(f)
  if entries[entry.hash] then
    frames[key] = f
    frameBytes = frameBytes + f.bytes
    trim()
  end
  return f
end

-- ---------------------------------------------------------------------------------------------
-- Pictures on screen. A view shows one drawing. On a host whose canvas keeps hidden layers (`abi.canvasHidden`,
-- Mudlet) it also keeps the one it showed before, the next one of a turn and those of a ring ready out of sight, so
-- that going to one of them only swaps which is seen. Layers keep their names, so the host restyles nothing.

local function paintView(view)
  local current = view._frame
  if not current then return end
  local layers = {}
  if not abi.canvasHidden then
    layers[1] = { key = "m", x = 0, y = 0, w = current.width, h = current.height, svg = current.svg }
  else
    local want = { [view._shown] = current }
    if view._prev then want[view._prev.key] = view._prev.frame end
    if view._next then want[view._next.key] = view._next.frame end
    for key, f in pairs(view._kept) do want[key] = f end
    local slots, taken = view._slots, {}
    for key, slot in pairs(slots) do
      if want[key] then taken[slot] = key else slots[key] = nil end
    end
    local fresh = {}
    for key in pairs(want) do
      if not slots[key] then fresh[#fresh + 1] = key end
    end
    table.sort(fresh, function(a, b) return a == view._shown or (b ~= view._shown and a < b) end)
    local slot = 1
    for _, key in ipairs(fresh) do
      while taken[slot] do slot = slot + 1 end
      slots[key], taken[slot] = slot, key
    end
    local names = {}
    for n in pairs(taken) do names[#names + 1] = n end
    table.sort(names)
    for i, n in ipairs(names) do
      local key = taken[n]
      layers[i] = { key = n == 1 and "m" or ("m" .. n), x = 0, y = 0, w = current.width, h = current.height,
        svg = want[key].svg, reuse = true, hidden = key ~= view._shown or nil }
    end
  end
  core.batch(function()
    view:_set("viewBox", { 0, 0, current.width, current.height })
    view:_set("layers", layers)
  end)
end

local function show(view, key, f)
  if view._shown and view._shown ~= key and not view._coarse then
    view._prev = { key = view._shown, frame = view._frame }
  end
  view._shown, view._frame, view._coarse = key, f, key ~= view._want
  if view._next and view._next.key == key then view._next = nil end
  if view._prev and view._prev.key == key then view._prev = nil end
  paintView(view)
end

-- ---------------------------------------------------------------------------------------------
-- The work. A drawing job has `waiters` (ships that will show it) and `idle` (ships that would like it ready); a
-- reading job has `calls` or a file still to be read for `preload`.

local request, schedule, plan

local function remove(job)
  jobs[job.key] = nil
  for i, j in ipairs(queue) do
    if j == job then
      table.remove(queue, i)
      return
    end
  end
end

local function add(job)
  job.born = counts.ticks
  jobs[job.key] = job
  queue[#queue + 1] = job
  return job
end

local function without(list, item)
  for i, v in ipairs(list) do
    if v == item then
      table.remove(list, i)
      return
    end
  end
end

local function unused(job) return job.waiters and #job.waiters == 0 and #job.idle == 0 end

local function detach(view)
  local job = view._job
  if not job then return end
  view._job = nil
  without(job.waiters, view)
  if unused(job) then remove(job) end
end

local function rest(view)
  local job = view._idle
  if not job then return end
  view._idle = nil
  without(job.idle, view)
  if unused(job) then remove(job) end
end

-- A ship's width on screen, in pixels.
local function across(view)
  local stage = view._stage
  if stage then return view._across * stage._pixels / stage._box[3] end
  return finite(view._look.size, 320)
end

-- How near a ship is: one with a ring is the one being looked at; then its depth on a stage; then its size.
local function weight(view)
  return (view._look.ring and 1e12 or 0) + view._depth * 1e6 + min(across(view), 1e5)
end

local function rank(job)
  local class, near = READING, 0
  if job.waiters then
    for _, view in ipairs(job.waiters) do
      local c = (not view._shown and NOW) or ((view._coarse and view._want == job.key) and REFINE) or STALE
      class = min(class, c)
      near = max(near, weight(view))
    end
    if class == READING and job.idle[1] then
      class = job.idle[1]._look.ring and RING or AHEAD
      near = weight(job.idle[1])
    end
    -- A ship far away is not starved by nearer ones that never stop turning.
    if class <= REFINE and counts.ticks - job.born > AGED then
      class, near = min(class, STALE), 1e15 - job.born
    end
  end
  return class, near
end

local function pick()
  local best, class, near = nil, nil, nil
  for _, job in ipairs(queue) do
    local c, n = rank(job)
    if not best or c < class or (c == class and n > near) then best, class, near = job, c, n end
  end
  return best, class
end

local function failed(job, err)
  remove(job)
  for _, view in ipairs(job.waiters or {}) do view._job = nil end
  for _, view in ipairs(job.idle or {}) do view._idle = nil end
  local why = client.text(type(err) == "table" and err.message or err)
  client.log("error", "cairn.mud3d: " .. why)
  for _, call in ipairs(job.calls or {}) do pcall(call, why) end
  if job.fail then job.fail(why) end
end

-- A drawing is done: the ships waiting show it, those that wanted it ready keep it.
local function drawn(job)
  local f = store(job.key, job.entry, draw.result(job.state))
  if job.coarse then
    counts.coarse = counts.coarse + 1
  elseif #job.waiters > 0 then
    counts.draws = counts.draws + 1
  else
    counts.ahead = counts.ahead + 1
  end
  remove(job)
  for _, view in ipairs(job.waiters) do
    view._job = nil
    show(view, job.key, f)
    -- It may have turned again while this one, already started, was being finished; or this was the plain one.
    if view._want ~= job.key then
      view._want = nil
      request(view)
    else
      plan(view)
    end
  end
  for _, view in ipairs(job.idle) do
    view._idle = nil
    -- not when a limit has already dropped it: it would be drawn again and again
    if frames[job.key] then plan(view) end
  end
  return f.bytes
end

-- One slice of a job: some of a file, of a model, or of a drawing. Returns the size of a finished picture.
local function work(job)
  if job.fetch then
    job.fetch(job)
    return 0
  end
  local entry = job.entry
  if not entry.model then
    readMore(entry)
  elseif job.calls then
    remove(job)
    for _, call in ipairs(job.calls) do
      local ok, err = pcall(call)
      if not ok then client.log("error", "cairn.mud3d: " .. client.text(err)) end
    end
  elseif not job.state then
    job.state = draw.begin(entry.model, job.view)
  elseif draw.step(job.state, CHUNK) then
    return drawn(job)
  end
  return 0
end

local function slice(job)
  local ok, size = pcall(work, job)
  if ok then return size end
  failed(job, size)
  return 0
end

local function tick()
  ticking = nil
  counts.ticks = counts.ticks + 1
  local clock = settings.clock
  local start, spent, painted = clock and clock(), 0, 0
  running = true
  core.batch(function()
    local job, class = nil, nil
    while queue[1] do
      -- chosen again only when the last is finished or gone: choosing looks at every job
      if not job or jobs[job.key] ~= job then job, class = pick() end
      local size = slice(job)
      if clock then
        spent = (clock() - start) * 1000
      else
        spent = spent + 3
      end
      painted = painted + size
      -- One picture made ahead of need at a time: the client still has to take it in.
      if spent >= settings.budget or painted >= settings.paint or (size > 0 and (class == AHEAD or class == RING)) then break end
    end
  end)
  running = false
  schedule()
end

local function timed() return client.client.can("timers") end

schedule = function()
  if ticking ~= nil or running or not queue[1] then return end
  if timed() then
    ticking = client.timer.after(settings.interval, tick)
  else
    running = true
    while queue[1] do slice((pick())) end
    running = false
  end
end

local function drawingJob(key, entry, spec)
  return jobs[key] or add({ key = key, entry = entry, view = spec, waiters = {}, idle = {} })
end

-- The angles of a ring, widest gaps first, so that it turns at once and gets smoother.
local function ringAngles(step)
  local out, seen = {}, {}
  local n = max(1, floor(360 / step))
  for _, stride in ipairs({ 16, 8, 4, 2, 1 }) do
    for i = 0, n - 1, stride do
      if not seen[i] then
        seen[i] = true
        out[#out + 1] = i * step
      end
    end
  end
  return out
end

local function keyAt(view, q, az, el)
  local spec = { heading = az, elevation = el, lod = q.lod, step = view._look.step, palette = q.palette, damage = q.damage }
  local other = M.quantise(spec)
  return view._entry.hash .. "|" .. other.key, other
end

-- What a ship that is up to date would like ready, one drawing at a time: the rest of its ring, or the next angle of
-- a turn.
plan = function(view)
  if not view._held or view._kind ~= "svg" or view._shown ~= view._want or not view._q or not timed() then
    return
  end
  local q, wanted, spec = view._q, nil, nil
  if view._look.ring then
    local step = finite(view._look.step, nil)
    step = step and max(1, min(45, floor(step))) or draw.LEVELS[q.lod].turn
    local signature = q.el .. "|" .. q.lod .. "|" .. step .. "|" .. (q.palette or "") .. "|" .. table.concat(q.damage, ",")
    if view._ring ~= signature then
      view._ring, view._kept, view._angles, view._ringAt = signature, {}, ringAngles(step), 0
    end
    local added = false
    while view._ringAt < #view._angles and not wanted do
      local key, other = keyAt(view, q, view._angles[view._ringAt + 1], q.el)
      local f = frames[key]
      if f then
        view._ringAt = view._ringAt + 1
        touch(f)
        if abi.canvasHidden then
          view._kept[key], added = f, true
        end
      else
        wanted, spec = key, drawing(other)
      end
    end
    if added then paintView(view) end
  elseif settings.ahead and view._turn then
    local key, other = keyAt(view, q, q.az + view._turn[1], q.el + view._turn[2])
    if key ~= view._shown then
      local f = frames[key]
      if not f then
        wanted, spec = key, drawing(other)
      elseif abi.canvasHidden and not (view._next and view._next.key == key) then
        view._next = { key = key, frame = f }
        paintView(view)
      end
    end
  end
  if not wanted then
    rest(view)
    return
  end
  if view._idle and view._idle.key == wanted then return end
  rest(view)
  local job = drawingJob(wanted, view._entry, spec)
  job.idle[#job.idle + 1] = view
  view._idle = job
  schedule()
end

-- A turn that goes on the same way twice is expected to go on.
local function turning(view, q)
  local last = view._q
  view._turn = nil
  if not last then return end
  local daz = (q.az - last.az + 540) % 360 - 180
  local del = q.el - last.el
  local same = view._last and view._last[1] * daz >= 0 and view._last[2] * del >= 0
  if (daz ~= 0 or del ~= 0) and daz >= -45 and daz <= 45 and del >= -45 and del <= 45 then
    view._last = { daz, del }
    if same then view._turn = { daz, del } end
  else
    view._last = nil
  end
end

-- Brings a mounted view up to date: nothing when its rounded view has not changed.
request = function(view)
  local q = M.quantise(view:_asked())
  local entry = view._entry
  local key = entry.hash .. "|" .. q.key
  if key == view._want then return end
  if not view._q or view._q.key ~= q.key then turning(view, q) end
  view._want, view._q = key, q
  if view._idle and view._idle.key ~= key then rest(view) end
  if key == view._shown then
    detach(view)
    view._coarse = false
    plan(view)
    return
  end
  local f = frames[key]
  if f then
    detach(view)
    rest(view)
    counts.hits = counts.hits + 1
    touch(f)
    show(view, key, f)
    plan(view)
    return
  end
  -- A drawing already started is finished and shown first, so a ship that never stops turning is still drawn.
  if view._job and view._job.state then return end
  detach(view)
  local wanted, spec, coarse = key, drawing(q), nil
  if not view._shown and settings.coarse and q.lod >= COARSE_FROM and timed() then
    -- Something to see at once: the same view, plain. The full one follows when no ship is waiting for its first.
    local plain = M.quantise({ heading = q.az, elevation = q.el, lod = 0, step = 1, palette = q.palette, damage = q.damage })
    local low = entry.hash .. "|" .. plain.key
    if frames[low] then
      show(view, low, frames[low])
    else
      wanted, spec, coarse = low, drawing(plain), true
    end
  end
  local job = drawingJob(wanted, entry, spec)
  job.coarse = coarse
  rest(view)
  job.waiters[#job.waiters + 1] = view
  view._job = job
  schedule()
end

-- Reads a model in idle ticks, then calls `done()`; `done(message)` when it cannot be read.
local function reading(entry, done)
  local key = "model " .. entry.hash
  local job = jobs[key] or add({ key = key, entry = entry, calls = {} })
  job.calls[#job.calls + 1] = done
  schedule()
end

-- ---------------------------------------------------------------------------------------------
-- Views.

local CHANGES = { "heading", "elevation", "size", "palette", "damage", "lod", "step", "ring", "depth" }

local function backend()
  if abi.mud3d then return "host", "mud3d" end
  if abi.canvas then return "svg", "canvas" end
  return "text", "label"
end

--- One ship on screen. Make one with `mud3d.view`, or `stage:add`.
local View = core.class(element.Element)
M.View = View

function View:_init(spec, stage)
  local kind, widget = backend()
  local entry = resolve(spec.model, spec.read)
  local rest = core.omit(spec, "model", "heading", "elevation", "size", "palette", "damage", "lod", "step", "ring", "depth",
    "x", "y", "read")
  rest.alt = rest.alt or (entry.model and entry.model.title) or "3D model"
  if kind == "text" then
    report.reportDegraded("widget", "mud3d", "unsupported_widget")
    rest.text = rest.alt
    rest.alt = nil
  end
  element.Element._init(self, "mud3d", widget, rest)
  self._kind, self._entry, self._stage = kind, entry, stage
  self._look = {}
  for _, k in ipairs(CHANGES) do self._look[k] = spec[k] end
  self._depth = max(-1000, min(1000, finite(spec.depth, 0)))
  self._slots, self._kept = {}, {}
  if stage then
    self._x, self._y = finite(spec.x, 0), finite(spec.y, 0)
    self._across = max(0, finite(spec.size, stage._box[3] / 8))
    self:_set("anchor", self.id)
  end
  if kind == "svg" then
    local level = draw.LEVELS[M.quantise(self:_asked()).lod]
    self:_set("viewBox", { 0, 0, level.width, level.height })
  end
end

--- @internal What is asked for now: on a stage the size on screen follows the stage's scale.
function View:_asked()
  local look, stage = self._look, self._stage
  if not stage then return look end
  local out = core.copy(look)
  out.size = self._across * stage._pixels / stage._box[3]
  return out
end

-- Sends one prop of a `mud3d` node, only when it changes.
local function put(view, prop, value)
  local old = view._props[prop]
  if type(value) == "table" and type(old) == "table" and table.concat(value, ",") == table.concat(old, ",") then return end
  if old ~= value then view:_set(prop, value) end
end

--- @internal
function View:_refresh()
  if not self._held then return end
  if self._kind == "svg" then
    request(self)
  elseif self._kind == "host" then
    -- The host rounds the view and picks the level of detail; cairn passes on what was asked.
    local look = self:_asked()
    local q = M.quantise(look)
    local lod = finite(look.lod, nil)
    local step = finite(look.step, nil)
    core.batch(function()
      put(self, "model", self._entry.info.id)
      put(self, "heading", finite(look.heading, nil))
      put(self, "elevation", finite(look.elevation, nil))
      put(self, "pixels", finite(look.size, 320))
      put(self, "palette", q.palette)
      put(self, "damage", q.damage[1] and q.damage or nil)
      put(self, "lod", lod and q.lod or nil)
      put(self, "step", step and max(1, min(45, floor(step))) or nil)
    end)
  end
end

--- Changes how the ship looks. Only a change of the rounded angle, level of detail, palette or damage draws
--- anything.
--- @param changes table Any of `heading`, `elevation`, `size`, `palette`, `damage`, `lod`, `step`, `ring`, `depth`.
--- `false` puts one back to its default. On a stage `size` is in the stage's units.
--- @return View This view.
function View:update(changes)
  for _, k in ipairs(CHANGES) do
    local v = changes[k]
    if v ~= nil then
      if v == false then v = nil end
      if k == "size" and self._stage then
        self._across = max(0, finite(v, self._across))
        self._stage:_place()
      elseif k == "depth" then
        local depth = max(-1000, min(1000, finite(v, 0)))
        if depth ~= self._depth then
          self._depth = depth
          if self._stage then self._stage:_place() end
        end
      else
        self._look[k] = v
        if k == "ring" and not v then
          self._ring, self._kept, self._angles = nil, {}, nil
          if self._held and self._kind == "svg" then
            rest(self)
            paintView(self)
          end
        end
      end
    end
  end
  self:_refresh()
  if changes.ring then plan(self) end
  return self
end

--- Turns the ship: `heading` 0 is seen from ahead, 90 from starboard; `elevation` 90 from above.
--- @return View This view.
function View:turn(heading, elevation)
  return self:update({ heading = heading, elevation = elevation })
end

--- Moves a ship on its stage. Nothing is drawn again.
--- @param x number The ship's centre, in the stage's units.
--- @param y number
--- @return View This view.
function View:move(x, y)
  if not self._stage then error(errors.CairnError("BAD_ARGUMENT", "only a ship on a stage can be moved"), 2) end
  self._x, self._y = finite(x, self._x), finite(y, self._y)
  self._stage:_place()
  return self
end

--- Sets the ship's width: on a stage in its units, else in screen pixels. Drawn again only when that crosses
--- into another level of detail.
--- @return View This view.
function View:resize(size)
  return self:update({ size = size })
end

--- Says how near a ship on a stage is: a higher number is drawn over a lower one, and is drawn first when several
--- wait. Ships of the same depth keep the order they were added in. Nothing is drawn again.
--- @param depth number -1000 to 1000; 0 to begin with.
--- @return View This view.
function View:depth(depth)
  return self:update({ depth = depth })
end

--- Keeps this ship's pictures all round ready, drawn in idle time, so that turning it costs nothing: for the one
--- ship being looked at. It costs memory and a second or so of idle work, and is dropped by `ring(false)`. A host's
--- own renderer is not told: it keeps what it keeps.
--- @param on boolean
--- @return View This view.
function View:ring(on)
  return self:update({ ring = on and true or false })
end

--- Removes the ship and lets go of its model. A destroyed view cannot be shown again.
function View:destroy()
  self._destroyed = true
  self:dispose()
end

--- @internal
function View:_hold()
  if self._held or self._destroyed or self._kind == "text" then return end
  local ok, entry = pcall(acquire, self._entry)
  if not ok then
    client.log("error", "cairn.mud3d: " .. client.text(type(entry) == "table" and entry.message or entry))
    return
  end
  self._entry = entry
  self._held = true
  mounted[self] = true
  self:_refresh()
end

--- @internal
function View:_mount(tree)
  element.Element._mount(self, tree)
  core.registry[self.id] = self
  self:_hold()
end

--- @internal
function View:_unmount()
  element.Element._unmount(self)
  core.registry[self.id] = nil
  if not self._held then return end
  detach(self)
  rest(self)
  self._held, self._want, self._shown, self._frame, self._q, self._coarse = false, nil, nil, nil, nil, nil
  self._prev, self._next, self._turn, self._last, self._ring, self._angles = nil, nil, nil, nil, nil, nil
  self._slots, self._kept = {}, {}
  self._props.layers = nil
  self._props.model = nil
  mounted[self] = nil
  drop(self._entry)
end

--- Whether this host can show models: with its own renderer, or as pictures cairn draws.
--- @return boolean
function M.available()
  return abi.mud3d ~= nil or abi.canvas == true
end

--- A ship to put in any window or container.
--- @param spec table `model` (a path, a file's text or a `mud3d.model`), `heading`, `elevation`, `size` (its
--- width on screen in pixels, which chooses the level of detail; default 320), `palette` (a faction the model
--- has), `damage` (zone names), `lod`, `step`, `ring`, `read` (as for `mudart.load`), and element props and layout
--- hints.
--- @return View The view. Its model is read when it is shown and freed when it is closed.
--- @raise `BAD_MODEL` when the file cannot be read. A file that proves not to be a model is logged when drawn.
--- @degrades A label with the alternative text, on a host that cannot show pictures.
--- @usage local ship = cairn.mud3d.view({ model = "models/cruiser.mud3d", heading = 40, size = 400 })
--- window:add(ship)
--- ship:turn(55)
function M.view(spec)
  return View.new(spec or {})
end

-- ---------------------------------------------------------------------------------------------
-- A stage: many ships, each its own picture at a place.

--- A flat space with ships in it. Each ship is a picture of its own, so moving one, or panning them all, only
--- places pictures that are already drawn. Make one with `mud3d.stage`.
local Stage = core.class(element.Container)
M.Stage = Stage

function Stage:_init(spec)
  local width, height = max(1, finite(spec.width, 1000)), max(1, finite(spec.height, 750))
  local canvas = abi.canvas == true
  element.Container._init(self, "mud3dstage", canvas and "canvas" or "stack",
    core.omit(spec, "width", "height", "pixels", "backdrop"))
  self._canvas = canvas
  self._box = { 0, 0, width, height }
  self._ratio = height / width
  self._pixels = max(1, finite(spec.pixels, width))
  if canvas then
    self:_set("viewBox", { 0, 0, width, height })
    self:_set("boxes", {})
  else
    self._layout.dir = "col"
  end
  self._size = { width, height }
  if spec.backdrop then self:backdrop(spec.backdrop) end
end

--- @internal
function Stage:_paintBackdrop()
  local b = self._backdrop
  if not b then
    if self._props.layers then self:_set("layers", {}) end
    return
  end
  local r = b.fixed and self._box or { finite(b.x, 0), finite(b.y, 0), finite(b.w, self._size[1]), finite(b.h, self._size[2]) }
  self:_set("layers", { { key = "backdrop", x = r[1], y = r[2], w = r[3], h = r[4], svg = b.svg, png = b.png,
    reuse = abi.canvasHidden } })
end

--- A picture behind the ships: a star field, a grid, range rings. Setting, changing and removing it draws no ship.
--- @param spec table|nil `svg` (a whole SVG document) or `png` (a picture file of the package); `x`, `y`, `w`, `h`
--- in the stage's units (the whole stage), or `fixed = true` to keep it still on screen while the stage pans and
--- zooms. nil removes it.
--- @return Stage This stage.
--- @degrades Nothing is shown on a host without pictures.
function Stage:backdrop(spec)
  local good = type(spec) == "table" and (type(spec.svg) == "string" or type(spec.png) == "string")
  if spec and not good then error(errors.CairnError("BAD_ARGUMENT", "a backdrop has svg or png"), 2) end
  self._backdrop = good and { svg = spec.svg, png = spec.png, x = spec.x, y = spec.y, w = spec.w, h = spec.h,
    fixed = spec.fixed and true or false } or nil
  if self._canvas then self:_paintBackdrop() end
  return self
end

--- @internal Sends the ships' places, once for all the changes of a turn.
function Stage:_place()
  if not self._canvas or self._placing then return end
  self._placing = true
  core.defer(function()
    self._placing = false
    local boxes = {}
    for _, v in ipairs(self.children) do
      if v._stage == self then
        local w = v._across
        local h = w * 0.75
        boxes[v.id] = { v._x - w / 2, v._y - h / 2, w, h }
        -- a fifth number is how near it is (canvas contract: higher is painted over lower)
        if v._depth ~= 0 then boxes[v.id][5] = v._depth end
      end
    end
    self:_set("boxes", boxes)
  end)
end

--- Puts a ship on the stage.
--- @param spec table As for `mud3d.view`, with `x` and `y` (its centre) and `size` (its width), in the stage's
--- units.
--- @return View The ship.
function Stage:add(spec)
  if core.isa(spec, element.Element) or type(spec) == "string" then return element.Container.add(self, spec) end
  local view = View.new(spec or {}, self)
  element.Container.add(self, view)
  self:_place()
  return view
end

--- Takes a ship off the stage.
--- @return Stage This stage.
function Stage:remove(view)
  element.Container.remove(self, view)
  self:_place()
  return self
end

--- Shows another part of the stage. A change of `width` is a zoom, which may change ships' level of detail.
--- @param x number The left edge, in the stage's units.
--- @param y number The top edge.
--- @param width number|nil The width shown; the height keeps the stage's proportions.
--- @return Stage This stage.
function Stage:look(x, y, width)
  local box = self._box
  local w = max(1e-3, finite(width, box[3]))
  local zoomed = w ~= box[3]
  self._box = { finite(x, box[1]), finite(y, box[2]), w, w * self._ratio }
  core.batch(function()
    if self._canvas then
      self:_set("viewBox", core.copy(self._box))
      if self._backdrop and self._backdrop.fixed then self:_paintBackdrop() end
    end
    if zoomed then
      for _, v in ipairs(self.children) do
        if v._stage == self then v:_refresh() end
      end
    end
  end)
  return self
end

--- Moves what is shown by (`dx`, `dy`). No ship is drawn or placed again.
--- @return Stage This stage.
function Stage:pan(dx, dy)
  return self:look(self._box[1] + finite(dx, 0), self._box[2] + finite(dy, 0))
end

--- Says how wide the stage now is on screen, in pixels, which chooses the ships' level of detail.
--- @return Stage This stage.
function Stage:screen(pixels)
  self._pixels = max(1, finite(pixels, self._pixels))
  core.batch(function()
    for _, v in ipairs(self.children) do
      if v._stage == self then v:_refresh() end
    end
  end)
  return self
end

--- Removes the stage and every ship on it.
function Stage:destroy()
  local ships = {}
  for i, v in ipairs(self.children) do ships[i] = v end
  core.batch(function()
    for _, v in ipairs(ships) do
      if v.destroy then v:destroy() end
    end
  end)
  self:dispose()
end

--- @internal
function Stage:_mount(tree)
  core.registry[self.id] = self
  element.Container._mount(self, tree)
end

--- @internal
function Stage:_unmount()
  element.Container._unmount(self)
  core.registry[self.id] = nil
end

--- A stage for many ships.
--- @param spec table `width` and `height` (its units; default 1000 by 750), `pixels` (its width on screen;
--- default `width`), `backdrop` (as for `stage:backdrop`), and element props and layout hints.
--- @return Stage The stage.
--- @usage local s = cairn.mud3d.stage({ width = 1000, height = 750 })
--- window:add(s)
--- local enemy = s:add({ model = "models/karath-raider.mud3d", x = 300, y = 200, size = 120, heading = 210 })
--- enemy:move(320, 200) -- nothing is drawn again
--- s:pan(50, 0)
function M.stage(spec)
  return Stage.new(spec or {})
end

-- ---------------------------------------------------------------------------------------------
-- Models held by a script, and the library's own settings.

--- A model a script holds on to, so that it stays read while no ship shows it. Make one with `mud3d.model`.
local Model = core.class(nil)
M.Model = Model

function Model:_init(entry)
  self._entry = entry
  self.hash = entry.info and entry.info.hash or entry.hash
end

--- Reads the model now, if it has not been, and tells what is in it.
--- @return table `name`, `title`, `zones` and `palettes` (sorted names), `faces`, `vertices` and `view`
--- (`heading`, `elevation` the file suggests).
--- @raise `BAD_MODEL`
function Model:info()
  local entry = self._entry
  if not entry then badModel("the model was released") end
  if entry.host then
    local i = entry.info
    return { name = i.name, title = i.title, zones = core.copy(i.zones or {}), palettes = core.copy(i.palettes or {}),
      faces = i.faces, vertices = i.vertices, view = core.copy(i.view or { heading = 35, elevation = 28 }) }
  end
  local m = parsed(entry)
  return { name = m.name, title = m.title, zones = core.copy(m.zones), palettes = core.copy(m.paletteNames), faces = m.faces,
    vertices = m.vertices, view = { heading = m.view[1], elevation = m.view[2] } }
end

--- Calls `fn` with what `info` tells once the model has been read, reading it in idle ticks: nothing waits. `fn` gets
--- nil and the reason for a file that is not a model. A model released first calls nothing.
--- @param fn function `fn(info)` or `fn(nil, message)`.
--- @return Model This handle.
--- @usage cairn.mud3d.model("models/cruiser.mud3d"):ready(function(info) echo(info.title) end)
function Model:ready(fn)
  local entry = self._entry
  if not entry then badModel("the model was released") end
  if entry.host or entry.model then
    fn(self:info())
  elseif entry.error then
    fn(nil, entry.error.message)
  else
    reading(entry, function(why)
      if not self._entry then return end
      if why then fn(nil, why) else fn(self:info()) end
    end)
  end
  return self
end

--- Lets go. The model and its drawings are freed when no view shows it. Safe to call twice.
function Model:release()
  local entry = self._entry
  if not entry then return end
  self._entry = nil
  handles[self] = nil
  drop(entry)
end

--- Holds a model. The same content is held once, whatever it is called.
--- @param source string A path or the file's text.
--- @param opts table|nil `read(path)`.
--- @return Model The handle; give it as `model` to views, and `release` it when done.
--- @raise `BAD_MODEL`
--- @usage local cruiser = cairn.mud3d.model("models/cruiser.mud3d")
function M.model(source, opts)
  local handle = Model.new(acquire(resolve(source, opts and opts.read)))
  handles[handle] = true
  return handle
end

-- The next file of a preload: read, then hashed and held, a slice at a time.
local function fetching(group, i)
  local source = group._sources[i]
  local function ended(why)
    if group._released then return end
    if why then group.errors[#group.errors + 1] = why end
    group.pending = group.pending - 1
    if group.pending == 0 and group._done then
      local ok, err = pcall(group._done, group.handles, group.errors)
      if not ok then client.log("error", "cairn.mud3d: " .. client.text(err)) end
    end
  end
  local function held(entry)
    local handle = Model.new(acquire(entry))
    handles[handle] = true
    group.handles[i] = handle
    handle:ready(function(_, why) ended(why) end)
  end
  local function text(why) return tostring(type(why) == "table" and why.message or why) end
  if type(source) ~= "string" or abi.mud3d or isContent(source) or byPath[source] or parked[source] then
    local ok, why = pcall(function() held(resolve(source, group._read)) end)
    if not ok then ended(text(why)) end
    return
  end
  local bytes, hashing
  local job
  job = add({ key = "file " .. tostring(group) .. " " .. i, fail = ended, fetch = function()
    if not bytes then
      bytes = fetch(source, group._read)
      if #bytes > reader.LIMITS.bytes then badModel("the file is too large") end
      hashing = reader.hashing(bytes)
      return
    end
    local done, hash = hashing(READ * 4)
    if done then
      remove(job)
      held(resolve(source, group._read, nil, { text = bytes, hash = hash }))
    end
  end })
  group._jobs[#group._jobs + 1] = job
end

--- Models read ahead, held until `release`. Make one with `mud3d.preload`.
local Preload = core.class(nil)
M.Preload = Preload

function Preload:_init(sources, opts)
  self._sources, self._read, self._done = sources, opts.read, opts.done
  self._jobs, self.handles, self.errors = {}, {}, {}
  self.pending = #sources
end

--- Stops reading and lets go of every model. Safe to call twice.
function Preload:release()
  if self._released then return end
  self._released = true
  handles[self] = nil
  for _, job in ipairs(self._jobs) do
    if jobs[job.key] == job then remove(job) end
  end
  for _, handle in pairs(self.handles) do handle:release() end
  self.pending = 0
end

--- Reads models before they are needed, in idle ticks, so that a ship appears at once and nothing waits: do it at
--- login for the classes that can turn up. Each file is read, and then parsed a little at a time.
--- @param sources table|string Paths or file contents.
--- @param opts table|nil `read(path)`, and `done(handles, errors)` called when every one is read or refused.
--- @return Preload Holds the models; `release` it to let them go. `pending` counts those not yet read.
--- @usage local fleet = cairn.mud3d.preload({ "models/cruiser.m3b", "models/raider.m3b" })
function M.preload(sources, opts)
  if type(sources) ~= "table" then sources = { sources } end
  local group = Preload.new(core.copy(sources), opts or {})
  handles[group] = true
  if group.pending == 0 and group._done then group._done(group.handles, group.errors) end
  for i = 1, #group._sources do fetching(group, i) end
  schedule()
  return group
end

--- The drawing of one view, made now by cairn's own renderer, for a script that shows SVG itself. It is cached
--- while the model is held. cairn-lua only.
--- @param spec table As for `mud3d.view`.
--- @return table `svg`, `width`, `height`, `faces` and `key`.
--- @raise `BAD_MODEL`
function M.svg(spec)
  local entry = acquire(resolve(spec.model, spec.read, true))
  local ok, out = pcall(function()
    local q = M.quantise(spec)
    local key = entry.hash .. "|" .. q.key
    local f = frames[key]
    if f then
      counts.hits = counts.hits + 1
      touch(f)
    else
      local state = draw.begin(parsed(entry), drawing(q))
      while not draw.step(state, 1000) do end
      f = store(key, entry, draw.result(state))
      counts.draws = counts.draws + 1
    end
    return { svg = f.svg, width = f.width, height = f.height, faces = f.faces, key = key }
  end)
  drop(entry)
  if not ok then error(out, 0) end
  return out
end

--- Sets a limit, in bytes, on cached drawings. There is none to begin with.
--- @param bytes number|nil The limit, or nil for none.
function M.limit(bytes)
  limit = tonumber(bytes)
  trim()
  if abi.mud3d and abi.mud3d.configure then abi.mud3d.configure({ limit = limit or 0 }) end
end

--- Tunes the drawing ticks.
--- @param opts table `budget` (milliseconds of drawing a tick, default 15), `interval` (milliseconds between
--- ticks, default 50, the shortest a client's timer is), `clock` (a function giving seconds), `paint` (characters of
--- new pictures a tick hands the client, default 150000), `coarse` (false: no plain first picture) and `ahead` (false:
--- do not draw the next angle of a turning ship early).
function M.configure(opts)
  settings.budget = max(0, finite(opts.budget, settings.budget))
  settings.interval = max(1, finite(opts.interval, settings.interval))
  if opts.clock then settings.clock = opts.clock end
  settings.paint = max(1, finite(opts.paint, settings.paint))
  if opts.coarse ~= nil then settings.coarse = opts.coarse and true or false end
  if opts.ahead ~= nil then settings.ahead = opts.ahead and true or false end
  if abi.mud3d and abi.mud3d.configure then
    abi.mud3d.configure({ budget = settings.budget, interval = settings.interval })
  end
end

--- What is held and what has been done: `models`, `views`, `frames`, `bytes` (of cached drawings), `queued` (jobs
--- waiting), and counts since the start of `parses`, `draws` (drawings a ship waited for), `coarse` (plain first
--- pictures), `ahead` (drawn before they were needed), `hits` (drawings shared from the cache) and `ticks`.
function M.stats()
  local out = { models = 0, views = 0, frames = 0, bytes = frameBytes, queued = #queue }
  for _ in pairs(entries) do out.models = out.models + 1 end
  for _ in pairs(mounted) do out.views = out.views + 1 end
  for _ in pairs(frames) do out.frames = out.frames + 1 end
  for k, v in pairs(counts) do out[k] = v end
  return out
end

--- Frees everything: every view is destroyed, every handle released, the cache emptied and the timer stopped. A
--- package that stops need not call it: its client removes its windows and timers.
function M.release()
  local views = {}
  for v in pairs(mounted) do views[#views + 1] = v end
  core.batch(function()
    for _, v in ipairs(views) do v:destroy() end
  end)
  local held = {}
  for h in pairs(handles) do held[#held + 1] = h end
  for _, h in ipairs(held) do h:release() end
  if ticking ~= nil then
    client.timer.cancel(ticking)
    ticking = nil
  end
  queue, jobs, frames, parked, frameBytes = {}, {}, {}, {}, 0
end

-- the viewscreen maths (SPEC section 10): the engine's answers on the WaypointMU host (abi.mud3d_camera), else the
-- standalone formulas of cairn.mud3dcamera
camera.bind(function() return abi.mud3d_camera end)
M.camera_for = camera.camera_for
M.camera_from_feed = camera.camera_from_feed
M.mag_fov = camera.mag_fov
M.auto_mag = camera.auto_mag
M.apparent_px = camera.apparent_px
M.vertical_fov = camera.vertical_fov

return M
