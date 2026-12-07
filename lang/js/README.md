# lang/js

The QuickJS binding: `Runtimes` (one per engine) -> `Runtime` (one per world) -> `Realm` (one per package).

- **Engine:** `modernc.org/quickjs` (pure Go) behind the small `vm`/`engine` interfaces in `engine.go`, so a cgo engine can replace it. `wpmu_nojs` builds keep the package; `New` returns `ErrUnavailable`.
- **Realms:** modernc.org/quickjs exposes one context per QuickJS runtime, so each realm is its own runtime. Realms are fully isolated, and `script_memory` (`script_memory_ext` for client extensions) is an exact allocator limit **per realm**. The design said one runtime per world with a shared limit (C5); this is stricter isolation with a per-realm limit.
- **Limits:** every call goes through `core.Watchdog` (handler soft/hard, alias, load deadlines from `core.ScriptLimits`); nested JS -> Go -> JS calls share the outer budget; interrupts and out-of-memory count as hard breaches, and `script_breach_max` within `script_breach_window` disables the package.
- **Sources only:** packages are ES module source. `import` resolves only relative paths inside the package. Bytecode is never loaded from a package or the network.
- **Entry module:** `export function start(gnext)` and optional `export function stop(reason)`, declared by those names (the binding appends a line exposing them; `export default` or renamed exports are not picked up). Packages are expected to be bundled (esbuild) into one module; imported modules load from source each time.
  `start` is called with the `gnext` object (GMCP+ 3.3.12). `gnext.package.id` is the package id and `gnext.world` the world it runs for; the rest of the gnext API is on the same object. **Deprecated:** `start(ctx)` is still served for one release: `gnext.ctx` holds the old context (`{world, session, edition, pkg: {id}}`) and `gnext.pkg` is `gnext.package`, so a package that reads `ctx.pkg.id` or `ctx.world` keeps working. Remove the alias in the release after this one.
- **Bytecode cache** (`cache.go`, 09 "Compile and cache"): the entry module's bytecode, zstd-compressed, at `<root>/<fingerprint folder>/<sha256>.wpbc` with a `WPBC` header (format, fingerprint incl. `core.APIVersion`, waypointmu version, source sha256). Mismatches are removed and recompiled; writes are atomic; folders unused for 30 days are evicted (`Runtimes.Evict`). Cache I/O runs on store workers.
- **Built-in extensions** (`cmcp-0.2`, later others) are not embedded (ruling R6): they are libraries on disk, loaded with `LoadFS`, compiled into the cache on first run.
- **API shape:** `API` in `api.go` is the single table the prelude is generated from; `testdata/api.golden` records it with `core.APIVersion`. Changing the API without bumping the version fails `TestAPIShapeGolden`.

## wpmu.* today

| Area | Status |
|---|---|
| `display`, `supports` | done (display.Caps from the engine) |
| `gmcp.get/tree/on/send/supports.add/remove` | done (gmcp.State; send needs `gmcp:<pkg>`, supports needs `gmcp:supports`) |
| `events.on/off/raise` | done (the engine's EventBus, or a local bus) |
| `timer.after/every/cancel`, `setTimeout/setInterval/clear*`, `queueMicrotask` | done (loop timers, min 10 ms, 256 per package) |
| `triggers.add/remove/enable`, `line.text/gag/replace` | done (JS matcher in trigger.Registry: regex via go-pcre, substr, exact, begin; aliases at send per C14) |
| `store.kv.*`, `store.db.query/exec`, `fs.read/write/list/remove`, `fetch` | done, as promises settled on the loop (store/files workers, network workers; fetch needs `net:<host>`) |
| `perm.has`, `perm.request` | done |
| `log.*`, `console.*` | done |
| **`ui._raw.mount/patch/bind/setData/unmount/callback`** | **internal and unstable**: low-level primitives over waypointmu/ui. The public, object-oriented UI API is being designed separately and will be built on these |
| `cmcp.*`, `head.*`, `media.*`, `session.*`, `commands.add`, `pkg.*`, `ui.workspace`, `ui.notice` | stubs: throw "not implemented yet" |

## Wiring still to do

- The engine's `ui.EventSink` calls `Runtimes.HandleUIEvent` for owners `pkg:<id>` / `ext:<id>`.
- `trigger.WatchdogGuard` should leave JS calls to this binding (it enforces its own per-realm limits).
- Rollback after errors following an upgrade, `Cobra.Pkg.Error` reports, source maps (09 4.4).
- Per-world rather than per-realm memory accounting if the engine is replaced by one with contexts.

## The UI API (docs/design/13-ui-api.md)

`Options.WM(world)` gives the world's window manager (`ui/wm`) and `Options.Libraries(id)` an
installed script library's files. At load, a realm evaluates the `wpmu-ui` library (`wpmu-ui.js`,
from waypointmu-libs, ruling R6: never compiled into a binary), which installs the public classes on
`wpmu.ui` (`wm`, `Stack`, `Gauge`, `Window`, `themes`, `workspace`, ...). They are thin handles over
the internal primitives `ui._raw.wm.*` (windows, screens, frames, tiling, patches with the package
limits, bindings with `gmcp:`/`data:`/`var:`/`cmcp:` sources and computed values, package data,
themes and states, WM events) and `ui._raw.workspace.*`. The engine sets `wm.Options.Events` to
`Runtimes.WMEvent` and its `ui.EventSink` to `Runtimes.HandleUIEvent`.

`testdata/libs/wpmu-ui/wpmu-ui.js` is a pinned copy of the built library
(waypointmu-libs: `make ui`, then copy `wpmu-ui/files/wpmu-ui.js`). `ui_api_test.go` runs the
design's three worked examples through it and checks their terminal form against
`testdata/ui/*.txt` (`go test -run TestUI -update` rewrites them).

## Packages of the standard

A JavaScript entry of a gmcpkg package gets `start(api)`: the standard's core API (part IV), the same
as Lua's, with its lifecycle events and permissions (`api_core.go`). `api.read` answers a string for a
UTF-8 file and a `Uint8Array` otherwise. A client sets `Options.Send` (for `api.send`), calls
`Runtimes.ConnectionEvent` where it raises Lua's `connect` and `disconnect`, and dispatches lines and
typed input to JavaScript while `Runtimes.Listening(world)`.
