-- SPDX-License-Identifier: GPL-3.0-or-later
-- services: the host groups beyond client.lua's (docs/services.md): the key/value store, triggers, the current line,
-- the session, GMCP, the client's events, permissions, worlds, client pages, the input bar, the menu, the
-- arrangement of panels, programs, file panels and the engine's raw primitives. The twin of the same names in
-- cairn-js's services.ts: a package calls these instead of wpmu.<group>.<name>, so a change of the host ABI needs a
-- change in cairn only. Each reaches the host through `abi`; every group is optional, and a call to a group the host
-- lacks raises UNSUPPORTED.
--
-- JavaScript returns a Promise from the calls that take time; here such a call takes an optional last argument, a
-- function called with the result, and without it waits and returns the result (the host's waiting form).

local abi = require("cairn.host")
local errors = require("cairn.errors")
local client = require("cairn.client")

local M = {}

local function unsupported(name, feature)
  error(errors.CairnUnsupported(name, feature), 0)
end

-- A group of the host, or UNSUPPORTED naming the call.
local function need(group, name, feature)
  if group == nil then unsupported(name, feature) end
  return group
end

-- A function of a group, or UNSUPPORTED.
local function fnOf(group, key, name, feature)
  local g = need(group, name, feature)
  if type(g[key]) ~= "function" then unsupported(name, feature) end
  return g[key]
end

-- ---------------------------------------------------------------------------------------------
-- The package's key/value store.

--- The package's key/value store. Each call takes an optional last argument, a function called with the
--- result; without it the call waits and returns the result.
M.store = {}

--- Reads a key.
--- @param key string The key.
--- @param callback function|nil Called with the value, or nil when there is none.
--- @return any The value, when no callback is given.
--- @raise UNSUPPORTED
--- @usage local settings = cairn.store.get("settings")
function M.store.get(key, callback)
  return fnOf(abi.store, "get", "store.get", "storage")(key, callback)
end

--- Writes a key.
--- @param key string The key.
--- @param value any A JSON-able value.
--- @param callback function|nil Called when written.
function M.store.set(key, value, callback)
  return fnOf(abi.store, "set", "store.set", "storage")(key, value, callback)
end

--- Deletes a key.
--- @param key string The key.
--- @param callback function|nil Called when deleted.
function M.store.delete(key, callback)
  return fnOf(abi.store, "delete", "store.delete", "storage")(key, callback)
end

--- Lists keys, optionally by prefix.
--- @param prefix string|nil The prefix.
--- @param callback function|nil Called with the list.
--- @return table The keys, when no callback is given.
function M.store.keys(prefix, callback)
  return fnOf(abi.store, "keys", "store.keys", "storage")(prefix, callback)
end

-- ---------------------------------------------------------------------------------------------
-- Triggers and the current line.

-- The host is always given a regex: what it does with no style, or with the others, differs between its Lua
-- and its JavaScript (Lua reads anything but "regex" as a glob).
local function explicit(spec)
  if type(spec) ~= "table" or type(spec.pattern) ~= "string" then return spec end
  local style = spec.style or "regex"
  if style ~= "regex" and style ~= "substr" and style ~= "exact" and style ~= "begin" then return spec end
  local out = {}
  for k, v in pairs(spec) do out[k] = v end
  out.style = "regex"
  if style ~= "regex" then
    local p = spec.pattern:gsub("[\\^$.|?*+()%[%]{}]", "\\%0")
    if style ~= "substr" then p = "^" .. p end
    if style == "exact" then p = p .. "$" end
    out.pattern = p
  end
  return out
end

--- Triggers and aliases on the game's lines and the player's typed lines. The spec is the host's: `pattern`, `style`
--- ("regex", "substr", "exact", "begin"), `kind` ("line", "prompt", "alias"), `name`, `group`, `priority`, `shots`, and `fn`.
M.triggers = {}

--- Adds a trigger or alias.
--- @param spec table The trigger.
--- @return any A handle for `remove` and `enable`.
--- @raise UNSUPPORTED
--- @usage local h = cairn.triggers.add({ pattern = "^You are hungry", style = "regex", fn = function() cairn.log("info", "hungry") end })
function M.triggers.add(spec)
  return fnOf(abi.triggers, "add", "triggers.add", "triggers")(explicit(spec))
end

--- Removes a trigger.
--- @param handle any From `add`.
function M.triggers.remove(handle)
  return fnOf(abi.triggers, "remove", "triggers.remove", "triggers")(handle)
end

--- Turns a trigger on or off.
--- @param handle any From `add`.
--- @param on boolean Whether it is on.
function M.triggers.enable(handle, on)
  return fnOf(abi.triggers, "enable", "triggers.enable", "triggers")(handle, on)
end

--- The line a trigger is handling now (valid only inside a trigger's function).
M.line = {}

--- The text of the line.
--- @return string
function M.line.text()
  return fnOf(abi.line, "text", "line.text", "lines")()
end

--- Keeps the line out of the main text.
function M.line.gag()
  return fnOf(abi.line, "gag", "line.gag", "lines")()
end

-- ---------------------------------------------------------------------------------------------
-- The package's settings window.

--- The package manager's settings window (`wpmu.pkg.settings`).
M.pkg = { settings = {} }

--- Pops up the settings dialog of a package (default: this package). Another package's needs the
--- client-level permission `ui:client`.
--- @param packageId string|nil The package id; nil for this package.
--- @return boolean True when opened.
--- @raise UNSUPPORTED
function M.pkg.settings.open(packageId)
  local g = abi.pkg and abi.pkg.settings
  return fnOf(g, "open", "pkg.settings.open", "pkg")(packageId)
end

-- ---------------------------------------------------------------------------------------------
-- The session, GMCP and the client's events.

--- The game session of this world.
M.session = {}

--- The world's game type, as the host gives it (`type`, `family`, `name`, `source`, `confidence`, `detected`).
--- @return table
function M.session.gameType() return fnOf(abi.session, "gameType", "session.gameType", "session")() end

--- Changes the world's game type (not for packages: the host may refuse).
--- @param gameType string The type.
function M.session.setGameType(gameType) return fnOf(abi.session, "setGameType", "session.setGameType", "session")(gameType) end

--- The character name of the session, or nil.
--- @return string|nil
function M.session.character() return fnOf(abi.session, "character", "session.character", "session")() end

--- The session's character set.
--- @return string
function M.session.charset() return fnOf(abi.session, "charset", "session.charset", "session")() end

--- The measured round-trip time.
--- @return number
function M.session.latency() return fnOf(abi.session, "latency", "session.latency", "session")() end

--- Sends commands quietly and gives the game's reply lines.
--- @param cmds string|table One command or a list.
--- @param opts table|nil The host's options (`color`, `timeout` ...).
--- @param callback function|nil Called with the lines.
--- @return table The lines, when no callback is given.
function M.session.capture(cmds, opts, callback)
  return fnOf(abi.session, "capture", "session.capture", "session")(cmds, opts, callback)
end

--- Sessions of other worlds, for client-level extensions.
M.sessions = {}

--- One world's session, as the host gives it.
--- @param world string The world's name.
--- @return table
function M.sessions.get(world) return fnOf(abi.sessions, "get", "sessions.get", "session")(world) end

--- Reconnects a world with a login.
--- @param world string The world's name.
--- @param opts table `{ login = { user, password, template } }`.
--- @param callback function|nil Called when done.
function M.sessions.reconnect(world, opts, callback)
  return fnOf(abi.sessions, "reconnect", "sessions.reconnect", "session")(world, opts, callback)
end

--- GMCP: what the game has sent. `supports.add(entry)` asks the game to send a package (it needs the permission).
M.gmcp = { supports = {} }

--- Listens to a GMCP message name.
--- @param name string The package name, such as "Char.Vitals".
--- @param fn function Called with the host's arguments.
--- @return any A handle for `off`.
function M.gmcp.on(name, fn) return fnOf(abi.gmcp, "on", "gmcp.on", "gmcp")(name, fn) end

--- Stops a GMCP listener.
--- @param handle any From `on`.
function M.gmcp.off(handle) return fnOf(abi.gmcp, "off", "gmcp.off", "gmcp")(handle) end

--- The current value at a path such as "Char.Vitals", or nil.
--- @param path string The path.
--- @return any
function M.gmcp.get(path) return fnOf(abi.gmcp, "get", "gmcp.get", "gmcp")(path) end

--- The whole GMCP tree of the session.
--- @return table
function M.gmcp.tree() return fnOf(abi.gmcp, "tree", "gmcp.tree", "gmcp")() end

--- Whether the value under `name` arrived before this package started.
--- @param name string The name.
--- @return boolean
function M.gmcp.replayed(name) return fnOf(abi.gmcp, "replayed", "gmcp.replayed", "gmcp")(name) end

--- Sends a GMCP message to the game, such as `send("Comm.Channel.List")` or
--- `send("Comm.Channel.Redirect", { channel = "x" })`. The package declares the permission `gmcp:<name>`
--- (the same name, e.g. `gmcp:Comm.Channel.List`); a call without it is refused.
--- @param name string The GMCP package/message name.
--- @param data any|nil Optional JSON data (a table, string, number or boolean).
function M.gmcp.send(name, data) return fnOf(abi.gmcp, "send", "gmcp.send", "gmcp")(name, data) end

--- Adds an entry to the client's Core.Supports (needs the `gmcp:supports` permission).
--- @param entry string The entry.
function M.gmcp.supports.add(entry) return fnOf(abi.gmcp and abi.gmcp.supports, "add", "gmcp.supports.add", "gmcp")(entry) end

--- Removes this package's Core.Supports entry.
--- @param entry string The entry.
function M.gmcp.supports.remove(entry) return fnOf(abi.gmcp and abi.gmcp.supports, "remove", "gmcp.supports.remove", "gmcp")(entry) end

--- MSDP: the variables the game reports (the permission `gmcp:MSDP`).
M.msdp = {}

--- Calls `fn(name, value)` for every variable the game reports.
--- @param fn function The listener.
--- @return any A handle for `off`.
function M.msdp.on(fn) return fnOf(abi.msdp, "on", "msdp.on", "msdp")(fn) end

--- Ends a listener made by `on`.
--- @param handle any From `on`.
function M.msdp.off(handle) return fnOf(abi.msdp, "off", "msdp.off", "msdp")(handle) end

--- The latest value of a variable, or with no name a table of all of them.
--- @param name string|nil The variable.
--- @return any
function M.msdp.get(name) return fnOf(abi.msdp, "get", "msdp.get", "msdp")(name) end

--- Sends one variable to the game.
--- @param name string The variable.
--- @param value any The value.
function M.msdp.send(name, value) return fnOf(abi.msdp, "send", "msdp.send", "msdp")(name, value) end

--- The client's event bus: "world.opened", "world.connected" and the rest the host names.
M.events = {}

--- Listens to an event.
--- @param name string The event name.
--- @param fn function Called with the event.
--- @return any A handle for `off`.
function M.events.on(name, fn) return fnOf(abi.events, "on", "events.on", "events")(name, fn) end

--- Stops a listener.
--- @param handle any From `on`.
function M.events.off(handle) return fnOf(abi.events, "off", "events.off", "events")(handle) end

--- Permissions.
M.perm = {}

--- Whether a capability is allowed now. False when the host cannot say (it has no `has`); `request` then asks.
--- @param capability string The capability, such as "ui:bar".
--- @return boolean
function M.perm.has(capability)
  local p = need(abi.perm, "perm.has", "permissions")
  return type(p.has) == "function" and p.has(capability) == true
end

--- Asks the player for a capability, with the reason shown.
--- @param capability string The capability.
--- @param why string The reason.
--- @param callback function|nil Called with true or false.
--- @return boolean True when allowed, when no callback is given.
function M.perm.request(capability, why, callback)
  return fnOf(abi.perm, "request", "perm.request", "permissions")(capability, why, callback)
end

-- ---------------------------------------------------------------------------------------------
-- Worlds, client pages and the shell.

--- The player's worlds and what GMCP+ presents in one.
M.worlds = { fields = {} }

--- Every world: a list of `{ name, id, group, connected, ... }`.
--- @return table
function M.worlds.list() return fnOf(abi.worlds, "list", "worlds.list", "worlds")() end

--- One world by name, or nil.
--- @param name string The name.
--- @return table|nil
function M.worlds.get(name) return fnOf(abi.worlds, "get", "worlds.get", "worlds")(name) end

--- A field of a world (see `fields.register`).
--- @param world string The world.
--- @param id string The field.
--- @return any
function M.worlds.getField(world, id) return fnOf(abi.worlds, "getField", "worlds.getField", "worlds")(world, id) end

--- Sets a field of a world (nil clears it).
--- @param world string The world.
--- @param id string The field.
--- @param value any The value.
function M.worlds.setField(world, id, value) return fnOf(abi.worlds, "setField", "worlds.setField", "worlds")(world, id, value) end

--- Adds a field to the world editor.
--- @param field table The field: `id`, `label`, ...
function M.worlds.fields.register(field) return fnOf(abi.worlds and abi.worlds.fields, "register", "worlds.fields.register", "worlds")(field) end

--- Removes a field.
--- @param id string The field.
function M.worlds.fields.unregister(id) return fnOf(abi.worlds and abi.worlds.fields, "unregister", "worlds.fields.unregister", "worlds")(id) end

--- What GMCP+ presents in a world now: `{ active, layout, views }`.
--- @param world string|nil The world; a world package asks about its own.
--- @return table
function M.worlds.gplus(world) return fnOf(abi.world, "gplus", "worlds.gplus", "worlds")(world) end

--- Pages the client shows for a package, such as the layouts window.
M.screens = {}

--- Whether this client can show pages.
--- @return boolean
function M.screens.available()
  local s = abi.screens
  return s ~= nil and type(s.available) == "function" and s.available() == true
end

--- Registers a page.
--- @param spec table `{ id, title, ... }`.
function M.screens.register(spec) return fnOf(abi.screens, "register", "screens.register", "screens")(spec) end

--- Shows a page in a world.
--- @param id string The page.
--- @param world string|nil The world.
--- @param callback function|nil Called when shown.
function M.screens.show(id, world, callback) return fnOf(abi.screens, "show", "screens.show", "screens")(id, world, callback) end

--- Sends data to a page.
--- @param id string The page.
--- @param data any The data.
--- @param world string|nil The world.
function M.screens.post(id, data, world) return fnOf(abi.screens, "post", "screens.post", "screens")(id, data, world) end

--- Removes a page.
--- @param id string The page.
function M.screens.unregister(id) return fnOf(abi.screens, "unregister", "screens.unregister", "screens")(id) end

--- The bar of buttons above the input line (the permission `ui:bar`).
M.bar = {}

--- Sets the bar with an id: `{ title, order, items }`.
--- @param id string The id.
--- @param spec table The bar.
--- @param opts table|nil The host's options.
function M.bar.set(id, spec, opts) return fnOf(abi.bar, "set", "bar.set", "bar")(id, spec, opts) end

--- Removes it.
--- @param id string The id.
--- @param opts table|nil The host's options.
--- @return boolean False when there was none.
function M.bar.remove(id, opts) return fnOf(abi.bar, "remove", "bar.remove", "bar")(id, opts) end

--- A section of the client's menu (the permission `ui:client`).
M.menu = { section = {} }

--- Replaces the whole section; an empty one is not shown.
--- @param section table `{ id, title, items, footer }`.
--- Sections also take `order`, `group`, `heading` (the only label the block gets) and `icon`; an `order` below 100 needs
--- the permission `ui:chrome.arrange` (or a c/waypointmu/* signature).
function M.menu.section.set(section) return fnOf(abi.menu and abi.menu.section, "set", "menu.section.set", "menu")(section) end

--- Removes one of this package's sections. Returns false when there was none.
--- @param id string The section's id.
--- @return boolean
function M.menu.section.remove(id) return fnOf(abi.menu and abi.menu.section, "remove", "menu.section.remove", "menu")(id) end

--- The window chrome (`wpmu.ui.chrome`, `wpmu.ui.commands`). `commands` is the command registry (the permission `ui:client`):
--- toolbar buttons, menu entries and palette commands from one list. `hide` (built-in ids) needs `ui:chrome.arrange`;
--- `replaces` on an item (a built-in's id) is for packages signed for c/waypointmu/*.
M.chrome = { commands = {} }

--- What the chrome looks like: `{ platform, titleBar, menuStyle, widthClass, launcher }`. No permission.
--- @return table
function M.chrome.info() return fnOf(abi.chrome, "info", "chrome.info", "chrome")() end

--- Replaces the command set with this id.
--- @param spec table `{ id, items = { { id, label, icon, hint, order, where, menu, run } }, hide }`.
function M.chrome.commands.set(spec) return fnOf(abi.commands, "set", "chrome.commands.set", "chromeCommands")(spec) end

--- Removes a command set. Returns false when there was none.
--- @param id string The set's id.
--- @return boolean
function M.chrome.commands.remove(id) return fnOf(abi.commands, "remove", "chrome.commands.remove", "chromeCommands")(id) end

--- The arrangement of panels and widgets of a world (the permission `ui:arrangement`).
M.arrangement = {}

--- The world's arrangement as a table.
--- @param opts table|nil `{ world }`.
--- @return table
function M.arrangement.get(opts) return fnOf(abi.arrangement, "get", "arrangement.get", "arrangement")(opts) end

--- Replaces the world's arrangement.
--- @param a table The arrangement.
--- @param opts table|nil `{ world }`.
function M.arrangement.set(a, opts) return fnOf(abi.arrangement, "set", "arrangement.set", "arrangement")(a, opts) end

--- Arrangements older builds left under other names, for a one-time import.
--- @param opts table|nil `{ world }`.
--- @return table
function M.arrangement.legacy(opts) return fnOf(abi.arrangement, "legacy", "arrangement.legacy", "arrangement")(opts) end

--- What this client can do with an arrangement.
--- @return table
function M.arrangement.capabilities() return fnOf(abi.arrangement, "capabilities", "arrangement.capabilities", "arrangement")() end

--- Programs the player allowed.
M.exec = {}

--- Runs a program the player allowed.
--- @param spec table `{ path, args, ... }`.
--- @param callback function|nil Called with the result.
--- @return table The result, when no callback is given.
function M.exec.run(spec, callback) return fnOf(abi.exec, "run", "exec.run", "exec")(spec, callback) end

--- The system's file panels.
M.dialog = {}

--- Whether the panels exist in this client (and are allowed).
--- @return boolean
function M.dialog.available()
  local d = abi.dialog
  return d ~= nil and type(d.available) == "function" and d.available() == true
end

--- Reads a file the player chose.
--- @param path string The file.
--- @param callback function|nil Called with the file.
--- @return any The file, when no callback is given.
function M.dialog.readFile(path, callback) return fnOf(abi.dialog, "readFile", "dialog.readFile", "dialog")(path, callback) end

--- Shows a form dialog (labelled with this package); `callback({button, values, cancelled})` is called when it closes
--- (without a callback the call waits, in the script's own body). `spec`: {id, title, description, fields = {{id, kind, label,
--- hint, help, value, options, min, max, pattern, required, disabled}}, buttons = {{id, label, default, cancel, keepOpen}},
--- values, onChange = function(values, fieldId) -> {values, errors, fields, message}}. kind is text, password, number,
--- textarea, check, choice, list, color, label, separator or button.
--- @param spec table The form.
--- @param callback function|nil Called with the result.
--- @return table The result, when no callback is given.
function M.dialog.form(spec, callback) return fnOf(abi.dialog, "form", "dialog.form", "dialog")(spec, callback) end

--- Updates an open form, named by its `spec.id`: {values, errors, fields, message}.
--- @param id string The form's id.
--- @param patch table The changes.
function M.dialog.update_form(id, patch) return fnOf(abi.dialog, "formUpdate", "dialog.update_form", "dialog")(id, patch) end

--- Closes an open form, named by its `spec.id`; its call answers as cancelled.
--- @param id string The form's id.
function M.dialog.close_form(id) return fnOf(abi.dialog, "formClose", "dialog.close_form", "dialog")(id) end

--- The host's own dialog table, for `open` and `save` (their options are the host's).
--- @return table
function M.dialog.raw() return need(abi.dialog, "dialog.raw", "dialog") end

--- `ui.target(address)`: the one way to put an item on screen. The result is the host's handle.
--- @param address string The address, such as "client/shell:menu".
--- @return table
function M.target(address) return fnOf(abi, "target", "target", "target")(address) end

--- The engine's raw window-manager and map-view primitives (`wpmu.ui._raw`: `wm`, `mapview`, `callback`, ...), for a
--- package that draws with them directly. They belong to the engine and may change; a package names them through
--- this one call.
--- @return table
function M.raw() return need(abi.rawUi, "raw", "raw") end

return M
