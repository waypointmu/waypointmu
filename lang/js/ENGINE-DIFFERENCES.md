# Engine swap: modernc QuickJS to go-quickjs

Default engine: `github.com/go-quickjs/go-quickjs` v0.48.0 as required in `go.mod`, replaced by our public fork `github.com/itsnotyoutoday/go-quickjs` at the pseudo-version in the `replace` line (pure Go, engine_goqjs.go).
The old modernc.org/quickjs engine was removed (owner decision, 2026-12-15);
`-tags wpmu_nojs` has no engine. `-tags quickjs_jit` turns on go-quickjs's experimental JIT
(native, not js/wasm); it is OFF by default.

## Adapter decisions

- Runtime is made lazily: go-quickjs takes its memory limit at construction, lang/js sets it after
  installing hosts and prelude. Host and Eval are queued and replayed in order at SetMemoryLimit.
  A failing replayed Eval is reported by the next real operation.
- No bytecode: Compile checks module syntax and returns "name NUL source"; the engine reports
  `bytecode() == false` and Runtimes.cache() skips the disk Cache silently (no warning, no
  files). Evict still runs. Old engine keeps the cache.
- Compile names the module "<name>": the root module must not share a name with the module an
  import resolves to (reExportRoot imports the entry by its own name; "<cairn>" is cairn itself).
  modernc compiled everything as "<eval>". runtime.go compiles the cairn import as "<cairn-import>".
- Interrupt cancels the context of the running operation (EvalModuleContext, CallContext,
  RunJobsContext). An Interrupt that arrives between two operations of one call is not remembered;
  the watchdog still reports the deadline (Watchdog.End).
- Out of memory: quickjs.ErrMemoryLimit maps to errOutOfMemory.
- Host functions are plain Go funcs; a returned error is thrown as a JS Error.
- Code generation (eval, Function) is NOT disabled: entryTail's `get` and Inspect use a direct
  eval, and the old engine allowed it, so the posture is equal. quickjs.WithoutCodeGeneration()
  is available for later hardening once those two uses are reworked.

## Differences found

- TestLoadUsesTheBytecodeCache: expected a filled cache; go-quickjs has no bytecode. Test now asserts
  the cache stays empty for an engine without bytecode (old expectation was engine specific).
- No other test needed a change. Test helpers newRig/newUIRig take testing.TB (for benchmarks).
- `go test -tags wpmu_nojs ./lang/js/` does not build (tests need an engine); same on the base.
- `GOOS=js GOARCH=wasm go build ./lang/js/` fails on the base and here alike (store imports
  modernc sqlite/libc); the web client uses ExternalEngine. The adapter itself builds for js/wasm
  (checked with a scratch module).

## Measurements (darwin/arm64, Go 1.27.4, M-series, 10 cores)

| | go-quickjs | modernc | go-quickjs JIT |
|---|---|---|---|
| BenchmarkLoadLCARS (new vm, prelude, cairn, parse, run) | 14.9 ms, 8.3 MB, 50k allocs | 24.5 ms, 0.7 MB, 2.7k allocs | 26.1 ms |
| BenchmarkTriggerLine (real Realm host path) | 13.9 us | 18.7 us | 24.4 us |
| binary importing lang/js (-s -w) | 19.68 MB | 16.91 MB | |
| same, wpmu_nojs | 15.13 MB | | |

Load is compiled from source in both (no cache in the benchmark). go-quickjs allocates on the Go
heap (more GC churn per load, nothing in a C heap). The JIT is slower on these short, cold
workloads and is left off.

Standalone suite (bench/goq, ms, best of 3), JIT off / on: fib27 16/7, loop5m 44/16, strings 19/16,
regex 3/2, json 44/42, arrays 91/97, closures 16/10, triggers 20/18, 100k host calls 23/24.
The JIT helps pure compute only.

wasm: the adapter plus go-quickjs builds for js/wasm to a 38.6 MB .wasm (-s -w) in a scratch
module (native 29.1 MB for the same probe); most of it is go-intl locale data.
