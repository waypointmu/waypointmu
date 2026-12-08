-- SPDX-License-Identifier: GPL-3.0-or-later
-- contained: the cairn a contained scope's code gets, with the real windows, widgets, themes, layouts and
-- animation under the ordinary names.
--
-- How it is held in. For each scope the library's own source is loaded again, inside an environment with
-- only the pure Lua libraries, so nothing is shared with anyone else and a mistake in the library gives its
-- caller nothing the caller did not have. That copy's host is the BOUNDARY below, over a copy of the real
-- host made for this package (`abi.realm(policy)`). Treat the library copy as the package's own code: it can
-- change anything in it, so everything crossing the boundary is copied to plain data, checked and limited
-- here or by the host's policy, and only copies come back.
--
-- A host without `abi.realm` offers no windows to contained code; `cairn.scope` then gives the small library.

local abi = require("cairn.host")
local client = require("cairn.client")
local errors = require("cairn.errors")

local M = {}

--- @internal scope -> the host copy made for it, for the owner's own checks. Never given to a package.
M.live = setmetatable({}, { __mode = "k" })

local here = debug and debug.getinfo and (debug.getinfo(1, "S").source:gsub("^@", "")):match("^(.*[/\\])")

--- @internal Whether this client can give contained code its own windows.
function M.available()
  return abi.realm ~= nil and here ~= nil and loadfile ~= nil and setfenv ~= nil
end

local MAX_STRING, MAX_ITEMS, MAX_BYTES, MAX_DEPTH = 1024 * 1024, 20000, 8 * 1024 * 1024, 24
local MAX_WINDOWS, MAX_OPENS = 4, 12

local SURFACES = { tile = true, dock = true, float = true, tab = true, window = true }
local WINDOW_OPS = { close = true, title = true, raise = true, minimise = true, restore = true, maximise = true,
  dock = true, float = true, surface = true, tab = true, spec = true }
-- Picture files by extension, with how their bytes begin: Qt goes by the bytes, so the two must agree.
local IMAGES = { png = "\137PNG", jpg = "\255\216", jpeg = "\255\216", gif = "GIF8", bmp = "BM", svg = "" }

local function oneLine(v)
  return (client.text(v):sub(1, 500):gsub("%c", " "))
end

--- @internal The path of a file inside a package, or nil: no other file can be named.
function M.relative(path)
  if type(path) ~= "string" or #path > 200 or not path:match("^[%w%._/%-]+$") then return nil end
  for segment in (path .. "/"):gmatch("([^/]*)/") do
    if segment == "" or segment == "." or segment == ".." then return nil end
  end
  return path
end

--- @internal Whether SVG text names nothing outside itself. Only plain UTF-8 XML passes: compressed or
--- differently encoded files, and character references that could spell a word these checks look for, do not.
function M.safeSvg(text)
  if type(text) ~= "string" or text:find("%z") then return false end
  local s = text:lower():gsub("^\239\187\191", "")
  if not s:find("^%s*<") then return false end
  local encoding = s:match("^%s*<%?xml[^>]-encoding%s*=%s*[\"']([^\"']*)")
  if encoding and encoding ~= "utf-8" then return false end
  if s:gsub("&#39;", ""):find("&#", 1, true) then return false end
  if s:find("<!doctype", 1, true) or s:find("<!entity", 1, true) or s:find("@import", 1, true) then return false end
  for at in s:gmatch("href%s*=%s*()") do
    local rest = s:sub(at + 1, at + 12)
    if rest:sub(1, 1) ~= "#" and rest:sub(1, 11) ~= "data:image/" then return false end
  end
  for at in s:gmatch("url%s*%(%s*()") do
    if not s:sub(at, at + 1):find("^[\"']?#") then return false end
  end
  return true
end

-- A copy made of strings, finite numbers, booleans and tables, read without metamethods, so what is
-- checked is what is used.
local function copier(null)
  local function copy(v, used, depth)
    local t = type(v)
    if t == "string" then
      if #v > MAX_STRING then v = v:sub(1, MAX_STRING) end
      used.bytes = used.bytes + #v
      if used.bytes > MAX_BYTES then error("a value is too large", 0) end
      return v
    elseif t == "number" then
      if v ~= v or v == math.huge or v == -math.huge then return nil end
      return v
    elseif t == "boolean" then
      return v
    elseif t ~= "table" or rawequal(v, null()) then
      return nil
    end
    if depth > MAX_DEPTH then error("a value is nested too deeply", 0) end
    local out = {}
    for k, x in next, v do
      local kind = type(k)
      if kind == "string" or kind == "number" then
        used.items = used.items + 1
        if used.items > MAX_ITEMS then error("a value is too large", 0) end
        out[k] = copy(x, used, depth + 1)
      end
    end
    return out
  end
  return function(v) return copy(v, { bytes = 0, items = 0 }, 1) end
