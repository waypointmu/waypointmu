# Lua API and Mudlet compatibility

Status: approved 2026-12-02

## Real Lua 5.1, one state per world, Mudlet's API routed onto wpmu.*

Lua runs in gopher-lua, one state per world, owned by the engine loop. Our own API is `wpmu.*`, a one-to-one mirror of the Go Client API (03). Mudlet compatibility has two halves (ruling R5): Mudlet's own pure-Lua library (GUIUtils, Geyser, StringUtils, DB and the rest) is vendored unmodified as plain files that are installed next to the binary and loaded at run time, never compiled into it, pinned to a Mudlet release with its licence and notices; the functions Mudlet implements in C++ are ours, each a thin gopher-lua wrapper over the Go Client API that TF and JS share. Our differences live in an overlay loaded after Mudlet's files. Mudlet's Lua specs are the compatibility suite. Where sections below describe re-implementing Mudlet's Lua (Geyser, GUIUtils, db:), R5 supersedes them: that Lua is vendored, and only the C++-side functions are written by us. Mudlet packages in one world share globals, as they do in Mudlet; worlds never see each other.

```
+-- One world (gopher-lua LState, owned by the engine loop) ---------------------------------+
|  Mudlet packages and user Mudlet scripts          Native wpmu packages                    |
|  (per-package env proxy -> shared world globals)   (private env per package; reads stdlib  |
|            |                                        and wpmu, writes stay private)         |
|  Mudlet compat layer (ours, MIT)  ------------->  wpmu.* (lang/lua binding)                |
|  cecho, send, tempTimer, Geyser, db:, io via vfs   session, line, trigger, gmcp, event,    |
|                                                    timer, fs, store, ui, head ...          |
+--------------------------------------------------------------------------------------------+
   waypointmu Go Client API on the engine loop: trigger.Registry (lua Matcher), gmcp.State,
   event.Bus, vfs.FS, store.DB, ui.Trees, perm.Manager, pkg.Manager, head.Hub
```

| Figure | Meaning |
|---|---|
| 101 of 798 | Mudlet functions the 4 sample packages call |
| 1,018 | calls to them in 17,851 lines |
| 44% | of those calls are send or cecho |
| 167 | setStyleSheet calls to translate |

## 1. The runtime: one state per world, environments per package

- **Engine:** gopher-lua (pure Go, Lua 5.1), as today's `squatClientDaemon/pkg/lua`, from our fork `github.com/waypointmu/gopher-lua` (v1.1.3: yuin/gopher-lua v1.1.2 plus a compiler fix for `x = A and B` into an existing local; the fix is offered upstream). Mudlet is exactly Lua 5.1, so `setfenv`, `unpack`, `loadstring` and 5.1 patterns behave as packages expect.
- **One `LState` per world**, created when the world's first Lua package or script loads, owned by the engine loop (02: everything a script sees is loop-owned). Today's mutex and `ExecInCallback` go: TF calling Lua and Lua calling TF are plain calls on the same goroutine.
- **Mudlet environments.** Mudlet packages expect one shared global space: a UI package defines `myui = {}` and the next package uses it; Geyser is one shared global. So all Mudlet packages and the user's Mudlet scripts of a world share one world global table. Each package still gets a thin proxy environment (`__index` and `__newindex` to the world table) whose only job is to carry its **owner**: the binding reads `getfenv` of the calling function to know which package registered a trigger, timer, handler or widget, so uninstalling removes exactly its things.
- **Native environments.** A package written for `wpmu.*` (manifest `language: "lua"`) gets a private environment: reads fall through to the stdlib and `wpmu`, writes stay private. Native packages share nothing unless they use events or the store.
- **Client extensions** written in Lua get their own state, outside every world (C4).
- **Isolation unit** is the world: a world's state never holds another world's tables, so cross-world leaks are impossible by construction.

### Budgets and interruption

| Limit | Default | On overrun |
|---|---|---|
| Per call (trigger, timer, event handler, click) | soft 100 ms, hard 1000 ms | soft: logged; hard: the call is interrupted (`LState` context cancelled), error printed once |
| Alias handler for typed input | hard 5 s | interrupted, as above |
| Instruction count per call | 50 M | same as the hard limit |
| Forwarding hooks | 2 ms | hook off for that head (05) |
| Memory per world (this runtime) | `script_memory` 64 MiB | the call fails |
| Package load (top-level chunk) | hard 5 s | install fails and rolls back |
| Repeated breaches | three hard breaches in 60 s | that package (not the world) is disabled and shown in Security with Re-enable |

All limits can be overridden per world. TF has no wall-clock limit, only its own `max_iter`/`max_recur` (C7).

### Binding to the engine

