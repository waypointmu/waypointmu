-- SPDX-License-Identifier: GPL-3.0-or-later
-- client: host services for a script: what the client is and can do, its log, files, timers, game
-- text, typed commands and small on-screen panels. Each reaches the host only through `abi`. Every
-- group of `abi` used here is optional (docs/services.md): a host without one reports the ability as
-- false, and the call raises UNSUPPORTED.

local abi = require("cairn.host")
local errors = require("cairn.errors")
local report = require("cairn.report")

local M = {}

local function unsupported(name, feature)
  error(errors.CairnUnsupported(name, feature), 0)
end

local function isFunction(fn)
  if type(fn) ~= "function" then error(errors.CairnError("BAD_ARGUMENT", "a function is expected"), 0) end
end

--- @internal A value as text, even when its own __tostring fails.
function M.text(v)
  local ok, s = pcall(tostring, v)
  if ok and type(s) == "string" then return s end
  return "(unprintable " .. type(v) .. ")"
end

--- Writes to the client's log.
--- @param level string "info", "warn" or "error".
--- @param text string The message, shown as plain text.
--- @usage cairn.log("info", "ready")
function M.log(level, text)
  if level ~= "warn" and level ~= "error" then level = "info" end
  abi.log(level, M.text(text))
end

-- Runs a callback; an error is logged and never reaches the host.
local function run(what, fn, ...)
  local ok, result = pcall(fn, ...)
  if ok then return result end
  M.log("error", what .. ": " .. M.text(result))
  return nil
end

-- ---------------------------------------------------------------------------------------------
-- The client.

local function events()
  return (abi.game and abi.game.events) or {}
end

local function abilities()
  local code = abi.code
  return {
    files = abi.fs ~= nil and abi.fs.write ~= nil,
    timers = abi.timer ~= nil,
    lines = events().line == true,
    prompt = events().prompt == true,
    input = events().input == true,
    connection = events().connect == true,
    send = abi.game ~= nil and abi.game.send ~= nil,
    feed = abi.game ~= nil and abi.game.feed ~= nil,
    commands = abi.command ~= nil,
    overlay = abi.overlay ~= nil,
    drop = abi.drop ~= nil,
    load = code ~= nil and code.load ~= nil,
    contain = code ~= nil and code.load ~= nil and code.contain == true,
    -- The pass-through groups (src/services.lua): whether the host has them.
    store = abi.store ~= nil,
    triggers = abi.triggers ~= nil,
    gmcp = abi.gmcp ~= nil and abi.gmcp.on ~= nil,
    msdp = abi.msdp ~= nil and abi.msdp.on ~= nil,
    events = abi.events ~= nil and abi.events.on ~= nil,
    session = abi.session ~= nil,
    perm = abi.perm ~= nil,
    worlds = abi.worlds ~= nil and abi.worlds.list ~= nil,
    screens = abi.screens ~= nil and abi.screens.register ~= nil,
    bar = abi.bar ~= nil and abi.bar.set ~= nil,
    menu = abi.menu ~= nil and abi.menu.section ~= nil and abi.menu.section.set ~= nil,
    chromeCommands = abi.commands ~= nil and abi.commands.set ~= nil,
    chrome = abi.chrome ~= nil and abi.chrome.info ~= nil,
    arrangement = abi.arrangement ~= nil and abi.arrangement.get ~= nil,
    exec = abi.exec ~= nil and abi.exec.run ~= nil,
    dialog = abi.dialog ~= nil,
    target = abi.target ~= nil,
  }
end

--- The client this script runs in. Ask about abilities in preference to names.
M.client = {}

local function capabilities()
  local out = {}
  for k, v in pairs((abi.platform or {}).capabilities or {}) do out[k] = v end
  if abilities().contain then out.sandbox = true end
  return out
end

