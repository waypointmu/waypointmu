# Lua and Mudlet compatibility

What WaypointMU's Lua is, and how much of Mudlet it supports. Checked against waypointmu at commit
`7081876` (2026-12-15). Where a claim could not be checked here it says "not verified".

Two things are called Lua in WaypointMU:

| Name | What it is | Globals you get |
|---|---|---|
| **Native Lua** | `lang/lua`: one sandboxed Lua 5.1 state per world, scripts and packages in private environments, the `wpmu` API | standard safe libraries and `wpmu` (alias `squat`, deprecated) |
| **Mudlet mode** | `lang/lua/mudlet`: a layer on the same state that shares one global table per world and adds Mudlet's API | everything above plus Mudlet's functions, `Geyser`, `db:`, `gmcp`, `matches`, ... |

Mudlet mode needs Mudlet's own Lua library (`mudlet-lua`, pinned to the `Mudlet-5.1.2` tag),
loaded at run time and never compiled in. If the library folder lacks `lua/LuaGlobal.lua` the layer
reports `ErrNotInstalled`, the world gets one notice, and its Lua runs as native Lua.

## 1. The language

| Item | Behaviour |
|---|---|
| Implementation | gopher-lua, pure Go, from the fork `github.com/waypointmu/gopher-lua` v1.1.3 (yuin/gopher-lua v1.1.2 plus compiler and VM fixes) |
| Version | Lua 5.1 semantics. `_VERSION` is copied from the base library. No `goto`, no integer subtype (numbers are doubles), no `//`, no bitwise operators, no `<const>`, no `utf8` in native Lua |
| Mudlet mode additions | `utf8` (lua-utf8 style, positions count characters), `lfs`, `yajl`, `rex` / `rex_pcre` (PCRE2 via go-pcre), `luasql.sqlite3`, `zip`, a `package`/`require`/`module` set, Lua 5.1's own pattern matcher (frontier `%f`, 5.1 error text) |
| Not present in either mode | `bit`/`bit32`, `lpeg` (LuLPeg is planned), `socket`, `io.popen`, `os.execute`, `loadlib`, C modules |
| Patterns | trigger, alias, `wpmu.regex` and `rex` patterns are PCRE2 (go-pcre): backreferences and lookaround work. `string.find`/`match`/`gsub` are Lua patterns, not regex |
| Metatables | supported. `getmetatable("")` returns nil in native Lua (the shared string metatable is hidden). `__gc` never runs |
| Coroutines | supported; a script itself runs on an engine coroutine it cannot see: at its top level `coroutine.running()` is nil and `coroutine.yield` raises "attempt to yield from outside a coroutine". `wpmu.sleep(ms)` and Mudlet's `wait` suspend the script without blocking the engine |
| `pcall` / `error` | standard. A call stopped by a limit (instructions, heap, wall clock) is reported through the host log and the runtime stays usable; whether a script's own `pcall` can swallow that stop was not verified |
| `pairs` order | differs from reference Lua; code that depends on iteration order among equal candidates can pick differently |
| `print` | replaced: writes to the package's log, not the console |
| `collectgarbage` | stub returning 0 |

### Native sandbox

A native environment is built by `newEnv` from a whitelist.

| Library | Offered |
|---|---|
| base | `assert error ipairs next pairs pcall rawequal rawget rawset select setmetatable tonumber tostring type unpack xpcall _VERSION`, plus environment-bound `loadstring`, `load`, `require`, `print`, `getmetatable` |
| `string` | all of gopher-lua's, except `dump` removed and `rep` capped (`MaxStringRep`: "string.rep: result exceeds N bytes"). Cloned per script, so altering it affects only that script |
| `table`, `math` | all of gopher-lua's, cloned per script |
| `coroutine` | gopher-lua's library, with `yield`/`running` adjusted as above |
| `os` | only `time`, `date`, `clock`, `difftime`, driven by the host clock (so a test clock works) |
| Removed | `io`, `debug`, `package`, `dofile`, `loadfile`, `getfenv`, `setfenv`, `module`, `newproxy`, binary chunks (a chunk starting with ESC is refused) |

