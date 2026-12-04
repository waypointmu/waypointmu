# 24. World lanes: a main thread and one lane per world

Status: design study 2026-12-03, no code changed. Nothing here is approved; if it is, it amends
02-concurrency.md ("One loop per process") and 16-standard-library.md section 5.2 ("All three
languages run on the engine loop"). The owner revises afterwards.

Owner's model: *"The entire client-level code is the 'main thread', while the worlds operate in
their own world... their scripts can't operate out of their world."* As in a browser: one main UI
thread (TF's global interpreter, global extensions, the window manager and displays, settings, the
package manager, the user's own scripts) and a **lane** per world (a sub-loop goroutine owning that
world's session, its world-scoped Lua and JS runtimes, their triggers, its GMCP and CMCP state),
talking to the main thread only by messages, like `postMessage`. A heavy or misbehaving game
package then slows only its own world, and several cores get used.

The browser analogy is also the rule for reach: **the browser can script into a tab; the tab
cannot reach out**. The main thread keeps full reach into every world, as TF has today. A lane
reaches only its own world; everything else is a message to the main thread, gated by permissions.

Short version of the recommendations (details in each section):

- Scope decides the thread: global code on the main thread, world-scoped packages in the lane;
  packages declare `"scope"` (section 1.2). Scope is not trust.
- TF stays wholly on the main thread; its semantics and `make compat` (78/2/0) do not move, and
  a world with no world-scoped code takes a path observably identical to today's (2.1).
- Line order stays decision C14 (TF first, then world Lua, then world JS), run as a two-phase
  pipeline: the lane pre-matches, main runs TF, and a second hop happens only for lines a world
  package actually matches (2.1).
- Synchronous calls go one way: main may make a bounded request into a lane; a lane never waits
  on main. Enforced by API shape, runtime checks and tests (2.4).
- Each object has exactly one owner loop; the world's UI subtree is owned by its lane, and main
  composites published snapshots (2.5).
- Build nothing until measurements cross the thresholds in section 4; instrument first.

---

## 1. The model

### 1.1 Picture

```
                 heads (wpmu terminal, WaypointMU Client GUI, SWP peers)
                         ^  frames, patches         |  keys, lines, clicks, resize
                         |                          v
 +---------------------------------------------------------------------------------------+
 | MAIN THREAD  (core.Loop "main")                                                       |
 |  TF interpreter (gtfparser.Interp, lang/tf Host)  macros, global triggers, hooks,    |
 |      /repeat timers, world records, /recall history                                   |
 |  global Lua state and JS realm: user scripts (~/.wpmurc, ~/.wpmu/lua, js), global     |
 |      extensions; their trigger Registry (defs that span worlds)                        |
 |  world book (session.Manager as a directory of lanes), foreground, activity, alerts   |
 |  screens and the display sequence (wscreens, more/paging), persistent scrollback      |
 |      (bufstore Append), head registry and fan-out, window manager (docks, floats,     |
 |      focus ring, profiles), DevTools hub, settings, grants (perm), package manager    |
 |  MIRRORS: one read-only LaneState per lane (published by the lane)                    |
 +-----------^-------------------------------|------------------------------------------+
             | lane -> main: Post only        | main -> lane: Post, or bounded Query
             | (line for TF, final verdict,   | (send, echo commit, TF verdict, UI events,
             |  state snapshots, UI patches,  |  settings, head geometry, sync reads)
             |  requests with reply ids)      v
 +-------------------------------+   +-------------------------------+
 | LANE "Achaea" (core.Loop)     |   | LANE "Sindome" (core.Loop)    |   ...one per world
 |  session: telnet, MCCP, ANSI, |   |  session ...                  |
 |   MXP decoder, prompt, GMCP   |   |                               |
 |   tree, CMCP core (09)        |   |                               |
 |  world Lua state (Mudlet      |   |  (no world packages: a thin   |
 |   layer, mudlet-lua, cairn)   |   |   lane, session only)         |
 |  world JS realms (CMCP 0.3,   |   |                               |
 |   cmcp-0.2, user world pkgs)  |   |                               |
 |  trigger Registry (world defs)|   |                               |
 |  timers, wait()/sleep         |   |                               |
 |  item trees, stores, the      |   |                               |
 |   world's UI element subtree  |   |                               |
 +------------^------------------+   +-------------------------------+
              | Inbox (bounded, TCP backpressure)
     socket reader / writer goroutines (unchanged)
```

Workers (`core.Async`) and the watchdog stay process-wide; an Async job's result is posted back to
whichever loop started it.

### 1.2 Two scopes of code

| | **Global** (client level) | **World-scoped** |
|---|---|---|
| Runs on | the main thread | that world's lane |
| What | the TF interpreter and every TF script (`~/.wpmurc`, tf-lib, cairn-tf); global Lua and JS extensions the user installs; the user's startup scripts (`~/.wpmu/lua`, `~/.wpmu/js` loaded at start) | Mudlet `.mpackage`s installed into a world (Mudlet profiles are per world); CMCP packages a game delivers (0.3 `.wpk`, 0.2 packs); Lua and JS packages the user installs for one world; the world's own script folder; the built-in `cmcp-0.2` extension (it already runs one realm per world) |
| Reaches | everything: every world (posts and mirrored state, bounded queries), the UI, settings | its own world only; anything else is a message to main, checked against its grants |
| Runtime | the global Lua state and the global JS realm on main | the world's Lua state (and the resolver's isolated states, 16 section 2.6) and the world's JS realms, in the lane |
| Triggers | TF: gtfparser's macro table; Lua/JS: main's Registry (definitions may name any world) | the lane's own Registry, for its world's lines only |

**Scope is separate from trust.** A world-scoped package the user installed runs in the lane with
user trust (and may request more, 06); game-delivered packages stay in the strict sandbox wherever
they run. A global extension has extension trust.

**The manifest field.** A `.wpk` `manifest.json` (09 section 3, 11 "manifest.json") gains a
top-level field:

```json
{ "id": "acme/chat-tabs", "version": "1.4.0", "scope": "world", "needs": { "lua": { "cairn.ui": "^1" } } }
```

| Package kind | `scope` default | May declare |
|---|---|---|
| Mudlet `.mpackage` (no manifest) | `world` (pkg/mpkg writes it into the install record, beside `needs`) | fixed: world |
| Game-delivered (CMCP 0.3, 0.2 packs, pushed Mudlet packages) | `world` | fixed: world; a game package declaring `global` is refused at install |
| User-installed Lua/JS package from a registry | `world` when installed into a world, else the manifest's value | `global` or `world` |
| Extension (`kind: "extension"`) | `global` | `world` (one copy per world in each lane, as `cmcp-0.2`) |
| The user's own scripts | startup and `~/.wpmu/{lua,js}`: global; the world's script folder, `/loadlua`/`/loadjs` in a world: world | n/a |

The resolver (16 section 2.6) runs per scope: each world's world-scoped packages resolve into that
world's `runtime.lock.json` (as designed), loaded into the lane's Lua state and realms; global
packages resolve into one `<data>/packages/global/runtime.lock.json` for main's global state. A
package installed in both scopes is two installs with two states; they talk through exports
(section 2.6). The install record (`pkg/mpkg Record`) gains `scope` next to `needs` and
`isolated`, so a user override survives upgrades.

### 1.3 What moves, mapped onto today's code

Today everything is loop-owned on one `core.Loop`; the composition root is wpmu's
`internal/client.Client`. Most per-world state is already keyed by world in maps, so a lane is
mostly "take the world's entry out of the map and give it its own loop".

| Today | Where it is | With lanes |
|---|---|---|
| `core.Loop` | `core/loop.go` | unchanged type; one instance for main, one per lane. New `core.Lane` (a Loop plus its `MainPort`) and main-side `LaneHandle` (section 2.4) |
| `core.Watchdog` | `core/watchdog.go` (already mutex-guarded, any goroutine) | one per process, shared; each `Call` records its lane for accounting |
| `session.Manager` (`byID`, `byWorld`, `order`, `fg`) | `session/session.go` | stays on main as the world book: a directory of `LaneHandle`s, foreground, order |
| `session.Session` (`conn`, `pump`, `w`, `charset`, `loop`), wpmu `Session` (`ansi`, `dec`, `pend`, `prompt`, `promptCells`, `cs`, `cm`, `lastRecv`, `lastSend`, `logfile`) | `session/`, wpmu `internal/client/session.go` | **lane**. The pump's `Inbox` delivers to the lane loop. TF-facing parts stay on main: `state gtfparser.SockState` (mirrored), `numquiet` (TF's quiet login is applied after TF), `scr` (the screen), `moreFed`, `alertID`, `activeNotified` |
| `gmcp.State` (`sessions map[string]*sess`, `global supports`) | `gmcp/gmcp.go` | split: each `sess` (tree, supports, claims) moves to its lane; `global` (what every session advertises) is published to lanes by main |
| `cmcp.Hub` / per-connection `cmcp.Session` | wpmu `cmcp.go` | lane (the CMCP core of 09 is per world); `cmcp.Store` (content cache, signer pins, consent answers) stays on main, reached by request |
| `lua.Worlds.m[world]` (`*lua.Runtime`) | `lang/lua/worlds.go` | the world's entry moves to the lane; the global state (world `""`) stays on main |
| `luaStage.homes`, `luaStage.mudlet` (Mudlet layer per world) | wpmu `luastage.go` | lane |
| `js.Runtimes.worlds[world]`, `jsStage.console/scripts/cmcp[world]`, `js.Stores` per world | `lang/js/runtime.go`, wpmu `jsstage.go` | lane; the global realm stays on main |
| `scriptState.reg` (one `trigger.Registry`) | wpmu `luastage.go` | one Registry per lane for world definitions, one on main for global Lua/JS definitions; TF's Matcher only on main |
| `ui.Trees` (`trees`, `ws`, `data` keyed by session) | `ui/trees.go` | the world's `TreeSnapshot`, data roots and workspaces move to the lane; main keeps the global trees and a composited mirror |
| `ui/wm` `WM` per world (`jsStage.wms`) | `ui/wm/wm.go` | the placement and focus side stays on main (docks, floats, profiles, focus ring: 19); fine layout inside the world's areas moves to the lane (2.5) |
| `items` (item trees), `completions`, `cmdAsks` per world | wpmu `scriptdata.go`, `scriptinput.go`, `addoncmds.go` | lane; completions published to main for the input line; `cmdAsks` become requests to main (it owns the prompt) |
| `wscreens`, `bf` (bufstore), `alert`, `heads`, `panels`, `dt`, `ws` (worldset), `sl` (limits), `exts`, `pkgs`, `http`, `speechM`, `clip` | wpmu `client.go` | main. Settings that lanes read (world settings, limits, extension switches) are published to the lane on change |
| `in`, `host` (gtfparser, `lang/tf.Host`) | wpmu `client.go` | main, unchanged |

