# WaypointMU overhaul plan

Status: approved 2026-12-02

## One engine, three languages, two front ends

Fold gtf, squatClientDaemon and squatClient onto one shared engine, **waypointmu**, the core of the WaypointMU platform (a MU* client). TF, Lua and JavaScript all bind to its Client API. A GUI layer and a TUI layer turn its output into pixels or terminal cells. gtf becomes **wpmu**, the TinyFugue-compatible WaypointMU terminal client, and `wpmu --headless` takes over squatClientDaemon's daemon job. squatClient and squatClientDaemon retire; the new **WaypointMU Client** desktop app replaces squatClient and reuses what fits from it.

| Figure | Meaning |
|---|---|
| 28-30k | duplicated Go lines removed |
| 1 | Client API under TF, Lua and JS |
| 2 | front-end layers, GUI and TUI |

### Target library stack

```
 WaypointMU Client (Wails)      wpmu (terminal)        wpmu --headless
        |                            |                     (no front end:
 waypointmu/front/gui         waypointmu/front/tui          log file, signals,
 (widget tree -> React)       (widget tree -> cells)        service)
        \                            |                    /
         +------- waypointmu: the Client API ------------+
         | sessions & worlds, trigger engine, GMCP state, files (vfs),
         | store (SQLite), timers & events, widget tree, sound & media,
         | permissions, packages, scrollback & logs, built-in extensions
         +-------------------------------------------------------------
   binds to:  lang/tf               lang/lua                lang/js
              (TF host adapter,     (wpmu.* API,            (wpmu.* API,
               TF library)           Mudlet compat)          packages)
   embeds:    gtfparser + pcre      gopher-lua 5.1          QuickJS (modernc, pure Go)
              (GitHub, tagged)      (sandboxed budgets)     (one runtime per world)
   engine uses: net (telnet, TLS, MCCP, ANSI -> spans)   swp (squatter wire,
                pairing, scrollback)                      cmcp sdk (spec, schemas, Go types)
```

Dependencies only point down. The core never imports a language or a front end, so each program links only what it uses: the WaypointMU Client takes all three languages, `wpmu --headless` can take TF alone.

## Design documents

| File | Document |
|---|---|
| 01-decisions.md | WaypointMU decisions (the decision record; authority over the others) |
| 02-concurrency.md | Concurrency model |
| 03-go-client-api.md | Go Client API |
| 04-widget-display-standard.md | Widget and display standard, terminal detection, workspace |
| 05-forwarding.md | Head forwarding protocol |
| 06-preferences-security.md | Preferences and security |
| 07-lua-mudlet.md | Lua API and Mudlet compatibility |
| 08-tf-split.md | TF split: what moves to the Client API |
| 09-cmcp-0.3.md | CMCP 0.3 |
| 10-mxp-pueblo.md | MXP and Pueblo |
| 11-package-repository.md | Package repository, workspace API, object editor |
| 12-squatclient-reuse.md | Reusing squatClient in the WaypointMU Client |
| 13-ui-api.md | UI API: window manager, screens, windows, workspaces |
| 16-standard-library.md | The standard library, Mudlet 5.1.2, cross-language calls |
| 17-devtools.md | Developer Tools: console, protocol inspector, events, captures |
| 21-package-corpus.md | The Mudlet package corpus: real packages installed, loaded and played; what breaks |
| 22-common-presentation-format.md | One presentation source for GUI and terminal: cairn layout files, frame ops, the Studio's real TUI preview |
| 23-persistent-scrollback.md | Persistent scrollback: every world's lines as objects in SQLite (zstd), surviving /restart, re-attach, crash and restart |
| 24-execution-contexts.md | Execution contexts and the debug protocol: the main loop runs no script; TF, each global extension and each world's packages run in their own context (own goroutine from P3) and talk by messages; line order, one-way bounded waiting, restart; a CDP-like debug protocol (breakpoints, logpoints, stepping, tracing, stop-script) in process, over the GUI socket and ext.head; interpreter hooks; phases P1 to P3 |
| 25-package-scope-activation.md | Packages: install once into a library, activate globally or per world (with order); scope and trust; the Client API split into world, client and outside reach with perm mapping; runtime needs per package; Package Manager and World manager UI, attached worlds; /package -w/-g/-a -e/-d; security review; phases (design for review) |
| 26-world-manager-and-game-type.md | World manager parity with squatClient (gap table) and game-type detection in the engine (session.Detector): signals, confidence, override, probe |