In Mudlet mode the environment is Mudlet's: `getfenv`/`setfenv` (sandboxed), `dofile`/`loadfile`,
`io` and `os.remove`/`os.rename` confined to the world's Mudlet file area, `debug` with
`getinfo`, `traceback`, `getlocal` only (reflection level is a setting, `LuaDebugReflection`).
`io.popen`, `os.execute`, `spawn` raise "not available in WaypointMU".

### gopher-lua differences the layer repairs

Kept in `lang/lua/load.go`, `lpattern.go`, `syntax51.go` and the Mudlet environment. Each has a test.
The ones a script author can still notice:

| Difference | Status |
|---|---|
| `#t` of a table whose constructor mixes array items and large explicit numeric keys (`#{"a","b",[7]="x"}` gives 7, reference gives 2) | not fixable in the layer |
| `pairs` visits keys in another order | not fixable |
| `x = A and B` into an existing local, multiple assignment `a, b = b, a + b`, generic `for` with fewer than three expressions, numeric `for` over numeric strings, `1e999`, `tonumber("-0")`, `string.format("%q")`, `%x` of a numeric string, `loadstring` chunk names, `debug.traceback` layout, syntax-error text | repaired (compiler fork, `lua.Load`, or the Mudlet environment) |
| Native Lua (not Mudlet mode) uses gopher-lua's own `string.find`/`match`/`gsub`: the 5.1-exact matcher (frontier patterns, 5.1 error text) is installed only in the Mudlet environment | as found in the code; not verified by running a native script |

Source: `lang/lua/doc.go`, `lang/lua/sandbox.go`, `lang/lua/load.go`, `lang/lua/lpattern.go`,
`lang/lua/mudlet/utf8.go`, `rex.go`, `json.go`, `luasql.go`, `zip.go`, `files.go`, `system.go`,
`reflect.go`; `docs/design/14-mudlet-functions.md` "gopher-lua differences the layer works around";
`docs/design/07-lua-mudlet.md` section 1.

## 2. What "total" means for the Mudlet API

Mudlet registers its C++ functions in `TLuaInterpreter::initLuaGlobals`. The inventory
(`lang/lua/mudlet/inventory_data.go`, mirrored as a table in `docs/design/14-mudlet-functions.md`
and kept equal to it by `TestInventoryDoc`) was generated from Mudlet 4.22.0's `lua_register` calls
(570, plus the `mmcp` table) and brought to Mudlet 5.1.2: **663 entry points** (619 globals, the 25
`mmcp` fields, the 19 `stt` fields). That is the total used below.

Mudlet's own Lua library (`cecho`, `decho`, `hecho`, `sendAll`, `Geyser.*`, `db:*`, string and table
utilities, `GUIUtils`, `StringUtils`, `TableUtils`, `Other`, `GMCP`, ...) is not in the 663: it runs
unmodified on top and works as far as the C++ functions under it do.

| Status | Count | Meaning |
|---|---|---|
| implemented (phase 1) | 134 | core, output, line cursor, temp items, events, GMCP, files, HTTP |
| implemented (phase 2) | 194 | windows: miniconsoles, labels, user windows, command lines, text edits, borders, fonts, links |
| implemented (packages) | 53 | permanent items (`perm*`), keys, buttons, package and module functions |
| **supported in total** | **381 of 663 (57%)** | |
| stub, "not supported yet" (`later`) | 255 | raises `<name>: not supported yet in WaypointMU` |
| stub, "never" | 27 | raises `<name>: not available in WaypointMU (<reason>)` |

No stub fails silently: each is a Lua error a script can `pcall`. The mapper's window placement
calls (`createMapper`, `openMapWidget`, `closeMapWidget`, `setMapWindowTitle`, so `Geyser.Mapper`)
are the exception: they log once that the map stays empty and return, so a UI with a map box still
builds.

### By Mudlet source group

