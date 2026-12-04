# WaypointMU decisions

Status: approved 2026-12-02

The decision record. Every conflict between the design documents and every technical open question has a ruling here. Where another design document disagrees with this file, **this file wins**.

The owner set rulings R1 to R7 (R7 revises R4); everything else was decided on technical judgement. Rows marked **(override)** changed what a draft originally said; all drafts in `docs/design/` have been updated to match.

## Owner rulings

**R1. gtf (now wpmu) is the TF reference.** The TF split follows what gtf already does: gtf's `internal/client` (hosts.go, glue.go, session.go, restart*), `internal/ui` and its use of gtfparser are the reference for the TF host adapter and TF behaviour. squatClientDaemon's `pkg/tfengine` is not. Where they differ, gtf wins; sCD code is ported only for features gtf lacks.

**R2. zstd for our own formats.** Any format we define uses zstd (pure Go, `github.com/klauspost/compress/zstd`, no cgo): CMCP 0.3 and extension packages as tar+zstd, forwarding compression, scrollback and log archives, compressed bytecode caches. Formats we read for compatibility stay as they are: `.mpackage` (zip), Mudlet `.xml`, MCCP2 (zlib).

**R3. SQLite only.** DuckDB is removed entirely: no `wpmu_duckdb` tag, no analytics API. The store is pure-Go SQLite (`modernc.org/sqlite`); `wpmu_nodb` stays as the opt-out.

**R4. CMCP 0.2 through the `cmcp-0.2` extension** (its protocol part revised by R7: the protocol core is the engine's; `cmcp-0.2` presents). CMCP 0.2 JSON is interpreted only by `cmcp-0.2`, the client's first QuickJS module: a built-in TypeScript extension (`ext/cmcp-0.2/`, bundled with esbuild, `go:embed`, loaded per world, switchable per world) that turns 0.2 definitions, layout packs and merge-patched data into widget-standard elements through the public `wpmu.*` API. No CMCP client logic is written or merged in Go.

**R7. The CMCP protocol core is in the engine (2026-12-02; reverses the R4 rule "no CMCP client logic in Go").** The engine's Go package `cmcp` owns the CMCP protocol, one core per game connection on the loop: the gate and handshake (`Cobra.Server`, `Cobra.Hello`, `Cobra.Welcome`) and edition negotiation (0.2 now, 0.3 later); scopes, owners, epochs, contexts, subscriptions with their union and limits; seq, full snapshots, RFC 7386 merge patches, resync on a gap, dropping stale data; definition, pack and (0.3) script-package fetch with sha256, signature, origin pinning, consent and the cache; `Cobra.Cmd` ids, the catalogue, argument and rate checks, `Cobra.Reply` routing; `Sound.*` routing and the hostile-content limits. It is the Go code that already existed and was proven message for message (wpmu's built-in client over the CMCP Go SDK), moved into the engine. JavaScript reads that state through `wpmu.cmcp.*` (state, events, subscribe, a `cmd` that returns a promise, verified content) and never applies a protocol rule. `cmcp-0.2` shrinks to the 0.2 presentation: the definition and JSON layout packs to widget-standard nodes, binding, and running pack actions; drawing stays in each front end. Reasons: one core for every front end, including headless and the WebAssembly browser build (Go compiles to wasm); no JavaScript round trips for bookkeeping; game packages cannot interfere with protocol state; and the code already exists and is proven 1:1. Also confirmed: a 0.3 package reads every file of its own package (PNG, CSS, XML, JSON, sounds, fonts) through `wpmu.pkg.asset(path)`, covered by the package's hash and signature, and has a private folder and store of its own, with a standard `localStorage` (5 MiB per package per world, `QuotaExceededError` over it) beside the asynchronous `wpmu.store`.

**Already decided, unchanged:** names per the rename map; TF gate = the existing harness, today's results are the baseline, never regress, at least 99%; Mudlet pushes Automatic/Ask/Never (default Never); CMCP JS packages pushed silently into the sandbox; one module `waypointmu`; the actor model; terminal detection; keyboard first.