## Names

The platform is WaypointMU. Names below are for what we build; text that describes today's code keeps the real repo names (squatClient, squatClientDaemon, gtf).

| Thing | Name | Was |
|---|---|---|
| Platform | WaypointMU, "a MU* client" | Squat |
| Desktop app | WaypointMU Client (new repo `waypointmu-client`; reuses what fits from squatClient) | squatClient, retired with squatClientDaemon |
| Terminal client | `wpmu`, the TinyFugue-compatible WaypointMU terminal client; headless `wpmu --headless` | gtf; squatterd |
| Engine module | `github.com/itsnotyoutoday/waypointmu`: `core`, `lang/tf`, `lang/lua`, `lang/js`, `front/gui`, `front/tui`, `net`, `swp`, `store` ... | squatengine |
| Script global | `wpmu` in Lua and JS (`wpmu.display()`, `wpmu.supports()`) | `squat` |
| Mudlet shim | `wpmucompat.lua` | squatcompat.lua |
| Package tooling | TS types `@waypointmu/api`, CLI `wpmupkg` | @squat/api, squatpkg |
| Build tags | `wpmu_nodb` (SQLite is the only database), `wpmu_nojs` | sqmu_* |
| rc and data | `~/.tfrc` (as TF) plus `~/.wpmurc`; data in `~/.wpmu/` | .gtfrc, ~/.gtf/ |
| Client names | `getClientInfo().name` "WaypointMU"; Core.Hello "WaypointMU" and "wpmu" | SquatClient, gtf |
| Package registry | `github.com/itsnotyoutoday/waypointmu-packages` | - |
| Unchanged | gtfparser (the TF interpreter), CMCP, the SWP wire protocol, the squatter feature and its wire names (ruling N1) | - |

## Today, gtf copies what it cannot import

squatClientDaemon is one big module. To use five of its packages, gtf would have pulled in its TinyFugue bridge, Lua and TLS fork too, so it copied them instead (`gtf/docs/SQUATTER.md:266`). The duplication follows from that one choice.

| Duplicated | Where | Lines |
|---|---|---|
| Patched crypto/tls | gtf `internal/net/tlsmigrate`, sCD `pkg/tlsmigrate`; identical | 15.4k |
| Squatter wire, auth, scrollback | gtf `internal/squatter/*` copies of sCD; gtf's copy is ahead | 6.6k |
| CMCP controller | gtf `client/cmcp*.go` and sCD `engine/cmcp*.go`, written separately | 3.3k |
| Telnet stack | two separate stacks; gtf's is better (RFC 1143, option registry) | 2k |
| World model | three: gtf, sCD engine, squatClient config | - |
| TF library | gtf and squatClient, byte-identical | 776 KB |
| gtfparser-tflib | untracked stale copy of gtfparser; nothing imports it | deleted 2026-12-02 |

Today's dependencies: gtf, squatClientDaemon and squatClient import gtfparser v0.0.13; squatClient imports squatClientDaemon's engine; gtf copies five of its packages; gtf pins the cmcp SDK at tag v0.0.3 while the others use the local working copy, so the clients can run different SDKs without noticing.

## The modules and what goes in each

Everything lives in the `waypointmu` module; the language and front-end layers are separate packages, so a binary links only what it imports.