| Group (Mudlet source file) | Total | Supported | Stub later | Never |
|---|---|---|---|---|
| core (`TLuaInterpreter.cpp`) | 94 | 87 | 3 | 4 |
| UI (consoles, selection, windows) | 206 | 204 | 2 | 0 |
| MudletObjects (triggers, aliases, timers, keys, scripts, stopwatches, profiles) | 78 | 75 | 2 | 1 |
| Networking | 26 | 10 | 16 | 0 |
| Mapper | 151 | 5 | 146 | 0 |
| Media (sound, music, video) | 23 | 0 | 23 | 0 |
| MMCP (chat) | 25 | 0 | 25 | 0 |
| SpeechToText (`stt.*`) | 19 | 0 | 19 | 0 |
| TextToSpeech (`tts*`) | 19 | 0 | 19 | 0 |
| Discord | 22 | 0 | 0 | 22 |
| **Total** | **663** | **381** | **255** | **27** |

Counts are computed from the inventory table (`awk` over the rows between `inventory:begin` and
`inventory:end`). The inventory is a design-time list; a function listed as `later` may have been
built since without the table being updated. `TestInventoryDoc` guards the doc against the Go table,
not the Go table against the code. Not verified function by function.

### By Mudlet manual category

| Category | Supported | Notes |
|---|---|---|
| Triggers | full for temp items; permanent via packages | `tempTrigger`, `tempRegexTrigger`, `tempBeginOfLineTrigger`, `tempExactMatchTrigger`, `tempLineTrigger`, `tempPromptTrigger`, `tempColorTrigger`, `tempAnsiColorTrigger`, `tempComplexRegexTrigger`, `killTrigger`, `enableTrigger`, `disableTrigger`, `exists`, `isActive`, `permSubstringTrigger`, `permRegexTrigger`, `permBeginOfLineStringTrigger`, `permExactMatchTrigger`, `permPromptTrigger`, `setTriggerStayOpen`, `feedTriggers`. Partial: sound triggers run their script but play nothing; no parallel prescan and no match pool statistics (`getProfileStats`); after an empty match-all match PCRE steps one character on (no `PCRE2_NOTEMPTY_ATSTART`); Mudlet's "lazy capture globals" machinery is not built |
| Aliases | full | `tempAlias`, `permAlias`, `killAlias`, `enable/disableAlias`, `expandAlias`; every matching alias fires and the line is consumed; aliases run at the send boundary after TinyFugue; `/` lines never reach them |
| Timers | full | `tempTimer`, `permTimer`, `killTimer`, `enable/disableTimer`, `remainingTime`, `wait`; stopwatches (`createStopWatch` ... ) persist for the session only |
| Keys | full | `tempKey`, `permKey`, `killKey`, `enable/disableKey`, `getKeyCode`; wpmu (terminal) always offers F1-F12 and Alt+letter, and other keys when no TinyFugue `/bind` uses them |
| Scripts | full | `permScript`, `getScript`, `setScript`, `enable/disableScript` |
| Buttons / toolbars | partial | `tempButton`, `tempButtonToolbar`, `showToolBar`, `hideToolBar`, `getButtonState`, `setButtonState`; drawn as plain buttons, CSS, icons and menu layout not applied |
| Display / echo | full | `echo`, `echoLink`, `echoPopup`, `insertText`, `insertLink`, `insertHTML`, `replace`, `deleteLine`, `selectString`, `selectSection`, `selectCurrentLine`, `setFgColor`, `setBgColor`, `setBold` ..., `getCurrentLine`, `getLines`, cursor and clipboard functions. Positions count UTF-16 units as Mudlet's `QString` does (an emoji is 2). Outside a trigger an already shown line cannot grow, so text that would continue it starts a new line |
| `cecho`, `decho`, `hecho`, `cinsertText`, `creplaceLine` ... | full (Mudlet's own Lua) | run unmodified over the C++ layer; spec failures remain (section 4) |
| GMCP | full | `gmcp` table updated per message (replace, or merge for `Char.Status` and `setMergeTables` keys), `gmcp.A.B...` events raised with the full key, `sendGMCP`, `sysProtocolEnabled("GMCP")` |
| Events | full | `raiseEvent`, `registerAnonymousEventHandler`, `registerNamedEventHandler`-family and `waitForEvent` (Mudlet's Lua), `raiseGlobalEvent` (reaches other worlds only if the client implements `lua.GlobalEventHost`; none does yet) |
| `sys*` events | partial, see section 5 | |
| Mapper | stub | 5 of 151: `getMapInfo`, `getPlayerRoom`, `getRooms`, `deleteMap` (an always-empty map) and `getCustomEnvColorTable`. Designed, not built |
| GUI: labels, miniconsoles, gauges, scroll boxes, command lines, text edits, user windows, borders, fonts, movies/SVG labels | supported | on the widget standard (`ui/qss`, `front/tui`); limits below. Not done: main console's own background (kept, not drawn), blinking text, hover hints on links, keyboard focus into a miniconsole's own command line, images on the character grid |
| Geyser | supported (Mudlet's own Lua, unmodified) | Geyser spec files pass at about 95%; `Geyser.Mapper` places an empty map |
| File / io | confined | `io.open`, `io.lines`, `lfs.*`, `os.remove`, `os.rename`, `dofile`, `table.save/load` resolve inside `/profile`; `getMudletHomeDir()` is `/profile`; the library is readable at `/mudlet-lua`; anything else: "path outside the Mudlet home". A package sees only `/profile/<name>/` unless granted |
| String utilities, table utilities | full | Mudlet's `StringUtils.lua`, `TableUtils.lua` (spec pass 95% and 100%) |
| Networking | partial | `getHTTP`, `postHTTP`, `putHTTP`, `deleteHTTP`, `customHTTP`, `downloadFile`, `sendGMCP`, `openUrl` (does nothing, returns false), `disconnect`, `getNetworkLatency`; stubs: `connectToServer`, `reconnect`, `sendMSDP`, `sendATCP`, `sendSocket`, `sendTelnetChannel102`, IRC |
| Text formatting | full | `setTextFormat`, `getTextFormat` (blinking not drawn), fonts, wrap functions |
| Sound / media | stub | all 23 raise "not supported yet" (`playSoundFile`, `loadSoundFile`, `stopMusic`, ...) |
| Text to speech, speech to text | stub in the Mudlet API | `tts*` and `stt.*` stubs; WaypointMU has its own `wpmu.speech` / `mudlet.STT` (design doc 18) not covered here |
| Settings | full | `getConfig`/`setConfig` for every 5.1.2 key; keys that belong to parts we lack (mapper drawing, IRC, editor) are stored per world as `scriptvar_mudlet_<key>` and change nothing else |
| Profile / package | supported | `getProfileName`, `getProfileInformation`, `getPackages`, `installPackage`, `uninstallPackage`, `installModule`, `getModules`, `reloadModule`, `saveProfile` (items only), `getMudletVersion` (5.1.2), `getOS`. `getProfiles` lists this world only; `closeProfile`, `loadProfile`, `setActiveProfile` are stubs. Module sync and priorities are stubs |
| Databases | full | `luasql.sqlite3` over the world's store, so Mudlet's `DB.lua` (`db:`) runs: its spec passes 415 of 417. Absent in the web build |
| Dictionary / spelling | partial | user dictionary only; no system dictionary |

The "never" group: `spawn`, `closeMudlet`, `resetProfile`, `handleWindowResizeEvent`,
`getProcessMemoryUsage`, and the 22 Discord functions. Reasons are in each stub's message.

Source: `lang/lua/mudlet/inventory_data.go`, `inventory.go` (`installStubs`),
`docs/design/14-mudlet-functions.md` (inventory, "Phase 1 behaviour", "Phase 2", "Not done in phase 2").

## 3. Differences that change what a script sees

| Area | Mudlet | WaypointMU |
|---|---|---|
| Files | the profile folder on disk | `/profile`, the world's virtual folder; calls run on the loop synchronously |
| Another profile | `getProfiles`, `loadProfile` work on the real profile list | scripts see only their own world |
| HTTP | any URL | https only (plain http only where the world allows it); a package needs the `net:<host>` grant (asked once per host); body capped at 16 MiB; cookies kept per script owner for the session; error events carry the refusal instead of a nil return |
| `send` | returns true offline | same; true even when the host refused the send |
| `getMudletVersion()` | the running release | `5.1.2`, the release the library is pinned to and tested against |
| Windows | Qt widgets | the widget model; a QSS subset (`ui/qss`); limits `mudlet_max_windows` 1000, `mudlet_max_nodes` 5000, `mudlet_ui_rate` 20000 per second, not counted while a package installs, loads or runs `sysLoadEvent` |
| Globals of a package | shared | shared (Mudlet mode shares one global table per world; each package has a thin proxy environment carrying its owner so uninstall removes exactly its items) |
| Memory | none | per call: the process heap may grow at most `script_memory` (64 MiB) during one call |
| `sysLoadEvent` | once after the profile loads | also once, in addition a package installed, enabled or reloaded while the world runs hears it, for its own handlers |
| Telling the client apart | `getMudletVersion` | `wpmu` global exists only on WaypointMU: `if wpmu then ... end`; `mudlet.supports.waypointmu = true` (overlay, per doc 14). `getClientInfo()` is described in design doc 07 section 6 but no definition was found in `lang/lua` (not verified) |

Source: `docs/design/14-mudlet-functions.md` ("Phase 1 behaviour", "Limits"), `docs/design/07-lua-mudlet.md`
section 6.

## 4. Test evidence

Mudlet's own Lua specs of 5.1.2 (unmodified, with fixtures) run on a busted-compatible runner
(`lang/lua/mudlet/testdata/runner.lua`, luassert 1.9.0, say 1.4.1). Recorded results, 2026-12-04 at
waypointmu v0.0.64 (`lang/lua/mudlet/testdata/spec-results.txt` holds the per-test record):

| Area | Pass / fail / pending | Pass rate (pass of pass + fail) |
|---|---|---|
| Phase 1 (core, DB, triggers, aliases, GMCP, strings, tables) | 2,700 / 151 / 27 | 94.7% |
| Phase 2 (windows, consoles, wrapping, labels, Geyser) | 2,378 / 122 / 40 | 95.1% |
| Packages | 181 / 271 / 20 | 40.0% (area not claimed yet) |
| Not built (mapper, MXP, media, telnet internals, Discord) | 147 / 1,445 / 200 | |
| All | 5,406 / 1,985 / 287 (7,682 tests, 108 files) | |

How to run: see `docs/guide/impl/lua-engine.md`, "Tests". These figures are from the design doc;
not re-run here (a full run was started for the engine page; see its result there).

Source: `docs/design/14-mudlet-functions.md` "Compatibility suite".

## 5. Mudlet events

Raised by the layer, with Mudlet's argument lists (from `lang/lua/mudlet/*.go`):

| Event | When |
|---|---|
| `sysConnectionEvent`, `sysDisconnectionEvent` | the world connects / disconnects |
| `sysProtocolEnabled("GMCP")` | first GMCP message of a connection |
| `sysLoadEvent` | once after packages load, and when a package is installed, enabled or reloaded later |
| `sysInstall`, `sysInstallPackage`, `sysUninstall`, `sysUninstallPackage` | package install and uninstall, in Mudlet's order; uninstall events fire before anything is removed |
| `sysDataSendRequest` | before a command is sent; `denyCurrentSend()` stops it |
| `sys<Verb>HttpDone` / `HttpError`, `sysDownloadDone`, `sysDownloadError`, `sysDownloadFileProgress` | HTTP outcomes |
| `sysWindowResizeEvent`, `sysUserWindowResizeEvent`, `sysWindowOverflowEvent`, `sysBufferShrinkEvent`, `sysFontChangeEvent`, `sysAppStyleSheetChange`, `sysLabelDeleted`, `sysMiniConsoleDeleted`, `sysCommandClicked` | windows and commands |
| `sysPathChanged` | `addFileWatch` paths |
| `sysUnzipDone`, `sysUnzipError`, `sysSettingChanged` | zip, settings |
| `sysSTT*` | speech to text, where the client has it |
| `gmcp.<Package>[.<Sub>...]` | each GMCP message, once per prefix |

Not raised (mapper or not built): `sysMapDownloadEvent`, `mapOpenEvent`, `sysManualLocationSetEvent`,
`sysMapAreaChanged`, `sysMapWindowMousePressEvent`, `sysServerGuiInstalled` (design only; not verified
in code), media and telnet-option events. The engine-side `event` package currently holds only its
package comment: the catalogue of names lives in the Lua layer, not there. Source: grep of
`"sys...` literals in `lang/lua/mudlet/*.go`; `event/doc.go`.

## 6. Mudlet package formats

| Input | Support | Source |
|---|---|---|
| `.mpackage` / `.zip` (`config.lua`, one XML, resources) | install, link, enable, disable, reload, update, uninstall through `pkg/mpkg`; `config.lua`'s `mpackage` names it | `docs/design/14-mudlet-functions.md` "Packages (phase 3)" |
| `.xml` (a `MudletPackage` document alone) | installs; name from the file | same |
| Linked folder or `.xml` (Mudlet's modules) | `/package link`; reload re-reads the documents | same |
| muddler project | design only (developer mode); not verified in code | `docs/design/07-lua-mudlet.md` section 4 |
| Mudlet repository | `/mudletrepo list\|search\|info\|install\|refresh`, index cached a day, listings say "unsigned" | `docs/design/14-mudlet-functions.md` |
| Game offer (`Client.GUI`) | `mudlet_push` setting: never (default) / ask / automatic | same |

What a document's items become:

| Imported | Notes |
|---|---|
| triggers (substring, regex, begin-of-line, exact, Lua function, colour, prompt), multi-line AND, line spacers, `conditonLineDelta`, chains, filters, groups, `isPerlSlashGOption`, `mCommand`, highlight | yes |
| aliases, timers (offset timers too), scripts (`eventHandlerList` calls the global function named like the script), keys, variables (`VariablePackage`, restored before scripts run) | yes |
| buttons / toolbars | yes, drawn plainly |
| sound triggers | imported, no sound |
| help package, `mSoundFile`, unknown elements of a newer Mudlet | ignored, listed in `Doc.Ignored`, never an error |

Trust: a Mudlet package is unsigned. Every install shows one prompt (source, size, sha256, what it
holds, dependencies not installed automatically) answered with `/package yes|no` in a text client or a
dialog in the WaypointMU Client. Its code runs as `pkg:<name>` and may read and write only
`/profile/<name>/` unless `/package grant <name> fs:read:<path>` or `fs:write:<path>`. Three breaches of
a limit within 60 s turn the world's Mudlet scripts off until `/lua_reload`. Dependencies are shown,
not installed. A Mudlet package published through the WaypointMU registry (kind `mpackage`) is signed.

Source: `docs/design/14-mudlet-functions.md` "Packages (phase 3)", "Trust and consent";
`pkg/mpkg`; `lang/lua/mudlet/packages.go`, `items.go`, `limits.go`.

## 7. Known gaps and reasons

| Gap | Reason |
|---|---|
| Mapper (146 functions, map widget, `.dat` import) | large model not yet built; designed in doc 14 "The mapper" |
| Media (23), MMCP (25), IRC, `connectToServer`, MSDP/ATCP senders | not built; planned |
| Speech and text-to-speech Mudlet API | WaypointMU has its own speech API |
| Discord, `spawn`, `closeMudlet`, `resetProfile` | never: outside the sandbox or irrelevant |
| Package area specs at 40% | bundled `:/packages`, module sync and install texts unclaimed |
| Module sync and priorities | stubs |
| Mudlet mode in the web client | the layer is not in the web profile; web Lua is native Lua (`docs/design/31-web-client.md`) |
| `#t` with mixed constructors, `pairs` order | gopher-lua limitations |
| No `lpeg` | planned as LuLPeg |
| Second profile, application folder, system dictionary, IRC | one sandboxed world per Lua state |

## Recent/upcoming changes

(The package host is being changed by other work; this list is a marker, not a promise.)

- Package host and registry: `.wpk` is retired in favour of `.mudcpk` (gmcpkg); the Mudlet-package install path above (`pkg/mpkg`, `/package`, `/mudletrepo`) may change.
- Namespace sharing rule between packages of one publisher: ADR pending.
- Mapper, media and MMCP: planned, no dates.
- Re-pin of the Mudlet library when a newer release is tested.
