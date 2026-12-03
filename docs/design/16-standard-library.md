# The standard library: Mudlet 5.1.2, the native window model, mudlet-compat, cross-language calls

Status: design, written 2026-12-03 for owner review. Nothing here is implemented. The Mudlet
upgrade it audits needs a separate go-ahead; no pin, tag or library version was changed.

This document does five things:

1. Audits the move of our vendored Mudlet library from **4.22.0** to **5.1.2** (released
   2026-11-26): what changed on the C++ side we wrap, what changed in the Lua library, what the new
   specs cover, and how big the upgrade is.
2. Records the owner's ruling that we **do not run Mudlet's Geyser** by default, and proposes the
   amendment to R5, the three library layers and the per-world **profiles** (with per-slot
   overrides) that keep Mudlet's original reachable.
3. Sorts every Mudlet capability into **native Client API**, **language layer** or
   **Mudlet-compat only**, with what TF, JS and Lua get.
4. Specifies the **native window model** in Geyser's vocabulary, how the compat Geyser (our own Lua
   Geyser) sits on it, and the TF surface.
5. Designs **cross-language calls** (`export` / `call`), then proposes phases and lists the
   decisions left to the owner.

It builds on 03-go-client-api.md (the Client API), 07-lua-mudlet.md and 14-mudlet-functions.md
(the Mudlet layer as built), and 13-ui-api.md (the window manager in `ui/wm`).

## Direction (owner, decided)

- Port Mudlet's **capabilities** into our native Client API (Go), not its code. Mudlet
  compatibility comes from Mudlet's unmodified library running on our wrappers (Geyser excepted
  by default, section 2), and the wrappers call the same native API that TF and JS call.
- Geyser's vocabulary (Container, Label, MiniConsole, HBox/VBox, Gauge, UserWindow, Adjustable
  container, constraint strings like `"50%-10px"`, nesting, events) becomes the template for the
  native cross-language window model, defined once in Go.
- **Placement rule.** A capability goes in the Go Client API when it holds state or does I/O
  (windows, map, db, net, sound, timers), when it must behave the same in every language
  (colour-tag parsing for cecho/decho/hecho, text formatting, triggers, pathfinding), or when it
  is a hot path. It goes in the language layer when it works on that language's own data types
  (most of StringUtils and TableUtils; JS has natives). A few string utilities that help every
  language go native: colour strip and convert, fuzzy match, colour-aware wrap, text tables.