- `lang/lua` implements `waypointmu.Language` with `Name() == "lua"`; `Matcher()` compiles Mudlet's pattern types (substring, regex, begin of line, exact, Lua function, line spacer, colour, prompt) with regexes on `go-pcre`, never Go's RE2.
- Lines from the game: engine, TF, Lua, JS, as in 03; inside Lua, Mudlet's tree order (section 3). Typed input follows C14: every line goes through gtfparser first; Lua aliases, then JS aliases, run at the send boundary (see Aliases below).
- Blocking work (HTTP, large db queries, downloads, capture) runs on workers or the loop's async machinery and resumes the Lua coroutine on the loop, or raises Mudlet's events (`sysGetHttpDone`...), never by blocking the state.
- `os.execute`, `io.popen`, `loadlib`, `require` of C modules: absent for packages; `require` resolves Lua modules inside the package and the world's virtual home.

## 2. wpmu.*: the native Lua API, one module per Go package

> **As built (note added 2026-12-15).** This section is the design. The Lua binding in `lang/lua/api.go` installs these tables on `wpmu`: `var`, `ui`, `clipboard`, `hints`, `regex`, `speech`, `http`, `input`, `settings`, `pkg`, `items`, `session`, `db`, and the gnext object (`gnext.go`). `wpmu.kv` and `wpmu.fs` as named below were not found as tables there, and `wpmu.http` follows the design only in part. Where this section and the code differ, the code wins: see `docs/guide/abi/language-mapping.md` (the same call in each language) and `docs/guide/compat/lua-mudlet.md`. Not verified table by table.

Names and arguments follow the Go API one to one; Go's `(value, error)` becomes Lua's `value` or `nil, "message"`. Calls default to the current session (the one whose line or input is being handled, else the focused one); every call that takes a session accepts an optional session id first.

**Naming.** The Lua binding spells multi-word names in snake_case (`add_supports`, `request_echo`), the JS binding in camelCase (`addSupports`, `requestEcho`); both bind the same Go call. Where 03 or 09 write a dotted form (`wpmu.gmcp.supports.add`), the Lua binding accepts it too.