| Package | Contains | Comes from | Used by |
|---|---|---|---|
| gtfparser (separate repo) | TF interpreter, host interfaces, world DB, status model, pcre | unchanged, GitHub | waypointmu/lang/tf, wpmu |
| waypointmu (core) | Client API: sessions, worlds, trigger engine, GMCP state, files, store, timers, events, widget tree, sound, permissions, packages | sCD pkg/engine, pkg/tfengine; gtf client pieces | everything above it |
| waypointmu/lang/tf | gtfparser host adapter, TF attribute rendering, the TF script library (one copy) | gtf internal/client (hosts.go, glue.go, session.go, keys.go, attrs.go, restart*) as the reference (R1); from sCD tfengine only what gtf lacks; one of the two lib/tf copies | WaypointMU Client, wpmu |
| waypointmu/lang/lua | gopher-lua runtime, wpmu.* API, Mudlet compat, rex_pcre2, mpackage loader | sCD pkg/lua (2.6k lines) | WaypointMU Client, wpmu (optional) |
| waypointmu/lang/js | QuickJS runtimes, wpmu.* API, bytecode cache (zstd), manifests, .wpk packages | new | WaypointMU Client, wpmu (default; wpmu_nojs leaves it out) |
| waypointmu/front/gui | widget tree to React and Wails events | squatClient frontend src/layout, src/cmcp, src/gfx models | WaypointMU Client |
| waypointmu/front/tui | widget tree to 24-bit cells | gtf internal/ui, cmcpui, layout | wpmu |
| waypointmu/net | telnet options, conn, TLS handoff, ANSI to spans, MSDP | gtf internal/net (base) + sCD telnet, conn, msdp, ansi | waypointmu |
| waypointmu/swp | squatter wire protocol, pairing, scrollback, test MUD | sCD pkg/wire, auth, proto + gtf additions | waypointmu, wpmu |
| waypointmu/cmcp | the CMCP protocol core, one per connection (R7): handshake, editions, scopes, contexts, subscriptions, merge-patched data, transfers and their checks, commands, `Sound.*` | moved from gtf client/cmcp*.go over the cmcp Go SDK (sCD engine/cmcp*.go is not carried over) | every front end; scripts through `wpmu.cmcp.*` |
| cmcp-0.2 (waypointmu-libs) | the CMCP 0.2 presentation in TypeScript: definitions and layout packs to the widget tree, bindings, pack actions | new | WaypointMU Client, wpmu (a library from waypointmu-libs, runs in QuickJS) |
| cmcp sdk (separate repo) | spec, schemas and Go types for servers and tests; no client logic | cmcp repo | servers, tests |

**Decided: one Go module, `waypointmu`, with these as sub-packages.** One tag to release and no cross-module version skew. Go links only the packages a binary imports. wpmu links `lang/js` by default; a `wpmu_nojs` build leaves QuickJS out and speaks no CMCP. the CMCP protocol core is the engine's `cmcp` package (R7), and wpmu's built-in Go 0.2 screens stay beside the `cmcp-0.2` presentation over it; the binary size is measured and reported, not gated. An import test keeps dependencies pointing down, as gtf's archtest does now. gtfparser and the cmcp SDK stay separate repos, since they have other users. A package can still be split into its own module later without changing its API.

## Every line takes one route through the engine

GMCP, files, storage, timers and the line pipeline exist once, in Go. A language never parses telnet or merges GMCP itself. Trigger *dispatch* is shared too, but each language keeps its own matching rules where they are part of its compatibility: TF triggers keep gtfparser's exact TinyFugue semantics (priorities, fall-through, ties), and Mudlet triggers follow Mudlet's. The engine runs the matchers in a fixed, documented order.

Route of a game line: Game (telnet bytes) -> net (ANSI -> spans) -> Session (per world) -> Trigger engine (one pass) -> TF / Lua / JS (matched handlers) -> Output (spans + widgets) -> GUI / TUI (draws it). Only matched triggers call into a language, under a deadline.

| Subsystem | What it owns | Built from |
|---|---|---|
| Sessions & worlds | connections, one world model, foreground, reconnect | gtfparser world DB, sCD session |
| Trigger engine | triggers, aliases, timers, keys, gags, highlights, chains, groups | gtfparser matching, pcre |
| GMCP state | parse, merge, change events, send | sCD GMCP handling |
| Files | private folder per package, permission-checked | new |
| Store | key/value and SQL, one file per package | modernc.org/sqlite |
| Widget tree | layout constraints, widgets, theme tokens | squatClient layouts, gtf layout |
| Permissions | grants per world, package and extension | new |

## Three languages, one API, no translators

