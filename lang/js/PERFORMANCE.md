# lang/js host-layer performance (stage 4B)

Benchmarks (`go test ./lang/js -run x -bench . -benchtime 20000x -count 5`): `BenchmarkTriggerLine`,
`BenchmarkHandler5Calls` (a handler making five wpmu.* calls), `BenchmarkTriggers40Regex` (a line over 40
regex triggers), `BenchmarkRealmStart`, `BenchmarkLoadLCARS`. Compare runs interleaved (build the old test
binary with `go test -c`, alternate), look at allocs/op and minimums: the machine is shared.

## Hotspots before (TriggerLine, 300k iterations, pprof)

Wall time was split roughly like this (CPU profile with the setup excluded; GC and the allocator are
about a third of the samples, so the alloc profile ranks the causes):

| Rank | Where | Share | What |
|---|---|---|---|
| 1 | go-quickjs `CallContext` / `watchEngine` + `context.WithCancel` / `AfterFunc` (engine_goqjs.go `gqVM.begin`, called from `Call` and `Jobs`) | ~30% of allocs | a context, a cancel and a watcher goroutine hook per engine call, twice per event (call, then job drain) |
| 2 | runtime.go `Realm.fire` -> `json.Marshal` of the event, api.go `addTrigger` handler (`map[string]any` event) | ~20% | reflection, map, sorted keys per event |
| 3 | api.go `sync` / `decodeCall` / `args.str/any` (prelude `host(name, JSON.stringify(...))`, `JSON.parse` of results) | ~15% (about 10 allocs per wpmu.* call) | two JSON text hops per call |
| 4 | matcher.go `Matcher.Dispatch` (copy + `sort.SliceStable` per line, `Cursor.Text()` per def) and `compiled.match` (pcre `Match` for every def) | ~10%; dominant with many triggers (40 regex: 219 allocs, 13 us) | sort with reflection, regex run for lines that cannot match |
| 5 | core `Watchdog.BeginIn` and `Realm.call` bookkeeping | ~6% | per-call timers (kept: they are the limits) |
| 6 | `Realm.check` (perm.Manager.Check) | small in these benchmarks (no Perm manager); not cached | see risks |

## Changes

1. `Dispatch`: no sort when the defs are in order (the registry's usual case), required-literal prefilter
   for regex triggers (`literalPrefix`: the leading literal of a `^` pattern, else the longest literal run
   outside groups; gives up on `|`, inline flags, `\Q`), so a line that cannot match never reaches PCRE.
2. Trigger event JSON is built by hand (`jsonfast.go`), the call name is built once per trigger.
3. `gqVM.Jobs` returns at once when the engine has no job and no posted function (saves a context and
   a watcher per event).
4. Fast host path (`api_fast.go`): `line.text/gag/replace`, `perm.has`, `supports`, `events.raise`,
   `log.*` take scalar arguments as engine values through `__wpmu_fh` (the fork's `func(...any)` native),
   no JSON text each way. Calls with a function or object argument use the JSON path as before. The
   permission containment, error text and result are those of the JSON path; the golden API shape is unchanged.

## Not done (next steps)

- `Realm.check` decision cache with invalidation on grant change (needs a change hook in `perm.Manager`).
- Typed fast path for more functions (`gmcp.get`, `items.*`, `ui._raw.*`) and for `__wpmu_fire` args
  (parse once per event is still `JSON.parse`).
- One context per call instead of one per engine operation (needs a fork API for running a function and
  the job drain under one context); a combined first-byte set across all regex triggers of a world.
- RealmStart (the 64 KB prelude is parsed per realm) is bounded by the engine's compile cache; a
  bytecode snapshot of the prelude would need the fork.
