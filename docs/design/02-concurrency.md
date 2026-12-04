# WaypointMU concurrency model

Status: approved 2026-12-02

> Amended by [24-execution-contexts.md](24-execution-contexts.md) (approved 2026-12-03): the main
> loop becomes the browser process and runs no script code; TF, each global extension and each
> world's packages run in execution contexts with their own loop (own goroutine from its phase P3),
> talking by messages, with bounded one-way waiting. The rules below hold inside every loop.

## One engine loop owns everything scripts can see

gtf's actor model is the better design, and the WaypointMU engine (module `waypointmu`) adopts it: one loop goroutine per process owns worlds, sessions, the TF interpreter, every Lua and QuickJS runtime, GMCP state, the widget tree and all timers. Everything else (socket readers, writers, heads, workers) talks to it only by posting. squatClientDaemon's mutexes, event bus and second script lock go away. Three weaknesses of gtf's current Runner are fixed on the way in.

```
 Socket readers   (bytes -> lines, post batches)      \
 Workers          (files, db, http, unzip)             \        +------------------------------------+        -> Socket writers (bounded queue per socket)
 Head input       (typed lines, clicks, resize)         >-----> | core.Loop                          | -----> -> Head writers   (bounded; slow head resyncs)
 Timers, watchdog (fire due, interrupt overruns)       /        | worlds, sessions, scrollback index |        -> Worker jobs     (result posted back)
                                                                | TF interp, Lua states, QuickJS     |
                                                                | triggers, GMCP, widget tree, timers|
                                                                | grants, head registry              |
                                                                | no locks inside, no I/O, never     |
                                                                | blocks                             |
                                                                +------------------------------------+
```

- **Adopt gtf's model:** one owner goroutine; others post.
- **One loop per process:** TF's interpreter is global across worlds.
- **Post never blocks:** fixes gtf's full-channel stall.
- **Async off-loop work:** fixes long blocking calls.

## Why gtf's model wins: the evidence

Both programs run the same TF interpreter, and gtfparser already requires one owner: "An Interp is not safe for concurrent use; every other goroutine talks to it through Do/Post" (`gtfparser/runner.go:8`). gopher-lua's `LState` and a QuickJS runtime have the same rule. The question is what happens around them.

| Measure | gtf (actor) | squatClientDaemon (locks + bus) |
|---|---|---|
| Who owns engine state | The Runner goroutine owns interpreter, sessions and screens; sockets, terminal, timers and the squatter only post (`gtf/docs/ARCHITECTURE.md:75`) | Three domains: TF on its own Runner (`pkg/tfengine/engine.go:117`), Lua behind its own mutex (`pkg/lua/runtime.go:35`), engine state behind mutexes |
| Locks in the engine layer | 4 small edge locks: session inbox, render, squatter queue, pack cache | 19 mutexes in `pkg/engine` (engine.mu, extMu, cmcpMu, echoMu, session.mu, bus, capture, cmcp x5, console, squatter, props, a package-global `layoutLuaMu`) plus atomics; 11 more in squatClient `internal/app` |
| Lock ordering rules | None needed | Documented order `Daemon.smu -> session.mu -> Daemon.pmu` and a separate `sendMu` just to keep echo and send in order (`docs/DAEMON.md:28`) |
| Cross-language calls | Direct calls on one goroutine | Lua calling back into its runtime from a Host method deadlocks, so `ExecInCallback` exists for the Lua->TF round trip (`pkg/lua/doc.go:17`); TF Host callbacks "must use Post" (`tfengine/engine.go`) |
| Race fixes in history | 1: a %cmcp read moved onto the client goroutine (`ae127ec`): the rule made the fix obvious | 5+: RenameSession vs onConnected (`1bdbe25`), Send vs Ended (`34266dd`), "race fixes" (`423185e`), reload races (`726c13e`), CMCP test races (`d8913f7`) |
| Ordering of a line | Total: one queue | Per lock; a line crosses TF goroutine, Lua lock and session lock in turn |
| Fit for QuickJS and more Lua | Runtimes simply live on the loop | Each new runtime adds another lock domain and another re-entry rule |

