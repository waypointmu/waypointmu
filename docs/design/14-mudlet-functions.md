# Mudlet's C++ functions: inventory and phase 1

Status: phase 1 implemented 2026-12-02 (lang/lua/mudlet); owner review pending

Rulings R5 and R6 (01-decisions.md) shape this: Mudlet's own Lua library runs unmodified, loaded at
run time from the `mudlet-lua` library (waypointmu-libs, pinned to the `Mudlet-4.22.0` release tag),
and every function Mudlet implements in C++ is ours, a thin gopher-lua wrapper over the Client API
that TF and JS share. This document lists every such function with its status and the Client API
call it maps to, and records how phase 1 behaves. 07-lua-mudlet.md is the design it implements.

## Counting

The inventory is generated from Mudlet 4.22.0's `TLuaInterpreter::initLuaGlobals`: every
`lua_register` (570, including the text-to-speech and 3D-mapper ones behind build flags) plus the
18 functions of the `mmcp` table, 588 in all. (07's "roughly 625" counted an older tree.)
`toNativeSeparators`, which Mudlet installs separately, and the tables it sets (`mudlet`, `atcp`,
`channel102`, `color_table`'s ANSI entries) are provided too and not counted.

- **phase 1**: implemented now (output, the line cursor, temp triggers, aliases and timers, events,
  GMCP, identity and time, files through vfs).
- **later**: planned; a stub raises `<name>: not supported yet in WaypointMU (Mudlet compatibility
  phase 1)`. UI (miniconsoles, labels, gauges, windows), the mapper, media, HTTP and sessions,
  permanent trees and packages, speech, MMCP.
- **never**: not offered; a stub raises `<name>: not available in WaypointMU (<reason>)`. Running
  programs (`spawn`), Mudlet internals, Discord.

No function fails silently: a stub is a Lua error a script can `pcall`. Library functions written
in Lua (cecho, decho, hecho, sendAll, Geyser, db:, string and table helpers, ...) are Mudlet's own
and are not listed; they work as far as the C++ functions under them do.

## How the layer is built

`lang/lua/mudlet.Layer` is a `lua.Extension` (lang/lua `ext.go`): `Runtime.Use(layer)`.

1. **Environment.** One shared global table per world (Mudlet packages share globals), a sandboxed
   `Runtime.NewEnv` with Mudlet's additions. The world's `/lua` console and `/loadlua` scripts run
   in it (`lua.ScriptEnver`), so a player's script sees `cecho` and friends as in Mudlet.
2. **What C++ sets up first** (`initLuaGlobals`, `setupLanguageData`): `SESSION`, `SCRIPT_NAME`,
   `SCRIPT_ID`, `mudlet.translations`, `package`/`require`/`module` (with `package.seeall` reaching
   the world table), sandboxed `getfenv`/`setfenv`, `dofile`/`loadfile`, `debug` (getinfo,
   traceback, getlocal), `io`, `os.remove`/`os.rename`, `lfs`, `yajl`, `utf8` (lua-utf8's character
   functions), `rex` (lrexlib's rex_pcre2 on gtfparser/pcre), then the wrappers and the stubs.
3. **Mudlet's library**: `lua/LuaGlobal.lua` runs from the library folder with `luaGlobalPath` set
   to `/mudlet-lua/lua`, exactly as Mudlet runs it; its `dofile`s read the folder read-only.
4. **After loading**, as Mudlet's Host does: the 256 ANSI entries of `color_table`
   (`updateAnsi16ColorsInTable`, `updateExtendedAnsiColorsInTable`), then our overlay (a few lines:
   `mudlet.supports.waypointmu = true`).
5. **Not installed**: when `Options.Dir` has no `lua/LuaGlobal.lua`, `Use` returns
   `ErrNotInstalled`, the world gets one notice ("Mudlet compatibility is off for this world until
   it is installed"), and its Lua runs as native wpmu Lua.

The library is never compiled in (R6). Tests use a pinned copy in `lang/lua/mudlet/testdata`.

## Phase 1 behaviour

- **The main console.** Mudlet's echo, selection and cursor functions act on a console buffer: the
  layer keeps one for `"main"` (the last 10,000 lines, Mudlet's absolute line numbers, a user cursor,
  a selection and the current format). A game line enters it as the last line while the Lua stage
  runs; Mudlet's triggers then select, recolour (`setFgColor`, `setBgColor`, `setBold`...),
  `replace`, `deleteLine` or `echo` onto it, and the result goes back to the dispatch as styled
  spans (`lua.LineEdit`, shown through `lua.SpanCursor`), a gag, and lines to show after it
  (`LineEdit.After`, `lua.LineAppender`).
- **echo** appends at the end of the buffer as in Mudlet: inside a trigger, text without a newline
  continues the game line, and `cecho("\n...")` starts a line shown after it. **Differs:** outside a
  trigger a line already shown cannot grow, so text that would continue it starts a new line; an
  unfinished line is shown when the current call returns.
- **Temp triggers** (substring, regex with PCRE, begin of line, exact, line, prompt) and **temp
  aliases** keep Mudlet's order (after the permanent tree, which phase 1 does not have yet), its
  `expireAfter` counts, its deferred cleanup while processing is nested (`feedTriggers` inside a
  trigger, `expandAlias` inside an alias), and its globals: `line`, `command`, `matches` (whole match
  first, named groups by name, trailing optional groups absent), `multimatches` (nil: no multi-line
  triggers yet). Every matching alias fires and the line is consumed, as AliasUnit does. Typed lines
  reach them at the send boundary after TF (C14); `/` lines never do.
- **Timers** (`tempTimer`, repeating, `killTimer`, `enableTimer`, `disableTimer`, `remainingTime`)
  run on the engine loop through `lua.World.Schedule`; stopwatches on the runtime clock.
- **Events**: Mudlet's Other.lua keeps the handler lists; the C-level `raiseEvent` calls the
  functions registered with the C-level `registerAnonymousEventHandler` (Mudlet registers
  `dispatchEventToFunctions` for `"*"`). The engine's connect and disconnect raise
  `sysConnectionEvent` and `sysDisconnectionEvent`; the first GMCP message of a connection raises
  `sysProtocolEnabled("GMCP")`.
- **GMCP**: each message updates the `gmcp` table as `TLuaInterpreter::parseJSON` does (replace,
  or merge for `Char.Status` and `setMergeTables` keys) and raises `gmcp.A`, `gmcp.A.B`, ... with
  the full key. `sendGMCP("Pkg.Msg data")` goes out through the host's `GMCPSender`.
- **Files**: `getMudletHomeDir()` is `/profile`, the world's vfs folder (`Options.Home`); `io.open`,
  `io.lines`, `os.remove`, `os.rename`, `lfs.*`, `dofile`, `table.save`/`table.load` resolve there;
  `/mudlet-lua/...` reads the library; anything else is refused ("path outside the Mudlet home").
  **Differs:** calls run on the loop synchronously (07 moves them to a worker while the coroutine
  yields); `io.popen`, `os.execute` and friends raise errors.
- **Identity**: `getMudletVersion()` reports 4.22.0, the pinned release (07 said 5.1.0, a version
  that does not exist upstream; the tag we test against is the honest answer); `getOS()` the real
  OS; `getMainWindowSize()` cells times cell size.

### gopher-lua differences the layer works around

Mudlet's code and luassert both hit these; fixing them in our loader keeps the vendored files
untouched. Found while running the specs; each has a test.

| gopher-lua v1.1.2 behaviour | Lua 5.1 | Fix (where) |
|---|---|---|
| `for k, v in next, t do` may start from a stale control value and end at once | the missing list entries are nil | `lua.Load` pads a generic for's list with nil (all Lua loading in lang/lua) |
| numeric `for` with a numeric-string bound errors | FORPREP converts it | `lua.Load` wraps non-constant bounds as `(e + 0)` |
| a `string.gmatch` iterator called directly needs its state | a closure | Mudlet env's `string.gmatch` returns a closure |
| `string.format("%x", "255")` formats the string | converts it | Mudlet env's `string.format` converts numeric strings |
| `loadstring(s)` names the chunk `=(loadstring)` | the source itself | Mudlet env's `loadstring` |
| `debug.traceback` adds its own frame, another layout | one line per level from the caller | Mudlet env's `debug.traceback` |

Not fixable without changing gopher-lua: `pairs` visits keys in another order, so code that picks
among equal candidates by iteration order (`closestColor` on colours with the same RGB) can pick a
different, equally close name.

## Compatibility suite

Mudlet's own specs (`src/mudlet-lua/tests`, unmodified, 24 files) run against the vendored library
on our wrappers: `go test ./lang/lua/mudlet -run TestSpecs -v`. A small busted-compatible runner
(ours) drives them with luassert 1.9.0 and say 1.4.1 (MIT, pinned in testdata). Each test's outcome
is recorded in `testdata/spec-results.txt`; any change fails until reviewed and re-recorded with
`-update`.

Phase-1 spec files (2026-12-02): **288 pass, 34 fail, 8 pending** of 330.

| Spec file | Pass | Fail | Pending | Why the failures fail |
|---|---|---|---|---|
| Alias | 3 | 1 | 0 | `permAlias` (permanent aliases: later) |
| DateTime | 2 | 0 | 0 | |
| DebugTools | 5 | 4 | 0 | expect busted's own `core.lua` in the stack trace and its frame depth |
| GMCP | 14 | 0 | 0 | |
| GUIUtils | 74 | 23 | 1 | 21 need labels, buffers or `clearWindow` (UI: later); 2 are `closestColor` ties (iteration order, above) |
| IDManager | 15 | 0 | 7 | (the 7 pending are pending in Mudlet too) |
| InsertTextNewline | 3 | 5 | 0 | need miniconsoles (later) |
| Miscallaneous | 4 | 0 | 0 | |
| MudletBusted | 1 | 1 | 0 | expects the home path to contain "mudlet"; ours is `/profile` (design) |
| Other | 44 | 0 | 0 | |
| Regex | 21 | 0 | 0 | |
| StringUtils | 35 | 0 | 0 | |
| TableUtils | 64 | 0 | 0 | |
| Trigger | 3 | 0 | 0 | |

The other ten files test later work (Geyser widgets, UI, mapper, DB, key bindings, text edit,
OSC): 36 pass, 216 fail, all on later stubs or what they lead to. GeyserStyleSheet already passes
all 26.

## Inventory

<!-- inventory:begin -->
588 functions: 77 phase 1, 478 later, 33 never.

| Function | Mudlet source | Status | Client API it maps to |
|---|---|---|---|
| `appendBuffer` | UI | phase 1 | console clipboard -> Host.Echo |
| `copy` | UI | phase 1 | console clipboard |
| `createStopWatch` | MudletObjects | phase 1 | runtime clock (core.Clock) |
| `debugc` | core | phase 1 | lua.Output.Log |
| `deleteLine` | UI | phase 1 | LineEdit.Gag -> trigger.Cursor.Gag |
| `deleteStopWatch` | MudletObjects | phase 1 | core.Clock |
| `deselect` | UI | phase 1 | console selection |
| `disableAlias` | MudletObjects | phase 1 | same |
| `disableTimer` | MudletObjects | phase 1 | Schedule / cancel |
| `disableTrigger` | MudletObjects | phase 1 | same (temp items by id) |
| `echo` | core | phase 1 | Host.Echo (lua.Output) via the main console model; during a line, lua.LineEdit |
| `enableAlias` | MudletObjects | phase 1 | same |
| `enableTimer` | MudletObjects | phase 1 | Schedule / cancel |
| `enableTrigger` | MudletObjects | phase 1 | same (temp items by id) |
| `errorc` | core | phase 1 | lua.Output.Log |
| `exists` | MudletObjects | phase 1 | temp trigger/alias/timer tables |
| `expandAlias` | core | phase 1 | Mudlet aliases, else lua.World.Send |
| `feedTriggers` | core | phase 1 | the Lua stage's line path, then Host.Echo |
| `getBgColor` | UI | phase 1 | console cell format (palette -> RGB) |
| `getColumnNumber` | UI | phase 1 | console cursor |
| `getCurrentLine` | UI | phase 1 | console line text |
| `getEpoch` | core | phase 1 | core.Clock |
| `getFgColor` | UI | phase 1 | console cell format (palette -> RGB) |
| `getLastLineNumber` | UI | phase 1 | console buffer |
| `getLineCount` | UI | phase 1 | console buffer |
| `getLineNumber` | UI | phase 1 | console cursor |
| `getLines` | UI | phase 1 | console buffer (last BufferLines lines) |
| `getMainWindowSize` | UI | phase 1 | Options.WindowSize: cells x cell size (8 x 16 when unknown) |
| `getMudletHomeDir` | core | phase 1 | "/profile": the world's vfs.FS (Options.Home) |
| `getMudletVersion` | core | phase 1 | the pinned Mudlet release (4.22.0) |
| `getOS` | core | phase 1 | runtime.GOOS |
| `getProfileName` | core | phase 1 | world name |
| `getSelection` | UI | phase 1 | console selection |
| `getStopWatchTime` | MudletObjects | phase 1 | core.Clock |
| `getTime` | core | phase 1 | core.Clock |
| `insertText` | UI | phase 1 | main console model; shown through Host.Echo / LineEdit |
| `isActive` | MudletObjects | phase 1 | temp trigger/alias/timer tables |
| `isPrompt` | MudletObjects | phase 1 | trigger.Prompt dispatch (proto.Line.Prompt) |
| `killAlias` | MudletObjects | phase 1 | same |
| `killTimer` | MudletObjects | phase 1 | cancel from Schedule |
| `killTrigger` | MudletObjects | phase 1 | same |
| `moveCursor` | UI | phase 1 | console cursor |
| `moveCursorEnd` | UI | phase 1 | console cursor |
| `paste` | UI | phase 1 | console clipboard |
| `raiseEvent` | MudletObjects | phase 1 | event dispatch in the world's state (event.Bus later, for other languages) |
| `registerAnonymousEventHandler` | core | phase 1 | C-level handler table; Mudlet's Other.lua keeps the Lua handler lists |
| `remainingTime` | MudletObjects | phase 1 | runtime clock (core.Clock) |
| `replace` | UI | phase 1 | LineEdit.Spans -> SpanCursor.SetSpans (trigger.Cursor.Replace for text-only heads) |
| `resetFormat` | UI | phase 1 | console format |
| `resetStopWatch` | MudletObjects | phase 1 | core.Clock |
| `selectCaptureGroup` | UI | phase 1 | console selection from the last match's group positions |
| `selectCurrentLine` | UI | phase 1 | console selection |
| `selectSection` | UI | phase 1 | console selection |
| `selectString` | UI | phase 1 | console selection on the line being dispatched (trigger.Context Cursor) |
| `send` | core | phase 1 | lua.World.Send (session send, bypasses aliases) |
| `sendGMCP` | Networking | phase 1 | lua.Host GMCPSender.SendGMCP (session GMCP out) |
| `setBgColor` | UI | phase 1 | proto.Span Bg on the console model -> LineEdit.Spans / Host.Echo |
| `setBold` | UI | phase 1 | proto.Span B |
| `setFgColor` | UI | phase 1 | proto.Span Fg on the console model -> LineEdit.Spans / Host.Echo |
| `setItalics` | UI | phase 1 | proto.Span I |
| `setMergeTables` | core | phase 1 | gmcp merge keys (gmcp.State's Mudlet merge rule) |
| `setOverline` | UI | phase 1 | console format (no span flag: not shown) |
| `setReverse` | UI | phase 1 | proto.Span Rev |
| `setStrikeOut` | UI | phase 1 | proto.Span St |
| `setUnderline` | UI | phase 1 | proto.Span U |
| `showHandlerError` | core | phase 1 | lua.Output.Log |
| `startStopWatch` | MudletObjects | phase 1 | core.Clock |
| `stopStopWatch` | MudletObjects | phase 1 | core.Clock |
| `tempAlias` | MudletObjects | phase 1 | Lua stage at the send boundary (trigger.Registry.AtSend -> lua.Extension.Input) |
| `tempBeginOfLineTrigger` | MudletObjects | phase 1 | same |
| `tempExactMatchTrigger` | MudletObjects | phase 1 | same |
| `tempLineTrigger` | MudletObjects | phase 1 | same |
| `tempPromptTrigger` | MudletObjects | phase 1 | same (proto.Line.Prompt) |
| `tempRegexTrigger` | MudletObjects | phase 1 | same, PCRE (gtfparser/pcre) |
| `tempTimer` | MudletObjects | phase 1 | lua.World.Schedule (core.Loop.After) |
| `tempTrigger` | MudletObjects | phase 1 | Mudlet temp trigger list in the Lua stage (trigger.Registry Lua Matcher) |
| `windowType` | UI | phase 1 | "main" only (consoles and labels later) |
| `addAreaName` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addCmdLineBlacklist` | core | later | head input |
| `addCmdLineSuggestion` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `addCommandLineMenuEvent` | UI | later | ui.Trees widgets (04) / display caps |
| `addCustomLine` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addFileWatch` | core | later | vfs watch |
| `addMapEvent` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addMapMenu` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addMouseEvent` | UI | later | ui.Trees widgets (04) / display caps |
| `addRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addSpecialExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addSupportedTelnetOption` | core | later | net telnet options |
| `addWordToDictionary` | core | later | spell check (none yet) |
| `adjustStopWatch` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `alert` | core | later | head notify |
| `ancestors` | core | later | permanent trees |
| `announce` | core | later | screen reader (head) |
| `appendCmdLine` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `appendLog` | core | later | session log |
| `auditAreas` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `calcFontSize` | UI | later | ui.Trees widgets (04) / display caps |
| `centerview` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearAreaUserDataItem` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearCmdLine` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `clearCmdLineBlacklist` | core | later | head input |
| `clearCmdLineSuggestions` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `clearMapSelection` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearMapUserDataItem` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearProfileInformation` | core | later | world.Book |
| `clearRoomBorderColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearRoomBorderThickness` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearRoomUserDataItem` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearSpecialExits` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearTextEdit` | UI | later | ui.Trees widgets (04) / display caps |
| `clearUserWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `clearVisitedLinks` | UI | later | ui.Trees widgets (04) / display caps |
| `clearWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `closeAllMapViews` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `closeMapView` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `closeMapWidget` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `closeProfile` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `closeUserWindow` | core | later | ui.Trees |
| `connectExitStub` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `connectToServer` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `createBuffer` | UI | later | ui.Trees widgets (04) / display caps |
| `createCommandLine` | UI | later | ui.Trees widgets (04) / display caps |
| `createLabel` | UI | later | ui.Trees widgets (04) / display caps |
| `createMapImageLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createMapLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createMapper` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createMapView` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createMiniConsole` | UI | later | ui.Trees widgets (04) / display caps |
| `createRoomID` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createScrollBox` | UI | later | ui.Trees widgets (04) / display caps |
| `createTextEdit` | UI | later | ui.Trees widgets (04) / display caps |
| `customHTTP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `cut` | core | later | console clipboard |
| `deleteArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `deleteCommandLine` | UI | later | ui.Trees widgets (04) / display caps |
| `deleteHTTP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `deleteLabel` | UI | later | ui.Trees widgets (04) / display caps |
| `deleteMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `deleteMapLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `deleteMiniConsole` | UI | later | ui.Trees widgets (04) / display caps |
| `deleteRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `deleteScrollBox` | UI | later | ui.Trees widgets (04) / display caps |
| `deleteTextEdit` | UI | later | ui.Trees widgets (04) / display caps |
| `denyCurrentSend` | core | later | send boundary (AtSend) |
| `disableClickthrough` | UI | later | ui.Trees widgets (04) / display caps |
| `disableCommandLine` | UI | later | ui.Trees widgets (04) / display caps |
| `disableHorizontalScrollBar` | UI | later | ui.Trees widgets (04) / display caps |
| `disableKey` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `disableMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `disableModuleSync` | core | later | pkg.Manager |
| `disableScript` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `disableScrollBar` | UI | later | ui.Trees widgets (04) / display caps |
| `disableScrolling` | UI | later | ui.Trees widgets (04) / display caps |
| `disableTimeStamps` | UI | later | ui.Trees widgets (04) / display caps |
| `disconnect` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `downloadFile` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `echoLink` | UI | later | ui.Trees widgets (04) / display caps |
| `echoPopup` | UI | later | ui.Trees widgets (04) / display caps |
| `echoUserWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `enableClickthrough` | UI | later | ui.Trees widgets (04) / display caps |
| `enableCommandLine` | UI | later | ui.Trees widgets (04) / display caps |
| `enableHorizontalScrollBar` | UI | later | ui.Trees widgets (04) / display caps |
| `enableKey` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `enableMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `enableModuleSync` | core | later | pkg.Manager |
| `enableScript` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `enableScrollBar` | UI | later | ui.Trees widgets (04) / display caps |
| `enableScrolling` | UI | later | ui.Trees widgets (04) / display caps |
| `enableTimeStamps` | UI | later | ui.Trees widgets (04) / display caps |
| `exportAreaImage` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `feedTelnet` | core | later | session input path |
| `findItems` | core | later | permanent trees |
| `getAllAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAllMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAllRoomEntrances` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAllRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaExits` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaRooms` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaRooms1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaTable` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaTableSwap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAvailableFonts` | UI | later | ui.Trees widgets (04) / display caps |
| `getBackgroundColor` | UI | later | ui.Trees widgets (04) / display caps |
| `getBorderBottom` | UI | later | ui.Trees widgets (04) / display caps |
| `getBorderColor` | UI | later | ui.Trees widgets (04) / display caps |
| `getBorderLeft` | UI | later | ui.Trees widgets (04) / display caps |
| `getBorderRight` | UI | later | ui.Trees widgets (04) / display caps |
| `getBorderSizes` | UI | later | ui.Trees widgets (04) / display caps |
| `getBorderTop` | UI | later | ui.Trees widgets (04) / display caps |
| `getButtonState` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getCharacterName` | core | later | world.Book |
| `getClipboardText` | UI | later | ui.Trees widgets (04) / display caps |
| `getCmdLine` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getCollisionLocationsInArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getColumnCount` | UI | later | ui.Trees widgets (04) / display caps |
| `getCommandSeparator` | core | later | world settings |
| `getConfig` | core | later | preferences |
| `getConnectionInfo` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getConsoleBufferSize` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getCustomEnvColorTable` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getCustomLines` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getCustomLines1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getDictionaryWordList` | core | later | spell check (none yet) |
| `getDoors` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitStubs` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitStubs1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitStubsNames` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitWeights` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getFont` | UI | later | ui.Trees widgets (04) / display caps |
| `getFontSize` | UI | later | ui.Trees widgets (04) / display caps |
| `getGridMode` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getHiddenRooms` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getHTTP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getImageSize` | UI | later | ui.Trees widgets (04) / display caps |
| `getIrcChannels` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getIrcConnectedHost` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getIrcNick` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getIrcServer` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getKeyCode` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getLabelSizeHint` | UI | later | ui.Trees widgets (04) / display caps |
| `getLabelStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `getMainConsoleWidth` | UI | later | ui.Trees widgets (04) / display caps |
| `getMapBackgroundColor` | core | later | mapper |
| `getMapEvents` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapLabels` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapMenus` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapRoomExitsColor` | core | later | mapper |
| `getMapSelection` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapViewIds` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapViewInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapZoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getModuleInfo` | core | later | pkg.Manager |
| `getModulePath` | core | later | pkg.Manager |
| `getModulePriority` | core | later | pkg.Manager |
| `getModules` | core | later | pkg.Manager |
| `getModuleSync` | core | later | pkg.Manager |
| `getMouseEvents` | UI | later | ui.Trees widgets (04) / display caps |
| `getMousePosition` | UI | later | ui.Trees widgets (04) / display caps |
| `getMudletInfo` | core | later | engine info |
| `getNetworkLatency` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getPackageInfo` | core | later | pkg.Manager |
| `getPackages` | core | later | pkg.Manager |
| `getPath` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getPausedMusic` | Media | later | media.Player |
| `getPausedSounds` | Media | later | media.Player |
| `getPausedVideos` | Media | later | media.Player |
| `getPlayerRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getPlayingMusic` | Media | later | media.Player |
| `getPlayingSounds` | Media | later | media.Player |
| `getPlayingVideos` | Media | later | media.Player |
| `getProfileInformation` | core | later | world.Book |
| `getProfiles` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getProfileStats` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getProfileTabNumber` | UI | later | ui.Trees widgets (04) / display caps |
| `getRoomArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomAreaName` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomBorderColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomBorderThickness` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomChar` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomCharColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomCoordinates` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomEnv` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomExits` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomHashByID` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomHidden` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomIDbyHash` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomName` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRooms` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomsByPosition` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomsByPosition1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomUserDataKeys` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomWeight` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRowCount` | UI | later | ui.Trees widgets (04) / display caps |
| `getSaveCommandHistory` | core | later | head input history |
| `getScript` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getScroll` | UI | later | ui.Trees widgets (04) / display caps |
| `getServerEncoding` | core | later | session encoding |
| `getServerEncodingsList` | core | later | session encoding |
| `getSpecialExits` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getSpecialExitsSwap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getStopWatchBrokenDownTime` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getStopWatches` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `getTextEditText` | UI | later | ui.Trees widgets (04) / display caps |
| `getTextFormat` | UI | later | ui.Trees widgets (04) / display caps |
| `getTimestamp` | core | later | line timestamps (line.Buffer) |
| `getUserWindowSize` | UI | later | ui.Trees widgets (04) / display caps |
| `getWindowWrap` | UI | later | ui.Trees widgets (04) / display caps |
| `gotoRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `hasExitLock` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `hasFocus` | UI | later | ui.Trees widgets (04) / display caps |
| `hasSpecialExitLock` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `hideToolBar` | UI | later | ui.Trees widgets (04) / display caps |
| `hideWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `highlightRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `holdingModifiers` | core | later | head keys |
| `insertHTML` | core | later | HTML spans |
| `insertLink` | UI | later | ui.Trees widgets (04) / display caps |
| `insertPopup` | UI | later | ui.Trees widgets (04) / display caps |
| `installModule` | core | later | pkg.Manager |
| `installPackage` | core | later | pkg.Manager (gated) |
| `invokeFileDialog` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `isAncestorsActive` | core | later | permanent trees |
| `isAnsiBgColor` | UI | later | ui.Trees widgets (04) / display caps |
| `isAnsiFgColor` | UI | later | ui.Trees widgets (04) / display caps |
| `killKey` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `killMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `loadJsonMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `loadMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `loadMusicFile` | Media | later | media.Player |
| `loadProfile` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `loadRawFile` | core | later | replays |
| `loadReplay` | core | later | replays |
| `loadSoundFile` | Media | later | media.Player |
| `loadVideoFile` | Media | later | media.Player |
| `loadWindowLayout` | UI | later | ui.Trees widgets (04) / display caps |
| `lockExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `lockRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `lockSpecialExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `lowerWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `mmcp.allowSnoop` | MMCP | later | none yet (MMCP chat) |
| `mmcp.call` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatAll` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatGroup` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatName` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatTo` | MMCP | later | none yet (MMCP chat) |
| `mmcp.disconnect` | MMCP | later | none yet (MMCP chat) |
| `mmcp.displayClientList` | MMCP | later | none yet (MMCP chat) |
| `mmcp.emoteAll` | MMCP | later | none yet (MMCP chat) |
| `mmcp.getClientFlags` | MMCP | later | none yet (MMCP chat) |
| `mmcp.getClientList` | MMCP | later | none yet (MMCP chat) |
| `mmcp.ignore` | MMCP | later | none yet (MMCP chat) |
| `mmcp.ping` | MMCP | later | none yet (MMCP chat) |
| `mmcp.sendSideChannel` | MMCP | later | none yet (MMCP chat) |
| `mmcp.serve` | MMCP | later | none yet (MMCP chat) |
| `mmcp.setGroup` | MMCP | later | none yet (MMCP chat) |
| `mmcp.setPrivate` | MMCP | later | none yet (MMCP chat) |
| `mmcp.snoop` | MMCP | later | none yet (MMCP chat) |
| `moveWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `openIRC` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `openMapWidget` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `openUrl` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `openUserWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `openWebPage` | core | later | perm-gated head call |
| `pasteWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `pauseMovie` | UI | later | ui.Trees widgets (04) / display caps |
| `pauseMusic` | Media | later | media.Player |
| `pauseSounds` | Media | later | media.Player |
| `pauseVideos` | Media | later | media.Player |
| `permAlias` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permBeginOfLineStringTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permExactMatchTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permKey` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permPromptTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permRegexTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permScript` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permSubstringTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `permTimer` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `playMusicFile` | Media | later | media.Player |
| `playSoundFile` | Media | later | media.Player |
| `playVideoFile` | Media | later | media.Player |
| `postHTTP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `printCmdLine` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `purgeMediaCache` | Media | later | media.Player |
| `putHTTP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `raiseGlobalEvent` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `raiseWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `receiveMSP` | Media | later | media.Player |
| `reconnect` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `registerMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `reloadModule` | core | later | pkg.Manager |
| `removeCmdLineBlacklist` | core | later | head input |
| `removeCmdLineSuggestion` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `removeCommandLineMenuEvent` | UI | later | ui.Trees widgets (04) / display caps |
| `removeCustomLine` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeFileWatch` | core | later | vfs watch |
| `removeMapEvent` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeMapMenu` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeMouseEvent` | UI | later | ui.Trees widgets (04) / display caps |
| `removeSpecialExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeWordFromDictionary` | core | later | spell check (none yet) |
| `resetBackgroundImage` | UI | later | ui.Trees widgets (04) / display caps |
| `resetCmdLineAction` | UI | later | ui.Trees widgets (04) / display caps |
| `resetLinkStyle` | UI | later | ui.Trees widgets (04) / display caps |
| `resetRoomArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `resizeWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `restartIrc` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `roomExists` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `roomLocked` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `saveJsonMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `saveMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `saveProfile` | core | later | world.Book |
| `saveWindowLayout` | UI | later | ui.Trees widgets (04) / display caps |
| `scaleMovie` | UI | later | ui.Trees widgets (04) / display caps |
| `scrollingActive` | UI | later | ui.Trees widgets (04) / display caps |
| `scrollTo` | UI | later | ui.Trees widgets (04) / display caps |
| `searchAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `searchRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `searchRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `selectCmdLineText` | UI | later | ui.Trees widgets (04) / display caps |
| `sendATCP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `sendCmdLine` | core | later | head input |
| `sendIrc` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `sendMSDP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `sendSocket` | core | later | session raw send |
| `sendTelnetChannel102` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setActiveProfile` | UI | later | ui.Trees widgets (04) / display caps |
| `setAppStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `setAreaName` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setBackgroundColor` | UI | later | ui.Trees widgets (04) / display caps |
| `setBackgroundImage` | UI | later | ui.Trees widgets (04) / display caps |
| `setBorderBottom` | UI | later | ui.Trees widgets (04) / display caps |
| `setBorderColor` | UI | later | ui.Trees widgets (04) / display caps |
| `setBorderLeft` | UI | later | ui.Trees widgets (04) / display caps |
| `setBorderRight` | UI | later | ui.Trees widgets (04) / display caps |
| `setBorderSizes` | UI | later | ui.Trees widgets (04) / display caps |
| `setBorderTop` | UI | later | ui.Trees widgets (04) / display caps |
| `setButtonState` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `setButtonStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `setClipboardText` | UI | later | ui.Trees widgets (04) / display caps |
| `setCmdLineAction` | UI | later | ui.Trees widgets (04) / display caps |
| `setCmdLineStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `setCommandBackgroundColor` | UI | later | ui.Trees widgets (04) / display caps |
| `setCommandForegroundColor` | UI | later | ui.Trees widgets (04) / display caps |
| `setConfig` | core | later | preferences |
| `setConsoleBufferSize` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `setCustomEnvColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setDefaultAreaVisible` | core | later | mapper |
| `setDoor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExitStub` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExitWeight` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExitWeightFilter` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setFont` | UI | later | ui.Trees widgets (04) / display caps |
| `setFontSize` | UI | later | ui.Trees widgets (04) / display caps |
| `setGridMode` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setIrcChannels` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setIrcNick` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setIrcServer` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setLabelClickCallback` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelCursor` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelCustomCursor` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelDoubleClickCallback` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelMoveCallback` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelOnEnter` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelOnLeave` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelReleaseCallback` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelToolTip` | UI | later | ui.Trees widgets (04) / display caps |
| `setLabelWheelCallback` | UI | later | ui.Trees widgets (04) / display caps |
| `setLink` | UI | later | ui.Trees widgets (04) / display caps |
| `setLinkStyle` | UI | later | ui.Trees widgets (04) / display caps |
| `setMainWindowSize` | UI | later | ui.Trees widgets (04) / display caps |
| `setMapBackgroundColor` | core | later | mapper |
| `setMapPerspective` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setMapRoomExitsColor` | core | later | mapper |
| `setMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setMapWindowTitle` | UI | later | ui.Trees widgets (04) / display caps |
| `setMapZoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setMiniConsoleFontSize` | UI | later | ui.Trees widgets (04) / display caps |
| `setModuleInfo` | core | later | pkg.Manager |
| `setModulePriority` | core | later | pkg.Manager |
| `setMovie` | UI | later | ui.Trees widgets (04) / display caps |
| `setMovieFrame` | UI | later | ui.Trees widgets (04) / display caps |
| `setMovieSpeed` | UI | later | ui.Trees widgets (04) / display caps |
| `setPackageInfo` | core | later | pkg.Manager |
| `setPopup` | UI | later | ui.Trees widgets (04) / display caps |
| `setProfileInformation` | core | later | world.Book |
| `setProfileStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `setRoomArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomBorderColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomBorderThickness` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomChar` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomCharColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomCoordinates` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomEnv` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomHidden` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomIDbyHash` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomName` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setRoomWeight` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setSaveCommandHistory` | core | later | head input history |
| `setScript` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `setServerEncoding` | core | later | session encoding |
| `setStopWatchName` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `setStopWatchPersistence` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `setTextEditFont` | UI | later | ui.Trees widgets (04) / display caps |
| `setTextEditFontSize` | UI | later | ui.Trees widgets (04) / display caps |
| `setTextEditPlaceholder` | UI | later | ui.Trees widgets (04) / display caps |
| `setTextEditReadOnly` | UI | later | ui.Trees widgets (04) / display caps |
| `setTextEditStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `setTextEditTabMovesFocus` | UI | later | ui.Trees widgets (04) / display caps |
| `setTextEditText` | UI | later | ui.Trees widgets (04) / display caps |
| `setTextFormat` | UI | later | ui.Trees widgets (04) / display caps |
| `setTriggerStayOpen` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `setUserWindowStyleSheet` | UI | later | ui.Trees widgets (04) / display caps |
| `setUserWindowTitle` | UI | later | ui.Trees widgets (04) / display caps |
| `setWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `setWindowWrap` | UI | later | ui.Trees widgets (04) / display caps |
| `setWindowWrapHangingIndent` | UI | later | ui.Trees widgets (04) / display caps |
| `setWindowWrapIndent` | UI | later | ui.Trees widgets (04) / display caps |
| `shiftMapPerspective` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `showNotification` | core | later | head notify (perm-gated) |
| `showToolBar` | UI | later | ui.Trees widgets (04) / display caps |
| `showWindow` | UI | later | ui.Trees widgets (04) / display caps |
| `spellCheckWord` | core | later | spell check (none yet) |
| `spellSuggestWord` | core | later | spell check (none yet) |
| `startLogging` | core | later | session log |
| `startMovie` | UI | later | ui.Trees widgets (04) / display caps |
| `stopMusic` | Media | later | media.Player |
| `stopSounds` | Media | later | media.Player |
| `stopVideos` | Media | later | media.Player |
| `tempAnsiColorTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `tempButton` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `tempButtonToolbar` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `tempColorTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `tempComplexRegexTrigger` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `tempKey` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `timeStampsEnabled` | UI | later | ui.Trees widgets (04) / display caps |
| `ttsClearQueue` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetCurrentLine` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetCurrentVoice` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetPitch` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetQueue` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetRate` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetState` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetVoices` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsGetVolume` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsPause` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsQueue` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsResume` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsSetPitch` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsSetRate` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsSetVoiceByIndex` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsSetVoiceByName` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsSetVolume` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsSkip` | TextToSpeech | later | none yet (OS speech, gated) |
| `ttsSpeak` | TextToSpeech | later | none yet (OS speech, gated) |
| `unHighlightRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `uninstallModule` | core | later | pkg.Manager |
| `uninstallPackage` | core | later | pkg.Manager |
| `unsetRoomCharColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `unzipAsync` | core | later | vfs on a worker |
| `updateMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `wait` | core | later | core.Async (yields the coroutine) |
| `wrapLine` | UI | later | ui.Trees widgets (04) / display caps |
| `closeMudlet` | core | never | quits the whole application: not a script's call |
| `getDiscordDetail` | Discord | never | no Discord integration planned |
| `getDiscordLargeIcon` | Discord | never | no Discord integration planned |
| `getDiscordLargeIconText` | Discord | never | no Discord integration planned |
| `getDiscordParty` | Discord | never | no Discord integration planned |
| `getDiscordSmallIcon` | Discord | never | no Discord integration planned |
| `getDiscordSmallIconText` | Discord | never | no Discord integration planned |
| `getDiscordState` | Discord | never | no Discord integration planned |
| `getDiscordTimeStamps` | Discord | never | no Discord integration planned |
| `getProcessID` | core | never | host process id: not exposed to scripts |
| `getProcessMemoryUsage` | MudletObjects | never | host process memory: not exposed to scripts |
| `getSubsystemMemoryStats` | MudletObjects | never | Mudlet internals |
| `getWindowsCodepage` | core | never | Windows console code page: no meaning here |
| `handleWindowResizeEvent` | core | never | internal stub in Mudlet |
| `resetDiscordData` | Discord | never | no Discord integration planned |
| `resetProfile` | core | never | Mudlet-internal profile reset |
| `resetProfileIcon` | MudletObjects | never | Mudlet's profile chooser |
| `setDiscordApplicationID` | Discord | never | no Discord integration planned |
| `setDiscordDetail` | Discord | never | no Discord integration planned |
| `setDiscordElapsedStartTime` | Discord | never | no Discord integration planned |
| `setDiscordGame` | Discord | never | no Discord integration planned |
| `setDiscordGameUrl` | Discord | never | no Discord integration planned |
| `setDiscordLargeIcon` | Discord | never | no Discord integration planned |
| `setDiscordLargeIconText` | Discord | never | no Discord integration planned |
| `setDiscordParty` | Discord | never | no Discord integration planned |
| `setDiscordRemainingEndTime` | Discord | never | no Discord integration planned |
| `setDiscordSmallIcon` | Discord | never | no Discord integration planned |
| `setDiscordSmallIconText` | Discord | never | no Discord integration planned |
| `setDiscordState` | Discord | never | no Discord integration planned |
| `setProfileIcon` | MudletObjects | never | Mudlet's profile chooser |
| `showUnzipProgress` | core | never | internal to Mudlet's package installer |
| `spawn` | core | never | runs a program: never for scripts (07: no shell) |
| `usingMudletsDiscordID` | Discord | never | no Discord integration planned |
<!-- inventory:end -->
