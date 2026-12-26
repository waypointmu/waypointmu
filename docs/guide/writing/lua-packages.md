# Writing Lua scripts and packages

A practical guide. Checked against waypointmu commit `7081876` (2026-12-15). Each example below says
whether it was run (as a Go test in this repository) or only traced.

## 1. Choose a style

| You want | Style | Entry |
|---|---|---|
| a quick personal script for your worlds | **native script**: `wpmu.*` API | a `.lua` file loaded with `/loadlua` (files live in `~/.wpmu/lua/`), or the `/lua` console |
| to run code written for Mudlet, or write Mudlet-style code | **Mudlet mode**: `tempTrigger`, `tempAlias`, `tempTimer`, `echo`, `cecho`, `raiseEvent`, ... | the world's scripts and `/lua` in Mudlet mode; Mudlet packages (`.mpackage`, `.xml`) |
| something you publish and others install, with declared permissions | **standard package** (gmcpkg `.mudcpk`, kind `world`, `lang: lua`) | `scripts/lua/main.lua` exporting `start(api)` |

Native scripts and standard packages run in a private environment each. Mudlet mode shares one global
table per world. In a Mudlet-mode world, the player's `/lua` and `/loadlua` scripts run in the shared
table, so they see `cecho` and friends as in Mudlet. The `wpmu` global exists in both; test with
`if wpmu then ... end` so one file can run on real Mudlet too.

Language: Lua 5.1 (gopher-lua). No `goto`, no integer type, no bit operators. Native scripts have no
`io`, `debug`, `package`, `require` of anything but your package's own files, and `os` has only
`time date clock difftime`. See `docs/guide/compat/lua-mudlet.md` for the full table.

## 2. Native scripts: the `wpmu` API

Calls default to the world whose line or input is being handled. Most side-effecting calls return
`false` and do nothing while the engine replays old lines (`live == false`).

| Call | Meaning |
|---|---|
| `wpmu.send(text[, world])` | send a command (aliases do not run) |
| `wpmu.echo(text-or-spans[, world])` | show text locally |
| `wpmu.trigger{match=, regex=true, fn=, gag=, fg=, bg=, b=, hilite="match", color=, priority=, world=}` | a trigger; `match` is a glob (`*` any run, `?` one char) unless `regex = true` (PCRE2); `fn(m)` gets `m[0]` whole match, `m[1..]` captures, `m.named`, `m.text`, `m.world`, `m.live`. Returns an id |
| `wpmu.alias{match=, regex=, fn=}` | typed-input alias; `k *` style globs work; handled input is not sent |
| `wpmu.on(event, fn[, priority])` | `line prompt connect disconnect gmcp input timer gametype` (and `speech.*`). `var` (`wpmu.on("var", [pattern,] fn)`, a TinyFugue variable changed) is for the player's own scripts and is not given to packages |
| `wpmu.timer{every=s, count=n, fn=}` / `wpmu.after(s, fn)` | timers; minimum 50 ms, 512 per world |
| `wpmu.sleep(ms)` | suspend the script without blocking the engine |
| `wpmu.var.get(name[, default])` / `wpmu.var.set(name, value)` | JSON-compatible values shared by the world's scripts, kept across reload |
| `wpmu.remove(id)` / `wpmu.cancel(id)` | remove a trigger, alias, handler or timer by id |
| `wpmu.now()` | seconds as a float |
| `wpmu.log(text[, "warn"\|"error"])`, `print(...)` | log under the script's name (the console is not used) |
| `wpmu.tf(code)` | run TinyFugue code (not for confined packages) |
| `wpmu.regex`, `wpmu.ui`, `wpmu.items`, `wpmu.session`, `wpmu.db`, `wpmu.http`, `wpmu.settings`, `wpmu.input`, `wpmu.pkg`, `wpmu.speech` | larger APIs; see the ABI pages (`docs/guide/abi/`) |

`squat` is a deprecated alias of `wpmu`.

**Utilities** (globals of their own, not under `wpmu`; no permissions):

- `json.encode(v[, {indent=, sortKeys=true}])` / `json.decode(text[, {keepNull=true}])`. Object keys keep
  the order they were first set in (integer-like keys first). `json.array(t)` / `json.object(t)` mark a
  table (an unmarked empty table is `{}`), and `json.null` writes `null`. Unlike JavaScript, a key set to
  `nil` and set again keeps its old place. At most 4 MiB, 128 deep, 200000 values.
