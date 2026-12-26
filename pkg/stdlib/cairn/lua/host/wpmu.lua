-- SPDX-License-Identifier: GPL-3.0-or-later
-- cairn.wpmu.lua: the cairn host ABI for WaypointMU (the WaypointMU Client and wpmu, which embeds
-- gopher-lua, a Lua 5.1 implementation).
--
-- This is the only file in cairn that touches the host. The library in src/ calls the table
-- `abi` (returned here) and never the host global directly. A port to another host replaces this
-- file, keeps the same object shape, and changes the one line in src/host.lua. See docs/abi.md.

local host = wpmu
local raw = host.ui._raw

local anim_type = type(raw.anim)

-- The engine's markup readers are globals of their own (`xml.parse`, `html.parse`), not members of wpmu.
-- They raise a message "line L, column C: why"; cairn wants a table with line and col.
local function markup(g)
  if type(g) ~= "table" or type(g.parse) ~= "function" then return nil end
  local parse = g.parse
  return {
    parse = function(text)
      local ok, r = pcall(parse, text)
      if ok then return r end
      local msg = tostring(type(r) == "table" and r.message or r)
      local line, col, why = msg:match("line (%d+), column (%d+): (.*)")
      error({ message = why or msg, line = tonumber(line) or 1, col = tonumber(col) or 1 }, 0)
    end,
  }
end

