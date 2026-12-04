# The standard library: four layers, Mudlet 5.1.2, the native window model, cross-language calls

Status: design, rewritten 2026-12-03 around the owner's four-layer model; the resolver (P3) is
built (2026-12-04, 2.6a); owner rulings of
2026-12-03 folded in (the standard library is **cairn**, in Lua, JS and TF; addon commands are real
and gated per scope; the object model; the source-reading rule). **The Mudlet 5.1.2 upgrade (P0) is
implemented** (2026-12-03; results in 1.6 and in 14-mudlet-functions.md, "Compatibility suite"). **The native window model (P1) is implemented** (2026-12-04; as built in 4.9).
R5 in 01-decisions.md carries the wording of 2.12, as amended by the owner. Everything after
section 1 that is not marked implemented is design.

This document:

1. Audits the move of Mudlet's library from **4.22.0** to **5.1.2** (released 2026-11-26): the C++
   side we re-implement, the Lua library, the new specs, and the size of the upgrade (section 1).
2. Defines the **four layers** (`wpmu.*`, cairn (our standard library, in Lua, JS and TF), `mudlet-compat` with its `abi` and
   `lib` parts, Mudlet's real library), the refactor that moves today's Go Mudlet functions into
   `mudlet-compat/abi`, and how **packages declare which layers they need** and the package manager
   resolves one load order per world (section 2).
3. Sorts every Mudlet capability into those layers, with what TF, JS and Lua get (section 3).
4. Specifies the **native window model** in Geyser's vocabulary, cairn.ui on it (Lua and JS), and the
   Geyser adapter for Mudlet packages (section 4).
5. Designs **cross-language calls** (section 5), proposes phases (section 6) and lists the owner's
   open decisions (section 7).

It builds on 03-go-client-api.md, 07-lua-mudlet.md, 11-package-repository.md, 13-ui-api.md and
14-mudlet-functions.md.

## Direction (owner, decided)

- Port Mudlet's **capabilities** into our native Client API (Go), not its code. Anything JS or TF
  would also want goes in Go.
- Geyser's vocabulary (Container, Label, MiniConsole, HBox/VBox, Gauge, UserWindow, Adjustable
  container, constraint strings like `"50%-10px"`, nesting, events) is the template for the native
  cross-language window model.
- **Placement.** Go when a capability holds state or does I/O (windows, map, db, net, sound,
  timers), must behave the same in every language (colour tags, text formatting, triggers,
  pathfinding), or is a hot path. Lua when it works on Lua's own data (most string and table
  helpers). A few text utilities go native because every language wants them: colour strip and
  convert, fuzzy match, colour-aware wrap, text tables.
- Mudlet compatibility is a **layer on our platform**, not the platform: Mudlet's names are
  wrappers over ours, and Mudlet's real library becomes an optional download.
- Also planned: cross-language calls, a native mapper, chat tabs (like MDK's EMCO), gauges, a
  `db:`-style query layer over `store`.
- **Our standard library is cairn** (owner, 2026-12-03): one family across the three languages,
  `cairn` for Lua, the JS cairn, and `cairn-tf` for TF (2.1, 2.13).

---

## 1. Upgrade audit: Mudlet 4.22.0 to 5.1.2

Sources: Mudlet's git tags `Mudlet-4.22.0` (2026-07-05) and `Mudlet-5.1.2`. The C++ registrations
were read from `src/TLuaInterpreter*.cpp` at both tags (every `lua_register` in
`initLuaGlobals`, plus the fields of the `mmcp` and `stt` tables). Our side is
`lang/lua/mudlet/inventory_data.go` (588 rows) at waypointmu `main` 4c2048d.

### 1.1 C++ functions: headline numbers

| | 4.22.0 | 5.1.2 | Change |
|---|---|---|---|
| `lua_register` globals | 570 | 619 | **+49, none removed** |
| `mmcp` table fields | 25 | 25 | none |
| `stt` table (speech to text, new) | n/a | 19 | **+19** |
| **Total C++ entry points** | **595** | **663** | **+68, 0 removed** |
| In our inventory | 588 | | |

- **Removed:** none. Two names were rebound to their own C++ function (`loadRawFile` was an alias
  of `loadReplay`; `setMiniConsoleFontSize` of `setFontSize`); behaviour is unchanged for callers.
- **Missing from our inventory today (a 4.22 gap):** 7 `mmcp` fields: `accept`, `deny`, `peek`,
  `request`, `setDoNotDisturb`, `startServer`, `stopServer`. 14-mudlet-functions.md counted 18
  `mmcp` fields; Mudlet 4.22.0 has 25. A call to one of them raises Lua's "attempt to call a nil
  value" instead of our "not supported yet" stub. Fix with the upgrade.
- **Missing after the upgrade:** 49 + 19 + 7 = **75 entry points we have no row for**. All 68 new
  ones are absent from our wrappers by definition. With the inventory updated, the total becomes
  663: 236 implemented today (75 phase 1, 140 phase 2, 21 with packages), 33 never, the rest
  later.
- **Signature or return changes:** a heuristic diff of argument checks and `return n` counts
  flags **105** of the 570 shared functions; **54 of them are functions we implement**. After
  removing refactor noise (5.x replaced `getVerifiedString` with `checkStringArg` plus an explicit
  `lua_error` in about 170 places, which behaves the same), the real changes are:
  - **Return shape:** 46 functions now return a value where they returned nothing, or return one
    value where they returned `nil, message` (most UI setters now return `true`: `hideWindow`,
    `moveWindow`, `resizeWindow`, `deleteLine`, `replace`, `setFgColor`, `setWindowWrap*`,
    `echoUserWindow`, `closeUserWindow`, `createBuffer`, `enable/disableClickthrough`,
    `pasteWindow`, `isAnsiFg/BgColor`, ...). `getFgColor`/`getBgColor`, `getScroll`,
    `calcFontSize`, `scrollTo`, `enable/disableScrolling`, `feedTriggers` and `createLabel` also
    changed their return lists. 21 of these 46 are ours.
  - **New optional arguments:** `getExitWeights`, `getMapLabels`, `getMapMenus`, `setRoomWeight`
    (an `enableFullErrorReporting` flag; mapper, later), `cut(window)`, `wrapLine(window, n)`,
    and argument-check rewrites with the same effect (`setCmdLineAction` reads the function from position 2 instead of removing argument 1 first).
  - **Wider types:** `setBorderTop/Right/Bottom/Left/Sizes` take fractional px; `setConfig`
    takes doubles; `showNotification`'s duration takes any number.
  - **Bodies changed** with the same signature: 317 functions, 149 of them ours (88 phase 2,
    47 phase 1, 12 packages). These are where behaviour fixes hide; the new specs (1.4) are how
    we find the ones that matter.

The 68 new entry points by area (full list in Appendix A):

| Area | New | What it is | Our answer |
|---|---|---|---|
| UI: window queries | 9 | `windowVisible`, `getWindowGeometry`, `getUserWindowTitle`, `getUserWindowStyleSheet`, `getCmdLineStyleSheet`, `getLabelText`, `getLabelToolTip`, `getScrollBarVisible`, `getMapWindowTitle` | **cheap**: reads of the model we already keep |
| UI: scrolling | 2 | `scrollUp`, `scrollDown` | cheap, over the existing scroll state |
| UI: accessibility | 6 | `set/getLabelAccessibleName`, `set/getLabelAccessibleRole`, `set/getLabelLiveRegion` | native: the reader head already wants `role`/`label`; maps to Element `role`, `label` and a new `live` prop |
| UI: SVG transforms | 8 | `setSvgRotation/Shear/Tint`, `resetSvg*` (4) | GUI-only image props; terminals ignore them. Mudlet's Geyser.Label calls them; our Geyser adapter does not need to |
| UI: addon commands | 9 | `addCommand`, `removeCommand`, `enable/disableCommand`, `setCommandChecked/Pinned/Icon/Tooltip/Pulse` | **real** (owner): a package's named commands on the client's toolbar, menu and command palette, gated per scope (4.8) |
| Mapper | 10 | environment kits (`get/setMapEnvironmentKit`, `getMapEnvironmentKits`), area graph layout (`getAreaGraph`, `setAreaGraphPosition`, `resetAreaGraphLayout`), map menu visibility (`hide/showMapMenuItem`, `getHiddenMapMenuItems`), `getMapWidgetGeometry` | with the native mapper (later) |
| Media | 3 | `setMediaListener`, `getMediaListener`, `updateSounds` | with media (later) |
| Script control | 3 | `waitForEvent`, `pumpEvents` (test-only per Mudlet), `rearmLazyGlobals` (test-only: lazy `matches`/`line`) | `waitForEvent` as a coroutine yield on the engine loop; the other two for the spec runner |
| Speech to text | 19 | the `stt` table (init, start, stop, models, vocabulary, sensitivity...) | over `speech.Manager` (`mudlet.STT`, doc 18); inventory stubs where speech to text is not built in |

### 1.2 The Lua library

| | 4.22.0 | 5.1.2 |
|---|---|---|
| Lua lines under `src/mudlet-lua/lua` (without `3rdparty/`) | 17,869 | 22,767 |
| of which `geyser/` | 6,440 | 8,640 |
| Files changed | | 37 (6,251 lines added, 21,709 removed; the removals are the default packages moving out) |

Per file, 4.22.0 to 5.1.2 lines: DB.lua 2,243 to 3,191; GUIUtils.lua 2,932 to 3,432; Other.lua
1,316 to 1,788; StringUtils.lua 217 to 411; TableUtils.lua 626 to 808; LuaGlobal.lua 172 to 380;
IDManager.lua 582 to 651; DateTime.lua 170 to 218; GeyserLabel 1,540 to 2,161;
GeyserAdjustableContainer 1,187 to 1,849; GeyserGauge 393 to 612; GeyserColor 173 to 373;
GeyserSetConstraints 160 to 335. Appendix C has every file.

**The default packages left the library.** `generic-mapper/`, `gui-drop/`,
`enable-accessibility/` and `stressinator/` moved to `src/packages/<name>/` as `.mpackage` plus
sources, joined by new ones: `mudlet-base-ui` (a starter UI: adjustable dock, map, tabbed chat,
gauges), `mudlet-tutorial`, `echo`, `run-lua-code`, `run-tests`, `deleteOldProfiles`, `mpkg`,
and game loaders (`CF-loader`, `MedBootstrap`, `icesus-loader`, `mg-loader`). They are not part of
`mudlet-lua` any more; we treat them as ordinary Mudlet packages that pkg/mpkg installs (and
mirror the ones we offer in waypointmu-packages).

**Will 5.1.2's library break on our wrappers?** The load order in `LuaGlobal.lua` is the same list
of files as 4.22 (no new file; `CoreMudlet.lua` is still documentation only and not loaded).
Outside `geyser/`, the library calls **no** C++ function that is new in 5.x (`setMapEnvironmentKit`
and friends appear only in `CoreMudlet.lua`'s documentation). **Mudlet's 5.1.2 Geyser calls 12 new
ones**: `setLabelAccessibleName`, `setLabelAccessibleRole`, `setLabelLiveRegion` and the 7 SVG
functions (GeyserLabel), `scrollUp` and `scrollDown` (GeyserMiniConsole). Until our Geyser adapter is
verified (2.9), worlds resolve `Geyser` to Mudlet's real module, so these 12 are needed from the
first day of the upgrade (U4): a label made by Mudlet's 5.1.2 Geyser fails today at the first
right-click menu (`setLabelAccessibleRole` is nil: all 241 Adjustable.Container specs fail on it,
1.4). What else
will change behaviour:

- `GUIUtils.lua`: element creation now asks `mudlet.nameTakenByOtherKind(name, kind)`, built on
  `windowType(name)`; ours already answers every kind (the inventory's note "main only" is stale,
  the code is right). Labels and other kinds can no longer share a name: our registry allows it
  today and must refuse it.
- `LuaGlobal.lua`'s `unzip` now checks `lfs.attributes(dest, "mode")`, refuses an empty
  destination, handles both lua-zip libraries (`get_num_files`/`stat` or `files()`), reads in
  1 MB chunks and rejects entries that climb out of the destination. Our `zip` shim must answer
  one of the two shapes; `lfs.attributes` must report directories under `/profile`.
- `LuaGlobal.lua`'s GMCP merge takes a non-table payload for a merge key as is.
- `DB.lua` (+948 lines) still sits on `luasql.sqlite3`; we provide it since 2026-12-03 as a thin
  shim over `store.Conn` (3.3), and Mudlet's DB.lua runs on it (DB_spec 415 of 417).
- `Other.lua`: new `pending.disarm`, `installPackageFromUrl`, translation loading, `getConfig` and
  `setConfig` wrappers; `table.load` no longer defaults to `_G`.
- `StringUtils.lua` gains `utf` helpers and `f` (interpolation) rework; `TableUtils.lua` gains
  `table.n_flatten`, `table.keys` and fixes. Language layer, no C++.

### 1.3 Spec files: what 5.1.2 adds

4.22.0 ships 24 spec files. 5.1.2 ships **108** (84 new) plus **116 fixture files** (101 packages,
5 maps, 8 archives, 2 images). New specs by area:

| Area | New spec files |
|---|---|
| Consoles by name (miniconsoles, user windows) | ConsoleClearByName, ConsoleClipboardByName, ConsoleCursorByName, ConsoleCursorPastLineEnd, ConsoleEdges, ConsoleFontsByName, ConsoleLinksByName, ConsoleScrollByName, ConsoleSelectionByName, ConsoleWrap, ConsoleWrapByName, EmptyBufferOps, BufferManipFuzz, MainConsoleEcho, SubConsoleEcho, SubConsoleGeometry, MoveCursorPastEnd, ReversedSelection, WrapIndentBounds, WrapWidth, ServerWrap, TBufferEncoding |
| Geyser | GeyserColor, GeyserCommandLine, GeyserContainer, GeyserGauge, GeyserHBox, GeyserVBox, GeyserMapper, GeyserMiniConsole, GeyserScrollBox, GeyserTextEdit, GeyserUserWindow, GeyserWindow |
| Windows | WindowGeometry, WindowSize, WindowVisible, ParentWindowChildren, CommandLine, TextEditSelection |
| Mapper and generic mapper | RoomDB, MapStyle, MapEnvironmentKit, MapFileAudit, MapSymbolPrivateUse, MapViewportLimits, BeforeMapWidget, zz_Mapper3DView, zz_MapperAreaGraph, GenericMapperEditGate, GenericMapperLabels, GenericMapperLines, GenericMapperMapLoad, GenericMapperMoves, GenericMapperStartMapping, GenericMapperSwedish, GenericMapperUtf8 |
| Protocols | MXP, MXPLinks, MXPTags, MxpParsing, MSP, Telnet, TelnetTriggerFuzz, ServerEncoding, Networking |
| Items and API contracts | Actions, AddonCommand, EnableDisableByName, TempItemOrder, TreeIndex, TreeLinkage, TriggerFlood, MudletObjectsApi, LuaApiContracts, HostApi, LuaGlobal, Package, AFreshProfile |
| Other | CursorShapes, Discord, Media, Spawn, STT |

They are far more about the C++ behaviour we re-implement than the 4.22 set was: a strong oracle
for our wrappers, and the main cost of the upgrade (fixing what they find).

### 1.4 Running the suites

Our harness: `go test ./lang/lua/mudlet -run TestSpecs -v` runs every `*_spec.lua` in
`lang/lua/mudlet/testdata/mudlet-lua/tests` with our busted-compatible runner (luassert 1.9.0, say
1.4.1) against the vendored library, and compares the per-test outcome with
`testdata/spec-results.txt` (`-update` records).

**4.22.0 today (run 2026-12-03, main 4c2048d): 464 pass, 110 fail, 8 pending**, the same as
14-mudlet-functions.md records: phase-1 files 313 / 9 / 8, phase-2 files 144 / 2 / 0, the rest
(DB, KeyBinds, Mapper) 7 / 99 / 0.

**5.1.2, trial run.** In a scratch copy of waypointmu (not the repo) with `testdata/mudlet-lua`'s
`lua/`, `tests/` and `translations/lua` replaced by 5.1.2's, the same command
ran with Mudlet's 5.1.2 Geyser still loaded (today's design). The whole suite hangs (the
harness has no per-test timeout), so each of the 108 files ran in its own process with a 45 s
limit:

| | Files | Pass | Fail | Pending |
|---|---|---|---|---|
| All 5.1.2 spec files | 103 reported, 2 timed out (ConsoleEdges, Miscallaneous), 3 harness errors (BufferManipFuzz, LuaGlobal, TelnetTriggerFuzz) | 2,167 | 3,796 | 303 |
| The 24 files that existed in 4.22 (now much longer) | 24 | 1,312 | 1,892 | 44 |
| for comparison, 4.22's versions of those 24 files | 24 | 464 | 110 | 8 |

Read with care: it is a first trial with no work done, and some numbers are one root cause:

- **Four files abort whole** and count one failure each: Alias and Trigger end in a Go nil-pointer
  panic inside our layer (recovered by the runner); GUIUtils and TableUtils exceed the Lua heap
  growth limit. Their 4.22 versions passed 3, 3, 95 and 64 tests, so the real number of passing
  tests is higher once these are fixed.
- **GeyserAdjustableContainer 0 / 241**: every case dies at `setLabelAccessibleRole` (new C++).
- **Mapper, RoomDB, Map*, MXP*, MSP, Telnet, Networking, Media, STT, Discord** test areas we have not
  built; they make up most of the failures (Mapper alone 558).
- **Areas we claim** (consoles by name, wrap, windows, UI, TextEdit, Geyser classes): UI 359 / 294,
  GeyserLabel 210 / 134, the Console*ByName files about 64 / 239, ConsoleWrap and WrapByName
  9 / 64, CommandLine 0 / 37, EmptyBufferOps 3 / 35. This is the U6 work.
- Encouraging: GeyserButton 31 / 0, GeyserColor 29 / 0, GeyserWindow 20 / 0, GeyserTextEdit 21 / 0,
  GeyserStyleSheet 28 / 0, GeyserContainer 125 / 4, DateTime 45 / 0, IDManager 125 / 5, StringUtils
  102 / 7, ConsoleSelectionByName 21 / 1, SubConsoleEcho 24 / 1.

How to run it properly (done in the upgrade, 1.6; item 4 waits for the resolver):

1. The runner gets a per-test timeout (a spec that waits on a C++ behaviour we stub, such as
   `waitForEvent`, must fail, not hang) and a `MUDLET_SPECS` filter to run one file.
2. Fixtures: the runner sets the spec's working folder so `tests/fixtures/...` resolves through
   vfs read-only.
3. The spec-file grouping (`phase1Specs`/`phase2Specs`) grows to the 108 files, sorted into the
   phases of section 6; files for areas we have not built (Mapper, MXP, Telnet, Discord, STT,
   Spawn) are recorded but not counted against the upgrade.
4. Each spec file runs twice: against `abi` plus Mudlet's real library (proves the abi), and
   against the default boot (proves `mudlet-compat/lib`; section 2.9).

### 1.5 Size of the upgrade

| Step | Work | Size |
|---|---|---|
| U1 | waypointmu-libs: `mudlet-lua` 5.1.2 package (+ translations); pin bump in testdata | 0.5 day |
| U2 | inventory regenerated: +75 rows (49 globals, 19 `stt`, 7 missing `mmcp`), stubs, 14's table | 0.5 day |
| U3 | return shapes and new optional arguments on the 54 changed functions we implement; name clash refusal between labels and other kinds | 2 days |
| U4 | the cheap new UI functions (window queries, scrolling, accessibility props, SVG props as no-ops on terminals, `waitForEvent`), which include the 12 Mudlet's 5.1.2 Geyser calls | 2 days |
| U5 | runner: per-test timeout, fixtures, file grouping; fix the four whole-file aborts (Go nil-pointer panic, heap limit); record the 5.1.2 baseline | 2 days |
| U6 | fix what the new console, window, UI and item specs find in phase-1/phase-2 areas (about 900 failing tests in those files in the trial, many sharing causes) | 2 to 3 weeks |
| | addon commands (9), mapper (10), media (3) | with their phases (section 6) |

**Estimate: about 1.5 weeks (7 to 8 working days) to be on 5.1.2 with no regression against today's
passing set, and another 2 to 3 weeks to pass the new specs in the areas we already claim.** Geyser is no longer
part of the upgrade: under the layer model below it becomes the cairn.ui and Geyser adapter work, sized in 2.11.

### 1.6 The upgrade, done (2026-12-03)

U1 to U5 are done, plus addon commands and a first pass of U6. Repositories:

- **waypointmu-libs**: `mudlet-lua` **5.1.2** (Mudlet-5.1.2 `f1ea385`: `lua/` and the whole
  `translations/lua`, unmodified), released as the signed `.wpk` `mudlet-lua-v5.1.2`, `owner.json`
  signed with registry-2026. The default packages are not part of it any more (they moved to
  Mudlet's `src/packages` in 5.0; they are Mudlet packages for pkg/mpkg). The registry entry
  (waypointmu-packages) names 5.1.2; its manifest was re-signed locally.
- **waypointmu**: the pinned test copy, `getMudletVersion` 5.1.2, the inventory at 663 rows, the
  functions below, the spec harness. Clients require `mudlet-lua ^5.1.2`.

**Bugs the audit found, fixed first** (each with a regression test): the Go nil-pointer panic of
the Alias and Trigger specs was gopher-lua's call stack running out inside a nested PCall (an alias
expanding into itself), which left the state without a frame: nested calls are now refused past 64
(`lua.ErrNestedTooDeep`) and aliases and fed triggers stop at Mudlet's 50 levels with Mudlet's
messages; the 7 missing `mmcp` stubs; the `windowType` row; one name per window across kinds,
with 5.x's refusals (no creator silently replaces another kind's window).

