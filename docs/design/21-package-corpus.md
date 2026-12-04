# 21. The Mudlet package corpus: first run

Status: first run 2026-12-03, mudlet-lua 5.1.2 on waypointmu `main` (v0.0.52 plus the corpus
runner). Mudlet's own Geyser is the default (16-standard-library.md 2.9: ours is not verified yet),
so every Geyser call here ran Mudlet's real Geyser over our window functions.

This is layer 4 of the verification in 16-standard-library.md 2.9 ("real-package corpus"), first
cut: install, load and play, and record what breaks. The comparison against our own Geyser at
checkpoints (layer 4's (a)+(b)) comes when that Geyser exists; the runner is built so it can be
added (each package runs in its own state behind the window manager, with the tree laid out).

## What was run

**34 packages**: 30 from Mudlet's package repository (the index `/mudletrepo` reads, pinned at
repository commit `17e110f1`), and Mudlet 5.1.2's own default packages `generic_mapper`,
`gui-drop`, `mudlet-base-ui` and `mudlet-tutorial` (from `src/packages` at tag `Mudlet-5.1.2`,
`f1ea3859`). The repository index has no download counts, so "popular" is a judgement: the
well-known UIs and chat-tab packages (GUIFlex, MDK, EMCOChat, the IRE chat tabs, ThresholdUI,
the fancy GUIs, MedUI, Merentha UI, retromud-gui), large trigger-heavy systems (Achaean System:
620 triggers; arkadia: 1,380 triggers and its own Lua tree), and small common utilities
(highlighters, chat history, speedwalk recorders, clickable URLs, REPLet, delay-scrolling). Each
entry has its licence recorded in the manifest; most packages state none.

**Per package, in a fresh world** (`lang/lua/mudlet/corpus_test.go`, build tag `corpus`):

1. The file comes from the cache (downloaded once, checked against its pinned sha256).
2. It is installed through `pkg/mpkg` (the same `Manager.Install` path as `/package install`),
   consent answered yes, into a temporary data folder and Mudlet home: never `~/.wpmu`.
3. The world runs the Mudlet layer over the pinned mudlet-lua 5.1.2 with **a world's own limits**
   (core defaults: 50 M instructions and 64 MiB heap growth per call, handler 1 s and load 5 s
   wall clock, `mudlet_max_windows` 500, `mudlet_max_nodes` 5000, `mudlet_ui_rate` 20000), a fake
   clock, and a window manager with two heads: a 1600x900 GUI (200x56 cells) and an 80x24 terminal.
4. A library with no UI of its own gets a short **drive** script from the manifest (MDK: its own
   `MDKExample` EMCO and fText, then SUG, TextGauge, TimerGauge, LoggingConsole, Chyron).
5. The synthetic session `testdata/corpus/session.txt` is replayed: a connect, plain, prompt and
   ANSI colour lines (16, 256 and true colour), IRE-style GMCP (`Char.Name`, `Char.Status`,
   `Char.Vitals`, `Char.Afflictions.*`, `Char.Defences.List`, `Char.Items.List`,
   `Comm.Channel.List/Players/Start/Text/End`, `Room.Info`, `Room.Players`, `IRE.Rift.List`) and
   Aardwolf-style (`char.base`, `char.vitals`, `char.maxstats`, `char.status`, `room.info`),
   three typed commands, a window resize, and 90 s of clock so timers fire.
6. Recorded: install errors; load-time Lua errors; errors during the replay; every call to a
   stubbed function (each stub is wrapped and counted); likely-missing functions (a nil global or
   library field read just before "attempt to call a non-function object"); Mudlet windows by kind;
   Geyser objects by the class whose constructor a script called (outermost call only); what the
   package owns; the window tree laid out with `ui.Solve` at both heads (errors, nodes placed,
   windows hidden by the window manager); limits and budgets hit; lines sent to the game.

