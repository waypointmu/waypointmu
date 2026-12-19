# Lua engine: implementation notes

How `lang/lua` and `lang/lua/mudlet` are built and bound to the engine. Checked against waypointmu
commit `7081876` (2026-12-15). "Not verified" marks what could not be run or read.

## 1. Shape

| Piece | Package | Role |
|---|---|---|
| `Runtime` | `lang/lua` | one gopher-lua `LState` per world; loop-owned (no mutex); scripts and packages in private environments |
| `Worlds` | `lang/lua/worlds.go` | the set of Runtimes, one per world; `Get`, `Lookup`, `Close`, `Rename`; per-world limit overrides (`SetWorldLimits`) |
| `Host` | `lang/lua/host.go` | everything a script may touch, split into `Output`, `World`, `Files`, `TF` (what `lang/tf` also satisfies); the package itself does no network or disk I/O |
| `Extension` | `lang/lua/ext.go` | how a layer builds on a Runtime: installs globals (again after each `Reload`), runs the world's scripts in its own environment (`ScriptEnver`), gets a stage for lines (`LineEdit`), typed input and events |
| Mudlet `Layer` | `lang/lua/mudlet` | the first Extension: Mudlet's API (see `docs/guide/compat/lua-mudlet.md`) |
| `luapkg` | `lang/lua/luapkg` | loads package-manager Lua packages into a plain (non-Mudlet) Runtime: what the web client and non-Mudlet worlds use |