**TF stays an interpreter.** TF builds code from text at run time: gtfparser expands each statement before deciding what command it is, and `/%{cmd}`, `/eval`, `$(...)` and dynamic `/let` scoping all produce code while running. Compiled TF would be JavaScript calling back into the interpreter. gtfparser already caches parsed statements and expressions.

**Lua is real Lua 5.1.** Mudlet is exactly Lua 5.1. Its packages are XML trees of triggers, aliases and timers, so a Lua-to-JS translator would not run them on its own. Existing translators target Lua 5.3 or are hobby projects. gopher-lua is already in the tree and sandboxed.

**JS is QuickJS.** modernc.org/quickjs is QuickJS translated to pure Go: no cgo, the same as every build today. It has bytecode, interrupts, memory and stack limits, and ES modules. It sits behind our own interface, so the cgo-based buke/quickjs-go (about 2x faster) can replace it later if profiling says so.

**Our packages on Mudlet:** only as TypeScript written against a small portable API, compiled to Lua 5.1 with TypeScriptToLua. That's a build target, not a translator.

Order:
1. One Client API in Go: triggers, GMCP, files, store, timers, events, UI tree.
2. TF onto it: lang/tf built from gtf's internal/client (R1); tfengine.Host deleted, only features gtf lacks are ported.
3. Lua onto it: pkg/lua's squat.* API (becoming `wpmu.*`), its triggers switched from Go RE2 to gtfparser/pcre.
4. Then QuickJS: third binding; nothing in the core changes.

Modules the Lua side needs:

| Module | Provided by |
|---|---|
| rex_pcre2 | gtfparser/pcre; add gsub, gmatch, split and two flags |
| io, os files, lfs | our permission-checked file layer: Mudlet packages share a writable `/profile` per world plus read-only resources; native packages get private folders |
| yajl, gmcp | bindings on the engine's GMCP layer |
| utf8 | small Go module |
| db: / luasql | pure-Go SQLite only (`wpmu_nodb` leaves it out) |
| zip | archive/zip, for importing .mpackage files (they stay zip; our own `.wpk` packages are tar+zstd) |
| lpeg | left out at first; LuLPeg (pure Lua) when a package needs it |

## TinyFugue compatibility is a release gate

wpmu (gtf today) must feel like TinyFugue and run TF scripts at least 99% compatibly. The gate is the compatibility gate in wpmu (`make compat`, `scripts/compat.py`, `testdata/compat`): wpmu must print exactly what **gtf at commit `dc4b40a`** (gtf when the overhaul started) printed for every case, apart from the documented `testdata/compat/deviations.txt`. That baseline is the owner's ruling; stock TinyFugue is not the gate. gtfparser's own `scripts/difftest.py` against real tf stays gtfparser's internal test. No step of the refactor ships if it regresses the gate. The old route to real TF needed a modified TinyFugue (`src/squat.c` in ~/mush/clients/tinyfugue); that patch retires with tf-squatterd.

| Gate | How |
|---|---|
| Script results | `make compat` in wpmu: gtfparser's case scripts plus client cases, run in wpmu and compared line by line with goldens recorded from gtf@`dc4b40a` |
| Known differences | each one written down in `testdata/deviations`; anything else fails the test |
| Score | today's results are the baseline; reported per release; never regresses and stays at or above 99% |
| Feel | waypointmu/front/tui keeps TF's screen: status line, input line, paging, key bindings, % messages |
| TF library | the stock lib/tf loads and runs unmodified |

## Two trust levels, set per package in a Security tab

Each package or extension gets its own permissions, like a browser's site settings. Games send source code, never bytecode: QuickJS treats untrusted bytecode like untrusted native code, and bytecode doesn't load across engine versions.

Route of a game package: game sends JS source -> check (hash, signature) -> consent (Security tab) -> compile locally -> cache (hash + engine version) -> run in the world's runtime.

Mudlet accepts game-pushed packages by default (`mAcceptServerGUI = true`, Host.h:1353), with no hash or signature. Here, CMCP JavaScript packages run like a website's code: sandboxed, no prompt, with the hash pinned per game origin (host:port), package id and version; grants stay per world. Mudlet Lua packages pushed by a game follow a Security setting that defaults to Never.