---

## 2. The hard questions

### 2.1 Line order, gags and substitutions (reach 2: TF's triggers and hooks on a world's lines)

Today (wpmu `processLine`, `hosts.go`): TF's `ProcessText` and `CheckWatch` run first; then
`luaLine` runs the Lua and JS stages through `Registry.DispatchLine` with TF's gag visible as
`Context.Gagged()`; the world stages see the line as received (not TF's substitution); then the
line is displayed (TF's attributes overlaid, or the world stage's restyled cells if it changed the
line and TF did not gag it) and the display hooks fire (PREACTIVITY, ACTIVITY, BGTEXT, BGTRIG).
This is decision C14 and it is what the design keeps.

**Options.**

| | A. Lane first, then main | B. Main first, then lane | C. Two-phase pipeline (recommended) |
|---|---|---|---|
| Order | world Lua/JS, then TF | TF, then world Lua/JS (C14) | TF, then world Lua/JS (C14) |
| Hops per line | 1 (lane -> main) | 2 for every line of a world with packages (main -> lane -> main), plus the session hop | 1 when no world trigger matches; 3 when one does |
| TF semantics | changes: TF would see world gags first; breaks C14 | same as today | same as today |
| Cost | cheapest | a round trip per line even when nothing matches | pre-matching is pure regex work in the lane |

A is rejected: it reverses C14 and changes what TF sees. B is correct but pays the round trip on
every line. C has B's semantics and pays the round trip only for lines a world package matches.

**The recommended pipeline (per world, in order).**

1. *Lane, receive.* The reader's batch reaches the lane's Inbox. The lane decodes (telnet, MXP,
   ANSI to cells), applies GMCP messages to its tree, and updates the prompt, all in stream order.
2. *Lane, pre-match.* The lane runs its Registry's matchers in a **match-only** mode: compile and
   test patterns (Mudlet's substring, regex, begin/exact, colour conditions), with no handler
   called and no state changed. Multi-line and AND triggers (`trigger/and.go`) report "may fire"
   without advancing their state. Result: `hit` (some definition would fire) or `miss`.
3. *Lane -> main: `Line{world, seq, cells, plain, hit, state}`* where `state` is the LaneState
   snapshot as of this line (2.3), so TF sees exactly the GMCP and prompt that preceded the line.
4. *Main, TF stage.* `ProcessText`, `CheckWatch`, exactly as today. Output TF produces while
   handling the line (`/echo`, `/send`) is ordered as today (below).
5. *Main, display or ask.* If `hit` is false: display at once (overlay TF's hilites and
   substitution, gag, hooks, scrollback) and post `Committed{seq, gagged, shownText}` to the lane.
   If `hit` is true: post `TFVerdict{seq, gag, subst, attrs, xworld}` to the lane and park the
   line; the world's next line cannot arrive before the lane finishes this one (step 6).
6. *Lane, fire.* `DispatchLine` for real with `Context.Gagged()` = TF's gag; handlers run with
   their usual budgets; the cursor collects gag, replacement, restyle and lines written after
   (`luaResult` today). Lane -> main: `Final{seq, gag, changed, cells, after}`.
7. *Main, display.* The merge rules of today's `processLine` (`lr.gag`, `lr.changed && !res.Gag`,
   `showAfter`), then hooks and scrollback, then `Committed` to the lane.

**Per-world sequencing.** The lane is the sequencer for its world: it sends line N+1 for TF only
after line N is final on its side (after step 3 for a miss, after step 6 for a hit). Pre-matching
N+1 waits until N's handlers have run, because a handler may enable, disable or add triggers. On
main, lines of different worlds interleave in arrival order, as different sockets do today.

**Who sees what.**

| Effect | TF (main) | World Lua/JS (lane) | Display |
|---|---|---|---|
| TF gag | its own | `Context.Gagged()` true (as today) | gagged; kept in scrollback as gagged |
| TF substitution (`/substitute`, `/def -s`) | its own | not seen; world stages get the line as received (as today) | shown unless a world stage changed the line |
| TF hilites and attributes | its own | carried in `TFVerdict.attrs`, readable as the line's TF style (new, read-only) | overlaid as today |
| World gag | not seen (TF ran first) | its own, and later world stages | gagged |
| World replacement or restyle | not seen; display hooks (BGTRIG, ACTIVITY...) see the shown text, as today | later world stages | shown (unless TF gagged) |

**Latency.** A post is a slice append and a goroutine wake: about 1 to 5 µs when the target is
running, up to roughly 20 to 50 µs when it has to be woken by the scheduler. A miss line costs one
hop more than today; a hit line three. MU* traffic is at most hundreds of lines a second, and the
network round trip is milliseconds, so the added latency is under 0.1 ms per line. What changes
for the better: a world's script time no longer sits in front of other worlds' lines. What does
not change: every line of every world still runs TF on main, so heavy **TF** triggers still delay
all worlds (TF cannot be split; 02 explains why).

**TF compatibility.** TF semantics are unchanged by construction: TF runs on one thread, sees
every line of every world in per-world order, before any world-scoped code, with the same
`ProcessText` call. Invariants the tests hold:

1. TF triggers see a world's lines in arrival order; world stages never run before TF on a line.
2. Output TF produces while handling line N (an `/echo`, a hook's message) is displayed before N,
   as today, because both happen on main in the same step (miss) or main holds N's display until
   `Final` and the echo is already on the screen (hit).
3. TF's display hooks fire at display, once, as today.
4. TF's sends to a world keep their order (2.2).
5. A world with no world-scoped code has a lane that never reports `hit`: its lines take one
   post, and the order of everything TF can observe is today's. The compat harness's worlds are
   such worlds.

`make compat` must stay at 78 match, 2 accepted deviations, 0 unexpected, in **both** lane modes
(section 5, P1: `lanes=inline` runs every lane on main's loop; `lanes=on` uses goroutines). The one
observable difference anywhere is cross-world timing (a line of world A now displays after a line
of world B that arrived later, if A's packages are slower), which no TF case can observe, because
arrival order across sockets was never defined.

**Two-phase alternative not taken:** running the world stages concurrently with TF (the lane
fires its handlers while main runs TF) would save a hop but would give handlers a guessed
`Gagged()`, breaking C14. Rejected.

### 2.2 Commands into a world (reach 1)

Everything main does to a world is a message posted to the lane, applied in order with that
world's other events (socket batches, timers, replies). Main posts from one Source per lane, so
main's commands to a world keep their order among themselves; the lane's Inbox interleaves them
with socket batches in arrival order.

| Main does | Message | Applied by the lane |
|---|---|---|
| `/send -w A text`, TF's `send()`, a SEND hook, a global script's `wpmu.send("A", ...)` | `Send{text, origin, echo}` | the world's Lua aliases, then JS aliases (`AtSend`, C14), then the writer |
| `/echo -w A`, a hook's message on A's screen | displayed on main (main owns the screen); `Committed{echo}` posted so the lane's console model has it | appended to the lane's copy of the main console (Mudlet's `getLines`) |
| `/dc A`, `/connect A`, `/reconnect A` | `Disconnect`, or main creates the lane and posts `Connect` | the session closes or dials (on a network worker, as now) |
| `/quote`, `/sendfile` to A | `Send` batches | as Send |
| `/trigger -w A text` (TF's fake line) | none: TF triggers run on main as today; a world stage does not see it (as today) | n/a |
| open, close, focus a world panel; head resize | `Geometry{areas per head}`, `UIEvent{...}` | lane relayouts its subtree (2.5) |
| `/ui set` on a world element, `ui_set()` | `UIPatch{id, props}` | applied to the lane-owned object; change events fire in the lane |
| user's `/lua code` while A is current, `/loadlua` in A | `RunLua{code}` | runs in A's Lua state; output appears when it runs (not before the command returns) |
| set a world setting, change limits, revoke a grant | `Settings{...}`, `Limits{...}`, `Grants{...}` | takes effect before the next message |

**Order across the boundary.** "Echo, then send" from one TF step: the echo is on main's screen
before the `Send` is posted, and the game's answer can only arrive after the send was written, so
it shows after the echo. Today's guarantee (02: echo and send in one loop step) is kept for
everything a person can see.

### 2.3 Reading world state from main (reach 3)

Two mechanisms; each item picks one.

- **Mirror.** The lane publishes an immutable `LaneState` value whenever something in it changes,
  posted to main in stream order (and attached to each `Line`). Main replaces its pointer for that
  lane. Reads are instant and never wait. A mirror value is frozen by construction (unexported
  fields, built only by the lane's builder, copy-on-write with structural sharing for the GMCP
  tree), so sharing the pointer is safe.
- **Query.** `LaneHandle.Query(ctx, fn)` runs `fn` on the lane and waits for its copied result,
  with a deadline (default 50 ms, setting `lane_query_timeout`). On timeout the caller gets an
  error (TF: `0` with `%{error}` = `timeout`, and a debug note).

**Read-your-writes.** Main counts what it posted to each lane; each published `LaneState` says
how many of main's messages it reflects. A read that must see main's own earlier write (`/ui set`
then `ui_get`) uses the mirror if the lane is caught up, else a Query. Everything else reads the
mirror.

| TF reads (and global Lua/JS equivalents) | Owner | How |
|---|---|---|
| `fg_world()`, `nactive()`, `nactive(w)`, `moresize(w)`, `/recall`, `${world_*}` world fields, `/listworlds`, `/listsockets` names | main (TF and screens) | direct, unchanged |
| `is_connected(w)`, `is_open(w)`, socket state, address, charset | lane | mirror (published on change) |
| `idle(w)`, `sidle(w)` | lane (`lastRecv`, `lastSend`) | mirror: the timestamps, computed on main (TF's resolution is seconds) |
| prompt text and cells | lane | mirror, in stream order |
| `gmcp_get`, `gmcp_json`, `gmcp_has`, `msdp_get`, `mssp_get` | lane | mirror, in stream order: inside a TF trigger, the values are those that preceded the line, exactly as today. A Query would be worse here: it returns the lane's present, which may be ahead of the line |
| `ui_get(id, prop)` on a world element | lane | mirror (main has it for compositing), Query when main has writes in flight |
| `$[call("pkg/name", ...)]` into a world package's export | lane | Query, bounded (2.6) |
| a world's trigger, alias and timer lists (`/scripts`, DevTools, `wpmu.trigger.list`) | lane | Query |
| item trees, a world package's store (package manager, DevTools) | lane | Query |
| a world's Lua or JS variables | lane | only through exports (Query) or DevTools evaluation (Query, its own longer deadline) |

### 2.4 The deadlock rule, and how it is enforced

**Synchronous calls go one way.** Main may make a bounded synchronous request into a lane. A lane
never waits on main, nor on another lane; it only posts. With waiting edges only from main to
lanes, the wait graph has no cycle, so no deadlock is possible; the deadline bounds how long main
can stall on a slow lane.

**API shape (the main enforcement).**

```go
package core

// LaneHandle is main's side of a lane. Its methods must be called on the main loop.
type LaneHandle struct{ /* unexported */ }
func (h *LaneHandle) Post(m Msg)                                            // never blocks
func (h *LaneHandle) Query(ctx context.Context, fn func() any) (any, error) // bounded wait
func (h *LaneHandle) State() *LaneState                                    // the mirror

// MainPort is a lane's only way to main. It has no method that waits.
type MainPort struct{ /* unexported */ }
func (p *MainPort) Post(m Msg)
// Request posts m with a reply id; reply runs later on this lane's loop as an ordinary message.
func (p *MainPort) Request(m Msg, timeout time.Duration, reply func(any, error))
```

Lane code is never given a `LaneHandle` or main's `*core.Loop`: the lane's binding hosts
(`lua.Host`, the JS host, the session hooks) are built from a `MainPort` only. A lane cannot even
name the method that would wait.

**Runtime checks.**

- `LaneHandle.Query` and `.Post` check `main.OnLoop()` (a goroutine-id compare, as `Loop.OnLoop`
  does today) and panic otherwise: a lane holding a handle by mistake fails on the first call.
- `Loop.Do` gains a registry of lane goroutines: `Do` on main called from a lane returns
  `ErrLaneWait` and logs the stack (panics under `-tags lanecheck`, which tests use).
- Every lane-owned object records its owner loop; mutating methods assert `owner.OnLoop()` under
  `lanecheck` (cheap: one compare). This catches an object touched from the wrong loop, the bug
  class that made squatClientDaemon's races.
- A Query whose `fn` takes longer than its deadline is logged with the lane's current call (from
  the watchdog), so a slow package shows up by name.

**Tests.**

- A `lanes` test suite runs the whole engine test set under `-race -tags lanecheck` with
  `lanes=on`, plus once with `lanes=inline`.
- Fake-clock deadlock tests: a lane handler busy forever while main Queries it (main returns at
  the deadline); a lane posting to main while main Queries it (both progress); a lane restarted
  while a Query is in flight (`ErrLaneStopped`).
- The archtest (`internal/archtest/loopowned_test.go`) gains: no package outside `core` and the
  composition root refers to `LaneHandle`; lang bindings import only `MainPort`.
- Goroutine-count checks (02 rule 4) after a lane stops.

### 2.5 Shared objects and the widget tree

**Options.**

| | A. One tree on main; lanes use an async UI API | B. World subtrees owned by lanes; main composites (recommended) | C. Any object anywhere, calls routed to its owner |
|---|---|---|---|
| Geyser and cairn.ui in a world package | every `getWidth`, every computed layout becomes async: breaks Mudlet code, which reads sizes right after creating | synchronous, as today: the objects are local | synchronous only for local objects; unpredictable |
| Main's view | direct | a mirror, updated by patches | mixed |
| Complexity | rewrite of the Mudlet layer's UI | a compositor and a patch stream (heads already take patches) | highest |

**Recommended: B, with one owner per object.** An object is owned by the loop of the code that
created it: a world package's windows, labels, gauges, miniconsoles, CMCP screens and data roots
belong to the lane; global extensions' and the user's global panels belong to main. Like a tab
laying out its own page inside a viewport the browser gives it:

- Main owns placement (19): which world panels exist on which head, docks, floats, sizes chosen by
  the user, focus. It publishes `Geometry` (each area's rectangle per head, cell and pixel sizes)
  to the lane.
- The lane owns the elements and does the fine layout inside its areas (constraint strings,
  HBox/VBox, gauges: the Go work of 16 section 2.14), synchronously. It publishes `UIPatch`
  batches (the patch form heads already consume) on the same Source as its lines, so a world's
  text and UI changes reach main in the order they happened.
- Main composites the global tree and each lane's mirrored subtree for every head. Hit-testing
  happens on main; a click on a world element is posted to the lane as a `UIEvent`. A package's
  placement request (a new dock) is a request to main, "the game proposes, the user disposes" (19
  section 5.1) unchanged.

**Wrappers across the boundary** (16 section 2.15):

- Within an owner (the common case: a package and its own windows; Lua and JS of the same world
  sharing an object), nothing changes: wrappers read and write the Go object synchronously, shared
  custom fields are live, change events are immediate.
- Lane code holding a main-owned object (a global theme, a panel a global extension offered to
  worlds) gets a wrapper over the mirror main publishes to that lane: reads are from the mirror,
  writes are posted and applied optimistically to the lane's mirror (read-your-writes), then
  confirmed or corrected by main's next publish. Only objects main shares with the lane's grants
  are visible.
- Main code holding a lane-owned object: reads from main's mirror (Query when its own writes are
  in flight, 2.3); writes are posted `UIPatch`es.
- Shared custom fields and live nested proxies across the boundary follow the same rule: reads
  from the mirror, writes as path patches (`["meta","colours",2] = "red"`), ordered per object by
  its owner.
- Change events cross as messages, delivered on the next turn of the receiving loop (as
  `call_async` already is in 16 section 5.2).
- Object IDs are globally unique (the lane's number in the high bits), so a reference crossing as
  an ID (16 section 5.3) names the same object on both sides.

TF reaches objects by name or ID (`/ui set`, `ui_get`): world elements by the rules above.

### 2.6 Cross-language calls and events

| Caller -> callee | Today (16 section 5.2) | With lanes |
|---|---|---|
| inside one world (world Lua <-> world JS, isolated states) | nested synchronous call | unchanged: same lane |
| inside main (TF <-> global Lua <-> global JS) | nested synchronous call | unchanged |
| main -> world export (`$[call("mapper/path")]`, global Lua `wpmu.call`) | nested call | `LaneHandle.Query` with the call's deadline: default 100 ms for TF and global sync calls (a callee in the lane runs under its own budget, but main stops waiting at 100 ms and gets `timeout`); `call_async` / `/call -a` posts and has no limit but the callee's |
| world -> global export (a world package calling an extension's `public` export) | nested call | never waits on main. Lua: `wpmu.call` **yields the calling coroutine** (handlers already run in coroutines, as file and store calls do, 02 rule 2), posts a `Request`, and resumes on the reply; the lane keeps running. Where the stack cannot yield (a metamethod, a C boundary), the call fails with the new code `async_only`. JS: `wpmu.callAsync` (a promise); a synchronous `wpmu.call` to a main export throws `async_only` |
| world A -> world B | not possible (`public` is for extensions) | not possible; route through a global extension |

A request from a lane always gets an answer: the reply, an error, `timeout` (default 5 s), or
`lane_stopped`. Permissions are checked on main against the caller's principal, which the lane's
binding stamps (game code cannot set it).

**Events.** The event bus splits: a world event (gmcp, connect, prompt, a package's own event) is
delivered synchronously to that lane's subscribers and forwarded as a post to main's subscribers
(global extensions, DevTools). Main's events (settings changed, a head attached, the foreground
changed) are posted to lanes that subscribed. Delivery across the boundary is always the next turn,
in order per source.

**TF from a lane.** `wpmu.tf.eval` (`luaHost.RunTF`) and anything else that runs TF posts to main;
its error, if any, comes back as a reply or a log line. To keep sends in order (Lua runs TF that
sends `bar`, then Lua sends `baz`), the lane puts a **send fence** in its writer queue when it
posts TF work: its own later sends wait (the script does not) until main's reply arrives carrying
the sends TF produced, which go first. The fence lifts at the reply or after 1 s, with a warning.

### 2.7 User scripts

`~/.wpmurc`, tf-lib, cairn-tf, the user's startup Lua and JS, and global extensions are global:
they run on main and reach any world by the three kinds of reach above (posts, the TF pipeline,
mirror or Query). Nothing a user script can do today in TF becomes impossible; what changes is
that a few reads of world package state become bounded Queries, and a few commands into world
Lua (`/lua` in a world's context) complete after the command returns. Per-world user scripts
(a world's script folder, `/loadlua` and `/loadjs` while a world is current) are world-scoped and
run in the lane with user trust.

### 2.8 Timers, wait()/sleep, limits, scrollback, head fan-out

- **Timers.** Each lane's `core.Loop` has its own timer heap. A world package's timers (`tempTimer`,
  `wpmu.timer`, `setTimeout`) and its Registry's timer definitions live there. TF's `/repeat` stays
  on main. A disabled timer keeps its schedule (as now).
- **wait()/sleep.** Coroutines suspended by `wait`/`sleep` are resumed by the lane's own timers;
  coroutines suspended on a request to main are resumed by the reply message. Nothing in a lane
  blocks its loop.
  The primitive exists already (03, "Suspending a script"; 16, 5.5): every Lua entry point runs on
  a coroutine, `lua.Runtime.Suspend` yields it on any awaitable and `Suspension.Resume` resumes it
  on the loop, with cancellation, `script_max_waits*` limits and `async_only`-style refusals where
  the stack cannot yield. A lane reuses it unchanged: a request to main is one more awaitable,
  its reply posted to the lane calls `Resume`.
- **Watchdog and limits.** One watchdog for the process; budgets per call unchanged (C7: 100 ms soft,
  1 s hard, 5 s aliases and loads, memory per runtime). New per lane: a stopwatch of the lane's
  busy time (`core.StopWatches`), shown in DevTools and `wpmu.stats`, and the lane's queue age. The
  breach rule (three hard breaches in 60 s disables a package) is counted in the lane, reported to
  main, which owns the Security tab.
- **Persistent scrollback** (23). `bufstore.Append` stays on main at display commit, in display
  order (it is already non-blocking: a mutex queue and a background writer). One writer of the
  world's history is simpler than two, and `/recall`, `more` and the heads all follow main's order.
- **Head fan-out.** Main is the only writer to heads. Per world, lines and that world's UI patches
  reach main on one Source and are fanned out in that order; across worlds, in main's arrival
  order. A slow head is resynced from a snapshot (02 rule 5), and the snapshot includes the lane
  subtrees from main's mirrors, so no lane is asked.

### 2.9 Failure isolation

- **Panic.** Each lane step runs under `recover`. A panic stops the lane: its runtimes are
  discarded; the socket, pump and writer goroutines are independent of the lane and survive. Main
  starts a fresh lane, which adopts the connection (`session.Manager.Adopt`, already used for
  `/restart`), seeds its GMCP tree and prompt from main's mirror, and reloads the world's packages
  (as `lua_reload` does). The player sees `% World Achaea: its scripts stopped (panic in
  pkg/foo); restarted` and the line in flight is displayed as TF left it.
- **Overrun.** Script overruns are already stopped by the watchdog (interrupts per call). A lane
  stuck outside scripts (a Go bug, a pathological regex) is detected by main: a lane whose queue
  has not moved for 5 s (setting) is interrupted (every runtime's interrupt); if it still does not
  move in 5 s more, it is **abandoned**: a new lane takes the connection as above. Go cannot kill
  a goroutine, so an abandoned lane's goroutine and memory are leaked until `/restart`, and the
  message says so.
- **Repeat.** Three lane restarts in 10 minutes start the world in safe mode: session only, world
  packages off, with a Re-enable button (as the per-package breach rule, one level up).
- **Never the client.** Main never waits on a lane beyond a Query deadline, so a dead lane costs
  main at most one deadline per Query in flight; Queries to a lane marked unresponsive fail at once
  with `lane_stopped`.

---

## 3. What it costs

**API surface that becomes asynchronous or bounded.**

| Surface | Change |
|---|---|
| TF `$[call()]` into a world package | bounded (100 ms default), `timeout` error |
| TF reads of world package state (`ui_get` with writes in flight, trigger lists, items) | Query, bounded |
| `/lua`, `/loadlua` in a world context | completes after the command returns |
| `wpmu.tf.eval` from a world package | asynchronous; errors arrive later |
| world -> extension `wpmu.call` | yields (Lua) or promise only (JS); new error `async_only` |
| world package access to main-owned objects | mirror reads, posted writes (eventually consistent, read-your-writes in the lane) |
| events between a world and global code | next turn instead of immediate |
| Mudlet `getLines` on lines before the current one | from the lane's copy of committed lines (exact, one hop behind main's screen) |

Unchanged and synchronous: everything inside one world (the Mudlet layer, Geyser, cairn.ui on
own objects, gmcp, triggers, item trees, stores, the world's Lua <-> JS calls); everything inside
main (TF, global scripts, the UI shell).

**The risk of reintroducing squatClientDaemon's races.** sCD had shared memory guarded by many
locks (19 mutexes in `pkg/engine`, a documented lock order, `ExecInCallback` for re-entry, 5+ race
fixes; 02). Lanes are built so those bugs cannot be written:

1. **Lanes share no mutable memory.** A message carries copies or frozen values; a mirror is an
   immutable value. No loop-owned package gains a mutex (the archtest already forbids them).
2. **One owner per object**, recorded on the object and asserted under `lanecheck`.
3. **One-way waiting** (2.4), enforced by API shape, so no lock order and no re-entry rules exist.
4. **Per-world order is total**: the lane is the sequencer for its world; main for display.
5. **One mode switch**: `lanes=inline` keeps the same messages on one goroutine. Every bug that
   appears only with `lanes=on` is an ownership bug the checks above should name.

What remains is ordinary message-passing cost: more message types (about 25), staleness to reason
about in mirrors, a harder debugger story (DevTools must show lanes, queue ages and messages in
flight), and a mode to keep tested. Memory: a loop and a goroutine per world (small); mirrors
share structure with the lane's values.

**What lanes do not fix.** TF is on main, so heavy TF triggers still delay every world. One world
with one heavy package is not faster, only isolated. If the measurements show the cost is in TF,
or in UI layout on main, lanes do not help.

---

## 4. Measurement plan, before building

Build the instruments first; they are worth having whatever is decided.

**Instruments (about 1 week, in `core` and wpmu).**

- Per loop item: the Source, its world (if any), its kind (line: TF stage, Lua stage, JS stage,
  display; GMCP; timer; UI relayout; head fan-out; Query) and its duration (`core.StopWatches`,
  `trigger/stats.go` already counts handler time per definition).
- **Line latency** per world: from the pump's `Inbox.Put` to the display commit; a histogram
  (p50, p99, p99.9).
- **Foreign delay** per line: the time a line of world B waited while the loop ran items
  attributed to other worlds. This is exactly what lanes would remove.
- Loop utilisation (busy fraction per second) and CPU per world.
- Exposed in `wpmu.stats`, DevTools, and a `--profile-lanes <file>` dump (JSON lines) for the
  harness.

**Scenarios** (fake game from `scripts/compat.py` and the corpus replay of 21, real clock):

| | Worlds | Load |
|---|---|---|
| S1 | Achaea with Achaean System (620 triggers) + GUIFlex + MDK's examples; and a plain TF world | IRE-style combat replay at 50, 200 and 500 lines/s with GMCP every line; the TF world at 20 lines/s |
| S2 | three busy worlds: arkadia (1,380 triggers), Achaean System, GUIFlex | 200 lines/s each |
| S3 | S1 plus a window resize every 2 s | GUIFlex and Geyser relayouts |
| S4 | pathological: one package whose handler takes 90 ms (under the soft limit) on every line | 20 lines/s |
| S5 | many quiet worlds: 20 worlds, packages loaded, 1 line/s each | idle cost |

Run on the owner's Mac and on a low-end machine (a 2-core Linux VM or a Raspberry Pi 4), with
recorded real sessions where the owner can provide them, else the synthetic replay.

**Thresholds that justify lanes** (proposed; the owner sets them):

- **T1:** in S1 or S2, foreign delay of a world's lines over **16 ms at p99** (one frame) or over
  **50 ms at p99.9**, on either machine.
- **T2:** the loop busy over **50%** in S2 on the low-end machine (one core near saturation with
  realistic load).
- **T3:** in S1 or S2 with real packages (not S4), soft overruns that delay another world by over
  **100 ms** more than once per hour of replay.

If none is met (for example foreign delay under 5 ms at p99 on the low-end machine), do not build
lanes; spend the effort on the cheaper fixes below and measure again when CMCP 0.3 packages or
heavier GUIs arrive. S4 alone never justifies lanes: limits handle it.

**Cheaper fixes to try first, in order:**

1. Faster world trigger matching: literal pre-filters (Aho-Corasick over each trigger's required
   substrings) before regexes; compile caching (pure Go, no ownership change).
2. Fair scheduling in `core.Loop`: a round-robin per world Source with a per-turn time slice, so
   a world's backlog cannot hold others longer than one item (cannot preempt one long handler).
3. Pre-matching on workers: match-only (2.1 step 2) is a pure function of the line and a frozen
   set of compiled patterns, so it can run on worker goroutines in parallel across worlds today.
   This alone uses several cores for the heaviest part of trigger-heavy systems and is reused by
   lanes if they are built.

---

## 5. Phased plan, if built

| Phase | Work | Size |
|---|---|---|
| P0 | Instruments and scenarios (section 4). The `scope` manifest field, install-record field and per-scope resolver output (needed for sandboxing regardless) | 1 week + 3 days |
| P1 | `core.Lane`, `LaneHandle`, `MainPort`, `Msg` types, `LaneState` mirror, `lanecheck`. Re-plumb wpmu's `internal/client` so every main <-> world interaction goes through them, with `lanes=inline` (every lane runs on main's loop). `make compat` 78/2/0, all tests, corpus unchanged | 3 to 4 weeks |
| P2 | Session and world package runtimes move to goroutine lanes behind the existing API (`lanes=on`, opt-in): `session.Session`, pump target, writer, decoders, the GMCP session, CMCP core, the world's Lua state and JS realms, its Registry, item trees, stores. The two-phase line pipeline. Compat in both modes | 3 weeks |
| P3 | World UI subtrees owned by lanes; `Geometry` in, `UIPatch` out; the compositor on main; head resync from mirrors | 3 weeks |
| P4 | Cross-boundary calls and events: Query-backed `call`, the Lua yield for world -> global calls, `async_only`, send fences, split event bus | 2 weeks |
| P5 | Failure isolation: recover and restart, adopt the connection, reseed from the mirror, hung-lane detection and abandonment, safe mode | 1 to 2 weeks |
| P6 | Soak, re-measure against T1 to T3, DevTools lane view, then make `lanes=on` the default | 1 to 2 weeks |

Total about 14 to 18 weeks. P0 stands alone; P1 is useful alone (it makes every world boundary
explicit and testable); stop after any phase if the measurements say so.

---

## 6. Open decisions for the owner

1. **Build at all**, gated on section 4: approve or change T1 to T3 (16 ms p99 / 50 ms p99.9
   foreign delay, 50% loop busy, 100 ms stalls per hour) and the two machines.
2. **Line pipeline**: the two-phase pipeline with lane pre-matching (recommended), or plain
   main-first (simpler, a round trip on every line of a world with packages).
3. **Who owns a world's screen and scrollback**: main (recommended: TF's history, paging and heads
   all follow one display order), or the lane.
4. **Deadlines**: main -> lane Query 50 ms; TF and global synchronous `call` into a world 100 ms;
   world -> main request 5 s; and whether a timed-out TF read returns an error (recommended) or the
   stale mirror value.
5. **World -> extension calls**: Lua `wpmu.call` yields the coroutine (looks synchronous;
   recommended), or every cross-boundary call is explicitly async.
6. **`/lua` typed in a world's context** runs in the world's lane (recommended, it is world code)
   or in the global state; and whether `/lua -g` names the global state.
7. **User-installed world packages run with user trust** in the lane (as the clarification
   states): confirm, and whether they may hold `public` exports.
8. **Extensions with `"scope": "world"`** (one copy per world, as `cmcp-0.2`): allowed for any
   extension, or only built-ins.
9. **Lane restart policy**: 5 s + 5 s hang detection, three restarts in 10 minutes to safe mode,
   GMCP reseeded from main's mirror.
10. **Defaults**: `lanes=inline` until P6, then `lanes=on`; whether `lanes=inline` stays as a
    permanent setting (for debugging and for very small machines).
11. **Fix first**: try the cheaper fixes of section 4 (pre-filters, fair scheduling, pre-matching
    on workers) before P1, or proceed straight to lanes if T1 to T3 are met by a wide margin.