### gtf's Runner has three weaknesses, fixed in waypointmu

1. **Post can block.** The channel holds 256 items; when full, `Post` blocks its caller (`runner.go:63`). gtf works around it with a per-session inbox in front of the Runner (`internal/client/session.go:59`). waypointmu makes Post non-blocking by design and pushes back on the source instead.
2. **Do from the loop deadlocks.** Calling `Do` while on the loop waits forever. waypointmu's `Do` detects that it is already on the loop and runs inline, and takes a context with a deadline.
3. **Long work holds everyone.** `/restart` blocks the client goroutine for up to 10 s (`docs/RESTART.md:23`) and squatter requests wait up to 30 s (`docs/SWP-GTF.md:111`). waypointmu adds `core.Async`: work runs on a worker, its result is posted back.

## The model: who owns what

**One loop per process.** TF has one interpreter whose variables, macros and hooks are global across worlds, so per-world loops would need locks between them and would break TF semantics. A fixed dispatch order across TF, Lua and JS also needs one sequence. MU* traffic is small (hundreds of lines a second at worst); the expensive byte work (TLS, MCCP inflate, charset, telnet, ANSI parsing) happens on the reader goroutines before a line reaches the loop.

| Goroutine | Owns | Talks to the loop by |
|---|---|---|
| core.Loop (1) | world book, sessions and their state, scrollback index, TF interpreter, all Lua states, all QuickJS runtimes, trigger registry, GMCP state, event bus, widget trees, timer heap, grants cache, head registry | - |
| Connection reader (1 per session) | socket read side, telnet machine input, MCCP inflater, decoder, ANSI parser | posts line batches and telnet events; stops reading the socket when its inbox is over the cap (TCP backpressure) |
| Connection writer (1 per session) | socket write side | receives bytes from a bounded queue; on overflow the session is closed with a reason, never the loop blocked |
| Head writer (1 per head) | a front end's output: Wails events, terminal frames, an SWP peer | receives batches from a bounded queue; a full queue resyncs that head from the seq ring with a fresh snapshot (the local GUI head too; the game reader is never slowed), and the connection closes only after a write is blocked for 10 s. Plain SWP peers keep today's drop |
| Head reader (remote heads) | SWP input side | posts input (lines, keys, clicks, resize, caps) |
| Workers (a pool per kind: 2 for network, 2 for store and files) | nothing between jobs | run `core.Async` jobs: HTTP downloads, package unpacking and hashing, store queries over the cap, DNS and dial, log rotation |
| Watchdog (1) | call deadlines | calls the runtime's thread-safe interrupt when a script call overruns |
| Renderer (front end) | terminal drawing (wpmu) from an immutable snapshot | never reads loop state directly |

Allowed exception: diagnostic logging keeps its own non-blocking sink goroutine.

## The loop API

```go
package core

// Loop runs work on one goroutine. Every value that scripts can see is owned by it.
type Loop struct{ /* unexported */ }

// Source identifies who posted work. Work from one source runs in the order it was posted.
type Source uint32

// NewLoop starts nothing; Run does.
func NewLoop(opts LoopOptions) *Loop

type LoopOptions struct {
	Clock   Clock // RealClock by default; FakeClock in tests
	Workers int   // per-kind pools: 2 for network, 2 for store and files; a slow download never delays a query
	// MaxBatch is how many posted items run between timer checks (default 64).
	MaxBatch int
	Logger   *slog.Logger
}

// Run processes work until ctx ends or Close is called. Call it on the goroutine that becomes the loop.
func (l *Loop) Run(ctx context.Context) error

// Post queues fn and returns at once. It never blocks: the queue is unbounded,
// and sources that can flood (socket readers) are capped by their own Inbox.
// After Close, Post drops fn.
func (l *Loop) Post(src Source, fn func())

// Do runs fn on the loop and waits for it, or for ctx. Called on the loop, it runs fn inline.
func (l *Loop) Do(ctx context.Context, fn func()) error

// OnLoop reports whether the caller is the loop goroutine (set by Run, checked by tests and Do).
func (l *Loop) OnLoop() bool

// Async runs work on a worker and then posts done(result, err) back to the loop.
// work must not touch loop-owned state; done may.
func Async[T any](l *Loop, src Source, work func(ctx context.Context) (T, error), done func(T, error))

// Inbox is a bounded per-source queue that feeds the loop in batches. Put reports false
// when the inbox is over its cap: the producer (a socket reader) stops reading until Ready fires.
type Inbox[T any] struct{ /* unexported */ }
func NewInbox[T any](l *Loop, src Source, cap int, deliver func([]T)) *Inbox[T]
func (in *Inbox[T]) Put(v T) bool
func (in *Inbox[T]) Ready() <-chan struct{}

// Timers live on the loop; fn runs on the loop.
func (l *Loop) After(d time.Duration, fn func()) TimerID
func (l *Loop) Every(d time.Duration, fn func()) TimerID
func (l *Loop) Stop(id TimerID) bool

// Close stops accepting work, runs what is queued, and waits for Run to return.
func (l *Loop) Close() error
```