- `base64`, `hex`, `url` (`encode`, `decode`, `url.parse`), `color.parse`, `color.hex`, `xml.parse`,
  `html.parse`: see the ABI reference.
- `dom.create(html)`: an element tree with the browser's names (`doc:getElementById`, `el.classList:add`,
  `el.style.color`, `el:addEventListener`) that `doc:compile()` turns into components and `doc:changes()`
  into patches. See "Building a page with `dom`" in `javascript-packages.md`; it is the same object.
- Lua only (JavaScript has these built in): the `utf8` library of Lua 5.3 (plus `sub`, `upper`, `lower`,
  `reverse`, which count characters), `string.split(s, sep[, isPattern])` (plain text unless the third
  argument is true), `string.trim(s)`, `table.deepcopy(t)` (keeps metatables, sharing and cycles).

Everything a script registers (triggers, aliases, timers, handlers) belongs to the script's name and is
removed when the script is unloaded or reloaded. `/lua_reload` (and `Runtime.Reload`) discards all state,
builds a fresh Lua state and re-runs every loaded script; `wpmu.var` survives.

### Examples (native)

All four were **run**: they are `lang/lua/testdata/*.lua`, loaded by `TestExampleScripts`
(`GOWORK=off go test ./lang/lua -run TestExampleScripts -v`, passed).

**1. Auto-heal with a cooldown** (`autoheal.lua`)

```lua
local threshold = 0.4

wpmu.trigger{
  match = "^HP: (\\d+)/(\\d+)",
  regex = true,
  fn = function(m)
    local hp, max = tonumber(m[1]), tonumber(m[2])
    wpmu.var.set("hp", hp)
    if hp / max < threshold and wpmu.now() - (wpmu.var.get("last_heal", 0)) > 3 then
      wpmu.var.set("last_heal", wpmu.now())
      wpmu.send("cast heal")
    end
  end,
}
```

The test feeds `HP: 90/100`, `30/100`, `20/100` (inside the cooldown) and expects exactly one
`cast heal`; after advancing the fake clock 4 s, another.

**2. Highlight lines and words** (`highlight.lua`)

```lua
wpmu.trigger{match = "*tells you*", fg = "#ff8800", b = true}
wpmu.trigger{match = "treasure", regex = true, hilite = "match", fg = "#ffd700", bg = 52}
```

`bg = 52` is a palette index; `fg` takes `#rrggbb`. `hilite = "match"` colours only the match.

**3. Gag and count channel spam** (`gagspam.lua`)

```lua
wpmu.trigger{
  match = "^<Spam> ",
  regex = true,
  gag = true,
  fn = function(m)
    wpmu.var.set("spam_count", wpmu.var.get("spam_count", 0) + 1)
  end,
}
```

A replayed (not live) spam line is gagged but not counted, because `var.set` is suppressed.

**4. An alias and an anti-idle timer** (`alias.lua`, `timer.lua`)

```lua
wpmu.alias{match = "k *", fn = function(m) wpmu.send("kill " .. m[1]) end}

wpmu.on("connect", function(e)
  wpmu.timer{every = 300, fn = function() wpmu.send("") end}
end)
```

Typing `k rat` sends `kill rat`. Note: the `connect` handler creates a new timer on every connect;
remove the previous one with `wpmu.remove(id)` if the world reconnects often.

## 3. Mudlet-style code

In a Mudlet-mode world these are Mudlet's names with Mudlet's semantics (`matches`, `line`, `command`
globals; `tempTrigger(pattern, fn)` returns an id). **Run** examples, from
`lang/lua/mudlet/layer_test.go` (`GOWORK=off go test ./lang/lua/mudlet -run
'TestTriggerRestylesLine|TestRegexTriggerMatchesAndGag|TestEchoInsideTrigger|TestAliases|TestTimers|TestGMCP'`, all passed):

**5. Recolour and replace inside a trigger** (`TestTriggerRestylesLine`)

```lua
tempTrigger("orc", function()
  if selectString("orc", 1) > -1 then setFgColor(255, 0, 0); replace("ORC") end
end)
```

Line `an orc here` becomes `an ORC here` with `ORC` red.

**6. Named captures and gagging** (`TestRegexTriggerMatchesAndGag`)