end

--- @internal Builds the library for one contained scope. `lists` are the names of the pure Lua functions
--- an environment gets.
function M.build(scope, version, lists)
  local name, allow = scope.name, scope._allow
  local dead, blocked = false, false
  local depth, queue = 0, {}
  local said, opened, framed = {}, {}, {}
  local null = {}
  local plain = copier(function() return null end)
  local real

  local function log(level, text) scope._log(level, name .. ": " .. oneLine(text)) end
  local function once(level, text)
    if not said[text] then
      said[text] = true
      log(level, text)
    end
  end

  -- Callbacks ------------------------------------------------------------------------------------

  local function run(fn, what, args, n)
    if dead or not scope._alive then return end
    local ok, err = pcall(fn, (unpack or table.unpack)(args, 1, n))
    if not ok then
      local text = oneLine(err)
      log("error", what .. ": " .. text)
      if scope._onError then pcall(scope._onError, what, text) end
    end
  end

  -- A package's function as the host calls it: dead after release, errors kept here, arguments copied, and
  -- held back while the host is half way through a change.
  local function guard(fn, what)
    if type(fn) ~= "function" then error("pass a function; code as text is refused", 0) end
    return function(...)
      local n, args = select("#", ...), { ... }
      for i = 1, n do args[i] = plain(args[i]) end
      if depth > 0 then
        queue[#queue + 1] = { fn, what, args, n }
      else
        run(fn, what, args, n)
      end
    end
  end

  local function host(f, ...)
    if dead then return nil end
    depth = depth + 1
    local ok, result = pcall(f, ...)
    depth = depth - 1
    local turns = 0
    while depth == 0 and queue[1] and turns < 1000 do
      local q = table.remove(queue, 1)
      turns = turns + 1
      run(q[1], q[2], q[3], q[4])
    end
    if not ok then error(client.text(result), 0) end
    return result
  end

  -- The policy of this package's host copy ----------------------------------------------------------

  local function send(command)
    if dead or not scope._alive then return end
    if not allow.send then
      once("warn", "did not declare the 'send' permission, so nothing was sent to the game")
      return
    end
    client.game.send(command)
  end

  local function read(path)
    path = M.relative(path)
    if not path or not scope._files or not scope._files.read then return nil end
    return scope._files.read(path)
  end

  local function file(path)
    local ext = M.relative(path) and path:match("%.(%w+)$")
    local start = ext and IMAGES[ext:lower()]
    local bytes = start and read(path)
    if not bytes or bytes:sub(1, #start) ~= start or not scope._files.path then
      once("warn", "a picture must be an image file of the package itself: " .. oneLine(path))
      return nil
    end
    if ext:lower() == "svg" and not M.safeSvg(bytes) then
      once("warn", "SVG that refers outside itself is not shown: " .. path)
      return nil
    end
    return scope._files.path(path)
  end

  real = abi.realm({
    name = oneLine(name):sub(1, 80),
    log = log,
    send = send,
    lines = allow.lines == true,
    file = file,
    svg = M.safeSvg,
    closed = function()
      -- A window the player has just closed is not to come straight back.
      if client.client.can("timers") then
        blocked = true
        client.timer.after(3000, function() blocked = false end)
      end
    end,
  })

  local function mayOpen(replacing)
    if blocked then error(name .. ": the player has just closed one of its windows; wait a few seconds", 0) end
    local now = os.time()
    while opened[1] and now - opened[1] >= 60 do table.remove(opened, 1) end
    if #opened >= MAX_OPENS then error(name .. " is opening windows too often", 0) end
    if not replacing and real.count() >= MAX_WINDOWS then
      error(name .. " may have " .. MAX_WINDOWS .. " windows at once", 0)
    end
    opened[#opened + 1] = now
  end

  -- Every window says whose it is.
  local function title(t)
    local text = t ~= nil and oneLine(t):sub(1, 60) or ""
    return "[package " .. oneLine(name):sub(1, 80) .. "] " .. text
  end

  local function surface(s)
    if s == nil or SURFACES[s] then return s end
    real.gmcp.supportReport("", { { kind = "feature", name = "surface " .. oneLine(s) .. " in a contained package", reason = "denied" } })
    return "float"
  end

  local function windowSpec(s)
    s = plain(s) or {}
    s.title = title(s.title)
    s.surface = surface(s.surface)
    s.variants = nil
    return s
  end

  local function str(v) if v == nil then return nil end return client.text(plain(v)) end

  -- The boundary -------------------------------------------------------------------------------------

  local w = real.wm
  local boundary = {
    wm = {
      window = function(spec, node)
        spec = windowSpec(spec)
        mayOpen(spec.id ~= nil and real.inspect.window(tostring(spec.id)) ~= nil)
        return plain(host(w.window, spec, plain(node)))
      end,
      op = function(id, op, arg)
        if not WINDOW_OPS[op] then return nil end
        arg = plain(arg)
        if op == "title" then
          arg = title(arg)
        elseif op == "surface" then
          arg = surface(arg)
        elseif op == "spec" then
          arg = windowSpec(arg)
        end
        host(w.op, str(id), op, arg)
      end,
      info = function() return plain(host(w.info)) end,
      focus = function(id, head) host(w.focus, str(id), str(head)) end,
      frame = function(screen, node)
        screen = str(screen)
        node = plain(node)
        if node ~= nil then mayOpen(framed[screen]) end
        framed[screen] = node ~= nil or nil
        return host(w.frame, screen, node)
      end,
      tile = function(screen, dir, ids) host(w.tile, str(screen), str(dir), plain(ids) or {}) end,
      show = function(screen, head) host(w.show, str(screen), str(head)) end,
      screen = function(screen) host(w.screen, str(screen)) end,
      patch = function(tree, patches) host(w.patch, str(tree), plain(patches)) end,
      on = function(handler) host(w.on, guard(handler, "window event")) end,
      data = {
        get = function(path) return plain(host(w.data.get, str(path))) end,
        set = function(path, value) host(w.data.set, str(path), plain(value)) end,
      },
      theme = {
        get = function(theme) return plain(host(w.theme.get, str(theme))) end,
        set = function(theme) host(w.theme.set, str(theme)) end,
        register = function(spec) return host(w.theme.register, plain(spec) or {}) end,
        extend = function(base, theme, over) return host(w.theme.extend, str(base), str(theme), plain(over)) end,
        state = function(state) host(w.theme.state, str(state)) end,
      },
    },
    anim = {
      available = real.anim.available,
      tween = function(target, to, opts) return host(real.anim.tween, str(target), plain(to), plain(opts) or {}) end,
      effect = function(target, effect, opts) return host(real.anim.effect, str(target), str(effect), plain(opts) or {}) end,
      stop = function(id, opts) host(real.anim.stop, str(id), plain(opts)) end,
      pause = function(id) host(real.anim.pause, str(id)) end,
      resume = function(id) host(real.anim.resume, str(id)) end,
      done = function(id, fn) host(real.anim.done, str(id), guard(fn, "animation")) end,
    },
    art = { available = false },
    canvas = real.canvas == true,
    draws = real.draws == "simple" and "simple" or real.draws == "pictures" and "pictures" or nil,
    expr = { functions = plain(real.expr and real.expr.functions) },
    gmcp = { supportReport = function(_, items) real.gmcp.supportReport("", plain(items)) end },
    catalogue = function() return plain(real.catalogue()) end,
    callback = function(fn) return real.callback(guard(fn, "event")) end,
    log = function(level, text) log(level, text) end,
    install = function() end,
  }
  if real.workspace then
    boundary.workspace = {
      open = function(spec, onEvent)
        spec = plain(spec) or {}
        spec.title = title(spec.title)
        mayOpen(false)
        return host(real.workspace.open, spec, guard(onEvent, "workspace"))
      end,
      call = function(id, op, a, b, c)
        id = str(id)
        if op == "prompt" then
          return host(real.workspace.call, id, op, plain(a), plain(b), guard(c, "answer"))
        elseif op == "confirm" then
          return host(real.workspace.call, id, op, plain(a), guard(b, "answer"))
        elseif op == "title" then
          a = title(a)
        elseif op ~= "status" and op ~= "enable" and op ~= "focus" and op ~= "close" then
          return nil
        end
        return host(real.workspace.call, id, op, plain(a), plain(b))
      end,
    }
  end

  -- The services, under their ordinary names ------------------------------------------------------

  local function refused(what)
    return function() error(errors.CairnUnsupported(what .. " in a contained package", "contain"), 0) end
  end
  local function off(handle) return scope:off(handle) end
  local NEEDS = { lines = "lines", prompt = "lines", input = "input", send = "send", commands = "commands" }
  local HAS = { timers = true, lines = true, prompt = true, input = true, send = true, commands = true, overlay = true,
    connection = true }
  local function can(ability)
    if not HAS[ability] or (NEEDS[ability] and not allow[NEEDS[ability]]) then return false end
    return client.client.can(ability)
  end
  local services = {
    text = client.text,
    client = {
      can = can,
      capability = function(what) return plain(client.client.capability(what)) end,
      accepts = function() return false end,
      runs = function() return false end,
      info = function()
        local info = client.client.info()
        local abilities = {}
        for ability in pairs(HAS) do abilities[ability] = can(ability) end
        return { name = info.name, version = info.version, abilities = abilities }
      end,
      on = refused("client.on"),
      off = function() return false end,
    },
    log = function(level, text) log(level, text) end,
    fs = { read = read, dataDir = refused("fs.dataDir"), write = refused("fs.write"), remove = refused("fs.remove") },
    timer = {
      after = function(ms, fn) return scope:after(ms, fn) end,
      every = function(ms, fn) return scope:every(ms, fn) end,
      cancel = off,
    },
    game = {
      on = function(event, fn) return scope:on(event, fn) end,
      off = off,
      send = function(command) scope:send(command) end,
      feed = refused("game.feed"),
    },
    command = { add = function(word, fn) return scope:command(word, fn) end, remove = off },
    native = { install = refused("native.install"), has = refused("native.has"), remove = refused("native.remove") },
    overlay = function(spec) return scope:overlay(spec) end,
  }

  -- What a layout reads and sends where there is no GMCP+: game data needs "lines", commands need "send".
  local gnext = {
    data = function(_, pkg)
      return real.gmcp.read and plain(real.gmcp.read(str(pkg))) or nil
    end,
    on = function(_, event, pkg, fn)
      if event ~= "data" or not real.gmcp.watch then return nil end
      if not allow.lines then
        once("warn", "did not declare the 'lines' permission, so it is not told of game data")
        return nil
      end
      return real.gmcp.watch(str(pkg), guard(fn, "game data"))
    end,
    off = function(_, handle)
      if handle ~= nil and real.gmcp.unwatch then real.gmcp.unwatch(handle) end
    end,
    -- The command is the verb followed by the values of its arguments, in the order of their names.
    send = function(_, verb, args)
      local function word(v)
        v = oneLine(v)
        if real.clean then v = real.clean(v) end
        return v
      end
      local words = { word(verb) }
      args = plain(args)
      if type(args) == "table" then
        local names = {}
        for k in pairs(args) do names[#names + 1] = k end
        table.sort(names, function(a, b)
          if type(a) == "number" and type(b) == "number" then return a < b end
          return tostring(a) < tostring(b)
        end)
        for _, k in ipairs(names) do
          if type(args[k]) ~= "table" then words[#words + 1] = word(args[k]) end
        end
      end
      send(table.concat(words, " "))
    end,
  }

  -- The library copy ----------------------------------------------------------------------------------

  local env = {}
  for _, fn in ipairs(lists.base) do env[fn] = _G[fn] end
  env.unpack = unpack or table.unpack
  for lib, names in pairs(lists.libraries) do
    local t = {}
    for _, fn in ipairs(names) do t[fn] = _G[lib] and _G[lib][fn] end
    env[lib] = t
  end
  env.os = { time = os.time, clock = os.clock }
  env.getmetatable = function(t) if type(t) == "table" then return getmetatable(t) end return nil end
  env.gnext = gnext
  env._G = env

  local loaded = {
    ["cairn.host"] = boundary,
    ["cairn.client"] = services,
    ["cairn.scope"] = { VERSION = version, scope = refused("cairn.scope") },
  }
  env.require = function(module)
    if loaded[module] == nil then
      local source = module == "cairn" and "init" or tostring(module):match("^cairn%.(%w+)$")
      if not source or source == "contained" then error("no module " .. tostring(module), 0) end
      local chunk, err = loadfile(here .. source .. ".lua")
      if not chunk then error(err, 0) end
      setfenv(chunk, env)
      loaded[module] = chunk(module) or true
    end
    return loaded[module]
  end

  local function shutdown()
    dead = true
    queue = {}
    M.live[scope] = nil
    real.shutdown()
  end

  local ok, library = pcall(env.require, "cairn")
  if not ok then
    shutdown()
    error(library, 0)
  end
  null = env.require("cairn.json").null
  library.limited = true
  library.contained = true
  M.live[scope] = real
  return library, shutdown
end

return M
