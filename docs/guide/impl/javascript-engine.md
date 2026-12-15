# JavaScript engine: implementation notes

How WaypointMU runs JavaScript packages: the binding in `lang/js`, the engine it sits on, the limits, the
platform differences, the measurements and how to test it. Written against the `web-docs` worktree
(`lang/js` at commit `7081876`). What I could not check is marked "not verified".

Contents: [architecture](#architecture) | [the engine seam](#the-engine-seam) | [the web engine selector](#the-web-engine-selector) |
[the host function bridge](#the-host-function-bridge) | [permission checks](#permission-checks) | [limits](#limits-and-the-watchdog) |
[bytecode cache](#bytecode-cache) | [loading flow](#loading-flow) | [job and promise ordering](#job-and-promise-ordering) |
[per-platform differences](#per-platform-differences) | [benchmarks](#benchmarks) | [running the tests](#running-the-tests) |
[how the fork is consumed](#how-the-fork-is-consumed) | [recent and upcoming changes](#recentupcoming-changes)

## Architecture

```
Runtimes (one per engine)
  Runtime   (one per world; "" is client-wide)
    Realm   (one per package: its own go-quickjs runtime, prelude, timers, triggers)
```

- Each realm is a **separate go-quickjs runtime**. go-quickjs exposes one context per runtime, so realms are
  fully isolated, and the memory limit is per realm. The design had a runtime per world with a shared limit; this is
  stricter.
- A package is ES module source only. Imports resolve to relative paths inside the package, `"cairn"`,
  declared libraries and linked packages. Bytecode from a package or the network is never loaded.
- The binding is loop-driven: every call into JavaScript happens on the client's event loop, through
  `Realm.call`, which applies the limits.

Source: `lang/js/README.md` (architecture), `lang/js/runtime.go` (`start`, `call`, `normalize`).

## The engine seam

lang/js talks to an engine through two small interfaces in `lang/js/engine.go`:

| Interface | Methods | Notes |
|---|---|---|
| `vm` (one per realm) | `SetMemoryLimit`, `Interrupt`, `Host`, `Compile`, `RunModule`, `Eval`, `Call`, `Jobs`, `Loader`, `Close` | Everything except `Interrupt` runs on the loop; `Interrupt` is called from any goroutine |
| `deadlineVM` (optional) | `SetDeadline(dl, now)`, `EndDeadline() bool` | Lets a vm stop a runaway call without a timer goroutine (used on js/wasm) |
| `engine` | `newVM`, `fingerprint`, `bytecode` | `bytecode()` says whether `Compile` output is real bytecode a disk cache may keep |

Implementations:

- `gqEngine` in `engine_goqjs.go`: the default, over go-quickjs. Fingerprint `Engine: github.com/go-quickjs/go-quickjs`,
  `CVersion: quickjs-ng`, `BCVersion: none`. `bytecode()` is `false`.
- `noEngine` in `engine_nojs.go` for `-tags wpmu_nojs`: `newVM` returns `ErrUnavailable`.
- `ExternalEngine` in `engine_ext.go`: the exported seam, passed as `Options.Engine`. It carries `NewVM`,
  a `Fingerprint` and `NoBytecode`. The browser client uses it for an engine of its own; desktop and terminal leave
  `Options.Engine` nil. `js.VM` is the exported alias of the `vm` interface.

The adapter (`gqVM`) makes its runtime **lazily**: go-quickjs takes the memory limit at construction, while lang/js
installs host functions and the prelude before it knows the limit. `Host` and `Eval` calls before `SetMemoryLimit`
are queued and replayed in order; a failing replayed step is reported by the next real operation.

Other adapter decisions (from `ENGINE-DIFFERENCES.md`):

- `Compile` names the module `<name>`; the root module must not share a name with one an import resolves to
  (`reExportRoot` imports the entry by its own name; `<cairn>` is cairn itself).
- `Interrupt` cancels the context of the running operation (`EvalModuleContext`, `CallContext`, `RunJobsContext`).
  One that arrives between two operations of a call is not remembered; the watchdog still reports the deadline.
- `quickjs.ErrMemoryLimit` maps to `errOutOfMemory`.
- Host functions are plain Go functions of shape `func(...any) (any, error)`; a returned error is thrown as a JS error.
- Code generation (`eval`, `Function`) is **on**: the entry's `get` helper and the inspector use a direct `eval`.
  `quickjs.WithoutCodeGeneration()` is available for later hardening.

Source: `lang/js/engine.go`, `engine_goqjs.go`, `engine_ext.go`, `engine_nojs.go`, `ENGINE-DIFFERENCES.md`.

## The web engine selector

The web client chooses its engine with the setting `js_engine`: `auto` (default), `builtin` or `browser`
(rc variable `js_engine`, or `?js_engine=` on a localhost page).

| Value | Engine |
|---|---|
| `builtin` | go-quickjs compiled into `engine.wasm` (lang/js's own) |
| `browser` | The browser's JavaScript, through an `ExternalEngine` registered with `RegisterJSEngine("browser", factory)`; needs `crossOriginIsolated`. With no registered bridge the selector falls back to `builtin` and adds the boot notice `js_engine=browser, but this build has no browser JavaScript engine; using the built-in one` |
| `auto` | Calls `browserWanted()`, which returns `false` today, so `builtin` |

A bridge must implement `vm` and, because a spinning script blocks the timer goroutine on single-threaded js/wasm,
`deadlineVM` as well. It sets `NoBytecode` if `Compile` returns source or a handle. The page would have to send
COOP `same-origin` and COEP `require-corp` for `SharedArrayBuffer` (not sent today; `HOSTING.md` has no such header).

Source: `waypointmu-web/cmd/wpmu-web/jsselect.go`, `waypointmu-web/jspkg/QJS-BUILD.md` ("The engine selector seam"),
`demo-js-packages/results/web.md` item 6 (notice text observed).

## The host function bridge

Values cross the Go/JavaScript boundary as **JSON text**. The prelude (`prelude()` in `lang/js/api.go`) builds
`wpmu` from the `API` table; each entry becomes one of three wrappers over two installed host functions:

| Wrapper | Host function | Behaviour |
|---|---|---|
| `sync(name)` | `__wpmu_host(name, json)` | `JSON.stringify(args)` in, JSON text out, `JSON.parse` of the result; empty string means `undefined` |
| `later(name)` | `__wpmu_async(name, json)` | Returns a numeric id at once; the prelude keeps `{resolve, reject}` in a table. Go settles it on a **later loop turn** (`Loop.Post`, never inside the call that created the promise) by calling `__wpmu_settle(id, ok, payload)` |
| `stub(name)` | none | Throws `wpmu.<name> is not implemented yet` |

Functions in arguments (also nested in objects and arrays) become `{"$cb": id}` and are held in a table in the
realm. Go fires one with `__wpmu_fire(id, jsonArgs)`; a callback that returns a promise has its rejection reported
back through the host call `cberr`, which logs `js: <pkg>: <what>: <error>` and counts it for the listener. A
callback return value is JSON-encoded.

Consequences for package authors: arguments and results must be JSON-serializable (no functions as results, no cycles,
`undefined` becomes absent, `Date` becomes a string). `api.read` returns binary files through a string of char codes
rebuilt as a `Uint8Array` in the prelude.

Related host functions: `__wpmu_now` (clock for `performance.now`), `__core_host` (the `api.*` calls of the
packaging standard, `api_core.go`), `__wpmu_start`, `__wpmu_stop`, `__wpmu_export`, `__wpmu_names`.

go-quickjs itself has a fast path for host functions of shape `func(...any) (any, error)` that skips reflection.
Measured on the fork: 100,000 host calls 64.7 ms to 8.4 ms natively, and 306 ms to 69 ms on js/wasm.

Source: `lang/js/api.go` (prelude, `install`), `lang/js/api_core.go`, `go-quickjs/FORK.md` (change log).

## Permission checks

Permissions are enforced in Go, not in the prelude. `Realm.contain(name, args)` runs before every `__wpmu_host` and
`__wpmu_async` call of a package of the packaging standard:

| Call | Required permission |
|---|---|
| `triggers.add` (line or prompt) | `lines` |
| `triggers.add` with `kind: "alias"`, `api.on("input")` | `input` |
| `api.on("line"/"prompt")` | `lines` |
| `api.send` | `send` |
| `api.on("command")` | `ui:commands` or `input` |
| `items.*` | `send`, `lines` and `input` |
| `session.capture` | `send`, `lines` |
| `session.disconnect`, `feed`, `setCharset`, `setGameType` | never for packages (`permission denied: not for packages`) |
| `fetch`, `http.request` | `net:<host>` through the permission manager (`r.check(perm.Net(host))`) |

`wants(permission)` is the "asked at first use" variant: it asks the player at the first use of `input`; until a yes,
the call fails and nothing is delivered. A refusal is a catchable JavaScript `Error`.

Source: `lang/js/api_core.go` (`contain`, `may`, `wants`, `refusal`), `lang/js/api.go:841` (fetch).

## Limits and the watchdog

Every call goes through `Realm.call`, which wraps it in a `core.Watchdog` call with the limits from
`core.ScriptLimits`:

| Limit | Default | Setting |
|---|---|---|
| Soft deadline (logged only) | 100 ms | `script_soft_deadline` |
| Hard deadline, handlers and triggers | 1 s | `script_deadline` |
| Hard deadline, commands and aliases | 5 s | `script_alias_deadline` |
| Hard deadline, package load | 5 s | `script_load_deadline` |
| Memory per package / per extension | 64 MiB / 128 MiB | `script_memory`, `script_memory_ext` |
| Breaches that disable a package | 3 in 60 s | `script_breach_max`, `script_breach_window` |
| Timers per package; minimum delay | 256; 10 ms | `MaxTimers`, `MinTimer` in `api.go` |

(Setting names are the JSON tags in `core/limits.go`.)

**Two ways to stop a runaway call:**

- Desktop and terminal: the watchdog arms `AfterFunc` timers; at the hard deadline a timer goroutine calls
  `vm.Interrupt`, which cancels the context passed to go-quickjs (it polls the context every 1024 back edges). This
  also covers a script blocked inside a host function.
- js/wasm (`runtime.GOOS == "js"`, `pollDeadline` in `engine_goqjs.go`): Go on wasm is single-threaded and not
  preemptive, so a timer goroutine **cannot run while a script spins**. Instead `Realm.call` tells the vm the hard
  deadline (`SetDeadline`), the vm wraps the operation in a `pollCtx` whose `Done()` reads the clock and closes
  itself once the deadline passed, and go-quickjs sees it at its next poll. `EndDeadline()` reports whether the engine
  stopped the call, and the realm then marks it as a hard breach, so breach counting and auto-disable work.

Measured on the web client: `while(true){}` stopped at 500.1 ms for a 500 ms limit; the demo package's command
stopped at 5098 ms, line triggers at 1036 and 1033 ms, with the third breach logging
`package disabled after 3 hard breaches within 1m0s`. The page's main thread had a maximum gap of 186 ms during the
5 s spin. Before the polled deadline existed a spinning script froze the worker for the whole wait (25 s) and was
never stopped.

A breach produces `js: <pkg>: <call>: call interrupted at its hard limit`; running out of memory produces
`js: <pkg>: <call>: out of memory (script_memory): out of memory`. Both count as hard breaches. Nested JS to Go to JS
calls share the outer call's budget (`r.depth`).

Memory: `SetMemoryLimit` is passed to go-quickjs as `WithMemoryLimit` when the runtime is created. The engine
measures its own heap (walks it from its roots once the process has allocated a quarter of the limit since the last
walk, and before buffers or padded strings that would double it). The demo `demo-memory` held 1, 17, 33 and 49 MiB
and failed at the next step in 62 ms with the 64 MiB limit.

Source: `lang/js/runtime.go:765-825` (`call`, `breach`), `lang/js/engine_goqjs.go` (`pollCtx`, `begin`),
`core/limits.go:68-80`, `core/watchdog.go`, `waypointmu-web/jspkg/QJS-TRIAL.md` (section 2), `demo-js-packages/results/web.md`
(2e, 2f), `go-quickjs/docs/known-issues.md` (KI-02).

## Bytecode cache

**There is none for go-quickjs.** The engine has no bytecode format; `Compile` checks the module's syntax and returns
`"<name>" NUL source`, and `bytecode()` reports `false`, so the on-disk cache (`lang/js/cache.go`,
`<root>/<fingerprint>/<sha256>.wpbc`) is skipped silently (no warning, no files). `Evict` still runs.

What does exist:

- A **process-wide compiled-module cache inside go-quickjs** (`modcache.go`, in the fork): key is module name,
  source and quirks; bounded to 256 entries and 64 MiB of source. `Compile` calls `PrecompileModule(name, src)` under
  the same name `RunModule` evaluates, so a first load compiles once and a later load of the same source in the same
  process skips parse and compile. Long scripts (512 bytes or more) evaluated by `Eval` share compiled code the same
  way, which is how the host prelude is compiled once per process rather than once per package.
- Measured with the cache (native): `BenchmarkLoadPackage` 5.06 ms to 0.54 ms, `BenchmarkLoadLCARS` 9.8 ms to 2.4 ms;
  on wasm `LoadPackage` 36-50 ms to 3.7 ms.

**Planned: a compiled-code serializer** (branch `waypoint-il` of the fork, not consumed by WaypointMU yet): a
versioned container with a safe decoder (`CompileModuleBytes`, `ParseCompiledModule`, `CodeStore` hook). Measured on a
86.5 KB module: native decode 0.25 ms (lazy) against 1.81 ms for a cold compile; wasm 1.25 ms against 15.4 ms. The
adapter has not been changed to use it, and the on-disk cache would then need `bytecode()` to return `true` with a
fingerprint of the serializer's format. Not verified by me; figures are from the fork's `FORK.md`.

Source: `lang/js/engine_goqjs.go` (`Compile`, `bytecode`), `ENGINE-DIFFERENCES.md`, `go-quickjs-wt-il` branch `FORK.md`
(Stages 2 and 3a), `lang/js/cache.go`.

## Loading flow

`Runtime.Load` (or `LoadFS`, which reads the package off the loop first) calls `Runtime.start`:

1. Close any previous realm of the same id.
2. `engine.newVM()`; build the `Realm`.
3. `install()`: register host functions (`__wpmu_host`, `__wpmu_async`, `__wpmu_now`, the gnext and core hosts), set
   `__wpmu_std` for a package of the standard, then `vm.Eval(prelude())`. The prelude builds `wpmu`, `gnext`, timers,
   `console`, `structuredClone`, `localStorage`, URL and text APIs, cairn's host side and the core `api`.
4. `vm.SetMemoryLimit(limit)`: the runtime is made now and the queued setup replays.
5. `vm.Loader(normalize, loadModule)` sets how imports resolve.
6. Inside one `call(callLoad, ...)` (5 s load deadline): load declared libraries; `vm.Compile(src, entry)` (= syntax
   check plus `PrecompileModule`); `vm.RunModule(bc)` evaluates the module and its imports; then
   `vm.Call("__wpmu_start", ctx)`.
7. `__wpmu_start` freezes `gnext.package`/`world`, finds the entry's `start`, and calls it with `api` (a package of the
   standard) or `gnext` (otherwise). If `start` returns a promise, a rejection is logged with `wpmu.log.error`.
8. `startLifecycle()` fires `install` or `upgrade` (if the stored last-run version differs) and `enable`.

The entry's exports are found by `entryTail`, a line appended to the source that reads `start` and `stop` by name from
the module's own scope. When the entry has an `export {...}` or `export *` list, `rootSource` instead loads a small
wrapper module that imports the entry's namespace (`reExportRoot`, specifier `wpmu:entry`).

`Close` calls `stop(reason)` if exported, then removes the package's timers, triggers, subscriptions and trees, and
closes the vm.

Source: `lang/js/runtime.go:540-620` (`start`), `:424-460` (`entryTail`, `rootSource`), `api.go` (`install`, prelude).

## Job and promise ordering

go-quickjs's Promise jobs run only when the host asks: `vm.Jobs()` (`RunJobsContext`). `Realm.call` runs the handler
function, then `vm.Jobs()`, inside the same watchdog call. So **every microtask queued by a handler runs before the call
returns**, and before any host callback is delivered. Host callbacks (timers, `wpmu.sleep`, store, fetch) settle on
later loop turns, each through its own `call`.

Verified order from `demo-async` (all four clients): `sync-start | async-fn-body | sync-end | promise-then |
queueMicrotask | after-await | <store results> | timer-10ms | sleep-50ms`. Microtasks come before every host
callback; `timer-10ms` before `sleep-50ms`.

Async functions are the engine's own: an `await` inside a handler suspends the function and returns a promise to the
binding, which logs a rejection (`cberr`) but does not wait for it. A handler that runs past an `await` continues in a
**new** call with its own deadline. Total time of an async handler is therefore not bounded by one hard deadline;
each synchronous slice is.

An unhandled error thrown synchronously in a handler is logged as `js: <pkg>: <call>: <error>` and, for a listener
registered through the core API, counted against the listener. Unhandled rejections not from a handler: not verified.

Source: `lang/js/runtime.go:795-805`, `api.go` (`__wpmu_fire`, `cberr`), `demo-js-packages/packages/demo-async/README.md`.

## Per-platform differences

| | Desktop, terminal | Web (js/wasm) |
|---|---|---|
| Build | `go build`; no cgo | `GOOS=js GOARCH=wasm`, tag `wpmu_nodb`, Intl flag `gointl_zstd_slim`, `GOWASM=satconv,signext` (no measurable effect) |
| Engine thread | The loop | A Web Worker; `Options.Engine` may replace the engine |
| Runaway stop | Watchdog timer goroutine | Polled deadline context (`runtime.GOOS == "js"`) |
| JIT | Compiled in only with `-tags quickjs_jit`, and turned on only by that tag; **off in releases** | None: no JIT on wasm (`engine_goqjs_jit.go` has `!js`) |
| Speed relative to native | 1x | About 7-11x slower for most workloads on an idle machine, 27-33x for the trigger benchmark; the trial's first measurement said 11-27x |
| Locale data | Full | Slim: `DisplayNames` lacks names |
| Package storage | Provided by the client | Not wired when the first web verification ran (`kv`, `db`, `localStorage` said "storage is not available"); not verified whether this has changed |
| Binary or `.wasm` size | `lang/js` adds about 2.8 MB to a Go binary compared with the old engine (19.68 MB versus 16.91 MB, stripped) | `engine.wasm` is 51.4 MB raw, 14.2 MB gzip, 12.0 MB brotli with `zstd_slim` (31.9 MB raw without JS) |
| Time to first package | Package load about 15 ms (LoadLCARS, cold) | 9 packages ready 1985 ms after navigation, including the 51 MB wasm instantiate and login |

### Why the JIT is off

go-quickjs's JIT compiles hot functions to native code on `linux/amd64`, `windows/amd64`, `darwin/arm64` and
`linux/arm64`. It needs both the `quickjs_jit` build tag and `quickjs.WithJIT()`. WaypointMU's workloads are short and
cold (a trigger handler runs for microseconds), where compilation costs more than it saves. Measured on darwin/arm64
(M-series), JIT off versus on:

| Workload | JIT off | JIT on |
|---|---|---|
| `BenchmarkLoadLCARS` (new vm, prelude, cairn, parse, run) | 14.9 ms | 26.1 ms |
| `BenchmarkTriggerLine` (real Realm host path) | 13.9 us | 24.4 us |
| fib27 | 16 ms | 7 ms |
| loop5m | 44 ms | 16 ms |
| strings | 19 ms | 16 ms |
| regex | 3 ms | 2 ms |
| json | 44 ms | 42 ms |
| arrays | 91 ms | 97 ms |
| closures | 16 ms | 10 ms |
| triggers | 20 ms | 18 ms |
| 100k host calls | 23 ms | 24 ms |

The JIT helps pure compute only. The decision (owner, 2026-12-15) is to leave it off; measure with and without before
turning it on for a release. The JIT was not built or run in the Studio verification (`quickjs_jit` not verified there).

Source: `lang/js/engine_goqjs_jit.go`, `engine_goqjs_opts.go`, `ENGINE-DIFFERENCES.md` ("Measurements"),
`waypointmu-web/jspkg/QJS-BUILD.md`, `QJS-TRIAL.md`, `demo-js-packages/results/web.md`.

## Benchmarks

Medians on an Apple M4 unless noted; the machine was often loaded, so single numbers move 10-30%; trust allocation
counts and large effects.

**Native engine (fork), before and after the host-call fast path** (`go-quickjs/FORK.md`, `waypoint/bench/results`):

| | Before | After |
|---|---|---|
| 100k host calls | 64.7 ms, 1.0M allocs | 8.4 ms, 0.3M allocs |
| Trigger fire (Go to JS to Go) | 1125 ns, 16 allocs | 616 ns, 8 allocs |
| `BenchmarkTriggerLine` (WaypointMU core) | 13.4 us | 12.7 us |
| Runtime creation | 0.15-0.2 ms, 2118 allocs | 1288 allocs after stage 2 |
| Go to JS call | 270 ns, 3 allocs | |

**Go-quickjs against the old engine (modernc QuickJS), same host code**: `BenchmarkLoadLCARS` 14.9 ms against 24.5 ms;
`BenchmarkTriggerLine` 13.9 us against 18.7 us; go-quickjs allocates more per load (8.3 MB against 0.7 MB) on the Go
heap.

**Native against wasm** (`cmd/qjstrial`, headless Chrome, best of 3, ms; wasm = the zstd_slim build on an idle
machine):

| | wasm | native | ratio |
|---|---|---|---|
| fib27 | 151 | 16 | 9.4x |
| loop5m | 401 | 44 | 9.1x |
| strings | 184 | 19 | 9.7x |
| regex | 19 | 3 | 6.3x |
| json | 303 | 43 | 7.0x |
| arrays | 763 | 92 | 8.3x |
| closures | 180 | 17 | 10.6x |
| triggers | 724 | 22 | 33x |

An earlier run on a loaded machine gave 11-27x. In-script regex in the demo package was 6x slower in the web client
(616 ms against about 100 ms natively).

**GC guidance** (`GOMEMLIMIT` 1 GiB): `GOGC` 200-400 saves 5-7% of load time compared with the default 100 (load
allocates about 5 MB cold).

Studio's harness (`internal/jsengine`) compared go-quickjs with goja at the interpreter, no JIT: function calls
5.44 ms against 26.8 ms; objects and arrays 5.07 against 49.2; strings and regexp 4.58 against 10.2; JSON 2.98 against
12.2; startup 526 us against 2.6 us; small calls from Go 1.30 ms against 0.49 ms (goja wins the last two).

The raw files are under `go-quickjs/waypoint/bench/results` (`00-baseline-*`, `10-after-hostcall-*`); a run is `sh
waypoint/bench/run.sh native|wasm|core` from the fork (see `waypoint/bench/README.md`). I did not rerun the benchmarks:
the disk was full when I tried to build.

## Running the tests

In the core repository (use `GOWORK=off` so the module's own `go.mod`, with its `replace`, decides):

```
GOWORK=off go test ./lang/js/ -count=1            # the binding, all of lang/js
GOWORK=off go vet ./lang/js/
GOWORK=off go test ./lang/js/ -run TestAPIShapeGolden   # the API golden file
GOWORK=off go test ./lang/js/ -run TestUI -update       # rewrite the UI worked-example expectations
GOWORK=off go build -tags wpmu_nojs ./...         # the build without a JavaScript engine
```

`go test -tags wpmu_nojs ./lang/js/` does not build (the tests need an engine). `GOOS=js GOARCH=wasm go build ./lang/js/`
fails in the core module on its own (the store pulls in modernc SQLite) and is built through the web client
(`GOOS=js GOARCH=wasm go build -tags wpmu_nodb ./cmd/wpmu-web`).

Package-level checks without a game: the demo repository's `sh scripts/check-engine.sh` (see
[writing a package](../writing/javascript-packages.md#testing-without-a-game)).

I could not run `go test ./lang/js/` while writing: the build failed with "no space left on device" at link time.
Not verified in this worktree.

### The engine's conformance suite (test262)

The suite is not vendored. Point the runner at a test262 checkout, ideally at the commit the numbers were taken at:

```
git clone https://github.com/tc39/test262 <dir>
git -C <dir> checkout e4fbf57745c6aae3d1f12f181ecef78b1665d812
cd <go-quickjs checkout>
TEST262_DIR=<dir> go test ./conformance -timeout 120m
```

Flags: `-conformance.dir=language/expressions` (one area), `-conformance.report=<file>` (write every failure),
`-conformance.timeout=2s`, `-conformance.workers=4`, `-conformance.force-feature=proposal`. By default it runs
`language`, `built-ins`, `intl402` and `annexB`; a test tagged with an unimplemented feature is skipped. The runner uses all
cores, so a run takes minutes rather than hours. Results: [the compatibility page](../compat/javascript.md#conformance).

Source: `go-quickjs/docs/status.md` ("Conformance"), `lang/js/ENGINE-DIFFERENCES.md`.

## How the fork is consumed

WaypointMU uses a public fork, `github.com/itsnotyoutoday/go-quickjs` (branch `waypoint`, MIT), which keeps the module
path `github.com/go-quickjs/go-quickjs`. Imports are therefore unchanged, and each program's `go.mod` has

```
require github.com/go-quickjs/go-quickjs v0.48.0
replace github.com/go-quickjs/go-quickjs => github.com/itsnotyoutoday/go-quickjs v0.0.0-<time>-<commit>
```

The workspace `go.work` carries the same replace. `update-qjs-fork.sh [branch-or-commit]` (default `waypoint`)
resolves the pseudo-version, edits every `go.mod` and `go.work`, tidies where it can and builds; it commits and pushes
nothing. The fork's own changes are tuning for WaypointMU's workloads (host-call fast path, shape slabs, the process-wide
module cache); the engine's behaviour is upstream's.

**Release caveat.** `replace` is not honoured everywhere:

- `go install path@version` refuses a module whose `go.mod` has `replace` directives, so a `wpmu` carrying the replace
  cannot be installed with `go install`; release binaries built from a checkout or in CI are fine.
- A library's `replace` is ignored by its importers: a program that imports the core as a library gets upstream
  go-quickjs v0.48.0, not the fork, unless it has its own `replace`.
- Fix before publishing: rename the fork's module path to `github.com/itsnotyoutoday/go-quickjs` (and update imports
  in every repository), or vendor with `go mod vendor`.

Source: `go.mod:7,40`, `update-qjs-fork.sh`, `plans/go-quickjs-fork.md`, `go-quickjs/FORK.md`.

## Recent/upcoming changes

- Package-host fixes in the main checkout (uncommitted when written): async rejection logging (this worktree already
  logs an async handler's rejection via `cberr`, commit `7081876`), auto-disable state, and denial message texts. The
  verification reports list what they address: an async command failure printed nothing in the terminal client; after
  auto-disable `/package list` still said `running`; denial texts differ by call.
- A standard-names layer (`self`, `DOMException`, `Event`/`EventTarget`, `AbortController`/`AbortSignal`, `crypto`,
  `Blob`/`File`/`FormData`, `navigator`) in `waypointmu-stdapi`, commit `326ed4b` (adds `api_stdnames.go` and
  `api_stdnames_prelude.go`, raises `core.APIVersion`).
- Fork stage 3 (branches `waypoint-il`, `waypoint-pool`, `waypoint-stage3`): compiled-code serializer and cold-load
  allocation reductions. Not consumed yet. The pinned fork commit has stage 2 (module cache, shape slabs, typed host
  fast paths).
- `lang/js/README.md` is partly out of date: its bytecode-cache paragraph describes the modernc engine (go-quickjs
  has no bytecode), and its entry-module paragraph predates `reExportRoot`.
- `ENGINE-DIFFERENCES.md` says "go-quickjs v0.48.0"; the module in use is the fork at the pseudo-version in `go.mod`.
