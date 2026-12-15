# lang/js

The QuickJS binding: `Runtimes` (one per engine) -> `Runtime` (one per world) -> `Realm` (one per package).

- **Engine:** `github.com/go-quickjs/go-quickjs`, consumed as our public fork `github.com/itsnotyoutoday/go-quickjs` (branch `waypoint`, a `replace` in `go.mod`; pure Go, no cgo, builds for js/wasm). The earlier modernc QuickJS engine was removed behind the small `vm`/`engine` interfaces in `engine.go`. `wpmu_nojs` builds keep the package; `New` returns `ErrUnavailable`.
- **Realms:** go-quickjs exposes one context per runtime, so each realm is its own runtime. Realms are fully isolated, and `script_memory` (`script_memory_ext` for client extensions) is an exact allocator limit **per realm**. The design said one runtime per world with a shared limit (C5); this is stricter isolation with a per-realm limit.
- **Limits:** every call goes through `core.Watchdog` (handler soft/hard, alias, load deadlines from `core.ScriptLimits`); nested JS -> Go -> JS calls share the outer budget; interrupts and out-of-memory count as hard breaches, and `script_breach_max` within `script_breach_window` disables the package.
- **Sources only:** packages are ES module source. `import` resolves only relative paths inside the package. Bytecode is never loaded from a package or the network.
- **Entry module:** `export function start(gnext)` and optional `export function stop(reason)`. The binding appends a line that exposes top-level functions of those names; an entry with an `export {...}` or `export * from` list is instead loaded under its own name by a small root module that reads the module namespace (`reExportRoot` in `runtime.go`), so renamed exports (`export { init as start }`) and re-exports work. `export default` is not picked up. Packages are expected to be bundled (esbuild) into one module; imported modules load from source each time.
  `start` is called with the `gnext` object (GMCP+ 3.3.12). `gnext.package.id` is the package id and `gnext.world` the world it runs for; the rest of the gnext API is on the same object. **Deprecated:** `start(ctx)` is still served for one release: `gnext.ctx` holds the old context (`{world, session, edition, pkg: {id}}`) and `gnext.pkg` is `gnext.package`, so a package that reads `ctx.pkg.id` or `ctx.world` keeps working. Remove the alias in the release after this one.
- **Bytecode cache** (`cache.go`, 09 "Compile and cache"): go-quickjs has no bytecode format yet, so `engine.bytecode()` is false and the on-disk cache is skipped silently (no files; `Evict` still runs). The binding compiles the entry under its final module name (`PrecompileModule`), and the fork keeps a process-wide cache of compiled modules, so a package's second load in the same process skips parse and compile. The cache layout (a `WPBC` header with format, fingerprint incl. `core.APIVersion`, waypointmu version and source sha256; zstd; `<root>/<fingerprint folder>/<sha256>.wpbc`; 30-day eviction; atomic writes on store workers) remains for an engine that reports bytecode. A compiled-code serializer with a `CodeStore` hook exists in the fork's `waypoint-stage3` branch; this repository pins stage 2 and does not use it, and a persistent code store for the core is in progress (not merged here).
- **Compiled-code store** (`codestore.go`): the go-quickjs engine has no bytecode of its own, but its fork (stage 3) saves a compiled module as bytes. `Options.CodeStore` (engine-neutral `CodeStore{Get,Put}`) is installed on the engine's process-wide store (`quickjs.SetCodeStore`; the last `Runtimes` wins); with `Options.Cache` set and no explicit store, a `DirCodeStore` over `<Cache.Root>/jscode/<key>.qjc` is used (atomic temp-and-rename writes, 0700/0600, 64 MiB cap pruned least recently used at startup and every 32 puts; `Cache.Evict` leaves it alone). The load path is in-memory cache, store, compile (and a compile writes back). Entries are checked by the engine (fingerprint, source hash, checksum) and rewritten when stale, but not authenticated: the folder must be writable only by the host. Only modules are stored, not scripts, the prelude or eval code.
- **Built-in extensions** are not embedded (ruling R6): they are libraries on disk, loaded with `LoadFS`, compiled into the cache on first run.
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
| `commands.add`, `head.on`, `media.play`, `pkg.asset`, `pkg.info`, `session.send`, `ui.notice` | stubs: throw "not implemented yet" (the `stub` lines of `testdata/api.golden`; `docs/guide/abi/wpmu-api-reference.md` lists the current state) |

## Standard names (browser/worker style)

Defined only when the name is absent, in every realm (desktop, terminal, web wasm, Studio); security review in
`WEBAPIS_SECURITY.md`, WebSocket design in `docs/design/web-std-websocket.md` (not implemented). `window` and `document` are
deliberately **not** defined.

