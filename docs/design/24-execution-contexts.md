# 24. Execution contexts and the debug protocol

Status: design approved by the owner 2026-12-03 (it replaces the design study "World lanes",
formerly `24-world-lanes.md`). It amends 02-concurrency.md ("One loop per process"), 16 section
5.2 ("All three languages run on the engine loop") and 17-devtools.md (phases 4 and 5). P1 is
built; P2's engine side is built (section 6.1, as built); P3 follows.

**The model, as in a web browser.** The engine's main loop becomes the *browser process*: it runs
**no script code**. It owns the sessions (sockets, telnet, MCCP, MXP and ANSI decoding, GMCP and
CMCP state), routing, the window manager and displays, the heads, settings, grants and the package
manager. Every script runs in an **execution context**, each with its own goroutine and loop,
talking to the main loop and to each other only by messages, like a renderer or a worker:

- **the TF context**: the one global TF interpreter (TF is global by nature: one macro table, one
  set of variables, hooks that see every world);
- **one context per global extension** (Lua or JS, user trust or extension trust), and one for the
  user's own global scripts (`~/.wpmu/lua`, `~/.wpmu/js`);
- **one world context per world**: that world's packages, its Lua state and JS realms together
  (they share UI objects synchronously, 16 section 2.15), its trigger Registry, timers, item trees
  and stores. This is the "lane" of the study, minus the session, which stays with the main loop.

Debugging follows the browser too: a **WaypointMU debug protocol**, shaped like Chrome's DevTools
Protocol, lists the contexts and their scripts, sets breakpoints and logpoints, pauses, steps,
inspects and evaluates. Pausing a context blocks only that context's goroutine; everything else
runs on. DevTools in both clients becomes a client of the protocol, in process or over ext.head.

Short version:

- Main runs no script. Contexts own scripts; each has one goroutine (from P3) and one inbox.
- Line order stays decision C14: TF, then world Lua, then world JS, with gags, substitutions and
  hilites exactly as today; main sequences each world's lines (section 2.1).
- Waiting goes one way and is bounded: main never waits on a context; a context may wait, with a
  deadline, only on a context of a higher rank (TF, then global extensions, then worlds); a world
  context never waits (section 2.4).
- A crashed or hung context is restarted without the client (section 2.7).
- The debug protocol (section 3) is transport-agnostic: in process for local DevTools, the GUI's
  DevTools socket, and ext.head feature `devtools` for a host's worlds.
- Interpreter hooks (section 4): a line/call/return hook in our gopher-lua fork, a
  statement/command hook in gtfparser, and source instrumentation for QuickJS.
- Phases (section 6): P1 the protocol, hooks, remote DevTools, stop-script and tracing on today's
  single loop; P2 every engine-script call through context boundaries on one goroutine; P3
  contexts on their own goroutines, one kind at a time.

---

## 1. The model

### 1.1 Picture

```
           heads: wpmu terminal, WaypointMU Client, SWP peers (remote DevTools rides ext.head)
                    ^ frames, patches, devtools events        | keys, lines, clicks, devtools requests
 +------------------|------------------------------------------v--------------------------------+
 | MAIN LOOP, the browser process (core.Loop "main"): runs no script code                         |
 |  sessions: telnet, MCCP, MXP, ANSI -> cells, prompt, GMCP tree, CMCP core (09)                  |
 |  routing and the line sequencer (2.1); world book, foreground, activity                         |
 |  screens, display order, scrollback (bufstore), heads and fan-out, window manager (19)          |
 |  settings, grants (perm), package manager, the debug router (3.6), devtools.Hub rings          |
 |  MIRRORS: a frozen ContextState per context (published by the context)                         |
 +--------^------------------------------^-----------------------------------^-------------------+
   post   | Line, Send, Query(deadline)  | post: verdicts, UI patches,       | debug messages
          v                              v       requests with reply ids     v
 +-------------------+   +-------------------------+   +-------------------------------------+
 | TF CONTEXT        |   | EXTENSION CONTEXT  x N  |   | WORLD CONTEXT "Achaea"   x one/world |
 |  gtfparser.Interp |   |  one Lua state or JS    |   |  world Lua state (Mudlet layer,     |
 |  lang/tf Host     |   |  realm; its Registry,   |   |   mudlet-lua, cairn), world JS       |
 |  /repeat timers   |   |  timers, store          |   |   realms (CMCP 0.3, 0.2 packs)       |
 |  debugger pump    |   |  debugger pump          |   |  Registry, timers, items, stores,    |
 +-------------------+   +-------------------------+   |  the world's UI subtree; debug pump  |
                                                        +-------------------------------------+
   rank 0                   rank 1 (user scripts too)     rank 2: never waits on anyone
```

Workers (`core.Async`) and the watchdog stay process-wide; an Async job's result is posted back to
the loop that started it. Socket reader and writer goroutines are unchanged and talk to main.