-- Lua runs where source text can be loaded; any other code form where the host has an installer.
local function languages()
  local out = {}
  if abilities().load then out[#out + 1] = "lua" end
  for form in pairs(abi.native or {}) do out[#out + 1] = form end
  table.sort(out)
  return out
end

--- What the client is.
--- @return table `name` (such as "mudlet", or "unknown"), `version` (text, or nil when the client does
--- not say), `maxBytes` (the most data a script should unpack or hash at once, or nil), `accepts` and
--- `capabilities` (see `accepts` and `capability`) and `abilities`, a table of booleans: files, timers, lines, prompt, input, connection, send,
--- feed, commands, overlay (a native panel), drop (files dropped on the client), load (run source text),
--- contain (run it restricted), and one for each pass-through group the host has (store, triggers, gmcp, msdp, events,
--- session, perm, worlds, screens, bar, menu, arrangement, exec, dialog, target); `languages`, the code forms it runs ("lua", "mpackage"); and `core`, the
--- libraries the client itself provides to whatever it runs, name to version (empty when none).
function M.client.info()
  local p = abi.platform or {}
  local accepts = {}
  for i, a in ipairs(p.accepts or {}) do accepts[i] = a end
  local own = {}
  for name, version in pairs(p.core or {}) do own[name] = version end
  return { name = p.name or "unknown", version = p.version, maxBytes = p.maxBytes, abilities = abilities(),
    accepts = accepts, capabilities = capabilities(), languages = languages(), core = own }
end

--- Whether the client has an ability (a key of `info().abilities`). An unknown name is false.
--- @param ability string The ability name.
--- @return boolean
--- @usage if not cairn.client.can("contain") then warn("code runs with full access") end
function M.client.can(ability)
  return abilities()[ability] == true
end

--- Whether the client runs code of a form: "lua" (see `cairn.scope`) or one of its own package
--- formats (see `cairn.native`).
--- @param form string The code form.
--- @return boolean
--- @usage if cairn.client.runs("mpackage") then cairn.native.install("mpackage", path) end
function M.client.runs(form)
  for _, l in ipairs(languages()) do
    if l == form then return true end
  end
  return false
end

local drops = {} -- list of { fn }
local dropHost = nil

--- Listens for a client event. The only one is "drop": the player dropped files on the client, and
--- `fn(paths)` gets their paths, those dropped together in one list. Dropping does nothing by itself.
--- @param event string "drop".
--- @param fn function The listener.
--- @return table A handle for `off`.
--- @raise UNKNOWN_EVENT, or UNSUPPORTED when the client cannot report dropped files.
--- @usage cairn.client.on("drop", function(paths) cairn.log("info", paths[1]) end)
function M.client.on(event, fn)
  if event ~= "drop" then error(errors.CairnError("UNKNOWN_EVENT", "no client event " .. M.text(event)), 0) end
  isFunction(fn)
  if not abi.drop then unsupported("client.on drop", "drop") end
  if not dropHost then
    dropHost = abi.drop.listen(function(paths)
      local list = {}
      for i, entry in ipairs(drops) do list[i] = entry end
      for _, entry in ipairs(list) do
        local copy = {}
        for i, p in ipairs(paths) do copy[i] = p end
        run("drop handler", entry.fn, copy)
      end
    end)
  end
  local entry = { fn = fn }
  drops[#drops + 1] = entry
  return entry
end

--- Stops a listener from `client.on`.
--- @param handle table The handle.
--- @return boolean False when it was not listening.
function M.client.off(handle)
  for i, entry in ipairs(drops) do
    if entry == handle then
      table.remove(drops, i)
      if #drops == 0 then
        abi.drop.unlisten(dropHost)
        dropHost = nil
      end
      return true
    end
  end
  return false
end

--- Whether this client has a use for a kind of content. The host declares a list of "kind",
--- "kind/role" or "*"; a "kind" entry takes all its roles. A host that declares nothing takes nothing.
--- It says what is useful here, and grants nothing.
--- @param kind string Such as "package" or "help".
--- @param role string|nil Such as "package-help".
--- @return boolean
--- @usage if not cairn.client.accepts("reference") then hide(item) end
function M.client.accepts(kind, role)
  for _, a in ipairs((abi.platform or {}).accepts or {}) do
    if a == "*" or a == kind or (role ~= nil and a == tostring(kind) .. "/" .. role) then return true end
  end
  return false
end

--- Something the client or its Lua can do, named "family:name" or by a single word: "lua:5.1",
--- "api:mudlet", "sandbox" (it contains code), "gmcp-plus" (it speaks GMCP+).
--- @param name string The capability.
--- @return string|boolean|nil Its version when the host states one, true when it has none, nil when
--- the client lacks it.
function M.client.capability(name)
  return capabilities()[name]
end

-- ---------------------------------------------------------------------------------------------
-- Files.

--- Files on the player's machine. Paths use "/". Contained code never gets these.
M.fs = {}

local function fs(name)
  if not (abi.fs and abi.fs[name]) then unsupported("fs." .. name, "files") end
  return abi.fs
end

--- The folder this client profile keeps data in.
--- @return string
--- @raise UNSUPPORTED on a client without files.
function M.fs.dataDir()
  return fs("dataDir").dataDir()
end

--- Reads a whole file.
--- @param path string The file.
--- @return string|nil Its bytes, or nil when it cannot be read.
--- @raise UNSUPPORTED on a client without files.
function M.fs.read(path)
  return fs("read").read(path)
end

--- Writes a whole file, creating its folders.
--- @param path string The file.
--- @param data string The bytes.
--- @raise UNSUPPORTED on a client without files; an error when the file cannot be written.
function M.fs.write(path, data)
  return fs("write").write(path, data)
end

--- Removes a file or an empty folder. Removing what is not there is not an error.
--- @param path string The file or folder.
--- @raise UNSUPPORTED on a client without files.
function M.fs.remove(path)
  return fs("remove").remove(path)
end

--- Lists the files under a path of the client's folder for this package.
--- @param path string The path.
--- @return table A list of file names or entries, as the host gives them.
--- @raise UNSUPPORTED on a client without files or without listing.
function M.fs.list(path)
  return fs("list").list(path)
end

-- ---------------------------------------------------------------------------------------------
-- Timers.

--- Timers. Times are in milliseconds.
M.timer = {}

local function timer(name)
  if not abi.timer then unsupported("timer." .. name, "timers") end
  return abi.timer
end

--- Calls `fn()` once, later.
--- @param ms number The delay.
--- @param fn function Called once.
--- @return any A handle for `cancel`.
--- @raise UNSUPPORTED
--- @usage cairn.timer.after(500, function() cairn.log("info", "later") end)
function M.timer.after(ms, fn)
  isFunction(fn)
  return timer("after").after(ms, function() run("timer", fn) end)
end

--- Calls `fn()` again and again.
--- @param ms number The interval.
--- @param fn function Called each time.
--- @return any A handle for `cancel`.
--- @raise UNSUPPORTED
function M.timer.every(ms, fn)
  isFunction(fn)
  return timer("every").every(ms, function() run("timer", fn) end)
end

--- Cancels a timer. A timer that already ran is not an error.
--- @param handle any From `after` or `every`.
function M.timer.cancel(handle)
  if handle ~= nil then timer("cancel").cancel(handle) end
end

-- ---------------------------------------------------------------------------------------------
-- Game text and input. One host subscription serves every listener of an event, so listeners run in
-- the order they were added and the last `off` leaves nothing behind in the client.

--- The game connection: its text, the player's input, and sending.
M.game = {}

local EVENTS = { line = true, prompt = true, input = true, connect = true, disconnect = true }
local subscribed = {} -- event -> { list, host }

local function dispatch(event, text)
  local s = subscribed[event]
  if not s then return nil end
  local list = {}
  for i, entry in ipairs(s.list) do list[i] = entry end
  local original = text
  for _, entry in ipairs(list) do
    if not entry.removed then
      local result = run(event .. " handler", entry.fn, text)
      if event == "input" then
        if result == false then return false end
        if type(result) == "string" then text = result end
      end
    end
  end
  if event == "input" and text ~= original then return text end
  return nil
end

--- Listens for a game event.
---
--- "line" and "prompt" call `fn(text)` with a line from the game, without colour. "connect" and
--- "disconnect" call `fn()`. "input" calls `fn(text)` with a command about to be sent to the game:
--- return nil to leave it, a string to send that instead, or false to send nothing. What counts as
--- input depends on the client (docs/mudlet.md); commands sent with `game.send` are never input.
--- @param event string "line", "prompt", "input", "connect" or "disconnect".
--- @param fn function The listener.
--- @return table A handle for `off`.
--- @raise UNKNOWN_EVENT, or UNSUPPORTED when the client has no such event.
--- @usage cairn.game.on("line", function(text) if text:find("orc") then cairn.log("info", "orc") end end)
function M.game.on(event, fn)
  if not EVENTS[event] then error(errors.CairnError("UNKNOWN_EVENT", "no game event " .. M.text(event)), 0) end
  isFunction(fn)
  if not events()[event] then unsupported("game.on " .. event, "game") end
  local s = subscribed[event]
  if not s then
    s = { list = {} }
    subscribed[event] = s
    s.host = abi.game.listen(event, function(text) return dispatch(event, text) end)
  end
  local entry = { event = event, fn = fn }
  s.list[#s.list + 1] = entry
  return entry
end

--- Stops a listener.
--- @param handle table From `on`.
--- @return boolean False when it was already stopped.
function M.game.off(handle)
  if type(handle) ~= "table" or handle.removed then return false end
  local s = subscribed[handle.event]
  if not s then return false end
  for i, entry in ipairs(s.list) do
    if entry == handle then
      table.remove(s.list, i)
      handle.removed = true
      if #s.list == 0 then
        abi.game.unlisten(s.host)
        subscribed[handle.event] = nil
      end
      return true
    end
  end
  return false
end

--- Sends a command to the game.
--- @param command string The command.
--- @raise UNSUPPORTED
function M.game.send(command)
  if not (abi.game and abi.game.send) then unsupported("game.send", "game") end
  abi.game.send(M.text(command))
end

--- Treats a line as if the game had sent it, for testing.
--- @param line string The line.
--- @raise UNSUPPORTED
function M.game.feed(line)
  if not (abi.game and abi.game.feed) then unsupported("game.feed", "game") end
  abi.game.feed(M.text(line))
end

-- ---------------------------------------------------------------------------------------------
-- Typed commands.

--- Commands the player can type, handled by the client and not sent to the game.
M.command = {}

local commands = {} -- name -> handle

--- Adds a command. The player types the name, optionally followed by more text.
--- @param name string Letters, digits, "-" and "_", starting with a letter.
--- @param fn function Called as `fn(rest)`; `rest` is "" when nothing followed the name.
--- @return table A handle for `remove`.
--- @raise BAD_ARGUMENT, NAME_TAKEN or UNSUPPORTED.
--- @usage cairn.command.add("hello", function(rest) cairn.log("info", "hello " .. rest) end)
function M.command.add(name, fn)
  if type(name) ~= "string" or not name:match("^%a[%w_%-]*$") then
    error(errors.CairnError("BAD_ARGUMENT", "a command name is letters, digits, - and _"), 0)
  end
  isFunction(fn)
  if not abi.command then unsupported("command.add", "commands") end
  if commands[name] then error(errors.CairnError("NAME_TAKEN", "the command " .. name .. " is already in use"), 0) end
  local handle = { name = name }
  handle.host = abi.command.add(name, function(rest) run("command " .. name, fn, rest or "") end)
  commands[name] = handle
  return handle
end

--- Removes a command.
--- @param handle table From `add`.
--- @return boolean False when it was already removed.
function M.command.remove(handle)
  if type(handle) ~= "table" or commands[handle.name] ~= handle then return false end
  commands[handle.name] = nil
  abi.command.remove(handle.host)
  return true
end

-- ---------------------------------------------------------------------------------------------
-- Packages in the client's own format, handed to its own installer.

--- Packages of the client's own format. The client installs and runs them with full access, and keeps
--- them across restarts until they are removed.
M.native = {}

local function native(name, form)
  local n = abi.native and abi.native[form]
  if not n then unsupported("native." .. name .. " " .. M.text(form), "native") end
  return n
end

--- Hands a package file to the client's installer.
--- @param form string Such as "mpackage".
--- @param path string The file.
--- @return string The name the client knows it by, for `has` and `remove`.
--- @raise UNSUPPORTED, or an error when the client did not install it.
function M.native.install(form, path)
  return native("install", form).install(path)
end

--- Whether a package is installed in the client.
--- @param form string Such as "mpackage".
--- @param name string From `install`.
--- @return boolean
--- @raise UNSUPPORTED
function M.native.has(form, name)
  return native("has", form).has(name) == true
end

--- Takes a package out of the client. Removing what is not there is not an error.
--- @param form string Such as "mpackage".
--- @param name string From `install`.
--- @raise UNSUPPORTED, or an error when the client kept it.
function M.native.remove(form, name)
  return native("remove", form).remove(name)
end

-- ---------------------------------------------------------------------------------------------
-- Overlay: a small panel of plain text over the client's main view.

local overlaySeq = 0

local function nativeOverlay(spec)
  local host = abi.overlay.open(spec)
  local open = true
  local panel = {}
  function panel.text(_, s)
    if open then abi.overlay.text(host, M.text(s)) end
  end
  function panel.close()
    if not open then return false end
    open = false
    abi.overlay.close(host)
    return true
  end
  return panel
end

local function windowOverlay(spec)
  report.reportDegraded("feature", "overlay panels (a floating window instead)", "not_implemented")
  local wm = require("cairn.wm").wm
  local widgets = require("cairn.widgets")
  overlaySeq = overlaySeq + 1
  local label = widgets.Label({ text = "" })
  local window = wm:window({ id = "cairn_overlay_" .. overlaySeq, title = "", surface = "float",
    at = { x = math.floor(spec.x / 8), y = math.floor(spec.y / 16) },
    size = { w = math.ceil(spec.w / 8), h = math.ceil(spec.h / 16) } }, label)
  local open = true
  local panel = {}
  function panel.text(_, s)
    if open then label.text = M.text(s) end
  end
  function panel.close()
    if not open then return false end
    open = false
    window:close()
    return true
  end
  return panel
end

--- Shows a small panel of plain text over the client's main view. Markup in the text is shown as
--- typed, never interpreted.
--- @param spec table `x`, `y`, `w`, `h` in pixels, optional `text`, `align` ("center") and `label`, a
--- line saying whose panel it is, kept above the text whatever the text becomes.
--- @return table A panel with `panel:text(s)` and `panel:close()`.
--- @raise BAD_ARGUMENT
--- @degrades A floating window with a label, on a client without a native panel.
--- @usage
--- local p = cairn.overlay({ x = 20, y = 20, w = 300, h = 60 })
--- p:text("hello")
function M.overlay(spec)
  if type(spec) ~= "table" then error(errors.CairnError("BAD_ARGUMENT", "overlay needs x, y, w and h"), 0) end
  local s = { x = tonumber(spec.x), y = tonumber(spec.y), w = tonumber(spec.w), h = tonumber(spec.h),
    align = spec.align == "center" and "center" or nil }
  if not (s.x and s.y and s.w and s.h) then
    error(errors.CairnError("BAD_ARGUMENT", "overlay needs x, y, w and h"), 0)
  end
  local label = spec.label ~= nil and M.text(spec.label) or nil
  s.labelled = label ~= nil or nil
  local panel = abi.overlay and nativeOverlay(s) or windowOverlay(s)
  if label then
    local plain = panel.text
    function panel.text(_, v) plain(panel, "[" .. label .. "]\n" .. M.text(v)) end
  end
  if spec.text ~= nil then
    panel:text(spec.text)
  elseif label then
    panel:text("")
  end
  return panel
end

return M