**Status**: *broken* when it did not install, a script failed while loading, or a limit was hit;
*works with warnings* when it loaded but raised errors while playing, called stubs, logged warnings
or had layout problems; *works* otherwise. "Works" means installed, loaded and played without an
error; it does not mean the package did anything useful with a synthetic session (several wait for
their game's own lines or GMCP).

## Summary

| | Packages |
|---|---|
| works | 9: Sunder_Dashboard, mag-mudlet-aardwolf-gui, demonhighlighter, ChannelHistory, speedWalkRecorder, demonnicAutoWalker, clickable-urls, REPLet, generic_mapper |
| works with warnings | 6: GUIFlex, MDK, achaea-fancy-gui, merentha-ui, retromud-gui, simple-mapper |
| broken | 19 |
| of which caused by us | 14: EMCOChat, AchaeaChatTabs, LusterniaChatTabs, ThresholdUI, Highlighter, Chatter, MedUI, ROTD_GUI, Achaean System, arkadia, delay-scrolling, gui-drop, mudlet-base-ui, mudlet-tutorial |
| of which not ours | 5: lusternia-fancy-gui (its own code), akayan-ui and adjustable-tabwindows (undeclared dependencies), materia-magica-gui and gauges-a-collection (files broken upstream) |

**Re-run after the Mudlet 5.1.2 spec-fix pass (2026-12-04, waypointmu v0.0.64):**

| | Packages |
|---|---|
| works | 14: EMCOChat, ThresholdUI, Sunder_Dashboard, mag-mudlet-aardwolf-gui, Highlighter, demonhighlighter, Chatter, ChannelHistory, speedWalkRecorder, demonnicAutoWalker, clickable-urls, REPLet, delay-scrolling, generic_mapper |
| works with warnings | 8: GUIFlex, MDK, AchaeaChatTabs, LusterniaChatTabs, achaea-fancy-gui, merentha-ui, retromud-gui, simple-mapper |
| broken | 12, of which caused by us 7 |

What still stops the seven of ours: MedUI and mudlet-tutorial (the mapper: `loadMap`,
`disableMapInfo`), mudlet-base-ui (`getConnectionInfo`, a stub), Achaean System (IRE's mmp
mapper script, not ours; then a replay error in its balances script), ROTD_GUI (`io.popen`,
refused by the sandbox by design), gui-drop (`debug.getupvalue`, off unless the player allows Lua
debug and reflection functions, by owner ruling), arkadia (`/profile/plugins`, held for the owner).
The five not ours are unchanged.

- **Installation**: every well-formed package installed through `pkg/mpkg`; the two failures are
  files broken upstream (below). No `pkg/mpkg` bug was found, so no fix was needed there.
- **Layout**: no package produced a layout error at either head, and the window manager hid no
  window for size. The largest trees: Achaean System 73 nodes placed per head, retromud-gui 65,
  GUIFlex 62, lusternia-fancy-gui 52 (fewer than the windows made: hidden windows get no box).
- **Limits**: only Achaean System hit them (below); nothing hung, no instruction or heap budget was
  hit by any other package.
- **Two of Mudlet's own default packages are broken** (gui-drop, mudlet-base-ui) and the tutorial
  stops at its map set-up; the generic mapper loads.
- Fixing the first four items of the ranking below should move EMCOChat, LusterniaChatTabs,
  gui-drop and mudlet-base-ui past their first error, and the three Glu packages past theirs; what
  breaks next is only known after a rerun.

## Results per package

"Cause" is from reading each failure's traceback and the package's source; "Top errors" are the
recorded messages (load: while installing and loading; replay: while playing the session), with
counts; "Geyser used" counts objects by class (Mudlet's Geyser, as the default).

| Package | Version | Licence | Status | Cause | Top errors | Stubbed functions called | Geyser used |
|---|---|---|---|---|---|---|---|
| GUIFlex | 1.2 | none stated | works with warnings | map area empty (no mapper) |  | createMapper 77 | Adjustable.Container 9, Button 12, Gauge 4, HBox 2, Mapper 1, VBox 2 |
| MDK | 2.10.0 | MIT (LICENSE.lua) | works with warnings | EMCO: setConsoleBufferSize; SUG, LoggingConsole: gsub with a number; TimerGauge: adjustStopWatch | replay: @/profile/MDK/sug.lua:246: bad argument #3 to gsub (string or table or function expected, got number) (439) | adjustStopWatch 1, setConsoleBufferSize 1 | Container 2, Gauge 2, HBox 1, Label 4, MiniConsole 3, UserWindow 1 |
| EMCOChat | 2.9.0 | MIT (emco.lua header); package itself none stated | broken | setConsoleBufferSize (ours) | load: @/mudlet-lua/lua/geyser/GeyserMiniConsole.lua:56: setConsoleBufferSize: not supported yet in WaypointMU (1) | setConsoleBufferSize 1 | Adjustable.Container 1, Container 2, HBox 1, Label 3, MiniConsole 2, StyleSheet 4 |
| AchaeaChatTabs | 1.3.3 | MIT (bundled EMCO header); package itself none stated | broken | setConsoleBufferSize, getHTTP (ours) | load: =script ChatTabsUpdateCheck:2: getHTTP: not supported yet in WaypointMU (1); load: @/mudlet-lua/lua/geyser/GeyserMiniConsole.lua:56: setConsoleBufferSize: not supported yet in WaypointMU (1) | getHTTP 1, setConsoleBufferSize 1 | Adjustable.Container 1, Container 2, HBox 1, Label 3, MiniConsole 2, StyleSheet 4 |
| LusterniaChatTabs | 2.1.0 | MIT (bundled EMCO header); package itself none stated | broken | setConsoleBufferSize (ours) | load: @/mudlet-lua/lua/geyser/GeyserMiniConsole.lua:56: setConsoleBufferSize: not supported yet in WaypointMU (1) | setConsoleBufferSize 1 | Adjustable.Container 1, Container 2, HBox 1, Label 3, MiniConsole 2 |
| ThresholdUI | 4.6.1 | 0BSD (README) | broken | `x = a and b` gopher-lua bug in Glu (ours); the rest cascades | load: =script Styles:128: attempt to index a non-table object(nil) with key 'FontSize' (2); load: /profile/ThresholdUI/vendor/Glu-single.lua:83: >> [newObject] Loop detected in __index chain for: dependenc... (1) |  | Container 1, Gauge 1, HBox 1, VBox 1 |
| achaea-fancy-gui | 1 | none stated | works with warnings | session: no score line sets maxHealth (not ours) | replay: =trigger prompt detector:3: cannot perform div operation between number and nil (5) |  |  |
| lusternia-fancy-gui | 1 | none stated | broken | redefines createLabel with the old signature; Mudlet 5.1.2's createGauge breaks it too (not ours) | load: =script Mudlet fixes:5: bad argument #2 to moveWindow (number expected, got string) (1) |  |  |
| MedUI | 2.1.0 | none stated (bundles MDK, MIT) | broken | getCharacterName, setConsoleBufferSize, setServerEncoding (ours) | load: =script MPWindow:992: attempt to index a non-table object(nil) with key 'getSelfInfo' (1); load: =script MultiPlay:19: getCharacterName: not supported yet in WaypointMU (1); replay: =script Main:N: setServerEncoding: not supported yet in WaypointMU (1) | closeMapWidget 1, getCharacterName 1, setConsoleBufferSize 1, setServerEncoding 1 | Adjustable.Container 6, Container 7, Gauge 4, HBox 1, Label 53, MiniConsole 4 |
| merentha-ui | 2.9.10 | none stated (bundles CSSMan, public domain) | works with warnings | session: Merentha's own GMCP fields (not ours) | replay: =script Merentha UI:996: cannot perform div operation between nil and nil (8) |  | Container 7, Gauge 5, HBox 1, Label 12, MiniConsole 2, VBox 4 |
| akayan-ui | 1 | none stated | broken | needs the Vyzor framework, not declared (not ours) | load: =script Create_UI:7: attempt to index a non-table object(nil) with key 'Options' (1) |  |  |
| ROTD_GUI | 2.505112026 | none stated (one bundled component says MIT) | broken | downloadFile, luasql.sqlite3, getPlayerRoom (ours) | load: =script CreateMapFromCmud:6: module 'luasql.sqlite3' not found (tried /profile/luasql/sqlite3.lua, /profile... (1); load: =script ROTD_GUI_Init:18: downloadFile: not supported yet in WaypointMU (1); replay: =script base:207: getPlayerRoom: not supported yet in WaypointMU (1) | downloadFile 1, getPlayerRoom 1 |  |
| materia-magica-gui | 1 | none stated | broken | upstream file broken: package.xml is a gzip'd tar (not ours) | install: materia-magica-gui.mpackage: package.xml: mpkg: not a Mudlet package document: XML syntax error on line 2: ... |  |  |
| Sunder_Dashboard | 1.2.0 | none stated | works | waits for its Sunder dependency |  |  |  |
| gauges-a-collection-of-styled-progress-bars | 1 | none stated | broken | upstream file broken: package.xml is Lua (not ours) | install: guages-a-collection-of-styled-progress-bars.mpackage: package.xml: mpkg: not a Mudlet package document (roo... |  |  |
| adjustable-tabwindows | 1 | none stated (bundles CSSMan, public domain) | broken | needs AdjustableTabWindow installed first, as its own script says (not ours) | load: =script Example3TabWindow:5: attempt to index a non-table object(nil) with key 'new' (1); load: =script Gauges:5: attempt to index a non-table object(nil) with key 'MyGaugecenter' (1) |  | Adjustable.Container 2, Container 1, UserWindow 1 |
| mag-mudlet-aardwolf-gui | 1 | none stated | works |  |  |  |  |
| retromud-gui | 0.0.7 | none stated | works with warnings | map area empty; setConsoleBufferSize under pcall |  | createMapper 36, setConsoleBufferSize 7, getMapBackgroundColor 1, setMapBackgroundColor 1 | Adjustable.Container 3, Container 9, Gauge 27, Label 58, Mapper 1, MiniConsole 7 |
| Highlighter | 1.7.0 | 0BSD (README) | broken | `x = a and b` gopher-lua bug in Glu (ours) | load: /profile/Highlighter/vendor/Glu-single.lua:83: >> [newObject] Loop detected in __index chain for: dependenc... (1) |  |  |
| demonhighlighter | 1.3.1 | none stated | works |  |  |  |  |
| Chatter | 2.5.0 | 0BSD (README) | broken | `x = a and b` gopher-lua bug in Glu (ours) | load: /profile/Chatter/vendor/Glu-single.lua:83: >> [newObject] Loop detected in __index chain for: dependency_queue (1) |  |  |
| ChannelHistory | 1.0.0 | none stated | works |  |  |  |  |
| speedWalkRecorder | 2.3 | none stated | works |  |  |  |  |
| demonnicAutoWalker | 3.5 | MIT (in the package) | works |  |  |  |  |
| clickable-urls | 1 | none stated | works |  |  |  |  |
| Achaean System | 2.0.183 | none stated | broken | mudlet_max_windows and mudlet_ui_rate (ours); pattern compile difference (ours); needs IRE's mmp mapper (not ours) | load: =script MMP Extensions:4: attempt to index a non-table object(nil) with key 'formatSearchResults' (1); load: @/mudlet-lua/lua/geyser/GeyserLabel.lua:N: createLabel: this world has 500 Mudlet windows (mudlet_max_windo... (1); replay: @/mudlet-lua/lua/geyser/GeyserContainer.lua:337: createLabel: Mudlet scripts in w are off after repeated li... (24); limits: mudlet_ui_rate 5, mudlet_max_windows 4 | createMapper 21, getNetworkLatency 1 | Adjustable.Container 23, Container 9, HBox 4, Label 64, Mapper 1, MiniConsole 15 |
| arkadia | 4.115 | none stated | broken | reads /profile/plugins outside its folder (sandbox, ours by design); downloadFile, getRooms | load: @/profile/arkadia/init.lua:62: cannot open /profile/plugins: package arkadia may use only its own folder (/... (1); replay: @/profile/arkadia/mapper/core.lua:13: getRooms: not supported yet in WaypointMU (1) | downloadFile 3, getHTTP 1, getModulePriority 1, getRooms 1, openMapWidget 1, setCustomEnvColor 1 | HBox 8, Label 43, VBox 11 |
| simple-mapper | 2.1 | none stated | works with warnings | getPlayerRoom on movement (no mapper) | replay: =script Simple Mapper:203: getPlayerRoom: not supported yet in WaypointMU (1) | getPlayerRoom 1 |  |
| REPLet | 1.1.1 | none stated | works |  |  |  |  |
| delay-scrolling | 1.1 | none stated | broken | getConsoleBufferSize (ours); the trigger errors cascade | load: =script Delay Scrolling Script:3: getConsoleBufferSize: not supported yet in WaypointMU (1); replay: =trigger Delay Scrolling Line Trigger:5: attempt to call a non-function object (24) | getConsoleBufferSize 1 |  |
| generic_mapper | 5.1.2 tree | GPL-2.0-or-later (Mudlet's default package, Mudlet repository) | works |  |  |  |  |
| gui-drop | 5.1.2 tree | GPL-2.0-or-later (Mudlet's default package, Mudlet repository) | broken | debug.getupvalue missing (ours) | load: =script workaround for add:5: attempt to call a non-function object (1) |  |  |
| mudlet-base-ui | 5.1.2 tree | GPL-2.0-or-later (Mudlet's default package, Mudlet repository) | broken | getMapBackgroundColor raises (ours) | load: =script Mudlet base UI:N: getMapBackgroundColor: not supported yet in WaypointMU (1) | getMapBackgroundColor 1 |  |
| mudlet-tutorial | 5.1.2 tree | GPL-2.0-or-later (Mudlet's default package, Mudlet repository) | broken | getMapInfo raises (ours) | load: =script Set up Map:40: getMapInfo: not supported yet in WaypointMU (1) | createMapper 2, closeMapWidget 1, getMapInfo 1 | Adjustable.Container 1, Mapper 1 |

## Ranking: what to fix, by packages it breaks

Each row names the packages it breaks or degrades in this corpus, the evidence, and a suggested fix
with its place. Nothing here was changed by the corpus work (the Mudlet layer is being worked on
separately).

| # | Missing function or bug | Packages (broken / degraded) | Suggested fix |
|---|---|---|---|
| 1 | **`setConsoleBufferSize` / `getConsoleBufferSize` are stubs** (status later). Mudlet's `Geyser.MiniConsole:setBufferSize` calls the first, and EMCO calls that for every tab, so every EMCO-based UI stops while building its tabs | broken: EMCOChat, AchaeaChatTabs, LusterniaChatTabs, MedUI, delay-scrolling (the getter); degraded: MDK (EMCO), retromud-gui (7 calls under `pcall`). 7 packages, the commonest stub | implement both over the console model's line cap (`console.go`: a per-window `BufferLines` and batch deletion; the getter returns the cap). Also clears 31 failures in ConsoleClipboardByName_spec |
| 2 | **gopher-lua v1.1.2 compiles `x = A and B` wrongly** when `x` is an existing local and `A` is falsy and not a plain local or a comparison (a call, an index, `not ...`, a constant): `x` keeps its old value instead of becoming `A`. Plain gopher-lua shows it (`local x = "old"; x = f() and 1` leaves `"old"`); `local y = f() and 1` and `x = f() or 1` are right | broken: ThresholdUI, Highlighter, Chatter (gesslar's Glu framework: `current = getmetatable(current) and getmetatable(current).__index` never ends, Glu reports "Loop detected in \_\_index chain"; with that one line rewritten Glu starts). gesslar's other packages in the repository (Caffeine, Carto, Clicker, Copier, Explorer, Muddy, Repeater, ThreshBuff, ThreshColourPercent) may bundle Glu too; not run | `lang/lua` `Load`, like the other gopher-lua workarounds (14, "gopher-lua differences"): rewrite such an assignment into `do local t = A and B; x = t end`, which compiles right; or fix gopher-lua's compiler upstream and take a tagged release. Any Lua in any package can hit this silently |
| 3 | **The mapper's getters raise** instead of answering for an empty map: `getMapBackgroundColor`, `getMapInfo`, `getPlayerRoom`, `getRooms` (and `setMapBackgroundColor`, `setCustomEnvColor`) | broken: mudlet-base-ui (Mudlet's own default UI stops at `getMapBackgroundColor` before building anything), mudlet-tutorial (`getMapInfo`), ROTD_GUI and arkadia (with other causes); degraded: simple-mapper and ROTD_GUI movement aliases (`getPlayerRoom`), retromud-gui | until the mapper exists, answer as Mudlet does for a profile with no map (an empty room table, no player room, the default background colour, stored colours), as the map placement stubs already do for `createMapper`; or build the mapper's model first (14, "The mapper", order of work) |
| 4 | **`debug.getupvalue` is missing** from Mudlet mode's `debug` table | broken: gui-drop (Mudlet's own default package: "workaround for add" walks `Adjustable.Container.add`'s upvalues) | add `debug.getupvalue` to the Mudlet environment (the sandbox concern: it reads other functions' upvalues; gui-drop needs it on the library's own function). Found by the runner's nil-read probe |
| 5 | **The Mudlet UI limits are below what the largest real package needs**: Achaean System makes 585 to 602 windows (`mudlet_max_windows` 500), goes over `mudlet_ui_rate` (20000 a second) while loading and on GMCP updates, and once the window cap is lifted also hits a wall-clock limit twice while loading. Three breaches switch every Mudlet script in the world off | broken: Achaean System (the corpus's biggest package: 620 triggers, 153 aliases, 165 scripts, 23 Adjustable.Containers) | raise `mudlet_max_windows` to 1000 (`mudlet_max_nodes` with it); do not count the change rate during a package's install, load and `sysLoadEvent`, or raise it (the Geyser start-up burst is a one-off); consider a longer load limit for a package's first load. Measured on a fake clock, so the rate numbers are indicative |
| 6 | **`string.gsub` refuses a number as the replacement** ("bad argument #3 to gsub (string or table or function expected, got number)"); Lua 5.1 converts it | degraded: MDK (SUG fails on every update: 439 errors in the replay; LoggingConsole fails on create) | `fixStringLib` (system.go): convert a number replacement to its string, as the other string fixes do |
| 7 | **Network functions are stubs that raise synchronously**: `getHTTP`, `downloadFile` | broken: ROTD_GUI (its init script's version check), arkadia (installer check, 3 calls); AchaeaChatTabs' update check script dies (its tabs fail for cause 1) | implement over `fetch` with the net grant (planned); until then fail the Mudlet way, asynchronously with `sysGetHttpError` / `sysDownloadError`, so a script that only checks for updates goes on |
| 8 | **gopher-lua compiles Lua patterns eagerly**: a pattern with an unclosed capture fails at once ("unfinished capture at EOS"); Lua 5.1 errors only if such a match succeeds, and otherwise returns nil | degraded: Achaean System (`parseMeStatus` fails on every `Char.Status`) | in the Mudlet string functions, answer such a pattern with no match (nil) instead of an error; exact for every string that does not match |
| 9 | Smaller stubs, one package each: `getCharacterName` (MedUI, at load: its MultiPlay table is never made, so its window code fails later), `setServerEncoding` (MedUI), `getNetworkLatency` (Achaean System's ping script, every tick), `adjustStopWatch` (MDK TimerGauge), `getModulePriority` (arkadia) | MedUI broken; the others degraded | `getCharacterName` from the world's character (world.Book); `getNetworkLatency` from the session's round trip, or 0; `adjustStopWatch` on the stopwatch model; `setServerEncoding` as a no-op for UTF-8 (or the session encoding); `getModulePriority` 0 |
| 10 | **`luasql.sqlite3` is not available** to `require` | ROTD_GUI (its CMUD map import) | comes with the database layer (db: over `store`, 16); `require("luasql.sqlite3")` should then give Mudlet's API |
| 11 | **A package may not read outside its own folder**: arkadia lists `/profile/plugins` (`lfs.dir`) to find the player's plugins and is refused ("needs a grant: /package grant arkadia fs:read:/profile/plugins") | broken: arkadia (its whole init stops) | a policy question, not a bug (06, 14 "Trust and consent"): offer the grant in the consent prompt when a package asks, or let a package list a folder that does not exist yet. The error message already names the grant |

### Aggregate: stubbed functions called

| Function | Packages | Calls |
|---|---|---|
| setConsoleBufferSize | 6 | 12 |
| createMapper (placement stub, logs once, answers true) | 4 | 136 |
| downloadFile | 2 | 4 |
| getMapBackgroundColor | 2 | 2 |
| closeMapWidget (placement stub) | 2 | 2 |
| getPlayerRoom | 2 | 2 |
| getHTTP | 2 | 2 |
| getRooms, getMapInfo, getCharacterName, getConsoleBufferSize, setServerEncoding, setCustomEnvColor, setMapBackgroundColor, getNetworkLatency, openMapWidget, adjustStopWatch, getModulePriority | 1 each | 1 each |

Likely missing (not stubs: absent): `debug.getupvalue` (gui-drop). No other nil global or library
field was read just before a call error.

### Aggregate: failure causes

| Cause | Broken packages | Fix rows |
|---|---|---|
| a stub raising during load | 9 (EMCOChat, AchaeaChatTabs, LusterniaChatTabs, MedUI, delay-scrolling, mudlet-base-ui, mudlet-tutorial, ROTD_GUI, arkadia) | 1, 3, 7, 9 |
| gopher-lua behaviour differences | 3 (ThresholdUI, Highlighter, Chatter) plus Achaean System and MDK degraded | 2, 6, 8 |
| missing standard function | 1 (gui-drop) | 4 |
| Mudlet UI limits | 1 (Achaean System) | 5 |
| sandbox policy | 1 (arkadia, with stubs too) | 11 |
| not ours (package code, undeclared dependency, broken upstream file) | 5 | below |

### Geyser features used (Mudlet's Geyser)

Container (10 packages, 42 objects), HBox (10, 21), Label (9 directly, 243), Adjustable.Container
(9, 47), MiniConsole (8, 37), Gauge (6, 43), VBox (4, 18), Mapper (4, 4), StyleSheet (2, 8),
UserWindow (2, 2), Button (1: GUIFlex's 12). In all, 1,355 labels, 44 miniconsoles and 3 user
windows were made across 16 packages. Not used directly by any package here: CommandLine, ScrollBox,
TextEdit, the Window base. Raw windows without Geyser (`createLabel`, `createMiniConsole`,
`createGauge`): achaea-fancy-gui, lusternia-fancy-gui, mag-mudlet-aardwolf-gui. So for our own
Geyser (16, 2.8) the order that matters is Container/HBox/VBox, Label, Adjustable.Container,
MiniConsole, Gauge.

### Not ours

- **lusternia-fancy-gui** replaces the global `createLabel` with the old six-argument form; Mudlet
  5.1.2's own `createGauge` (GUIUtils.lua) calls `createLabel(parent, name, ...)`, so its wrapper
  passes the name as x. The same library does the same in Mudlet 5.1.2.
- **akayan-ui** needs the Vyzor framework, **adjustable-tabwindows** needs AdjustableTabWindow
  (its own first script says so); neither declares the dependency.
- **materia-magica-gui** and **gauges-a-collection-of-styled-progress-bars** are broken in the
  repository: the first's `package.xml` is a gzip'd tar of `MMGui.xml`, the second's is Lua source.
  Mudlet's XML import fails on these documents too; `pkg/mpkg` refuses the install with an error
  that names the file, which is the right answer.
- **Achaean System**'s "MMP Extensions" extends the IRE mapper script that Mudlet installs for IRE
  games; it is not in the corpus.
- **achaea-fancy-gui** (`maxHealth` comes from a score line) and **merentha-ui** (Merentha's own
  GMCP fields: `sp`, `maxsp`, `Comm.Channel.Text.msg`) fail on the synthetic session, not on us.
- Cascades, not separate causes: ThresholdUI's seven later errors (from Glu), MedUI's
  `getSelfInfo` (from `getCharacterName`), delay-scrolling's 24 trigger errors (from
  `getConsoleBufferSize`), Achaean System's "scripts are off" errors (from the limit breaches).

## Licences

Recorded per package in the manifest (`licence`). Mudlet's default packages are GPL-2.0-or-later.
MIT: MDK (its LICENSE.lua), demonnicAutoWalker; EMCOChat and the two IRE chat-tab packages carry
EMCO under MIT (file header) and state nothing for the rest. 0BSD: ThresholdUI, Highlighter,
Chatter. Public domain: CSSMan inside adjustable-tabwindows and merentha-ui. **Every other package
states no licence**, which matters for where corpus fixtures may live (16, 2.10 "Fixtures": pinned
by sha256 with their licences). No package content is in this repository; the runner downloads
into a cache outside it.

## Re-running

```
make corpus                                       # all of testdata/corpus/packages.json
MUDLET_CORPUS=EMCOChat,GUIFlex make corpus        # some packages (names as in the manifest)
```

- **Cache**: `MUDLET_CORPUS_CACHE` (default `<user cache dir>/waypointmu/mudlet-corpus`);
  downloads are kept as `files/<sha256>/<file name>` and reused while the sha256 matches the pin.
  A changed upstream file fails with both hashes named.
- **Output**: `MUDLET_CORPUS_OUT` (default the cache): `results.md` (the per-package table and the
  aggregates), `results.json` (everything recorded, per package), `logs/<package>.log` (every log
  line with tracebacks).
- **Adding a package**: add an entry (`name`, `version`, `kind`, `url`, `licence`, optional
  `note` and `drive`) with an empty `sha256`, run with `-corpus.pin`
  (`go test -tags corpus -run TestCorpus -count=1 ./lang/lua/mudlet -corpus.pin`), and check the
  manifest diff. Use a URL pinned to a commit, as the existing entries are.
- **Knobs**: `MUDLET_CORPUS_LIMITS=off` lifts the Mudlet UI limits (to measure what a package
  would make), `=windows` lifts only the window and node counts; `MUDLET_CORPUS_WATCH=0` turns off
  the nil-read probe (it sets a metatable on the global table and the standard library tables).
- The test fails only on harness problems; the results are for reading, not a golden file yet.
  Once the numbers settle, `results.md` can become a golden like `spec-results.txt`.

**Safety.** Package content is untrusted data: it runs only inside the world's sandboxed Lua
state under the harness, never as a host script; installs go to temporary folders; the player's
`~/.wpmu` is never touched.

## Limits of this run

- The session is synthetic, not recorded from a game: packages that wait for their own game's
  lines (prompts with their format, score screens) or GMCP fields show nothing, which is why
  several "work". A recorded session per game family (IRE, Aardwolf, Discworld) is the next step.
- The clock is fake; the UI change rate and wall-clock limits are measured against it and the
  machine, so treat limit counts as indicative.
- Layout is checked for solver errors and hidden windows, not compared with Mudlet's geometry.
- The corpus is 34 packages, not the ~100 of 16 2.9; the manifest takes more without code changes.