### 1.2 Scopes (kept from the study)

| | **Global** | **World-scoped** |
|---|---|---|
| Runs in | the TF context (all TF), an extension context (global Lua/JS extensions; the user's global scripts) | that world's world context |
| What | `~/.wpmurc`, tf-lib, cairn-tf; global extensions; `~/.wpmu/lua`, `~/.wpmu/js` | Mudlet `.mpackage`s installed in a world; game-delivered packages (CMCP 0.3 `.wpk`, 0.2 packs); user packages installed for one world; the world's script folder; the built-in `cmcp-0.2` extension (one realm per world) |
| Reaches | every world, by messages through main (posts, the line pipeline, mirrors, bounded queries) | its own world only; anything else is a request to main, checked against its grants |

Scope is not trust: game packages stay in the strict sandbox wherever they run. A `.wpk`
`manifest.json` gains `"scope": "global" | "world"`; defaults as the study proposed (game
packages are always `world`, a game package declaring `global` is refused; extensions default to
`global`, may declare `world` for one copy per world); `pkg/mpkg Record` gains `scope`.

### 1.3 What moves, mapped onto today's code

| Today | Where | With contexts |
|---|---|---|
| `core.Loop` | `core/loop.go` | unchanged type: main's loop, and one per context (P3). New `core.Context` (a loop, an inbox, an id, a rank, a `MainPort`) and main's `ContextHandle` |
| `core.Watchdog` | `core/watchdog.go` (mutex-guarded) | one per process; each `Call` records its context; `Watchdog.Running(ctx)` and `Call.Stop` serve "stop this script" (3.7) |
| `session.Session`, `gmcp.State`, CMCP core | `session/`, `gmcp/`, wpmu `cmcp.go` | **stay on main** (the browser owns the network). World contexts read the GMCP tree and prompt through the frozen `WorldState` attached to each line and published on change |
| `gtfparser.Interp`, `lang/tf.Host` | wpmu `client.go` | **TF context**. TF's `Host` callbacks (send, echo, world records, screens) become posts to main, except reads, which use mirrors (2.3) |
| `lua.Worlds.m[""]`, `js.Runtimes` global realm, global extensions | `lang/lua/worlds.go`, `lang/js/runtime.go`, wpmu `exts` | one **extension context** each (the user's own global scripts share one) |
| `lua.Worlds.m[world]`, `luaStage.mudlet`, `js.Runtimes.worlds[world]`, `jsStage.*[world]`, `js.Stores` per world, items, completions | `lang/lua`, `lang/js`, wpmu `luastage.go`, `jsstage.go`, `scriptdata.go` | the **world context** |
| `scriptState.reg` (one `trigger.Registry`) | wpmu `luastage.go` | one Registry per context; main keeps a frozen, match-only copy of each world context's matchers for pre-matching (2.1) |
| `ui.Trees`, `ui/wm` | `ui/` | as the study's option B: main owns placement and composites; a world context owns its subtree and publishes `UIPatch`es; a global extension's panels are owned by its context the same way |
| `devtools.Hub` | `devtools/` | main; the Console, Network and Events rings, plus the debug router (3.6) |

---

## 2. Messages, order and failure (kept from the study, extended to TF and extensions)

### 2.1 Line order: TF, then world Lua, then world JS

The order of decision C14 and the merge rules of today's `processLine` do not change. Main is the
sequencer of each world's lines:

1. *Main, receive.* Decode (telnet, MXP, ANSI to cells), apply GMCP, update the prompt, in stream
   order. Freeze a `WorldState` (GMCP tree by structural sharing, prompt, socket state) for the line.
2. *Main, pre-match.* Run the world context's published match-only matcher set on the line (a pure
   function of the line and frozen compiled patterns; no handler, no state change). Result `hit`
   or `miss`. (The study pre-matched in the lane; with sessions on main, main does it, which saves
   a hop.)
3. *Main -> TF context: `Line{world, seq, cells, plain, state}`.* TF runs `ProcessText` and
   `CheckWatch` exactly as today and answers `TFVerdict{seq, gag, subst, attrs, sends, echoes}`.
   Output TF produced while handling the line is part of the verdict, in order.
4. *Main.* On `miss`: display (TF's hilites and substitution overlaid, gag, display hooks,
   scrollback) and post `Committed{seq}` to the world context. On `hit`: post
   `Dispatch{seq, cells, tfVerdict}` to the world context, which runs `DispatchLine` with
   `Context.Gagged()` = TF's gag (Lua stages, then JS stages) and answers
   `Final{seq, gag, changed, cells, after}`; main merges as `processLine` does today, displays,
   then fires the display hooks (posted to TF, which runs them in order).
5. A world's line N+1 is not posted to TF before N's verdict, nor pre-matched before N's
   handlers ran (they may change triggers); lines of different worlds interleave.

Who sees what stays the study's table: TF sees its own effects only; world stages see TF's gag
(`Gagged()`), TF's attributes read-only, never TF's substitution; display hooks see the shown text.

**TF compatibility.** TF is one interpreter that sees every world's lines in per-world order,
before world code, through the same `ProcessText`. A world with no world-scoped code never
reports `hit`. `make compat` stays 78 match, 2 accepted deviations, 0 unexpected in every phase
and in both modes (`contexts=inline`, `contexts=threads`).

### 2.2 Commands into a world, from TF and extensions

Every effect on a world is a message to main (which owns the session), applied in order with that
world's other events. `/send -w A` from TF: `Send{world, text, origin}` to main; main runs the
world context's aliases first when that world has any (a `Dispatch`-like hop, C14's `AtSend`),
then writes. A context's sends keep their order because one context posts from one Source. The
study's send fence is kept for a world context that runs TF (`wpmu.tf.eval`): its later sends wait
behind TF's.