### Ordering guarantees

- Work from one Source runs in post order. Across sources, in arrival order.
- Each iteration: run every due timer, then up to `MaxBatch` posted items, then check timers again. Neither starves the other, and the order is reproducible under a fake clock.
- An `Every` timer that falls behind (a long step, a suspended machine) runs once and keeps its period from that run; missed ticks are never fired back to back.
- `Close` runs the queued work, releases every producer waiting on a full `Inbox`, and makes a waiting `Do` return `ErrClosed` if its work will not run, whether or not `Run` ever started.
- A session's lines are delivered in one Inbox batch; triggers see them in order, and nothing from another session interleaves inside one line's dispatch.
- Echo of a typed line and its bytes to the socket are produced in the same loop step, so their order is fixed without a `sendMu`.

## Rules everything follows

1. Loop-owned packages hold no mutexes and do no network I/O. An archtest forbids `net`, `net/http` and `os/exec` imports in `trigger`, `line`, `gmcp`, `event`, `ui`, `timer` and `lang/*`, and forbids `time.Now` (use `core.Clock`).
2. File and store calls from scripts never run on the loop. Lua's stay synchronous to the script, as Mudlet's `io`/`db:` and TF's file commands are: a files or store worker runs them while the Lua coroutine yields. JS's return promises. Reads are capped at 16 MiB. All network goes through `Async`.
3. Code off the loop never reads loop state. It gets an immutable copy (a snapshot or a batch) or posts a question.
4. No goroutine outlives its owner: Close waits for readers, writers, heads and workers; tests assert `runtime.NumGoroutine()` returns to where it started (as sCD's end-to-end tests already do).
5. A head that is gone is dropped. A slow head, including the local GUI head when its queue is full, is resynced with a snapshot instead; it is closed only after a write is blocked for 10 s, and plain SWP peers keep today's drop. The loop never waits for a head and never slows the game reader for one.

## Blocking work, resumed

```go
// A game offers a package: download and hash off the loop,
// then decide and install on it.
core.Async(l, srcPkg,
	func(ctx context.Context) (fetched, error) {
		return fetchAndHash(ctx, offer.URL, maxSize)
	},
	func(f fetched, err error) {
		if err != nil {
			ev.Raise(event.DownloadError(offer, err))
			return
		}
		pkgs.Continue(offer, f) // perm check, install, events
	})
```

A script that asks for something slow (an HTTP get, a large query) gets a callback or a promise; Mudlet's `getHTTP` already works this way (`sysGetHttpDone`), so the Lua surface stays Mudlet-shaped.

The same mechanism serves session capture (`Session.Capture`, see 03): the capture is armed on the loop, matching lines arrive through the normal reader inbox, and the result is delivered by a posted callback or a resolved promise; it never blocks the loop.

## Script calls and interruption

Every entry into a language (a trigger, alias, event handler, timer callback, package load, typed command) is one **call** with a budget: a deadline, an instruction count where the runtime has one, and the runtime's memory cap.

| Call kind | Default limit |
|---|---|
| Any TF call | no wall clock: gtfparser's own `max_iter` / `max_recur` only |
| Lua and JS trigger, event, timer and widget handlers | soft 100 ms (logged), hard 1000 ms (interrupted) |
| Lua and JS alias handlers for typed input | hard 5 s |
| Package or script load | hard 5 s |
| Memory | 64 MiB per world per runtime; a breach fails the call |

Real TF has no CPU clock and the compatibility gate forbids adding one. squatClientDaemon's Lua needed 0.5 to 10 s under load, so a 100 ms hard stop would break real packages. Every limit can be overridden per world.

### How each runtime stops

The user can also stop a running call on purpose ("Stop this script", 24 section 3.7): the
watchdog's registry of calls in flight is asked for the context's call, and its interrupt fires as
a hard overrun's would.

- **TF:** no deadline; only its own `max_iter` and `max_recur` limits, as real TF. `Interp.Interrupt` (safe from any goroutine) stays for the user's own stop.
- **Lua:** gopher-lua runs with a context whose deadline is the call's; the instruction and heap budget from `pkg/lua/budget.go` carries over.
- **QuickJS:** the runtime's interrupt handler checks the deadline; memory and stack limits are set per runtime.
- The watchdog fires the interrupt if a call overruns. Hard breaches are counted per package: three in 60 s disable that package (not the world), shown in the Security tab with Re-enable.
- An interrupted call's effects up to that point stand; the error is logged with the package and the trigger name.

## Deterministic tests

```go
clk := core.NewFakeClock(t0)
l := core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
e := waypointmu.NewForTest(t, l)

e.Feed("ss", "You are hit for 12 damage.") // as a socket reader would
l.RunUntilIdle()                           // everything queued, nothing waits
clk.Advance(5 * time.Second)               // timers due by then fire
l.Step()                                   // exactly one iteration
```

- `FakeClock` drives timers, deadlines and the watchdog.
- `InlineWorkers` runs Async jobs on the loop's next step, so a download test needs no real goroutines.
- `Step` and `RunUntilIdle` replace sleeps and polling.
- The race detector runs on every package in CI; loop-owned packages should never need it, and a race there is a rule break.
- Existing fake-clock tests in sCD's CMCP code (`fa9f96f`, `66f3cd7`) move over unchanged in spirit.

## Refactor instructions: squatClientDaemon engine code

The code moves into waypointmu as it is converted; nothing is converted in place inside squatClientDaemon, which retires.

| File today | Change | Lands in |
|---|---|---|
| `pkg/engine/engine.go` | Remove `mu`, `extMu`, `cmcpMu`, `echoMu`; the atomics (`lastKey`, `noAutoReconnect`, `showGagged`, `consoleOut`, `kechoSync`, `cmcpTrail`, pack counters) become plain fields. Public methods used by squatClient become loop calls behind `front/gui`. `timers map[*time.Timer]` becomes loop timers. | root `waypointmu`, `session` |
| `pkg/engine/session.go` | Remove `session.mu` and `userSend`; `pump()` becomes the connection reader feeding an `Inbox`; echo and send happen in one loop step (no `sendMu`). | `session` |
| `pkg/engine/bus.go` | Replace the subscriber bus with the head registry; keep its coalescing keys and bounded queues as head writer queues. | `head` |
| `pkg/tfengine/engine.go`, `lifecycle.go` | Drop its own `gtfparser.Runner`, `mu` and `closed`: the Interp is owned by the engine loop. The rule "Host callbacks must use Post" disappears; host calls are direct. | `lang/tf` |
| `pkg/engine/host_tf.go`, `tfengine/corehost.go` | Only features gtf lacks are ported (R1); the TF binding's host comes from gtf's `internal/client`. | `lang/tf` |
| `pkg/lua/runtime.go`, `budget.go` | Drop the runtime mutex and `ExecInCallback` (Lua->TF is a direct call); keep budgets, driven by the call deadline and watchdog. | `lang/lua` |
| `pkg/engine/host_lua.go`, `layoutlua.go` | The package-global `layoutLuaMu` goes; layout Lua state is per engine. | `lang/lua`, `ui` |
| `pkg/engine/cmcp.go`, `cmcp_screen.go`, `cmcp_packs.go`, `cmcp_defs.go`, `cmcp_pulse.go`, `cmcp_panes.go`, `cmcp_themes.go` | Not converted and not ported. CMCP 0.2 is handled only by the built-in `cmcp-0.2` extension (TypeScript in QuickJS, the client's first QuickJS module), which runs on the loop like any JS runtime and does its pack downloads through `wpmu.fetch` (an `Async` job). No CMCP client logic is written in Go. | deleted; `ext/cmcp-0.2` |
| `capture.go`, `mushobj*.go`, `console.go`, `gametype.go`, `input.go`, `pipeline.go` | Remove their mutexes; logic unchanged. Capture becomes the public `Session.Capture` primitive (see 03, 11); MUSH object logic moves to the object editor extension. | `session`, `line` |
| `squatter.go`, `squatter_loop.go`, `squatter_reconnect.go`, `remote.go`, `tfsquatter.go` | SWP client goroutines post into the loop; `tfsquatter.go` is deleted with tf-squatterd. | `swp`, `head` |
| `pkg/conn` | Keeps its reader and writer goroutines; replaced by gtf's `internal/net` as the base, with sCD's MNES and UTF-8 sniff ported. | `net` |

## Refactor instructions: squatClient internal/app

squatClient retires; these pieces land in the new WaypointMU Client, which replaces it (12 picks which parts are reused).

| File today | Change | Lands in |
|---|---|---|
| `service.go` | `pump(ch)` from `eng.Subscribe()` becomes the GUI head's writer goroutine. `keyMu`, `gfxMu`, `varMu`, `helperMu`, `fgMu`, `soundSeenMu` go: that state is either loop-owned (keys, vars, foreground) or head-owned (what the frontend has seen). | `front/gui` |
| `api.go`, `edit*.go`, `props.go`, `files.go` | Wails-bound methods run on Wails goroutines; each becomes `loop.Do(ctx, ...)` with a 5 s context, or `Post` when it returns nothing. Dialogs (save, open, confirm) never run inside a `Do`: they run off the loop and post their result back, because the loop must not block on a person. | `front/gui` |
| `history.go` | Its mutex goes; input history is loop-owned per session. | `session` |
| `sound.go`, `sound_recipe.go` | Mutexes go; cue decisions on the loop (`media`), playback stays in the web view. | `media`, `front/gui` |
| `layouts.go`, `dirsig.go`, `syswatch.go` | Watcher goroutines stay off-loop and post change events. | `front/gui` |
| `squatters.go` | Its mutex and goroutines move behind `swp` clients posting into the loop. | `swp` |
| `tf.go`, `tfhelper.go`, `tfmirror.go` | The real-TinyFugue mirror goroutines are deleted with tf-squatterd; `tf.go` becomes calls into `lang/tf`. | deleted / `lang/tf` |
| `diaglog.go` | Keeps its sink goroutine (allowed exception). | `front/gui` |
| `gfxbridge.go`, `gametype.go`, `nudge.go` | No locks of their own beyond Service's; follow Service. | `front/gui`, `ui` |
| `cmcp.go`, `cmcp_themes.go` | Not carried over: the WaypointMU Client gets CMCP 0.2 only through the built-in `cmcp-0.2` extension. | deleted |

## Order of the conversion

1. `core.Loop`, `Clock`, `Inbox`, `Async`, watchdog, with tests.
2. Move gtf's client (gtf becoming wpmu) onto `core.Loop` first (it is already an actor: mostly a rename plus the three fixes). TF compatibility gate must stay at its baseline.
3. `lang/tf` from gtf's `internal/client` (ruling R1), on the loop; from tfengine only the features gtf lacks.
4. `lang/lua` from pkg/lua, lock removed.
5. Sessions and connections (`net`, `session`), then the head registry replacing the bus.
6. The reused parts of squatClient's `internal/app` onto `front/gui` in the WaypointMU Client; squatClientDaemon is no longer imported.

## Decisions applied

All questions and conflict C3 are settled in `01-decisions.md`: call limits with TF exempt (C7), a full local GUI head queue resyncs with a snapshot (Q-CON2), worker pools per kind (Q-CON3), dialogs never inside `Do` (Q-CON4), and slow heads resync instead of being dropped (C3).