Every method of a Runtime runs on the engine loop (`core.Loop`). A Host method may call back into
the Runtime on the same goroutine (TinyFugue's `/lua`, reached through `wpmu.tf`): that is a nested
call sharing the outer call's budget.

Source: `lang/lua/doc.go`, `README.md`, `ext.go`, `worlds.go`.

## 2. Language mapping: how a Lua call reaches the host ABI

The `wpmu` table mirrors the Go client API; Lua spells multi-word names in snake_case. A Go
`(value, error)` becomes `value` or `nil, "message"`. Calls default to the current world (the one
whose line or input is being handled).

| Lua | Goes to |
|---|---|
| `wpmu.send(text[, world])`, `wpmu.echo(text-or-spans[, world])`, `wpmu.notify`, `wpmu.world()` | `Host.Send`, `Host.Echo`, `Host.Notify`, `Host.WorldName` |
| `wpmu.trigger{match, regex, fn, gag, fg, bg, hilite, priority, world, ...}`, `wpmu.alias{...}` | rules in the Runtime (`rules.go`), run by `OnLine` / `OnInput` |
| `wpmu.on(event, fn[, priority])` | events `line prompt connect disconnect gmcp input timer gametype var` and `speech.*`. `wpmu.on("var", [pattern,] fn)` hears a TinyFugue variable change as `{name, value, old}` (a boolean, number or string; `pattern` is a name or a prefix ending in `*`); your own scripts only, not packages |
| `wpmu.timer{every, count, fn}`, `wpmu.after(s, fn)`, `wpmu.sleep(ms)` | `Host.Schedule`; minimum interval 50 ms (`MinTimerInterval`), at most 512 live timers (`MaxTimers`) |
| `wpmu.var.get/set` | the Runtime's JSON-compatible variable store; survives `Reload`; `Options.OnVar` is called on every change so the client can persist it |
| `wpmu.tf(code)` | `Host.RunTF`; refused for confined or standard-package callers |
| `wpmu.ui`, `wpmu.session`, `wpmu.items`, `wpmu.db`, `wpmu.http`, `wpmu.input`, `wpmu.settings`, `wpmu.pkg`, `wpmu.speech`, `wpmu.clipboard`, `wpmu.hints`, `wpmu.regex`, `gnext` | one table per engine package (`ui.go`, `session.go`, `items.go`, `db.go`, `http.go`, ...) |

`squat` is a deprecated alias of the same table (`env.RawSetString("squat", api)`), kept for
squatClient scripts.

Side-effecting calls (`send`, `echo`, `notify`, `tf`, `var.set`, timers, registering rules) are
suppressed and return `false` when the line being processed is a replay (`live == false`): replayed
backlog recomputes gag, highlight and spans but fires nothing.

Permissions: installed packages (the gmcpkg standard) get a `start(api)` core API (`api.on`,
`api.timer` min 50 ms, `api.log`, `api.storage`, `api.read`, `api.send`, `api.panel`) and every `wpmu`
call they make is checked against the same permissions (`send`, `lines`, `input`, `ui:commands`)
(`stdpkg.go` `r.may`, `r.refusal`).

Mudlet mode adds its functions as wrappers over the same Host and Client APIs
(`lang/lua/mudlet/inventory_data.go` lists, for each Mudlet function, the Client API call it maps
to). `getMudletHomeDir()` is `/profile`, the world's vfs folder.

Source: `lang/lua/api.go`, `rules.go`, `timers.go`, `vars.go`, `stdpkg.go`, `host.go`.

## 3. Sandbox and realms

- **Realm = environment.** A script or package gets its own environment table (`scriptEnv`): cloned
  `string`, `table`, `math`, `coroutine`, `os` (time functions only), the safe base functions, its own
  `wpmu`. `Unload` removes the environment, rules, timers, windows, menus, watches, Mudlet items
  (`OwnerUnloader`).
- **Native packages** share nothing except events and the store. **Mudlet mode** shares one global
  table per world; each package gets a thin proxy environment that records its owner, found from the
  calling function's environment, so uninstall removes exactly what the package registered.
- **World = isolation unit.** A world's state never holds another world's tables.
- **Removed**: `io`, `debug`, `package`, `dofile`, `loadfile`, `getfenv`, `setfenv`, `module`,
  `newproxy`, binary chunks, `string.dump`; `require` resolves only a package's own files and its
  declared libraries (`SetModules`).
- Full list of what a script sees: `docs/guide/compat/lua-mudlet.md`, section 1.

Source: `lang/lua/sandbox.go`, `runtime.go` (`Unload`), `docs/design/07-lua-mudlet.md` section 1.

## 4. Limits and the runaway watchdog

Every call into Lua is one coroutine run by `Runtime.start`/`call` under a fresh `budget`.

| Limit | Default | Mechanism |
|---|---|---|
| Instructions per call | 50,000,000 (`ScriptLimits.LuaMaxInstructions`, JSON `lua_max_instructions`; minimum 100,000) | `budget` is a `context.Context` handed to gopher-lua with `SetContext`; the VM calls `Done()` once per executed instruction, so `Done()` is the counter. Over the limit the call fails with `ErrBudget`. No timer is involved |
| Heap growth per call | 64 MiB (`script_memory`; 128 MiB for extensions) | every 4096 instructions (`heapCheckMask`), and every 10 ms through a flag set by a timer, the process heap is sampled with `runtime/metrics`. Over the cap the raw heap is confirmed with a `runtime.GC()` and only live growth counts. Trips `ErrMemory`. A per-call heuristic: gopher-lua cannot account memory per state; a call may overshoot by about a quarter of the limit |
| Wall clock, handler (trigger, timer, event, widget) | soft 100 ms (logged), hard 1 s (interrupted) | `core.Watchdog`: its timers call `budget.trip` from another goroutine on a hard overrun; also covers coroutine children |
| Wall clock, alias and console | 5 s | same |
| Wall clock, script load | 5 s | same; a failed package install rolls back |
| Repeated hard breaches | 3 in 60 s (`script_breach_max`, `script_breach_window`) | the package (Mudlet mode: the world's Mudlet scripts) is disabled with a notice until reload |
| Call depth, value stack, string rep | 200, 65,536 slots, 4 MiB | `Options.CallStackSize`, `RegistryMaxSize`, `MaxStringRep` |
| Timers | 50 ms minimum, 512 live | `MinTimerInterval`, `MaxTimers` |
| Mudlet windows / nodes / UI changes | 1000 / 5000 / 20,000 per s | `core.ScriptLimits` (`/set`, `/worldset`) |

A limit stop ends the call, is reported through `Host.Log`, and leaves the runtime usable. A single
Go builtin that never returns to the VM (a pathological pattern match, a huge `string.format`
width) is not interruptible: the counter only ticks in Lua code; wall-clock expiry then marks the
call failed afterwards.

Measured by tests run for this page (desktop, `go test`): `TestRunawayLoopAborts` (0.32 s),
`TestBudgetErrorKinds`, `TestStringDoublingIsStoppedForMemory`, `TestGarbageDoesNotTripHeapLimit`,
`TestSleepResumeHasItsOwnBudget` all pass.

### Web build (js/wasm)

`docs/design/web-js-packages.md` records a test that a 100 ms `time.AfterFunc` had not fired after
2 s of a non-yielding loop on js/wasm, and that `core.Watchdog` works that way. For Lua this means:

- The **wall-clock** limits (soft/hard deadlines) cannot be relied on inside a busy loop in a browser
  engine.
- The **instruction counter and the heap sampler are in the VM loop, not on timers** (`budget.Done`
  above), so a runaway Lua loop is still stopped at 50 M instructions and the heap is checked every
  4096 instructions. Read from code; **not verified by running a Lua loop on js/wasm** (no wasm test
  runner was used here).
- The heap sampler's 10 ms re-check is timer-driven and has the same limitation; the 4096-instruction
  check does not.
- The web build has no `luasql` (no sqlite port; `wpmu.db.open` answers nil and "databases are not
  available in this client") and no Mudlet layer: web Lua is native Lua, loaded through `luapkg`.

Source: `lang/lua/budget.go`, `host.go`, `db_wasm.go`, `core/limits.go`, `core/watchdog.go`,
`docs/design/web-js-packages.md`, `docs/design/15-web.md`, `docs/design/31-web-client.md`.

## 5. Event dispatch order

Lines from the game: the engine's fixed order is TinyFugue, then Lua, then JavaScript
(`trigger.Registry`). Lua's stage is `Matcher` (decision C14). Inside Lua:

1. `OnLine` snapshots the rules: every trigger plus `line` handlers (and `prompt` handlers for prompt lines), sorted by priority (higher first), then registration order (`ruleBefore`).
2. Each runs in turn; a gag does not stop later rules; a rule ends processing only by returning `{stop=true}`.
3. Then, when the Runtime has Extensions and the line is live, `extLine` runs: in Mudlet mode that is the Mudlet trigger pass (permanent tree, then temp items, `matches`, `multimatches`, `line`).
4. A TF stage's gag is seen as `line.gagged`; Lua's own gag and changed spans act on the shared cursor.

Typed input: at the send boundary (`Registry.AtSend`) Lua aliases and `input` handlers run through
`OnInput`; a handled line is consumed. `/` lines never reach them. In Mudlet mode every matching
alias fires and the line is consumed; commands pass `sysDataSendRequest` and the command separator
(`;;` by default).

Other events go through `FireEvent`/`FireEventFor(world, name, payload, live)`. Timers run on the
loop through `Host.Schedule`; a timer firing is guarded by a generation counter, so it is dropped
after `Reload`.

Source: `lang/lua/pipeline.go`, `rules.go`, `timers.go`, `lang/lua/README.md`,
`docs/design/14-mudlet-functions.md` "Phase 1 behaviour".

## 6. Mudlet events and the engine's events

The engine's native names are `line prompt connect disconnect gmcp input timer gametype` (and
`speech.*`); the `event` package (`event/doc.go`) is described as the catalogue "including
Mudlet-compatible `sys*` events" but contains only its package comment at this commit, so the
mapping lives in the Mudlet layer:

| Engine fact | Mudlet event |
|---|---|
| connect / disconnect | `sysConnectionEvent` / `sysDisconnectionEvent` |
| first GMCP message of a connection | `sysProtocolEnabled("GMCP")` |
| each GMCP message | `gmcp.<A>`, `gmcp.<A>.<B>`, ... with the full key as argument |
| package install / uninstall | `sysInstall`, `sysInstallPackage`, `sysUninstall`, `sysUninstallPackage` |
| layer start, and later package load | `sysLoadEvent` |
| outgoing command | `sysDataSendRequest` |
| `fetch.Gate` results | `sys<Verb>HttpDone` / `HttpError`, `sysDownload*` |
| window model changes | `sysWindowResizeEvent`, `sysUserWindowResizeEvent`, ... |

Mudlet's Lua `Other.lua` keeps the handler lists; the C-level `raiseEvent` calls the functions
registered with the C-level `registerAnonymousEventHandler` (registered for `"*"` as
`dispatchEventToFunctions`). Handlers registered by a package run as that package and are removed
with it.

Source: `lang/lua/mudlet/events.go`, `docs/design/14-mudlet-functions.md`.

## 7. Persistence

| State | Kept where | Survives |
|---|---|---|
| `wpmu.var` | Runtime store; `OnVar` lets the client persist it | `Reload`, restart if the client persists |
| Native Lua globals, rules, timers | Lua state | not `Reload` (scripts re-run) |
| Mudlet permanent items | `pkg/itemtree`, saved as a Mudlet profile document two seconds after a change and read back at world start | restart |
| Mudlet package list | `<data>/packages/<world>/index.json`, outside the world's Mudlet folder | restart |
| Mudlet databases | per-path SQLite files; a package's `Database_<name>.db` lives under `<world's Mudlet area>/.databases/<package>/` | restart, package reinstall |
| `getConfig`/`setConfig` | world settings (`scriptvar_mudlet_<key>`) | restart |
| Stopwatch persistence | session only | |
| Package storage (`api.storage`) | the package's key-value store (gmcpkg) | restart; nil store: nothing kept and it says so |
| Globals a Mudlet package wrote | shared world table | uninstall (they stay, as in Mudlet); lost on restart unless saved by the package |

Source: `lang/lua/vars.go`, `host.go`, `stdpkg.go`, `docs/design/14-mudlet-functions.md`.

## 8. Per-platform differences

| | Desktop client, wpmu (terminal), headless | Web |
|---|---|---|
| Lua | native and Mudlet mode | native only (single-game web build links no Lua: owner ruling, `docs/design/15-web.md`; the full web client runs plain Lua, `31-web-client.md`) |
| `wpmu.db`, `luasql` | SQLite (`store`) | not available (no sqlite port) |
| Wall-clock watchdog | works | not reliable in a busy loop (see section 4) |
| HTTP | `fetch.Gate` with `net/http` | browser `fetch` through `syscall/js` |
| Widgets | WaypointMU Client draws the widget model; wpmu draws to terminal cells | DOM |
| Keys | wpmu offers F1-F12 and Alt+letter always, other keys only when no TF `/bind` uses them | browser |

`GOOS=js GOARCH=wasm go build` and `go vet` are in `make wasmcheck` for `lang/lua` and
`lang/lua/mudlet` (`docs/design/15-web.md`); not re-run here.

## 9. Performance

The repository's only Lua benchmark is `BenchmarkEventContext` (`lang/lua/context_test.go`): one
`connect` event delivered to one Lua handler, with and without a world context. Run for this page
(Apple M4, `go test ./lang/lua -run x -bench . -benchtime 300ms`):

| Case | ns/op | B/op | allocs/op |
|---|---|---|---|
| no context | 1062 | 568 | 7 |
| with context | 1178 | 568 | 7 |

No trigger-throughput, startup or Mudlet-layer benchmark exists. `docs/design/14-mudlet-functions.md`
reports that Geyser UI start-up makes thousands of window changes in one call (hence
`mudlet_ui_rate` 20,000 per second) and that Mudlet's UIs use 3 to 39 windows each; no timings.

## 10. Tests and how to run them

Use `GOWORK=off` for every `go` command. If the default build cache is short of space, set `GOCACHE`
to a private directory.

| Suite | Command | Notes |
|---|---|---|
| Native Lua (42 test files in `lang/lua`) | `GOWORK=off go test ./lang/lua` | sandbox, runaway and heap limits, coroutines, rules, timers, items, UI, packages, GMCP+ |
| Example scripts | `GOWORK=off go test ./lang/lua -run TestExampleScripts -v` | loads `lang/lua/testdata/*.lua` (autoheal, highlight, gagspam, alias, timer, tf) against a fake host |
| Mudlet layer (32 test files + the specs) | `GOWORK=off go test ./lang/lua/mudlet` | includes Mudlet's own 5.1.2 specs; reported at about 3 minutes |
| Specs only | `go test ./lang/lua/mudlet -run TestSpecs -v` | `MUDLET_SPECS=UI,Geyser*` selects files; `MUDLET_SPEC_TIMEOUT=5s` per step (default 30 s); results compared with `testdata/spec-results.txt`, any change fails until reviewed and re-recorded with `-update` |
| Inventory vs doc | `go test ./lang/lua/mudlet -run TestInventoryDoc` | `-update` rewrites the table in doc 14 |
| Benchmark | `go test ./lang/lua -run x -bench .` | one benchmark |

Run for this page: `TestExampleScripts`, `TestRunawayLoopAborts`, `TestBudgetErrorKinds`,
`TestStringDoublingIsStoppedForMemory`, `TestGarbageDoesNotTripHeapLimit`, `TestSleepResume*`, and in
the Mudlet layer `TestTriggerRestylesLine`, `TestRegexTriggerMatchesAndGag`, `TestEchoInsideTrigger`,
`TestAliases`, `TestTimers`, `TestGMCP`: all passed. Full-package runs: `go test ./lang/lua/mudlet -count=1` passed in 224 s (3 min 46 s wall including build) on an Apple M4 on 2026-12-15, which includes the spec harness against the recorded `spec-results.txt`.

## Changes since this page was first written

- `.wpk` is retired for `.mudcpk` (gmcpkg); `rec.Std` (standard packages) is the install route (`pkg/mpkg`).
- The `breached` state and `/package -e` revival were added for JavaScript packages (`StdHost.Breached` in `pkg/mpkg/std_run.go`); `lang/lua` does not reference `Breached`, so a Lua package of the standard is not marked this way (grep, not traced further). Denial wording, commands needing `input` and the duplicate-command warning were changed in `lang/js`; the Lua side was not re-checked.
- Still open (`lang/lua/README.md` "still to build"): memory per world (the `script_memory` 64 MiB ceiling is per call), blocking work through `core.Async`, client extensions in Lua with their own state (not verified). `docs/design/web-js-packages.md` proposes an interpreter-loop check for the web; the Lua instruction counter already is one.
