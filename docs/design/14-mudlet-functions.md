# Mudlet's C++ functions: inventory, phase 1 and phase 2

Status: phase 1 implemented 2026-12-02; phase 2 (Mudlet's windows: miniconsoles, labels, gauges,
user windows, Geyser) implemented 2026-12-02 (lang/lua/mudlet, ui/qss, front/tui); packages
(phase 3: permanent items, the package manager, /package and /mudletrepo, limits, the system
clipboard, window layouts) implemented 2026-12-03 (pkg/mpkg); upgraded to Mudlet 5.1.2 on
2026-12-03 (the library, the inventory's 75 new entry points, addon commands, the 5.1.2 specs; see
"Compatibility suite"); the 5.1.2 spec-fix pass on 2026-12-04 (the functions the specs leaned on, built over generic Client APIs, and the behaviour differences; phase 1 94.7%, phase 2 95.1%, see "Compatibility suite"); the mapper is designed below, not implemented; owner review pending

Rulings R5 and R6 (01-decisions.md) shape this: Mudlet's own Lua library runs unmodified, loaded at
run time from the `mudlet-lua` library (waypointmu-libs, pinned to the `Mudlet-5.1.2` release tag;
mudlet-lua 5.1.2),
and every function Mudlet implements in C++ is ours, a thin gopher-lua wrapper over the Client API
that TF and JS share. This document lists every such function with its status and the Client API
call it maps to, and records how phase 1 behaves. 07-lua-mudlet.md is the design it implements.

## Counting

The inventory was generated from Mudlet 4.22.0's `TLuaInterpreter::initLuaGlobals` (every
`lua_register`: 570, including the text-to-speech and 3D-mapper ones behind build flags, plus the
`mmcp` table) and brought to **Mudlet 5.1.2**: 619 globals, the 25 `mmcp` fields and the 19 of the
new `stt` table, **663 in all**. The 4.22 inventory had only 18 of the 25 `mmcp` fields (4.22.0
already had all 25); the 7 missing (`accept`, `deny`, `peek`, `request`, `setDoNotDisturb`,
`startServer`, `stopServer`) now have stubs like the others. The 75 rows added with the upgrade
are listed in 16-standard-library.md, Appendix A. `toNativeSeparators`, which Mudlet installs
separately, and the tables it sets (`mudlet`, `atcp`, `channel102`, `color_table`'s ANSI entries)
are provided too and not counted.

- **phase 1**: implemented (output, the line cursor, temp triggers, aliases and timers, events,
  GMCP, identity and time, files through vfs).
- **phase 2**: implemented (Mudlet's windows: miniconsoles, labels, user windows, buffers, command
  lines, scroll boxes, text edits, borders, fonts and window sizes, links and popups; see "Phase 2:
  Mudlet's windows").
- **later**: planned; a stub raises `<name>: not supported yet in WaypointMU`. The mapper (with
  5.x's environment kits, area graph and map menu items), media, HTTP and sessions, speech (text
  to speech; the `stt` table's stubs answer where speech to text is not built in, doc 18's
  `mudlet.STT` fills it where it is), MMCP.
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
   traceback, getlocal), `io`, `os.remove`/`os.rename`, `lfs`, `yajl`, `utf8` (lua-utf8: its
   pattern functions are lang/lua's Lua 5.1 matcher over characters, so positions count
   characters and `%a`, `%l`, ... are Unicode's), `rex` (lrexlib's rex_pcre2 on gtfparser/pcre), then the wrappers and the stubs.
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
  first, named groups by name, trailing optional groups absent), `multimatches` (each condition's
  captures, named ones by name, for the fire of a multi-line trigger only). Every matching alias
  fires and the line is consumed, as AliasUnit does. Typed lines reach them at the send boundary
  after TF (C14); `/` lines never do.
- **Colour and complex triggers** (`tempColorTrigger` with its legacy numbers,
  `tempAnsiColorTrigger`, `tempComplexRegexTrigger` with AND/multi-line, line delta, fire length,
  filter, match-all and highlight) are trigger items like a package's, on the engine's
  `trigger.ColorCond` and `trigger.And` (03, "Colour conditions"). `feedTriggers` decodes ANSI SGR
  through the engine's line decoder. Colour patterns compare what the colours look like on the main
  console's palette, against the colours each character had before a trigger of the pass recoloured
  it. **Differs:** sound triggers (argument 11) play nothing; `getProfileStats` reports no parallel
  prescan (no `prescanWorkers`, so TriggerFlood_spec is pending), its `matchPool` is zero and `gifs`
  empty.
- **The trigger pass** follows TriggerUnit: trigger and alias regexes compile as Mudlet's do
  (PCRE2 UTF and UCP, so `\w`, `\d`, `\s` and `\b` are Unicode-aware); a regex sees the line
  with its trailing newline; triggers made mid-pass are offered the line after the existing
  ones, with the same-line runaway budget (1000 generations, the abort report at most every
  10 s); captures are moved past earlier
  triggers' edits of the line (and past text the fire's own script inserts in front of them);
  nested `feedTriggers`/`expandAlias` give the caller its captures, line, cursor and (alias
  scripts) command back, and `command` ends holding the last command expanded; `matches` and
  `multimatches` are empty tables between dispatches (one `feedTriggers` is one dispatch); killed
  items are freed after the line; a fed text's trailing newline leaves an empty last line, which a
  leading newline of the next feed processes as the empty line it is. **Differs:** after an empty
  match-all match the engine's PCRE steps one character
  on instead of retrying non-empty at the same offset (PCRE2_NOTEMPTY_ATSTART is not offered); the
  "lazy capture globals" machinery that leaves `matches`/`multimatches` out of the globals table
  and polices a script's globals metatable is not built (the observable values are approximated as
  above); `getProfileStats` has no test-mode filter counters (`rootFilterEpoch` and friends).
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
- **luasql.sqlite3** (luasql.go), so Mudlet's own DB.lua (`db:`) runs: LuaSQL 2.6.0's driver,
  the version Mudlet 5.1.2 bundles (`cmake/BundledLuaModules.cmake`), in the global `luasql` and
  `package.loaded["luasql.sqlite3"]` as Mudlet loads it at start-up, as a thin facade over
  `store.Conn` (03, "store"). Same objects (`SQLite3 environment`, `connection`, `cursor`), methods
  (`env:connect(path, busyms, readonly)`, `env:close`; `conn:execute` giving a cursor for a
  statement with columns or the count of rows changed, `commit`, `rollback`, `setautocommit`,
  `getlastautoid`, `escape`, `close`; `cur:fetch(table, "n"|"a")`, `getcolnames`, `getcoltypes`,
  `close`), return values (`nil, "LuaSQL: <sqlite3_errmsg>"`, `false` for a second close), raised
  messages ("LuaSQL: connection is closed", "LuaSQL: there are open cursors"), the first statement
  only, a cursor that holds no lock until its first fetch, and Mudlet's `__tostring` guard.
  Storage: every connect path is its own SQLite file, as in Mudlet (16, 3.3, explains why not one
  file per world). The player's own scripts keep Mudlet's place, `/profile/Database_<name>.db`; a
  package's `/profile/Database_<name>.db` (and its journal) is
  `<world's Mudlet area>/.databases/<package>/Database_<name>.db`, the same for `io.exists`,
  `os.remove` and `lfs`, so a package's databases are its own and survive its reinstall.
  **Differs:** a path goes through the Mudlet file area as `io.open`'s does (outside it, or
  writing in the read-only library: `nil, "LuaSQL: <path>: ..."`), `":memory:"` is a private
  in-memory database; SQL runs under the store's safety rules (`ATTACH` of a file, `VACUUM INTO`,
  `load_extension`, `fts3_tokenizer` and the host-folder pragmas answer `nil, "LuaSQL: not
  authorized..."`); a busy timeout is capped at 1 s and a world keeps at most 64 connections open
  (calls run on the loop); gopher-lua runs no `__gc`, so a dropped connection or cursor is closed
  when Go collects it, and every one still open when the layer closes or reloads; an argument
  error reads "bad argument #1 to 'execute' (...)" where Lua 5.1 says "calling 'execute' on bad
  self"; TEXT in a column declared DATE, DATETIME or TIMESTAMP that the driver reads as a time
  comes back as `YYYY-MM-DD HH:MM:SS[.SSS]` (SQLite's own `datetime()` form, so what `datetime()`
  stored comes back unchanged).
- **Identity**: `getMudletVersion()` reports 5.1.2, the pinned release (the tag we test against
  is the honest answer); `getOS()` the real
  OS; `getMainWindowSize()` cells times cell size.
- **Profile settings** (`getConfig`, `setConfig`; config.go) over the world's settings
  (`world.ScriptSettings`, 03 "Script settings"). Every 5.1.2 key keeps Mudlet's type, default,
  checks and messages. `showSentText` is the client's `%kecho` ("never" is kecho off; "always"
  and "script" kecho on, the mode kept beside it); `logDirectory` is `/profile/log` (read-only).
  Every other key belongs to a part we do not have (the mapper's drawing, IRC, the editor, telnet
  options the engine negotiates itself): it answers Mudlet's default and keeps what a script sets,
  per world, as the world setting `scriptvar_mudlet_<key>` (saved), so setConfig then getConfig
  round-trips; changing it changes nothing else. The five experiments are kept the same way.
  **Differs:** `ircPassword` is not stored (getConfig answers "", setConfig refuses: a credential,
  and there is no IRC client); `mapSymbolFont` and `editorFont` accept the fonts
  `getAvailableFonts` lists and never warn about missing glyphs; a value with `%`, `$`, `\` or a
  line break is refused (settings are read back through TF's loader); `%kecho` is one setting for
  every world, so `showSentText` set in one world shows in all.
- **HTTP** (http.go): `getHTTP`, `postHTTP`, `putHTTP`, `deleteHTTP`, `customHTTP` and
  `downloadFile` are thin wrappers over `lua.Runtime.HTTP`, which the client implements with a
  `fetch.Gate` (03, "fetch"). Argument errors raise with Mudlet's messages; an invalid url or a
  scheme Mudlet refuses answers nil and Mudlet's message; everything else answers true and the url,
  and the outcome comes later as Mudlet's events with Mudlet's argument lists (`sys<Verb>HttpDone`
  / `sys<Verb>HttpError` with the response table `{status, reason, headers, cookies}` and the body,
  `sysDownloadDone` / `sysDownloadError`, `sysDownloadFileProgress`). A network failure never
  raises. **Differs (deliberate, security):** https only, plain http only where the world allows it
  (`devHttp` / `pkg_http`), and a refused http url is the error event, not a nil answer; a package
  reaches a host only with `net:<host>` (asked once per host, concurrent requests share the one
  question; a denial is the error event, message "permission denied: net:<host> was not granted");
  the player's own scripts need no grant; the response body is capped (fetch's 16 MiB); cookies are
  kept per script owner for the session, not per profile on disk; `downloadFile` writes only to a
  `/profile` path under the package folder rule (resolved when called, so a path outside is the
  `sysDownloadError` "Couldn't save to the destination file" with the sandbox's reason, and nothing
  is downloaded), and its local-file copy (`file:` url or plain path) reads through the same
  sandbox (`/profile`, `/mudlet-lua` read-only); the file is written whole or not at all (a
  temporary name, then renamed). The User-Agent is `Mozilla/5.0 (Mudlet/5.1.2; WaypointMU)`.
  Error messages are Qt's wording for an HTTP error status ("Error transferring <url> - server
  replied: <reason>") and a refused connection, else the engine's.
- **Command lines** (cmdline.go): "main" (or "") is the world's input line in the front end
  (`head.InputLine`, 03 "The input line"), the one `wpmu.input` reaches: wpmu's terminal input
  line, the WaypointMU Client's input box; a `createCommandLine` name is that `cmdline` node's text;
  a mini console's name is the command line `enableCommandLine` gave it. Suggestions and the
  blacklist are the input line's `head.Completions`. **Differs:** a sub command line's text is
  what scripts set (typing in it is seen on submit only); a mini console's own command line is
  kept by the layer but not drawn yet; `getSaveCommandHistory`/`setSaveCommandHistory` keep the
  flag per command line without a per-line history file. `getCommandSeparator` is the world
  setting `mudlet_command_separator` (default `;;`); `expandAlias` and typed lines split on it as
  Mudlet's `Host::send` does.

- **Sending** (sendreq.go): `send`, `sendAll`, `expandAlias` and an item's command go the way
  Mudlet's Host::send does: the command is shown on the main console by `showSentText` ("always"
  even for `send(cmd, false)`), split on the command separator, offered to `sysDataSendRequest`
  (a handler stops it with `denyCurrentSend`, whose deny binds to the command being dispatched),
  checked once per encoding against the session's charset (Mudlet's "unlikely to understand"
  warning), then sent. A typed line no alias took is offered to `sysDataSendRequest` too.
  **Differs:** `send` answers true even when the host refused the send (as Mudlet does offline).
- **Timers**: `tempTimer` checks the delay as Mudlet does (under a day once rounded to whole
  milliseconds), compiles a code string as TTimer does (`unable to compile "...", reason: Lua syntax
  error:[string "Timer: N"]:1: ...`, -1); `killTimer` leaves the stopped timer findable until the
  next cleanup (a timer firing), as TimerUnit does.
- **Profile, logs, replays, dictionary, file watches** (profile.go, logging.go, replay.go,
  dictionary.go, filewatch.go, misc.go): all inside the world's Mudlet file area (`/profile`):
  `description`, `profileicon`, `profile.dic`, `log/<time>.txt|.html`; replays and watched paths
  through the sandbox. **Differs (sandbox / multi-world):** a world's scripts see their own profile
  only (`getProfiles` lists it alone; another name "does not exist"), so the specs that open or
  close a second profile, or read Mudlet's application folder, cannot run; there is no game
  catalogue (no bundled blurb), no system dictionary (Mudlet's "no main dictionaries found"
  answer), no IRC client, and command-line history files are not written. `openWebPage` and
  `openUrl` never open anything (false), `invokeFileDialog` answers "" (no dialog may choose a path
  outside the sandbox), `holdingModifiers` sees no keyboard, `alert` and `announce` only check
  their arguments (no attention or screen-reader hook yet). `raiseGlobalEvent` reaches other worlds only
  through `lua.GlobalEventHost`, which no client implements yet.
- **Columns**: positions a script sees (`selectString`, `selectSection`, `getSelection`,
  `moveCursor`, `getColumnNumber`) count UTF-16 units, as Mudlet's QString buffers do: an emoji is
  two (utf16pos.go).

### gopher-lua differences the layer works around

Mudlet's code and luassert both hit these; fixing them in our loader keeps the vendored files
untouched. Found while running the specs; each has a test.

| gopher-lua v1.1.2 behaviour | Lua 5.1 | Fix (where) |
|---|---|---|
| `for k, v in next, t do` may start from a stale control value and end at once | the missing list entries are nil | `lua.Load` pads a generic for's list with nil (all Lua loading in lang/lua) |
| numeric `for` with a numeric-string bound errors | FORPREP converts it | `lua.Load` wraps non-constant bounds as `(e + 0)` |
| a `string.gmatch` iterator called directly needs its state | a closure | Lua 5.1's matcher (below) returns a closure |
| no frontier pattern (`%f[set]`; Geyser.Gauge reads its margins with it); compile-time errors for an unclosed capture | 5.1's lstrlib matcher | `lang/lua/lpattern.go`: a port of 5.1's `match` for `find`, `match`, `gmatch`, `gsub` (numbers as `gsub` replacements too), installed in the Mudlet env |
| `tonumber(nil, 16)` answers nil | raises (string expected) | Mudlet env's `tonumber` |
| `x = A and B`, x an existing local, A falsy and not a plain local or comparison, leaves x unchanged (a miscompile: Glu, ThresholdUI, Highlighter, Chatter) | x becomes A | fixed in the compiler: our fork `github.com/itsnotyoutoday/gopher-lua` v1.1.3 (the jump that ends an and/or expression stores its operand; a jump to the next operand no longer writes the target early); offered upstream |
| `string.format("%x", "255")` formats the string | converts it | Mudlet env's `string.format` converts numeric strings |
| `loadstring(s)` names the chunk `=(loadstring)` | the source itself | Mudlet env's `loadstring` |
| `debug.traceback` adds its own frame, another layout | one line per level from the caller | Mudlet env's `debug.traceback` |
| a number literal beyond the largest double (`1e999`) is NaN; `math.huge` is the largest finite double; `tonumber` of a decimal past int64 is nil, of `"-0"` is +0 | infinity, infinity, the number, -0 | `lua.Load` reads such a literal as `1/0`; Mudlet env's `math.huge` and `tonumber` |
| `string.format("%q")` writes `\x00`-style escapes | `\000`, a backslash-newline, `\r` | Mudlet env's `string.format` quotes as lstrlib's addquoted |
| a Go function's `RaiseError` prefixes the caller's position | a C function's `lua_error` has none | the layer's wrappers drop it when the message starts with the function's name, and say "no value" for a missing argument |
| `#t` counts an array part that explicit numeric keys of a constructor grew (`#{"a", "b", [7] = "x"}` is 7) | 2 (the 7 goes to the hash part) | not fixable in the layer: needs the fork's table (DB_spec's two `[N] is not a position` cases) |
| a multiple assignment assigns a local as soon as its value is computed (`a, b = b, a + b` gives 2, 4; `c, d = nil, c` leaves `d` nil) | every value is computed first | `lua.Load` rewrites such a statement through temporaries (all Lua loading in lang/lua) |
| compile errors read `<chunk> line:1(column:7) near 'x':   syntax error` | `[string "chunk"]:1: unexpected symbol near 'x'` | `lua.SyntaxError51` for the Mudlet env's `loadstring` and Mudlet's own compiles (tempTimer: "unable to compile ..., reason: Lua syntax error:[string "Timer: N"]:..."); "expected" vs "unexpected symbol" is inferred from the text before the token |