### 2.3 Reading state: mirrors and queries

- **Mirror.** Each context and each world publishes a frozen state value on change (study 2.3);
  readers replace a pointer. TF's `is_connected`, `idle`, `gmcp_get` read the `WorldState` of the
  line in hand (inside a trigger) or the latest mirror (elsewhere): inside a trigger the values
  are those that preceded the line, exactly as today.
- **Query.** `ContextHandle.Query(ctx, fn)` runs `fn` in the target context and waits, with a
  deadline (50 ms default, `context_query_timeout`), for callers allowed to wait (2.4).

### 2.4 Who may wait on whom

Contexts have ranks: **TF 0, extensions 1, worlds 2**. A context may make a bounded synchronous
call only into a context of a **higher** rank; everything else posts and is answered by a message.
Main never waits on a context. The wait graph is a DAG, so no deadlock is possible; deadlines bound
how long a caller can be stalled.

| Call | How |
|---|---|
| TF `$[call("pkg/name")]` into a world export or a global extension's export | synchronous Query, 100 ms default, `timeout` error |
| global extension -> world export | synchronous Query, 100 ms |
| extension or world -> TF (`wpmu.tf.eval`), world -> extension export | asynchronous: Lua yields the coroutine (the suspend primitive, 16 section 5.5) and resumes on the reply; JS gets a promise; where the stack cannot yield, `async_only` |
| world A -> world B | not possible; route through a global extension |

API shape enforces it: a context's bindings receive a `MainPort` (post and request only) and
`ContextHandle`s only for higher ranks. Runtime checks (`-tags ctxcheck`): every context-owned
object records its owner; `Query` checks the caller's rank; `Loop.Do` from a context to main
returns `ErrContextWait`.

### 2.5 Timers, suspension, limits

Each context's loop has its own timer heap (TF's `/repeat`, a package's `tempTimer`). The suspend
primitive (`lua.Runtime.Suspend`; `wait`, `sleep`, `http.fetch`; JS promises) stays for all
non-debug waiting: suspension never blocks a goroutine. Budgets per call are unchanged (C7); each
context also has a busy-time stopwatch and a queue age, shown in DevTools.

### 2.6 UI objects, cross-language calls, events

As the study (2.5, 2.6): one owner per object; within an owner everything is synchronous;
across owners reads are from mirrors and writes are posted patches. Events raised in a context
reach its own subscribers synchronously and others on the next turn, in order per source.

### 2.7 Failure isolation and restart

Each context step runs under `recover`. A panic or a hang (inbox not moving for 5 s after an
interrupt) stops the context: main discards its runtimes, starts a fresh one, reloads its scripts
(as `lua_reload` does) and reports `% World Achaea: its scripts stopped (panic in pkg/foo);
restarted`. The TF context restarts by reloading the startup files, keeping variables only if the
owner decides so (open decision 5). Three restarts in 10 minutes start that context in safe mode.
A hung goroutine cannot be killed in Go: it is abandoned and leaked until `/restart`, and the
message says so. A paused context (3.4) is never a hang.

### 2.8 Measurement

The study's instruments are built first (P1): per loop item its context, kind and duration; line
latency per world (pump to display); **foreign delay** (time a line waited while another context's
work ran); loop busy fraction; per-context busy time and queue age; exposed in `wpmu.stats`,
DevTools (Performance) and `--profile-contexts <file>`. The study's scenarios S1 to S5 and
thresholds T1 to T3 decide whether P3 is enabled by default for each context kind.

---

## 3. The debug protocol

### 3.1 Shape

JSON messages in the style of the Chrome DevTools Protocol. A client sends commands
`{"id": 7, "method": "Debugger.setBreakpoint", "params": {...}}`; the engine answers
`{"id": 7, "result": {...}}` or `{"id": 7, "error": {"code": "...", "message": "..."}}`, and sends
events `{"method": "Debugger.paused", "params": {...}}`. Package `waypointmu/debug` defines the
types, the context and breakpoint model, and the `Session` that serves one client. The same JSON
crosses every transport (3.5). Protocol version 1; `Protocol.hello` returns the version and the
domains offered.

