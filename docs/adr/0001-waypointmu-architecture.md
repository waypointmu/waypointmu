# ADR-0001: WaypointMU architecture

- Status: accepted, 2026-12-02
- Deciders: the owner, with design work recorded in `docs/design/`
- Supersedes: the frozen `docs/STRUCTURE.md` of squatClientDaemon (and its copy in squatClient)

## Context

Three programs grew up around one idea: a MU* client with TinyFugue-compatible scripting and rich game interfaces.

- **gtf** is a terminal client built on gtfparser, our TinyFugue interpreter. It runs everything on one goroutine (an actor) and stays TinyFugue-exact.
- **squatClientDaemon** is one large Go module: an engine (`pkg/engine`, `pkg/tfengine`, `pkg/lua`), telnet and TLS code, the squatter wire protocol (SWP), and two daemons (`squatterd`, `tf-squatterd`, the latter bridging a patched real TinyFugue). Its engine uses 19 mutexes, an event bus and a separate Lua lock.
- **squatClient** is a Wails desktop app that embeds squatClientDaemon's engine in-process.

Because squatClientDaemon is one module, gtf copied five of its packages rather than import it all. The result is about 28 to 30 thousand duplicated Go lines: an identical patched crypto/tls (15.4k), two copies of SWP, auth and scrollback (6.6k), two separately written CMCP controllers (3.3k each), two telnet stacks, three world models and two byte-identical copies of the TF library. Three overlapping host interfaces sit between gtfparser, the engine and Lua. Only Lua and TF are scriptable; game interfaces (CMCP 0.2) are JSON data interpreted twice, in Go, once per client. Mudlet packages, the most common client packages in the MUD world, cannot run.

The owner decided (2026-12-02) to rebuild around one shared engine, rename the platform WaypointMU, support Mudlet packages, add JavaScript for game-delivered interfaces, and keep TinyFugue compatibility as a hard gate.

## Decision

### Names

The platform is **WaypointMU** ("a MU* client"). The desktop app is the **WaypointMU Client** (new repository `waypointmu-client`), replacing squatClient. gtf becomes **wpmu**, the TinyFugue-compatible terminal client; `wpmu --headless` replaces squatterd and tf-squatterd. The engine is the Go module `github.com/itsnotyoutoday/waypointmu`. The script global is `wpmu`. The package registry is `waypointmu-packages`. gtfparser, CMCP, SWP and the "squatter" feature keep their names. Licence: GPL-3.0-or-later.

### One module, one engine

One Go module, `waypointmu`, with one package per engine area (core, session, world, line, trigger, gmcp, event, timer, vfs, store, fetch, media, display, perm, pkg, head, ui, net, swp), the language bindings `lang/tf`, `lang/lua`, `lang/js`, the front-end layers `front/gui` and `front/tui`, and built-in extensions under `ext/`. Dependencies point only down; an archtest enforces it (`docs/STRUCTURE.md`). gtfparser and the cmcp repo stay separate repositories because they have other users. The Client API is specified in `docs/design/03-go-client-api.md`.

### Concurrency: the actor model

gtf's model wins (`docs/design/02-concurrency.md`): one engine loop goroutine per process owns everything scripts can see (worlds, sessions, the TF interpreter, every Lua state and QuickJS runtime, GMCP state, the widget tree, timers). Readers, writers, heads and workers only post to it. Post never blocks; `Do` runs inline when already on the loop; blocking work uses `core.Async`. Loop-owned packages hold no mutexes.

### Three languages on one Client API

- **TF** stays an interpreter: gtfparser, unchanged in meaning. `lang/tf` is built from gtf's `internal/client` (the TF reference); squatClientDaemon's `tfengine` is retired except for features gtf lacks (`docs/design/08-tf-split.md`).
- **Lua** is real Lua 5.1 (gopher-lua), one state per world, with our own Mudlet compatibility layer and `.mpackage` loader. Mudlet's behaviour is matched; its GPL code is never copied (`docs/design/07-lua-mudlet.md`).
- **JavaScript** is QuickJS (modernc.org/quickjs, pure Go), one runtime per world, one realm per package. Games ship source, never bytecode.

Every typed line goes through gtfparser exactly as in gtf today; Lua and then JS aliases run at the send boundary. TF has no wall-clock limit; Lua and JS calls have soft 100 ms and hard 1 s deadlines.

### Display: one widget tree, two front ends