Not fixable without changing gopher-lua: `pairs` visits keys in another order, so code that picks
among equal candidates by iteration order (`closestColor` on colours with the same RGB) can pick a
different, equally close name.

## Phase 2: Mudlet's windows

Mudlet keeps its windows in a registry on the Host (TWindowRegistry) and draws them with Qt. The
layer keeps the same registry as a model (`lang/lua/mudlet/windows.go`) and shows it through the
world's window manager (`uisync.go`), the one window manager per world that JS's `wpmu.ui` uses
too (13-ui-api.md). Mudlet's own Lua (GUIUtils, Geyser, Adjustable.Container) runs on top
unmodified.

### The mapping

| Mudlet | Model (lang/lua/mudlet) | Widget tree (ui, ui/wm) |
|---|---|---|
| the main window's elements | `mwin` with parent "" | one float window `mudlet` (0,0, 100% x 100%, no snapping) whose root is a `layer`: transparent, children placed at their px (`layout.dir = "abs"`, `x/y/w/h` in px) |
| `setBorderTop/Right/Bottom/Left`, `setBorderSizes`, `setBorderColor` | borders, border colour | the layer's `inset` ({top, right, bottom, left} px) and `bg`; front ends shrink the game text by it |
| `createMiniConsole` (and a user window's or buffer's text) | a `console` model: lines of cells, cursor, selection, format (the main console's type) | `console` node: `lines` as lists of runs (the last 200), `bg`, `size`, `font`, `follow`, `scrollbar` |
| `echo`/`cecho`/`decho`/`hecho`/`insertText`/... to a window | the window's console model; every phase-1 output, selection and format function takes the window name | node replaced after the call |
| `createLabel`, `echo(label, html)` | label: HTML, stylesheet, background colour, image, callbacks, tooltip | `label` node: `text` (plain), `runs` (lines of styled runs from the HTML), `html`, `style` (the stylesheet subset), `hover` (the `:hover` rule), `align`/`valign`, `image`, `tip`, `cursor`; `on.click/dblclick/release/move/wheel/hover/leave` |
| `setLabelClickCallback` and the six other callbacks | the Lua function per event | a node event's action (`callback = "label:<name>:<event>"`); `Layer.UIEvent` calls the function with Mudlet's mouse table (`x, y, globalX, globalY, button, buttons`, wheel deltas) |
| `setLabelStyleSheet`, `setBackgroundColor`, `setBackgroundImage` | the sheet text | `ui/qss.Parse`: `style` = plain values for cell renderers plus `css`, the same subset as standard CSS for the GUI |
| `openUserWindow` | a user window: a console plus elements, dock area, title | its own window `mudlet:<name>`: docked (right unless asked) or, after `moveWindow`, floating; root a layer whose first child is its console |
| `createScrollBox` | a container | `scroll` node with `layout.dir = "abs"` children |
| `createCommandLine` | text, action, colours, sheet | `cmdline` node; `submit` runs `setCmdLineAction`'s function, else sends the text as typed input |
| `createTextEdit` | text, read-only, placeholder | `editor` node; `change` updates the text |
| `createBuffer` | a console never shown | nothing |
| `moveWindow`, `resizeWindow`, `hideWindow`, `showWindow`, `raiseWindow`, `lowerWindow`, `setWindow` | position, size, hidden, z, parent | node layout (`hidden`), child order (z), the parent's layer |
| `getMainWindowSize`, `calcFontSize`, `getColumnCount`, `getRowCount`, `getMainConsoleWidth` | `Options.WindowSize`, `Options.FontMetrics` | wpmu: cells x 8 x 16 px; the GUI passes real sizes |
| `sysWindowResizeEvent(w, h)` | `Layer.Resized()` (the host calls it on a resize) and border changes | Geyser re-lays itself out from it |
| `echoLink`, `insertLink`, `setLink`, `echoPopup`, `insertPopup`, `setPopup` | the text with link `mudlet:<n>`; commands (code or functions) and hints kept by the layer | `Span.Link` / a run's `link`; the host calls `Layer.ActivateLink(href, entry)` |

Geyser's own classes need nothing more: `Geyser.Container`, `HBox`, `VBox` compute px and call
`moveWindow`/`resizeWindow`; `Geyser.Label` is `createLabel` plus `echo`, `setStyleSheet`, the
callbacks; `Geyser.Gauge` is three labels (back, front sized to the value, text);
`Geyser.MiniConsole`, `Geyser.UserWindow`, `Geyser.CommandLine`, `Geyser.ScrollBox`,
`Geyser.TextEdit` and `Adjustable.Container` (labels for its title bar, menus and resize handles)
run as written. Adjustable.Container's menu texts come from Mudlet's `translations/lua/mudlet-lua.json`
(5.1.2, unmodified, with the `translated/` files), which the library ships; the layer shows the library's `translations/`
folder read-only at `/translations`, where `loadTranslations`' first candidate (`../translations/lua`)
finds it.

The trees are rebuilt after every call that changed a window (one 0-delay task per batch) and
compared with what was sent: a changed element is one `replace` patch, a new, removed or reordered
element replaces the layer. `SyncUI` does it at once.

### What the front ends draw

The CSS subset `ui/qss` honours: `background-color`/`background` (colours, `rgba()`, `#aarrggbb` in
Qt's order, `transparent`, the SVG names, `qlineargradient`/`qradialgradient` stops), `color`,
`border`, `border-width/-style/-color/-radius`, `font-size` (pt, px), `font-family`, `font-weight`,
`font-style`, `font`, `text-decoration`, `qproperty-alignment`/`text-align`, `padding`, `margin`,
`background-image`/`border-image`/`image` (`url()`); selectors for the widget itself (`QLabel`,
`QWidget`, `QFrame`, `*` or none) and their `:hover`. Everything else is dropped, never passed on.
Label HTML: `b strong i em u s strike del font(color size face) span/div/p(style, align) center br
h1-h6 a(href) img(alt) tr td pre` and entities; other tags keep their text.

| Element | WaypointMU Client (CSS subset) | wpmu (cells) |
|---|---|---|
| main layer | an absolutely positioned overlay on the output pane; elements at their px | a borderless window drawn over the game text; only cells an element paints cover it |
| borders | the output pane inset by the px | the text area shrinks by whole cells (px / 8 or 16, rounded); the margin in the border colour |
| label background | `style.css` as given (gradients, alpha) | the colour blended over black by its alpha (alpha 0 transparent); a gradient shows its first stop |
| label border | CSS border and radius | box drawing on labels of at least 3 x 3 cells (rounded with a radius, double for double, heavy at 3 px and more); smaller labels drop it to keep the text |
| label text | runs with colours, sizes, fonts, links | runs with colours, bold, italic, underline, strike; sizes and fonts ignored (every font is the cell); text over a label below it keeps that label's background |
| alignment | as given | horizontal from `align`/the HTML, vertical middle by default (QLabel's) |
| images (`border-image`, `setBackgroundImage`, `setMovie`) | the image (first frame of a movie) | `[file.png]` dimmed where no text covers it; real images later, when the display probe allows (kitty, iTerm2, sixel) |
| hover (`:hover`, `setLabelOnEnter/Leave`) | yes | no (the terminal reports no hover) |
| clicks | mouse | mouse click when the terminal reports it; the label is also a focus target (Tab, Alt-; hints, Enter) |
| miniconsole | its runs, its background, its font size | runs on its background, wrapped at the box, the last lines that fit |
| gauge | three labels as above | the front label's width rounds to whole cells (8 px) |
| user window | a docked or floating panel with its title | a docked edge region, or a float after `moveWindow` |
| padding, margins, cursors, tooltips | yes | ignored (tooltips: the label's `tip`, shown by focus) |

### Mudlet 5.x additions (5.1.2)

- **One name per window.** A label cannot share a name with any other window, nor another window
  with a label's, with Mudlet 5.x's messages (`Host::create*`, `mudlet.nameTakenByOtherKind`).
  Mudlet's registry lets a console and a plain window (scroll box, command line, text edit) share a
  name; ours keeps one window per name and refuses that pair too. No creator silently replaces a
  window of another kind any more (`createMiniConsole` over a scroll box and `createBuffer` over
  anything used to).
- **Accessibility.** `set/getLabelAccessibleName`, `...Role` (`button`, `text`, or decided by the
  click callbacks; the getter also answers `graphic` and `animation`) and `...LiveRegion` (`off`,
  `polite`, `assertive`) become the element's `label`, `role` and a new common `live` prop, so the
  reader head says them.
- **SVG transforms.** `setSvgRotation`, `setSvgShear`, `setSvgTint` and the four resets become the
  label image props `imgRotate`, `imgShear`, `imgTint`: the GUI draws them, terminals ignore them.
  Mudlet's 5.1.2 Geyser calls them from every label's right-click menu.
- **Scrolling by lines.** `scrollUp` and `scrollDown` go through `scrollTo`, from the end when the
  window follows new lines.
- **Return shapes** (16, Appendix B): checked against 5.1.2's bodies; `scrollTo` returns nothing,
  `getFgColor`/`getBgColor` read the character the selection starts at (the buffer's first once
  deselected) and return nothing when there is none, `isAnsiFg/BgColor` refuse a bad selection or
  colour, `getModulePath` of an unknown module answers `nil, "module doesn't exist"`, `cut([window])`
  exists. `getLines` reads 5.x's way: `[from, to)` forward or downward when reversed, clipped to the
  buffer (it used to allocate `|from - to|` entries).
- **Runaways.** An alias that expands into itself and a trigger that feeds its own line stop at 50
  levels (`scmMaxProcessingDepth`) with Mudlet's messages; nested calls into Lua deeper than 64
  are refused (`lua.ErrNestedTooDeep`) instead of running gopher-lua's call stack out.
- **Addon commands** (`addCommand` and 8 more): real, over the world's `wm.CommandSet` (toolbar,
  menu, command palette), each command owned by the package that added it, gated by
  `perm.UICommands` per scope (06, "Addon commands"). Activating one raises `sysCommandClicked`.
  They are the world's (25 3.6): the menu surface is a world menu item under Tools > <world> >
  <package>, the toolbar button a world button, both shown only while the world is in front.
  Inside the world Mudlet's shared model stands (any script may change any command, 25 3.1); a key
  another command holds is refused naming it, as Mudlet does; one held outside the world (the
  app's, an app-wide command's) is dropped with a warning.
- **Test mode.** `pumpEvents` and `rearmLazyGlobals` work only in Mudlet's test mode, as in
  Mudlet: `Options.TestMode` (os.getenv sees `MUDLET_TEST_MODE`) and `Options.Pump`, set by the
  spec harness only; there `wait` and `waitForEvent` advance the harness's clock too. A world's
  script never blocks the loop.
- **wait and waitForEvent (deliberate difference).** Mudlet's `wait(ms)` blocks Mudlet's whole
  thread. Here it suspends only the calling script: every trigger, alias, key, timer, event
  handler, package load and console call runs on a coroutine, `wait` yields it, and a loop timer
  resumes it (`lua.Runtime.Suspend`, 03 "Suspending a script", 16 "Waiting"). So other lines,
  scripts and worlds run while a script waits, and a trigger that waits has already returned
  (its return value, such as a filter's, is not used). The script gets back the `matches`,
  `multimatches`, `line` and `command` it fired with and the cursor on its line (found again if
  still in the buffer). Where the coroutine cannot yield (under `pcall`, a metamethod, an
  iterator, a sort comparator, gsub's function, a handler another script's `raiseEvent` called, a
  coroutine of the script's own, a Lua trigger condition) `wait` is a Lua error, `wait() can't be
  used here: ...`, never a block. `waitForEvent` outside test mode, which Mudlet refuses, suspends
  the same way until the event or its timeout (an extension). Limits `script_max_waits`,
  `script_max_waits_package`, `script_max_wait_time` (06).

### Approximations (all of them)

- **Positions in cells.** Front ends that draw cells round px to cells (8 x 16 px each): elements
  closer than a cell can overlap or leave a gap of one cell.
- **Fonts.** `calcFontSize` answers the cell size for every font and size unless the host passes
  `Options.FontMetrics`; `getAvailableFonts` lists the families Mudlet bundles and `monospace`, and
  `setFont` refuses any other family ("font '...' is not available"); `setFont`/`setFontSize` are
  kept and sent (`font`, `size` props) for the GUI and raise sysFontChangeEvent (and
  sysSettingChanged "main window font" for the main console) as Mudlet does.
- **Window size.** `setMainWindowSize` is accepted and does nothing (the terminal or the OS window
  decides, and a session can have several heads of different sizes); `getMousePosition` answers
  0, 0; `hasFocus` answers true. So the main window never shrinks for a growing command line or a
  toolbar along its top (WindowSize_spec), and the specs that resize the window to test a layout
  (three in GeyserAdjustableContainer_spec) find it unchanged. A docked user window keeps the size
  it was given rather than a share of its dock area (WindowGeometry_spec): the window manager lays
  docks out per head.
- **Text metrics.** Label size hints of text and `calcFontSize` per window font size use the cell
  (or `Options.FontMetrics`); Qt's font metrics for HTML are not known to the engine. Image sizes
  are known exactly (`ui/img`).
- **Borders.** Any size Mudlet's preferences take is kept (+-1,000,000 px, negative ones too);
  front ends reserve only the positive part (`Layer.Borders`).
- **Wrapping.** The console model wraps as Mudlet's TBuffer does (`wrap.go`: getWrapInfo and
  wrapLine, the ASCII UAX #14 breaks, East Asian wide characters two columns, wrap and hanging
  indents held to half the width), at the width Mudlet's API was given (`setWindowWrap`; the main
  console 100, a buffer the main console's, a miniconsole or user window none until set). So
  `getLines`, line numbers, selections and `getTimestamp` count wrapped lines as in Mudlet. This is
  the Lua API's view only: front ends get logical lines (`console.logicalLine` joins a wrapped line
  back, indents off and dropped spaces back) and each wraps at its own width, so several heads of
  one session still wrap independently. Game lines are wrapped after their triggers
  (`commit`, as commitLineData). Differences: graphemes are approximated per code point with
  zero-width marks joined, and columns count code points where Mudlet counts UTF-16 units (a
  character beyond the BMP is one column here, two in Mudlet); the final "a line that fits is not
  broken for the indent" rule makes a game line that fits the width but not the width less the
  indent stay whole here (ConsoleWrap_spec expects it wrapped).
- **Console buffer size.** `setConsoleBufferSize`/`getConsoleBufferSize` set the model's line cap
  and trim batch (at least 100 lines; `useMaximum` only for the main console, as a fixed 10,000,000
  stand-in for Mudlet's memory estimate); a trim moves line numbers, the cursor, the selection and
  the scroll position up and raises `sysBufferShrinkEvent`. A window's console node carries the cap
  as `max`.
- **Timestamps.** Every line keeps its arrival time (`getTimestamp`: "hh:mm:ss.zzz ", a row of
  dashes for a wrapped continuation). `enableTimeStamps` on a window sends `stamps` and `times` on
  its console node, which wpmu draws as a gutter; the main console's timestamps are kept for
  `timeStampsEnabled` and not drawn (the session output has its own).
- **Scrolling.** `scrollTo`/`getScroll`, the scroll bars and `enable/disableScrolling` are kept and
  sent as props; wpmu always shows the last lines.
- **Layouts and toolbars.** `saveWindowLayout` writes every user window's place (docked side or
  floating position, size, shown or hidden; where the window manager shows it now, so a window the
  player dragged is saved where it is) and the toolbars' shown state to
  `<data>/mudlet/<world>/window-layout.json`, also when the world's Mudlet state stops;
  `openUserWindow(name)` (unless its `restoreLayout` argument is false) and `loadWindowLayout` put
  a saved window back. `setButtonStyleSheet` stores the sheet on the button item (saved with it);
  toolbars are drawn as plain buttons (see "Packages"). `tempButtonToolbar`/`tempButton` add
  button items to the world's item tree as Mudlet's ActionUnit does (kept, as Mudlet keeps them).
- **Application styles.** `setAppStyleSheet` is kept, not applied, and raises
  `sysAppStyleSheetChange(tag, profile)` in this world only; `setProfileStyleSheet` becomes every
  user window's sheet (`getUserWindowStyleSheet`), not drawn.
- **Images and movies.** Images are read through the file area (or `Options.Resources` for
  `":/"`) and described by `ui/img`: `getImageSize`, an SVG's document size in `getLabelSizeHint`,
  `setBackgroundImage` refusing a path it cannot load. `setMovie` takes GIFs only (QMovie's other
  formats are refused); the label keeps its movie's frames, speed and running state, which the
  movie functions drive and `getProfileStats().gifs` counts; front ends show the GIF (wpmu its
  name). The engine decodes no pixels.
- **One window per name.** Mudlet lets a scroll box, a text edit and a command line share a name;
  this layer keeps one window per name (see "Mudlet 5.x additions"), so the specs that create such
  a pair (UI_spec 2, WindowVisible_spec 1) fail at the second creation.
- **Clipboard.** `getClipboardText`/`setClipboardText` use the system clipboard through
  `Options.Clipboard` (owner ruling): the WaypointMU Client's is Wails' clipboard; wpmu's is the OS
  clipboard (pbcopy/pbpaste on macOS; wl-copy/wl-paste, xclip or xsel on Linux; the Windows
  clipboard API), and over SSH, or with no local tool, a copy is also sent to the terminal as OSC
  52. Where nothing can read it (headless, no tool, SSH), `getClipboardText` answers "" and the
  layer logs that once. This is for the player's own Mudlet scripts and the packages they
  installed; CMCP 0.3 game packages still never read the clipboard and need `clipboard:write` to
  write. Without `Options.Clipboard` (tests) the layer keeps a clipboard of its own.
- **Mouse events and command-line menus** (`addMouseEvent`, `addCommandLineMenuEvent`) are kept;
  the context menus they would add are front-end work.
- **Hover** has no terminal form; the GUI receives `hover` styles and `hover`/`leave` events.
- **Insert with a newline** splits the line (Mudlet 4.22's #8945 behaviour) and rewraps it. In the
  line a trigger is processing, `echo`, `insertText` and links stay in the line, newlines and all,
  and the wrap after the triggers breaks it there (Mudlet's trigger mode); the parts after a newline
  reach the host as lines after the game line. A line a trigger `deleteLine`s is gone from the
  buffer (the host gags it); an echo after that goes on the line before it, which the host has
  already shown, so that text is not seen (Mudlet shows it).
- **Links and capture groups.** Link functions check and refuse as Mudlet does; a cleared console
  lets go of the commands of links no console shows any more. Edits of the line a trigger runs on
  (`insertText`, `insertLink`, `replace`) move the capture groups `selectCaptureGroup` reads.
  Two spec checks cannot hold here: `debug.getregistry` is not given to scripts (sandbox), and
  gopher-lua has no weak tables, so "the function is let go" checks always see it kept.
- **clearWindow** restarts a console's line numbers at 0, as Mudlet's does.

### Ownership, and what package handling needs

Every window records the script or package whose call created it (`Runtime.CurrentOwner`: the name
a script was loaded under, or the owner its handler was registered with). `Layer.RemoveOwned(owner)`
deletes everything that owner made (a user window or scroll box takes its children with it) and
`Layer.Owners()` lists who owns what; `Runtime.Unload` calls it through `lua.OwnerUnloader`. The
window-manager windows themselves belong to the layer (`Options.UIOwner`, "mudlet:<world>"), so a
package never needs window-manager grants to draw.

Package handling (below, "Packages") builds on this: temp triggers, aliases, timers, keys and
event handlers now record their owner too and run as it, so `RemoveOwned` plus the item removal
take everything. Window names stay global as in Mudlet: two packages creating `"chat"` share it
(the second creator gets Mudlet's "already exists" answer); the first creator stays the owner.

### Not done in phase 2

The main console's own background (`setBackgroundColor("main", ...)` is kept and not drawn by
wpmu), `setTextFormat`'s blinking, a link's hint shown on hover, keyboard focus moving into a
miniconsole's command line, and images on the cell grid. Spec failures left: two in UI_spec (a
nested-trigger capture group that needs Mudlet's self-test profile triggers; `creplaceLine` then
`cecho` in a trigger, a phase-1 main-console detail).

## Packages (phase 3)

Implemented 2026-12-03: `pkg/mpkg` (the manager both clients share), `lang/lua/mudlet` items.go,
packages.go, limits.go, layout.go, and `lang/tf` packages.go (the commands).

### One manager, two kinds of package

`mpkg.Manager` installs, links, enables, disables, reloads, updates and uninstalls a world's
packages. Packages are per world; the list is `<data>/packages/<world>/index.json` (outside the
world's Mudlet folder, so no script can edit it).

| | Mudlet package | Our package |
|---|---|---|
| Formats | `.mpackage`, `.zip` (config.lua, the package documents at the root, resources), `.xml` | `.wpk` (tar+zstd, manifest.json first) |
| Installed to | `<data>/mudlet/<world>/packages/<name>/`, shown to its scripts at `/profile/<name>/` | `<data>/packages/<world>/wpk/<id>/` |
| Name | config.lua's `mpackage`, else the file name, as Mudlet's `sanitizePackageName`; names of the world folder's own folders refused | the manifest id |
| Trust | none to check: the player is told so and asked (below) | the registry's signed owner manifest names the release; the file's sha256 must match it; anything else is refused |
| Runs as | items and scripts in Mudlet mode, owner `pkg:<name>` | its Lua entry under `pkg:<id>`, in Mudlet mode or native (JS and TF entries: not yet) |

**Linked packages** (`/package link <folder|file.xml>`, Mudlet's modules) run from the player's
folder: nothing is copied, the folder is shown at `/profile/<name>/`, and `/package reload`
reads the documents again, so edits are picked up. Uninstall leaves the folder alone.

The commands, in both clients (registered by `lang/tf` when the client implements `tf.Packager`;
the GUI's package window calls the same Manager):

```
/package list
/package install <repo-name | file | url>     (the WaypointMU registry first, then Mudlet's repository)
/package link <folder|file>
/package enable|disable|reload|uninstall|info <name>
/package update [name]                       (repository and registry versions, changed files, linked reloads)
/package grant|revoke <name> fs:read:<path>|fs:write:<path>
/package yes|no                              (answers the consent prompt in a text client)
/mudletrepo [list] | search <words> | info <name> | install <name> | refresh
```

### What a package's items become

`Layer.LoadMudlet` turns each document into permanent items, kept in package order before every
temp item (Mudlet's order), owned by `pkg:<name>`:

| Mudlet | Imported | Notes |
|---|---|---|
| Triggers: substring, regex (PCRE), begin of line, exact, Lua function, colour (ANSI fg/bg, `DEFAULT`, `IGNORE`), prompt | yes | every pattern of the list (first match fires) |
| Multi-line (AND) triggers, line spacers, `conditonLineDelta` | yes | `multimatches` holds each condition's captures |
| Chains (children tested while the head's `mStayOpen` lines last), filters (children see only the match), groups and folders | yes | |
| `isPerlSlashGOption` (every match), `mCommand`, highlight (`isColorizerTrigger` with `mFgColor`/`mBgColor`) | yes | commands go through the aliases, as Mudlet's `send` does |
| Sound triggers | no | the sound is not played (no media yet); the trigger's script still runs |
| Aliases (regex, script, command, groups) | yes | before the temp aliases |
| Timers (`hh:mm:ss.zzz`, repeating while enabled, offset timers after their parent fires) | yes | |
| Scripts (tree order; `eventHandlerList` calls the global function named like the script) | yes | |
| Keys (Qt key code and modifiers) | yes | `Layer.Key` runs them; `Layer.KeyBound` says whether one takes a key, `Layer.KeyBindings` lists the keys they take. The GUI offers every key a binding takes before its own handling (its key handler keeps `KeyBindings`, sent again when they change); wpmu always offers F1-F12 (with modifiers) and Alt+letter, and Ctrl+letter, the cursor and editing keys, Shift+Tab and Alt+punctuation when no TF `/bind` uses the key |
| Buttons (ActionPackage): toolbars of buttons, push-down buttons with their down and up commands | yes | drawn as a docked row (or column) of plain buttons; their CSS, icons and menus' own layout are not applied |
| Variables (`VariablePackage`) | yes | restored into the shared globals before the scripts run |
| Help package, `mSoundFile`, unknown elements of a newer Mudlet | ignored | listed in `Doc.Ignored`, never an error |

Functions that work on them by name: `enableTrigger`/`disableTrigger`, `enableAlias`,
`enableTimer`, `enableKey`/`disableKey`, `enableScript`/`disableScript`, `exists`, `isActive`,
`setTriggerStayOpen`, `getButtonState`/`setButtonState`; `tempKey`/`killKey`.

**Item trees.** Every permanent item lives in the world's `pkg/itemtree` tree (03, "Item trees"):
a package's items under a folder named after the package for each kind it has (Mudlet's
XMLimport; `ancestors` reports it as node `"package"`), the player's own at the top. The `perm*`
functions (`permAlias`, `permSubstringTrigger`, `permRegexTrigger`, `permBeginOfLineStringTrigger`,
`permExactMatchTrigger`, `permPromptTrigger`, `permTimer`, `permScript`, `permKey`, and so
`permGroup`), `findItems`, `ancestors`, `isAncestorsActive`, `exists`, `isActive` (by id or name,
with ancestors), `getScript`, `setScript`, `getKeyCode` and `getProfileStats` are thin hooks over it
with Mudlet's arguments, ids (one series per kind, shared with the temporary items), messages and
parent rules (the parent is the newest item of that name, for scripts the first by id; a root
trigger with several patterns is an AND trigger, as TTrigger's constructor makes it). Timers keep
TTimer's two switches (the player's and the engine's): a group switched off stops the timers below
it outright, `permTimer` and `permScript` create items switched off, a timer with no time never
runs. Compile errors read as Lua 5.1 words them (`[string "Timer: name"]:2: ...`), item bodies are
compiled as function bodies as Mudlet does, and a package's install answer lists them as
XMLimport does (`name: error; ...`). `saveProfile([folder[, name]])` writes the player's items as a
Mudlet profile document, by default `/profile/current/<time>.xml`; they are also saved two seconds
after a change and read back when the world starts. **Differs:** an item a package's code makes
belongs to that package wherever it hangs (it goes with the package and is never saved into the
profile, where it would run with the player's rights); `saveProfile` writes only the items (no
host settings, map or Mudlet.ini) and only inside `/profile`; `getProfileStats` leaves out the
trigger match pool and the test-mode trigger index figures (we have no index, so TreeIndex_spec
is pending); stopwatch persistence lasts the session.

**Script package paths.** `installPackage`, `installModule` (and `uninstallPackage`) take Mudlet
paths: `/profile/...` and, in test mode only, `/mudlet-lua/...`, resolved through the same sandbox
as `io.open` before the package manager sees a host path; anything else is refused with nil and a
message, as is `installPackage("")`. A module from an `.mpackage` is unpacked into
`/profile/<name>` and linked there, as Mudlet does. When the install finishes at once the answer is
Mudlet's (nil and the reason, or true and the items that did not compile); while the player is
still being asked it is true. Host paths never appear in what a script is told.

Events, in Mudlet's order: install raises `sysInstall` then `sysInstallPackage(name, source)`;
uninstall raises `sysUninstall` then `sysUninstallPackage` before anything is removed, so the
package can clean up. When the layer starts, every enabled package loads and then `sysLoadEvent`
is raised once, as Mudlet raises it after its profile loads. **Differs:** a package installed,
enabled or reloaded while the world runs also hears `sysLoadEvent` (only its own handlers), so a
UI it builds at start-up (EMCOChat, most GUIs) shows at once instead of after a restart.

**Disable and uninstall** remove everything the owner made: its items, temp triggers, aliases,
timers and keys, its event handlers (Go-side and the ids it got from Mudlet's Lua
`registerAnonymousEventHandler`, which the layer wraps so they run as the package), its windows,
labels, gauges, Geyser objects' windows and toolbars, the borders it set, and its folder mount.
Globals it wrote to the shared table stay, as in Mudlet. `/package info <name>` lists what is
running; for a name no longer installed it says whether anything was left (the live check found
nothing left for every package tried).

Package functions for scripts: `getPackages`, `getModules`, `getPackageInfo`/`getModuleInfo`,
`setPackageInfo`/`setModuleInfo` (kept for the session), `installPackage` (asks the player, naming
the script that asked), `uninstallPackage`, `installModule` (links, asks), `uninstallModule`,
`reloadModule`, `getModulePath`. Module sync and priorities remain stubs.

### Trust and consent

Every Mudlet package install (repository, URL, file, drag and drop, a script's `installPackage`, a
game's offer under Ask, and links) shows one prompt before anything is written:

> Install the Mudlet package "echo" in ev?
> WARNING: Mudlet packages are not signed: nobody has checked who made this one or what it does.
> It will run Lua in this world (triggers, aliases, timers, scripts) and may send commands to the
> game. It can read and write only its own folder unless you grant more. Install it only if you
> trust where it came from.
> From: Mudlet's public package repository (not checked by WaypointMU) / Source: <url> /
> Size and sha256 / Title, version, author / Holds: 4 aliases / Depends on (not installed
> automatically) / Replaces the installed version

wpmu shows it as text answered with `/package yes` or `/package no` (and a path pasted on the input
line starts the same flow); the GUI shows it as a dialog (`mpkg.Asker`). A `.wpk` is installed
only when the registry's signed owner manifest lists that release and its sha256 matches; it is
not asked about. A Mudlet package published through our registry (kind `mpackage`) is signed and
its prompt says who signed it.

**Files.** A package's scripts (code running as `pkg:<name>`: its items, its handlers, its
callbacks) may read and write only `/profile/<name>/` (also `/profile/packages/<name>/`) and read
the library; anything else under `/profile` needs `/package grant <name> fs:read:<path>` or
`fs:write:<path>` (kept with the package, revoked with `/package revoke`). The player's own
scripts keep the whole Mudlet folder.

**Games' offers** (`Client.GUI` as GMCP JSON `{version, url}` or the raw `version\nurl` form) follow
`mudlet_push` (`/set` for every world, `/worldset` for one; the GUI's Security settings): never
(default: one notice per world, the offer dropped), ask (the prompt above, a refusal remembered
for that URL and version), automatic (installed under every check, no prompt). The same version
again does nothing.

### Mudlet's repository

`/mudletrepo` reads the index Mudlet's package manager reads
(`mudlet-package-repository/.../packages/mpkg.packages.json`), cached per world in
`<data>/packages/<world>/mpkg.packages.json` for a day (`/mudletrepo refresh` fetches it again;
offline, the cached copy is used). Files download from `.../raw/refs/heads/main/packages/<file>`,
icons from the repository root; each entry's page is `https://packages.mudlet.org/packages/<slug>`
(Mudlet's `packageWebsiteUrl` slug). Listings say the source is unsigned.

### Limits (owner ruling)

Mudlet UIs get their own caps, higher than a game package's, in `core.ScriptLimits` (`/set`,
`/worldset`, the GUI's Scripting preferences):

| Setting | Default | Counts |
|---|---|---|
| `mudlet_max_windows` | 1000 | labels, miniconsoles, gauges' labels, user windows, buffers, command lines, scroll boxes, text edits |
| `mudlet_max_nodes` | 5000 | the windows plus Geyser's objects that are not windows (containers, boxes) and toolbar buttons |
| `mudlet_ui_rate` | 20000 a second | changes to Mudlet windows |

A call over a limit fails with a Lua error naming it and the setting ("createLabel: this world has
1000 Mudlet windows (mudlet_max_windows); /worldset ev mudlet_max_windows=2000 to raise it");
`script_breach_max` hits within `script_breach_window` (3 in 60 s) turn the world's Mudlet scripts
off with a notice until `/lua_reload`. The rate default is 20000, not the 2000 first suggested: a
Geyser UI's start-up (Adjustable.Container and its labels) makes thousands of changes in one call,
and Mudlet's own spec files went over 2000. Popular UIs measured in the live check: EMCOChat 15-16
windows, GUIFlex 39, achaea-fancy-gui 36, ThresholdUI 3. The window default was raised from 500
to 1000 (owner ruling), and `mudlet_ui_rate` is not counted while a package installs, loads (its
scripts run) or runs its `sysLoadEvent`, at start or later: a package builds its whole UI then,
which is not the runaway the rate stops (the window and node caps still apply). Counting resumes
with a fresh second afterwards (`Layer.uiRateExempt`, limits.go).

### Not done

module sync and priorities; dependencies are shown, not installed;
sound triggers' sounds; button style sheets and icons; JS and TF `.wpk` entries; the mapper
(below). Until it exists, the map widget's placement calls (`createMapper`, `openMapWidget`,
`closeMapWidget`, `setMapWindowTitle`, so `Geyser.Mapper`) log once that the map's area stays
empty and return, so a UI with a map in one of its boxes (GUIFlex) still builds the rest of its
layout; the mapper's data calls still raise.

### The session functions

`getServerEncoding`, `getServerEncodingsList`, `setServerEncoding`, `feedTelnet`, `disconnect`,
`getCharacterName` and `getNetworkLatency` are thin wrappers over the session capability (03,
"Charset, offline feed, latency"). Differences from Mudlet: `setServerEncoding` does not write the
profile's `encoding` file (the charset a script sets is kept for the session's next connection;
the world's own setting is the persistent one); a nested `feedTelnet` is parsed where it is called
but its depth guard counts feeds, not packets; on a live connection a charset change made by a
handler applies from the next read the reader decodes (the reader runs ahead of the loop), while
fed data follows it line by line as Mudlet does; network latency is measured from a write to the
next read, without Mudlet's event-loop stall check. `feedTriggers` now transcodes into the server
encoding, decodes like game text (TBuffer's escape handling via `line.Decoder`) and leaves text
after its last newline waiting for the next feed; the main console keeps an open empty line after a
game line, as TBuffer does. Left: OSC 8 link settings (`config=`: styles, visibility, selection),
`loadReplay`, `getConfig`, `getConsoleBufferSize` (other groups).

## Compatibility suite

Mudlet's own specs (`src/mudlet-lua/tests` of the pinned release, unmodified, with their
`fixtures/`) run against the vendored library on our wrappers: `go test ./lang/lua/mudlet -run
TestSpecs -v`. A small busted-compatible runner (ours, `testdata/runner.lua`) drives them with
luassert 1.9.0 and say 1.4.1 (MIT, pinned in testdata). The runner plans each file into steps
(setup, each test, teardown) and the harness runs every step as its own call with a 30 s limit
(`MUDLET_SPEC_TIMEOUT`) and its own memory budget, so a hung test fails alone. Files run one at a
time (the heap budget is the process's). The spec file's chunk name is `/mudlet-lua/tests/<file>`,
so fixtures are read beside it. The harness runs in Mudlet's test mode, with a package manager that
consents to every install and without the UI change rate (its clock does not move).
`MUDLET_SPECS=UI,Geyser*` runs some files and compares only their lines. Each test's outcome is
recorded in `testdata/spec-results.txt`; any change fails until reviewed and re-recorded with
`-update`.

**Mudlet 5.1.2, after the spec-fix pass (2026-12-04, waypointmu v0.0.64): 7,682 tests in 108
files: 5,406 pass, 1,985 fail, 4 errors, 287 pending** (first 5.1.2 run, 2026-12-03: 3,063 pass,
4,377 fail, 5 errors, 233 pending). By area, as pass / fail (errors counted with fails) / pending:

| Area | First 5.1.2 run | Now | Pass rate (pass of pass + fail) |
|---|---|---|---|
| Phase 1 (core; DB moved here with luasql.sqlite3) | 1,338 / 1,528 / 8 | **2,700 / 151 / 27** | **94.7%** |
| Phase 2 (windows, consoles, wrapping, labels, Geyser) | 1,639 / 864 / 37 | **2,378 / 122 / 40** | **95.1%** |
| Packages | 60 / 404 / 8 | 181 / 271 / 20 | 40.0% |
| Not built (mapper, MXP, media, telnet internals, networking, Discord...) | 26 / 1,586 / 180 | 147 / 1,445 / 200 | |

No test that passed before this pass fails now (each merge was checked against the recorded
golden; two flaky heavy tests, GUIUtils' `closestColor` scan and TableUtils' 30,000-node
`deepcopy`, can time out or trip the heap budget on a loaded machine and are recorded as they ran).
The packages area is not claimed yet (Mudlet's bundled `:/packages`, module sync, install texts).

What was built for it (each Mudlet function a thin hook over a generic Client API, 16 §3):
`wpmu.session` (charsets with TBuffer's decoding rules, an offline feed through the real telnet
machine, disconnect, latency, the character name: getServerEncoding*, setServerEncoding,
feedTelnet, disconnect, getNetworkLatency, getCharacterName); `world.ScriptSettings` and
`wpmu.settings` (getConfig, setConfig over every 5.1.2 key); `head.InputLine` and `wpmu.input`
(the command-line functions, real in wpmu and the WaypointMU Client); the console buffer model
(Mudlet's wrapped view, line numbering, buffer size, timestamps, fonts by name); `pkg/itemtree`
and `wpmu.items` (perm* items, findItems, ancestors, scripts, keys, toolbars and buttons,
saveProfile); colour and AND/multi-line conditions in `trigger` (tempColorTrigger,
tempAnsiColorTrigger, tempComplexRegexTrigger) and `trigger.Stats`/`wpmu.stats()`
(getProfileStats); `fetch.Gate` and `wpmu.http` (getHTTP, downloadFile and the other verbs);
`store.Conn` and `wpmu.db` (luasql.sqlite3, on which Mudlet's DB.lua runs: DB 415 of 417);
`vfs.ExtractZip` (unzipAsync, the `zip` global); `ui/img` (image and movie sizes); Lua 5.1's
pattern matcher (`%f` frontier, unclosed captures) and the gopher-lua fork's compiler and VM fixes
(and/or into a local; upvalues on a caught error).

Per file (claimed areas): the first 5.1.2 run, then now; files under 95% are explained after the
tables.

Phase 1:

| Spec | Before (pass / fail / pending) | Now (pass / fail / pending) | Pass rate |
|---|---|---|---|
| AFreshProfile | 0 / 1 / 0 | 1 / 0 / 0 | 100% |
| Alias | 34 / 48 / 0 | 77 / 5 / 0 | 94% |
| CursorShapes | 4 / 1 / 0 | 5 / 0 / 0 | 100% |
| DB | 100 / 317 / 0 | 415 / 2 / 0 | 100% |
| DateTime | 45 / 0 / 0 | 45 / 0 / 0 | 100% |
| DebugTools | 19 / 4 / 0 | 20 / 3 / 0 | 87% |
| EnableDisableByName | 0 / 6 / 0 | 6 / 0 / 0 | 100% |
| GMCP | 25 / 4 / 0 | 29 / 0 / 0 | 100% |
| GUIUtils | 329 / 41 / 0 | 361 / 9 / 0 | 98% |
| HostApi | 7 / 7 / 0 | 12 / 2 / 0 | 86% |
| IDManager | 127 / 5 / 0 | 132 / 0 / 0 | 100% |
| InsertTextNewline | 8 / 2 / 0 | 10 / 0 / 0 | 100% |
| LuaApiContracts | 65 / 109 / 0 | 164 / 10 / 0 | 94% |
| LuaGlobal | 11 / 22 / 2 | 33 / 0 / 2 | 100% |
| Miscallaneous | 14 / 223 / 3 | 212 / 24 / 4 | 90% |
| MudletBusted | 11 / 9 / 0 | 19 / 1 / 0 | 95% |
| MudletObjectsApi | 14 / 46 / 0 | 60 / 0 / 0 | 100% |
| Other | 161 / 204 / 1 | 354 / 15 / 1 | 96% |
| Regex | 41 / 10 / 0 | 50 / 1 / 0 | 98% |
| ServerEncoding | 0 / 19 / 0 | 19 / 0 / 0 | 100% |
| StringUtils | 101 / 8 / 0 | 104 / 5 / 0 | 95% |
| TBufferEncoding | 0 / 110 / 1 | 105 / 5 / 1 | 95% |
| TableUtils | 138 / 3 / 0 | 141 / 0 / 0 | 100% |
| TempItemOrder | 2 / 0 / 0 | 2 / 0 / 0 | 100% |
| TriggerFlood | 0 / 19 / 0 | 1 / 0 / 18 | 100% |
| Trigger | 82 / 310 / 1 | 323 / 69 / 1 | 82% |
| **total** | 1338 / 1528 / 8 | **2700 / 151 / 27** | **94.7%** |

Phase 2:

| Spec | Before (pass / fail / pending) | Now (pass / fail / pending) | Pass rate |
|---|---|---|---|
| CommandLine | 0 / 37 / 0 | 36 / 1 / 0 | 97% |
| ConsoleClearByName | 2 / 17 / 0 | 19 / 0 / 0 | 100% |
| ConsoleClipboardByName | 1 / 43 / 0 | 42 / 2 / 0 | 95% |
| ConsoleCursorByName | 6 / 18 / 0 | 23 / 1 / 0 | 96% |
| ConsoleCursorPastLineEnd | 0 / 5 / 0 | 5 / 0 / 0 | 100% |
| ConsoleEdges | 19 / 16 / 0 | 33 / 2 / 0 | 94% |
| ConsoleFontsByName | 8 / 21 / 0 | 26 / 3 / 0 | 90% |
| ConsoleLinksByName | 12 / 41 / 0 | 29 / 24 / 0 | 55% |
| ConsoleScrollByName | 9 / 18 / 0 | 27 / 0 / 0 | 100% |
| ConsoleSelectionByName | 21 / 1 / 0 | 22 / 0 / 0 | 100% |
| ConsoleWrapByName | 4 / 28 / 0 | 29 / 3 / 0 | 91% |
| ConsoleWrap | 5 / 36 / 0 | 40 / 1 / 0 | 98% |
| EmptyBufferOps | 3 / 35 / 0 | 38 / 0 / 0 | 100% |
| GeyserAdjustableContainer | 233 / 8 / 0 | 238 / 3 / 0 | 99% |
| GeyserButton | 31 / 0 / 0 | 31 / 0 / 0 | 100% |
| GeyserColor | 29 / 0 / 0 | 29 / 0 / 0 | 100% |
| GeyserCommandLine | 14 / 9 / 2 | 23 / 0 / 2 | 100% |
| GeyserContainer | 123 / 4 / 7 | 124 / 2 / 8 | 98% |
| GeyserGauge | 61 / 29 / 0 | 90 / 0 / 0 | 100% |
| GeyserHBox | 26 / 2 / 0 | 27 / 1 / 0 | 96% |
| GeyserLabel | 308 / 33 / 6 | 341 / 0 / 6 | 100% |
| GeyserMiniConsole | 68 / 11 / 1 | 78 / 1 / 1 | 99% |
| GeyserScrollBox | 27 / 1 / 2 | 28 / 0 / 2 | 100% |
| GeyserStyleSheet | 28 / 0 / 0 | 28 / 0 / 0 | 100% |
| GeyserTextEdit | 21 / 0 / 1 | 21 / 0 / 1 | 100% |
| GeyserUserWindow | 52 / 5 / 2 | 57 / 0 / 2 | 100% |
| GeyserVBox | 23 / 1 / 0 | 23 / 1 / 0 | 96% |
| GeyserWindow | 20 / 0 / 0 | 20 / 0 / 0 | 100% |
| MainConsoleEcho | 5 / 4 / 0 | 9 / 0 / 0 | 100% |
| MoveCursorPastEnd | 4 / 6 / 0 | 10 / 0 / 0 | 100% |
| ParentWindowChildren | 19 / 5 / 0 | 23 / 1 / 0 | 96% |
| ReversedSelection | 2 / 2 / 0 | 4 / 0 / 0 | 100% |
| ServerWrap | 0 / 28 / 0 | 9 / 19 / 0 | 32% |
| SubConsoleEcho | 24 / 1 / 0 | 25 / 0 / 0 | 100% |
| SubConsoleGeometry | 6 / 2 / 0 | 8 / 0 / 0 | 100% |
| TBufferOSC | 4 / 72 / 0 | 65 / 11 / 0 | 86% |
| TextEditSelection | 13 / 2 / 0 | 15 / 0 / 0 | 100% |
| TextEdit | 32 / 3 / 0 | 35 / 0 / 0 | 100% |
| UI | 361 / 301 / 16 | 622 / 38 / 18 | 94% |
| WindowGeometry | 7 / 3 / 0 | 8 / 2 / 0 | 80% |
| WindowSize | 1 / 4 / 0 | 2 / 3 / 0 | 40% |
| WindowVisible | 4 / 8 / 0 | 9 / 3 / 0 | 75% |
| WrapIndentBounds | 1 / 3 / 0 | 4 / 0 / 0 | 100% |
| WrapWidth | 2 / 1 / 0 | 3 / 0 / 0 | 100% |
| **total** | 1639 / 864 / 37 | **2378 / 122 / 40** | **95.1%** |

Packages:

| Spec | Before (pass / fail / pending) | Now (pass / fail / pending) | Pass rate |
|---|---|---|---|
| Actions | 1 / 10 / 0 | 11 / 0 / 0 | 100% |
| AddonCommand | 37 / 10 / 0 | 37 / 10 / 0 | 79% |
| KeyBinds | 7 / 30 / 0 | 37 / 0 / 0 | 100% |
| Package | 15 / 337 / 8 | 91 / 261 / 8 | 26% |
| TreeIndex | 0 / 12 / 0 | 0 / 0 / 12 | 0% |
| TreeLinkage | 0 / 5 / 0 | 5 / 0 / 0 | 100% |
| **total** | 60 / 404 / 8 | **181 / 271 / 20** | **40.0%** |

**Files under 95% in the claimed areas, and why:**

- Trigger 323 / 69: 14 need `newproxy` or `setfenv` (sandbox), about 20 are line-count details of
  `deleteLine`/`wrapLine` inside nested passes, the lazy capture-globals metatables (5), the
  PCRE2_NOTEMPTY_ATSTART retry after an empty match (1), UTF-16 columns of emoji in regex
  captures, 2 cost specs that read `os.clock()` (the harness clock stands still), the
  `rootFilterEpoch` statistic, and package fixtures that need Mudlet's bundled packages.
- Alias 77 / 5, LuaApiContracts 164 / 10, HostApi 12 / 2, Miscallaneous 212 / 24: mapper calls
  (addAreaName, room getters), a second profile or Mudlet's application folder (sandbox),
  `debug.getregistry` (sandbox), IRC, `getTimestamp` busy-waiting on the wall clock, the HTML log's
  colour details.
- DebugTools 20 / 3: the specs expect busted's own `core.lua` stack frames.
- ConsoleLinksByName 29 / 24: the link-release checks use `debug.getregistry` and weak tables
  (sandbox; gopher-lua has no weak tables).
- ServerWrap 9 / 19: server-side wrapping through NAWS and the head's width; the console model
  wraps at the width the Lua API was given, the head at its own (multi-head design).
- ConsoleWrapByName 29 / 3, ConsoleFontsByName 26 / 3, ConsoleEdges 33 / 2: console size events on
  timestamp changes and font sizes from a user window's sheet (head-side), `getMainConsoleWidth`
  under `setWindowWrap` (the head sets the width).
- TBufferOSC 65 / 11: OSC 8 link settings (styles, concealed links, reveal) not built.
- UI 622 / 38: map widget and `createMapper` (mapper), getTextFormat underline styles and
  copy2decho alpha, command-line colours and menus, `debug.getregistry` checks (6).
- WindowSize 2 / 3, WindowGeometry 8 / 2, WindowVisible 9 / 3: `setMainWindowSize` does nothing
  (the terminal or the OS window decides; several heads), MXP frames, one window per name.

**Deliberate differences from Mudlet** (each is the reason some tests in the claimed areas fail; the
prose of the sections above has the detail):

Security rules (never relaxed):

- Files are sandboxed: a world sees only its own `/profile` (and the read-only library). Specs that
  write a second profile's folder, read Mudlet's application folder, `profile.ini` or history
  files, unzip into a sibling profile, or need the bundled game catalogue cannot pass (Misc about
  10, Other 2). `getMudletHomeDir()` is `/profile` (MudletBusted 1). `io.stdout` is absent.
- `debug.getregistry`, `debug.sethook` and the reflection calls stay off unless the player turns
  on "Allow Lua debug and reflection functions" (`lua_debug_reflection`, off by default); gopher-lua
  has no weak tables. The link-release checks of ConsoleLinksByName (about 20) and UI (6), one
  LuaApiContracts test. `newproxy` and `setfenv` on a thread are refused (Trigger 14, Other 2).
- `openUrl`/`openWebPage` never open anything; MXP links never run scripts.
- HTTP: https only unless the world allows http; packages need a `net:<host>` grant (asked once
  per host); bodies capped at 16 MiB; cookies per script owner in memory.
- luasql: paths only inside the Mudlet area, `ATTACH` of files and extension loading refused for
  every store connection.
- Items a package creates belong to that package and are never saved into the profile.
- `setServerEncoding` does not write the profile's `encoding` file (the session keeps the choice).

The multi-head design:

- `setMainWindowSize` does nothing (the terminal or the OS window decides; a session can have
  several heads): WindowSize 3, GeyserAdjustableContainer 3, WindowGeometry 1.
- `getMainConsoleWidth` does not follow `setWindowWrap` (the head sets the width).
- The console model keeps Mudlet's wrapped view for the Lua API while every head wraps the logical
  lines at its own width.
- Text metrics are the cell size (Qt's font metrics are unknown to the engine): UI 2.
- One window per name across kinds (Mudlet lets a scroll box, text edit and command line share
  one): UI 2, WindowVisible 1.
- `setFont` accepts only the bundled families (installed fonts are known to the heads only).

gopher-lua and Lua environment limits:

- `pairs` order differs, so ties in `closestColor` pick another equally close name (GUIUtils 4).
- Columns count UTF-16 units at the Lua boundary (as Mudlet), graphemes approximated per character.
- `#` on a table constructor with explicit numeric keys (`{"a","b",[7]=x}`) counts the hole
  (DB 2); a fork change, not done.
- DebugTools 3 expect busted's own `core.lua` frames.

Not built yet (not counted against the claimed areas): the mapper (map widget, `createMapper`,
area and room data), MXP frames, IRC, OSC 8 link settings (TBufferOSC, TBufferEncoding 2),
`prescanWorkers` (TriggerFlood pending), PCRE2_NOTEMPTY_ATSTART retry (Trigger 1), the
lazy-capture-globals metatables (Trigger 5).

History: Against 4.22: every test that passed at 4.22 and still exists in 5.1.2's files passes (442 of 462;
the other 20 were renamed or rewritten upstream: GUIUtils 1, Other 13, TextEdit 6). The first,
untouched 5.1.2 trial (16, 1.4) had 2,167 / 3,796 / 303 with two files hanging and five aborting
whole; the fixes that took it here: the runaway-recursion panic (Alias, Trigger), per-test calls
(the heap-limit aborts of GUIUtils and TableUtils were the whole file measured as one call),
`getLines` over the int range (ConsoleEdges ran the process out of memory), the 12 functions
Mudlet's 5.1.2 Geyser needs (Adjustable.Container 0 to 233), addon commands, test mode, the package
manager in the harness, Lua 5.1's error positions.

## The mapper (design; not implemented)

Mudlet's mapper is about 150 C++ functions (`TLuaInterpreterMapper.cpp`) over a room/area model
(TRoomDB, TRoom, TArea), a path finder (Boost A* with weights and locks), the 2D map widget and the
map file. Its Lua side (Mudlet's `Mapper` script support, the generic mapper package) runs
unmodified on top, as Geyser does.

### Model (Go, engine side: a new `mapper` package, loop-owned)

- `Room`: id (int), area, name, x/y/z, environment, weight, locked, symbol and its colour, exits
  (the 12 directions: n ne e se s sw w nw up down in out, to a room id or -1), special exits
  (command -> room, each with its own lock and weight), stubs, exit locks, exit weights, door
  states per direction (0-3), user data (string -> string), highlight (colours, radius), hash
  (`setRoomIDbyHash`).
- `Area`: id, name, user data, z-levels, a bounding box kept up to date, the custom exit lines and
  labels (map labels: text or image, position, size, colours, on top or below).
- `Map`: rooms by id, areas by id and by name, environments -> colours (`setCustomEnvColor`), the
  player's room (`centerview`), map user data, the next free id.
- Persistence: our own JSON (gzip) in the world's `/profile/map/` through vfs, written on
  `saveMap` and on a change after a quiet period; `loadMap` reads it or, best effort, Mudlet's
  binary `.dat` (QDataStream v20+; a reader is a contained task) and its JSON export
  (`exportJsonMap`/`importJsonMap`, Mudlet 4.15+), which is the safe interchange format.

### Paths and walking

- `getPath(from, to)` runs Dijkstra (A* with the grid distance as heuristic when coordinates are
  real) over exits and special exits, skipping locked rooms and locked exits, cost = the exit's
  weight or the target room's weight. It fills the globals Mudlet fills: `speedWalkDir`,
  `speedWalkPath`, `speedWalkWeight`, and returns true/false plus the cost.
- `speedwalk(dirs, backwards, delay, show)` is Mudlet's Lua (it sends through `send`); the C++
  `gotoRoom(id)` computes the path then raises `doSpeedWalk` as Mudlet does, so a package's own
  walker (the generic mapper's) takes over. `getPathWithTags`/`centerview` likewise.

### Events

`sysMapDownloadEvent`, `mapOpenEvent`, `sysManualLocationSetEvent` (set by clicking a room),
`sysMapAreaChanged`, `sysMapWindowMousePressEvent`, `sysUserWindowResizeEvent` for a docked map,
plus the map widget's custom menu entries (`addMapMenu`, `addMapEvent`) raised as the events they
name.

### The map widget

A `map` node (the catalogue already has it: `rooms`, `links`, `here`, `zoom`) fed from the model
for the area around the player: rooms as {id, x, y, z, symbol, colour, env}, links per exit with
door and lock state, labels, the current room. The engine sends only the visible z-level of the
current area (bounded, so a 20,000-room map never travels whole); a pan or zoom from a head asks
for another window of it.

| | WaypointMU Client | wpmu |
|---|---|---|
| rooms | squares in the environment colour, symbols, highlights | one cell per room, the symbol or `·`, the environment colour; the player's room reversed |
| exits | lines, doors, stubs, custom lines | box drawing between rooms two cells apart (`─ │ ╱ ╲`), `+` for doors, `↑↓` marks for up/down |
| labels | text and images | text labels; image labels as their name |
| interaction | click to select or walk, menus, zoom, drag | arrow keys pan, Enter on a room raises `sysManualLocationSetEvent`, `+`/`-` zoom by cell spacing |

`createMapper`/`openMapWidget`/`Geyser.Mapper` place it: in the main layer at the given px, or in
its own docked window.

### Order of work

1. The model, persistence and the getters/setters (roughly 120 of the ~150 functions are plain
   reads and writes); the Mapper spec's 22 cases mostly test these.
2. `getPath`, `gotoRoom`, locks and weights.
3. The map node and both renderers.
4. Mudlet `.dat` import.

## Inventory

<!-- inventory:begin -->
663 functions: 134 phase 1, 194 phase 2, 53 with packages, 255 later, 27 never.

| Function | Mudlet source | Status | Client API it maps to |
|---|---|---|---|
| `addFileWatch` | core | phase 1 | sandboxed paths (vfs) looked at every 250 ms on lua.World.Schedule; sysPathChanged (filewatch.go) |
| `addWordToDictionary` | core | phase 1 | user dictionary in /profile/profile.dic (vfs); no system dictionary: Mudlet's no-dictionary answer (dictionary.go) |
| `alert` | core | phase 1 | arguments checked; no attention hook yet (misc.go) |
| `announce` | core | phase 1 | arguments checked; no screen-reader hook yet (misc.go) |
| `appendBuffer` | UI | phase 1 | console clipboard -> Host.Echo |
| `appendLog` | core | phase 1 | main console lines appended to /profile/log/<time>.txt\|.html through the world's vfs.FS (logging.go) |
| `clearProfileInformation` | core | phase 1 | /profile/description in the world's vfs folder; this world only (profile.go) |
| `copy` | UI | phase 1 | console clipboard |
| `createStopWatch` | MudletObjects | phase 1 | runtime clock (core.Clock) |
| `customHTTP` | Networking | phase 1 | lua.Runtime.HTTP -> HTTPHost (fetch.Gate: net:<host> asked once per host, https/world http rule, size cap); sysCustomHttpDone/Error raised after |
| `cut` | core | phase 1 | console clipboard: copy, then the selection removed |
| `debugc` | core | phase 1 | lua.Output.Log |
| `deleteHTTP` | Networking | phase 1 | lua.Runtime.HTTP -> HTTPHost (fetch.Gate: net:<host> asked once per host, https/world http rule, size cap); sysDeleteHttpDone/Error raised after |
| `deleteLine` | UI | phase 1 | LineEdit.Gag -> trigger.Cursor.Gag |
| `deleteMap` | Mapper | phase 1 | the always-empty map: true, as Mudlet answers for a profile with no map data (misc.go) |
| `deleteStopWatch` | MudletObjects | phase 1 | core.Clock |
| `denyCurrentSend` | core | phase 1 | sysDataSendRequest around every layer send, then lua.World.Send (sendreq.go) |
| `deselect` | UI | phase 1 | console selection |
| `disableAlias` | MudletObjects | phase 1 | same |
| `disableTimer` | MudletObjects | phase 1 | Schedule / cancel |
| `disableTrigger` | MudletObjects | phase 1 | same (temp items by id) |
| `downloadFile` | Networking | phase 1 | lua.Runtime.HTTP (fetch.Gate) into a /profile path (vfs, folder rule); a local file is copied through the sandbox; sysDownloadDone/Error, sysDownloadFileProgress |
| `echo` | core | phase 1 | Host.Echo (lua.Output) via the main console model; during a line, lua.LineEdit |
| `enableAlias` | MudletObjects | phase 1 | same |
| `enableTimer` | MudletObjects | phase 1 | Schedule / cancel |
| `enableTrigger` | MudletObjects | phase 1 | same (temp items by id) |
| `errorc` | core | phase 1 | lua.Output.Log |
| `exists` | MudletObjects | phase 1 | temp trigger/alias/timer tables |
| `expandAlias` | core | phase 1 | Mudlet aliases, else lua.World.Send |
| `feedTriggers` | core | phase 1 | net.Charset encode/decode (session charset), line.Decoder (ANSI), the Lua stage's line path, then Host.Echo |
| `getBgColor` | UI | phase 1 | console cell format (palette -> RGB) |
| `getColumnNumber` | UI | phase 1 | console cursor |
| `getCommandSeparator` | core | phase 1 | world setting mudlet_command_separator (lua.SettingsHost), default ;; (expandAlias and typed lines split on it) |
| `getConfig` | core | phase 1 | world settings (lua.SettingsHost, wpmu.settings): scriptvar_mudlet_<key>; showSentText is %kecho (config.go) |
| `getCurrentLine` | UI | phase 1 | console line text |
| `getDictionaryWordList` | core | phase 1 | user dictionary in /profile/profile.dic (vfs); no system dictionary: Mudlet's no-dictionary answer (dictionary.go) |
| `getEpoch` | core | phase 1 | core.Clock |
| `getFgColor` | UI | phase 1 | console cell format (palette -> RGB) |
| `getHTTP` | Networking | phase 1 | lua.Runtime.HTTP -> HTTPHost (fetch.Gate: net:<host> asked once per host, https/world http rule, size cap); sysGetHttpDone/Error raised after |
| `getLastLineNumber` | UI | phase 1 | console buffer |
| `getLineCount` | UI | phase 1 | console buffer |
| `getLineNumber` | UI | phase 1 | console cursor |
| `getLines` | UI | phase 1 | console buffer (last BufferLines lines) |
| `getMainWindowSize` | UI | phase 1 | Options.WindowSize: cells x cell size (8 x 16 when unknown) |
| `getMapBackgroundColor` | core | phase 1 | mapper settings of a profile with no map (mapempty.go; the mapper is not built) |
| `getMapInfo` | Mapper | phase 1 | answers for a profile with no map (mapempty.go; the mapper is not built) |
| `getMapRoomExitsColor` | core | phase 1 | mapper settings of a profile with no map (mapempty.go; the mapper is not built) |
| `getMudletHomeDir` | core | phase 1 | "/profile": the world's vfs.FS (Options.Home) |
| `getMudletInfo` | core | phase 1 | the encodings on the main console, as Mudlet (misc.go) |
| `getMudletVersion` | core | phase 1 | the pinned Mudlet release (4.22.0) |
| `getOS` | core | phase 1 | runtime.GOOS |
| `getPlayerRoom` | Mapper | phase 1 | answers for a profile with no map (mapempty.go; the mapper is not built) |
| `getProcessID` | core | phase 1 | os.Getpid (misc.go) |
| `getProfileInformation` | core | phase 1 | /profile/description in the world's vfs folder; this world only (profile.go) |
| `getProfileName` | core | phase 1 | world name |
| `getProfiles` | MudletObjects | phase 1 | /profile/description in the world's vfs folder; this world only (profile.go) |
| `getRooms` | Mapper | phase 1 | answers for a profile with no map (mapempty.go; the mapper is not built) |
| `getSelection` | UI | phase 1 | console selection |
| `getStopWatchTime` | MudletObjects | phase 1 | core.Clock |
| `getSubsystemMemoryStats` | MudletObjects | phase 1 | not registered, as in a Mudlet build without USE_MEMORY_TRACKING |
| `getTime` | core | phase 1 | core.Clock |
| `getWindowsCodepage` | core | phase 1 | Mudlet's non-Windows answer (misc.go) |
| `holdingModifiers` | core | phase 1 | no keyboard state in the engine: no modifier held (misc.go) |
| `insertText` | UI | phase 1 | main console model; shown through Host.Echo / LineEdit |
| `invokeFileDialog` | MudletObjects | phase 1 | no dialog (paths stay in the sandbox): "" as for a cancelled one (misc.go) |
| `isActive` | MudletObjects | phase 1 | temp trigger/alias/timer tables |
| `isPrompt` | MudletObjects | phase 1 | trigger.Prompt dispatch (proto.Line.Prompt) |
| `killAlias` | MudletObjects | phase 1 | same |
| `killTimer` | MudletObjects | phase 1 | cancel from Schedule |
| `killTrigger` | MudletObjects | phase 1 | same |
| `loadRawFile` | core | phase 1 | session.CheckReplay/ReadReplayChunk, records fed through lua.SessionHost.Feed on lua.World.Schedule (replay.go) |
| `loadReplay` | core | phase 1 | session.CheckReplay/ReadReplayChunk, records fed through lua.SessionHost.Feed on lua.World.Schedule (replay.go) |
| `moveCursor` | UI | phase 1 | console cursor |
| `moveCursorEnd` | UI | phase 1 | console cursor |
| `openUrl` | Networking | phase 1 | never opens anything (security): false (misc.go) |
| `openWebPage` | core | phase 1 | never opens anything (security): false (misc.go) |
| `paste` | UI | phase 1 | console clipboard |
| `postHTTP` | Networking | phase 1 | lua.Runtime.HTTP -> HTTPHost (fetch.Gate: net:<host> asked once per host, https/world http rule, size cap); sysPostHttpDone/Error raised after |
| `pumpEvents` | core | phase 1 | Mudlet's test mode only, as in Mudlet: Options.TestMode and Options.Pump (testmode.go) |
| `putHTTP` | Networking | phase 1 | lua.Runtime.HTTP -> HTTPHost (fetch.Gate: net:<host> asked once per host, https/world http rule, size cap); sysPutHttpDone/Error raised after |
| `raiseEvent` | MudletObjects | phase 1 | event dispatch in the world's state (event.Bus later, for other languages) |
| `raiseGlobalEvent` | MudletObjects | phase 1 | lua.GlobalEventHost: the client fires lua.GlobalEventName on the other worlds' runtimes (misc.go) |
| `rearmLazyGlobals` | core | phase 1 | Mudlet's test mode only, as in Mudlet: Options.TestMode and Options.Pump (testmode.go) |
| `registerAnonymousEventHandler` | core | phase 1 | C-level handler table; Mudlet's Other.lua keeps the Lua handler lists |
| `remainingTime` | MudletObjects | phase 1 | runtime clock (core.Clock) |
| `removeFileWatch` | core | phase 1 | sandboxed paths (vfs) looked at every 250 ms on lua.World.Schedule; sysPathChanged (filewatch.go) |
| `removeWordFromDictionary` | core | phase 1 | user dictionary in /profile/profile.dic (vfs); no system dictionary: Mudlet's no-dictionary answer (dictionary.go) |
| `replace` | UI | phase 1 | LineEdit.Spans -> SpanCursor.SetSpans (trigger.Cursor.Replace for text-only heads) |
| `resetFormat` | UI | phase 1 | console format |
| `resetProfileIcon` | MudletObjects | phase 1 | /profile/profileicon in the world's vfs folder (misc.go) |
| `resetStopWatch` | MudletObjects | phase 1 | core.Clock |
| `selectCaptureGroup` | UI | phase 1 | console selection from the last match's group positions |
| `selectCurrentLine` | UI | phase 1 | console selection |
| `selectSection` | UI | phase 1 | console selection |
| `selectString` | UI | phase 1 | console selection on the line being dispatched (trigger.Context Cursor) |
| `send` | core | phase 1 | lua.World.Send (session send, bypasses aliases); echo by showSentText on the main console, sysDataSendRequest (sendreq.go) |
| `sendCmdLine` | core | phase 1 | head.InputLine (lua.InputHost; wpmu.input): sets the main command line (cmdline.go) |
| `sendGMCP` | Networking | phase 1 | lua.Host GMCPSender.SendGMCP (session GMCP out) |
| `setBgColor` | UI | phase 1 | proto.Span Bg on the console model -> LineEdit.Spans / Host.Echo |
| `setBold` | UI | phase 1 | proto.Span B |
| `setConfig` | core | phase 1 | world settings (lua.SettingsHost, wpmu.settings): scriptvar_mudlet_<key>; showSentText is %kecho (config.go) |
| `setFgColor` | UI | phase 1 | proto.Span Fg on the console model -> LineEdit.Spans / Host.Echo |
| `setItalics` | UI | phase 1 | proto.Span I |
| `setMapBackgroundColor` | core | phase 1 | mapper settings of a profile with no map (mapempty.go; the mapper is not built) |
| `setMapRoomExitsColor` | core | phase 1 | mapper settings of a profile with no map (mapempty.go; the mapper is not built) |
| `setMergeTables` | core | phase 1 | gmcp merge keys (gmcp.State's Mudlet merge rule) |
| `setOverline` | UI | phase 1 | console format (no span flag: not shown) |
| `setProfileIcon` | MudletObjects | phase 1 | /profile/profileicon in the world's vfs folder, the source read through the sandbox (misc.go) |
| `setProfileInformation` | core | phase 1 | /profile/description in the world's vfs folder; this world only (profile.go) |
| `setReverse` | UI | phase 1 | proto.Span Rev |
| `setStrikeOut` | UI | phase 1 | proto.Span St |
| `setUnderline` | UI | phase 1 | proto.Span U |
| `showHandlerError` | core | phase 1 | lua.Output.Log |
| `showNotification` | core | phase 1 | lua.Output.Notify (misc.go) |
| `showUnzipProgress` | core | phase 1 | Mudlet's "removed command" answer (misc.go) |
| `spellCheckWord` | core | phase 1 | user dictionary in /profile/profile.dic (vfs); no system dictionary: Mudlet's no-dictionary answer (dictionary.go) |
| `spellSuggestWord` | core | phase 1 | user dictionary in /profile/profile.dic (vfs); no system dictionary: Mudlet's no-dictionary answer (dictionary.go) |
| `startLogging` | core | phase 1 | main console lines appended to /profile/log/<time>.txt\|.html through the world's vfs.FS (logging.go) |
| `startStopWatch` | MudletObjects | phase 1 | core.Clock |
| `stopStopWatch` | MudletObjects | phase 1 | core.Clock |
| `tempAlias` | MudletObjects | phase 1 | Lua stage at the send boundary (trigger.Registry.AtSend -> lua.Extension.Input) |
| `tempAnsiColorTrigger` | MudletObjects | phase 1 | trigger.ColorCond (colour runs by appearance) on the layer's trigger items |
| `tempBeginOfLineTrigger` | MudletObjects | phase 1 | same |
| `tempColorTrigger` | MudletObjects | phase 1 | trigger.ColorCond (colour runs by appearance) on the layer's trigger items |
| `tempComplexRegexTrigger` | MudletObjects | phase 1 | trigger.And (multi-condition), trigger.FireLength, trigger.ColorCond on the layer's trigger items |
| `tempExactMatchTrigger` | MudletObjects | phase 1 | same |
| `tempLineTrigger` | MudletObjects | phase 1 | same |
| `tempPromptTrigger` | MudletObjects | phase 1 | same (proto.Line.Prompt) |
| `tempRegexTrigger` | MudletObjects | phase 1 | same, PCRE (gtfparser/pcre) |
| `tempTimer` | MudletObjects | phase 1 | lua.World.Schedule (core.Loop.After) |
| `tempTrigger` | MudletObjects | phase 1 | Mudlet temp trigger list in the Lua stage (trigger.Registry Lua Matcher) |
| `unzipAsync` | core | phase 1 | vfs.ExtractZip (sysUnzipDone/sysUnzipError raised after the call) |
| `wait` | core | phase 1 | suspends the script's coroutine; a loop timer resumes it (lua.Runtime.Suspend; misc.go); test mode: advances the test clock (Options.Pump) |
| `waitForEvent` | core | phase 1 | test mode as in Mudlet (Options.Pump); outside it suspends the script until the event or the timeout, an extension (testmode.go) |
| `addCmdLineBlacklist` | core | phase 2 | head.Completions of the input line (wpmu.input.block) |
| `addCmdLineSuggestion` | MudletObjects | phase 2 | head.Completions of the input line (wpmu.input.suggest) |
| `addCommand` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `addCommandLineMenuEvent` | UI | phase 2 | command line context menu items (winState.cmdMenu, cmdline.go) |
| `addMouseEvent` | UI | phase 2 | per-world mouse event table (context menus: front ends) |
| `appendCmdLine` | MudletObjects | phase 2 | head.InputLine (lua.InputHost; wpmu.input), named lines: cmdline nodes (cmdline.go) |
| `calcFontSize` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `clearCmdLine` | MudletObjects | phase 2 | head.InputLine (lua.InputHost; wpmu.input), named lines: cmdline nodes (cmdline.go) |
| `clearCmdLineBlacklist` | core | phase 2 | head.Completions of the input line (wpmu.input.clearBlocks) |
| `clearCmdLineSuggestions` | MudletObjects | phase 2 | head.Completions of the input line (wpmu.input.clearSuggestions) |
| `clearTextEdit` | UI | phase 2 | editor node (text edit model) |
| `clearUserWindow` | UI | phase 2 | ui/wm window mudlet:<name> (dock or float) with a console node |
| `clearVisitedLinks` | UI | phase 2 | label node props: ui/qss style subset, runs, tip |
| `clearWindow` | UI | phase 2 | window console model -> console node (lines as runs) |
| `closeUserWindow` | core | phase 2 | ui/wm window mudlet:<name> (dock or float) with a console node |
| `createBuffer` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `createCommandLine` | UI | phase 2 | cmdline node; submit -> Layer.UIEvent (action or Send) |
| `createLabel` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `createMiniConsole` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `createScrollBox` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `createTextEdit` | UI | phase 2 | editor node (text edit model) |
| `deleteCommandLine` | UI | phase 2 | cmdline node; submit -> Layer.UIEvent (action or Send) |
| `deleteLabel` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `deleteMiniConsole` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `deleteScrollBox` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `deleteTextEdit` | UI | phase 2 | editor node (text edit model) |
| `disableClickthrough` | UI | phase 2 | label node props: ui/qss style subset, runs, tip |
| `disableCommand` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `disableCommandLine` | UI | phase 2 | cmdline node, or a mini console's own command line (cmdline.go) |
| `disableHorizontalScrollBar` | UI | phase 2 | window console model -> console node (lines as runs) |
| `disableScrollBar` | UI | phase 2 | window console model -> console node (lines as runs) |
| `disableScrolling` | UI | phase 2 | window console model -> console node (lines as runs) |
| `disableTimeStamps` | UI | phase 2 | window console model -> console node (lines as runs) |
| `disconnect` | Networking | phase 2 | lua.SessionHost.Disconnect (session.Session.Disconnect) |
| `echoLink` | UI | phase 2 | Span.Link mudlet:<n> -> Layer.ActivateLink |
| `echoPopup` | UI | phase 2 | Span.Link mudlet:<n> -> Layer.ActivateLink |
| `echoUserWindow` | UI | phase 2 | ui/wm window mudlet:<name> (dock or float) with a console node |
| `enableClickthrough` | UI | phase 2 | label node props: ui/qss style subset, runs, tip |
| `enableCommand` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `enableCommandLine` | UI | phase 2 | cmdline node, or a mini console's own command line (cmdline.go) |
| `enableHorizontalScrollBar` | UI | phase 2 | window console model -> console node (lines as runs) |
| `enableScrollBar` | UI | phase 2 | window console model -> console node (lines as runs) |
| `enableScrolling` | UI | phase 2 | window console model -> console node (lines as runs) |
| `enableTimeStamps` | UI | phase 2 | window console model -> console node (lines as runs) |
| `feedTelnet` | core | phase 2 | lua.SessionHost.Feed (session.Session.Feed: net.Loopback through the line path), telnet.ParseCodes |
| `getAvailableFonts` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `getBackgroundColor` | UI | phase 2 | node style bg / image |
| `getBorderBottom` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `getBorderColor` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `getBorderLeft` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `getBorderRight` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `getBorderSizes` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `getBorderTop` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `getCharacterName` | core | phase 2 | lua.SessionHost.CharacterName (the world's character) |
| `getClipboardText` | UI | phase 2 | the system clipboard (Options.Clipboard: Wails in the GUI, the OS clipboard or OSC 52 in wpmu) |
| `getCmdLine` | MudletObjects | phase 2 | head.InputLine (lua.InputHost; wpmu.input), named lines: cmdline nodes (cmdline.go) |
| `getCmdLineStyleSheet` | UI | phase 2 | the Mudlet window model (windows.go) |
| `getColumnCount` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `getConsoleBufferSize` | MudletObjects | phase 2 | console model line limit and batch -> console node max |
| `getCustomEnvColorTable` | Mapper | phase 2 | the console palette's 16 ANSI colours as environments 257-272, a fresh profile's (envcolors.go); the mapper's own later |
| `getFont` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `getFontSize` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `getImageSize` | UI | phase 2 | ui/img Read over the file area and Options.Resources (":/") |
| `getLabelAccessibleName` | UI | phase 2 | element props label, role, live: what screen readers say (windows5.go) |
| `getLabelAccessibleRole` | UI | phase 2 | element props label, role, live: what screen readers say (windows5.go) |
| `getLabelLiveRegion` | UI | phase 2 | element props label, role, live: what screen readers say (windows5.go) |
| `getLabelSizeHint` | UI | phase 2 | ui/img document/image size, ui/qss margins; text by Options.FontMetrics |
| `getLabelStyleSheet` | UI | phase 2 | label node props: ui/qss style subset, runs, tip |
| `getLabelText` | UI | phase 2 | the Mudlet window model (windows.go) |
| `getLabelToolTip` | UI | phase 2 | the Mudlet window model (windows.go) |
| `getMainConsoleWidth` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `getMouseEvents` | UI | phase 2 | per-world mouse event table (context menus: front ends) |
| `getMousePosition` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `getNetworkLatency` | Networking | phase 2 | lua.SessionHost.Latency (net.Conn.Latency, session.Session.Latency) |
| `getProfileTabNumber` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `getRowCount` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `getSaveCommandHistory` | core | phase 2 | per command line flag in the layer; the commandLineHistorySaveSize setting |
| `getScroll` | UI | phase 2 | window console model -> console node (lines as runs) |
| `getScrollBarVisible` | UI | phase 2 | the Mudlet window model (windows.go) |
| `getServerEncoding` | core | phase 2 | lua.SessionHost.Charset (session.Session.Charset) |
| `getServerEncodingsList` | core | phase 2 | net.Charsets (session.Charsets) |
| `getTextEditText` | UI | phase 2 | editor node (text edit model) |
| `getTextFormat` | UI | phase 2 | window console model -> console node (lines as runs) |
| `getTimestamp` | core | phase 2 | console model line arrival times -> console node times |
| `getUserWindowSize` | UI | phase 2 | ui/wm window mudlet:<name> (dock or float) with a console node |
| `getUserWindowStyleSheet` | UI | phase 2 | the Mudlet window model (windows.go) |
| `getUserWindowTitle` | UI | phase 2 | the Mudlet window model (windows.go) |
| `getWindowGeometry` | UI | phase 2 | the Mudlet window model (windows.go) |
| `getWindowWrap` | UI | phase 2 | window console model -> console node (lines as runs) |
| `hasFocus` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `hideWindow` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `insertHTML` | core | phase 2 | the main console model: inserted at the cursor as text (Mudlet inserts it unparsed) |
| `insertLink` | UI | phase 2 | Span.Link mudlet:<n> -> Layer.ActivateLink |
| `insertPopup` | UI | phase 2 | Span.Link mudlet:<n> -> Layer.ActivateLink |
| `isAnsiBgColor` | UI | phase 2 | window console model -> console node (lines as runs) |
| `isAnsiFgColor` | UI | phase 2 | window console model -> console node (lines as runs) |
| `loadWindowLayout` | UI | phase 2 | user windows' places in <data>/mudlet/<world>/window-layout.json (layout.go) |
| `lowerWindow` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `moveWindow` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `openUserWindow` | UI | phase 2 | ui/wm window mudlet:<name> (dock or float) with a console node |
| `pasteWindow` | UI | phase 2 | window console model -> console node (lines as runs) |
| `pauseMovie` | UI | phase 2 | the label's movie (frames, speed, state; getProfileStats gifs); front ends play the GIF |
| `printCmdLine` | MudletObjects | phase 2 | head.InputLine (lua.InputHost; wpmu.input), named lines: cmdline nodes (cmdline.go) |
| `raiseWindow` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `removeCmdLineBlacklist` | core | phase 2 | head.Completions of the input line (wpmu.input.unblock) |
| `removeCmdLineSuggestion` | MudletObjects | phase 2 | head.Completions of the input line (wpmu.input.unsuggest) |
| `removeCommand` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `removeCommandLineMenuEvent` | UI | phase 2 | command line context menu items (winState.cmdMenu, cmdline.go) |
| `removeMouseEvent` | UI | phase 2 | per-world mouse event table (context menus: front ends) |
| `resetBackgroundImage` | UI | phase 2 | node style bg / image |
| `resetCmdLineAction` | UI | phase 2 | cmdline node; submit -> Layer.UIEvent (action or Send) |
| `resetLinkStyle` | UI | phase 2 | label node props: ui/qss style subset, runs, tip |
| `resetSvgRotation` | UI | phase 2 | label image props imgRotate, imgShear, imgTint: drawn by the GUI, ignored by terminals (windows5.go) |
| `resetSvgShear` | UI | phase 2 | label image props imgRotate, imgShear, imgTint: drawn by the GUI, ignored by terminals (windows5.go) |
| `resetSvgTint` | UI | phase 2 | label image props imgRotate, imgShear, imgTint: drawn by the GUI, ignored by terminals (windows5.go) |
| `resetSvgTransform` | UI | phase 2 | label image props imgRotate, imgShear, imgTint: drawn by the GUI, ignored by terminals (windows5.go) |
| `resizeWindow` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `saveWindowLayout` | UI | phase 2 | user windows' places in <data>/mudlet/<world>/window-layout.json (layout.go) |
| `scaleMovie` | UI | phase 2 | the label's movie (frames, speed, state; getProfileStats gifs); front ends play the GIF |
| `scrollDown` | UI | phase 2 | console scroll position, through scrollTo (windows5.go) |
| `scrollingActive` | UI | phase 2 | window console model -> console node (lines as runs) |
| `scrollTo` | UI | phase 2 | window console model -> console node (lines as runs) |
| `scrollUp` | UI | phase 2 | console scroll position, through scrollTo (windows5.go) |
| `selectCmdLineText` | UI | phase 2 | head.InputLine (lua.InputHost; wpmu.input), named lines: cmdline nodes (cmdline.go) |
| `setAppStyleSheet` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `setBackgroundColor` | UI | phase 2 | node style bg / image |
| `setBackgroundImage` | UI | phase 2 | node style bg / image |
| `setBorderBottom` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `setBorderColor` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `setBorderLeft` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `setBorderRight` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `setBorderSizes` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `setBorderTop` | UI | phase 2 | layer node inset / bg (front ends reserve the margin) |
| `setClipboardText` | UI | phase 2 | the system clipboard (Options.Clipboard: Wails in the GUI, the OS clipboard or OSC 52 in wpmu) |
| `setCmdLineAction` | UI | phase 2 | cmdline node; submit -> Layer.UIEvent (action or Send) |
| `setCmdLineStyleSheet` | UI | phase 2 | cmdline node; submit -> Layer.UIEvent (action or Send) |
| `setCommandBackgroundColor` | UI | phase 2 | cmdline node; submit -> Layer.UIEvent (action or Send) |
| `setCommandChecked` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `setCommandForegroundColor` | UI | phase 2 | cmdline node; submit -> Layer.UIEvent (action or Send) |
| `setCommandIcon` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `setCommandPinned` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `setCommandPulse` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `setCommandTooltip` | UI | phase 2 | addon commands: wm.CommandSet on the toolbar, menu and command palette; perm.UICommands per scope (commands.go) |
| `setConsoleBufferSize` | MudletObjects | phase 2 | console model line limit and batch -> console node max |
| `setFont` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `setFontSize` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `setLabelAccessibleName` | UI | phase 2 | element props label, role, live: what screen readers say (windows5.go) |
| `setLabelAccessibleRole` | UI | phase 2 | element props label, role, live: what screen readers say (windows5.go) |
| `setLabelClickCallback` | UI | phase 2 | label node On -> ui.Event -> Layer.UIEvent |
| `setLabelCursor` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `setLabelCustomCursor` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `setLabelDoubleClickCallback` | UI | phase 2 | label node On -> ui.Event -> Layer.UIEvent |
| `setLabelLiveRegion` | UI | phase 2 | element props label, role, live: what screen readers say (windows5.go) |
| `setLabelMoveCallback` | UI | phase 2 | label node On -> ui.Event -> Layer.UIEvent |
| `setLabelOnEnter` | UI | phase 2 | label node On -> ui.Event -> Layer.UIEvent |
| `setLabelOnLeave` | UI | phase 2 | label node On -> ui.Event -> Layer.UIEvent |
| `setLabelReleaseCallback` | UI | phase 2 | label node On -> ui.Event -> Layer.UIEvent |
| `setLabelStyleSheet` | UI | phase 2 | label node props: ui/qss style subset, runs, tip |
| `setLabelToolTip` | UI | phase 2 | label node props: ui/qss style subset, runs, tip |
| `setLabelWheelCallback` | UI | phase 2 | label node On -> ui.Event -> Layer.UIEvent |
| `setLink` | UI | phase 2 | Span.Link mudlet:<n> -> Layer.ActivateLink |
| `setLinkStyle` | UI | phase 2 | ui/qss LinkStyler (the label's html prop) |
| `setMainWindowSize` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `setMiniConsoleFontSize` | UI | phase 2 | Options.FontMetrics / WindowSize (the cell on terminals) |
| `setMovie` | UI | phase 2 | ui/img Movie (GIF frames, size) over the file area; the label's image prop |
| `setMovieFrame` | UI | phase 2 | the label's movie (frames, speed, state; getProfileStats gifs); front ends play the GIF |
| `setMovieSpeed` | UI | phase 2 | the label's movie (frames, speed, state; getProfileStats gifs); front ends play the GIF |
| `setPopup` | UI | phase 2 | Span.Link mudlet:<n> -> Layer.ActivateLink |
| `setProfileStyleSheet` | UI | phase 2 | accepted; approximated (14, UI: approximations) |
| `setSaveCommandHistory` | core | phase 2 | per command line flag in the layer; the commandLineHistorySaveSize setting |
| `setServerEncoding` | core | phase 2 | lua.SessionHost.SetCharset (session.Session.SetCharset, net.Conn.SetCharset) |
| `setSvgRotation` | UI | phase 2 | label image props imgRotate, imgShear, imgTint: drawn by the GUI, ignored by terminals (windows5.go) |
| `setSvgShear` | UI | phase 2 | label image props imgRotate, imgShear, imgTint: drawn by the GUI, ignored by terminals (windows5.go) |
| `setSvgTint` | UI | phase 2 | label image props imgRotate, imgShear, imgTint: drawn by the GUI, ignored by terminals (windows5.go) |
| `setTextEditFont` | UI | phase 2 | editor node (text edit model) |
| `setTextEditFontSize` | UI | phase 2 | editor node (text edit model) |
| `setTextEditPlaceholder` | UI | phase 2 | editor node (text edit model) |
| `setTextEditReadOnly` | UI | phase 2 | editor node (text edit model) |
| `setTextEditStyleSheet` | UI | phase 2 | editor node (text edit model) |
| `setTextEditTabMovesFocus` | UI | phase 2 | editor node (text edit model) |
| `setTextEditText` | UI | phase 2 | editor node (text edit model) |
| `setTextFormat` | UI | phase 2 | window console model -> console node (lines as runs) |
| `setUserWindowStyleSheet` | UI | phase 2 | ui/wm window mudlet:<name> (dock or float) with a console node |
| `setUserWindowTitle` | UI | phase 2 | ui/wm window mudlet:<name> (dock or float) with a console node |
| `setWindow` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `setWindowWrap` | UI | phase 2 | window console model -> console node (lines as runs) |
| `setWindowWrapHangingIndent` | UI | phase 2 | window console model -> console node (lines as runs) |
| `setWindowWrapIndent` | UI | phase 2 | window console model -> console node (lines as runs) |
| `showWindow` | UI | phase 2 | Mudlet window model -> ui/wm window mudlet (layer, px abs layout) |
| `startMovie` | UI | phase 2 | the label's movie (frames, speed, state; getProfileStats gifs); front ends play the GIF |
| `timeStampsEnabled` | UI | phase 2 | window console model -> console node (lines as runs) |
| `windowType` | UI | phase 2 | the Mudlet window registry: main, label, miniconsole, userwindow, buffer, commandline, scrollbox, textedit |
| `windowVisible` | UI | phase 2 | the Mudlet window model (windows.go) |
| `wrapLine` | UI | phase 2 | console model wrap (wrap.go, TBuffer::wrapLine); front ends get logical lines |
| `adjustStopWatch` | MudletObjects | packages | core.StopWatches |
| `ancestors` | core | packages | pkg/itemtree Tree (the profile's and packages' item trees): Get, Item.Ancestors |
| `disableKey` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `disableModuleSync` | core | packages | pkg/mpkg Manager.SetModuleSync, ModuleSync, SaveModule (docs/design/25 1.4) |
| `disableScript` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `enableKey` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `enableModuleSync` | core | packages | pkg/mpkg Manager.SetModuleSync, ModuleSync, SaveModule (docs/design/25 1.4) |
| `enableScript` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `findItems` | core | packages | pkg/itemtree Tree (the profile's and packages' item trees): Find |
| `getButtonState` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `getKeyCode` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Get, Newest |
| `getModuleInfo` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `getModulePath` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `getModulePriority` | core | packages | pkg/mpkg Record.Priority, Manager.SetPriority |
| `getModules` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `getModuleSync` | core | packages | pkg/mpkg Manager.SetModuleSync, ModuleSync, SaveModule (docs/design/25 1.4) |
| `getPackageInfo` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `getPackages` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `getProfileStats` | MudletObjects | packages | trigger.ProfileStats (the stats capability; JS and Lua wpmu.stats()): pkg/itemtree Walk and the temp items |
| `getScript` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Find |
| `getStopWatchBrokenDownTime` | MudletObjects | packages | core.StopWatches |
| `getStopWatches` | MudletObjects | packages | core.StopWatches |
| `hideToolBar` | UI | packages | pkg/itemtree button items: Active (ActionUnit::setToolBarActive) |
| `installModule` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `installPackage` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `isAncestorsActive` | core | packages | pkg/itemtree Tree (the profile's and packages' item trees): Get, Item.Ancestors |
| `killKey` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `permAlias` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permBeginOfLineStringTrigger` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permExactMatchTrigger` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permKey` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permPromptTrigger` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permRegexTrigger` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permScript` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permSubstringTrigger` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `permTimer` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Add |
| `reloadModule` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `saveProfile` | core | packages | pkg/itemtree Tree (the profile's and packages' item trees): WriteXML to /profile |
| `setButtonState` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `setButtonStyleSheet` | UI | packages | pkg/itemtree button items: CSS |
| `setModuleInfo` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `setModulePriority` | core | packages | pkg/mpkg Record.Priority, Manager.SetPriority |
| `setPackageInfo` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `setScript` | MudletObjects | packages | pkg/itemtree Tree (the profile's and packages' item trees): Find, Changed |
| `setStopWatchName` | MudletObjects | packages | core.StopWatches |
| `setStopWatchPersistence` | MudletObjects | packages | core.StopWatches (kept for the session) |
| `setTriggerStayOpen` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `showToolBar` | UI | packages | pkg/itemtree button items: Active (ActionUnit::setToolBarActive) |
| `tempButton` | MudletObjects | packages | pkg/itemtree Tree: Add (a button in a toolbar or menu) |
| `tempButtonToolbar` | MudletObjects | packages | pkg/itemtree Tree: Add (a button folder, shown as a docked toolbar) |
| `tempKey` | MudletObjects | packages | permanent items (items.go), owned by their package |
| `uninstallModule` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `uninstallPackage` | core | packages | pkg/mpkg Manager (installs ask the player; modules are linked packages) |
| `addAreaName` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addCustomLine` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addMapEvent` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addMapMenu` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addSpecialExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `addSupportedTelnetOption` | core | later | net telnet options |
| `auditAreas` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `centerview` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearAreaUserDataItem` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearMapSelection` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearMapUserDataItem` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearRoomBorderColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearRoomBorderThickness` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearRoomUserDataItem` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `clearSpecialExits` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `closeAllMapViews` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `closeMapView` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `closeMapWidget` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `closeProfile` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `connectExitStub` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `connectToServer` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `createMapImageLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createMapLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createMapper` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createMapView` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `createRoomID` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `deleteArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `deleteMapLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `deleteRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `disableMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `enableMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `exportAreaImage` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAllAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAllMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAllRoomEntrances` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAllRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaExits` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaGraph` | Mapper | later | with the native mapper |
| `getAreaRooms` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaRooms1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaTable` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaTableSwap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getCollisionLocationsInArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getConnectionInfo` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getCustomLines` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getCustomLines1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getDoors` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitStubs` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitStubs1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitStubsNames` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getExitWeights` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getGridMode` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getHiddenMapMenuItems` | Mapper | later | with the native mapper |
| `getHiddenRooms` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getIrcChannels` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getIrcConnectedHost` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getIrcNick` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getIrcServer` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `getMapEnvironmentKit` | Mapper | later | with the native mapper |
| `getMapEnvironmentKits` | Mapper | later | with the native mapper |
| `getMapEvents` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapLabel` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapLabels` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapMenus` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapSelection` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapViewIds` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapViewInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMapWidgetGeometry` | Mapper | later | with the native mapper |
| `getMapWindowTitle` | Mapper | later | with the native mapper |
| `getMapZoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getMediaListener` | Media | later | media.Player |
| `getPath` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getPausedMusic` | Media | later | media.Player |
| `getPausedSounds` | Media | later | media.Player |
| `getPausedVideos` | Media | later | media.Player |
| `getPlayingMusic` | Media | later | media.Player |
| `getPlayingSounds` | Media | later | media.Player |
| `getPlayingVideos` | Media | later | media.Player |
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
| `getRoomsByPosition` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomsByPosition1` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomUserDataKeys` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getRoomWeight` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getSpecialExits` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `getSpecialExitsSwap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `gotoRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `hasExitLock` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `hasSpecialExitLock` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `hideMapMenuItem` | Mapper | later | with the native mapper |
| `highlightRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `killMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `loadJsonMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `loadMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `loadMusicFile` | Media | later | media.Player |
| `loadProfile` | MudletObjects | later | trigger.Registry Mudlet trees, keys, buttons; pkg.Manager |
| `loadSoundFile` | Media | later | media.Player |
| `loadVideoFile` | Media | later | media.Player |
| `lockExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `lockRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `lockSpecialExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `mmcp.accept` | MMCP | later | none yet (MMCP chat) |
| `mmcp.allowSnoop` | MMCP | later | none yet (MMCP chat) |
| `mmcp.call` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatAll` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatGroup` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatName` | MMCP | later | none yet (MMCP chat) |
| `mmcp.chatTo` | MMCP | later | none yet (MMCP chat) |
| `mmcp.deny` | MMCP | later | none yet (MMCP chat) |
| `mmcp.disconnect` | MMCP | later | none yet (MMCP chat) |
| `mmcp.displayClientList` | MMCP | later | none yet (MMCP chat) |
| `mmcp.emoteAll` | MMCP | later | none yet (MMCP chat) |
| `mmcp.getClientFlags` | MMCP | later | none yet (MMCP chat) |
| `mmcp.getClientList` | MMCP | later | none yet (MMCP chat) |
| `mmcp.ignore` | MMCP | later | none yet (MMCP chat) |
| `mmcp.peek` | MMCP | later | none yet (MMCP chat) |
| `mmcp.ping` | MMCP | later | none yet (MMCP chat) |
| `mmcp.request` | MMCP | later | none yet (MMCP chat) |
| `mmcp.sendSideChannel` | MMCP | later | none yet (MMCP chat) |
| `mmcp.serve` | MMCP | later | none yet (MMCP chat) |
| `mmcp.setDoNotDisturb` | MMCP | later | none yet (MMCP chat) |
| `mmcp.setGroup` | MMCP | later | none yet (MMCP chat) |
| `mmcp.setPrivate` | MMCP | later | none yet (MMCP chat) |
| `mmcp.snoop` | MMCP | later | none yet (MMCP chat) |
| `mmcp.startServer` | MMCP | later | none yet (MMCP chat) |
| `mmcp.stopServer` | MMCP | later | none yet (MMCP chat) |
| `openIRC` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `openMapWidget` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `pauseMusic` | Media | later | media.Player |
| `pauseSounds` | Media | later | media.Player |
| `pauseVideos` | Media | later | media.Player |
| `playMusicFile` | Media | later | media.Player |
| `playSoundFile` | Media | later | media.Player |
| `playVideoFile` | Media | later | media.Player |
| `purgeMediaCache` | Media | later | media.Player |
| `receiveMSP` | Media | later | media.Player |
| `reconnect` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `registerMapInfo` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeCustomLine` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeMapEvent` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeMapMenu` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `removeSpecialExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `resetAreaGraphLayout` | Mapper | later | with the native mapper |
| `resetRoomArea` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `restartIrc` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `roomExists` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `roomLocked` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `saveJsonMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `saveMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `searchAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `searchRoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `searchRoomUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `sendATCP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `sendIrc` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `sendMSDP` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `sendSocket` | core | later | session raw send |
| `sendTelnetChannel102` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setActiveProfile` | UI | later | ui.Trees widgets (04) / display caps |
| `setAreaGraphPosition` | Mapper | later | with the native mapper |
| `setAreaName` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setAreaUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setCustomEnvColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setDefaultAreaVisible` | core | later | mapper |
| `setDoor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExit` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExitStub` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExitWeight` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setExitWeightFilter` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setGridMode` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setIrcChannels` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setIrcNick` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setIrcServer` | Networking | later | session (connect, protocols) / fetch + perm net grant on a worker |
| `setMapEnvironmentKit` | Mapper | later | with the native mapper |
| `setMapPerspective` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setMapUserData` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setMapWindowTitle` | UI | later | ui.Trees widgets (04) / display caps |
| `setMapZoom` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `setMediaListener` | Media | later | media.Player |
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
| `shiftMapPerspective` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `showMapMenuItem` | Mapper | later | with the native mapper |
| `stopMusic` | Media | later | media.Player |
| `stopSounds` | Media | later | media.Player |
| `stopVideos` | Media | later | media.Player |
| `stt.available` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.cancel` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.close` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.getInfo` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.getLibraryPath` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.getModelPath` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.getPlatformKey` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.init` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.initialized` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.listening` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.listModels` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.reloadLibrary` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.setSensitivity` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.setSilenceTimeout` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.setVocabulary` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.start` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.stop` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.toggle` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
| `stt.unloadLibrary` | SpeechToText | later | speech.Manager through mudlet.STT (stt.go, doc 18); these stubs answer without it |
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
| `unsetRoomCharColor` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `updateMap` | Mapper | later | store: mapper data API (Q-LUA6); map widget later |
| `updateSounds` | Media | later | media.Player |
| `closeMudlet` | core | never | quits the whole application: not a script's call |
| `getDiscordDetail` | Discord | never | no Discord integration planned |
| `getDiscordLargeIcon` | Discord | never | no Discord integration planned |
| `getDiscordLargeIconText` | Discord | never | no Discord integration planned |
| `getDiscordParty` | Discord | never | no Discord integration planned |
| `getDiscordSmallIcon` | Discord | never | no Discord integration planned |
| `getDiscordSmallIconText` | Discord | never | no Discord integration planned |
| `getDiscordState` | Discord | never | no Discord integration planned |
| `getDiscordTimeStamps` | Discord | never | no Discord integration planned |
| `getProcessMemoryUsage` | MudletObjects | never | host process memory: not exposed to scripts |
| `handleWindowResizeEvent` | core | never | internal stub in Mudlet |
| `resetDiscordData` | Discord | never | no Discord integration planned |
| `resetProfile` | core | never | Mudlet-internal profile reset |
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
| `spawn` | core | never | runs a program: never for scripts (07: no shell) |
| `usingMudletsDiscordID` | Discord | never | no Discord integration planned |
<!-- inventory:end -->