Draft keys: CON concurrency (02), API Go Client API (03), WID widget standard (04), FWD forwarding (05), PRF preferences and security (06), LUA Lua API (07), TFS TF split (08), C03 CMCP 0.3 (09), SUR reuse survey (12), PLAN overview (00).

## Runtimes and scripting

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| C1 | Head hook names for scripts | `wpmu.head.*`: `on`, `filter`, `filterModel`, `onInput`, `echo`, `variant`, `list` | the forwarding set is complete and LUA, C03 already use it | API |
| C2 | Hook Go interface | `head.Hooks{FilterEntry, FilterModel, Input, Attached, Detached}` registered on `head.Hub` | it carries per-head filtering and the 2 ms budget | API |
| C4 | Lua state per world | one gopher-lua state per world; a proxy environment per package; each client extension its own state | Mudlet packages share globals within a profile | API |
| C5 | QuickJS runtime per world | one runtime per world, one realm per package; each extension its own runtime; memory cap per runtime | one cap per world; realms isolate packages cheaply | API |
| C6 | Files for Mudlet packages | Mudlet packages share a writable `/profile` per world plus read-only resources per package; native packages and extensions get private folders | `getMudletHomeDir()` is shared in Mudlet and packages read each other's files | API |
| C7 (override) | Call deadlines and limits | TF: no wall clock; its own `max_iter`/`max_recur` only. Lua and JS handlers: soft 100 ms (logged), hard 1000 ms (interrupted). Alias handlers for typed input: hard 5 s. Package load: hard 5 s. Memory: 64 MiB per world per runtime; a breach fails the call. Three hard breaches in 60 s disable that package (not the world), shown in Security with Re-enable. All overridable per world. | real TF has no CPU clock and the gate forbids adding one; sCD's Lua needed 0.5 to 10 s under load, so 100 ms hard would break real packages | CON, PRF, C03, LUA |
| C12 | Widget callbacks | allowed for any package running in the engine; a remote head can only send `head.act`, which the engine routes to the callback | 0.3 packages run locally by construction | API |
| C22 | JS file and store calls | async (promises) in JS; synchronous in Lua (runs on a worker, the Lua coroutine yields) | JS never blocks the loop; Mudlet code expects sync | API |
| Q-CON2 | Local GUI head queue full | resync with a snapshot; never slow the game reader | the engine never waits on a display | CON |
| Q-CON3 | Worker pool | per kind: 2 for network, 2 for store and files | a slow download never delays a query | CON |
| Q-CON4 | Wails calls without a deadline (dialogs) | never: dialogs run off the loop and Post the result back | the loop must not block on a person | CON |
| Q-API2 | Should a TF gag hide the line from Lua and JS? | no: every language sees every line, carrying a `gagged` flag; gags act on display only | TF gags are a display decision in TF itself | API |