Scripts and CMCP describe screens once as a widget tree (CMCP's node model plus a generic catalogue, Geyser-style constraints and a cell unit). `front/gui` renders it in React for the WaypointMU Client; `front/tui` renders it in terminal cells for wpmu, adapting to 24-bit, 256, 16 colours and mono, with terminal detection by environment, probe and re-probe. A workspace surface gives full-screen tools (the object editor) the same API in both. Keyboard first; screen readers get a linear view (`docs/design/04-widget-display-standard.md`).

### Heads and forwarding

Every display is a head: wpmu's terminal, the WaypointMU Client's window, or a remote client over SWP. SWP v1 gains one extension, `ext.head`; slow heads resync from the seq ring, the engine never waits, scripts hook forwarding under a 2 ms budget (`docs/design/05-forwarding.md`).

### CMCP

CMCP 0.2 JSON is interpreted only by **cmcp-0.2**, a built-in TypeScript extension run in QuickJS: the client's first QuickJS module. No CMCP client logic is written in Go; gtf's native 0.2 client stays only until the extension passes the same tests. **CMCP 0.3** lets games ship sandboxed JavaScript packages (`.wpk`), run without a prompt like a website's scripts (`docs/design/09-cmcp-0.3.md`). MXP and Pueblo ship in the engine's first release (`docs/design/10-mxp-pueblo.md`).

### Security

Two trust levels: world packages (game-pushed or installed for one world) run in that world's sandbox; client extensions get manifest permissions the user approves. Game-pushed Mudlet packages follow a setting, Automatic / Ask / Never, default Never. Hashes are pinned per game origin and version; signatures are ed25519 with trust on first use plus official keys. A per-world kill switch stops every script (`docs/design/06-preferences-security.md`). A registry, `waypointmu-packages`, lists owner-hosted packages in one signed manifest (`docs/design/11-package-repository.md`).

### Formats and storage

Formats we define use zstd (`.wpk` = tar + zstd, `.ndjson.zst` logs, `.tar.zst` exports, compressed bytecode caches). Compatibility formats stay as they are (`.mpackage` zip, Mudlet `.xml`, MCCP2 zlib). The store is SQLite only (modernc.org/sqlite); `wpmu_nodb` builds without it. `wpmu_nojs` builds without QuickJS and speaks no CMCP.

### Compatibility gate

wpmu must feel like TinyFugue and run TF scripts at least 99% compatibly. The gate is the compatibility gate in wpmu (`make compat`, `scripts/compat.py`, `testdata/compat`): wpmu must print exactly what **gtf at commit `dc4b40a`** (gtf when the overhaul started) printed for every case, apart from the documented `testdata/compat/deviations.txt`. That baseline is the owner's ruling; stock TinyFugue is not the gate. gtfparser's own `scripts/difftest.py` against real tf stays gtfparser's internal test.

### Retirement

squatClientDaemon (both daemons, the real-TinyFugue bridge and its TF patch) and squatClient retire once the WaypointMU Client and wpmu reach parity. Their reusable parts move into waypointmu or the WaypointMU Client as listed in `docs/design/12-squatclient-reuse.md`. Until then they receive bug fixes only.

## Consequences

- About 28 to 30 thousand duplicated lines disappear; one engine serves every client.
- TF, Lua and JS see the same sessions, triggers, GMCP state and widgets; a feature is written once.
- gtf's concurrency model becomes the rule; squatClientDaemon's locks, bus and `ExecInCallback` are removed rather than ported.
- wpmu links QuickJS by default (pure Go, no cgo); binary size is measured, not gated.
- One gtfparser release (v0.0.14) is needed: client hook events, a confirmed `/localecho`, and `FileHost`.
- Mudlet packages become runnable inside a sandbox; packages that rely on the shell or arbitrary files will need grants or will not work.
- The squatter wire protocol stays compatible; old SWP peers keep working.
- Every user setting, world and password migrates on first start of the new programs; old data is never deleted.
- `docs/STRUCTURE.md` in this repository is the frozen structure; changing it needs a new ADR.

## Alternatives considered

- **Keep squatClientDaemon as the engine and make gtf import it.** Rejected: one large module with a TF bridge, Lua and a TLS fork that gtf does not need, and a lock-based model that does not fit single-owner script runtimes.
- **Compile TF to JavaScript.** Rejected: TF builds code from text at run time (`/eval`, `/%{cmd}`, dynamic `/let`); compiled TF would call back into the interpreter and put the 99% gate at risk.
- **A Lua-to-JS (or JS-to-Lua) translator for Mudlet packages.** Rejected: Mudlet packages are trees of triggers and aliases plus Lua 5.1 code relying on 1-based tables, metatables, coroutines and byte strings; existing translators target Lua 5.3 or are hobby-grade. Real Lua 5.1 beside QuickJS on one API is simpler and exact.
- **goja, v8go or cgo QuickJS for JavaScript.** Rejected for now: goja lacks memory limits and bytecode; v8go needs cgo and large binaries; cgo QuickJS breaks the no-cgo builds. The engine sits behind our own interface so the cgo build can be swapped in if profiling demands it.
- **DuckDB for the store.** Rejected: Mudlet's `db:` writes SQLite-only SQL, DuckDB is slower for single-row writes and needs cgo.
- **Keep CMCP 0.2 in Go.** Rejected: two Go controllers already diverged; a single TypeScript extension removes about 6.7k lines and proves the JavaScript path.
- **Per-world engine loops.** Rejected: TF's interpreter is global across worlds; per-world loops would need locks and break TF semantics.