**World packages.** Sent by a game or installed for one world. CMCP JavaScript packages: pushed and run without a prompt, like a website; asking for more than the sandbox gives needs consent. Mudlet Lua packages pushed by a game (Client.GUI): follow the Security setting (Automatic / Ask / Never, default Never), stricter than Mudlet.
- one runtime per world; no access to other worlds
- private folder, with io and lfs redirected into it
- no network or shell unless granted
- a deadline per call and a memory cap per runtime
- per-world kill switch

**Client extensions.** Extend the client itself, like browser extensions. Less sandboxed.
- a manifest lists permissions; the user approves them
- chosen folders, hosts, all worlds, client UI
- every I/O call goes through a checked host function
- own runtime per extension
- update blocked if the signature changes

## Pushed packages: Mudlet's protocol, our stricter rules

Mudlet lets a game push a Lua package with GMCP `Client.GUI`, as JSON `{"version","url","baseui"}`, as raw text `version\nurl`, or over ATCP. Mudlet accepts it by default. It never advertises `Client.GUI` in `Core.Supports.Set`, so games send it blind. There is no prompt, hash, signature or size limit, and http is allowed. It reinstalls whenever the version string differs, tracks one server package per profile, and names the saved file from the URL's last segment (on Windows a backslash there can escape the profile folder). The package then runs with full Lua: files, `os.execute`, HTTP.

| Security setting | Scope | Default |
|---|---|---|
| Mudlet packages a game offers | global, per-world override | Automatic, Ask or Never, like a browser's site permission. Default Never (Mudlet: on). Ask shows URL, size, SHA-256 and version for each new package or version |
| Accept game media (Client.Media) | global, per world | On, own media folder |
| Allow http downloads | per world | Off |
| Maximum package size | global | Mudlet packages 20 MB; `.wpk` packages 4 MiB compressed, 16 MiB unpacked |
| CMCP 0.3 JS packages | per world | On, no prompt |
| Extra permissions for a JS package | per package | Ask once, remembered |

| Mudlet behaviour | Ours |
|---|---|
| Client.GUI, all three forms | parsed. When off: dropped as Mudlet does, JSON still reaches the Lua gmcp table, one notice per world |
| The ask | shows URL, size, SHA-256 and version |
| File name from URL | never; stored as `<world>/packages/<sha256>.mpackage` |
| One package per profile | version kept per world and per package name |
| Upgrade | uninstall then install, as Mudlet; old copy kept and restored on failure |
| baseui: false | honoured; `sysServerGuiInstalled` raised with no name |
| Events | Mudlet's names and argument order |
| Full Lua access | the world's Lua sandbox, private folder, no shell |
| Core.Supports.Set | Mudlet's list; `Client.Media 2` only when media is on |
| Loaders preinstalled by host | none; a per-game recommended list the user installs |

CMCP JS packages differ: source only, delivered as `.wpk` (tar+zstd), hash pinned per game origin (host:port), package id and version on first run, while grants stay per world; a changed hash for the same version is refused, a new version replaces it. Client.Media keeps all of Mudlet's fields, cached in the world's media folder with `..` and absolute names refused. Client.Map downloads only on user action.

## One widget tree, drawn two ways

Scripts describe what to show; waypointmu/front/gui and front/tui decide how. Layout uses Geyser-style constraints (pixels, percentages, `100%-20px`) plus a cell unit that maps straight onto the terminal grid. Each widget says which front ends support it, so wpmu can implement a subset. The renderers themselves are not merged: wpmu's cell compositor (from gtf) and the WaypointMU Client's React (from squatClient) stay separate. What they share is the model.

| Widget | GUI | TUI |
|---|---|---|
| Text console | virtualised spans | cell region, 24-bit colour |
| Label | styled box, images | box with rounded border |
| Gauge | bar with gradient | eighth-block bar |
| Map | canvas | cell glyphs, half blocks |
| Image | image | kitty or sixel, else alt text |
| Buttons, inputs | native controls | mouse and keys |
| Styling | theme tokens | theme tokens; gradients dropped |

## Scripts ask what the display can do; the renderer adapts