## Input and TF

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| R1 (override) | TF host adapter base | `waypointmu/lang/tf` is built from gtf's `internal/client` (hosts.go, glue.go, session.go, keys.go, attrs.go, restart*). gtfparser's own input editor (`in.Input()`) stays the input line for wpmu's TUI and the input path for every head. gtf's `/restart` state carry is kept. From sCD `pkg/tfengine` only features gtf lacks are ported (multi-session event bus for GUI heads, its `/log` in the logs directory, `/version` wording); `tfengine.Host` is deleted. | owner ruling R1; gtf is the branch that stayed TF-exact | TFS, API |
| C14 (override) | Order for typed lines | every typed line (any head) enters gtfparser exactly as in gtf today: `/` commands run in TF; plain text goes through TF's SEND hooks; then, at the send boundary (`Host.Send`), Lua aliases, then JS aliases see the line; a matching alias consumes it unless it sends; otherwise it goes to the world. Mudlet aliases whose pattern starts with `/` do not fire (documented difference). | TF's path stays byte-identical, so the 99% gate cannot move; a Mudlet user without TF SEND hooks sees the raw line | API, TFS, LUA, C03 |
| C15 | Where TF triggers live | TF macros, triggers and hooks stay in gtfparser's macro table; lang/tf's matcher ignores trigger defs; listings read `in.Macros()` | TF priority and fall-through semantics live there | API |
| C16 | Exported world database | no export; `PutWorld`, `DeleteWorld`, `RenameWorld` and world notifications feed `world.Book` | avoids a gtfparser API change | API |
| C17 | Extra world fields | `/worldset` lines in `~/.wpmu/worldsets.tf`; TF world files stay stock; no `;;wpmu` comments | works through TF's loader; stock files stay loadable by real TF | API |
| C18 | TF head hooks | `HEAD_ATTACH`, `HEAD_DETACH`, `HEAD_DISPLAY` ship after gtfparser v0.0.14's client hook events; `SQUAT_*` hooks stay | ordering only | FWD |
| C26 | TF compatibility harness | superseded by the owner's later ruling: the compatibility gate in wpmu (`make compat`, `scripts/compat.py`, `testdata/compat`): wpmu must print exactly what **gtf at commit `dc4b40a`** (gtf when the overhaul started) printed for every case, apart from the documented `testdata/compat/deviations.txt`. That baseline is the owner's ruling; stock TinyFugue is not the gate. gtfparser's own `scripts/difftest.py` against real tf stays gtfparser's internal test; never regress, at least 99% | owner decision | PLAN, TFS |
| Q-TFS1 | Oracle build | tinyfugue `42a33ea^`, after confirming its commits past 5.0b8 are bug fixes only; record the list in the harness README | the squat patches start at 42a33ea | TFS |
| Q-TFS2 | `%more` paging on GUI heads | TUI only | paging is a terminal behaviour | TFS |
| Q-TFS4 | `/worldimport`, `/worldset` names | keep the names, no prefix | stock TF has neither | TFS |
| Q-TFS5 | gtfparser releases | v0.0.14 and v0.0.15 ship as one release, v0.0.14 (client hook events, confirmed `/localecho`, `FileHost`) | one bump for every consumer | TFS |

## Packages and security

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| C8 | Permission strings | the Preferences names: `fs:read:<path>`, `fs:write:<path>`, `net:<host>`, `worlds:all`, `ui:client`, `process`, `notify`, `media` | user-visible in prompts and manifests | API |
| C9 | Manifest kind | `kind: "world-package" \| "extension"` plus `language: "lua" \| "js"`; `cmcp-js` only as an internal name | one manifest shape | API |
| C10 | Grants after an upgrade | grants are keyed by signer key, or by hash when unsigned: a signed upgrade keeps grants, an unsigned one asks again | an unsigned package with a new hash is a different package | API |
| C11 (override) | Hash pin scope | pins per (origin = game host:port, package id, version) to sha256; grants stay per world; the Security tab shows pins under every world using that origin | like a web origin: two world entries for one game must agree about its code | PRF, PLAN, LUA |
| C24 | Package size caps | Mudlet packages 20 MB download; CMCP 0.3 and extension packages 4 MiB compressed, 16 MiB unpacked | Mudlet packages carry assets; JS packages fetch media separately | PRF |
| Q-PRF1 | When packages ask | packages: at first use; extensions: at install | extensions ask for more | PRF |
| Q-PRF2 | New signer on a 0.3 package | applies with a notice line | the game is the trust root, as a website is | PRF |
| Q-PRF5 | Mudlet package index | install from file first; the mpkg index later, behind a setting | smaller first release | PRF |
| Q-PRF6 | Minimum contrast default | off | game colours are the game's choice | PRF |
| Q-LUA2 | Mudlet packages overwriting each other inside one world | allowed, as in Mudlet; they cannot leave the world | Mudlet compatibility | LUA |

## Formats and storage

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| R2a (override) | Package archive format | CMCP 0.3 and extension packages are tar + zstd, extension `.wpk`, with `manifest.json` first in the tar; `.mpackage` (zip) and Mudlet `.xml` are read as they are | owner ruling R2 | C03, PRF, API |
| R2b | Bytecode cache | cache entries are zstd-compressed, keyed by source sha256 and engine version | smaller cache, fast decompress | C03, API |
| R2c (override) | Logs and archives | scrollback archives, headless session logs and diagnostics segments use zstd (`.ndjson.zst`); diagnostics export is `.tar.zst` | R2 | FWD, SUR, API |
| R3 (override) | Database | SQLite only (`modernc.org/sqlite`); DuckDB, the `wpmu_duckdb` tag and any analytics API are removed; `wpmu_nodb` stays | owner ruling R3 | API, PLAN, LUA |
| Q-FWD1 (superseded) | Disk logs on headless wpmu | replaced by the persistent buffer (23): SQLite `buffer.sqlite`, zstd per record, on by default, bounded; `/scrollback export` writes NDJSON | owner: SQLite for storage, zstd for compression; history must survive /restart | FWD, SCB |

