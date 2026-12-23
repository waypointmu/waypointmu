# Events and triggers

Source: `lang/js/api.go`, `lang/js/api_core.go`, `lang/lua/api.go`, docs/design/07-lua-mudlet.md, `lang/lua/README.md`. Anything not stated in code is marked.

## Events (`wpmu.events`)

`wpmu.events.on(name, fn)` returns a handle; `off(handle)` removes it; `raise(name, ...args)` raises a custom event in this session. Callbacks run with the hard handler limit (1 s). Arguments are JSON values. Engine events and custom events share the bus (`EventBus`, `lang/js/runtime.go`). Lua accepts these names in `wpmu.on`: `line, prompt, connect, disconnect, gmcp, input, timer, gametype, var, speech.*` (`lang/lua/api.go`, the error text of `wpmu.on`). `var` is `wpmu.on("var", [pattern,] fn)` and delivers `{name, value, old}` for a TinyFugue variable change; it goes to the player's own scripts only.

GMCP: `wpmu.gmcp.on(pkg, fn)` (JS) delivers messages of a GMCP package as `fn(name, data)`: the event name (`"gmcp.Room.Info"`) and the decoded body of that message (`null` for a message without one), which stays that message's even if a newer one has already replaced it in the tree. Names match exactly, including case. In Lua, `wpmu.on("gmcp", fn)` gets `{package, data}`. `wpmu.gmcp.get(path)` reads the current value; `wpmu.gmcp.tree()` the whole state; `wpmu.gmcp.send(pkg, data)` needs `gmcp:<pkg>`; `wpmu.gmcp.claim(prefix, fn)` needs `gmcp:<prefix>`. The `gnext` object adds `data`, `on(kind, ...)`, `subscribe`, `publish`, `send(verb, args, fn)`, `textport`, `timer`, `log` (`api_gnext.go`).

## Platform events for layout packages

Raised on the bus with `wpmu.events.on(name, fn)`; they carry one object.

| Event | Who hears it | Payload |
|---|---|---|
| `arrangement.changed` | a world package (its own world); a client-level extension (every world) | `{world}`: the arrangement of the world's panels and widgets is another now (`wpmu.ui.arrangement`, api_arrangement.go) |
| `world.opened` | official client-level extension with `ui:worlds` | `{name}`: a world's session was made |
| `world.connected` | same | `{name}`: the world's connection is up |
| `gplus.changed` | a world package (its own world); a client-level extension with `ui:worlds` (every world) | `{world, active, layout, views}`, as `wpmu.world.gplus()` returns it |

A client-level extension needs `ui:worlds` to listen to any of these, because they name the player's worlds.

### From Lua

Lua scripts and packages have the same two hooks for their own world, with the same names and shapes: `wpmu.ui.arrangement.get / set` (permission `ui:arrangement`; a failure is `nil, message`) and `wpmu.world.gplus()`, and `wpmu.on("gplus.changed", fn)`. Menu items for Quick access are `wpmu.ui.menu.add`, as before. `wpmu.worlds` and `wpmu.ui.menu.section` belong to client-level extensions, which only JavaScript has today.

### Convention: default packages and GMCP+

A default widget, map or chat package draws from base GMCP or MSDP and gives way to the game's own GMCP+ screens. It should:

1. read `wpmu.world.gplus()` when it starts and again on every `gplus.changed`;
2. **yield** (hide its panel, keep its state) for a role when a view with that role is in `views`, or for every role while `layout` is not null (a look is assigned);
3. **come back** when that view or layout goes away, and work as usual in a GMCP+ world that presents no view, or only views of other roles;
4. offer the player a per-world **Use my layout anyway** switch (a package setting with `perWorld`) that makes it ignore 2.

A view's `role` is `vitals`, `room`, `map`, `inventory`, `chat`, `group`, `status` or `other`. GMCP+ views have no role attribute yet: the client takes the view's name when the name is one of those words, and says `other` otherwise.

## Standard-package events (`api.on`)

For packages of the standard, `start(api)` gets `api.on(event, [name,] fn)`:

| Event | Needs | Delivered |
|---|---|---|
| `install`, `upgrade`, `enable`, `disable`, `remove` | none | lifecycle (see overview) |
| `connect`, `disconnect` | none | world connection changes |
| `forget` | none | the player closed the world (its tab's X, not `/dc`, `/restart` or a reconnect): drop what you kept of its session's history, in memory and in `wpmu.store`, and write nothing back. Only a running package hears it, and a closed world starts empty when it is opened again |
| `line`, `prompt` | `lines` | each game line (prompt also counts as a line) as text |
| `input` | `input` (asked at first use) | typed line; return a string to replace it, `false` to drop it, nothing to leave it |
| `command` (`api.on("command", name, fn)`) | `input` (`ui:commands` for client-wide packages) | typed line matching `^<name>(\s+(.*))?$`; `fn(rest)`; the line is consumed |
| `data`, `gmcp` | per gnext | passed to `gnext.on` |

A `command` matches the typed text as given. A leading `/` is NOT stripped: a command named `foo` matches `foo`, not `/foo`; register the name you want typed raw. (Code: `coreOn`, regex built from `regexp.QuoteMeta(name)` with a `^` anchor.)

## Line triggers, prompts and aliases (`wpmu.triggers`)

`wpmu.triggers.add(spec)` returns a handle. Spec fields (`addTrigger`, `lang/js/api.go`): `pattern`, `style` (default `regex`; the Registry also has `substr`), `kind` (`line` default, `prompt`, `alias`), `name`, `group`, `priority`, `shots`, `nocase`, `fn`, plus multi-line conditions (`triggerConds`). The handler gets one object: `line`, `groups`, `named`, and `all`/`open` for multi-line matches. For an alias, a returned string replaces the typed line. `triggers.remove(handle)` and `triggers.enable(handle, on)` manage it. `wpmu.line.text()`, `wpmu.line.replace(text)` and `wpmu.line.gag()` act on the current line, only inside the handler.

Aliases are skipped when a standard package lacks `input`.

## Ordering and the registry

- All triggers of a world sit in one `trigger.Registry`. Stage order: TF first, then Lua, then JS (`lang/lua/README.md`, "The engine's dispatch"); Lua sees an earlier stage's gag as `line.gagged`; gag and span changes act on a shared cursor.
- Within a stage: by `priority` (the field is set per def); the precise tie-break is not verified.
- At the send boundary the Registry runs aliases (`AtSend`); a handled line is consumed (`rs.consumed`), so later listeners of the same typed line do not see it.
- Triggers carry an owner (`js:<pkg>`), so unloading a package removes them. `wpmu.stats()` returns counts of this world's JS triggers, aliases and timers.

## Timers

`timer.after(ms, fn)`, `timer.every(ms, fn)`, `timer.cancel(handle)`; minimum 10 ms, at most 256 per package (`api.go`). `wpmu.sleep(ms)` waits without blocking, bounded by the `script_max_waits*` limits.

## EventTarget and wpmu.events

The `Event`, `CustomEvent` and `EventTarget` globals are plain JavaScript objects for a package's own use; they are separate from `wpmu.events` (the engine's event bus) and carry no host events. Registering the same command name from two packages logs a warning (`command "<name>" is already registered by package <id>; <id> registers it too (both are kept, only one answers)`) and the first registered answers. A trigger registered without a name is reported as `trigger (unnamed: <pattern>)` (pattern cut at 40 characters). Source: `lang/js/api_core.go` (`warnDuplicateCommand`), `lang/js/api.go`.

## GMCP after a package reload

GMCP events are never raised twice. The GMCP tree does keep the last body of every message, so a package that reads `wpmu.gmcp.get` or `wpmu.gmcp.tree()` as it starts sees messages from before it was loaded. State (vitals, the room) is right to use as it is; a message that is an occurrence (a channel line) is not. `wpmu.gmcp.replayed("Comm.Channel.Text")` is true while the value held under that name arrived before this package started, and false from the first such message after. The same in Lua and JavaScript.