Scripts always use full RGB. The front end reduces colours and simplifies widgets, so a session can move from the WaypointMU Client to wpmu without breaking. Mudlet is 24-bit too (`TBuffer.cpp` decodes `38;2`; `decho`/`hecho` take RGB), and so is squatClient. gtf currently always renders at 256 colours (`internal/ui/ui.go:94`); that gets fixed with this API.

**Telling clients apart:** a `wpmu` global marks our client. `getMudletVersion()` returns the Mudlet version we emulate. An optional MIT `wpmucompat.lua` lets one package run on both: on Mudlet it answers GUI, 24-bit, everything supported.

**Borrowed ideas (not code):** mudling's hash-bound approval and per-plugin limits; tintin's colour reduction and box styles; Blightmud's honest terminal UI (status rows, tabs, resize event); MUSHclient's hotspots and z-order. No other client runs Mudlet packages, and no shared GMCP library beats Mudlet's own model.

| Call | Gives |
|---|---|
| `wpmu.display()` | front end (gui, tui, headless), client name and version, colour depth (16, 256, 24-bit), size in cells and pixels, Unicode and block glyphs, images (kitty, sixel, none), mouse, links, sound, screen reader |
| `wpmu.supports(f)` | full, degraded or none for a feature such as `gauge.gradient` |
| `display` event | resize, colour depth change, a different viewer takes over a squatter session |
| wpmu detection | environment hints, active terminal probe, re-probe on focus and resize, user override (see 04) |

## Mudlet packages

Rule: match Mudlet's API and behaviour, never copy its code (GPL v3). Read its source only to settle how something behaves.

Mudlet has 798 global Lua functions in one shared state per profile. A recount on the four sample packages found 101 of them called, 1,018 calls in all, with `send` and `cecho` 44% of them. `setStyleSheet` is called 167 times and `matches` is used 220 times; nothing calls `rex` directly, and 5 triggers are multi-line. We improve on Mudlet with isolation between games, an environment per package, budgets, and permissions.

| Area | Have | Missing |
|---|---|---|
| Regex | gtfparser/pcre covers every pattern in the samples | rex_pcre2 wrapper; Lua triggers still on RE2 |
| Triggers | priorities, fall-through, one-shot, gags, partial hilites, hooks | chains, filters, multi-line, colour, named groups, `matches` |
| Text | span model | `selectString`/`replace` cursor |
| GMCP | parsing | merged `gmcp` table, events, `sendGMCP` |
| UI | TSX layouts, gfx scenes | free labels and miniconsoles, Qt stylesheet subset, Geyser; mapper: data API (rooms, areas, exits) early, the map widget later |
| Packages | - | .mpackage, XML, muddler, config.lua, install events |

## CMCP: 0.3 for new games, 0.2 through a built-in QuickJS extension, one protocol core in the engine

The spec in `cmcp/spec/CMCP-0.2.md` says the current edition is 0.2 (alpha) and stays below 1.0 until the design stops moving. The wire still says `Cobra 2` until a planned rename. So the JavaScript edition is 0.3.

Two rules change: chapter 10 says clients run no game code, and section 11.x reserves a future "scripted themes" tier for jailed remote Lua. 0.3 replaces both with sandboxed JavaScript packages that draw through the widget tree, delivered as source, hashed and consented.

### How 0.2 keeps working: the engine's CMCP core and the `cmcp-0.2` presentation

The CMCP protocol of every edition is handled by one Go core in the engine, `waypointmu/cmcp` (owner ruling R7): one per connection, on the loop, built on the CMCP Go SDK's rules. It holds the gate, does the handshake and edition negotiation, scopes, epochs, contexts and subscriptions, merge-patched data with seq checks and resync, the definition and pack transfers with sha256, signatures, origin pinning, consent and the cache, and the commands with their ids, catalogue, argument and rate checks and replies. Scripts read it through `wpmu.cmcp.*` and never apply a protocol rule.

The 0.2 JSON presentation (definitions and layout packs to design elements) is **`cmcp-0.2`**, a standard client extension written in TypeScript and run in QuickJS: the client's first QuickJS module. It uses only the public `wpmu.*` API, no private hooks, so it doubles as the proof that QuickJS and the Client API are enough to build a full game interface. When games have moved to 0.3, 0.2 is retired by removing one extension and the 0.2 edition from the core.