**Implemented (real) of the 75 new entry points**: the 8 window queries (already present, now in
the inventory), `scrollUp`/`scrollDown`, the 6 accessibility functions (element `label`, `role`,
new common `live` prop), the 7 SVG transforms (label image props the GUI draws; terminals ignore
them), the 9 addon commands (section 4.8), and `waitForEvent`, `pumpEvents`, `rearmLazyGlobals` in
Mudlet's test mode only, as Mudlet has them (a world's script never blocks the loop; test mode is
the spec harness). **Stubs**: the 11 mapper entry points (with the native mapper), the 3 media ones
(the whole media group is still stubbed). The 19 `stt` functions have inventory stubs; the
speech-to-text work (18-input-emoji-speech.md) landed on main alongside this upgrade and fills the
`stt` table over `speech.Manager` (`mudlet.STT`, an extension installed after the layer), so the
stubs answer only where speech to text is not built in. Appendix B: the 54 changed signatures were checked
against 5.1.2's bodies; most already matched (setters returning `true`, fractional borders,
`calcFontSize`'s two values, optional windows); changed were `scrollTo` (returns nothing),
`getFgColor`/`getBgColor` (the selection start, nothing when none), `isAnsiFg/BgColor` (refusals),
`getModulePath` (`nil, message`), `cut([window])` (implemented), `getLines` (5.x's ranges).

**The heap-limit question (U5).** GUIUtils and TableUtils did not hit a limit that is too low, and
the specs are not pathological: the whole spec file ran as one call, and the budget measured the
**process's** heap, garbage and other worlds included. Per test, the heaviest (`table.deepcopy` of a
30,000-node chain, `closestColor` scanning `color_table`) keep little but churn a lot. Two fixes:
the harness runs each test as its own call, and the budget now confirms a breach with a collection
(`runtime.GC`) before tripping, so only live growth counts (at most one collection per limit's worth
of allocation). 64 MiB stays the limit. What remains: the metric is process-wide, so two worlds
allocating at once still share it (the harness runs spec files one at a time for that reason).

**Results** (7,678 tests in 108 files): **3,063 pass, 4,377 fail, 5 errors, 233 pending**; phase 2
(the areas the upgrade claims: consoles, wrapping, windows, UI, labels, Geyser) 1,639 / 864 / 37.
No test that passed at 4.22 and still exists regresses. Per file, with the causes of what still
fails: 14-mudlet-functions.md, "Compatibility suite". Not reached in this pass: the rest of U6 (the
console-model, wrapping and command-line details the new console specs pin down, about 860 tests
in claimed areas), the corpus and equivalence work (P4).

**The spec-fix pass (U6, 2026-12-04; waypointmu v0.0.57 to v0.0.64).** The owner's review of the
numbers above asked for at least 95% in every claimed area, with each remaining failure a
deliberate, documented difference. Two steps:

