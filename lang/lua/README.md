# lang/lua

The Lua 5.1 binding (gopher-lua). Design: `docs/design/07-lua-mudlet.md`; conversion step 4 of
`docs/design/02-concurrency.md`.

## Where it came from

Moved from squatClientDaemon `pkg/lua` (at 7204097) with its tests and the example scripts
(`testdata/`). squatClientDaemon keeps its own copy until it retires; this one is not wired into
wpmu yet (a later step does that, after sessions and the trigger dispatch exist in the engine).

## What changed in the move

- **No lock.** The Runtime is loop-owned (core.Loop). `ExecInCallback` is gone: TF's `/lua`,
  reached from `wpmu.tf`, is an ordinary nested call sharing the outer call's budget.
- **One state per world.** `Worlds` holds a Runtime per world; scripts and packages each run in
  their own environment inside it.
- **Limits.** Wall-clock limits come from `core.Watchdog` per kind of call (`Options.Limits`,
  default `core.DefaultLimits`); the instruction budget (now 50 M) and heap ceiling stay.
- **PCRE.** Trigger, alias and `wpmu.regex` patterns use gtfparser/pcre instead of Go's RE2:
  backreferences and lookaround work.
- **Names.** The global is `wpmu`; `squat` is a **deprecated** alias of the same table so
  squatClient scripts keep working. It will be removed in a later release.
- **Host** is split into `Output`, `World`, `Files` and `TF`, in lang/tf's style. `Files` is what
  the vfs package will implement; `TF` is satisfied by lang/tf without an import between them.

## The engine's dispatch

`Matcher` is Lua's stage in waypointmu/trigger (decision C14): the Registry runs TF, then Lua, then
JS; Lua keeps its own rule table, sees an earlier stage's gag as `line.gagged`, and its gag and
changed spans act on the shared Cursor. At the send boundary (`Registry.AtSend`) Lua aliases run
through `OnInput`; a handled line is consumed. Worlds with no Runtime are skipped.

## Extensions and loading

- `Extension` (ext.go) is how a layer builds on a Runtime: it installs globals (again after each
  Reload), may run the world's scripts in its own environment (`ScriptEnver`), and gets a stage for
  lines (`LineEdit`: restyled spans, a gag, lines shown after), typed input and events. The Mudlet
  layer (`mudlet/`) is the first. `SpanCursor` and `LineAppender` let a head's cursor carry styled
  spans and extra lines through the trigger dispatch.
- `Load` compiles every chunk: it works around two gopher-lua v1.1.2 compiler faults (a generic
  for with fewer than three expressions, a numeric for over numeric strings); see load.go.

## Still to build (07-lua-mudlet.md)

- Mudlet environments: one shared world global table for Mudlet packages, with a thin proxy
  environment per package that records its owner (section 1); native packages keep private
  environments as today.
- Client extensions in Lua: their own state outside every world.
- The rest of the Mudlet compatibility layer (section 3; phase 1 is in `mudlet/`, see
  docs/design/14-mudlet-functions.md): permanent trigger tree semantics (chains, filters,
  multi-line, fire length, groups), miniconsoles and Geyser on the widget standard, media, `db:`
  on SQLite, the mapper, HTTP (lpeg absent; LuLPeg later).
- `.mpackage` / `.xml` / muddler loading and `Client.GUI` (sections 4 and 5).
- Memory per world (`script_memory`, 64 MiB) and the three-breaches-in-60-s package disable (C7).
- Blocking work (HTTP, large db queries) through core.Async, resuming the coroutine on the loop.