## Forwarding and heads

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| C3 | Slow heads | resync from the seq ring; close only after 10 s blocked; plain SWP peers keep today's drop | a slow phone catches up instead of being thrown off | CON |
| R2d (override) | Forwarding compression | the ext.head feature `deflate` becomes `zstd`; `media.get` binary chunks are zstd; plain SWP v1 peers keep what they negotiate today | zstd is faster at equal ratio | FWD |
| Q-FWD2 | Lock idle timeout | `/set head_lock_idle` (minutes, default 10); an admin may break another admin's lock, with a notice to the holder | configurable and recoverable | FWD, PRF |
| Q-FWD3 | Prompt with no eligible head | queued until an admin or local head attaches | never answer for the player | FWD |
| Q-FWD4 | Media by hash or URL | by hash through the engine | one source of truth; the game never sees remote heads | FWD |
| Q-FWD6 | World allow-list scope | a hidden world is hidden in every message: lines, GMCP state, model, `state` and `tf.exec` output | partial hiding leaks | FWD |

## Widgets and display

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| C13 | Widget node layout fields | the widget standard's names: `dir:"abs"` with `x, y, w, h`, `only`, `layout.gui` / `layout.tui` | packages write them; Go follows | API |
| C20 | Domain widgets (radar, helm) | stay native in the engine as `cmcp.*` | cheap per frame, already in both renderers | WID |
| C21 | Layout pack format | stays 1 (0.2 connections only); 0.3 has no layout packs | nothing to bump | WID |
| C23 | Accessibility setting names | `screenreader=auto\|on\|off` (GUI default auto from OS hints, wpmu off) and `motion=full\|calm\|none` | one name per setting | WID, PRF |
| C25 | Surfaces wpmu announces | `screen, panel` today; `screen, panel, dock, overlay` once front/tui implements them | float and window are not terminal surfaces | WID, C03 |
| Q-WID1 | TSX layouts | kept as `only: gui`, with a warning in the layout editor that they will not show in wpmu | never break users' layouts | WID |
| Q-WID2 | Sextants and octants | on automatically for kitty, WezTerm and foot; `/set glyphs` can turn them off | known to render correctly there | WID |
| Q-WID3 | Screen reader detection in the GUI | manual setting plus OS hints; no per-OS detection yet | Wails has no portable signal | WID |
| Q-WID5 | Cell size | measured when the terminal reports it; nominal 8 x 16 otherwise | layouts match the real terminal | WID |
| Q-WID7 | Hint key | Alt-; shows letter hints on every visible target, including MXP and Pueblo links in the visible scrollback; rebindable with `/bind` | keyboard-first rule | WID |
| Q-WID8 | Reading tmux options | no shelling out to `tmux show-options`; rely on what tmux answers to the probe; help documents the recommended tmux settings | probing describes what actually reaches the screen | WID |
| Q-WID9 | OSC 8 on unknown terminals | off unless the probe or a known terminal confirms it; `/set links=on` forces it | avoid garbage on terminals that print the sequence | WID |
| Q-WID11 | Re-probe trigger | on focus-in and on resize, at most once every 2 s | catches tmux re-attach without flooding slow SSH | WID |