1. The functions the specs leaned on, each a thin hook over a generic Client API added first
   (section 3 records which): the session group (charsets, an offline feed, disconnect, latency),
   profile settings (`world.ScriptSettings`), command lines (`head.InputLine`, real in both
   clients), the console buffer model (buffer size, timestamps, Mudlet's wrapped view), the item
   tree (`pkg/itemtree`: perm* items, findItems, toolbars and buttons), colour and AND/multi-line
   trigger conditions and engine stats (`trigger`), HTTP over `fetch.Gate`, luasql.sqlite3 over
   `store.Conn` (DB.lua runs: DB 415 of 417), zip extraction, image sizes; plus Lua 5.1's
   pattern matcher and two gopher-lua fixes in our fork (the and/or-into-a-local miscompile, the
   upvalues of a caught error), now pinned by commit (`github.com/itsnotyoutoday/gopher-lua`).
2. The behaviour differences, file by file (consoles, labels and windows, Geyser, GUIUtils, the
   Miscellaneous and Other stubs, error-message shapes, UTF-16 columns, Host::send's echo and
   `sysDataSendRequest`).

**Results** (7,682 tests in 108 files): **5,406 pass, 1,985 fail, 4 errors, 287 pending** (from
3,063 / 4,377 / 5 / 233). Phase 1 **2,700 / 151 / 27 (94.7%)**, phase 2 **2,378 / 122 / 40
(95.1%)**, packages 181 / 271 / 20, not built 147 / 1,445 / 200. No test that passed before
fails now. Per file, the files still under 95% with their reasons, and the full list of deliberate
differences (security rules, the multi-head design, gopher-lua limits): 14-mudlet-functions.md,
"Compatibility suite". Owner rulings applied on the way: Lua debug reflection behind
`lua_debug_reflection` (off by default), `mudlet_max_windows` 1000 by default with the UI rate not
counted while a package installs or loads, luasql.sqlite3 with one file per database in its
owner's namespace.

---

## 2. The four layers

### 2.1 The layers, bottom up

```
 TF scripts          JS packages                   Lua: user scripts and packages
     |                   |                        (WaypointMU Lua, Mudlet .mpackage)
     |                   |                                     |
     |                   |        +----------------------------+-----------------------+
     |                   |        | 4. Mudlet's real library (optional, unmodified)     |
     |                   |        |    mudlet-lua: LuaGlobal, GUIUtils, Geyser, DB ...  |
     |                   |        +----------------------+------------------------------+
     |                   |        | 3b. mudlet-compat/lib | Mudlet's Lua-library names: |
     |                   |        |  Geyser adapter, cecho family, string.split, db: ...|
     |                   |        +-----------------------+-----------------------------+
     |                   |        | 3a. mudlet-compat/abi: Mudlet's C++ names           |
     |                   |        |  createLabel, selectString ... (Go hooks + Lua shims)|
+----+-------+  +--------+------+ +-----------------------------------------------------+
| 2. cairn-tf |  | 2. cairn (JS) | | 2. cairn (Lua)                                      |
| key binds,  |  | cairn.ui ES   | |  cairn.ui (Geyser-like), cairn.chat, cairn.gauges,  |
| /ui macros  |  | classes, chat,| |  cairn.string/table helpers                         |
|             |  | gauges        | |       same classes, names, docs and tests as JS     |
+----+--------+  +--------+------+ +-----------------------------------------------------+
     +-------------------+--------+ 1. wpmu.* (Go): the native Client API, the real objects
                                  |  wpmu.ui wpmu.map wpmu.store/db wpmu.text wpmu.trigger|
                                  |  wpmu.console wpmu.gmcp wpmu.fs wpmu.media ...       |
                                  +-----------------------------------------------------+
```

Arrows point down only: a layer calls the layers under it, never above. Mudlet's real library (4)
calls `mudlet-compat/abi` (3a) exactly as it calls Mudlet's C++; `mudlet-compat/lib` (3b) calls
our standard library (2) and `wpmu.*` (1). Layer 3a's existing hooks are Go inside the Lua/Mudlet
binding (2.3): they sit beside `wpmu.*` in the binary but are registered only into Mudlet-compatible
Lua states.

| Layer | What | Language | Names | Ships as |
|---|---|---|---|---|
| **1. `wpmu.*`** | the native Client API, shared by TF, JS and Lua. Rule: anything JS or TF would also want goes here | Go | ours (`wpmu.ui.Label`, `wpmu.text.cecho`, `wpmu.map.path`) | the binary |
| **2. cairn** (our standard library, one per language) | thin, language-native classes and helpers over layer 1: **cairn.ui** (Geyser-like, 4.3), our versions of popular packages (cairn.chat for chat tabs, cairn.gauges, the mapper UI), and helpers a language lacks natively (Lua's string and table utilities). The Lua cairn and the JS cairn have the same modules, classes, method names, docs and one shared test suite (2.13); `cairn-tf` is TF's (default key bindings first) | Lua over layer 1; JS over layer 1; TF | ours, no Mudlet names | `.wpk` from waypointmu-libs (R6) |
| **3a. `mudlet-compat/abi`** (a role) | Mudlet's C++-side function names (`createLabel`, `selectString`, `sendGMCP`, ... 663 at 5.1.2). Today and by default: our existing **Go hooks** in the Lua/Mudlet binding, plus small **Lua shims** over `wpmu.*` for new or quirky ones. **Always loaded first** in a Mudlet-compatible Lua state, including when Mudlet's real library is used; never part of `wpmu.*` | Go hooks + Lua shims | Mudlet's | binary (Go hooks, only with Mudlet support) + `.wpk` (shims, part of `mudlet-compat`) |
| **3b. `mudlet-compat/lib`** | adapters for the names of Mudlet's Lua library: Geyser as a thin adapter over cairn.ui, the cecho family, `string.split`, `db:`, `IDManager`, ... Each module is loaded **only where Mudlet's real one is not chosen**, or the two would fight over the same globals | Lua over layers 1 and 2 | Mudlet's | `.wpk` (part of `mudlet-compat`) |
| **4. Mudlet's real library** | `src/mudlet-lua/lua/**`, unmodified, pinned to a Mudlet release; optional, downloaded on demand | Lua over 3a | Mudlet's | `mudlet-lua` `.wpk` (GPL-2.0-or-later, compatible with our GPL-3.0-or-later) |

**JS has a full cairn**, not only cairn.ui: every cairn module ships for Lua and JS (2.13). The
`wpmu-ui` JS library from 13-ui-api.md (classes over `ui._raw.wm.*`, waypointmu-libs, today
`~/.wpmu/libs/wpmu-ui/0.1.0/wpmu-ui.js`, referenced by `ui/wm/wm.go`) is the seed of the JS
cairn.ui; **proposed**: rename the library to `cairn` (JS) with `wpmu-ui` kept as a compatibility
alias for one release (not done here).

**Other platforms use the same shape.** A MUSHclient compatibility would be another `abi`
(MUSHclient's `world.*` functions as a pure-Lua `abi` over `wpmu.*`, the template of 2.3) and another `lib` (its Lua helpers) over the same
layers 1 and 2. Nothing below layer 3 knows which platform a script was written for.

### 2.2 Lua for C and C++ programmers

The load model in this document maps onto how a C program is built and linked:

| Lua | C / C++ equivalent |
|---|---|
| `_G`, the globals table | the program's symbol table |
| `require "x"` | `#include` plus link, done once (a second `require` returns the cached module) |
| `package.path` | the `-I` include path: the first directory with a matching file wins |
| load order | link order; the **last definition of a global wins** (no duplicate-symbol error) |
| `package.preload[name] = fn` | static linking: the module is in the image, no file lookup |
| functions the host registers (gopher-lua `SetGlobal`, our `wpmu.*`) | a DLL's exports |
| `if wpmu.supports("image") then ... end` | `#ifdef`, but checked at run time |
| `_ENV` / `setfenv` environments | namespaces, and the sandbox (a script sees only the table it was given) |
| one Lua state per world | one process: everything loaded into it shares one symbol table |

So "which Geyser does this world use" is a question of which file is found first on the include
path and linked once, and two Geysers in one state are a duplicate-symbol problem Lua will not
report: the later one silently replaces the earlier.

### 2.3 `mudlet-compat/abi`: a role, kept in Go

**`abi` is a role**: whatever provides Mudlet's C++-side names (`createLabel`, `selectString`,
`sendGMCP`, ... 663 at 5.1.2) to a Mudlet-compatible Lua state. It is not necessarily a Lua file.

- **The existing hooks stay in Go.** `lang/lua/mudlet` already registers them (157 `m.fn(...)`
  registrations plus table-driven ones; 236 functions implemented: 75 phase 1, 140 phase 2, 21 with
  packages; the rest stubs; 9,477 lines of non-test Go) and they pass the specs (464 / 110 / 8 at
  4.22). They stay **contained in the Lua/Mudlet binding**: registered only into a Mudlet-compatible
  Lua state, loaded only with Mudlet support, **never part of the core `wpmu.*` API**, never visible
  to TF, JS or native WaypointMU Lua.
- **New or quirky hooks** may be small **Lua shims over `wpmu.*`**, loaded first (before anything
  else in the state), when a Go hook would add Mudlet-shaped code to Go for no gain: argument
  reshuffling, return-shape changes between Mudlet versions (1.1), aliases. The 5.1.2 additions are
  mostly of this kind once `wpmu.*` has the capability (window queries, accessibility props, SVG
  props, scrolling).
- **Stubs** stay data (the inventory table), whichever side provides them.
- **Versioned with Mudlet's C++ API**: the role is versioned (`abi` 4.22, 5.1) by the function set and
  return shapes it provides (1.1), so a package can ask for `mudlet-compat/abi >= 5.1`.
- When a Go hook needs a capability `wpmu.*` lacks, the capability is added to `wpmu.*` generically
  and the hook calls it; Mudlet-specific state (the Mudlet window registry's naming quirks, `matches`
  globals) stays inside the binding.

**Optional refactor (not a phase): Go hooks to a Lua `abi`.** The pattern of a pure-Lua `abi` over
`wpmu.*`, with a private `wpmu._native.*` fast path only where profiling demands it, is kept as **the
template for future platforms** (a MUSHclient `abi`, 2.1). Moving Mudlet's existing Go hooks to it is
optional, worth doing only if the Go binding becomes a maintenance burden. If it is ever done:

```lua
-- mudlet-compat/abi/ui.lua (sketch of the pattern)
function createLabel(parent, name, x, y, w, h, fillBg, enableClickthrough)
  if type(parent) ~= "string" then  -- Mudlet's optional leading parent window
    parent, name, x, y, w, h, fillBg, enableClickthrough = "main", parent, name, x, y, w, h, fillBg
  end
  local ok, err = wpmu.ui.create("label", name, {parent = parent, x = x .. "px", y = y .. "px",
    width = w .. "px", height = h .. "px", fill = fillBg, clickthrough = enableClickthrough})
  if not ok then return nil, err end      -- Mudlet's "nil, message" convention
  return true
end
```

it would show these gaps in `wpmu.*` (generic, wanted by JS and TF anyway, and worth adding on their
own merits as the native API grows):

| Mudlet need (today inside lang/lua/mudlet) | Generic `wpmu.*` |
|---|---|
| console buffers with absolute line numbers, a user cursor, selection, current format, `getLines` | `wpmu.console`: named consoles with cursor, select, format, insert, replace, delete, read lines |
| one name namespace across element kinds (5.x refuses a label sharing a console's name) | `wpmu.ui.create/find/delete` by name, unique per world |
| label mouse events with Mudlet's mouse table | `wpmu.ui` events carrying the full mouse record |
| temp triggers with `expireAfter`, Mudlet's order, deferred cleanup while nested | `wpmu.trigger` options `expire`, `order`, nested-dispatch rules |
| permanent trees owned by packages (`items.go`, 971 lines) | `wpmu.items`: package-owned trigger/alias/timer/key trees, shared with TF and JS packages |
| links and popups with Lua functions or commands | `wpmu.echo` spans linked to a callback id or a command |
| `rex`, `yajl`; `io`/`lfs` confined to `/profile` | `wpmu.regex`, `wpmu.json`; `wpmu.fs` (vfs) |

Size if done: 4,000 to 5,500 lines of Lua, 2,500 to 3,500 lines of Go moved and generalised,
`lang/lua/mudlet` down to about 1,500 lines; 3 to 4 weeks; proof is the unchanged spec golden.

### 2.4 `mudlet-compat/lib`: adapters for Mudlet's library names

`lib` is one Lua module per Mudlet library module, each written over our standard library and
`wpmu.*`, providing that module's public API:

| Mudlet module (5.1.2 lines) | `mudlet-compat/lib` adapter | Built over |
|---|---|---|
| `StringUtils` (411), `TableUtils` (808) | `string.split/trim/starts/ends/title/cut/...`, `table.contains/keys/union/...`, `spairs`, `printTable`, `display` | layer 2 `cairn.string`, `cairn.table` |
| `Geyser` (`geyser/`, 8,640) | `Geyser.*`, `Adjustable.Container`: thin adapter (class tree, public fields, constructor options) | layer 2 cairn.ui (4.3), `wpmu.ui` |
| `GUIUtils` (3,432) | cecho family and every variant, gauges functions, `closestColor`, `showColors`, `createConsole` | `wpmu.text` (native colour tags), `wpmu.ui` |
| `DB` (3,191) | `db:create/add/fetch/update/delete/merge_unique`, query builders, `db:Timestamp` | `wpmu.db` (native query layer over `store`) |
| `Other` (1,788) | `registerAnonymousEventHandler` dispatch, `table.save/load`, `remember`, speedwalk, translations, `installPackage` helpers | `wpmu.on`, `wpmu.fs`, `wpmu.map.walk`, `wpmu.pkg` |
| `IDManager` (651) | named handlers, timers, triggers | `wpmu.on`/`wpmu.timer`/`wpmu.trigger` with ids |
| `DateTime` (218), `DebugTools` (110), `GMCP` (156) | `datetime:parse`, `shms`, `display`, `printError`, `gmod` | layer 2, `wpmu.gmcp` |
| `KeyCodes` (330), `CursorShapes` (27), `TTSValues` (9) | the constant tables (values are facts, listed from the API) | data |
| `LuaGlobal` (380) | the load sequence itself, `unzip`, GMCP merge helper | the resolver (2.6) and `wpmu.fs` |

Size: **5,000 to 6,500 lines of Lua** for all of it (Mudlet's loaded library is about 20,100 lines:
11,500 outside `geyser/` plus Geyser's 8,640). Mudlet's own spec files are its acceptance test,
module by module (1.4). Constraint: an adapter must provide **everything Mudlet's other, unmodified
modules call in it**, because a world may mix them (2.6): for example Mudlet's real `GUIUtils` calls
`Geyser.Color.parse`, so our Geyser adapter must provide `Geyser.Color` with the same results
(GeyserColor_spec is the oracle).

What depends on Geyser outside `geyser/` (5.1.2), and how it keeps working on the adapter:

| Dependent | What it uses | How |
|---|---|---|
| `GUIUtils.lua` (Mudlet's) | `Geyser.Color.parse` in `getHTMLformat` and in `closestColor`'s search | the adapter's `Geyser.Color`, a binding to `wpmu.text`'s colour parser |
| `LuaGlobal.lua` (Mudlet's) | `dofile`s the 21 `geyser/*.lua` files in its list | in a mixed world the resolver's load order replaces LuaGlobal's (2.6); in an all-Mudlet world LuaGlobal runs as is |
| `Other.lua` | `loadTranslations("AdjustableContainer")` | the adapter loads the same keys from the shipped `translations/` |
| `mudlet-base-ui` (5.x starter UI) | `Adjustable.Container` (2), `Geyser.Label` (5), `Geyser.MiniConsole`, `Geyser.Gauge`, `Geyser.Mapper` | the adapter; a primary fixture |
| `gui-drop` | Adjustable containers (22 references), `Geyser.Label` | the adapter; fixture |
| `generic_mapper` | one `Geyser.Mapper:new` | the adapter over the map widget (placeholder label until the mapper exists) |
| `mudlet-tutorial` | 24 Geyser references | the adapter; fixture |
| packages generally | `Geyser.windowList`, `hideAll/showAll`, `Geyser.add`, subclassing by `:new` | provided |

A package that mixes Geyser with the plain functions (`Geyser.Label:new{name = "hp"}` then
`setLabelStyleSheet("hp", ...)`) works because both end at the same named `wpmu.ui` element.

### 2.5 What a package declares

Load layers are declared **per package** and resolved by the package manager, like npm or NuGet;
nobody edits a world's load order by hand.

Packages come from our registry (signed `.wpk`, 11-package-repository.md), third-party sources (the
same format and signing rules, 11 "Registry sources") or Mudlet's package repository (11 "Mudlet's
repository as a second, read-only source"; installed by pkg/mpkg). A `.wpk` manifest
(`manifest.json`, 11 "manifest.json" and "The owner manifest") gains one field under `needs`:

```json
"needs": {
  "engine": "^0.1.0",
  "features": ["gmcp", "ui.bind"],
  "lua": {
    "mudlet-compat/abi": ">=5.1",
    "Geyser": "wpmu",
    "DB": "any",
    "GUIUtils": "mudlet|wpmu"
  }
}
```

- `needs.lua` keys are **library modules**: `mudlet-compat/abi` (a version range, the Mudlet C++ API
  level), our layer-2 modules (`cairn`, `cairn.ui`) with ranges, and Mudlet library module
  names (`StringUtils`, `TableUtils`, `DB`, `Geyser`, `GUIUtils`, `Other`, `IDManager`, `DateTime`,
  `DebugTools`, `GMCP`, `KeyCodes`, `CursorShapes`, `TTSValues`).
- A module's value is the implementations the package accepts: `wpmu` (our `mudlet-compat/lib`
  adapter), `mudlet` (Mudlet's real module), a list `mudlet|wpmu`, or `any`; optionally with a
  version (`mudlet@>=5.1`). A module not listed is not needed.
- Native WaypointMU Lua packages normally need only `cairn` and `cairn.ui`, and no Mudlet
  module at all.
- **Mudlet `.mpackage` files have no such manifest.** pkg/mpkg assigns a default on install: `abi`
  at the installed Mudlet API level and `any` for every Mudlet module. The user can override it per
  package (right-click in the package manager: "Use Mudlet's Geyser for this package", "Use Mudlet's
  library for this package"). The override is stored in **our install record next to the package**:
  a new `needs` field in `pkg/mpkg`'s `Record` (`<data>/packages/<world>/index.json`), so it survives
  upgrades of the package and is never written into the package's own files.
- The player's own scripts (`/lua`, `/loadlua`, the world's script folder) are one more participant
  with `any` needs unless the player sets them.
- Dependencies between packages stay as 11 defines them (`deps`, flat resolution, cycles refused);
  Mudlet packages' `config.lua` `dependencies` field (shown by pkg/mpkg today) is read as `deps`.

### 2.6 The resolver: one load order per world

When a world loads, and whenever its packages change, the package manager resolves **all enabled
packages' needs** into one load order.

1. **Collect** the participants: every enabled package of the world (pkg/mpkg's world index) and
   the player's scripts, each with its needs: manifest, else install-record override, else the
   kind's default (2.5).
2. **`abi`**: intersect the ranges; pick the highest installed `mudlet-compat/abi` inside it. An empty
   intersection is a conflict.
3. **Each library module**: intersect the accepted implementations. If the intersection holds one,
   use it. If it holds several (`any`, or `mudlet|wpmu`), the default is decided by **verified
   equivalence** (2.9): ours (`wpmu`) when the compatibility table marks the module verified (✅)
   against the Mudlet version the participants target, otherwise Mudlet's real module. A package
   whose needs target a newer Mudlet than we have verified for a module (`mudlet-compat/abi: ">=5.2"`
   while `Geyser` is verified only against 5.1.2) gets Mudlet's real module for that module
   automatically. An empty intersection is a conflict. When Mudlet's real module is chosen and the
   `mudlet-lua` library is not installed, the package manager offers to download it (R6 consent).
   mudlet-lua is never offered at start: it is an on-demand library, asked for when a Mudlet
   package is installed (which library it runs on, Mudlet's recommended) or a world that needs it
   loads (25 4.5).
4. **Cross-module check**: some implementation pairs are known not to work together (Mudlet's real
   modules call each other's internals in places). `mudlet-compat` ships a small compatibility table,
   tested by running Mudlet's specs on each mixed pair; a resolution that hits a refused pair is a
   conflict. Today's known requirement: Mudlet's `GUIUtils` needs `Geyser.Color`, which both Geysers
   provide.
5. **Order**: `mudlet-compat/abi`; then our standard library (layer 2) when any `wpmu` module or
   native package needs it; then the library modules **once each, from their chosen implementation,
   in Mudlet's `LuaGlobal.lua` order** (Inspect, StringUtils, TableUtils, DebugTools, DateTime, DB,
   Geyser, GUIUtils, Other, GMCP, KeyCodes, CursorShapes, TTSValues, IDManager); then packages in
   dependency order, ties broken by install order (as Mudlet does); then the player's scripts. When
   every module resolves to `mudlet`, Mudlet's own `LuaGlobal.lua` is run instead of our list, so an
   all-Mudlet world boots exactly as Mudlet does.
6. **Write** the result.

**Search paths.** Each chosen module is found through the state's `package.path` (the `-I` order of
2.2): the resolver puts the chosen implementation's folder first for that module. A Mudlet module is
a filtered view of the `mudlet-lua` folder that exposes only the chosen files (`DB.lua`, or the 21
`geyser/` files for `Geyser`), like an include directory holding only the headers you want, so a
`wpmu` choice for the other modules cannot be shadowed.

**Where the result lives.** The resolved manifest is a generated artifact,
`<data>/packages/<world>/runtime.lock.json`, next to pkg/mpkg's `index.json`:

```json
{
  "schema": 1,
  "inputs": "sha256 of the enabled records and their needs",
  "states": [
    {
      "id": "main",
      "abi": "mudlet-compat/abi@5.1.2-1",
      "modules": { "StringUtils": "wpmu@1.0.0", "Geyser": "wpmu@1.0.0", "DB": "mudlet@5.1.2" },
      "path": ["mudlet-lua@5.1.2[DB.lua]", "mudlet-compat/lib@1.0.0", "cairn@1.0.0"],
      "load": ["mudlet-compat/abi", "cairn", "StringUtils", "TableUtils", "...", "pkg:GUIFlex", "pkg:my-gauges", "user"]
    },
    { "id": "pkg:strict-ui", "isolated": true, "abi": "...", "modules": { "Geyser": "mudlet@5.1.2" }, "load": ["..."] }
  ]
}
```

It is regenerated when its `inputs` hash changes, read at world start (no resolution on the hot
path), and shown read-only in the Preferences explorer (2.7). It is to the world what `libs.lock`
(11 "Libraries") is to the client.

**Conflicts** are detected **at install** (and on enable, on an override, on an upgrade), by a dry
resolution before anything changes. The world has one shared Lua state, so when one package insists
on Mudlet's Geyser and another on ours, the user is offered:

- **(a) one implementation** for the world, when every package involved accepts it (one says
  `mudlet|wpmu`, the other `mudlet`: use Mudlet's for all), with a note of what changes for the
  others;
- **(b) isolation**: the stricter package runs in **its own Lua state** with its own resolved
  manifest (the second entry under `states`), sharing no globals with the world's other packages. It
  still shares the world's windows (names stay unique per world), events (Mudlet's `raiseEvent`
  crosses states through the engine's event bus, arguments copied as in 5.3) and cross-language
  exports (5);
- **(c) cancel.**

The choice is stored in the install record (`isolated: true`). Isolation suits self-contained
packages; a package that glues into another's globals (docking its gauges into GUIFlex's
containers) cannot be isolated from it, which the explorer says when the user tries.

Why per world and not per package by default: Mudlet packages in one Mudlet profile (our world) share one Lua state and
glue together through globals, so they must agree on one Geyser. Isolation is the exception the
resolver offers, not the rule.

#### 2.6a The resolver, as built (P3, 2026-12-04)

Code: `pkg/resolve` (the resolution itself, pure: no files, no worlds), `pkg/mpkg/runtime.go`
(participants, environment, `runtime.lock.json`, load order, dry runs), `lang/lua/mudlet/modules.go`
(the layer loads the resolved modules).

- **Participants.** Every Lua package active in the world (Mudlet packages and `.wpk` packages
  with `lang: "lua"`; enabled, not breached, not suspended), in world order, then the player's
  scripts (`user`, accepting anything and constraining nothing). JS realms resolve their own imports
  (25 4.4) and TF has no modules, so neither takes part.
- **Needs, most specific last** (25 4.1): the package's own (a `.wpk` manifest's `needs.lua`, now a
  field of `pkg.WPKManifest` with `deps`, copied onto the library version as `needs_lua` and `deps`
  at install; a Mudlet package's default: `mudlet-compat/abi` `>=5.1.2` and `any` for every module),
  then the library entry's override, then the world's (`NeedsOverride`: `mode` `mudlet` or `wpmu`
  sets every module, `isolate` isolates, `lua` entries set single modules). Short versions are
  allowed in ranges (`>=5.1` is `>=5.1.0`).
- **Modules resolved.** As soon as one participant needs the Mudlet layer (a Mudlet package, or
  `needs.lua` naming the abi or a Mudlet module), **all 14 modules** of LuaGlobal.lua's list are
  resolved (Inspect included), each from its chosen implementation: Mudlet's modules call one
  another, so a state never holds part of the library. A module a participant does not list does not
  constrain it. `resolve.ModuleFiles` maps each module to its files under `mudlet-lua/lua/`; a test
  checks it against the pinned LuaGlobal.lua, file for file and in order.
- **Defaults (2.9).** Ours is *present* when the `mudlet-compat` library is installed (libs.lock)
  and holds `lib/<Module>.lua`, and *verified* when `mpkg.VerifiedModules` marks it (against
  `mpkg.VerifiedAgainst`, 5.1.2). Where both are accepted: ours when present and verified against the
  targeted Mudlet version (the chosen abi level), else Mudlet's, with the reason ("Mudlet's: ours is
  not built yet", "... partial at 5.1.2", "... verified against Mudlet 5.1.2, the packages target
  5.2.0", "Mudlet's: GUIFlex requires it", "ours, verified against Mudlet 5.1.2"). `lua_force_mudlet`
  arrives through `mpkg.Options.ForceMudlet` (the client reads the world setting).
- **Today** nothing of ours is built (`mudlet-compat` does not exist, `VerifiedModules` is empty),
  so every module resolves to Mudlet's, `lua_global` is true, and every world boots Mudlet's own
  LuaGlobal.lua exactly as before P3. A package that accepts **only ours** for a module waits, with
  "X requires WaypointMU's own Geyser, which is not built yet (Mudlet's is the only one; /package
  needs X mudlet)"; the world's other packages still run. When a chosen module is Mudlet's and
  mudlet-lua is not installed the state says `download_mudlet` (mpkg's `EnsureLua` offers it, 25
  4.5).
- **Admission, first come.** Packages are admitted in load order (dependencies first, then world
  order); one that cannot join the resolution of the packages before it (no implementation all
  accept, ours missing, the abi, a refused pair, a missing cairn, a hard dependency that is not
  active or waits, a dependency cycle) **waits**, with the reason, and the rest resolve. So the
  package installed or activated later is the one that waits, as the dry run at activation would have
  said. An isolated package resolves alone, into its own state. `.wpk` `deps` are hard; Mudlet's
  `config.lua` `dependencies` only order the load (Mudlet shows them and does not enforce them), a
  missing one is a note in the lock.
- **The lock.** `<data>/packages/<world>/runtime.lock.json`: `schema`, `inputs` (sha256 of the
  participants with their resolved needs and of the environment), `states` (per state: `id`,
  `isolated`, `mudlet` (whether a package needs the layer), `abi`, `modules`
  (`"Geyser": "mudlet@5.1.2"`), `reasons`, `by` (the packages that constrained each module, for `/lib
  why`), `lua_global`, `path` (`mudlet-lua@5.1.2`, or `mudlet-lua@5.1.2[StringUtils,...]` when mixed,
  `mudlet-compat/lib@x`, `cairn@x`), `load`, `packages`, `download_mudlet`), `waiting` (package,
  reason, conflict) and `notes`. It is resolved again only when `inputs` changes (kept in memory
  too), and not written for a world with no Lua package.
- **Loading.** `Manager.Attach` loads the shared state's Lua packages in the resolved order (in the
  places the world order gives Lua packages; JS and TF packages keep theirs) and skips the waiting
  ones; every other load (`Enable`, install, link, activation, update) checks the resolution too, and
  `ActivationState` shows `waiting` with the reason. The Mudlet layer asks its package host
  (`ModulePlanner`, the Manager's `LuaRuntime`; or `Options.Modules`) for the shared state: all
  Mudlet's, LuaGlobal.lua runs unchanged; mixed, LuaGlobal.lua still runs (its preamble and order are
  Mudlet's) but each file of a module resolved to ours is replaced by `mudlet-compat/lib/<Module>.lua`,
  run once at the module's first file, chunk `@/mudlet-compat/lib/<Module>.lua`. Mudlet's files are
  never changed.
- **Dry runs** (nothing applied, nothing written): `Manager.DryActivate(world, id)` and
  `Manager.DryNeeds(world, id, override, oneWorld)` return `resolve.Dry`: whether it joins, the
  conflicts, the offers left (`isolate` when it resolves alone, `cancel`), and the changes to the
  other packages' modules ("Geyser: wpmu@1.0.0 to mudlet@5.1.2 for GUIFlex"). Doc 25 phase G puts
  them in the activation dialog and the Runtime section.
- **What changed for users.** Nothing while nothing of ours is built, with two exceptions: a Mudlet
  package switched to WaypointMU's own library (`/package needs X wpmu`) now waits in every world,
  also one another package already runs Mudlet mode in (it used to run there on Mudlet's library,
  against the install message); Lua packages load dependencies first.
- **Not in P3 yet:** isolated states at run time (an isolated package is resolved and recorded in
  its own state, but loads into the world's shared state until the isolated-state runtime and its
  event bridge exist); the package-manager reasons and overrides, the Preferences explorer and
  `/lib show|why` (the lock holds what they show; 25 phase G); the conflict dialog (G); the
  compatibility table `compat.json` with refused pairs (P4; `resolve.Env.Refused` takes it); the
  filtered read-only view of mudlet-lua for packages' own `dofile`s (25 phase J); global packages'
  locks (25 4.2); the `mudlet-compat` library itself (P5, P9).

### 2.7 What the user sees

- **Package manager** (GUI Packages tab, `/package` in wpmu): each package shows the implementations it
  resolved to and, for each default, **the reason from the compatibility table** ("Geyser: ours,
  verified against Mudlet 5.1.2" or "DB: Mudlet's, ours is partial at 5.1.2"); the user can always
  switch a package or a module to the true Mudlet library. Right-click to override its needs ("Use Mudlet's library", "Use Mudlet's Geyser",
  "Run isolated", "Reset to the package's own needs"). Every change runs the resolver and shows the
  new resolution (and any conflict) before applying; applying reloads the world's scripts.
- **Preferences > Scripting > Libraries**: a library and object explorer showing each world's
  resolved manifest (modules, implementation, version, which packages asked for what, isolated
  states), with a drill-down into the classes and functions each layer exposes (native or Lua,
  signatures from the binding tables) and the compatibility table with its evidence (2.9).
- **wpmu**: `/lib show [world]` prints the resolved manifest; `/lib why <module>` says which packages
  constrained it; `/package needs <pkg> <module>=<impl>` sets an override.
- **Settings** (replacing the earlier `lua_profile` proposal): none per world by default; defaults come
  from the compatibility table and overrides are per package. One escape hatch for support:
  `lua_force_mudlet=<module,...>|all` per world forces Mudlet's real modules regardless of the
  table.

### 2.8 Why our own Geyser, and the rest of our own library

Mudlet's Geyser computes pixels in Lua and pushes them through `moveWindow`/`resizeWindow`; on our
heads every layout is fixed pixels rounded to cells, never reflowed per display
(14-mudlet-functions.md, "Approximations"). Our model solves layout per head in Go, so the same
package lays out properly in the GUI, in a terminal and for a screen reader, and JS and TF use the
same objects. The same argument applies to `cecho` (one colour parser for every language) and `db:`
(one query layer over `store`).

### 2.9 Verified equivalence: when our module is the default

Our clean-room module is the default for a Mudlet library module **only when it is verified against
a stated Mudlet version**. Unverified, Mudlet's real module is the default, and the user can always
choose Mudlet's real module anyway.

**The observation point.** Both implementations end in the same place: Mudlet's real Geyser goes
through `mudlet-compat/abi` to `wpmu.*`; our adapter calls `wpmu.*` directly. So one harness can run
identical scripts on both and compare two things:

- **(a) the native window tree**: windows and elements, kind, name, parent, geometry (solved at a
  fixed head size, both px and cells), style after `ui/qss` parsing, text runs, visibility, z-order;
- **(b) the Lua-visible state**: the fields of the objects a script holds (public fields, walked
  recursively to a fixed depth, functions compared by identity of name), return values of every call,
  the events fired (name and arguments, in order), and errors (raised or `nil, message`, message
  text).

For modules without UI (`DB`, `StringUtils`, `IDManager` ...) (b) is the whole comparison, plus the
SQLite contents for `DB`.

**The five verification layers.**

| # | Layer | What it does | How |
|---|---|---|---|
| 1 | **Mudlet's specs** | Mudlet's own spec files for the module at version X, run against ours | the TestSpecs runner (1.4) in the default boot |
| 2 | **Line coverage of Mudlet's own module** | run the same specs against Mudlet's real module and record which of **its** lines ran; uncovered lines are behaviour nobody has verified, so we write tests for them (ours, kept in `mudlet-compat`'s test data) until coverage reaches the bar | a gopher-lua line hook (`debug.sethook(fn, "l")`, which our Lua exposes to the harness only) keyed by chunk name and line |
| 3 | **Differential fuzzing** | random API sequences against both implementations, compared after **every** step: nesting, constraint strings (px, %, c, sums, negative edges), main-window resizes, hide/show/move/resize, echo and stylesheets, subclassing, deletes; on a difference the sequence is **shrunk** to a minimal reproduction | a generator per module (Lua tables describing calls and argument grammars), a fixed seed corpus checked in so every run is replayable (`seed`, `index`), shrinking by dropping and simplifying steps (delta debugging) |
| 4 | **Real-package corpus** | the top ~100 packages of Mudlet's repository by downloads, plus GUIFlex and demonnic's MDK (and Mudlet's own `mudlet-base-ui`, `gui-drop`, `mudlet-tutorial`, `generic_mapper`), installed in a headless world and driven by a **recorded game session** replayed through the line pipeline (lines, GMCP, prompts) | pkg/mpkg install, the engine's replay input, comparison (a)+(b) at checkpoints (after load, every N lines, after resizes) |
| 5 | **API surface diff** | by introspection: classes, methods, inheritance chains, default field values of a freshly constructed object of each class, module-level globals added | a walker over the globals before and after loading each implementation; differences either fixed or listed as **intentional** with a reason |

**The bar for ✅ (verified against Mudlet X):**

- 100% of Mudlet's specs for the module at X pass (pending stays pending);
- line coverage of Mudlet's module at X by specs plus our added tests at about 90% or more, the
  remaining lines listed and judged (dead code, Qt-only paths);
- zero differences over a large fixed fuzz budget (for example 100,000 sequences per module from the
  checked-in seeds);
- a clean corpus run;
- an empty surface diff, or only documented intentional differences.

Anything short of that is **partial** (with the failing gate named), and Mudlet's real module is the
default. A module that is absent from ours is **missing**.

**Gates on a new Mudlet release.** On each Mudlet release we rerun all gates against the new version.
A module **regains ✅ only after passing again**; until then the table says "verified against 5.1.2,
partial against 5.2.0", and a package that targets 5.2 gets Mudlet's real module for it (2.6 step 3).

**Running Mudlet's real library for comparison (no CI; local runs, owner's rule).**

- `go test ./lang/lua/mudlet/compat -run TestEquivalence` (new) builds two Lua states per case from
  the same seed: state A boots `abi` + Mudlet's real module (the pinned `mudlet-lua` copy in test
  data, unmodified); state B boots `abi` + our standard library + our adapter. Both attach to a
  **fake head** of a fixed size (1600x900 px and 80x24 cells) so the window tree is deterministic,
  and to a fake clock so timers fire in the same order.
- Flags: `-module Geyser`, `-mudlet 5.1.2`, `-fuzz 100000`, `-seed`, `-corpus <dir>`, `-coverage`.
  A failure prints the shrunk sequence as a ready-to-paste Lua test.
- The corpus run (layer 4) is a separate `-tags corpus` test because it downloads packages into a
  cache (pinned by sha256 in a corpus list) and takes minutes.
- `make equivalence` runs everything for the release review; nothing runs on GitHub (no Actions).

**The compatibility table** ships with `mudlet-compat` and is versioned with it (waypointmu-libs,
`mudlet-compat/compat.json`; the human-readable copy is generated into `COMPAT.md`). A new
`mudlet-compat` release is cut when a row changes.

```json
{
  "schema": 1,
  "modules": {
    "Geyser":      { "verified": "5.1.2", "status": "verified", "evidence": "equivalence-5.1.2.txt" },
    "StringUtils": { "verified": "5.1.2", "status": "verified" },
    "DB":          { "verified": null,    "status": "partial", "failing": ["fuzz", "coverage 71%"] },
    "GUIUtils":    { "verified": "4.22.0", "status": "partial", "against": "5.1.2", "failing": ["specs 12"] }
  },
  "pairs_refused": []
}
```

`evidence` names the recorded harness output (spec results, coverage, fuzz budget and seeds, corpus
list and hashes, surface diff) kept next to the table, so a ✅ can be checked later.

**Limits** (what the method does not prove):

- It compares against **Mudlet's library on our abi**, not against the real Mudlet application. Pixel
  values that come from Qt (font metrics, `calcFontSize`, label size hints, wrapping by pixel width)
  come from our abi in both runs. An **occasional manual comparison with the real Mudlet app** (the
  same fixture packages, screenshots and printed object fields side by side) covers that, once per
  release review.
- **Private fields** (underscore names, locals in closures) are not compared; packages that read them
  are found by the corpus and handled case by case.
- **Timing-dependent event order** (two timers due in the same tick, resize events coalesced by Qt)
  is compared as a set where Mudlet's own order is not defined.
- A gate can only find what the specs, the fuzz grammar and the corpus exercise; the coverage layer is
  how we see what they miss.

**Effort.** Harness (two states, fake head and clock, tree and state comparison, report): 1.5 to 2
weeks. Fuzzer (generators for Geyser first, then GUIUtils/DB/StringUtils/TableUtils, shrinking, seed
corpus): 1.5 weeks for Geyser, then 2 to 3 days per further module. Coverage hook and report: 2 days.
Corpus tooling (download list, recorded session, checkpoints): 1 week. Surface diff: 2 days. About
**5 to 6 weeks** in all, built alongside the first adapter (Geyser).

### 2.10 Keeping compatible while Mudlet's library changes

Geyser's history (commits touching `src/mudlet-lua/lua/geyser`): about 6 in 2024, about 10 in
2025, about 4 in January to July 2026, then about **80 in August to November 2026** (the 5.0 and
5.1 burst). Of those 80: **61 fixes**, mostly to its own Qt and pixel layout code, which has no
counterpart in ours; **13 improvements** (speed, screen reader); **5 additions** (for example
`Geyser.List`, and adjustable containers that move but do not resize). `Geyser.List` and
`Geyser.ListItem` are on Mudlet's development branch after 5.1.2, with their own specs.

The agreed process (owner):

- **A review per Mudlet release, at least twice a year.** Every Geyser commit since the last
  review is sorted into one of three: **API addition** (port it to the Geyser adapter, and to cairn.ui (Go first) if it is a capability: new class, method,
  field, constructor option), **behaviour change** (check it against the specs; change ours if the
  spec says so), **internal fix** (skip). The sorted list is kept in waypointmu-libs as
  `mudlet-compat/REVIEW-<mudlet tag>.md`.
- **Gates:** the review ends by rerunning the verification gates of 2.9 for every module at the new
  version (Geyser: 12 new spec files in 5.1.2 plus GeyserLabel, GeyserButton,
  GeyserAdjustableContainer, GeyserStyleSheet from 4.22). A spec that inspects Mudlet's internals
  rather than the public API (Qt pixel values, private fields) is recorded as "internal" with a
  reason, once. The same review sorts commits to the rest of `src/mudlet-lua/lua` and to
  `TLuaInterpreter*.cpp` (the latter feed `abi`).
- **Fixtures** (the corpus of 2.9, layer 4): real packages, installed by pkg/mpkg into a headless world, laid out at two head
  sizes (a 1600x900 GUI and an 80x24 terminal), with the resulting window tree compared with a
  golden: `mudlet-base-ui`, `gui-drop`, `mudlet-tutorial` and `generic_mapper` (Mudlet's own),
  GUIFlex, and demonnic's MDK (EMCO, SUG, gauges, TextGauge, LoggingConsole). Third-party fixtures
  are pinned by sha256 in the test data with their licences.
- **Never** a merge of Mudlet's code into ours, and never both implementations of a module in one Lua
  state.

### 2.11 The clean-room process, and sizes

Both projects are GPL (Mudlet GPL-2.0-or-later, ours GPL-3.0-or-later), so copying would be lawful:
**strict clean-room is not legally required**. Its value is **design independence**: our modules are
thin layers over a native model, not a pixel engine, and working from Mudlet's source would import
the design we are replacing. The process, per `mudlet-compat/lib` module (Geyser first):

1. **Spec writer** (a separate agent or person) writes a **behaviour spec per class**, with no code:
   constructors and options, public fields and their defaults, methods, events and their order,
   errors. Sources: Mudlet's wiki documentation and ldoc signatures; Mudlet's spec files; **black-box
   probing of Mudlet's real module running on our `abi`** (recorded question-and-answer probes, e.g.
   "a VBox of three labels with stretch factors 1, 2, 1 in a 300 px container: what are their y and
   height?", "which events fire, in which order, on a main-window resize?"; the probe scripts and
   answers are kept as test data and replayable); and the introspection surface diff (2.9, layer 5)
   for the exact class and field surface.
2. **Implementer** (a different agent or person) builds our adapter over cairn.ui from the
   behaviour spec plus the black box (they may run probes of their own). **The implementer may read
   Mudlet's source as a point of reference** (owner, 2026-12-03), for instance to settle what an edge
   case does, but **prefers our own design**: our classes stay thin layers over the native model,
   and no function body is copied.
3. **Iterate with the differential harness and fuzzer** (2.9) until the ✅ bar: each difference either
   **updates the spec** (the spec was wrong or silent; the spec writer amends it from a new probe) or
   **fixes our code**.

Rules that hold throughout: keep names, argument orders, defaults and error messages that packages
rely on, because those are the API; do not copy function bodies; review notes record where each
spec statement came from (doc, spec file, probe id).

Owner decision (7.4, decided 2026-12-03): **yes, as a point of reference.** The implementer may
read Mudlet's source, preferring our own (better) design; a reading that settles a question is
noted in the review notes like any other source of a spec statement.

**Size.** Mudlet's Geyser at 5.1.2 is **8,640 lines** (5,747 without comments and blank lines),
about **413 functions** across 21 files; the largest are GeyserLabel (2,161), the
AdjustableContainer (1,849), MiniConsole (697), Gauge (612) and Container (510). Most of that is
work that moves into Go (constraint solving, pixel layout, stylesheet assembly, gauge drawing,
adjustable title bars and resize handles). Estimates: cairn.ui **300 to 500
lines per language** (2.14; the earlier 1,500 to 2,000 moved into Go); the Geyser adapter in `mudlet-compat/lib` (class tree, public fields, constructor
option handling, forwarding to the framework) **1,000 to 1,500 lines**; together a quarter to a
third of Mudlet's Geyser, plus about 1,500 to 2,500 lines of Go in `ui/wm` for what the native
model gains (section 4).

### 2.12 Wording for 01-decisions.md (applied 2026-12-03)

Accepted by the owner and applied to R5, with two changes: the clean-room implementer may read
Mudlet's source as a point of reference, preferring our own design (2.11); layer 2 is cairn, in
every language. The proposal was:

> Mudlet compatibility is a layer on WaypointMU's platform. Four layers: (1) `wpmu.*`, the native
> Client API in Go, shared by TF, JS and Lua; (2) our standard Lua library, with our own names
> (helpers, our UI framework, our versions of popular packages); (3) `mudlet-compat`, ours, in two
> parts: `abi`, Mudlet's C++-side function names (the existing Go hooks,
> contained in the Lua/Mudlet binding and registered only into Mudlet-compatible Lua states, never
> part of `wpmu.*`, plus small Lua shims over `wpmu.*` for new or quirky ones; always loaded first),
> and `lib`, adapters for the names of Mudlet's Lua library over layers 1 and 2; (4) Mudlet's real Lua library
> (`src/mudlet-lua/lua/**`, GPL-2.0-or-later), vendored unmodified, pinned to a Mudlet release,
> optional and downloaded on demand (R6). `mudlet-compat/lib` is written clean-room, from Mudlet's
> documented API, specs and black-box probes, not from Mudlet's source. Packages declare the layers and module implementations they
> need; the package manager resolves one load order per Lua state, per world (16-standard-library.md).
> For each Mudlet library module, ours is the default only when verified equivalent to Mudlet's at a
> stated Mudlet version (Mudlet's specs, line coverage, differential fuzzing, a package corpus and an
> API surface diff); otherwise Mudlet's real module is the default, and a user can always choose
> Mudlet's. Mudlet's specs remain the compatibility suite. Amends the 2026-12-02 text, which ran
> Mudlet's whole library on Go wrappers registered under Mudlet's names: those wrappers stay as `abi`;
> Mudlet's library becomes optional.

Reason cell: "one platform under every language; Mudlet's names cost nothing below layer 3; Mudlet's
own library stays one click away and is the oracle for ours". Drafts: LUA, UI, PKG.

### 2.13 cairn: one standard library, three languages (owner, 2026-12-03)

**cairn** is the name of our standard library family: `cairn` (Lua), the JS cairn, and `cairn-tf`
(TF; its first file is `cairn-kbbind.tf`, our default key bindings, loaded after tf-lib's stdlib and
before the user's startup files; made by the DevTools work). The JS cairn is a **full counterpart**
of the Lua one, not only cairn.ui.

- **Modules**: `cairn.ui` (the Geyser-like UI framework: Container, Label, MiniConsole, HBox/VBox,
  Gauge, UserWindow, Adjustable, constraint strings, events), our versions of popular packages
  (`cairn.chat` for chat tabs, `cairn.gauges`, the mapper UI), and helpers a language lacks
  natively (Lua's string and table helpers; JS gets only what JS does not already have).
- **Spelling**: Lua `local ui = require "cairn.ui"` and the global `cairn`; JS the global
  `cairn.ui` plus `import { Label } from "cairn/ui"` for packages; TF `/ui` and the `ui_*`
  functions (4.6), and cairn-tf macros.
- **Parity rule**: a cairn module counts as done only when it exists in Lua **and** JS with the
  same class and method names, the same documentation and the **same shared test suite** (one
  suite, run against both). Phases (section 6) land each module in both languages in the same
  phase.
- **Same objects**: a window made in Lua is the same object in JS, because both cairns wrap the
  same Go `wpmu.ui` object (2.15).

### 2.14 Thin libraries, rich objects (owner principle, all our libraries)

**Complex and bulky operations live in the Go Client API; the Lua and JS libraries stay thin.** In
Go (`wpmu.ui`, `ui/wm`): constraint-string parsing and resolution (`"50%-10px"`), box layout
(HBox/VBox stretch factors), docking, tabs and floating, resize and drag handling, hit-testing,
z-order, styling (Mudlet's stylesheets and QSS to our style model through `ui/qss`), gauge fill and
text rendering, label echo with colour tags, accessibility fields, layout save and restore, events,
terminal fallbacks. In each cairn: classes, constructors, subclassing hooks, field getters and
setters that proxy to the Go object, idiomatic sugar, and **no layout maths and no per-pixel
bookkeeping**. When a cairn feature needs logic, **it goes into Go first**, so both languages and
TF get it. Target sizes: **cairn.ui a few hundred lines per language** (about 300 to 500 in Lua and
in JS), the rest of cairn similar per module.

But the objects Lua and JS see must be **rich enough for complex scripting and querying**: full
read access to state (computed layout, children, parents, styles, owners), query and search,
iteration and event subscription. Every call crosses the language boundary, so the API is shaped
for that cost: **queries return whole result sets** (arrays or tables), not one call per item, and
**bulk changes are batched** (a transaction or batch form that applies many property changes as
one patch). The query and batch API each area exposes:

| Area | Queries (one call, whole result) | Batch |
|---|---|---|
| `wpmu.ui` | `find{name=, kind=, owner=, selector="hbox > label.hp"}` over the window tree; `tree(id)` (the subtree with computed layout, styles, owners); `children(id)`, `ancestors(id)`; `layout(id, head)` (px and cells); `elementsAt(x, y, head)` | `ui.batch(function() ... end)` / `ui.update({{id, props}, ...})`: one patch, one relayout |
| `wpmu.gmcp` | `get("Char.Vitals")`, `query{"Char.Vitals.hp", "Room.Info.num"}` (many paths at once), `keys(path)` | |
| `wpmu.trigger` / timers / aliases / keys | `list{owner=, group=, kind=, enabled=}` with each item's pattern, hits and state | `setMany({{id, enabled=false}, ...})` |
| `wpmu.console` | `lines(name, from, to)` with styles, `search(name, pattern, {from, to})` returning every match, `selection(name)` | `edit(name, {{op="replace", ...}, ...})` |
| `wpmu.store` / `wpmu.db` | `query(sheet, where, {order, limit})` returning rows, `count`, `distinct` | `insertMany`, `update(sheet, where, values)` in one transaction |
| `wpmu.items` (packages' trees) | `find{owner=, type=, path=}` | enable/disable a whole group |
| `wpmu.map` (with the mapper) | `rooms{area=, env=, name=}`, `path(from, to)`, `exits(room)` | `setRooms({{id, props}, ...})` |
| commands (4.8) | `commands.list{owner=}`, `commands.find(text)` | |

### 2.15 The object model: Go owns the objects, languages hold wrappers (owner, 2026-12-03)

The real objects (windows, elements, commands, triggers, map rooms) live in the Go Client API.
Lua and JS objects are only wrappers (proxies) over them:

1. **Wrappers.** Lua: a table or userdata holding the Go ID, with a metatable whose `__index`,
   `__newindex` and methods proxy reads, writes and calls. JS: an object holding the ID, with
   getters, setters and methods. **No cached state**: every read comes from Go.
2. **Identity.** One wrapper per Go object per VM, through an ID-to-wrapper map, so `==` (and
   `===`) holds for the same object.
3. **Lifetime.** Go owns it. The object lives until it is deleted or its owning package unloads,
   whatever the scripts still reference (as in Mudlet). Using a wrapper after that raises a clear
   "object no longer exists" error.
4. **Subclassing.** A subclass is a wrapper class; custom script fields live on the wrapper, so the
   VM keeps the wrapper strongly referenced while the Go object exists (released on delete or
   unload).
5. **Across languages.** Each VM has its own wrapper for the same Go object; a change through one
   language's wrapper is **immediately visible** in the other's, because both read the single Go
   object. All mutations run on the engine loop, so there are no races.
6. **Change events.** Objects fire change events any language can subscribe to (built-in
   properties and shared custom fields alike), so a package can react to another language's edits.
7. **TF** reaches objects by name or ID, through commands and functions (`/ui set hp value=3`,
   `ui_get("hp", "value")`).

**Shared custom fields** (truly interoperable objects). A field write that is not a built-in
property is stored **on the Go object** and readable from every language (TF by name or ID too):
Lua's wrapper uses `__index`/`__newindex`, JS's a `Proxy` get/set trap (checked: modernc.org/libquickjs v0.14.0 is Bellard's QuickJS,
ES2023, with `Proxy` and `Reflect`).
Rules:

1. Plain data (numbers, strings, booleans, arrays, tables or objects) is shared by default.
2. Nested tables and arrays come back as **live nested proxies**, so in-place mutation
   (`hp.meta.colours[2] = "red"`) propagates; nothing is copied.
3. Go-backed objects stored in a field are stored as **references**; each VM materialises its own
   wrapper for them.
4. Functions are **local** by default (a Lua function cannot run in JS). An exported or
   interop-registered function (section 5) becomes a callable proxy that runs in its home VM
   through the interop layer.
5. Fields whose names start with `_` are **wrapper-private**: local to that VM, fast, invisible to
   other languages, kept strongly referenced with the wrapper.
6. A **per-object size limit** for shared fields (proposed 64 KiB of encoded data per object; a
   write over it fails with an error naming the limit).
7. Change events cover custom fields; **DevTools shows which package and language wrote each
   field**.

Costs, stated plainly: every shared write is a Go call (keep hot state in `_` fields); two packages
can collide on a field name (mitigated by package ownership of the object, the writer recorded per
field, and DevTools showing it).

---

## 3. Classification: which layer each Mudlet capability lands in

Columns: **L1** `wpmu.*` in Go (with what TF, JS and Lua call it); **L2** cairn (Lua and JS);
**abi** the Mudlet C++ name's provider (Go hook today, or a Lua shim); **lib** the
`mudlet-compat/lib` adapter for a Mudlet Lua-library name. "Exists" is waypointmu `main` today. The
L1 names are **proposed** spellings; where a binding already exists its current name wins.

### 3.1 Mudlet's C++ function groups (the abi)

| Group | Count 5.1.2 | L1 (TF / JS / Lua) | abi | Exists |
|---|---|---|---|---|
| Output and the line cursor (`echo`, `insertText`, `selectString`, `replace`, `deleteLine`, `setFgColor`, `moveCursor*`, `getLines`, `copy`/`paste`) | ~60 | `/echo`, `/substitute`; `wpmu.echo`, `wpmu.line.*`, later `wpmu.console` | Go hooks | yes |
| Temp triggers, aliases, timers, keys (`temp*`, `kill*`, `enable*`, `exists`, `isActive`, `tempKey`) | ~45 | `/def`, `/trig`, `/repeat`, `/bind`; `wpmu.trigger/alias/timer/key` | Go hooks | yes; keys with packages |
| Permanent tree (`perm*`, `setScript`, `getScript`, groups, `findItems`, `ancestors`, `isAncestorsActive`, `getKeyCode`, `getProfileStats`, `saveProfile`) | ~25 | `wpmu.items` (Lua, JS; TF proposed `/item`) over `pkg/itemtree` | thin Go hooks over `itemtree.Tree` | **yes** |
| Events (`raiseEvent`, `raiseGlobalEvent`, `registerAnonymousEventHandler`, `waitForEvent`) | 5 | `/hook`; `wpmu.on`, `wpmu.emit` | Go hooks; `waitForEvent` a Lua shim (coroutine yield) | yes; cross-world events new |
| GMCP, MSDP, ATCP, telnet | 7 | `/gmcp`; `wpmu.gmcp`, later `wpmu.msdp` | Go hooks | GMCP yes |
| Connection, encoding, latency | ~12 | `/send`, `/connect`; `wpmu.send`, `wpmu.world` | Go hooks | yes |
| Windows and widgets (`createLabel`, `createMiniConsole`, `openUserWindow`, scroll boxes, command lines, text edits, borders, fonts, stylesheets) | ~150 | `/ui`; `wpmu.ui` (section 4) | Go hooks | yes (phase 2) |
| 5.x window queries, scrolling (`windowVisible`, `getWindowGeometry`, `getLabelText`, `scrollUp`, ...) | 11 | `wpmu.ui` getters | Go hooks | **yes (5.1.2 upgrade)** |
| Accessibility (`set/getLabelAccessible*`, `LiveRegion`, `announce`) | 7 | element `role`, `label`, new common `live` | Go hooks | **yes** (6; `announce` later) |
| SVG transforms (`setSvg*`, `resetSvg*`) | 7 | label image props `imgRotate`, `imgShear`, `imgTint` (GUI only) | Go hooks | **yes** |
| Addon commands (`addCommand` ...) | 9 | `wm.CommandSet` (toolbar, menu, command palette), `perm.UICommands` per scope (4.8) | Go hooks | **yes** |
| Links and popups | 8 | `wpmu.echo` link spans | Go hooks | yes |
| Mapper | ~150 | `/map`; `wpmu.map` | Go hooks or shims, with the mapper | designed (14) |
| Media, MSP | 23 | `/sound`; `wpmu.media` | with media | later |
| Files (`io`, `lfs`, `getMudletHomeDir`, `loadRawFile`) | ~8 | `wpmu.fs` (vfs) | Go hooks | yes |
| HTTP, sockets, IRC | 18 | `/fetch` (TF proposal: `/http [-m<method>] [-h<name>=<value>] [-b<body>] <url> <macro>`); `wpmu.fetch`, `wpmu.http.request`, `wpmu.net` | HTTP: thin Go hooks over `lua.Runtime.HTTP` / `fetch.Gate` (`getHTTP`, `postHTTP`, `putHTTP`, `deleteHTTP`, `customHTTP`, `downloadFile`); sockets, IRC later | HTTP yes (6); sockets, IRC no |
| MMCP (`mmcp.*`, 25) | 25 | `/chat`; `wpmu.chat` | later | no (7 missing even as stubs) |
| Text to speech (`tts*`) / speech to text (`stt.*`) | 19 / 19 | `/speak`; `wpmu.speech` / `wpmu.speech` (doc 18) | later / `mudlet.STT` over `speech.Manager` | tts no; stt yes (doc 18) |
| Stopwatches, time | ~17 | clock in L1, the rest L2 | thin Go hooks over `core.StopWatches` | yes |
| Clipboard | 2 | `wpmu.clipboard` | Go hooks | yes |
| Profile, modules, packages | ~25 | pkg (Go, not script API) | Go hooks | yes (pkg/mpkg) |
| Config, command line, history (`getConfig`/`setConfig` thin over `world.ScriptSettings`; `printCmdLine`, `getCmdLine`, `appendCmdLine`, `clearCmdLine`, `selectCmdLineText`, the suggestion and blacklist functions thin over `head.InputLine` for "main"; `getCommandSeparator` over the world setting `mudlet_command_separator`) | ~22 | `wpmu.settings`, `wpmu.input`; TF `/worldset`, `/set` | Go hooks | **yes** (history saving per command line kept in the layer) |
| Discord, `spawn`, `closeMudlet`, process and memory stats, spell check | ~32 | none | "never" stubs | stubs |

### 3.2 Mudlet's Lua library modules (the lib)

| Mudlet module | L1 | L2 (our names) | lib adapter | Exists |
|---|---|---|---|---|
| Colour tags: `cecho/decho/hecho` and every variant, `xEcho`, `ansi2decho`, conversions, `getHTMLformat`, `color_table` | **`wpmu.text`**: one Go parser for `<name>`, `<r,g,b:r,g,b>`, `#rrggbb`; TF `/cecho`, `cecho()`; JS/Lua `wpmu.text.cecho(text, {window})` | none | Mudlet names over `wpmu.text` | no (Mudlet's Lua only) |
| Colour strip/convert, `closestColor`, `Geyser.Color` | `wpmu.color.parse/convert/strip/closest` | | `Geyser.Color`, `closestColor` | no |
| Fuzzy match, colour-aware wrap, text tables (MDK `TextFormatter`, `ftext`) | `wpmu.text.fuzzy/wrap/table`; TF `fuzzy()`, `wrap()` | convenience wrappers | | no |
| StringUtils (`split`, `trim`, `starts`, `ends`, `title`, `cut`, `patternEscape`, `f`, utf8 helpers) | | `cairn.string` | `string.split` etc. as Mudlet spells them | Mudlet's Lua |
| TableUtils (`contains`, `keys`, `size`, `union`, `deepcopy`, `spairs`, `printTable`, `display`) | | `cairn.table`, `cairn.inspect` | Mudlet names | Mudlet's Lua |
| DateTime, DebugTools | | `cairn.time`, `cairn.debug` | `datetime:parse`, `shms`, `display`, `printError` | Mudlet's Lua |
| Events dispatch, IDManager (named handlers, timers, triggers) | `wpmu.on`/`wpmu.timer`/`wpmu.trigger` with ids | | Mudlet names | event bus yes; ids new |
| `table.save/load`, `remember`, `saveVars` | `wpmu.fs` | `cairn.persist` | Mudlet names | Mudlet's Lua |
| `speedwalk` family | `wpmu.map.walk` (timed walking on the loop) | | Mudlet names | no |
| DB (`db:create/add/fetch/update/delete`, query builders) | **`wpmu.db`**: query layer over `store` (SQLite); TF `/db`; JS `wpmu.db.open(name).sheet(s).where({...})` | | `db:` over `wpmu.db`; Mudlet's real DB.lua runs on a `luasql.sqlite3` shim over `store` | **built (2026-12-03):** `store.Conn` (03, "store"); native Lua `wpmu.db.open(name)` (query, exec, rows, script) over `lua.DBHost`; JS `wpmu.store.db.query/exec` on the package's own `store.sqlite`; `luasql.sqlite3` (abi, LuaSQL 2.6.0's API) is a thin wrapper over `store.Conn`, and Mudlet's real DB.lua runs on it (DB_spec 415 of 417). Our own `db:` adapter and the sheet query layer are not built |
| Gauges functions (`createGauge`, `setGauge`, ...) | `wpmu.ui` gauge | cairn.ui Gauge, cairn.gauges | Mudlet names | Gauge yes |
| Geyser | `wpmu.ui` (section 4) | **cairn.ui** (4.3) | Geyser adapter (4.4) | model yes |
| GMCP helpers (`gmod`) | `wpmu.gmcp.enable` | | `gmod` | partly |
| KeyCodes, CursorShapes, TTSValues | | | constant tables | Mudlet's Lua |
| Chat tabs (MDK EMCO) | `wpmu.ui` `chat` widget | `cairn.chat` | EMCO-compatible class only if the corpus demands it | new |

### 3.3 Placement notes

- Colour tags are native so TF, JS and Lua print identically; GUIUtils_spec guards both our adapter
  and Mudlet's real GUIUtils (which then calls `abi`).
- `db:` has two paths on purpose: our adapter over `wpmu.db`, and Mudlet's real DB.lua over a small
  `luasql.sqlite3` shim over `store` (built: `store.Conn`, lang/lua/mudlet/luasql.go). **Storage
  (chosen 2026-12-03, answering open question 12 below unless the owner overrides it): one SQLite
  file per database, in its owner's namespace, not one file per world with tables namespaced per
  package.** The player's own Mudlet scripts keep Mudlet's `/profile/Database_<name>.db`; a
  package's `/profile/Database_<name>.db` is `<world's Mudlet area>/.databases/<package>/`
  (also for `io.exists`, `os.remove`, `lfs`); native Lua's `wpmu.db.open(name)` and JS's
  `wpmu.store.db` use a folder per world and owner. Why: LuaSQL and DB.lua treat a database as a
  file (`io.exists` and `os.remove` on `Database_<name>.db`, which DB_spec does throughout), two
  databases may each have a sheet `people` (one shared file would need every script's SQL rewritten
  to prefixed table names, which cannot be done reliably for arbitrary SQL and would be a way round
  the safety rules), each connection has its own transaction and locks (DB_spec's "a second
  connection holds the lock the COMMIT needs"), and `VACUUM`, `sqlite_master` and `PRAGMA
  table_info` must see one database. Separate files need no `ATTACH`, which therefore stays refused
  for every script (03, "store", Safety). What changes from the earlier proposal: a Mudlet package's
  sheets are not in a shared per-world file, so JS sees them only by opening that package's file
  (no API for that yet: cross-owner reads would need a grant).
- Fuzzy match and text tables are native because TF cannot write them efficiently and both chat tabs
  and command suggestions need them in Go.
- `speedwalk` is native because walking is timed I/O on the engine loop and the mapper owns paths.
- The console buffer model (wrap width and indents, buffer size, line timestamps) is the Mudlet
  layer's TBuffer port (`lang/lua/mudlet/console.go`, `wrap.go`): `wrapLine`, `setWindowWrap`,
  `setWindowWrapIndent`, `setWindowWrapHangingIndent`, `getConsoleBufferSize`,
  `setConsoleBufferSize`, `getTimestamp`, `enable/disableTimeStamps` and `insertHTML` are thin hooks
  over it. What front ends see is generic: the `console` widget's `lines` (logical lines, each head
  wrapping at its own width), `max` (the line cap) and the new `stamps`/`times` props
  (03, "ui"), which `wpmu.ui.mount` gives Lua and JS too. TF has no console widget; its `/visual`
  output keeps its own wrap, so no TF surface is proposed.
- The session group is thin wrappers over the session capability (03, "session: charset, offline
  feed, latency"): `getServerEncoding`, `getServerEncodingsList`, `setServerEncoding` over
  `Session.Charset`/`SetCharset` and `net.Charsets`; `feedTelnet` over `Session.Feed` (a
  `net.Loopback` through the client's own line path) with `telnet.ParseCodes`; `disconnect` over
  `Session.Disconnect`; `getCharacterName` and `getNetworkLatency` over the session's world and
  `net.Conn.Latency`. They reach the client through `lua.SessionHost`, the same interface behind
  `wpmu.session` in Lua and (as `js.SessionHost`) in JS. `feedTriggers` transcodes with
  `net.Charset` and decodes with `line.Decoder`, as game text is.
- Label images and movies are thin hooks over `ui/img` (03, "ui": images): `getImageSize`,
  `getLabelSizeHint` (an SVG's document size, a raster's or GIF's size, plus the sheet's border and
  padding from `ui/qss`), `setBackgroundImage`, `setMovie` and the five movie functions read the file
  through the layer's file area (or `Options.Resources` for Mudlet's `":/"` resources) and describe it
  with `img.Read`/`img.Movie`; `wpmu.ui.imageInfo` gives Lua (bytes) and JS (a path in the
  script's files) the same reader. TF has no images; none proposed.
- Label style-sheet and link editing is `ui/qss`'s: `setBackgroundColor` on a label writes
  `qss.WithBackgroundColor` into the sheet, `resetBackgroundImage` applies
  `qss.WithoutBackgroundImage`, `setLinkStyle`/`resetLinkStyle`/`clearVisitedLinks` drive a
  `qss.LinkStyler` that writes the colours into the label's anchors (the `html` prop front ends draw).
- `tempButtonToolbar`, `tempButton`, `get/setButtonState`, `setButtonStyleSheet` and
  `show/hideToolBar` are hooks over the world's item tree (`pkg/itemtree`, kind `button`: `Add`,
  `Active`, `CSS`), the tree `wpmu.items` gives Lua and JS; the toolbars it holds are the docked
  toolbar windows packages already show. TF: `/def`-style buttons are out of scope; none proposed.
- Colour and multi-condition triggers are native (`trigger.ColorCond`, `trigger.And`,
  `trigger.FireLength`; JS `wpmu.triggers.add({color, and, delta, fireLength})`, Lua
  `wpmu.trigger{color, all, delta, lines}`). The abi hooks `tempColorTrigger`,
  `tempAnsiColorTrigger` and `tempComplexRegexTrigger` are thin wrappers that build a layer trigger
  item over them; package triggers' colour and AND patterns use the same code. `getProfileStats`
  is a thin wrapper over the stats capability (`trigger.ProfileStats`; JS and Lua `wpmu.stats()`).

---

- Thin wrappers added by the m512-core work: `send`/`expandAlias` (Host::send: echo by showSentText
  on the layer's main console, `sysDataSendRequest` with `denyCurrentSend`, the encoding warning by
  `net.Charset.Encode`, then `lua.World.Send`); `loadReplay`/`loadRawFile` over
  `session.CheckReplay`/`ReadReplayChunk` and `lua.SessionHost.Feed`; `raiseGlobalEvent` over
  `lua.GlobalEventHost`; `startLogging`/`appendLog`, the profile description, the user dictionary,
  `setProfileIcon` and file watches over the world's vfs folder (`/profile`); `showNotification`
  over `lua.Output.Notify`; `utf8.find/match/gmatch/gsub` over `lua.InstallUTF8Patterns`.

## 4. The native window model in Geyser's vocabulary

Three levels: the element kinds in Go (L1), **cairn.ui** in Lua and JS (L2), and the
**Geyser adapter** in `mudlet-compat/lib` (L3).

### 4.1 Element kinds in Go (`wpmu.ui`, layer 1)

The model lives in `ui/wm` (13-ui-api.md) as element kinds with typed props, generated into every
binding from one table (`ui/wm/kinds.go`, new), so the languages cannot drift.

| Geyser concept | Native kind | ui/wm today | New in Go |
|---|---|---|---|
| Container | `container`: box with `x`, `y`, `width`, `height` constraints, children inside | `layer` / Stack `dir = "abs"` | the constraint grammar (4.2), show/hide cascading, z-order list |
| HBox / VBox | `hbox` / `vbox`: stretch factors, fixed policy | Stack row/column with `grow` | stretch factor = `grow`, fixed = basis |
| Label | `label`: rich text, stylesheet subset, image, mouse events, tooltip, cursor, accessibility name/role/live, right-click menus | `label` node; `ui/qss` | `menu` prop; `live` |
| Button | `button`: two-state, per-state style, command | Button | two-state |
| MiniConsole | `console`: scrollback, wrap, font size, scroll bar, links | `console` node | wrap width and indents in Go; buffer size |
| Gauge | `gauge`: value/max, text, orientation (`horizontal`, `vertical`, `goofy`, `batty`), front/back styles | Gauge | orientations, text overlay (not three labels) |
| CommandLine / TextEdit / ScrollBox | `input` / `editor` / `scroll` | Input / Editor / `scroll` | action callback; selection API |
| UserWindow | Window, surface `dock` or `float` (`window` for extensions) | Window | dock position, restore layout |
| Adjustable container | Window, surface `float`, lock styles (`standard`, `border`, `full`, `light`), attach to a border = `dock`, minimise, auto-save | Window float/dock, snapping | lock styles; movable-but-not-resizable |
| Mapper | `map` | catalogue `map` | with the mapper |
| List / ListItem (Mudlet development) | `list` | List | when Mudlet releases it |
| chat tabs | `chat`: tabs of consoles, routing rules, unread counts, blink, timestamps, per-tab logging | Tabs + Console | new kind |

### 4.2 Constraints

One grammar in Go (`ui.ParseLength`, extended), used by every language: numbers are px; `"Npx"`,
`"N%"` of the parent, `"Nc"` characters of the parent's font (our cell); sums and differences
(`"50%-10px"`, `"100%-2c"`); a leading `-` measures from the far edge (`x = "-20%"`); `"auto"` and
`"Nfr"` stay ours. Constraints are kept as given and **solved per head**: px in the GUI, cells in wpmu
(the head's real cell size, 8x16 px only when unknown), so layouts reflow on a resize and differ per
display. Pixel getters answer for the head that last reported, or the GUI head when there is one.

### 4.3 cairn.ui (layer 2, Lua and JS)

**cairn.ui** (owner: the name is cairn) is a class library over `wpmu.ui` with Geyser's ideas
(classes, nesting, constraints, events) and our naming, in **Lua and JS alike** (2.13): the same
classes (Container, Label, MiniConsole, HBox/VBox, Gauge, UserWindow, Adjustable), the same
constraint strings and events, ES classes you can subclass in JS, over the same Go objects (2.15).
It is a thin layer (2.14): about 300 to 500 lines per language; layout, drawing, docking, styles and
bindings are Go.

The name is taken for the family: `cairn` for Lua and JavaScript, `cairn-tf` for TF. cairn-tf is the TF boot layer both clients load first (08, "Startup: TF is the boot layer"; ruling R6a).

```lua
local ui = require "cairn.ui"
local side = ui.VBox{name = "side", x = "-25%", y = 0, width = "25%", height = "100%"}
local hp = ui.Gauge{name = "hp", parent = side, text = "HP"}
hp:bind("value", "gmcp:Char.Vitals.hp"):bind("max", "gmcp:Char.Vitals.maxhp")
local Bar = ui.Gauge:extend()              -- subclassing
function Bar:init(o) ui.Gauge.init(self, o); self.style = {fill = "primary"} end
```

Its classes are thin: each object holds its `wpmu.ui` element's ID and forwards; constraint solving,
drawing and bindings run in Go. Our versions of popular packages are cairn modules beside it:
`cairn.chat` (EMCO's job: tabs, routing, timestamps, logging) and `cairn.gauges` (presets), in both
languages. JS's cairn.ui grows out of the `wpmu-ui` ES-class library (13-ui-api.md; rename proposed
in 2.1); TF uses `/ui` (4.6).

| | Lua (`cairn.ui`) | JS (`cairn.ui`, `import { Label } from "cairn/ui"`) | TF |
|---|---|---|---|
| create | `ui.Label{name = "hp", x = 0, y = "-3c", width = "20%", height = "3c"}` | `new cairn.ui.Label({name: "hp", x: 0, y: "-3c", width: "20%", height: "3c"})` | `/ui label hp -x=0 -y=-3c -w=20% -h=3c` |
| nest | `parent = box` or `box:add(lbl)` | `box.add(lbl)` | `-parent=box` |
| set | `lbl:echo(t)`, `lbl.value = 3` | `lbl.echo(t)`, `lbl.value = 3` | `/ui set hp value=3`, `ui_set("hp","value",3)` |
| events | `lbl:on("click", fn)` | `lbl.on("click", fn)` | `/ui on hp click=/heal` |
| subclass | `ui.Gauge:extend()` | `class Bar extends cairn.ui.Gauge {}` | a macro wrapping `/ui` |
| delete | `lbl:delete()` | `lbl.dispose()` | `/ui delete hp` |

### 4.4 The Geyser adapter (`mudlet-compat/lib`, layer 3)

- Defines the globals `Geyser` and `Adjustable` with Geyser's class names, constructors
  (`Geyser.Label:new(cons, container)`), methods (`move`, `resize`, `reposition`, `echo`,
  `setStyleSheet`, `setClickCallback`, `get_x`...), public fields (`name`, `x`, `y`, `width`, `height`,
  `parent`, `windowList`, `windows`, `type`, `hidden`, `auto_hidden`, `h_policy`, `h_stretch_factor`...)
  and Geyser's inheritance (`:new` copying class tables, chained metatables), so packages that
  subclass Geyser classes keep working.
- Each Geyser object wraps a cairn.ui object (and so a `wpmu.ui` element). Fields set by methods patch the
  element; a package that writes a field and then calls `reposition()` works because `reposition`
  re-reads the fields.
- `Geyser.Color` binds to `wpmu.color`; `Geyser.StyleSheet` to `ui/qss`.
- Mudlet's C++-named functions (the abi) reach the **same** named elements: `Geyser.Label:new{name =
  "hp"}` then `setLabelStyleSheet("hp", ...)` works, in either direction. Names are unique per world
  across kinds (5.x's rule).
- When a world resolves `Geyser` to Mudlet's real module, Mudlet's Geyser runs unmodified on the abi:
  its pixel calls land on the same elements with px constraints and do not reflow, as phase 2 does
  today.

### 4.5 Surfaces (13-ui-api.md)

| Geyser | Surface | GUI | wpmu |
|---|---|---|---|
| element in the main window | the console window's overlay layer | placed over the output | over the game text, in cells |
| borders (`setBorderTop`...) | console inset | output inset | text area shrinks |
| UserWindow docked | `dock` | docked panel | edge region |
| UserWindow floating, Adjustable container | `float` | movable window | boxed overlay; F6, Alt-arrows |
| Adjustable attached to a border | `dock` | docked, resizable | edge region |
| several Adjustables in one place | `tab` group (ours, optional) | tabs | tab strip |

### 4.6 TF

TF has no UI today. It gets `/ui <kind> <name> [-x= -y= -w= -h= -parent= -style= -text= -value= -max=
-surface= -dock=]`, `/ui echo <name> <text>` (`-c` for colour tags), `/ui set`, `/ui on <name>
<event>=<macro>`, `/ui show|hide|delete|list`, `/ui bind hp value=gmcp:Char.Vitals.hp
max=gmcp:Char.Vitals.maxhp` (evaluated natively, no macro per update), and functions registered in
gtfparser (`RegisterFunction`): `ui_new()`, `ui_set()`, `ui_get()`, `ui_echo()`, `ui_exists()`. Event
macros run on the engine loop with the event's fields as positional parameters and `%{ui_name}`,
`%{ui_event}` set.

### 4.7 Sizes (Go)

Re-sized for the thin-library rule (2.14): what cairn.ui would otherwise compute is Go.

| Item | Lines |
|---|---|
| element kinds table, generated bindings, TF `/ui` | 900 |
| constraint grammar and per-head solve | 400 |
| hbox/vbox stretch, gauge orientations and text, label menus, live regions | 700 |
| docking, tabs, floating, resize and drag, hit-testing, z-order | 700 |
| Adjustable lock styles, attach/detach, layout save and restore | 500 |
| query and batch API (find, tree, layout, batch patch), change events, shared custom fields | 900 |
| chat widget | 600 |
| **total** | **about 4,700** (was 2,750) |

### 4.8 Addon commands (owner ruling, implemented 2026-12-03)

Mudlet 5.x lets a package put named commands on the client's menu and toolbar (`addCommand`,
`removeCommand`, `enableCommand`, `disableCommand`, `setCommandChecked`, `setCommandPinned`,
`setCommandIcon`, `setCommandTooltip`, `setCommandPulse`). Ours are **real**: they map to the
client's toolbar and command palette (13-ui-api.md's Menubar items and verbs), for every language.

- **Engine side (done).** `ui/wm.CommandSet`, one per world (`WM.Commands()`): each command has its
  owner (the package, shown to the user), name, icon, tooltip, menu path, shortcut (checked: up to
  four steps, one command per shortcut), surfaces (`menu`, `toolbar`), enabled, checked, pinned and
  an attention pulse. A change raises the WM event `commands`; `Run(id)` delivers
  `command:<id>:click` to the owner (Mudlet scripts get `sysCommandClicked` with the id); a
  package's commands go when it unloads. The user can remove any command.
- **Permission (done in perm, settings in the clients).** Capability `ui:commands`, decided per
  **scope**, each `allow`, `ask` or `deny`: the user's own scripts (`commands_user`, default allow),
  packages and extensions the user installed (`commands_installed`, default ask, once at install or
  first use), packages a world or game delivered, CMCP-delivered included (`commands_world`, default
  ask; `perm.ScopeOf` reads `Principal.Pushed`). A Deny policy always wins; an Ask answer is remembered like other grants. While the user has
  not answered, the command exists but is hidden. The settings are in **Preferences > Scripting**
  in the GUI, beside the script limits, and in wpmu with `/set commands_installed=ask` (every world)
  or `/worldset <world> commands_world=deny` (one world). Details: 06-preferences-security.md, "Addon
  commands".
- **Front ends.** wpmu: `/commands` lists them with their owners, `/command <name or id>` runs
  one, `/command remove <id>` removes one, and the command palette lists them. The GUI: a toolbar
  strip and the palette (see the client's notes for what is drawn today).
- **Not done**: Mudlet's own reserved shortcuts and clashes with key bindings (AddonCommand_spec's
  remaining 10), icons by theme name.

### 4.9 As built: the native window model (P1, 2026-12-04)

P1 is implemented in waypointmu `ui` and `ui/wm` (branch `native-window-model-p1`), with thin
bindings in `lang/lua` and `lang/js` and the Mudlet layer's naming in `lang/lua/mudlet`. About
3,200 lines of Go plus 1,250 of tests (4.7 estimated 4,700 with the chat widget and TF `/ui`, not in P1). Where the build settled what 4.1 to 4.7, 2.14 and 2.15 left open:

| Piece | Where | As built |
|---|---|---|
| Element kinds table | `ui/wm/kinds.go` | 18 kinds: container, hbox, vbox, label, button, console, gauge, input, editor, scroll, window, adjustable, dialog, map, list, tree, diff, image. Each has typed props with defaults, events, its Geyser class and Mudlet `windowType` name (`KindOfElement` accepts all three spellings) and the catalogue widget it renders as; common props: `x`, `y`, `width`, `height` (constraints), `hidden`, `stretch`, `vstretch`, `hPolicy`, `vPolicy`, `class`, `style`, `tip`, `label`, `role`, `live`, `enabled`, `menu`. A test checks every prop a kind sends is one its widget takes. `wpmu.ui.el.kinds()` gives the table to scripts (cairn builds its classes from it). The chat kind is left to P13 (`cairn.chat`) |
| Constraint grammar | `ui/constraint.go` | `ui.ParseConstraint`: numbers and bare strings are px, `c`, `%`, sums with spaces, a leading minus from the far edge (for a width or height: ends that far before the parent's far edge, added to the solver), Geyser's negative percentages as the equivalent positive (`"-20%"` is 80%), `auto` and `Nfr`. Constraints are stored normalised and passed through to the nodes, so each head solves them at its own size; `HeadInfo` gained `CellW`/`CellH` (0: 8x16) |
| Element registry | `ui/wm/elements.go` | `WM.Elements()`: one namespace per world; create (names auto `label1`), set, get, props (with defaults and computed values), delete (cascading, children first), move and reorder, raise and lower, hide cascading, owner checks as for windows (`ui:all` and the engine see everything), the node limit per package; a package's elements go with `WM.CloseOwner` |
| Rendering | `ui/wm/render.go` | a window element is a WM window of its own (`el:<name>`); an owner's main-area elements share one layer window (`elmain:<owner>`), as Mudlet's main-window labels share `mudlet`; trees rebuilt per change (once per batch) and patched where they differ. Events offered only while something listens (a label does not look clickable otherwise) |
| hbox/vbox | `render.go` | children laid along the box with `fr` = stretch factor; `hPolicy`/`vPolicy` `fixed` keeps the child's own width/height (Geyser's rule); the solver is the existing `ui.Solve` |
| Gauge fill and text | `ui/wm/widgets.go` | `frac` computed; orientation horizontal, vertical, goofy, batty as fill direction `ltr`, `btt`, `rtl`, `ttb`; text with `{value}`, `{max}`, `{min}`, `{pct}`; front and back styles; `Elements.Gauge` gives the fill box per head and a terminal bar (eighth blocks where Unicode has them) |
| Buttons, menus | `widgets.go` | two-state buttons (a click flips `state`, down text and style); right-click menus on every kind, ids from the label path, a pick raises `menu` with the id |
| Docking, tabs, floating | `ui/wm/windows.go` | `Elements.Window(name, op)`: dock, float, tab (join another window element's group), untab, minimise, restore, close (the user's close hides the element and raises `close`), raise, lower |
| Adjustable lock styles | `windows.go` | standard and full: no chrome; border: edges only; light: the title only; locked = not movable, not resizable (`WindowSpec.Movable`, `WindowSpec.Chrome`, new; front ends draw them as they adopt them); attach and detach events; the adjustable's own menu (lock, minimise, attach to a border or float, lock style) on its window, run by Go |
| Hit-testing, z-order | `ui/wm/gesture.go` | `WM.HitTest(head, x, y)`: windows topmost first, layer windows transparent where empty, corners over edges, a dock's divider over its body, the node and element under the point, clickthrough skipped; `Elements.At` in px |
| Resize and drag | `gesture.go` | `WM.BeginDrag`: a float's title moves it, its edges and corners resize it (12 x 3 minimum), a dock's divider sets its depth (the world's 20-column floor holds), a docked title drags to another edge or out to float; every step applies to the head's profile live, `Cancel` restores it exactly, `End` keeps it; the element hears `move` and `resize` |
| Layout save and restore | `ui/wm/savelayout.go` | an owner's proposals (constraints, surface, dock, tab group, lock, minimised, hidden, stretch, parent and order) as a versioned `SavedLayout`; `Snapshot`/`Restore` (one batch, optionally creating what is missing), `SaveLayout`/`LoadLayout` by name through `wm.Options.Layouts` (the host gives the package's store; memory without one); `autoSave` adjustables keep the owner's `default` layout. The user's placements stay in the head profiles, which owners never write (19 Appendix D) |
| Query and batch | `ui/wm/query.go` | `Find` by name (wildcards), kind, owner, parent, within, and a selector (`kind`, `#name`, `.class`, `[prop=value]`, `[prop!=value]`, `[prop]`, descendant and `>`; fields match too); `Tree` with effective props, fields and the solved layout; `Children`, `Ancestors`, `Layout`, `At`; `Batch` and `Update`: one patch per window and one change event per element |
| Change events, shared fields | `elements.go`, `ui/wm/fields.go` | `change` events carry the props and fields that changed and who changed them (`by`: the owner, or empty for the user at a head); a write of a name that is no prop is a shared field on the Go object; nested paths write in place; element references as `{"$el": name}`; `_` names refused (wrapper-private); writer and language kept per field; 64 KiB per element (decision 13 as proposed) |
| Mudlet registry naming | `ui/wm/provided.go`, `lang/lua/mudlet/wpmunames.go` | the Mudlet layer claims its windows' names in the world's registry and answers for them as a `wm.Provider`; a `wpmu.ui` element cannot take a Mudlet window's name and Mudlet's creators refuse a name a `wpmu.ui` element holds ("a WaypointMU gauge with the name 'hp' already exists"); queries see Mudlet's windows with kind, owner, parent, props and geometry; their props change only through Mudlet's functions (the Geyser adapter, P5, makes them native); shared fields work on them. Mudlet's spec results are unchanged |
| Generated bindings | `ui/wm/api.go`, `lang/lua/uiel.go`, `lang/js/api_uiel.go` | one op table (`wm.APIOps`, 27 functions); Lua's and JS's `wpmu.ui.el.*` are generated from it (Lua in snake_case; Lua field paths count from 1). Handlers run on the next loop turn, never inside the call that changed something; a script's or realm's subscriptions go when it unloads. **Under `wpmu.ui.el`, not `wpmu.ui`**: Lua's `wpmu.ui` already has `window`, `update`, `get` and `close` with other meanings. APIVersion 16 |

Not built in P1 (later or elsewhere): TF `/ui` and `ui_*` (P7, over the same op table); the wrapper
machinery with identity maps and live proxies (P2: the Go side it needs, fields with paths and
references, is here); writes to Mudlet's windows through `wpmu.ui.el` (P5); per-head pixel getters for
the Geyser adapter use `Layout` (the GUI head first, else the first head, else a nominal 1600 x 896
display: open question 8 answered that way for now). **Hosts must wire**: `lua.Runtime.SetWM` for
native Lua (JS already has `Options.WM`), `HeadInfo.CellW`/`CellH` from each display, and
`wm.Options.Layouts` to persist saved layouts; front ends should draw `WindowSpec.Chrome` and honour
`Movable`, and may call `HitTest`/`BeginDrag` instead of their own hit-testing.

**What the JS cairn.ui and the Object Editor need from P1.** The JS cairn.ui (P2) is a class per
kind over `wpmu.ui.el`: constructors call `create`, getters and setters `get`/`set` (unknown names
become shared fields), `on`, `batch`, `delete`; the wrappers' identity map keys on the element name,
which is the Go object's identity. The Object Editor extension needs: the **tree** kind (attribute
tree, `select` and `toggle` events, `find`/`tree` to read selection state back), the **editor** kind
(the attribute's code; `change` keeps the text in Go so a save reads it without a round trip), the
**dialog** kind and the overlay surface (prompts, confirmations; z-order and hit-testing keep them
on top), the **diff** kind (before and after a save), right-click **menus** on tree rows, and for
the **lock editor** a form built from label, input, list and button elements, read and written as
one `update` batch; `saveLayout`/`loadLayout` keep its pane sizes. Its panes can stay a workspace
(13, Example 3) and use these kinds inside it.

---

## 5. Cross-language calls

Packages in different languages in the same world need to call each other (a JS chat-tabs package
used from a Mudlet Lua trigger; a TF macro asking a Lua mapper for a path).

### 5.1 API

| | Export | Call | Async call |
|---|---|---|---|
| Lua | `wpmu.export("path", fn, {doc = "...", args = {"number", "string?"}})` | `local r = wpmu.call("mapper/path", from, to)` | `wpmu.call_async("x/y", args..., function(ok, r) end)` |
| JS | `wpmu.export("path", fn, {doc, args})` | `const r = wpmu.call("mapper/path", from, to)` | `await wpmu.callAsync("x/y", ...args)` |
| TF | `/export path macro` | `$[call("mapper/path", from, to)]` or `/call mapper/path args` | `/call -a ...` (result to a macro) |

- A name is `<package>/<name>` (the package's own id is prepended; `call` takes the full name). The
  player's own scripts export as `user/<name>`.
- Lookup is per world. An export disappears when its package unloads; a later `call` fails with
  `not_found`.
- `wpmu.exports(pattern)` lists names with their `doc` and `args`, for the library explorer (2.7).

### 5.2 Where it runs

> Amended by [24-execution-contexts.md](24-execution-contexts.md): from its phase P3 the three
> languages run in execution contexts (TF, one per global extension, one per world), each on its
> own goroutine; calls between contexts follow its section 2.4. Until then, as below.

All three languages run on the engine loop, so a synchronous call is a **nested call** into
another runtime on the same goroutine: no locks, no scheduling. Limits: nesting depth 8 (A calls B
calls A counts); the callee runs under **its own** runtime's budget and watchdog (100 ms warn, 1 s
stop for JS; the Lua instruction budget; TF's macro limits); a callee that is busy in a
non-reentrant state (QuickJS mid-await is fine; a TF macro already running in the same frame is
fine) returns `busy` rather than deadlocking. A call from a worker (an async store callback, a
fetch completion) is posted to the loop first. `call_async` always queues to the next loop turn, so
the caller is never re-entered.

### 5.3 Values

| Value | JS | Lua | TF |
|---|---|---|---|
| nil | `null` (`undefined` becomes `null`) | `nil` | `""` |
| bool | boolean | boolean | `1` / `0` |
| number | number (integers exact to 2^53) | number | integer if integral, else float |
| string | string (UTF-8) | string (bytes; must be UTF-8 or it is an error) | string |
| list | array | table with keys 1..n only | a JSON string (`json_get()` reads it) |
| map | plain object (string keys) | table with any other keys (number keys become strings) | a JSON string |
| Go-backed object (element, command, trigger, room) | crosses as its Go ID; the receiving VM materialises its own wrapper (2.15); returned to the caller, it is the caller's original wrapper again | same | its name or ID |
| function | error `unmarshallable`, unless exported or interop-registered: then a callable proxy that runs in its home VM | same | n/a |

Plain values are copied, never shared: the callee gets a deep copy. **Objects are never copied or
serialised**: they cross as IDs (above), and a change through either side's wrapper is the same
change to the one Go object. Script-side fields on a wrapper are not shared unless they are shared
custom fields (2.15); `_` fields stay in their VM. Cycles, depth over 32 or more than 1 MB of
data are errors. Errors cross as values: the caller gets an error object `{code, message,
package, name}` (`code` one of `not_found`, `denied`, `bad_args`, `busy`, `limit`, `failed`),
raised in Lua and JS, `0` with `%{error}` set in TF.

### 5.4 Permissions

- Every call carries the caller's **principal** (perm: player, world package, extension).
- An export declares its visibility: `self` (only its own package), `world` (default: packages and
  the player in the same world), `public` (any world; extensions only).
- The player's own scripts may call any `world` export. A game package may call exports of other
  packages in its world only if the export is `world` and the callee did not list
  `deny = {...}`; calling an extension's export needs the `call:<pkg>/<name>` capability, granted
  at install as other capabilities are (06-preferences-security.md).
- The callee runs with **its own** principal, never the caller's (no privilege borrowing; like a
  system call). It can read `ctx.caller` (principal and package id) to make its own decisions.
- Calls are logged at debug level with both principals; a denied call is logged at info.

### 5.5 Waiting

A script that waits never holds the engine loop: every world, script, input and display goes on.
One primitive serves every language (03, "Suspending a script"):

| | Wait for a delay | Wait for something else |
|---|---|---|
| Lua (Mudlet) | `wait(ms)`: yields the script's coroutine, a loop timer resumes it | `waitForEvent(name, ms)` (outside test mode an extension: Mudlet refuses it there) |
| Lua (wpmu) | `wpmu.sleep(ms)` | `wpmu.http.fetch(url, opts)` (yields until the response) |
| JS | `await wpmu.sleep(ms)` (a promise a loop timer resolves) | `await` any async call |
| TF | none: `/repeat` and timers already run later (no change to TF compatibility) | `/hook`, triggers |

- Every Lua entry point runs as a coroutine, so `wait` yields; the run resumes with its locals,
  and for Mudlet with the trigger's `matches`, `line` and `command` (14, "wait and waitForEvent").
- Where a coroutine cannot yield (`pcall`, metamethods, iterators, sort comparators, gsub
  functions, nested calls, a script's own coroutines, a Lua trigger condition) the wait is a Lua
  error that says so, never a sleep on the loop.
- Waits count per world and per package (`script_max_waits` 256, `script_max_waits_package` 64;
  JS's pending sleeps count the same) and per run (`script_max_wait_time` 1 h, Lua); each
  resumption has its own budget and watchdog. A package disabled or uninstalled, a script
  reloaded, a world closed or reloaded drops its waiting runs: never resumed, collected.
- A cross-language call (5.2) is a nested call: the callee cannot wait inside it. A callee that
  needs to wait is called with `call_async` / `callAsync`.
- Execution contexts (24-execution-contexts.md) reuse the same primitive to await a reply from
  another context; in P1 a Lua breakpoint pauses a script by suspending it the same way.

---

## 6. Phases

Rough sizes in working days of one engineer with Claude.

| Phase | Content | Size | Depends on |
|---|---|---|---|
| **P0 Mudlet 5.1.2** (**done** 2026-12-03, 1.6) | U1 to U5 of 1.5: `mudlet-lua` 5.1.2 package, inventory +75 (the 7 missing `mmcp` stubs included), return shapes, the 5.x hooks, runner timeouts and fixtures, the four whole-file aborts fixed, 5.1.2 baseline recorded; addon commands (4.8) | done | |
| **P1 Native window model** (**done** 2026-12-04, 4.9) | element kinds table, constraint grammar, hbox/vbox stretch, gauge fill and text, docking/tabs/floating, resize and drag, hit-testing, z-order, adjustable lock styles, layout save and restore, the query and batch API, change events and shared custom fields (2.14, 2.15), the Mudlet window registry naming into `wpmu.ui` (one namespace per world), generated bindings. Re-sized for the thin-library rule: about 4,700 lines of Go (4.7) | 3.5 to 4.5 weeks | |
| **P2 cairn core, Lua and JS together** | the wrapper machinery in both VMs (ID maps, proxies, `_` fields, lifetime errors), `cairn.ui` in Lua **and** JS with one shared test suite (about 300 to 500 lines each), the Lua helpers JS lacks no counterpart for, `wpmu-ui` renamed to the JS cairn with an alias for one release | 2 to 2.5 weeks | P1 |
| **P3 Resolver** (**resolver built** 2026-12-04, 2.6a) | `needs.lua` in `.wpk` manifests (11), install-record `needs` and `isolated` (pkg/mpkg `Record`), the resolver and `runtime.lock.json`, conflict offers, isolated states with the event bridge, package-manager reasons and overrides, Preferences explorer, `/lib`. Built: manifest `needs.lua`/`deps`, the resolver, the lock, the resolved load order, dry runs with offers, the layer loading the resolved modules. Left: isolated states at run time with the bridge, the UI and `/lib` (25 G) | 2 weeks | |
| **P4 Verification harness** | two-state harness, fake head and clock, tree and state comparison, coverage hook, fuzzer for Geyser, corpus tooling, surface diff, `compat.json` | 5 to 6 weeks (in parallel with P5) | P0, P1 |
| **P5 Geyser adapter** | spec writer's behaviour specs and probes; implementer's adapter over cairn.ui (Mudlet's source allowed as a reference, 2.11); iterate to ✅ against 5.1.2 | 3 to 4 weeks | P2, P4 |
| **P6 Native text** | `wpmu.text` colour tags (and the GUIUtils adapter's cecho family), colour strip/convert, fuzzy, wrap, text tables; TF `/cecho` | 1.5 weeks | |
| **P7 TF UI and cairn-tf** | `/ui`, `ui_*`, binds, event macros; cairn-tf beyond the key bindings | 1 week | P1 |
| **P8 Cross-language calls** | export/call in three languages, objects as IDs, callable proxies for exported functions, marshalling, permissions, explorer listing | 1 to 1.5 weeks | P2 |
| **P9 Other lib adapters** | StringUtils, TableUtils, DateTime, DebugTools, IDManager, Other, GMCP, constants, GUIUtils, each to ✅ through P4's gates | 3 to 4 weeks | P4, P6 |
| **P10 db** | `wpmu.db` query layer; `luasql.sqlite3` shim (Mudlet's DB.lua); DB adapter to ✅ | 2 weeks | P4 |
| **P11 5.1.2 spec parity** | the rest of U6: what the new console, wrap, command-line, window, UI and item specs find in the abi (about 860 failing tests in claimed areas after P0; 14, "Compatibility suite") | 2 to 3 weeks | P0 |
| **P12 Mapper** | as designed in 14, plus 5.x additions; `speedwalk` native; the mapper UI as a cairn module in Lua and JS | 4 to 6 weeks | P1, P2 |
| **P13 cairn packages** | `cairn.chat` and `cairn.gauges`, each in Lua **and** JS in this one phase, with their shared tests | 1.5 to 2 weeks | P2 |
| optional | Go hooks to a Lua `abi` (2.3) | 3 to 4 weeks | not planned |

Suggested order: P0 (done), P1, P3 and P4 in parallel, P2, P5, then P6, P7, P8, P9, P10, P11, P12,
P13. Every cairn module lands in Lua and JS in the same phase (2.13). Until a
module reaches ✅ the resolver defaults to Mudlet's real module for it, so nothing regresses while
the adapters are built: every world keeps working on Mudlet's library from day one of P3.

## 7. Owner decisions

Decided 2026-12-03:

1. **The 5.1.2 upgrade (P0)**: go; done (1.6).
2. **R5 wording** (2.12): accepted, with the source-reading change; applied to 01-decisions.md.
3. **The standard library's name**: **cairn**, for the whole family (Lua, JS, `cairn-tf`), not only
   the UI framework (2.13).
4. **May the implementer read Mudlet's source?** Yes, as a point of reference, preferring our own
   design (2.11).
9. **Speech to text** (`stt`): stubs in the inventory; the real support is doc 18's (`mudlet.STT` over
   `speech.Manager`), which fills the `stt` table where it is built in.
10. **Addon commands**: real, on the toolbar and command palette, gated per scope, settings in
    Preferences > Scripting and `/set`/`/worldset` (4.8).
- Also: the object model and shared custom fields (2.15), thin libraries with rich query and batch
  APIs (2.14), and objects crossing languages as IDs (5.3).

Still open:

5. **The ✅ bar** (2.9): accept the thresholds (100% specs, about 90% line coverage, zero diffs in
   100,000 fuzz sequences per module, clean corpus, empty or documented surface diff), or set others.
6. **Corpus**: may we download and cache the top ~100 Mudlet-repo packages, GUIFlex and MDK for local
   equivalence runs (pinned by sha256, licences recorded), and where does the recorded game session
   come from (one of our own games, recorded with consent)?
7. **Isolated Lua states** (2.6): offer them at install for conflicts as proposed, or refuse
   conflicting installs instead?
8. **Geyser pixel getters on terminals**: with only a terminal attached, answer cells times the
   nominal 8x16 cell (proposed) or the terminal's reported pixel size?
11. **Cross-language calls**: synchronous nested calls (proposed) or async only.
12. **`db` sharing**: Mudlet's DB.lua and `wpmu.db` use the same SQLite file per world (proposed), or
    separate files. *Implemented 2026-12-03 as separate files, one per database in its owner's
    namespace (3.3 gives the reasons); for the owner to confirm.*
13. **The shared custom field limit** (2.15): 64 KiB of encoded data per object (proposed), or another.
14. **`wpmu-ui` to cairn**: rename the JS library to `cairn` with a `wpmu-ui` alias for one release
    (proposed, 2.1).

Changed from the previous version of this document: the profile and slot settings
(`lua_profile`, `lua_slot_*`) are gone, replaced by per-package needs, the resolver and the
compatibility table; the "one package or several" question for `mudlet-compat` is settled (one
package, `abi` shims and `lib`); new are the framework name, the source-reading rule, the ✅ bar and
the corpus.

---

## Appendix A: C++ entry points new in 5.1.2

Globals (49): addCommand, disableCommand, enableCommand, getAreaGraph, getCmdLineStyleSheet,
getHiddenMapMenuItems, getLabelAccessibleName, getLabelAccessibleRole, getLabelLiveRegion,
getLabelText, getLabelToolTip, getMapEnvironmentKit, getMapEnvironmentKits, getMapWidgetGeometry,
getMapWindowTitle, getMediaListener, getScrollBarVisible, getUserWindowStyleSheet,
getUserWindowTitle, getWindowGeometry, hideMapMenuItem, pumpEvents, rearmLazyGlobals,
removeCommand, resetAreaGraphLayout, resetSvgRotation, resetSvgShear, resetSvgTint,
resetSvgTransform, scrollDown, scrollUp, setAreaGraphPosition, setCommandChecked, setCommandIcon,
setCommandPinned, setCommandPulse, setCommandTooltip, setLabelAccessibleName,
setLabelAccessibleRole, setLabelLiveRegion, setMapEnvironmentKit, setMediaListener, setSvgRotation,
setSvgShear, setSvgTint, showMapMenuItem, updateSounds, waitForEvent, windowVisible.

`stt` table (19): available, cancel, close, getInfo, getLibraryPath, getModelPath, getPlatformKey,
init, initialized, listening, listModels, reloadLibrary, setSensitivity, setSilenceTimeout,
setVocabulary, start, stop, toggle, unloadLibrary.

`mmcp` fields present in 4.22.0 but missing from our inventory (7): accept, deny, peek, request,
setDoNotDisturb, startServer, stopServer.

## Appendix B: changed signatures and returns (functions we implement)

From the heuristic diff, after removing the `checkStringArg` refactor. 54 functions we implement
are flagged:

addCommandLineMenuEvent, calcFontSize, closeUserWindow, createBuffer, createLabel, deleteLine,
disableClickthrough, disableScrolling, echoLink, echoPopup, echoUserWindow, enableClickthrough,
enableScrolling, feedTriggers, getBgColor, getFgColor, getLines, getModulePath, getScroll,
hideToolBar, hideWindow, insertLink, insertPopup, installModule, installPackage, isAnsiBgColor,
isAnsiFgColor, moveWindow, pasteWindow, reloadModule, removeCommandLineMenuEvent, replace,
resetBackgroundImage, resizeWindow, scrollTo, selectString, send, setBackgroundImage,
setBorderBottom, setBorderLeft, setBorderRight, setBorderSizes, setBorderTop, setCmdLineAction,
setCmdLineStyleSheet, setFgColor, setFontSize, setLink, setMiniConsoleFontSize, setWindowWrap,
setWindowWrapHangingIndent, setWindowWrapIndent, showToolBar, wrapLine.

Some are argument-position renames inside the C++ (`windowNamePos`, `textPos`) with no visible
change; U3 confirms each against the 5.1.2 wiki entry and the specs before changing ours. Real
changes found by reading the bodies: optional window argument on `cut` and `wrapLine`;
fractional px on borders; `true` returned by the UI setters; the `mapper` optional
`enableFullErrorReporting` flags.

Placement exceptions inside 3.1/3.2 groups: `getTime`/`getEpoch` (clock: native, the formatting
language-side); `display`/`printTable` (Lua only); `sendAll` (Lua, over native `send`);
`closestColor` (native, with the colour table); `speedwalk` (native, though in Other.lua);
`table.save`/`table.load` (Lua, over vfs); `permGroup` (compat only).

## Appendix C: Lua library files, lines at 4.22.0 and 5.1.2

| File | 4.22.0 | 5.1.2 |
|---|---|---|
| CoreMudlet.lua (documentation only, not loaded) | 1,185 | 1,280 |
| CursorShapes.lua | 27 | 27 |
| DateTime.lua | 170 | 218 |
| DB.lua | 2,243 | 3,191 |
| DebugTools.lua | 106 | 110 |
| GMCP.lua | 156 | 156 |
| GUIUtils.lua | 2,932 | 3,432 |
| IDManager.lua | 582 | 651 |
| KeyCodes.lua | 330 | 330 |
| LuaGlobal.lua | 172 | 380 |
| Other.lua | 1,316 | 1,788 |
| StringUtils.lua | 217 | 411 |
| TableUtils.lua | 626 | 808 |
| TTSValues.lua | 9 | 9 |
| utf8_filenames.lua | 1,336 | 1,336 |
| geyser/Geyser.lua | 27 | 27 |
| geyser/GeyserAdjustableContainer.lua | 1,187 | 1,849 |
| geyser/GeyserButton.lua | 246 | 257 |
| geyser/GeyserColor.lua | 173 | 373 |
| geyser/GeyserCommandLine.lua | 108 | 115 |
| geyser/GeyserContainer.lua | 432 | 510 |
| geyser/GeyserGauge.lua | 393 | 612 |
| geyser/GeyserGeyser.lua | 219 | 236 |
| geyser/GeyserHBox.lua | 90 | 122 |
| geyser/GeyserLabel.lua | 1,540 | 2,161 |
| geyser/GeyserMapper.lua | 157 | 172 |
| geyser/GeyserMiniConsole.lua | 689 | 697 |
| geyser/GeyserReposition.lua | 23 | 46 |
| geyser/GeyserScrollBox.lua | 83 | 126 |
| geyser/GeyserSetConstraints.lua | 160 | 335 |
| geyser/GeyserStyleSheet.lua | 167 | 167 |
| geyser/GeyserTests.lua | 176 | 176 |
| geyser/GeyserTextEdit.lua | 86 | 95 |
| geyser/GeyserUserWindow.lua | 187 | 232 |
| geyser/GeyserUtil.lua | 58 | 58 |
| geyser/GeyserVBox.lua | 90 | 122 |
| geyser/GeyserWindow.lua | 149 | 152 |
| enable-accessibility/config.lua, generic-mapper/versions.lua | 22 | moved to src/packages |