| Module | Functions | Go |
|---|---|---|
| `wpmu.session` | `current()` `get(id)` `list()` `foreground()` `connect(world, opts)` `disconnect(reason)` `world()` `capture(cmds, {timeout, accept, visible})` (yields; returns line texts) | session.Manager, Session.Capture |
| `wpmu.send / input / echo` | `send(text, {echo=})` `send_raw(bytes)` `input(text)` (aliases run) `echo(spans or text)` `request_echo(local)` `remote_echo()` | session.Session |
| `wpmu.line` | `current()` -> cursor: `text()` `select(s, n)` `select_range(a, b)` `select_all()` `replace(t)` `insert(t)` `fg(c)` `bg(c)` `attr(name, on)` `link{url=\|action=}` `gag()` `tag(t)`; `buffer(session):since(seq, max)` `:search(q, max)` | line.Cursor, line.Buffer |
| `wpmu.trigger / alias / key / prompt` | `add{pattern, style, fn, name, group, world, shots, fall, enabled}` -> handle; `remove(id)` `enable(id, on)` `enable_group(name, on)` `find(name)` | trigger.Registry |
| `wpmu.gmcp` | `get(path)` `tree()` `send(pkg, data)` `on(pkg, fn)` `supports()` `add_supports(...)` `remove_supports(...)` | gmcp.State |
| `wpmu.on / off / raise` | `on(name, fn)` -> handle; `off(h)` `raise(name, ...)` | event.Bus |
| `wpmu.timer` | `after(s, fn)` `every(s, fn)` `stop(id)` `remaining(id)` | timer.Timers |
| `wpmu.fs` | `read(path)` `write(path, data)` `append` `remove` `rename` `mkdir` `list(dir)` `stat(path)` `exists(path)` (synchronous to the script; a worker runs them while the coroutine yields; 16 MiB cap) | vfs.FS |
| `wpmu.kv / wpmu.db` | `kv.get/set/delete/keys(prefix)`; `db.exec(sql, ...)` `db.query(sql, ...)` -> rows (synchronous to the script) `db.query_async(sql, args, fn)` | store.KV, store.DB |
| `wpmu.fetch` | `fetch(url, {sha256, max_size})` -> body (yields; perm `net:<host>` or the game's pack URLs) | fetch.Client |
| `wpmu.ui` | `mount(surface, node)` -> tree; `apply(tree, ops)` `unmount(tree)` `bind(tree, id, prop, path)` `set_data(root, value)`; `tree:patch(ops)` `tree:set(id, prop, v)` `tree:unmount()`; `on(tree, id, event, fn)`; `workspace(spec)` -> handle (`set_pane`, `patch`, `set_menus`, `enable`, `set_status`, `dialog`, `prompt`, `confirm`, `pick`, `focus`, `title`, `close`, `on`) | ui.Trees, ui.Workspace |
| `wpmu.display / supports` | `display()` -> caps table; `supports(name)` -> ok, how ("full"\|"degraded"\|"none") | display.Registry |
| `wpmu.media` | `play(cue)` `stop(match)` `pause(match)` `load(cue)` `mute(on)` | media.Player |
| `wpmu.perm` | `has(cap)` `request(cap, why, fn)` `grants()` | perm.Manager |
| `wpmu.pkg` | `self()` (manifest, folder) `list()` `install(src)` (gated) `uninstall(id)` | pkg.Manager |
| `wpmu.commands / menu` | `commands.add(name, fn, {usage, help, menu})` `commands.remove(name)`; `menu.add(link_kind, label, fn)` | Engine.Commands |
| `wpmu.head` | `on("attach"\|"detach"\|"display", fn)` `filter(fn)` `filterModel(fn)` `onInput(fn)` `echo(id, text)` `variant(id, session, patch)` `list()` | head.Hub, head.Hooks |
| `wpmu.worlds` | `list()` `get(name)` `put(world)` (gated) | world.Book |
| `wpmu.http` | `get(url, fn)` `post(url, body, fn)` (net grant; same origin auto for game packages) | worker + perm |
| `wpmu.notify / clipboard / log` | `notify(text)` `clipboard(text)` `log(level, text)` | perm-gated head calls |

### A native package

```lua
-- vitals.lua (manifest language "lua")
local hp = wpmu.ui.mount({surface="dock", dock="right", title="Vitals"}, {
  widget="col", children={
    {id="hp", widget="gauge", label="Health",
     bind={value="@gmcp.Char.Vitals.hp", max="@gmcp.Char.Vitals.maxhp"}, tone="ok"},
    {id="sp", widget="gauge", label="Spirit",
     bind={value="@gmcp.Char.Vitals.sp", max="@gmcp.Char.Vitals.maxsp"}},
  }})

wpmu.trigger.add{pattern="^You are bleeding", style="regex", fn=function(c)
  c.cursor:select_all(); c.cursor:fg("#ff6f59")
  if wpmu.supports("notify.desktop") then wpmu.notify("Bleeding") end
end}

wpmu.gmcp.on("Char.Vitals", function(pkg, v)
  if v.hp < v.maxhp * 0.2 then wpmu.send("drink health") end
end)
```

### Conventions

- Colours are always RGB strings or `{r,g,b}`; the renderer quantises (04).
- Every registration returns a handle with `:remove()`, `:enable(bool)`; unloading a package removes all of its handles.
- A GUI-only call on a terminal returns `nil, "unsupported"` and logs once per package; it never raises an error.
- File, store, fetch and capture calls are synchronous to the Lua script: the work runs off the loop while the coroutine yields (C22). `wpmu.http` and `wpmu.db.query_async` are callbacks.
- Permission-gated calls (`net`, files outside the folder, `notify`, `clipboard`) ask once through `wpmu.perm.request` and return `nil, "denied"` until granted.
- Old names: `squat` (`require("squat")`, `squat.*`, `squat.ui`) stays as an alias of `wpmu` for one release, with a deprecation notice, then is removed (N3).

## What the sample packages actually call

Re-counted from the four sample packages in `~/mush/clients` (Icesus, Starmourn UI, Starmourn Stellar, Duris): 99 Lua sources, 17,851 lines, comments removed. A name counts when it is called as a global function and is one of Mudlet's 625 C-registered or 173 Lua-defined globals.

Findings that set the order of work:
- `send` and `cecho` alone are 44% of all calls; output, sending and temp timers cover most of the rest.
- `gmcp` is referenced 286 times and `matches` 220 times: both must be exact.
- `Geyser.Label` (81) dominates the UI; `:setStyleSheet` is called 167 times.
- File access is real: `io.exists` 22, `os.remove` 21, `io.open` 12, `getMudletHomeDir` 32. The virtual home has to work on day one.
- `rex.*` is never called directly; PCRE is still needed for regex triggers (78 of the 133 muddler triggers are regex).
- Mapper calls appear (`roomExists` 5, `addRoom` 4); `db:` twice; `lpeg` never.

| Most called | Calls |
|---|---|
| `send` | 227 |
| `cecho` | 218 |
| `killTimer` | 34 |
| `echo` | 34 |
| `registerAnonymousEventHandler` | 33 |
| `getMudletHomeDir` | 32 |
| `deleteLine` | 31 |
| `tempTimer` | 23 |
| `getEpoch` | 16 |
| `tempAlias` | 16 |
| `sendGMCP` | 13 |
| `killTrigger` | 13 |
| `selectCurrentLine` | 12 |
| `copy` | 11 |
| `getLines` | 11 |

Trigger pattern types in the muddler sources: regex 78, substring 17, exact 15, begin of line 14, Lua function 6, prompt 3; 5 triggers are multi-line. The two XML packages hold their logic in scripts and aliases.

## 3. The Mudlet compatibility layer, group by group

The function-by-function inventory (all 588 C++ functions of Mudlet 4.22.0, their status and the Client API each maps to) and what phase 1 implements are in 14-mudlet-functions.md.

Written by us from Mudlet's documented behaviour; Mudlet's source is read only to settle how something behaves. Status: **exact** behaves as Mudlet does; **differs** works with a stated difference; **stub** exists and returns a harmless value; **unsupported** returns `nil, "unsupported"` and logs once. Priority 1 is needed to run the sample packages at all.

| Group | Functions (sample calls) | Status | Maps to | Prio |
|---|---|---|---|---|
| Sending and input | `send` 227 `sendAll` 3 `expandAlias` 8 `appendCmdLine` 10 `getCmdLine` 1 `clearCmdLine` `speedwalk` 1 `sendRaw` | exact | session.Send / Input; command line via head input | 1 |
| Output | `cecho` 218 `echo` 34 `decho` 7 `hecho` 3 `print` 10 `display` 1 `insertText` `cecho2string` 2 `ansi2decho` 1 | exact | Session.Print with RGB spans | 1 |
| Links and popups | `dechoPopup` 10 `cechoLink` 4 `dechoLink` 2 `echoLink` `insertLink` `setLink` | differs | Span.Link; menu widget on wpmu | 2 |
| Line cursor | `deleteLine` 31 `selectCurrentLine` 12 `selectString` 7 `selectSection` 7 `replace` 2 `deselect` 5 `moveCursor` 10 `moveCursorEnd` 5 `setFgColor` 5 `setBgColor` 6 `setBold` 1 `setUnderline` 1 `resetFormat` 7 | exact | line.Cursor | 1 |
| Reading lines | `getLines` 11 `getLastLineNumber` 8 `getLineNumber` 1 `getCurrentLine` 1 `isPrompt` 6 `isAnsiFgColor` 6 `getFgColor` 4 `getBgColor` 4 `copy` 11 `paste` 1 `appendBuffer` 8 | exact | line.Buffer, Cursor | 1 |
| Temp triggers, aliases | `tempAlias` 16 `killAlias` 10 `tempRegexTrigger` 6 `tempTrigger` 4 `tempLineTrigger` 4 `tempExactMatchTrigger` 1 `killTrigger` 13 `setTriggerStayOpen` 6 `enableTrigger` 1 `disableTrigger` 1 | exact | trigger.Registry (lua Matcher) | 1 |
| Timers | `tempTimer` 23 `killTimer` 34 `enableTimer` 1 `disableTimer` 1 `remainingTime` `createStopWatch` family | exact | timer.Timers | 1 |
| Keys | `killKey` 4 `tempKey` `permKey` `enableKey` | differs | trigger Kind Key; some combinations unseen by terminals | 2 |
| Events | `registerAnonymousEventHandler` 33 `raiseEvent` 1 `killAnonymousEventHandler` `raiseGlobalEvent` | exact | event.Bus (raiseGlobalEvent differs) | 1 |
| GMCP and protocols | `gmcp` (286 refs) `sendGMCP` 13 `msdp` `sendMSDP` `sendATCP` `sendTelnetChannel102` | exact | gmcp.State; channel 102 stub | 1 |
| Pattern globals | `matches` (220 refs) `multimatches` 4 `line` (75) `command` (47) | exact | trigger.Match -> Lua tables | 1 |
| Time | `getEpoch` 16 `getTime` 1 `getTimestamp` 3 `os.time` 20 `os.date` 6 | exact | core.Clock | 1 |
| Files and home | `getMudletHomeDir` 32 `io.exists` 22 `io.open` 12 `os.remove` 21 `os.rename` 6 `lfs.attributes` 2 `lfs.dir` 2 `lfs.mkdir` 2 `table.save` 4 `table.load` 5 | differs | vfs (virtual /profile) | 1 |
| JSON, utf8 | `yajl.to_string` 5 `yajl.to_value` 2 `yajl.null` 2 `utf8.len` 2 `utf8.sub` 1 | exact | encoding/json, Go utf8 module | 1 |
| Lua utilities | `spairs` 4 `table.contains` 3 `table.keys` 2 `table.index_of` 1 `table.n_filter` 1 `string:title` 14 `string.split` `string.trim` `string.starts` | exact | our own Lua (MIT), same names | 1 |
| Geyser | `Geyser.Label` 81 `Gauge` 12 `MiniConsole` 11 `Container` 10 `HBox` 6 `CommandLine` 6 `VBox` 4 `ScrollBox` 3 `UserWindow` 1 `Mapper` 1; methods `setStyleSheet` 167 `echo` 121 `hide` 80 `show` 46 `setClickCallback` 35 `setValue` 34 `resize` 22 `move` 17 | differs | ui.Trees; our own Geyser from its documented API | 2 |
| Window functions | `clearWindow` 10 `getMainWindowSize` 8 `calcFontSize` 5 `setBorderTop/Left/Right/Bottom` 19 `setBorderSizes` 1 `showWindow` 2 `hideWindow` 1 `createMiniConsole` 1 `setWindowWrap` 1 `getFontSize` 1 `enableClickthrough` 1 `getMousePosition` 1 `getImageSize` 1 `setBackgroundColor` 1 | differs | ui.Trees + display caps; borders shrink the textport region | 2 |
| App-wide style | `setAppStyleSheet` 1 | stub | theme tokens only for the subset; rest ignored | 3 |
| Mapper | `roomExists` 5 `addRoom` 4 and 150 more | stub | mapper data API in store early; map widget later | 2 |
| Database | `db:create` `db:add` `db:fetch` `db:update` `db:delete` `db:merge_unique` (2 refs) | differs | store.DB, SQLite only (modernc.org/sqlite); our own db: from docs | 2 |
| Media | `playSoundFile` `playMusicFile` `stopSounds` `stopMusic` `loadSoundFile` `purgeMediaCache`; Client.Media | exact | media.Player | 2 |
| HTTP and downloads | `downloadFile` 1 `getHTTP` `postHTTP` `putHTTP` `deleteHTTP` `customHTTP` | differs | worker + perm net grant; events sysDownloadDone, sysGetHttpDone... | 2 |
| Packages and info | `getPackageInfo` 2 `getPackages` 1 `installPackage` `uninstallPackage` `getProfileName` 1 `getConnectionInfo` 1 `getMudletVersion` `getOS` | exact | pkg.Manager; installPackage gated for packages | 2 |
| Clipboard, URLs | `setClipboardText` 1 `getClipboardText` `openUrl` 3 | differs | perm-gated head calls | 2 |
| Regex module | `rex.new` `rex.match` `rex.find` `rex.gsub` `rex.gmatch` `rex.split` (no direct calls in samples) | exact | go-pcre | 2 |
| lpeg | `require "lpeg"` (no calls) | unsupported | absent, as in a Mudlet build without it; LuLPeg later | 4 |
| Shell and native code | `os.execute` `io.popen` `package.loadlib` | unsupported | refused for packages; user scripts keep them only in wpmu | - |
| Speech, MMCP chat, Discord, IRE composer | `ttsSpeak` family, `chatCall` family, `setDiscord*` | stub | stub until those features exist | 4 |

### matches, multimatches, line, command

- `matches[1]` is the whole match, `matches[2..n]` the groups (1-based, Mudlet's shape); named groups also appear as `matches.name`. Built from `trigger.Match` (whose `Groups[0]` is the whole match).
- `multimatches[i][j]`: for multi-line triggers, pattern `i`'s whole match and groups.
- `line` is the current line's text; `command` the last command sent. Both are set before each trigger or alias runs and are read-only by convention, as in Mudlet.
- For substring, exact and begin-of-line patterns, `matches[1]` is the matched text.

### The select cursor

`selectString`, `selectSection`, `selectCurrentLine`, `replace`, `setFgColor`, `setBgColor`, `setBold`, `setUnderline`, `deselect`, `resetFormat`, `deleteLine`, `moveCursor`, `moveCursorEnd`, `insertText` all drive `line.Cursor` for the line being dispatched. Outside a trigger they act on the main console's last line (Mudlet's default window `"main"`), or on a named miniconsole's buffer.

- `selectString(text, n)` returns the 0-based position or -1, as Mudlet.
- `moveCursor`/`getLines`/`getLastLineNumber` on `"main"` use the session's scrollback with Mudlet's 0-based line numbers.
- **differs:** editing a line older than the current one changes the stored copy and is re-sent to heads as a replace; a head may already have shown the old text.

### Output formatting

- `cecho` resolves names from Mudlet's colour table (`color_table`, reimplemented with the same names and RGB values) to RGB spans; `decho` takes `<r,g,b:r,g,b>`; `hecho` takes `#rrggbb` forms. All produce RGB; terminals quantise.
- `dechoPopup`/`cechoLink`/`echoLink`: links whose action is a Lua function or a command string; the GUI shows the popup menu, wpmu a focus-mode menu (04 `menu`).
- `echo`, `print`, `display` write local lines (Origin Script); `print` joins arguments with tabs as Lua does.

### Events

- `registerAnonymousEventHandler(name, fn or "fnName", once)` returns an id; `killAnonymousEventHandler(id)`. Handlers receive `(eventName, ...)` in Mudlet's argument order.
- `raiseEvent(name, ...)` raises in the same world; **differs:** `raiseGlobalEvent` reaches only the user's own scripts in other worlds, never packages (Q-LUA3). A world's Mudlet packages may overwrite each other's globals and files, as in Mudlet; they can never leave the world (Q-LUA2).
- GMCP events: for `Char.Vitals` Mudlet raises `gmcp.Char` then `gmcp.Char.Vitals`, each with the arguments `(event, "gmcp.Char.Vitals")`, after the table is updated; a message that fails to decode keeps the old value and raises nothing. We do exactly that.

### gmcp and sendGMCP

- The global `gmcp` is a read view of `gmcp.State` for the world's session: a message for `A.B` replaces `gmcp.A.B`; Mudlet's merge cases are merged the same way.
- `sendGMCP("Pkg.Msg data")`, `sendMSDP`, `sendATCP` go out on the session. `Core.Supports` edits go through `gmcp.AddSupports`.

## Permanent triggers: Mudlet's tree semantics

Triggers, aliases, timers, keys and buttons from packages form trees (groups and folders). The Lua matcher walks them in Mudlet's order:

1. **Depth-first tree order**, as listed in the package. Every enabled trigger whose patterns match fires; there is no priority and no stop (Mudlet has none), only `deleteLine`.
2. **Groups:** a disabled group disables its subtree; `enableTrigger(name)` / `disableTrigger(name)` act on every trigger or group with that name in the world.
3. **Chains:** a trigger with children is a chain head. Its children are tested only while the chain is open: it opens when the head fires and stays open for its **fire length** (`mStayOpen` lines; `setTriggerStayOpen` changes it at run time), counting lines after the opening one.
4. **Filters:** a filter head passes only its match (or first group) to its children instead of the whole line.
5. **Multi-line (AND) triggers:** all patterns must match within `delta` lines, in order; `multimatches` holds each pattern's result.
6. **Pattern types** 0 substring, 1 regex (PCRE), 2 begin of line, 3 exact, 4 Lua function (true fires), 5 line spacer, 6 colour (fg/bg ANSI or RGB), 7 prompt.
7. **Temp triggers** (`tempTrigger`, `tempRegexTrigger`, `tempExactMatchTrigger`, `tempBeginOfLineTrigger`, `tempColorTrigger`, `tempLineTrigger`, `tempPromptTrigger`, `tempComplexRegexTrigger`) are appended after the permanent tree, in creation order; an expiry count kills them after N fires.

### Aliases, timers, keys

- Aliases: regex, tree order, the first matching alias consumes the input (Mudlet sends nothing else); `expandAlias(cmd, echo)` runs the chain as if typed, `send` bypasses it.
- **Where aliases run (C14):** every typed line, from any head, enters gtfparser exactly as in gtf today. `/` commands run in TF; plain text goes through TF's SEND hooks. Then, at the send boundary (`Host.Send`), Lua aliases and then JS aliases see the line; a matching alias consumes it unless it sends. A user with no TF SEND hooks therefore sees Mudlet's behaviour on the raw line. **differs:** Mudlet aliases whose pattern starts with `/` never fire, because TF takes those lines.
- Timers: `tempTimer(s, fn, repeating)` on `timer.Timers`; permanent timers with hours/minutes/seconds/ms; offset timers as children; `killTimer`, `enableTimer`, `disableTimer`, `remainingTime`.
- Keys: Mudlet key codes and modifiers (`mudlet.key`, `mudlet.keymodifier` tables) map to the engine's key names; wpmu cannot see every combination a terminal swallows (Ctrl+Shift letters, some function keys) and reports them in `wpmu.supports("keys.<combo>")`.
- Buttons (ActionPackage): toolbars become a `row` of `button` widgets in a docked box; push-down buttons are `toggle`s.

### Where TF and Lua meet

For lines from the game, TF matches first, then Lua, then JS. Every language sees every line: a TF gag sets the line's `gagged` flag and acts on display only. A Lua `deleteLine` hides it for display and logs a gagged copy, as TF's `-ag` does. For typed input see Aliases above.

## 4. Loading .mpackage, .xml and muddler packages

| Input | How it loads |
|---|---|
| `.mpackage` / `.zip` | zip with `config.lua` (package metadata: `mpackage`, `title`, `version`, `author`, `dependencies`, `icon`, `description`, `created`), one `<name>.xml`, and resources |
| `.xml` | a Mudlet package document alone; metadata from its root and the file name |
| muddler project | developer mode only (Q-LUA5): a folder with `mfile` and `src/{triggers,aliases,scripts,timers,keys}` (JSON plus Lua) loaded as if built; for release, muddler's built `.mpackage` |

### The XML schema we read

- `MudletPackage` root with `TriggerPackage`, `TimerPackage`, `AliasPackage`, `ActionPackage`, `ScriptPackage`, `KeyPackage`, `VariablePackage`, `HelpPackage`.
- Each holds items and groups (`Trigger`/`TriggerGroup`, ...) with attributes (`isActive`, `isFolder`, `isMultiline`, `isFilterTrigger`, colour flags...), a `name`, `script`, and for triggers `regexCodeList` plus `regexCodePropertyList` (pattern types), `mStayOpen`, `conditonLineDelta`, colours, sound.
- Unknown elements and attributes are kept in the stored copy and ignored, so a newer Mudlet's packages still load.
- `VariablePackage` restores saved variables into the world globals.

### Install, uninstall, upgrade

1. `pkg.Manager` checks and stores the file under its hash (`<world>/packages/<sha256>`); resources unpack into the package's folder.
2. Items are registered under the package's owner; `ScriptPackage` scripts run in tree order in the package's proxy environment (budget 5 s in total).
3. Events, Mudlet's names and order: `sysInstallPackage(name, path)` then `sysInstall(name)`; for modules the `Module` variants.
4. **Uninstall:** `sysUninstallPackage` and `sysUninstall` are raised first, so the package can clean up; then everything it owns is removed (triggers, timers, handlers, widgets, keys, grant requests). Globals it wrote to the shared world table stay, as in Mudlet.
5. **Upgrade:** install the new version beside the old; when its load succeeds, uninstall the old; on any error the new one is removed and the old stays (Mudlet has no rollback).
6. `installPackage`, `uninstallPackage`, `getPackages`, `getPackageInfo`, `setPackageInfo` work for the user; a package calling `installPackage` needs a grant.
7. The Mudlet package repository (`mpkg` index) is browsed from Preferences -> Packages as a read-only source, off by default and arriving after install-from-file (Q-PRF5, 11); mpkg itself is not needed.

### The virtual home

`getMudletHomeDir()` returns `"/profile"`. Under it, each installed package's resources appear read-only at `/profile/<package>/`, and the rest is the world's writable Mudlet area (shared by that world's Mudlet packages, quota 256 MiB). `io.open`, `io.exists`, `io.lines`, `os.remove`, `os.rename`, `lfs.*`, `table.save`/`table.load` all resolve through `vfs`; `..`, absolute host paths and symlinks out return an error.

## 5. Client.GUI: a game offering a Mudlet package

As decided in 06: the setting is `mudlet_push` in wpmu and "Mudlet packages the game offers" in the WaypointMU Client, **Automatic / Ask / Never**, default **Never**, per world override.

1. All three forms are parsed: GMCP JSON `{"version","url","baseui"}` plus our optional `sha256` and `sig`, GMCP raw `version\nurl`, ATCP `client.gui`. The JSON lands in `gmcp.Client.GUI` either way.
2. **Never:** dropped, one notice per world ("This game offers a Mudlet interface; allow it in Security").
3. **Ask:** a prompt with URL, size, SHA-256 and version, for each new package or version. wpmu shows it as a one-key TF prompt line.
4. **Automatic:** install without asking. In all cases https only unless the world allows http, 20 MB cap, stored by hash.
5. **Hash pins (C11):** the sha256 is pinned per origin (game host:port), package id and version; every world entry for the same game shares the pin, while grants stay per world. A different hash for a pinned version is refused.
6. Same version on reconnect: nothing. Different version: upgrade with rollback (section 4). The version is kept per world and package, not one per profile.
7. `baseui: false` is honoured and raises `sysServerGuiInstalled` with no name; a successful install raises it with the package name.
8. The package runs in the world's sandbox like any other Mudlet package: never shell, files only under `/profile`.

## 6. Telling our client from Mudlet

- **`wpmu`** exists only on our client. `if wpmu then ... end` is the recommended check.
- **`getMudletVersion()`** returns the Mudlet release our compat layer is tested against, in all its forms (`"string"`, `"table"`, `"major"`, ...), with no suffix so version parsers keep working: **5.1.2** now (4.22.0 until 2026-12-03), the release tag the vendored `mudlet-lua` library is pinned to, updated each time we re-test against a newer Mudlet (Q-LUA1). Of the samples, only Duris calls it, guarded, for a bug-report line.
- **`getClientInfo()`** (ours, also on Mudlet through wpmucompat) returns `{name="WaypointMU", version, frontend="gui"|"tui"|"headless", mudlet="5.1.0"}`; `frontend` tells the WaypointMU Client (gui) from wpmu (tui, headless).
- `getOS()` answers the real OS. The `mudlet` global table (`mudlet.key`, `mudlet.cursor`, ...) exists with Mudlet's names.

### wpmucompat.lua (optional, MIT)

A file package authors may ship so the same code runs on Mudlet and on us. On our client it does nothing (the real `wpmu` is already there).

```lua
-- wpmucompat.lua: MIT. Lets a package call wpmu.display/supports
-- and getClientInfo on Mudlet too.
if wpmu then return end
wpmu = { compat = true }
function wpmu.display()
  local w, h = getMainWindowSize()
  return { frontend = "gui", depth = 16777216, width = w, height = h,
           client = { name = "Mudlet", version = getMudletVersion("string") } }
end
function wpmu.supports(name) return true, "full" end
function getClientInfo()
  return { name = "Mudlet", version = getMudletVersion("string"),
           frontend = "gui", mudlet = getMudletVersion("string") }
end
registerAnonymousEventHandler("sysWindowResizeEvent", function()
  raiseEvent("wpmu.display")
end)
```

## 7. What Mudlet UI calls do on wpmu

Every UI call builds the widget tree (04); wpmu renders it in cells. Nothing crashes on a terminal: unsupported parts degrade or return `nil, "unsupported"`.

| Mudlet call | WaypointMU Client | wpmu |
|---|---|---|
| `Geyser.Label` with text | styled box with text | box with text, rounded border if the stylesheet has a radius |
| `Geyser.Label` with image or border-image | image | kitty, iTerm2, sixel, half-blocks, else alt text |
| `setStyleSheet` (subset) | theme tokens on the node | colours quantised, padding in cells, fonts ignored |
| `:setClickCallback` | mouse click | mouse click if reported, Enter in focus mode or the Alt-; hint key |
| `setOnEnter` / `setOnLeave` (hover) | hover | none: returns nil, "unsupported" once |
| `Geyser.Gauge` | bar, gradient, image fill | eighth-block bar; gradient per cell at 24-bit, steps at 256, end colour at 16 |
| `Geyser.MiniConsole` / `createMiniConsole` | its own scrollback and font | scroll region with its own buffer; font ignored |
| `Geyser.CommandLine` | extra input line | a field that takes input while focused |
| `Geyser.UserWindow` | separate OS window | a docked panel on the side named by dock |
| `Geyser.Container` / `HBox` / `VBox` / `ScrollBox` | layout boxes | same layout in cells, edges rounded to cells |
| `setBorderTop/Left/Right/Bottom` | reserves space around the main console | reserves whole cells; px / cell size |
| `getMainWindowSize` / `calcFontSize` | pixels | pixels from cells x cell size (real if the terminal reports it, else 8 x 16) |
| `cecho` / `decho` / `hecho` | RGB text | RGB quantised to 256 or 16 with the contrast guard |
| `dechoPopup` / `echoLink` | links and menus | OSC 8 links or focus-mode menu |
| `Geyser.Mapper` | map widget | one cell per room with box-drawing exits (later) |
| `setAppStyleSheet` | partial | ignored except the token subset |

## 8. Test plan

1. **Corpus runs headless.** Each sample package (Icesus, Starmourn UI, Starmourn Stellar, Duris) installs into a headless engine against `fakemush` scripts that replay recorded game sessions with GMCP. Pass: install with no error, the expected widgets in the tree, the expected sends and echoes.
2. **Golden behaviour per function.** For each priority 1 and 2 function, table tests in Go with expected output written from Mudlet's documented behaviour, and where behaviour is unclear, checked once against a real Mudlet run by hand and recorded.
3. **Trigger tree suite:** chains, fire length, filters, multi-line delta, colour triggers, temp trigger expiry, group enable/disable.
4. **Both front ends:** the same recorded sessions drive the WaypointMU Client (widget snapshots compared) and wpmu at 24-bit, 256 and 16 colours (cell snapshots compared).
5. **Sandbox suite:** path escapes, shell calls, cross-world access, budget overruns, uninstall leaves nothing behind.
6. **Usage report:** a tool that lists every Mudlet global a package calls and its status in this layer, run in CI on the corpus and offered to users before installing a package ("3 calls unsupported here"). It also lists the Qt stylesheet properties the package uses that we do not translate; at run time each unknown property is logged once (Q-LUA4).

### Order of work

1. Runtime per world, proxy environments, budgets, `wpmu.*` core (session, line, trigger, event, timer, gmcp, fs).
2. Priority 1 compat: output, send, temp triggers/timers/aliases, events, gmcp, matches, the cursor, virtual home, yajl, utf8, table/string helpers.
3. Package loading and the trigger tree.
4. Geyser on the widget tree with the stylesheet subset; priority 2 UI.
5. Mapper data API (rooms, areas, exits: `roomExists`, `addRoom` and friends), brought forward because the samples call it (Q-LUA6).
6. db: on the store (SQLite only), media, HTTP and downloads.
7. The `map` widget, later.
8. LuLPeg behind `require "lpeg"` when a package needs it.

## Decisions applied

Every conflict and open question this document had is settled in 01-decisions.md, and the rulings are applied above: call limits (C7), hash pins per origin (C11), typed-line order (C14), SQLite only (R3), the `squat` alias (N3), the emulated version (Q-LUA1), the shared world area allowed as in Mudlet, packages never leaving their world (Q-LUA2), `raiseGlobalEvent` to user scripts in other worlds only (Q-LUA3), unknown stylesheet properties logged and reported before install (Q-LUA4), muddler folders in developer mode only (Q-LUA5) and the mapper data API early (Q-LUA6). The hook names, runtimes per world and Mudlet file area are the Go Client API's too (C1, C4, C6). The capture, fetch, workspace and command rows were added from 11.