```lua
tempRegexTrigger("^(?<who>\\w+) says '(.*)'$", function()
  said = {matches[1], matches[2], matches[3], matches.who}
end)
tempRegexTrigger("^spam", function() deleteLine() end)
```

`Bob says 'hi'` gives `matches[1]` the whole line, `[2]` `Bob`, `[3]` `hi`, and `matches.who` `Bob`.
`deleteLine()` gags the line.

**7. Aliases and timers** (`TestAliases`, `TestTimers`)

```lua
tempAlias("^k (\\w+)$", function() send("kill " .. matches[2]) end)

n = 0
tempTimer(1.5, function() n = n + 1 end)             -- once
rep = tempTimer(1, function() r = (r or 0) + 1 end, true)   -- repeating
-- later: killTimer(rep)
```

The test: `k orc` is taken by the alias and sends `kill orc`; the repeating timer fired 3 times over
3 s before `killTimer`; `exists(rep, "timer")` is `0` afterwards. Every matching alias fires, so two
aliases on the same pattern both run.

**8. GMCP events** (`TestGMCP`)

```lua
registerAnonymousEventHandler("gmcp.Char.Vitals", function(event, key)
  echo("hp " .. gmcp.Char.Vitals.hp .. "\n")
end)
registerAnonymousEventHandler("sysProtocolEnabled", function(e, p) end)
sendGMCP([[Core.Supports.Add ["Room 1"]]])
```

On a `Char.Vitals` message the handler receives the event name and the key (`gmcp.Char.Vitals`);
`gmcp.Char` and `gmcp.Char.Vitals` handlers both fire. `Char.Status` messages are merged, not replaced.

Other Mudlet-mode facts that bite:

- Output inside a trigger: `echo(" [seen]")` continues the game line; `cecho("\n<green>pong")` starts a line shown after it.
- Files: `io.open` and `table.save` work only under `/profile` (`getMudletHomeDir()`).
- HTTP is `https` only and asynchronous: `getHTTP(url)` returns at once and the result arrives as the `sysGetHttpDone` event.
- A call that is not built (mapper, media) raises `<name>: not supported yet in WaypointMU`; `pcall` it.

## 4. Standard packages (`.mudcpk`)

A published package follows the gmcpkg standard (`gmcpkg-std/docs`, parts I to V; the Go tool is
`gmcpkg`: `gmcpkg check`, `gmcpkg pack -dir DIR -key KEY -out FILE.mudcpk`). The old `.wpk` format
is retired (`cmd/wpmupkg` prints so).

Layout (an `id` is `<namespace>/<name>`; each part `[a-z0-9][a-z0-9._-]{0,63}`):

```
mudpackage.json
scripts/lua/main.lua
```