| Name | Is | Alias of / uses | Deviation |
|---|---|---|---|
| `self` | `globalThis` | alias | none |
| `DOMException(msg, name)` | named errors with legacy `code` | pure JS | no `*_ERR` constants, no `cause` |
| `Event`, `CustomEvent`, `EventTarget` | listeners (once, signal, passive, handleEvent, de-dup, order, stopImmediatePropagation, preventDefault) | pure JS, separate from `wpmu.events` | no capture/bubble tree, no `on<type>` attributes |
| `AbortController`, `AbortSignal` (`abort`, `timeout`, `any`, `throwIfAborted`, `onabort`) | cancellation | `AbortSignal.timeout` = `wpmu.timer.after` | `fetch`/`http.request` `{signal}` rejects at abort and drops the late result; the Go request still runs to its own limit |
| `crypto.getRandomValues`, `crypto.randomUUID`, `crypto.subtle.digest` | secure random, v4 UUID, SHA-1/256/384/512 | new host `wpmu.crypto.random(n)` (<= 64 KiB), `wpmu.crypto.digest(algo, b64)` (<= 16 MiB) | no other `subtle` method |
| `Blob`, `File`, `FormData` | in-memory (16 MiB each, 32 MiB live per realm) | pure JS; files in/out: `new Blob([await wpmu.fs.read(p)])` | no `stream()`, no form-element constructor, no `Response`/`Request` exist |
| `wpmu.http.request({body})` | also takes `URLSearchParams`, `FormData` (multipart), `Blob`, ArrayBuffer views | new option `bodyBase64` | |
| `navigator` | `userAgent` `WaypointMU/<version> (<gui\|tui>)`, `language(s)`, `onLine`, `hardwareConcurrency` 1, `platform` | new host `wpmu.navigator.info()` | nothing else |
| `fetch(url, init)` (lazy) | thin alias of `wpmu.http.request` returning a minimal Response-like object (`ok`, `status`, `headers.get/has/forEach`, `text/json/arrayBuffer/blob`, one read) | `wpmu.http.request` (so `net:<host>` applies) | text body only (binary is not byte-exact); no `Headers`/`Request`/`Response` classes, no `clone`, no streaming |
| `reportError(e)` | `wpmu.log.error` | alias | |
| `setTimeout/setInterval(fn, ms, ...args)` | extra arguments passed | wraps `wpmu.timer` | |
| `console.debug/assert/count/countReset/time/timeEnd/timeLog/trace` | | `wpmu.log` via `console.info/error` | no `table`, `group` |
| `structuredClone` | now throws `DOMException` `DataCloneError` | wrap | |

## Wiring still to do

- The engine's `ui.EventSink` calls `Runtimes.HandleUIEvent` for owners `pkg:<id>` / `ext:<id>`.
- `trigger.WatchdogGuard` should leave JS calls to this binding (it enforces its own per-realm limits).
- Rollback after errors following an upgrade, `Cobra.Pkg.Error` reports, source maps (09 4.4).
- Per-world rather than per-realm memory accounting if the engine is replaced by one with several contexts per runtime.

## The UI API (docs/design/13-ui-api.md)

`Options.WM(world)` gives the world's window manager (`ui/wm`). At load, a realm runs cairn (the
client's own JavaScript library, compiled in: `pkg/stdlib/cairn`, source in the cairn-js repository),
which installs the public classes on `wpmu.ui` (`wm`, `Stack`, `Gauge`, `Window`, `themes`, `workspace`, ...). They are thin handles over
the internal primitives `ui._raw.wm.*` (windows, screens, frames, tiling, patches with the package
limits, bindings with `gmcp:`/`data:`/`var:` sources and computed values, package data,
themes and states, WM events) and `ui._raw.workspace.*`. The engine sets `wm.Options.Events` to
`Runtimes.WMEvent` and its `ui.EventSink` to `Runtimes.HandleUIEvent`.

`ui_api_test.go` runs the design's three worked examples through it and checks their terminal form against
`testdata/ui/*.txt` (`go test -run TestUI -update` rewrites them).

## Packages of the standard

A JavaScript entry of a gmcpkg package gets `start(api)`: the standard's core API (part IV), the same
as Lua's, with its lifecycle events and permissions (`api_core.go`). `api.read` answers a string for a
UTF-8 file and a `Uint8Array` otherwise. A client sets `Options.Send` (for `api.send`), calls
`Runtimes.ConnectionEvent` where it raises Lua's `connect` and `disconnect`, and dispatches lines and
typed input to JavaScript while `Runtimes.Listening(world)`.

## Guide

Compatibility, ABI, engine notes and writing guides: `docs/guide/index.md`.