- Also planned: cross-language calls, a native mapper, chat tabs (like MDK's EMCO), gauges, and a
  `db:`-style query layer over our existing SQLite `store`.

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
| UI: SVG transforms | 8 | `setSvgRotation/Shear/Tint`, `resetSvg*` (4) | GUI-only image props; terminals ignore them. Mudlet's Geyser.Label calls them; the compat Geyser does not need to |
| UI: addon commands | 9 | `addCommand`, `removeCommand`, `enable/disableCommand`, `setCommandChecked/Pinned/Icon/Tooltip/Pulse` | native: a package's named commands on the client's toolbar/palette; maps to Menubar items and verbs (13-ui-api) |
| Mapper | 10 | environment kits (`get/setMapEnvironmentKit`, `getMapEnvironmentKits`), area graph layout (`getAreaGraph`, `setAreaGraphPosition`, `resetAreaGraphLayout`), map menu visibility (`hide/showMapMenuItem`, `getHiddenMapMenuItems`), `getMapWidgetGeometry` | with the native mapper (later) |
| Media | 3 | `setMediaListener`, `getMediaListener`, `updateSounds` | with media (later) |
| Script control | 3 | `waitForEvent`, `pumpEvents` (test-only per Mudlet), `rearmLazyGlobals` (test-only: lazy `matches`/`line`) | `waitForEvent` as a coroutine yield on the engine loop; the other two for the spec runner |
| Speech to text | 19 | the `stt` table (init, start, stop, models, vocabulary, sensitivity...) | **never** for now: an on-device speech model is out of scope; stubs |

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
functions (GeyserLabel), `scrollUp` and `scrollDown` (GeyserMiniConsole). Under the `compat`
profile (section 2) Mudlet's Geyser is not loaded, so these are needed only for the `mudlet`
profile; but a label made by Mudlet's 5.1.2 Geyser fails today at the first right-click menu
(`setLabelAccessibleRole` is nil: all 241 Adjustable.Container specs fail on it, 1.4). What else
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
- `DB.lua` (+948 lines) still sits on `luasql.sqlite3`, which we do not provide (DB spec 3/71
  today). See 3.3: we provide a `luasql.sqlite3` shim over `store`.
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

How to run it properly when the upgrade is approved (no pin changes until then):

1. The runner gets a per-test timeout (a spec that waits on a C++ behaviour we stub, such as
   `waitForEvent`, must fail, not hang) and a `MUDLET_SPECS` filter to run one file.
2. Fixtures: the runner sets the spec's working folder so `tests/fixtures/...` resolves through
   vfs read-only.
3. The spec-file grouping (`phase1Specs`/`phase2Specs`) grows to the 108 files, sorted into the
   phases of section 6; files for areas we have not built (Mapper, MXP, Telnet, Discord, STT,
   Spawn) are recorded but not counted against the upgrade.
4. With the compat Geyser, Mudlet's Geyser specs run against **our** Geyser (2.4).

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
part of the upgrade: under the ruling below it becomes the compat Geyser work, sized in 2.5.

---

## 2. Ruling: our own Geyser (amendment to R5), library layers and profiles

### 2.1 The ruling

The owner ruled on 2026-12-03: we do **not** run Mudlet's Geyser by default. Mudlet's Lua library
stays vendored unmodified **except `src/mudlet-lua/lua/geyser/**`**, which our loader skips. In its
place:

1. the native window model in the Go Client API, in Geyser's vocabulary (section 4), exposed as
   objects to Lua and JS and as commands and functions to TF;
2. **mudlet-compat**: our own clean-room Lua package in waypointmu-libs (R6). Its core is **Geyser**,
   written in Lua on that API, giving Mudlet packages Geyser's public API: the same class names,
   constructors, methods, the public fields packages read (`x`, `y`, `width`, `height`,
   `windowList`, `windows`, `parent`, `name`, ...), subclassing through Geyser's `:new` and
   inheritance, constraint strings and events. It also holds our wrappers for the other
   replaceable parts of Mudlet's library (the `cecho` family, later `db:`), each over `wpmu.*`.
   This document calls its Geyser "the compat Geyser".

Why: Mudlet's Geyser computes pixels in Lua and pushes them through `moveWindow`/`resizeWindow`.
On our heads that means every layout is fixed pixels rounded to cells, never reflowed per display
(14-mudlet-functions.md, "Approximations"). Our model solves layout per head in Go, so the same
Geyser package lays out properly in the GUI, in a terminal and for a screen reader, and JS and TF
get the same objects.

### 2.2 Proposed wording for 01-decisions.md (not applied)

Append to R5's decision cell:

> **Amendment (2026-12-03): Geyser and profiles.** By default the loader skips Mudlet's `geyser/**`
> files. Their public API is provided by `mudlet-compat`, our own Lua package (waypointmu-libs,
> R6) over the native Client API (16-standard-library.md), written from Mudlet's documented API
> and its specs, not by copying Mudlet's code; it must provide everything Mudlet's other,
> unmodified files call in Geyser, as Mudlet's specs verify. Mudlet's Geyser files still ship
> unmodified in the `mudlet-lua` package and run in a world whose profile is `mudlet`. Mudlet's
> Geyser specs and a set of real packages are the compatibility oracle; `mudlet-compat` follows
> Mudlet's Geyser API in a review at least once per Mudlet release (at least twice a year).

and add a row:

> | R5a | Lua library profiles | Mudlet compatibility has three layers: the native Client API
> (`wpmu.*`, the same in TF, JS and Lua); two Lua packages, `mudlet-compat` (ours) and
> `mudlet-lua` (Mudlet's, unmodified); and the C++-equivalent Go wrappers both stand on. Each
> **world** chooses a **profile**, `compat` (default: mudlet-compat's Geyser, cecho family and
> later db over `wpmu.*`, Mudlet's files for the rest) or `mudlet` (Mudlet's files throughout),
> plus per-slot overrides (`geyser`, `cecho`, `db`, `mapper`), chosen per library, never per
> function. The choice is per world, not per package, because a world's Mudlet packages share one
> Lua state and glue together through globals. Package manifests may declare a preferred profile
> and installing one offers to switch the world; switching reloads the world's scripts. Setting:
> `lua_profile=compat|mudlet` with `lua_slot_<slot>=compat|mudlet`. | owner, 2026-12-03 | LUA, UI, PKG |

### 2.3 What outside geyser/ depends on Geyser, and how it keeps working

| Dependent | What it uses | How it keeps working |
|---|---|---|
| `GUIUtils.lua` | `Geyser.Color.parse` (in `getHTMLformat` and in `closestColor`'s search); the comment-level contract that Geyser asks `mudlet.nameTakenByOtherKind` before adding | the compat Geyser provides `Geyser.Color` (parse, hex/rgb/name conversions) with the same results; GeyserColor_spec is the oracle. Better: the colour parsing is native (3.2) and `Geyser.Color` is a thin binding to it |
| `LuaGlobal.lua` | `dofile`s the 21 `geyser/*.lua` entries in its load list | the Mudlet env's `dofile` hook (we already wrap `dofile`) loads the compat Geyser at the **first** `geyser/` entry and turns the rest into no-ops, so the load order (StringUtils, TableUtils, DB, then Geyser, then GUIUtils) is unchanged and `LuaGlobal.lua` stays unmodified |
| `Other.lua` | `table.load` comment, `loadTranslations("AdjustableContainer")` | the compat Geyser's Adjustable.Container loads the same translation keys from the shipped `translations/` |
| `GeyserTests.lua` | Mudlet's manual Geyser demo, loaded by LuaGlobal | skipped with the rest; the compat Geyser ships an equivalent `Geyser.Tests` only if a package calls it (none of the fixtures do) |
| Global `Adjustable.Container` | defined by GeyserAdjustableContainer.lua | defined by the compat Geyser, same name |
| `mudlet-base-ui` (5.x starter UI) | `Adjustable.Container:new` (2), `Geyser.Label` (5), `Geyser.MiniConsole`, `Geyser.Gauge`, `Geyser.Mapper` | the compat Geyser; it is a primary fixture |
| `gui-drop` | Adjustable containers (22 references), Geyser.Label | the compat Geyser; fixture |
| `generic_mapper` | one `Geyser.Mapper:new` for its own window | `Geyser.Mapper` over the native map widget; until the mapper is built, a placeholder Label as today |
| `mudlet-tutorial` | 24 Geyser references (labels, containers) | the compat Geyser; fixture |
| `Geyser.windowList`, `Geyser.hideAll/showAll`, `Geyser.add` | used directly by the default packages | provided |
| C++ events Geyser listens to | `sysWindowResizeEvent`, `sysUserWindowResizeEvent`, label callbacks | native elements re-solve on resize themselves; the compat Geyser raises Geyser's own `reposition` hooks and keeps the events for packages that listen |

A package that mixes Geyser with the plain functions (`Geyser.Label:new{name = "hp"}` then
`setLabelStyleSheet("hp", ...)` or `echo("hp", ...)`) keeps working because the Mudlet window
registry (`lang/lua/mudlet/windows.go`) becomes a **view over the native window model**: one
namespace of element names per world, whichever API created the element (section 4.4).

### 2.4 Keeping compatible while Mudlet's Geyser changes

Geyser's history (commits touching `src/mudlet-lua/lua/geyser`): about 6 in 2024, about 10 in
2025, about 4 in January to July 2026, then about **80 in August to November 2026** (the 5.0 and
5.1 burst). Of those 80: **61 fixes**, mostly to its own Qt and pixel layout code, which has no
counterpart in ours; **13 improvements** (speed, screen reader); **5 additions** (for example
`Geyser.List`, and adjustable containers that move but do not resize). `Geyser.List` and
`Geyser.ListItem` are on Mudlet's development branch after 5.1.2, with their own specs.

The agreed process (owner):

- **A review per Mudlet release, at least twice a year.** Every Geyser commit since the last
  review is sorted into one of three: **API addition** (port it to the compat Geyser: new class, method,
  field, constructor option), **behaviour change** (check it against the specs; change ours if the
  spec says so), **internal fix** (skip). The sorted list is kept in waypointmu-libs as
  `mudlet-compat/REVIEW-<mudlet tag>.md`.
- **Oracle:** Mudlet's Geyser spec files at the new tag run against the compat Geyser (12 new Geyser spec
  files in 5.1.2, plus GeyserLabel, GeyserButton, GeyserAdjustableContainer, GeyserStyleSheet from
  4.22). A spec that inspects Mudlet's internals rather than the public API (pixel values from
  Qt, private fields) is recorded as "internal" with a reason, once, in the review.
- **Fixtures:** real packages, installed by pkg/mpkg into a headless world, laid out at two head
  sizes (a 1600x900 GUI and an 80x24 terminal), with the resulting window tree compared with a
  golden: `mudlet-base-ui`, `gui-drop`, `mudlet-tutorial` and `generic_mapper` (Mudlet's own),
  GUIFlex, and demonnic's MDK (EMCO, SUG, gauges, TextGauge, LoggingConsole). Third-party fixtures
  are pinned by sha256 in the test data with their licences.
- **Never** a merge of Mudlet's Geyser into ours, and never both Geysers in one world.

### 2.5 What "clean-room" means for us

Both projects are GPL (Mudlet GPL-2.0-or-later, ours GPL-3.0-or-later), so copying would be
lawful; clean-room is a **design choice**: our Geyser is a thin layer over a native model, not a
pixel engine, and copying theirs would import the design we are replacing. Rules:

- Write from Mudlet's **documented API** (the Mudlet wiki's Geyser manual, the ldoc
  comments' public signatures), the **specs**, and observed behaviour of the fixtures.
- Do not copy function bodies. Reading Mudlet's code to answer "what does this public field hold"
  is fine; the answer goes in our own words and our own code, and the review notes say where it
  came from.
- Keep names, argument orders, defaults and error messages that packages rely on, because those
  are the API.

**Size.** Mudlet's Geyser at 5.1.2 is **8,640 lines** (5,747 without comments and blank lines),
about **413 functions** across 21 files; the largest are GeyserLabel (2,161), the
AdjustableContainer (1,849), MiniConsole (697), Gauge (612) and Container (510). Most of that is
work that moves into Go (constraint solving, pixel layout, stylesheet assembly, gauge drawing,
adjustable title bars and resize handles). The compat Geyser keeps the class tree, the public fields,
constructor option handling and forwarding: **estimate 2,000 to 2,800 lines of Lua** (a quarter to
a third of theirs), plus about 1,500 to 2,500 lines of Go in `ui/wm` for what the native model
gains (section 4).

### 2.6 Library layers, profiles and slots (proposed design; decision open)

Three layers, like what a binary links against:

| Layer | What | Where |
|---|---|---|
| 1. Native Client API | `wpmu.ui`, `wpmu.map`, `wpmu.store`/`wpmu.db`, `wpmu.text`, `wpmu.color`, ...: identical in TF, JS and Lua | Go (waypointmu) |
| 2. Lua library packages | `mudlet-compat` (ours, clean-room: Geyser, the cecho family, later db and mapper glue, all over `wpmu.*`) and `mudlet-lua` (Mudlet's, unmodified) | waypointmu-libs `.wpk` (R6) |
| 3. C++-equivalent hooks | `createLabel`, `moveWindow`, `sendGMCP`, ...: our Go wrappers (lang/lua/mudlet) over layer 1 | Go |

Both layer-2 packages stand on layer 3, and layer 3 on layer 1, so Mudlet's original Geyser still
runs (it just positions in pixels, as phase 2 does today).

**Profiles** choose, per world, which package provides each replaceable part (a **slot**):

| Slot | `compat` profile (default) | `mudlet` profile | Notes |
|---|---|---|---|
| `geyser` | mudlet-compat's Geyser on the native window model | Mudlet's `geyser/**` | constraints reflow per head only with compat |
| `cecho` | the native colour-tag parser (`wpmu.text`), Mudlet names bound by mudlet-compat | GUIUtils' Lua | covers `cecho/decho/hecho` and every variant |
| `db` | Mudlet's DB.lua on our `luasql.sqlite3` shim, until a native one exists | same | the slot exists now so the later switch is a profile change |
| `mapper` | the native mapper (when built) | Mudlet's `generic_mapper` package over our mapper wrappers | `mudlet` until the native mapper exists |

Everything not in a slot (StringUtils, TableUtils, Other, IDManager, GMCP, DateTime, the rest of
GUIUtils) always comes from `mudlet-lua`, unmodified.

Rules:

- **Per world, not per package.** A world's Mudlet packages share one Lua state and glue together
  through globals (one package docking its gauges into GUIFlex's containers), so they must see one
  Geyser. One provider per slot per world.
- **Per-slot overrides** on top of a profile (for example `compat` but Mudlet's `db:`), chosen per
  library, never per function.
- **Manifests** may declare a preferred profile or slot providers (`profile: "mudlet"`, or for a
  Mudlet package an optional `wpmu_profile` field in `config.lua`); installing one into a world
  with another choice warns and offers to switch that world.
- **Switching reloads** the world's scripts (its Lua state is rebuilt).
- `mudlet-compat` must provide everything Mudlet's other unmodified files call in Geyser
  (`Geyser.Color.parse` from GUIUtils, the `Adjustable` global, ...), verified by Mudlet's specs.
- The `mudlet-lua` `.wpk` keeps shipping Mudlet's `geyser/` files: the loader skips them under
  `compat` and loads them under `mudlet`.
- **Later option:** run a self-contained package in its own isolated Lua state with its own
  profile; it cannot share globals with the world's other packages.

**Settings.** Per world: `lua_profile=compat|mudlet` and overrides `lua_slot_geyser`,
`lua_slot_cecho`, `lua_slot_db`, `lua_slot_mapper` (`compat|mudlet`); `/worldset <world>
lua_profile=mudlet` works before any UI exists (phase 1 escape hatch).

**UI.** In the package manager, right-clicking a package offers "Switch this world to the Mudlet
original / WaypointMU compat profile", and a package that declares a profile shows it. In
Preferences > Scripting > Libraries, a small library and object explorer lists each slot with its
provider, version, whether the choice is global or per world, and which installed packages use it;
it drills down into the classes and functions each layer exposes (native or Lua, with signatures
from the binding tables); per-world override and reset. wpmu gets `/lib profile <compat|mudlet>
[world]`, `/lib slot <slot> <compat|mudlet> [world]`, `/lib show [slot]`.

---

## 3. Classification: native, language layer, Mudlet-compat only

Legend: **(a) native Client API** (Go; TF, JS and Lua each get a binding); **(b) language layer**
(each language's own library; no Go); **(c) Mudlet-compat only** (exists only inside the Mudlet
layer, built on (a)). "Exists" says whether the capability is in waypointmu `main` today. The TF,
JS and Lua names are **proposed** spellings for review; where a binding already exists, its current
name wins and this table is corrected when the work is done.

### 3.1 C++ function groups

| Group (Mudlet source) | Count 5.1.2 | Class | TF | JS | Lua (`wpmu.*`) | Exists |
|---|---|---|---|---|---|---|
| Output and the line cursor: `echo`, `insertText`, `selectString`, `selectSection`, `replace`, `deleteLine`, `setFgColor`..., `moveCursor*`, `getLines`, `copy`/`paste` (UI) | ~60 | (a) | `/echo`, `/substitute`, `/hilite`-family; new `/ui echo <win>` | `wpmu.echo`, `line.select/replace/gag/style` | `wpmu.echo`, `wpmu.line.*` | yes (line, trigger.Cursor); per-window consoles in phase 2 |
| Temp triggers, aliases, timers, keys (`temp*`, `kill*`, `enable*`/`disable*`, `exists`, `isActive`, `tempKey`) | ~45 | (a) | `/def`, `/trig`, `/repeat`, `/bind` | `wpmu.trigger`, `wpmu.alias`, `wpmu.timer`, `wpmu.key` | same | yes (trigger, timer); keys with packages |
| Permanent tree (`perm*`, `setScript`, `getScript`, `appendScript`, groups, `setTriggerStayOpen`) | ~20 | (c) over (a) | n/a | n/a | n/a | packages phase |
| Events (`raiseEvent`, `raiseGlobalEvent`, `registerAnonymousEventHandler`, `waitForEvent`) | 5 | (a) | `/hook`, `/trigger -h` | `wpmu.on`, `wpmu.emit` | same | yes (event bus); `raiseGlobalEvent` across worlds new |
| GMCP, MSDP, ATCP, telnet (`sendGMCP`, `sendMSDP`, `sendATCP`, `sendTelnetChannel102`, `addSupportedTelnetOption`, `feedTelnet`) | 7 | (a) | `/gmcp`, `gmcp()` | `wpmu.gmcp` | same | GMCP yes; MSDP/ATCP later |
| Connection (`send`, `sendAll` is Lua, `connectToServer`, `disconnect`, `reconnect`, `getConnectionInfo`, `getNetworkLatency`, encoding) | ~12 | (a) | `/send`, `/connect`, `/dc` | `wpmu.send`, `wpmu.world` | same | yes |
| Windows and widgets (`createLabel`, `createMiniConsole`, `openUserWindow`, `createScrollBox`, `createCommandLine`, `createTextEdit`, `moveWindow`..., stylesheets, borders, fonts) | ~150 | (a) model + (c) names | `/ui` (4.6) | `wpmu.ui.*` classes | `wpmu.ui.*` classes | yes (ui/wm; Mudlet registry in phase 2) |
| Accessibility (`set/getLabelAccessible*`, `LiveRegion`, `announce`) | 7 | (a) | `/ui set x role=...` | `el.role`, `el.label`, `el.live`, `wpmu.announce` | same | role/label yes; live, announce new |
| Addon commands (`addCommand` ...) | 9 | (a) | `/ui command` | `wpmu.ui.commands.add` | same | new (Menubar exists) |
| Links and popups (`echoLink`, `insertLink`, `setLink`, `echoPopup`, ...) | 8 | (a) | `/echo -l` (new), MXP links | `wpmu.echo` with `link` spans | same | yes (Span.Link) |
| Mapper (`TLuaInterpreterMapper.cpp`) | ~150 | (a) | `/map` commands, `room()`, `path()` | `wpmu.map` | `wpmu.map` | designed (14), not built |
| Media (`playSoundFile`, `playMusicFile`, `playVideoFile`, `stop*`, `loadSoundFile`, `receiveMSP`, listeners) | 23 | (a) | `/sound`, `/music` | `wpmu.media` | same | `media` package skeleton |
| Files (`io`, `lfs`, `getMudletHomeDir`, `loadRawFile`, `addFileWatch`) | ~8 | (a) vfs | `tfopen()` etc. | `wpmu.fs` | `wpmu.fs` | yes (vfs) |
| HTTP (`getHTTP`, `postHTTP`, `putHTTP`, `deleteHTTP`, `customHTTP`, `downloadFile`, `openUrl`) | 8 | (a) | `/fetch` | `wpmu.fetch` | same | fetch yes (https GET); methods new |
| Sockets (`sendSocket`), IRC (`openIRC`, `sendIrc`, `setIrc*`) | 10 | (a) for chat transports | `/irc` later | `wpmu.net` | same | later |
| MMCP (`mmcp.*`) | 25 | (a) | `/chat` | `wpmu.chat` | same | later; feeds chat tabs |
| Speech (`tts*`, `stt.*`) | 19 + 19 | (a) tts; stt never | `/speak` | `wpmu.speech` | same | later |
| Stopwatches, time (`createStopWatch`..., `getTime`, `getEpoch`, `getTimestamp`) | ~17 | (b) except clock | n/a (TF has `time()`) | `Date`, `performance` | Lua only | yes |
| Clipboard (`getClipboardText`, `setClipboardText`) | 2 | (a) | `clip()` | `wpmu.clipboard` | same | yes |
| Profile, modules, packages (`installPackage`, `getPackages`, `getModuleInfo`, `setProfileInformation`, ...) | ~25 | (c) over pkg | n/a | n/a | n/a | yes (pkg/mpkg) |
| Config (`setConfig`, `getConfig`), commands history, command line (`printCmdLine`, `appendCmdLine`, suggestions, blacklist) | ~15 | (a) input | `/input`, `kbpoint()` | `wpmu.input` | same | partly |
| Logging (`startLogging`), replay (`loadReplay`) | 3 | (a) | `/log` | `wpmu.log` | same | yes (log); replay later |
| Discord (22), `spawn`, `closeMudlet`, `getProcessID`, memory stats, spell check (4) | ~32 | never / (c) stubs | n/a | n/a | n/a | stubs |

### 3.2 Mudlet Lua library groups

| Group (file) | Class | Native names (TF / JS / Lua) | Exists |
|---|---|---|---|
| Colour tags: `cecho`, `decho`, `hecho` and every variant (`*insertText`, `*echoLink`, `*insertLink`, `*Popup`, `*replace`, `*replaceLine`, `*feedTriggers`), `xEcho`, `ansi2decho`, `ansi2string`, `cecho2decho` / `decho2cecho` / `hecho` conversions, `getHTMLformat`, `color_table` | **(a)** one Go parser for `<name>`, `<r,g,b:r,g,b>`, `#rrggbb` tags | TF `/cecho [-w win] text`, `cecho()`; JS `wpmu.echo.c/d/h(text, {window})`, `wpmu.color.parse/convert/strip`; Lua `wpmu.cecho` etc. (the Mudlet names come from the `cecho` slot) | no (Lua only today) |
| Colour strip and convert, `closestColor`, `Geyser.Color.parse` | (a) | `color_strip()`, `color_convert()`; JS/Lua `wpmu.color.*` | no |
| Fuzzy match (5.x `StringUtils` and SUG-style suggestions), colour-aware wrap, text tables (MDK's `TextFormatter`, `ftext`) | (a) | `fuzzy()`, `wrap()`; JS/Lua `wpmu.text.fuzzy/wrap/table` | no |
| String helpers: `string.split/trim/starts/ends/title/cut/enclose/genNocasePattern/patternEscape/findPattern`, `utf8` helpers, `f` | (b) | JS has natives; TF has `strstr()` etc.; Lua keeps Mudlet's | yes (Mudlet's Lua) |
| Table helpers (`TableUtils`: `table.contains/keys/size/union/...`, `spairs`, `printTable`, `display`) | (b) | Lua only (`display` uses Inspect.lua) | yes |
| `table.save/load`, `remember`/`saveVars`/`loadVars` | (b) on (a) vfs | | yes |
| `DateTime` (`datetime:parse`, `shms`) | (b) | | yes |
| Events dispatch (`registerAnonymousEventHandler`, `killAnonymousEventHandler`, `dispatchEventToFunctions`), `IDManager` (`registerNamedEventHandler`, named timers and triggers) | (c) over (a) event bus | native: `wpmu.on` with a handler id, so named handlers need no Lua bookkeeping | event bus yes; ids new |
| `speedwalk` family, `pauseSpeedwalk`... | (a) with the mapper (walking with delay, stop on failure) | `/walk`, `wpmu.map.walk` | no |
| `sendAll`, `xor`, `io.exists`, `getColorWildcard`, `phpTable`, `timeframe` | (b) | | yes |
| `db:` (DB.lua: schema, `db:add/fetch/update/delete/merge_unique`, query builders `db:eq/like/in_/AND/OR`, `db:aggregate`) | **(a)** query layer over `store` + (c) DB.lua on a `luasql.sqlite3` shim | TF `/db`, `db_fetch()`; JS `wpmu.db.open(name).sheet(s).where({...})`; Lua `wpmu.db` | `store` (SQLite, async) yes; layer and shim new |
| Gauges (`createGauge`, `setGauge`, `moveGauge`, ...) | (a) Gauge widget + (c) names | `/ui gauge`; `wpmu.ui.Gauge` | Gauge yes |
| `createConsole`, `handleWindowResizeEvent`, `showColors`, `showAnsiColors` | (c) | | yes |
| `GMCP.lua` (`gmod`: module enable/disable bookkeeping) | (a) GMCP module negotiation | `/gmcp enable X`; `wpmu.gmcp.enable` | partly |
| `DebugTools` (`showCaptureGroups`, `printError`, `printDebug`) | (b) | | yes |
| `KeyCodes`, `CursorShapes`, `TTSValues` constants | (c) | | yes |
| Geyser (all of `geyser/`) | **(a) model + the compat Geyser** | section 4 | model yes; Geyser vocabulary new |
| Chat tabs (MDK EMCO: tabbed consoles with routing, timestamps, blinking, logging) | (a) | `/ui chat`; `wpmu.ui.Chat` | new |

### 3.3 Placement decisions inside groups

- `cecho` is native but **Mudlet's own `cecho` still runs when the world's `cecho` slot is `mudlet`**: the
  native one must give byte-identical spans on GUIUtils_spec, which then guards both.
- `db:` gets **two** layers on purpose: Mudlet's DB.lua unmodified on a small `luasql.sqlite3`
  shim (connection, cursor, `execute`, `fetch`, `close`, `escape`) over `store.DB` for
  compatibility, and a native query layer for JS, TF and new Lua. Both write the same SQLite file
  under the world's `/profile/db/`, so a Mudlet package's sheets are visible to JS. `store` is
  async on a worker; the shim blocks the calling coroutine (yield and resume), as `wait` does.
- Fuzzy match and text tables are native because TF has no way to write them efficiently and
  both chat tabs and command suggestions need them in Go.
- `speedwalk` is native because walking is timed I/O on the engine loop and the mapper owns paths.

Appendix B lists the individual functions where placement differs from the group.

---

## 4. The native window model in Geyser's vocabulary

### 4.1 Classes, defined once in Go

The model lives in `ui/wm` (the window manager from 13-ui-api.md) as element kinds with typed
props; the bindings generate their classes from one table (`ui/wm/kinds.go`, new), so the three
languages cannot drift.

| Geyser class | Native kind | ui/wm today | What is new in Go |
|---|---|---|---|
| `Geyser.Container` | `container`: a box with `x`, `y`, `width`, `height` constraints, children placed inside it | `layer` / Stack with `layout.dir = "abs"` | the Geyser constraint grammar (4.2), `show/hide` cascading, `windowList` order = z |
| `Geyser.HBox` / `Geyser.VBox` | `hbox` / `vbox`: children share the width/height by `h_stretch_factor` / `v_stretch_factor`, fixed children (`h_policy = Geyser.Fixed`) keep their size | Stack row/column with `grow` | stretch factors map to `grow`; fixed policy to a basis |
| `Geyser.Label` | `label`: text or HTML-ish runs, stylesheet subset, image, click/double/release/move/wheel/enter/leave, tooltip, cursor, accessibility name/role/live, flyout menus (`Geyser.Label:createRightClickMenu`, nested labels) | `label` node; `ui/qss` stylesheet subset | flyout/right-click menus as a `menu` prop; `live` |
| `Geyser.Button` | `button`: label with states (`twoState`, `clickCommand`, `toolTip`) | Button | two-state, per-state style |
| `Geyser.MiniConsole` | `console`: scrollback, wrap, font size, scroll bar, autowrap, links | `console` node | wrap width and indents in Go (one wrap for every language), per-console buffer size |
| `Geyser.Gauge` | `gauge`: `value`/`max`, text, orientation (`horizontal`, `vertical`, `goofy`, `batty`), front/back styles, clickthrough | Gauge | native, not three labels; orientations; text overlay |
| `Geyser.CommandLine` | `input` | Input / `cmdline` node | action callback, per-line history |
| `Geyser.TextEdit` | `editor` | Editor | selection API (5.x TextEditSelection spec) |
| `Geyser.ScrollBox` | `scroll` container | `scroll` node | |
| `Geyser.UserWindow` | a **Window** with surface `dock` (docked) or `float`, or `window` (an OS window, extensions only) | Window | `docked`, `dockPosition`, `restoreLayout`, title |
| `Adjustable.Container` | a **Window** with surface `float`, `lockStyle` (`standard`, `border`, `full`, `light`), attach to a border (surface `dock` on that edge), minimise, auto-save of position | Window float/dock, snapping, minimise | lock styles; `autoSave`/`autoLoad` per world (window-layout store already exists); movable-but-not-resizable |
| `Geyser.Mapper` | `map` widget | catalogue `map` | with the native mapper |
| `Geyser.List`, `Geyser.ListItem` (Mudlet development, after 5.1.2) | `list` | List | when Mudlet releases it |
| chat tabs (MDK EMCO, not Geyser) | `chat`: Tabs of consoles with routing rules, unread counts, blink, timestamps, per-tab logging | Tabs + Console | new widget kind |

### 4.2 Constraints

One grammar in Go (`ui.ParseLength`, extended), used by every language and by Geyser:

- numbers are px; `"Npx"`, `"N%"` of the parent, `"Nc"` characters of the parent's font (Geyser's
  unit; our cell), sums and differences: `"50%-10px"`, `"100%-2c"`;
- a leading `-` measures from the far edge (`x = "-20%"` is 20% from the right), as in Geyser;
- `"auto"` and `"Nfr"` stay ours (Stack/Grid only).

Constraints are kept as given and **solved per head**: px in the GUI, cells in wpmu (the cell is the
head's real cell size, 8x16 px only when unknown), so a Geyser layout reflows on a resize and
differs per display instead of being one set of rounded pixels. `get_x()`, `get_y()`,
`get_width()`, `get_height()` (Geyser's getters) answer px for the head that last reported, or
the GUI head when there is one.

### 4.3 Bindings

| | Lua (`wpmu.ui`) | JS (`wpmu.ui`) | TF |
|---|---|---|---|
| create | `wpmu.ui.Label:new{name = "hp", x = 0, y = "-3c", width = "20%", height = "3c"}` or `wpmu.ui.Label{...}` | `new wpmu.ui.Label({name: "hp", x: 0, y: "-3c", width: "20%", height: "3c"})`; the 13-ui-api factories (`Label({...})`) stay as aliases | `/ui label hp -x=0 -y=-3c -w=20% -h=3c [-parent=box]` |
| nest | `wpmu.ui.Label:new({...}, box)` (Geyser's second argument) or `box:add(lbl)` | `new Label({...}, box)` or `box.add(lbl)` | `-parent=box` |
| set | `lbl:echo(text)`, `lbl:setStyleSheet(css)`, `lbl.value = 3` | `lbl.echo(text)`, `lbl.style = ...`, `lbl.value = 3` | `/ui echo hp <text>`; `/ui set hp value=3`; `ui_set("hp", "value", 3)` |
| read | `lbl.x`, `lbl:get_width()` | `lbl.x`, `lbl.width` (px getter `lbl.box.w`) | `ui_get("hp", "width")` |
| events | `lbl:setClickCallback(fn)`, `lbl:on("click", fn)` | `lbl.on("click", fn)` | `/ui on hp click=/heal` (a macro; args `%1` button, `%2` x, `%3` y) |
| subclass | `local Bar = wpmu.ui.Gauge:new_class()`, Geyser style `:new` chains | `class Bar extends wpmu.ui.Gauge {}` (ES classes; constructors call `super`) | n/a: a macro that wraps `/ui` |
| delete | `lbl:delete()` | `lbl.dispose()` | `/ui delete hp` |

Names follow the decisions record: camelCase in JS; in Lua the Geyser names are kept as Geyser
spells them (`get_x`, `setStyleSheet`, `h_stretch_factor`), since those are the vocabulary.

### 4.4 How the compat Geyser and Mudlet's functions land on it

- **The compat Geyser** is the core of the Lua package `mudlet-compat` (waypointmu-libs, R6), defining the global
  `Geyser` and `Adjustable` tables. Each Geyser object holds a native element (`self._el`) and
  mirrors the public fields packages read (`name`, `x`, `y`, `width`, `height`, `parent`,
  `windowList`, `windows`, `type`, `hidden`, `auto_hidden`, `h_policy`...). Setting a field through
  Geyser's methods (`move`, `resize`, `reposition`, `setStyleSheet`, `echo`) patches the element;
  a package that writes the field directly and then calls `reposition()` also works, because
  `reposition` re-reads the fields. Inheritance uses Geyser's own pattern
  (`Geyser.Container:new(cons, container)` copying the class table, `parent`-chained metatables),
  so packages that subclass (`MyLabel = Geyser.Label:new({...})` used as a class) keep working.
- **Mudlet's C++-named functions** (`createLabel`, `setLabelStyleSheet`, `moveWindow`,
  `getWindowGeometry`, ...) stop keeping their own registry: `windows.go` becomes a name index over
  the world's native elements. A label made by `wpmu.ui.Label` in JS is reachable by
  `setLabelStyleSheet(name)` in Mudlet Lua and the reverse; names are unique per world across
  kinds (5.x's rule). `moveWindow(name, x, y)` sets px constraints, as Mudlet does.
- **Mudlet's Geyser (profile or `geyser` slot `mudlet`)** keeps today's path: its pixel calls land on the same
  elements with px constraints; nothing reflows, as now.

### 4.5 Mapping to the ui/wm surfaces of 13-ui-api.md

| Geyser | Surface | GUI | wpmu |
|---|---|---|---|
| element in the main window (`Geyser` root) | the console window's overlay layer | absolutely placed over the output | over the game text, in cells; borders shrink the text |
| `setBorderTop/...` | console inset | output pane inset | text area shrinks |
| UserWindow docked | `dock` on its edge | docked panel | edge region |
| UserWindow floating, Adjustable.Container | `float` | movable window | boxed overlay; F6 cycles, Alt-arrows move |
| Adjustable.Container attached to a border | `dock` | docked, resizable | edge region |
| several Adjustables in one place | `tab` group (ours, optional) | tabs | tab strip |
| `Geyser.UserWindow` with `restoreLayout` | the world's window layout | saved per world | saved per world |

### 4.6 The TF surface

TF has no UI today. It gets one command and a few expression functions (gtfparser can register Go
builtins with `RegisterFunction`; TF macros are callable as functions in `$[...]` with `/return`):

- `/ui <kind> <name> [-x= -y= -w= -h= -parent= -style= -text= -value= -max= -surface= -dock=]`
  with kinds `container hbox vbox label button gauge console input editor scroll window chat map`;
- `/ui echo <name> <text>` (with `-c` for colour tags), `/ui set <name> <prop>=<value>...`,
  `/ui on <name> <event>=<macro>`, `/ui show|hide|delete <name>`, `/ui list`;
- functions: `ui_new(kind, name, opts)`, `ui_set(name, prop, value)`, `ui_get(name, prop)`,
  `ui_echo(name, text)`, `ui_exists(name)`;
- binding without code: `/ui bind hp value=gmcp:Char.Vitals.hp max=gmcp:Char.Vitals.maxhp`,
  evaluated natively (13-ui-api's sources), which covers most TF status bars with no macro running
  per update.

Event macros run as TF macros on the engine loop with the event's fields as positional
parameters and `%{ui_name}`, `%{ui_event}` set.

### 4.7 What the Go side gains (sizes)

| Item | Estimate |
|---|---|
| element kinds table and generated bindings (Lua, JS), TF `/ui` | 900 lines |
| constraint grammar and per-head solve for `container` | 300 |
| hbox/vbox stretch and fixed policies | 150 |
| gauge orientations and text overlay; label menus; live regions | 400 |
| Adjustable lock styles, attach/detach, auto-save | 400 |
| chat widget (tabs, routing, unread, timestamps, logging) | 600 |
| Mudlet registry as a view over elements | 300 (net, removes code) |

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
- `wpmu.exports(pattern)` lists names with their `doc` and `args`, for the library explorer (2.6).

### 5.2 Where it runs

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
| function, userdata, element | error `unmarshallable` (elements pass by name) | same | n/a |

Copying, never sharing: the callee gets a deep copy. Cycles, depth over 32 or more than 1 MB of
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

---

## 6. Phases

Sizes are rough, in working days of one engineer with Claude.

| Phase | Content | Size | Depends on |
|---|---|---|---|
| **P0 Mudlet 5.1.2** (needs the go-ahead) | U1 to U5 of 1.5: library package, inventory +75, return shapes, cheap new UI functions, runner timeouts/fixtures, whole-file aborts fixed, 5.1.2 baseline recorded | 7 to 8 days | |
| **P1 Native window model** | element kinds table, constraint grammar, hbox/vbox, gauge, adjustable lock styles, Mudlet registry as a view, Lua and JS class bindings, the `lua_profile=mudlet` escape hatch | 2.5 to 3 weeks | P0 helpful, not required |
| **P2 mudlet-compat Geyser** | the Lua package, loader skip/substitute of `geyser/`, Geyser specs green, fixtures (`mudlet-base-ui`, `gui-drop`, `mudlet-tutorial`, GUIFlex, MDK) laid out at two sizes; first REVIEW file | 2.5 to 3 weeks | P1 |
| **P2b Profiles and slots** | `lua_profile` and slot settings, manifest preferences, reload on switch, package-manager switch, Preferences > Scripting > Libraries explorer, `/lib` | 1 to 1.5 weeks | P2 |
| **P3 Native text** | colour-tag parser (cecho/decho/hecho) and its slot, colour strip/convert, fuzzy, colour-aware wrap, text tables; TF `/cecho` and functions | 1.5 weeks | |
| **P4 TF UI** | `/ui`, `ui_*` functions, binds, event macros | 1 week | P1 |
| **P5 Cross-language calls** | export/call in three languages, marshalling, permissions, explorer listing | 1 to 1.5 weeks | |
| **P6 db** | `luasql.sqlite3` shim (DB spec), native query layer for JS/TF/Lua | 1.5 to 2 weeks | |
| **P7 Chat tabs** | `chat` widget, routing rules, MMCP later | 1.5 weeks | P1 |
| **P8 Mapper** | as designed in 14 (model, paths, map widget, `.dat` import) + 5.x additions (environment kits, area graph); `speedwalk` native; mapper slot | 4 to 6 weeks | P1 |
| **P9 5.1.2 spec parity** | U6: fix what the new console/window/UI/item specs find | 2 to 3 weeks | P0 |

Suggested order: P0, P1, P2 (the ruling's core), P3 and P5 in parallel, P4, P9, P2b, P6, P7, P8.

## 7. Open decisions for the owner

1. **Go-ahead for the 5.1.2 upgrade (P0)**, and whether it lands before or after the compat Geyser
   (before is cheaper: Mudlet's 5.1.2 Geyser specs then test ours from day one).
2. **R5 amendment and R5a**: accept the wording in 2.2 as is, or change it.
3. **Profiles and slots**: adopt the design in 2.6 and the `compat` defaults, in particular
   `cecho=native` by default (risk: a byte difference shows in a package; mitigated by
   GUIUtils_spec) and `mapper=mudlet` until the native mapper exists.
4. **Fixture packages**: may we pin GUIFlex and demonnic's MDK (and which versions) as test data in
   waypointmu, with their licences, or keep them in a separate test-data repository?
5. **Geyser getters on terminals**: `get_width()` and friends answer GUI px when a GUI head is
   attached; with only a terminal, answer cells times the nominal 8x16 cell (proposed) or the
   terminal's reported pixel size?
6. **Speech to text** (`stt`, 19 functions): never (proposed), or later behind an extension?
7. **Addon commands** (`addCommand` family): give packages a place on the client's toolbar and
   command palette (proposed, GUI; wpmu shows them in a `/commands` menu), or stubs only?
8. **Cross-language calls**: synchronous nested calls as proposed, or async-only (simpler to
   reason about, harder to use from TF and Mudlet triggers)?
9. **`db` sharing**: Mudlet DB.lua sheets and the native query layer write the same SQLite file
   per world (proposed), or separate files?
10. **Isolated package states (later option)**: offer running a self-contained package in its own
    Lua state with its own profile (it cannot share globals), or keep one state per world only?
11. **Where `mudlet-compat` lives**: one package with Geyser, the cecho bindings and later db/mapper
    glue (proposed), or one package per slot (finer updates, more packages to sign and pin)?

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