local abi = {
  wm = {
    -- op(windowId, op, arg): window operations (title, surface, dock, float, tab, close, ...).
    op = function(...) return raw.wm.op(...) end,
    -- info(): the window manager's state: windows, screens, current, console, heads.
    info = function(...) return raw.wm.info(...) end,
    -- window(spec, node): create a window; returns its info.
    window = function(...) return raw.wm.window(...) end,
    -- focus(windowId, head): give a window the focus on a head.
    focus = function(...) return raw.wm.focus(...) end,
    -- frame(screen, node): set the screen's frame node.
    frame = function(...) return raw.wm.frame(...) end,
    -- tile(screen, direction, windowIds): arrange windows on a screen.
    tile = function(...) return raw.wm.tile(...) end,
    -- show(screen, head): show a screen on a head.
    show = function(...) return raw.wm.show(...) end,
    -- screen(name): create or select a screen.
    screen = function(...) return raw.wm.screen(...) end,
    -- patch(tree, patches): apply one atomic batch of patches to a tree.
    patch = function(...) return raw.wm.patch(...) end,
    -- on(handler): subscribe to window-manager events.
    on = function(...) return raw.wm.on(...) end,
    data = {
      -- get(path): read package data.
      get = function(...) return raw.wm.data.get(...) end,
      -- set(path, value): write package data.
      set = function(...) return raw.wm.data.set(...) end,
    },
    theme = {
      -- get(name): a theme by name, or the current one.
      get = function(...) return raw.wm.theme.get(...) end,
      -- set(name): make a theme current.
      set = function(...) return raw.wm.theme.set(...) end,
      -- register(spec): add a theme.
      register = function(...) return raw.wm.theme.register(...) end,
      -- extend(base, name, overrides): a new theme from a base.
      extend = function(...) return raw.wm.theme.extend(...) end,
      -- state(name): switch the current theme's named state.
      state = function(...) return raw.wm.theme.state(...) end,
    },
  },
  -- anim: the host's animation. wpmu has none yet: available is false, and cairn degrades.
  anim = {
    available = anim_type == "table" or anim_type == "userdata",
    -- tween(targetId, to, opts): start a tween; returns the host's animation id.
    tween = function(...) return raw.anim.tween(...) end,
    -- effect(targetId, name, opts): start a standard effect; returns the host's id.
    effect = function(...) return raw.anim.effect(...) end,
    -- stop(animationId, opts): stop an animation.
    stop = function(...) return raw.anim.stop(...) end,
    -- pause(animationId) and resume(animationId).
    pause = function(...) return raw.anim.pause(...) end,
    resume = function(...) return raw.anim.resume(...) end,
    -- done(animationId, fn): call fn once the animation finishes or stops.
    done = function(...) return raw.anim.done(...) end,
  },
  -- art: named groups of an SVG drawing (amendments A4, A5, A7). Optional, like `anim`: `available` is
  -- false when the host has no `ui.art`, and cairn.layout degrades (docs/layout.md, "Host ABI additions").
  art = {
    available = type(host.ui.art) == "table" or type(host.ui.art) == "userdata",
    -- part(name, ref, attrs): set attributes of the group `ref` of the art element `name`.
    part = function(...) return host.ui.art.part(...) end,
    -- repeat(name, ref, rows): clone the group `ref` once per row and apply each row's attributes.
    ["repeat"] = function(...) return host.ui.art["repeat"](...) end,
    -- hit(name, ref, opts, callbackId): make the group `ref` clickable; the host sends a `hit` event.
    hit = function(...) return host.ui.art.hit(...) end,
    -- effect(name, ref, effect, opts): play a standard effect on a group; returns an id.
    effect = function(...) return host.ui.art.effect(...) end,
    -- stop(id): stop an effect started with effect.
    stop = function(...) return host.ui.art.stop(...) end,
  },
  -- xml: the host's own XML parser, layer 1 of the layout loader (cairn.xml.parse). Optional: nil when
  -- the host has none, and cairn reads XML with its portable scanner. parse(text) returns the neutral DOM
  -- { name, attrs, attrOrder, children, text, line, col } (docs/layout.md) or raises an error table with line and col.
  xml = markup(xml),
  -- html: the same for an HTML fragment (the engine's html.parse); no part of the library reads it yet.
  html = markup(html),
  -- layout: the host's own layout reader. Optional. parse(xml) returns the compiled layout (a table or JSON
  -- text) exactly as the layout compiler would. It lives with the other raw primitives (ui._raw), because the
  -- library installs its own `layout` on wpmu.ui.
  layout = (type(raw.layout) == "table" and type(raw.layout.parse) == "function") and {
    parse = function(...) return raw.layout.parse(...) end,
  } or nil,
  -- expr: which functions the host's native expression language (computed, "=<expr>") has. Optional: nil means
  -- the base set of waypointmu/ui/expr.go (min max round floor ceil abs pct str upper lower len). A host that also
  -- has fmt, si, has or coalesce lists them, and cairn.layout then emits them for filters (A11).
  expr = (type(raw.expr) == "table" and type(raw.expr.functions) == "table") and {
    functions = (function() local t = {} for i, f in ipairs(raw.expr.functions) do t[i] = f end return t end)(),
  } or nil,
  -- gmcp.supportReport(pkg, items): report what cairn degraded (GMCP+ 3.3.11). pkg "" is the client as a whole.
  gmcp = {
    supportReport = function(...)
      -- Advisory: the engine refuses it without GMCP or the permission, and that must not stop a window.
      if type(host.gmcp) == "table" and type(host.gmcp.supportReport) == "function" then pcall(host.gmcp.supportReport, ...) end
    end,
  },
  workspace = {
    -- open(spec, onEvent): open a workspace; returns its tree id.
    open = function(...) return raw.workspace.open(...) end,
    -- call(tree, operation, ...): an operation on an open workspace.
    call = function(...) return raw.workspace.call(...) end,
  },
  -- catalogue(): the event catalogue (widget name to its event names).
  catalogue = function(...) return raw.catalogue(...) end,
  -- callback(fn): register a callback with the host; returns an id.
  callback = function(...) return raw.callback(...) end,
  -- log(level, text): write to the host's log. level is "error", "warn" or "info". The Lua runtime's
  -- wpmu.log is a function (text, level); a host table with one function per level also works.
  log = function(level, text)
    if type(host.log) == "function" then return host.log(text, level) end
    return host.log[level](text)
  end,
  -- install(api): publish the library's public API on the host global (wpmu.ui).
  -- wpmu.ui already has bar, menu, arrangement and target of its own (the engine's calls that cairn.bar, cairn.menu,
  -- cairn.arrangement and cairn.target wrap): those are not replaced, or the wrapper would call itself.
  install = function(api)
    for k, v in pairs(api) do
      if k ~= "bar" and k ~= "menu" and k ~= "arrangement" and k ~= "target" then host.ui[k] = v end
    end
  end,
}