## CMCP

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| R7 (override) | CMCP protocol core | The engine's Go package `cmcp` (one `cmcp.Session` per connection, on the loop; `cmcp.Hub` per world for scripts; `cmcp.Attach` to the gmcp layer) owns handshake, editions, scopes, epochs, contexts, subscriptions, seq, merge patches, resync, stale data, definition/pack/script-package transfers with sha256, signatures, origin pinning, consent and cache, `Cobra.Cmd` ids and checks, `Cobra.Reply` routing, `Sound.*` and the hostile-content limits; built on the CMCP Go SDK's proven rules and moved out of wpmu's Go client. Scripts read it through `wpmu.cmcp.*` (API 5) and never apply a protocol rule. `cmcp-0.2` is the 0.2 presentation only (layout packs to widget nodes, binding, pack actions); its TypeScript protocol code is deleted. wpmu presents through `cmcp-0.2` or its built-in Go screens, both over the one core. A 0.3 package reads all of its own files with `wpmu.pkg.asset`, verified with the package, and has `localStorage` and `wpmu.store` (part 5 of 09). Revises R4 and C19. | owner ruling R7: one core for every front end (headless and wasm included), no JS round trips for bookkeeping, packages cannot touch protocol state, the code exists and is proven | C03, PLAN, API, STRUCTURE |
| R4 (override, revised by R7) | CMCP 0.2 support | (as first ruled; the protocol parts now belong to the engine core, R7) CMCP 0.2 JSON is interpreted only by `cmcp-0.2`, the client's first QuickJS module: TypeScript in `ext/cmcp-0.2/`, bundled with esbuild, embedded with `go:embed`, loaded into each world's runtime, switchable per world. It does negotiation (adds `Cobra 2` with `wpmu.gmcp.supports.add`), scopes and epochs, contexts and subscriptions, merge-patched data (published with `wpmu.ui.setData`), pack decisions (fetched with `wpmu.fetch`, sha256-cached), layout packs to widget nodes (`wpmu.ui.mount`), bindings (`wpmu.ui.bind`, evaluated by the host without a JS call per value), clicks to `Cobra.Cmd`. Go has no CMCP client logic: the two Go controllers (gtf `client/cmcp*.go`, sCD `engine/cmcp*.go`) are not merged into the SDK or the engine. The WaypointMU Client gets 0.2 only through the extension; wpmu keeps gtf's native 0.2 until the extension passes the CMCP 2 live tests and side-by-side screens, then it is deleted. On 0.3 connections the same TypeScript core serves `wpmu.cmcp.*` to packages. The cmcp repo keeps spec, schemas and Go types for servers and tests. | owner's design: the 0.2 format is proven and kept alive by QuickJS, and retired later by removing one extension | PLAN, API, CON, WID, C03, SUR |
| R5 (override; amended 2026-12-03) | Mudlet's Lua library and our standard library | Mudlet compatibility is a layer on WaypointMU's platform. Four layers: (1) `wpmu.*`, the native Client API in Go, shared by TF, JS and Lua, where the real objects live and where complex and bulky work is done; (2) **cairn**, our standard library, with our own names, one per language (Lua `cairn`, the JS cairn with the same modules, classes, docs and shared tests, and `cairn-tf`): thin wrappers over layer 1 (cairn.ui, our versions of popular packages, helpers a language lacks); (3) `mudlet-compat`, ours, in two parts: `abi`, Mudlet's C++-side function names (the existing Go hooks, contained in the Lua/Mudlet binding and registered only into Mudlet-compatible Lua states, never part of `wpmu.*`, plus small Lua shims over `wpmu.*` for new or quirky ones; always loaded first), and `lib`, adapters for the names of Mudlet's Lua library over layers 1 and 2; (4) Mudlet's real Lua library (`src/mudlet-lua/lua/**`, GPL-2.0-or-later), vendored unmodified, pinned to a Mudlet release (5.1.2 since 2026-12-03), optional and downloaded on demand (R6). `mudlet-compat/lib` is our own design, built from Mudlet's documented API, specs and black-box probes; its implementer **may read Mudlet's source as a point of reference** but prefers our own (better) design and copies no function bodies. Packages declare the layers and module implementations they need; the package manager resolves one load order per Lua state, per world (16-standard-library.md). For each Mudlet library module, ours is the default only when verified equivalent to Mudlet's at a stated Mudlet version (Mudlet's specs, line coverage, differential fuzzing, a package corpus and an API surface diff); otherwise Mudlet's real module is the default, and a user can always choose Mudlet's. Mudlet's specs remain the compatibility suite. Amends the 2026-12-02 text, which ran Mudlet's whole library on Go wrappers registered under Mudlet's names: those wrappers stay as `abi`; Mudlet's library becomes optional. | one platform under every language; Mudlet's names cost nothing below layer 3; Mudlet's own library stays one click away and is the oracle for ours | LUA, UI, PKG |
| R6 (override) | Libraries live outside the binaries | No script library is compiled into a binary: the TinyFugue library (`tf-lib`), Mudlet's Lua library (`mudlet-lua`) and built-in extensions (`cmcp-0.2`, later `object-editor`) are files installed next to the binary and loaded at run time. Each is a signed `.wpk` release asset in github.com/itsnotyoutoday/waypointmu-libs (our mirror, pinned version, licence and notice files included) with an ordinary registry entry (`kind: "library"`, pinned sha256, our signature). Installation: the Windows MSI installs or fetches them during setup; macOS, Linux and wpmu prompt on first run, listing each library with version, size, licence and source and asking to download (a notice and consent, not a licence agreement: GPL and MIT do not restrict running); release archives and Homebrew may bundle them in `share/waypointmu/libs/` so first run works offline; `wpmu --headless` uses `wpmu --fetch-libs --yes`; settings `tf_lib_dir`, `mudlet_lua_dir` and the GUI equivalents point at other copies. Missing libraries: wpmu runs with a clear notice that TF compatibility is limited until `tf-lib` is installed; Mudlet compatibility and CMCP 0.2 are off until theirs are present. The TF compatibility gate uses pinned copies in the repo, never the network. Replaces embedding of tflib (lang/tf/tflib) and build-time embedded bytecode for built-in extensions: they compile into the user's bytecode cache on first run. | the owner's rule: libraries are not the application; clean licence separation; libraries update without a client release | PLAN, PKG, LUA, TFS, C03 |
| R6a (owner, 2026-12-03) | TF is the boot layer | In both clients TF script brings the platform up: the binary finds and loads only cairn-tf's entry point (`stdlib.wpmu-tui.tf` in wpmu, `stdlib.wpmu-gui.tf` in the Client, both over `stdlib.wpmu.tf`), which checks libraries, asks once about missing ones (`/lib offer`, `/wpask`), loads tf-lib, the front end's own parts and then the person's startup files, and checks for updates daily after them. Go keeps fetching cairn-tf itself, signatures, network and files (`/lib`), the prompt UI, and the Lua and JS package loaders, which run per world after the startup step. Decisions live in one shared ledger, `~/.wpmu/state.json`, read into `%wpstate_*`. A broken boot script cannot lock anyone out: errors are reported, the startup files still run, and safe mode (`--safe`) skips libraries and startup files | the owner's rule: the platform's start-up is a script a person can read and a library release can fix | TFS, PRF, PKG |
| C19 (override, revised by R7) | wpmu and JavaScript | wpmu links `lang/js` by default; a `wpmu_nojs` build tag builds without it and speaks no CMCP. Under R7 wpmu's native 0.2 client is not deleted but split: its protocol part moved into the engine core (`waypointmu/cmcp`), its Go screens stay as a presentation (`enable_builtin_cmcp2`) beside `cmcp-0.2`, both over the one core and held equal by the parity test. The binary size is measured and reported, not gated. | one 0.2 implementation instead of two (about 6.7k lines); QuickJS here is pure Go, so no cgo | PLAN, API, C03, WID |
| Q-C031 | Script error reports to the game | on by default, package paths only | it is the game's own code | C03 |
| Q-C032 | Packages sending raw text | allowed, rate-limited (50 a second), echoed as package-sent; a per-world switch limits packages to catalogue verbs | games need raw commands; players keep control | C03, PRF |
| Q-C033 | May a game package gag lines? | yes, on its own world only; "show gagged" reveals them | the game owns its output | C03 |
| Q-C035 | 0.2 wire token rename | `Cobra 2` becomes `Cobra 0.2` in the same release as `Cobra 0.3`; the server accepts both for 0.2 | one change for every client | C03 |
| Q-C036 (override) | Archive format | `.wpk` (tar+zstd), per R2a | owner ruling R2 | C03 |

## Names and migration

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| N1 | The "squatter" name | kept everywhere: the feature, `/squatter`, `squatter_*` settings, SWP and its `gtf.*`/`ext.gtf` wire names | deployed clients speak these names; renaming the wire needs a new extension and buys nothing | FWD, PRF, WID |
| N2 | rc files and data folder | wpmu reads `~/.tfrc`, then `~/.wpmurc`. If `~/.wpmurc` is missing and `~/.gtfrc` exists, it reads `~/.gtfrc` and prints one notice suggesting a rename. On first start, if `~/.wpmu/` is missing and `~/.gtf/` exists, it is copied (never moved). | stock TF settings load first; nobody loses a setup | PRF, TFS |
| N3 | Old `squat` script names | `wpmu` is the API; `squat` (Lua `require("squat")`, `squat.*`, `squat.ui`) stays as an alias for one release with a deprecation notice, then is removed | existing plugins keep working through the switch | LUA, SUR |
| Q-LUA1 | `getMudletVersion()` | reports the Mudlet release we test against (5.1.0 now), updated when re-tested | packages gate on it | LUA |
| Q-LUA3 | `raiseGlobalEvent` | reaches user scripts in other worlds only, never their packages | keeps world isolation | LUA |
| Q-LUA4 | Unknown Qt stylesheet properties | logged at run time and listed in the pre-install usage report | authors and players both see the gap | LUA |
| Q-LUA5 | Muddler folders | developer mode only | packaging tool, not an end-user format | LUA |
| Q-LUA6 | Mapper | data API (rooms, areas, exits) early; the map widget later | packages use the data without the view | LUA, PLAN |

## WaypointMU Client (from the reuse survey)

| # | Item | Decision | Reason | Drafts |
|---|---|---|---|---|
| Q-SUR1 | Repository | the WaypointMU Client lives in the new `waypointmu-client` repository; squatClient's history stays in its own (retired) repository, and code is carried over from it | blame and test history survive in the old repo | SUR |
| Q-SUR2 | User TSX layouts | keep rendering as React (`only: gui`) and compile to the widget tree where possible; never delete a layout that fails to compile, show its error | never lose user work | SUR |
| Q-SUR3 | Wails version | stay on Wails v2 (2.10.x) for the first release; revisit v3 after it has a stable release | one moving part at a time | SUR |
| Q-SUR5 (override) | CMCP 0.2 DOM renderer | superseded by R4: not carried over as a controller; the WaypointMU Client gets 0.2 only through the `cmcp-0.2` extension; its widget drawing and skins are reused inside the one node renderer | owner's design (R4) | SUR |
| Q-SUR6 | Lua and layout namespace | N3: `wpmu`, with a `squat` alias for one release | | SUR |
| Q-SUR4 | Licence | GPL-3.0-or-later, continuing today's repos | continuity | SUR |

Note on Q-SUR1: the record originally said "rename the squatClient repository to `waypointmu-client`". The owner chose to create `waypointmu-client` as a new repository (2026-12-02) and retire squatClient, so the old history stays readable where it is.

## Plan corrections

| # | Item | Decision | Drafts |
|---|---|---|---|
| C27 | Mudlet usage counts | use the Lua draft's recount: 101 of 798 functions, 1,018 calls, `setStyleSheet` 167, `matches` 220, no direct `rex`, 5 multi-line triggers | PLAN |
| P1 | Decisions section | this file is the decision record | PLAN |

## Additions after the record

These were decided after the record was first published and are part of it:

- **Package repository** (`11-package-repository.md`): one signed `manifest.json` at the top of `waypointmu-packages`, pointing at owner-hosted manifests; owners host and update their packages; `.wpk` releases or raw files pinned to a commit.
- **Workspace API** (`wpmu.ui.workspace`): one front-end-neutral API for full-screen tools; in wpmu it opens as a DOS-shell style full-screen environment, in the WaypointMU Client as a window, tab or dock. The object editor is a QuickJS extension written once against it.
- **MXP and Pueblo** (`10-mxp-pueblo.md`): in the engine's first release, wave 1 (styling, links, entities, the Pueblo handshake), wave 2 (images, sound, frames, gauges).
- **Licence**: GPL-3.0-or-later for waypointmu, wpmu and the WaypointMU Client.