Minimal manifest (from the standard's example; fields beyond these are optional):

```json
{
  "format": 1,
  "id": "example/vitals",
  "kind": "world",
  "version": "1.2.0",
  "title": "Example vitals",
  "permissions": [ { "name": "send", "reason": "Drink when health is low" } ],
  "entries": [ { "lang": "lua", "file": "scripts/lua/main.lua", "priority": 1 } ],
  "files": [ { "path": "scripts/lua/main.lua", "size": 1203, "sha256": "..." } ]
}
```

`gmcpkg pack` fills `files`. Other manifest fields: `scope` (`world` default, or `global`),
`autorun` (default true), `settings`, `targets` (platform and `sandbox: enforced|none`), `requires`
(other packages and libraries), `buildable`. Exactly one entry runs: the lowest-priority-number entry
whose `lang`, `requires` and libraries the host can satisfy.

### Entry point and lifecycle

The entry file returns, or defines globally, `start(api)`:

```lua
return { start = function(api)
  api:on("enable", function() api:log("info", "on") end)
end }
```

| Core API (`api:` or `api.`) | Does |
|---|---|
| `api:on(event, ...)` | `install` (first run), `upgrade` (`{from, to}`), `enable`, `disable`, `remove`; host events `line`, `prompt`, `connect`, `disconnect`, `input`; `api:on("command", name, fn)` registers a typed command; GMCP+ `gnext` events |
| `api:off(handle)` | remove a listener or timer |
| `api:timer(ms, fn)` | once, at least 50 ms |
| `api:log(level, text)` | `info`, `warn`, `error` |
| `api.storage` | `get`, `set`, `delete`: the package's own key-value store |
| `api:read(path)` | a file of this package by relative path, or nil (no `..`, no symlinks out) |
| `api:read("@ns/name/path")` | a file of a library (`kind: library`) this package lists in `requires` and is linked to, read-only, or nil. No permission is needed; no other package can be named. The same path works wherever the UI takes a file of the package: `wpmu.ui._raw.read`, `wpmu.ui._raw.mudart.info`/`frame`, canvas `png` layers and fonts |
| `api:send(text)` | send a command: needs `send` |
| `api:panel{x, y, w, h, text, align}` | a small panel; text is literal; returns a handle with `text(s)` and `close()` |

Rules: one callback at a time; a callback must not block; 50 ms budget per callback in the standard
(the engine's own Lua limits, section 7 of `docs/guide/impl/lua-engine.md`, are what is enforced
today: not verified against the 50 ms figure); an error is logged and the callback is not called again
for that event; three errors in ten seconds disable it. A lifecycle failure stops the package; a failed
`upgrade` is reverted with the old storage.

### Permissions

Declared in `permissions`, granted by the player (some asked at first use). Known to the Lua binding:
`send` (`api:send`, `wpmu.send`, `wpmu.tf`, `gnext:send`, buttons that send), `lines` (`line` and
`prompt` events), `input` (`input` listener and `wpmu.alias`; also covers replacing the typed line),
`ui:commands` (typed commands). Without a grant the call fails with `needs the "send" permission`
and `wpmu.send` returns `nil, <reason>` instead of raising. Files: a package reads only its own
files through `api:read`; a Mudlet package may touch `/profile/<name>/` only (`/package grant`
to widen).

**9. A complete standard-package entry** (traced through `TestStdCoreAPI` and
`TestStdSendNeedsPermission` in `lang/lua/stdpkg_test.go`, both passed; the exact script below is a
trimmed version of the one in the first test, not run as written):

```lua
return { start = function(api)
  api.storage.set("n", (api.storage.get("n") or 0) + 1)       -- count starts
  api:on("command", "hello", function(rest) api:send("said " .. rest) end)
  api:on("line", function(text) api:log("info", "saw " .. text) end)
  api:timer(100, function() api:log("info", "tick") end)
  local p = api:panel({x = 1, y = 2, w = 40, h = 3, text = "<b>literal"})
  p.text("changed")
end }
```

In the test, with `send`, `lines` and `ui:commands` granted, typing `hello there` sends `said there`;
the package's storage `n` is `1`; two windows exist for the package (the console and the panel);
after unload the command, the timer and the panel are gone. With no permission, `api:send` raises and
`wpmu.send` returns nil with the reason.

Entries that need a library declare it in the entry's `libraries`; the package's `require` reads only
its own files and the declared libraries.

## 5. Install, package and share

| Task | How |
|---|---|
| install a Mudlet package | `/package install <repo-name \| file \| url>`, answer `/package yes`; `/package link <folder>` for a working copy; `/mudletrepo search <words>` |
| list, update, remove | `/package list`, `/package update`, `/package uninstall <name>`; `enable`, `disable`, `reload`, `info` |
| grant file access | `/package grant <name> fs:read:<path>` or `fs:write:<path>`; `/package revoke` |
| install a standard package | through the package manager or the registry (document 06 of the standard) |
| build one | `gmcpkg check`, `gmcpkg pack`; sign with `wpmupkg keygen/sign` for detached signatures |
| make a Mudlet package | `.mpackage` (zip: `config.lua`, one XML, resources) built with Mudlet or muddler; `.xml` alone also installs |

## 6. Storage and state

| Need | Use |
|---|---|
| a few values shared by a world's native scripts | `wpmu.var` |
| a package's private values | `api.storage` (standard packages) |
| files | native/standard: `api:read` for your own files; Mudlet mode: `io.open` under `/profile` |
| a database | `wpmu.db` (native) or `luasql.sqlite3` / Mudlet's `db:` (Mudlet mode); not available in the web client |
| Mudlet saved state | `table.save("/profile/<name>/state.lua", t)` / `table.load` |

## 7. Testing without a game

- **Unit tests in Go** are how this repository tests Lua: `lang/lua/examples_test.go` builds a runtime with a fake host (`newRT`), loads a file, feeds lines with `r.OnLine("w", line("HP: 30/100"), true)` and typed input with `r.OnInput("w", "k rat")`, advances the fake clock with `h.advance(4 * time.Second)` and asserts `h.sends`. Timers run on the host clock, so no real waiting.
- **Mudlet layer**: `newTestLayer(t)` in `lang/lua/mudlet/layer_test.go` gives a runtime with the pinned Mudlet library; `run(t, rt, m, code)` executes, `eval` reads a value back.
- **Replays**: lines delivered with `live=false` re-run gag, hilite and spans without side effects; use them to test a gag.
- **The console**: `/lua <code>` runs a snippet in the persistent `console` environment (`Runtime.Exec`); `print` writes to the log, not the console. Not run here.
- A headless client (`wpmu --headless`) exists; no walkthrough of running a Lua script with it was verified for this page.

## 8. Debugging

- `wpmu.log("text", "warn")`, `print(...)` and `api:log(level, text)` go to the host log under your script's or package's name; errors are reported there with the chunk name (`[string "Timer: N"]` for Mudlet timers).
- Mudlet-mode compile errors use Lua 5.1 wording (`[string "..."]:2: ...`). `tempTimer("code string")` with bad code answers -1 and prints the reason.
- Instruction, memory and time limits stop a call and say which (`ErrBudget`, `ErrMemory`, deadline); the runtime stays usable. Three breaches in 60 s disable the package or the world's Mudlet scripts until `/lua_reload`.
- `/package info <name>` lists what a Mudlet package is running; `wpmu.stats()` counts a world's native triggers, aliases, timers and handlers.
- `debug` is not offered in native Lua; in Mudlet mode `debug.getinfo`, `traceback` and `getlocal` exist.

## 9. Common mistakes

| Mistake | Fix |
|---|---|
| `goto`, `//`, `&`, integer division, `utf8.*`, `bit.*` in native Lua | Lua 5.1: use `math.floor(a / b)`; no bit library |
| Using Go-style regex limits: backslash in a Lua string | double it: `"^HP: (\\d+)"` (or `[[...]]`); patterns of triggers are PCRE2, but `string.find` takes Lua patterns |
| Trigger `match` with `*` meaning "any" while also giving `regex = true` | globs only apply when `regex` is false |
| Expecting `wpmu.send` to run aliases | it sends as is; per design doc 07 `wpmu.input(text)` runs aliases (not verified in code) |
| Calling `send` while the line is a replay | it returns `false`; gate with `m.live` if you need to know |
| Registering a handler on every `connect` | each registration stacks; remove the old id |
| `require "mylib"` for a file outside the package | only the package's own files and declared libraries resolve |
| `io.open` / `os.execute` in a native script | not present in native Lua; use Mudlet mode's `/profile` files, `wpmu.var`, or `wpmu.db` |
| Heavy work in a trigger | 100 ms soft, 1 s hard per handler; split with `wpmu.sleep`, `wpmu.after` or `wait` |
| `string.rep` of a huge size | capped at 4 MiB |
| `#t` after a table constructor with mixed array and large numeric keys | differs from reference Lua (gopher-lua) |
| Assuming `pairs` order | not stable across implementations |
| Calling the mapper, `playSoundFile`, `ttsSpeak` | stubs that raise; check `docs/guide/compat/lua-mudlet.md` |
| Assuming Mudlet mode in the web client | the web client runs native Lua only |

## Open items

- The `.wpk` format is retired in favour of `.mudcpk` (gmcpkg); manifest, permission names and install commands above follow the standard's draft 0.1 and may change.
- Namespace sharing between packages of one publisher (shared data, widgets, code): ADR pending.
- Planned in `lang/lua/README.md`: memory per world, blocking work (HTTP, large queries) resuming the coroutine; the other items of its older list are built (see the Lua compatibility page).
- `/package grant` and `mudlet_push` defaults may change with the consent work.

## Adding a JavaScript script

An entry may also run a script in JavaScript as part of the same package (`also`, with `"requires": ["entry-also"]`). The two talk through `wpmu.pkg.on` and `wpmu.pkg.raise`. See [packages with scripts in two languages](../abi/events-and-triggers.md#packages-with-scripts-in-two-languages), and [what an event carries](../abi/events-and-triggers.md#what-an-event-carries).