-- Host services (docs/services.md). Each group is set only when the host has its functions; the
-- library reports the rest as missing abilities. WaypointMU scripts cannot give other code an environment
-- of its own, so `code` (and with it containment) and a native `overlay` are absent: cairn.overlay degrades
-- to a window. The only files are an installed package's own, which it may read.
do
  -- The graphical client and the engine in a terminal are different platforms.
  local version = type(host.version) == "string" and host.version or nil
  local name = host.front == "gui" and "waypointmu-client" or "waypointmu-engine"
  -- Documents except the API and ABI references; only the graphical client has a use for skins.
  local accepts = { "world", "library", "extension", "doc/client-help", "doc/game-help", "doc/package-help",
    "doc/how-to", "doc/tutorial" }
  if host.front == "gui" then accepts[#accepts + 1] = "skin" end
  abi.platform = { name = name, version = version, accepts = accepts,
    capabilities = { ["lua:5.1"] = true, ["api:waypointmu"] = version or true, ["gmcp-plus"] = true } }
end

if host.after and host.timer and host.cancel then
  abi.timer = {
    after = function(ms, fn) return host.after(ms / 1000, fn) end,
    every = function(ms, fn) return host.timer({ every = ms / 1000, fn = fn }) end,
    cancel = function(id) host.cancel(id) end,
  }
end

if host.on and host.cancel and host.send then
  abi.game = {
    events = { line = true, prompt = true, input = true, connect = true, disconnect = true },
    listen = function(event, fn)
      return host.on(event, function(e)
        if event == "connect" or event == "disconnect" then
          fn()
          return nil
        end
        local text = type(e) == "table" and e.text or e
        local result = fn(text)
        if event ~= "input" or result == nil then return nil end
        -- true consumes the typed line; a replacement is sent in its place.
        if type(result) == "string" then host.send(result) end
        return true
      end)
    end,
    unlisten = function(id) host.cancel(id) end,
    send = function(command)
      local ok, err = host.send(command)
      if ok == nil and err then error(err, 0) end
    end,
  }
end

if host.alias and host.cancel then
  abi.command = {
    add = function(name, fn)
      return host.alias({ match = "^" .. name .. [[(?:\s+(.*))?$]], regex = true, fn = function(m) fn(m[1] or "") end })
    end,
    remove = function(id) host.cancel(id) end,
  }
end

-- strictProps: the engine refuses a whole window for one prop that a widget does not have.
abi.strictProps = type(raw.canvas) == "function" or nil
-- The engine reads a value from Lua only 32 tables deep, which a deep screen passes: what is deeper than DEEP
-- levels is sent after, as inserts.
if abi.strictProps then
  local DEEP = 8
  local window, patch = raw.wm.window, raw.wm.patch
  local function cut(node, depth, later)
    if not node.children or #node.children == 0 then return node end
    local out = {}
    for k, v in pairs(node) do out[k] = v end
    out.children = {}
    for i, c in ipairs(node.children) do
      if depth >= DEEP then
        later[#later + 1] = { op = "insert", node = node.id, sub = c, index = -1 }
      else
        out.children[i] = cut(c, depth + 1, later)
      end
    end
    return out
  end
  local function send(tree, patches)
    while #patches > 0 do
      local now, later = {}, {}
      for i, p in ipairs(patches) do
        if p.sub then
          local q = {}
          for k, v in pairs(p) do q[k] = v end
          q.sub = cut(p.sub, 1, later)
          p = q
        end
        now[i] = p
      end
      patch(tree, now)
      patches = later
    end
  end
  abi.wm.patch = send
  abi.wm.window = function(spec, node)
    local later = {}
    local info = window(spec, node and cut(node, 1, later) or node)
    if #later > 0 then send(info.tree, later) end
    return info
  end
end

-- canvas: whether pictures at places can be shown (the graphical client): compiled art is then drawn.
abi.canvas = type(raw.canvas) == "function" and raw.canvas() == true or nil
-- mudart: the host's own reader of compiled art, which runs its animations (API version 20). A host that has
-- no mudart.info reads only the first form of the format, so cairn's reader is used there instead.
if type(raw.mudart) == "table" and type(raw.mudart.frame) == "function" and type(raw.mudart.info) == "function" then
  abi.mudart = { frame = raw.mudart.frame, info = raw.mudart.info }
  -- cells: a terminal whose engine draws a drawing's character art (a canvas given the frame's `cells`).
  if type(raw.canvas) == "function" and raw.canvas() ~= true then abi.cells = true end
end
-- mud3d: the host's own 3D renderer (docs/mud3d.md, "Host ABI"). No WaypointMU release has it yet: without it
-- cairn draws models itself.
if type(raw.mud3d) == "table" and type(raw.mud3d.load) == "function" and type(raw.mud3d.unload) == "function" then
  local m = raw.mud3d
  abi.mud3d = { load = function(source) return m.load(source) end, unload = function(id) m.unload(id) end,
    configure = type(m.configure) == "function" and function(options) m.configure(options) end or nil }
end
-- the viewscreen's camera and magnification maths: the engine's answers (cairn.mud3d uses them, docs/mud3d.md)
if type(raw.mud3d) == "table" and type(raw.mud3d.camera_for) == "function" then
  abi.mud3d_camera = raw.mud3d
end
if type(raw.read) == "function" then
  abi.fs = { read = function(path) local bytes = raw.read(path); if bytes == nil then error("no file " .. tostring(path), 0) end; return bytes end }
end

-- An installed package (it is the one with files of its own) is already held apart by the engine: its own
-- environment and its own windows. The rules a contained package's windows have elsewhere in cairn
-- (docs/contained.md) are added here, so that it looks the same: each window says whose it is, there are at
-- most sixteen, and none covers the screen. This is the library's own manners, not a barrier.
if type(raw.read) == "function" then
  local MAX_WINDOWS = 16
  local SURFACES = { tile = true, dock = true, float = true, tab = true, window = true }

  local function title(t)
    local g = rawget(_G, "gnext")
    local id = type(g) == "table" and type(g.package) == "table" and g.package.id or nil
    local mark = id and ("[package " .. tostring(id) .. "] ") or "[package] "
    t = t ~= nil and tostring(t) or ""
    if t:sub(1, #mark) == mark then return t end
    return mark .. t
  end

  local function surface(s)
    if s == nil or SURFACES[s] then return s end
    abi.gmcp.supportReport("", { { kind = "feature", name = "surface " .. tostring(s) .. " in a package", reason = "denied" } })
    return "float"
  end

  local function windowSpec(s)
    local out = {}
    for k, v in pairs(s or {}) do out[k] = v end
    out.title = title(out.title)
    out.surface = surface(out.surface)
    out.variants = nil
    return out
  end

  local function mayOpen(id)
    local info = raw.wm.info()
    local count = 0
    for _, w in ipairs(type(info) == "table" and info.windows or {}) do
      if w.mine then
        if id ~= nil and w.id == id then return end -- replaces one
        count = count + 1
      end
    end
    if count >= MAX_WINDOWS then error("a package may have " .. MAX_WINDOWS .. " windows at once", 0) end
  end

  local open = abi.wm.window
  abi.wm.window = function(spec, node)
    spec = windowSpec(spec)
    mayOpen(spec.id)
    return open(spec, node)
  end
  abi.wm.op = function(id, op, arg)
    if op == "title" then arg = title(arg)
    elseif op == "surface" then arg = surface(arg)
    elseif op == "spec" then arg = windowSpec(arg) end
    return raw.wm.op(id, op, arg)
  end
  abi.workspace.open = function(spec, onEvent)
    local out = {}
    for k, v in pairs(spec or {}) do out[k] = v end
    out.title = title(out.title)
    return raw.workspace.open(out, onEvent)
  end
  abi.workspace.call = function(tree, operation, ...)
    if operation == "title" then return raw.workspace.call(tree, operation, title((...))) end
    return raw.workspace.call(tree, operation, ...)
  end
end

-- ---------------------------------------------------------------------------------------------
-- The service groups of docs/services.md beyond the ones above. Each is set only when the host has its functions, so
-- the library reports the rest as missing abilities and a call raises UNSUPPORTED. Every entry forwards its arguments
-- unchanged: a package that called wpmu.<group>.<name> sees the same result through cairn.<group>.<name>. The calls
-- that take time have a waiting form (no callback) and a callback form in the host; cairn passes the callback on.
local function isTable(v) return type(v) == "table" or type(v) == "userdata" end
local function has(o, name) return isTable(o) and type(o[name]) == "function" end
-- pass(o, names): a table forwarding each named function of `o`, or nil if `o` lacks one of them.
local function pass(o, names)
  if not isTable(o) then return nil end
  local out = {}
  for _, n in ipairs(names) do
    if not has(o, n) then return nil end
    out[n] = function(...) return o[n](...) end
  end
  return out
end
-- optional(o, names): the same for the names `o` has, nil when it has none.
local function optional(o, names)
  local out, any = {}, false
  for _, n in ipairs(names) do
    if has(o, n) then
      out[n] = function(...) return o[n](...) end
      any = true
    end
  end
  return any and out or nil
end
local function merge(a, b)
  if not a then return b end
  for k, v in pairs(b or {}) do a[k] = v end
  return a
end

-- fs: the package's own files folder. The host's calls raise or give nil for a missing file; read gives nil.
if isTable(host.fs) and has(host.fs, "read") and has(host.fs, "write") then
  abi.fs = merge({
    read = function(path)
      local ok, v = pcall(host.fs.read, path)
      if ok then return v end
      return nil
    end,
    write = function(path, data) return host.fs.write(path, data) end,
  }, optional(host.fs, { "remove", "list", "dataDir" }))
end
-- store: the package's key/value store.
if isTable(host.store) and isTable(host.store.kv) then
  abi.store = merge(pass(host.store.kv, { "get", "set" }), optional(host.store.kv, { "delete", "keys" }))
end
-- triggers (wpmu.triggers.add{...}), and the current line (wpmu.line.text() and .gag()).
abi.triggers = pass(host.triggers, { "add", "remove" })
if abi.triggers then merge(abi.triggers, optional(host.triggers, { "enable" })) end
abi.line = pass(host.line, { "text", "gag" })
abi.session = optional(host.session, { "gameType", "setGameType", "character", "charset", "charsets", "latency", "capture", "feed", "disconnect" })
abi.sessions = optional(host.sessions, { "get", "reconnect", "capture", "send" })
if isTable(host.gmcp) then
  abi.gmcp.on = has(host.gmcp, "on") and function(name, fn) return host.gmcp.on(name, fn) end or nil
  -- the engine has no gmcp.off: the handle gmcp.on gives is one of events.on's
  abi.gmcp.off = has(host.events, "off") and function(handle) return host.events.off(handle) end or nil
  abi.gmcp.get = has(host.gmcp, "get") and function(path) return host.gmcp.get(path) end or nil
  abi.gmcp.tree = has(host.gmcp, "tree") and function() return host.gmcp.tree() end or nil
  abi.gmcp.replayed = has(host.gmcp, "replayed") and function(name) return host.gmcp.replayed(name) end or nil
  abi.gmcp.send = has(host.gmcp, "send") and function(name, data) return host.gmcp.send(name, data) end or nil
  abi.gmcp.supports = isTable(host.gmcp.supports) and optional(host.gmcp.supports, { "add", "remove" }) or nil
end
abi.msdp = optional(host.msdp, { "on", "off", "get", "send" })
if isTable(host.pkg) and has(host.pkg.settings, "open") then
  abi.pkg = { settings = { open = function(id) return host.pkg.settings.open(id) end } }
end
abi.events = optional(host.events, { "on", "off" })
abi.perm = optional(host.perm, { "has", "request" })
if isTable(host.worlds) then
  abi.worlds = merge(optional(host.worlds, { "list", "get", "getField", "setField" }) or {}, {
    fields = optional(host.worlds.fields, { "register", "unregister" }),
  })
end
abi.world = optional(host.world, { "gplus", "control" })
abi.screens = optional(host.screen, { "available", "register", "show", "post", "unregister", "open", "message" })
if isTable(host.ui) then
  abi.bar = optional(host.ui.bar, { "set", "remove", "list" })
  if isTable(host.ui.menu) then abi.menu = { section = optional(host.ui.menu.section, { "set", "remove" }) } end
  abi.commands = optional(host.ui.commands, { "set", "remove" })
  abi.chrome = optional(host.ui.chrome, { "info" })
  abi.arrangement = optional(host.ui.arrangement, { "get", "set", "legacy", "capabilities" })
  if type(host.ui.target) == "function" then abi.target = function(...) return host.ui.target(...) end end
end
abi.exec = optional(host.exec, { "run", "allowed", "allow", "remove" })
abi.dialog = optional(host.dialog, { "available", "readFile", "open", "save" })
-- dialog.form(spec, fn), form.update(id, patch), form.close(id): the general form dialog.
if isTable(host.dialog) and isTable(host.dialog.form) or (isTable(host.dialog) and type(host.dialog.form) == "function") then
  abi.dialog = abi.dialog or {}
  abi.dialog.form = function(spec, cb) return host.dialog.form(spec, cb) end
  if isTable(host.dialog.form) and has(host.dialog.form, "update") then abi.dialog.formUpdate = function(id, p) return host.dialog.form.update(id, p) end end
  if isTable(host.dialog.form) and has(host.dialog.form, "close") then abi.dialog.formClose = function(id) return host.dialog.form.close(id) end end
end
-- rawUi: the engine's raw window-manager and map-view primitives (wpmu.ui._raw), for a package that draws with them
-- directly. They are the engine's and may change; cairn.raw() hands them over so that a package names this one place.
abi.rawUi = raw


return abi