Flow: Game (Cobra.* over GMCP) -> waypointmu/gmcp (claims) -> waypointmu/cmcp (the protocol core; documents to the `cmcp` data root) -> cmcp-0.2 (presentation, QuickJS) -> widget tree (`wpmu.ui`) -> GUI / TUI. A click goes back the other way: widget event, the extension runs the pack's actions and sends a verb with `wpmu.cmcp.cmd`, the core checks it against the catalogue, its arguments and the rate and sends `Cobra.Cmd` (as 0.2 part 8 defines; the verb's typed form stays available to the player). Widget bindings are registered with `wpmu.ui.bind`, so live data updates widgets without calling into JavaScript for each value.

| Part of 0.2 | Done by |
|---|---|
| Negotiation | engine core: holds `Cobra 2` in `Core.Supports.Set`, `Cobra.Hello` after `Cobra.Server`, `Cobra.Welcome` |
| Scopes, owners, epochs | engine core, one per connection |
| Context stack, subscriptions | engine core, sending `Cobra.*` through the gmcp layer |
| Live data | engine core: snapshot, RFC 7386 merge patches, `seq` and stale-owner checks, resync; documents to the `cmcp` data root |
| Definitions and packs | engine core: fetch (inline or the announced route), sha256, signature, origin pinning, consent, cache |
| Commands | engine core: ids, catalogue, args and rate checks, `Cobra.Cmd`, replies |
| Layout packs | cmcp-0.2 (or wpmu's built-in Go screens) maps 0.2 widgets, `props`, `bind` and `on` onto widget-standard nodes |
| Bindings | registered with `wpmu.ui.bind`; the host re-evaluates them on data change |
| Clicks | widget event, the pack's actions in the presentation, verbs through `wpmu.cmcp.cmd` |
| Themes, art, sound | 0.2 theme packs (verified by the core) to theme tokens; sprites to image widgets; `Sound.*` routed by the core to the media layer |

How it ships (ruling R6): TypeScript source in waypointmu-libs (`cmcp-0.2/`), bundled with esbuild (`make cmcp-0.2`) and installed next to the binary as a script library; never embedded. It loads as a built-in client extension in each world's QuickJS runtime, with only the permissions it needs: `gmcp:Cobra` (for `wpmu.cmcp.cmd`) and the UI. It can be switched off per world like any extension. It is also listed in the package registry so it can update between client releases (see 11).

The switch-over (R7):
1. The protocol code of wpmu's native Go 0.2 client moved into the engine (`waypointmu/cmcp`); cmcp-0.2's TypeScript protocol code is deleted. The engine core is the only CMCP protocol code.
2. The WaypointMU Client presents 0.2 through cmcp-0.2 over the core. squatClient's Go and TypeScript 0.2 controller is not carried over.
3. wpmu presents through cmcp-0.2 (default) or its built-in Go screens, both over the same core; its parity test holds them equal to each other and to the goldens recorded before the move.
4. The cmcp repo keeps the spec, schemas, conformance vectors and the Go SDK the core builds on.

A `wpmu_nojs` build has no QuickJS, so it speaks no CMCP.

## Roadmap, lowest risk first

1. **Fixes already made** (done): frame loop stops when idle; folder watchers stat-only; status sent only on change; /localecho negotiates TELNET ECHO; "Show what I type" follows %kecho.
2. **TF compatibility gate** (done): the compatibility gate in wpmu (`make compat`, `scripts/compat.py`, `testdata/compat`): wpmu must print exactly what **gtf at commit `dc4b40a`** (gtf when the overhaul started) printed for every case, apart from the documented `testdata/compat/deviations.txt`. That baseline is the owner's ruling; stock TinyFugue is not the gate. gtfparser's own `scripts/difftest.py` against real tf stays gtfparser's internal test; it runs in CI (`.github/workflows/compat.yml`).
3. **ADR and housekeeping**: ADR-0001 supersedes the frozen STRUCTURE.md. Delete gtfparser-tflib (done), add the repos to go.work, align the cmcp SDK version, rename gtf to wpmu.
4. **Leaf packages**: TF library, swp, net (gtf's telnet as the base). The two Go CMCP controllers are not merged: gtf's protocol part becomes the engine's `cmcp` core (R7), the presentation is the cmcp-0.2 extension.
5. **waypointmu core**: build the engine from gtf/wpmu's code (ruling R1), taking from squatClientDaemon only the features wpmu lacks, then the Client API: one trigger dispatch, GMCP layer, files, store, permissions.
6. **lang/tf and lang/lua on the API**, before any JavaScript.
7. **MXP and Pueblo in the first release**: in the engine's line pipeline. Wave 1: text styling, links, entities and the Pueblo handshake. Wave 2: images, sound, frames and gauges. See 10.
8. **Widget tree, gui and tui layers**: the WaypointMU Client's React and wpmu's cells read one model.
9. **gtf onto waypointmu, becoming wpmu, plus --headless** (risk): gtf runs everything on one goroutine; sCD's engine uses locks and an event bus. Adopt shared pieces first.
10. **Retire squatClientDaemon and squatClient**: the WaypointMU Client replaces squatClient, reusing the parts 12 picks out; tf-squatterd and the real-TinyFugue bridge go with the daemon.
11. **lang/js, Security tab, manifests**: QuickJS behind our interface, bytecode cache.
12. **cmcp-0.2 extension and the engine core**: the CMCP protocol in `waypointmu/cmcp` (R7), CMCP 0.2 presented in QuickJS over it; held equal to wpmu's built-in Go screens by the parity test.
13. **CMCP 0.3**: JavaScript packages on the widget tree.
14. **Package registry and object editor extension** (see 11; plan of 2026-12-04: capture (done) → 16 P1 → 16 P2 → the editor port as a QuickJS extension on the JS cairn, installed on demand).
15. **Mudlet compatibility**: Lua environment, modules, mpackage loader, Geyser, mapper.

### Database: SQLite only

The store is pure-Go SQLite (modernc.org/sqlite). Mudlet's `db:` writes SQLite-only SQL (`AUTOINCREMENT`, `ON CONFLICT REPLACE`, `sqlite_master`). DuckDB was removed entirely (R3): it is slower for the single-row writes scripts make and needs cgo.

| Build tag | Effect |
|---|---|
| (none) | SQLite store, db: and the JS API |
| `wpmu_nodb` | no database |
| `wpmu_nojs` | no QuickJS, no CMCP |

### Formats: zstd for our own

Every format we define uses zstd (R2, pure Go via klauspost/compress, no cgo): packages are `.wpk` (tar + zstd, `manifest.json` first), forwarding compression, scrollback and session logs (`.ndjson.zst`), diagnostics exports (`.tar.zst`) and bytecode caches. Formats we read for compatibility stay as they are: `.mpackage` (zip), Mudlet `.xml`, MCCP2 (zlib).

### Regex extras

PCRE2 verbs ((*SKIP), (*PRUNE), (*COMMIT), (*ACCEPT), (*THEN)) and callouts fit gtfparser/pcre's backtracking engine. No sample package needs them yet; they need a gtfparser release.

## Decisions

| Topic | Decision |
|---|---|
| CMCP JS packages | pushed and run like a website, sandboxed, no prompt |
| Mudlet Lua packages | a game's Client.GUI push follows the Security setting Automatic/Ask/Never, default Never (stricter than Mudlet) |
| Module layout | one waypointmu module with sub-packages |
| Real TinyFugue bridge | retired with squatClientDaemon, along with the TF source patch; the gate is gtf@`dc4b40a`, not stock TF |
| Names | platform WaypointMU; desktop app WaypointMU Client (replaces squatClient); terminal client wpmu (was gtf); engine module waypointmu |
| Squatter name | kept everywhere, including SWP and its `gtf.*`/`ext.gtf` wire names (N1) |
| Hash pins and signatures | pins per game origin (host:port), package id and version; grants stay per world; signatures as in 06 (C11) |
| Formats and database | zstd for our own formats, `.wpk` packages; SQLite only (R2, R3) |
| CMCP 0.2 | the engine's protocol core (R7), presented by the cmcp-0.2 QuickJS extension (R4) |
| Licence | GPL-3.0-or-later |
| Everything else | every conflict and open question has a ruling in 01-decisions.md |