### 3.2 Contexts and scripts

```json
{"id": "world:Achaea", "kind": "world", "name": "Achaea", "world": "Achaea",
 "langs": ["lua", "js"], "state": "running", "paused": null}
```

`kind` is `tf`, `extension`, `user` (the user's global scripts) or `world`. `id` is
`tf`, `ext:<package id>`, `user`, `world:<name>`. `state`: `idle`, `running`, `paused`, `stopped`.

A **script** is something with source a breakpoint can name:

| Lang | Scripts |
|---|---|
| Lua | a chunk with a source name: a package file (`pkg/init.lua`), a world script file, a console chunk, Mudlet script items (`mudlet:<package>/<item path>`) |
| JS | a module or script file, a console chunk |
| TF | each loaded file, as `tf:file/<path>` (startup files, `/load`, `/require`, bundled and package files); breakpoints and frames are file lines. A macro no file holds (typed at the prompt) is not listed: a pause in it names `tf:macro/<name>`, its body split into statement rows |

`{"id": "lua:pkg/init.lua", "ctx": "world:Achaea", "lang": "lua", "name": "init.lua", "path": "pkg/init.lua", "lines": 214}`.
`Debugger.getSource{script}` returns the text (for a `tf:macro/` script: the rows).

### 3.3 Domains and methods

| Domain | Methods (commands) | Events |
|---|---|---|
| `Protocol` | `hello` | - |
| `Context` | `list` | `created`, `changed` (state), `destroyed` |
| `Debugger` | `listScripts{ctx}`, `getSource{script}`, `setBreakpoint{...}`, `removeBreakpoint{id}`, `listBreakpoints`, `setBreakpointsActive{active}`, `pause{ctx}`, `resume{ctx}`, `stepInto{ctx}`, `stepOver{ctx}`, `stepOut{ctx}`, `getStack{ctx}`, `getScopes{ctx, frame}`, `getProperties{handle}`, `evaluateOnFrame{ctx, frame, expr}`, `setWatches{ctx, exprs}`, `stopScript{ctx}` | `paused{ctx, reason, frames, breakpoints, watches}`, `resumed{ctx}`, `breakpointResolved`, `logpoint{bp, ctx, text, frame}`, `stopped{ctx, call}` |
| `Trace` | `start{ctx?, kinds, filter}`, `stop` | `event{ctx, kind, name, depth, t, dur, args}` |
| `Runtime` | `evaluate{lang, session, code}` (the Console, `Hub.Eval` today) | - |
| `Stream` | `subscribe{panels, session}`, `unsubscribe` | `snapshot` (the hub's `Snapshot`), `msg` (one `devtools.Msg`: `net`, `event`, `log`, `clear`, `state`) |

**Breakpoints.**

```json
{"id": "bp3", "ctx": "world:Achaea", "condition": "hp < 100", "logMessage": "hp={hp}",
 "hitCondition": ">= 3", "enabled": true,
 "location": {"script": "lua:pkg/init.lua", "line": 42}}
```

Exactly one target: `location` (script and 1-based line; for a TF macro, `row`), `function`
(`{"lang": "lua", "name": "onPrompt"}` breaks on entry of a Lua function of that name;
`{"lang": "js", "name": "..."}` likewise when instrumented), `tfMacro` (`{"name": "heal"}`, on
entry of that macro), `tfCommand` (`{"name": "send"}`, before every run of that builtin or
macro name). `ctx` is optional (all contexts of the language). `condition` is an expression in the
breakpoint's language, evaluated in the frame; an error counts as false and is logged once.
`logMessage` makes a **logpoint**: it never pauses; `{expr}` (Lua, JS) or `%var`, `%{expr}` (TF)
are substituted and the text goes to the Console with the location. `hitCondition` counts hits.

**Pause and inspect.** `Debugger.paused` carries the frames, innermost first:
`{index, name, script, line, row}`; `getScopes` returns `local`, `upvalues` (Lua), `closure` (JS
when known), `tf-params` (`%0` .. `%9`, `%*`, `%#`, `%L`/`%R` forms, `%P0..%P9`) and `tf-locals`
(`/let` variables), `globals`; each scope a handle for `getProperties`, which returns
`devtools.Value` trees with lazy handles. `evaluateOnFrame` evaluates in that frame (Lua: locals
and upvalues visible through a debug environment; TF: `gtfparser.Interp.DebugEval`; JS: only at
instrumented points, with the instrumented scope). Watches are expressions re-evaluated at each
pause and returned in `paused`. Steps: into (next line or statement, entering calls), over (next
line at the same or shallower depth), out (first line after the current frame returns).

**Tracing.** `Trace.start{kinds: ["tf.macro", "tf.command", "lua.call", "js.call", "engine.call"]}`
streams call events: TF macro entry and exit with arguments and result; TF builtin commands; Lua
function calls and returns (from the hook, with depth; Go functions are not seen); JS calls
across the engine boundary (every trigger, alias, timer and event handler the engine calls, with
duration), and inside instrumented files (3.8). A trace is bounded (50,000 events, then it stops
itself and says so). Traces show in DevTools' Sources panel and can be exported as NDJSON.

### 3.4 Pausing, by phase

Pausing **blocks only the paused context's goroutine**. There a small **debugger pump** serves
`getStack`, `getScopes`, `getProperties`, `evaluateOnFrame`, `setWatches`, the steps and `resume`,
and nothing else; the context's other inbox messages wait, in order. Main and every other context
run on. A line that needs a paused world context waits for it (its world's display stalls behind
it, in order; other worlds flow); a line that needs the paused TF context waits likewise, for every
world, which is what pausing TF means. Main shows `paused in debugger` on the world's status and
DevTools; the watchdog's clock does not run while paused (the call's budget is suspended).

Until P3 there is one goroutine, so a blocking pause would freeze the whole client, including the
wpmu terminal that draws DevTools. **In P1 and P2 a breakpoint pauses only where the context can be
suspended without blocking the loop**:

| Lang | Suspendable in P1 | Elsewhere |
|---|---|---|
| Lua | yes, where `Runtime.Suspend` could suspend: the script's own coroutine body, not under `pcall`, a metamethod, an iterator, a comparator, a nested script call or a trigger condition (the hook asks `LState.CanYield`). The hook yields the coroutine **at the instruction boundary** (`HookYield`); the loop goes on; the debugger messages are served on the loop as ordinary items; resume, step and continue resume the coroutine with registers, locals and upvalues intact | logpoint |
| TF | no (gtfparser has no suspension) | logpoint, with `%1..`, `%*`, locals and the statement |
| JS | no (QuickJS cannot suspend a running function) | logpoint at instrumented points |

A breakpoint that hits where it cannot pause logs `[would pause] <location>` with the frame's
locals (Lua), params and locals (TF) or the instrumented values (JS) to the Console and emits
`Debugger.logpoint` with `wouldPause: true`; DevTools shows it as a grey pause marker. While a Lua
context is paused in P1 it is suspended exactly as `wait()` suspends it: other scripts of the same
world keep running (they are other coroutines), so the "pause" stops one script run, not the world.
P3 makes the pause stop the whole context and makes every breakpoint pause.

### 3.5 Transports

| Transport | Carries |
|---|---|
| in process | `debug.Server.Connect(principal) *Session`: `Send(cmd)`, events to a callback. wpmu's `/devtools` panels and commands |
| GUI DevTools socket | the existing private unix socket of the DevTools window (17) carries the same JSON |
| ext.head | feature `devtools` (offered only when the host's `devtools_remote` setting allows it): `devtools.cmd {cmd}` head to engine, `devtools.res {res}` and `devtools.evt {evt}` engine to head, where the inner value is the protocol JSON unchanged. The client engine (GUI or wpmu attached to a host) routes a DevTools session whose world is remote (`@host/world`) to the host's protocol over its link; Network, Events and Console streams of the host's worlds come through `Stream.subscribe`, and Console evaluation runs on the host |

A transport never carries Go pointers; values are `devtools.Value` trees and handles valid until
the next resume (pause handles) or until released (Console handles).

### 3.6 The router and the hooks' side

`debug.Server` lives on main. It keeps the context registry (contexts register and publish state),
the breakpoint table (versioned; each context gets its own resolved copy, so a hook decides
without asking main), the trace switch, and the sessions. Each context has a `debug.Agent`: the
per-language adapters (`lang/lua`, `lang/tf`, `lang/js`) install their interpreter hook when the
agent has any breakpoint, step or trace active for them (zero cost otherwise), decide hits,
evaluate conditions and log messages, and post `paused`, `logpoint` and `trace` events to the
server, which fans them out to sessions.

### 3.7 Stop this script

`Debugger.stopScript{ctx}` interrupts the call running in that context now, through the watchdog
machinery: the watchdog keeps a registry of calls in flight per context (`Watchdog.Running`);
`Call.Stop` fires the call's interrupt function (gopher-lua's context cancel, QuickJS's
`Interrupt`, gtfparser's `Interrupt`) exactly as a hard overrun does, and the error is logged as
`stopped by the user`. It is served **off the loop** (on the transport's goroutine), because the
loop is busy running the script being stopped. A suspended (waiting) Lua run is cancelled instead
(its Suspension ends; it is never resumed). In P1 the GUI and wpmu offer "Stop this script" in
DevTools and as `/devtools stop [ctx]` (wpmu's input is read on its own goroutine, so the command
works while the loop is stuck).

### 3.8 Permissions

- Debugging is code execution and shows everything the user types (bar redactions). Only the
  **local user** (an in-process session of the local front end, principal `perm.User`) or an
  **authorised head** over ext.head may open a debug session: Local and Admin heads, and Operator
  heads only when the host sets `devtools_remote=operator`. Viewer heads never.
  `devtools_remote` is `off` (default), `admin` or `operator`.
- **Game packages and every other script can never debug or inspect any context**: there is no
  script API for the protocol, the `debug` library in package sandboxes stays restricted as
  today (no `sethook`, `getlocal` on other functions, `getregistry`), and a script cannot reach
  `debug.Server`. A context's agent serves only the server, never a script. Tests check that a
  sandboxed package cannot install a hook, read another context's frames, or send protocol
  messages.
- Evaluation in a paused frame runs as the user's principal with the ordinary call budget.

---

## 4. Interpreter hooks

### 4.1 gopher-lua (our fork, branch `wpmu`)

`LState.SetHook(fn, mask)` with `MaskCall | MaskReturn | MaskLine`, stored on the shared global
state so coroutines inherit it; `fn(L, event, line) HookAction`. One nil check per instruction
when no hook is set. Line events fire on a new line, a backward jump or a new frame; call and
return events for Lua frames (Go functions are not seen; frames unwound by an error get no return
event). The hook never re-enters itself. `HookYield` suspends the running coroutine at the
instruction boundary when `CanYield` holds, the resume continues at the same instruction without
re-firing the hook. Inspection uses `GetStack`, `GetInfo`, `GetLocal`, `GetUpvalue` and
`DebugFrames`.

### 4.2 gtfparser

`Interp.SetDebugHook(fn)` receives `DebugStmt` before every statement (macro bodies run by any
cause: command, function call, trigger, hook, key, `/repeat`; each `%;`-separated command; `/if`
conditions and branches; `/while` iterations; typed commands; lines of `/load`ed files),
`DebugCall` and `DebugReturn` around user macro bodies (balanced on `/return`, `/break`, `/exit`
and errors). Events carry the macro, the statement text, its `Row` in `SplitBody(body)`, the depth
and the cause. Inside the hook: `DebugFrames()` (params, `/let` locals, regmatch captures),
`DebugEval(frame, expr)` and `DebugExpand(frame, text)`. `DebugAbort` stops the running chain as
`Interrupt` does.

### 4.3 QuickJS (modernc.org/quickjs)

modernc's QuickJS exposes no debugger: no line or call hook, only the interrupt handler (called
every few thousand operations, without position) used by the watchdog. So:

- **Engine-boundary tracing** needs nothing from QuickJS: the JS host traces every call the engine
  makes into a realm (trigger, alias, timer, event, widget handler) with its duration.
- **Breakpoints and logpoints by source instrumentation**: when a breakpoint or logpoint names a JS
  file, the agent marks the file instrumented and reloads it with a call to a host function
  inserted at the start of each statement line that is safe to prefix (the previous code line ends
  a statement: `;`, `{`, `}` or start of file; the line does not continue an expression: it does
  not begin with `.`, `,`, `)`, `]`, `?`, `:`, an operator or `else`/`catch`/`finally`):
  `__wpmu_dbg(<id>, <line>, () => ({<identifiers declared above on the same block level>}));`
  The host function decides a hit and evaluates the logpoint's `{expr}`s against the closure's
  values. Line numbers stay unchanged (the call is prefixed on the same line). Instrumentation is
  removed by reloading without it when the last breakpoint in the file goes.
- **Pause** is not possible in a running QuickJS function before P3; in P3 the host function
  blocks the context goroutine and runs the debugger pump, so instrumented points become real
  pauses with the captured scope.
- "Stop this script" uses `VM.Interrupt`, as the watchdog does.

---

## 5. DevTools as a protocol client

Both clients' DevTools speak only the protocol: Console (`Runtime.evaluate` and the Console
stream), Network and Events (streams), and the new pieces:

- a **context list** (Sources panel, left): contexts with their state, kind and world, and
  "Stop this script" for a running one;
- **Sources**: the scripts of the selected context (package files, world scripts, TF macros as
  rows); a source view with a **gutter** for breakpoints (click: breakpoint; with a modifier or
  the context menu: conditional, logpoint); a TF macro shows its body one statement per row;
- **paused view**: the stack, scopes as trees, watches, step buttons (and `F8`, `F10`, `F11`,
  `Shift-F11`), the paused line highlighted; a "would pause here" marker for logged pauses in P1;
- **trace view**: start and stop, the events as an indented tree with durations, filter, export.

wpmu's TUI panels show the same (contexts, sources with a `●` gutter, the paused view), and the
commands `/devtools contexts`, `/devtools break <script>:<line> [if <cond>]`, `/devtools log
<script>:<line> <message>`, `/devtools break -m <macro>`, `/devtools break -c <command>`,
`/devtools breaks`, `/devtools unbreak <id>`, `/devtools step|next|out|cont`, `/devtools stop
[ctx]`, `/devtools trace on|off [kinds]`.

In the WaypointMU Client attached to a host, picking a host world (`@host/world`) in DevTools
switches every panel to the host's protocol over the link: the host's Network, Events and Console
for that world, Console evaluation on the host, the host's contexts and breakpoints.

---

## 6. Phases

| Phase | Work | Gate |
|---|---|---|
| **P1** | `waypointmu/debug` (protocol, router, registry, breakpoints, logpoints, tracing, stop-script); the gopher-lua hook with `HookYield`; the gtfparser hook (new gtfparser version); JS engine-boundary tracing and source instrumentation for logpoints; `Watchdog.Running` and `Call.Stop`; ext.head feature `devtools` and the client-side routing; DevTools context list, Sources with gutter, paused view, trace view, stop button, in both clients; remote Network, Events and Console for a host's worlds. All on today's single loop: Lua pauses where suspendable, everything else logs (3.4). Instruments of 2.8 | protocol unit tests; remote DevTools end to end (a headless wpmu host plus an attached client engine, against the Evennia test game); TF trace; stop-script; logpoints; permissions (a game package cannot debug); compat 78/2/0; `-race` on touched packages; Mudlet spec not regressed |
| **P2** | `core.Context`, `ContextHandle`, `MainPort`, the message types, mirrors, `ctxcheck`. Re-plumb wpmu's `internal/client` and the GUI's engine so every engine <-> script call goes through context boundaries (the line pipeline of 2.1, the TF Host as posts, sends, UI patches, queries), **still on one goroutine** (`contexts=inline`): behaviour identical | compat 78/2/0; all tests; corpus unchanged |
| **P3** | Contexts on their own goroutines, one kind at a time: **world contexts** first, then **global extensions**, then **TF**; each kind behind a setting (`contexts_threads=world,ext,tf`) until measured. Blocking breakpoints everywhere (the debugger pump); restart and safe mode (2.7) | compat in both modes; `-race -tags ctxcheck`; deadlock tests with a fake clock; the measurements of 2.8 for each kind. If a kind proves too risky, stop and report with measurements and a recommendation |

### 6.1 P2 as built (engine, 2026-12-04)

Built in the engine (`waypointmu`), all inline (`contexts=inline`): every context shares the main
loop's goroutine and its work runs where it is called, so behaviour is unchanged.

- **`core.Contexts`** (`core/context.go`): main's registry. `Open(kind, name)` / `Release`
  (reference-counted: a world's Lua state and JS realms share one world context), `Get`, `World`,
  `List`, `Watch`, `Handle` (main's handle: post only), `Current`. Kinds `tf`, `extension`,
  `user`, `world` with ranks 0, 1, 1, 2; ids as the debug protocol's (`debug.ContextID` now
  delegates to `core.ContextID`). Each context posts under its own `Source` (from
  `ContextSourceBase`), so its posts keep their order. `ContextsThreads` is refused with
  `ErrThreadsNotBuilt`.
- **`core.Context`**: `Enter().Exit()` around every call into an interpreter (nesting-aware; sets
  `Loop.CurrentContext`), `Run`, `Post`, `Dispatch` (inline: run now; threads: post), `Handle(target)`
  for synchronous waits, granted only towards a higher rank. Accounting for 2.8: runs, busy time,
  longest run, posts, longest queue age (`State()`, a frozen `ContextState`, readable anywhere).
- **`ContextHandle.Query` / `Call`**: deadlines 50 ms / 100 ms (`ContextsOptions`); main's handle
  answers `ErrContextWait`; a lower or equal rank is refused; inline, `fn` runs at once (the
  deadline is checked before it starts); across loops (P3) it goes through `Loop.Do` with the
  deadline (`ErrQueryTimeout`).
- **`core.MainPort`** (`core/mainport.go`), each context's only way to main: `Post`, `Send(world,
  fn)`, `PostTo(id, fn)`, `Request(fn, reply)` (5 s deadline, `ErrRequestTimeout`, exactly one
  reply), `Handle(id)`, and `Do`, which always answers `ErrContextWait`. **The world check**:
  `CheckWorld(world)` / `CheckContext(id)` refuse, for a world context, any world but its own
  (`""` and the same name ignoring case, or `ContextsOptions.SameWorld`) with `ErrOtherWorld`;
  world A to world B's context is refused. Inline, the port delivers synchronously, so effects keep
  today's order.
- **Mirrors** (`core/mirror.go`): `Mirror[T]` (publish a frozen value, load anywhere, version) and
  `WorldMirrors` of `WorldState` (world, seq, connected, prompt, frozen GMCP, last input and
  receive times).
- **The line pipeline of 2.1** (`core/lineseq.go`): `LineSequencer` with `LineStages` (`PreMatch`
  on main, `TF` in the TF context, `World` in the world context on a hit, `Commit` on main). A
  world's next line starts only after the previous one committed; worlds interleave; stages
  answer through `done` (inline answers loop rather than recurse; a 100,000-line burst runs flat);
  per-world `LineStats` (lines, hits, latency, wait behind earlier lines). The messages `Line`,
  `TFVerdict`, `Dispatch`, `Final`, `Committed` are the stages of one `LineJob`; TF's and the
  world's verdicts are carried in the client's own types (`LineJob.TF`, `LineJob.Final`).
- **`ctxcheck`** (`-tags ctxcheck`, `core/ctxcheck*.go`): `Context.Enter` from a context into a
  context of the same or a lower rank panics; `Loop.Do` from inside a context on that loop answers
  `ErrContextWait`; `core.Owned` (`Own`, `CheckOwner`) panics when another context uses an owned
  value (the Lua runtime checks it at every call).
- **Bindings**: `lua.Worlds.SetContexts(cs, confined)` gives each world's runtime its world context
  (`user` for world `""`), opened with the runtime and released when it closes;
  `lua.Runtime.SetContext`. Every Lua run (including resumed waits) is entered in the context.
  `wpmu.send`, `wpmu.echo` and `wpmu.tf` naming a world go through the port's world check for
  owners `confined(world, owner)` says are confined (answering `nil, err`); nil confines no one, so
  user scripts loaded into a world's state keep reaching other worlds (doc 25 F supplies
  `confined` from activations: `mpkg.Confined`, and refuses `wpmu.tf` to confined owners
  outright). `js.Runtimes.SetContexts(cs)`: each world's realms run in the same world context (a
  realm names no other world, so the JS binding has nothing to check but exclusions).
  `ContextsOptions.Excluded` and `MainPort.CheckExcluded` (doc 25 F): a world excluded from a
  package's activation is refused to it at the port, in every context.
  `debug.Options.Contexts` lets the debugger report a context running from its accounting.
- **Cost**: `Context.Run` inline is about 160 ns per call, no allocation (Apple M4,
  `BenchmarkContextRun`); a runtime without contexts pays one nil check per call.

**Not yet done for P2** (it lives in the clients, which import the engine by tag): wpmu's
`internal/client` and the GUI's `internal/engine` still call TF, Lua and JS directly. To finish
P2 they open the TF context and call `SetContexts`, run `processLine` through a `LineSequencer`
(TF's `ProcessText`/`CheckWatch` as the `TF` stage, `DispatchLine` as the `World` stage, display as
`Commit`), publish `WorldState` per world, route TF's `Host` callbacks through TF's port, pass
`debug.Options.Contexts`, and give each global extension its own `ext:` context (today a global
extension runs in the context of the runtime that loads it). `make compat` 78/2/0 is checked then.

**What P3 still needs.** `ContextsThreads`: a loop and goroutine per context, one kind at a time
behind `contexts_threads=world,ext,tf`; `Open` to start the context's loop, `Release` to stop it;
the port's posting paths and `Request` deadline (written, exercised only by tests until then);
`Query` across loops (written, through `Loop.Do`); ctxcheck's `Loop.Do` rule for a context on its
own goroutine (today it sees only contexts on the same loop); the debugger pump and blocking
breakpoints everywhere (3.4); restart and safe mode (2.7) with `recover` per context step; the
match-only published matcher set for pre-matching (`PreMatch` is a hook; inline clients may answer
hit always); frozen GMCP by structural sharing; UI subtree ownership with `UIPatch`es and the
port's UI-path check; deadlock tests with a fake clock, `-race -tags ctxcheck`, and the
measurements S1 to S5 per kind.

---

## 7. Open decisions for the owner

1. **`devtools_remote` default** `off`, and whether Operator heads may ever debug (`operator`
   value) or only Admin and Local.
2. **P1 pauses**: Lua pauses one script run where suspendable (other scripts of the world keep
   running); TF and JS log `[would pause]`. Accept until P3?
3. **JS instrumentation** by line prefixing (no parser): accept the "safe line" heuristic, or
   vendor a JS parser later for exact statement positions.
4. **Ranks** TF 0, extensions 1, worlds 2 (TF may synchronously call extension and world exports;
   extensions may call world exports; nothing calls TF synchronously).
5. **TF context restart** after a crash: reload the startup files only (variables lost), or keep
   a snapshot of variables and macros (`gtfparser` state export exists).
6. **Deadlines**: query 50 ms; synchronous cross-context `call` 100 ms; requests 5 s.
7. **P3 order and default**: world contexts, extensions, TF; each enabled by default only after
   its measurements.
