# TinyFugue engine: implementation notes

Status: written 2026-12-15 from code and design documents. Items marked "not verified" were not checked; the `lang/tf` Go tests could not be run (the Go build cache was damaged when the disk filled during the session).

## Wiring

| Layer | What it does | Source |
|---|---|---|
| `gtfparser` (separate module, pinned tag) | Every TF meaning: parser, expressions, macros, triggers, hooks, world database, history, `/repeat` and `/quote` processes, `/log`, limits, policy, PCRE-compatible regexps. Does no I/O of its own except `/sh` and files. | `docs/design/08-tf-split.md`, `gtfparser/README.md` |
| `lang/tf` | The one host that answers gtfparser's optional host interfaces (Host, EchoHost, WorldHost, ConnectHost, FgHost, SocketHost, IdleHost, TermHost, KeyHost, Notifier, HelpHost, MoreHost, WindowHost, LineHost, PromptHost, LimitHost, AttrEchoHost, HookDisplayHost, WorldInfoHost) with compile-time assertions. Built with `h := tf.NewHost(client); in := gtfparser.New(h, ...); h.Attach(in)`. | `lang/tf/README.md`, `lang/tf/host.go` |
| `tf.Client` | What the embedding program provides: `Output`, `Sessions`, `Terminal` primitives keyed by world name. The browser client implements it in `waypointmu-web/internal/webtf`. | `lang/tf/client.go`, `webtf/webtf.go:4-9` |
| `lang/tf/boot` | Boot layer: reads the ledger into `%wpstate_*`, loads `stdlib.tf` (step `tflib`) and the cairn-tf entry point, provides `/lib /wpask /wpstate /wpmu_boot /ext`, then runs the startup files. | `lang/tf/boot/boot.go` |

Everything runs on the engine loop (`core.Loop`), so there are no locks; `webtf.Client` is documented as not safe for concurrent use.

## Reaching the common ABI

`wpmu.tf.eval(code)` and `wpmu.tf.var(name)` from Lua and JS run the code in the interpreter on the loop (`in.ExecAs(origin, code)`); TF calls Lua and JS through the `/lua` and `/js` extension commands, on the same loop. Package-registered client commands appear as TF commands; names that shadow TF's are refused (design 08, "What each language sees of TF"). The `/lua` and `/js` implementations were not read for this page (not verified).

## Principals and origins

`user` maps to no restriction, a remote head to `peer:<device>`, a package to `pkg:<id>` at file-restricted level. Shell (`/sh`, `/quote !`, `tfopen "p"`) is allowed for `user` only (design 08, "Principals and origins"; implementation not re-read).

## Line processing and trigger order

TF is stage 3a of the line pipeline. For each game line `Matcher.Dispatch` builds the attribute string and calls `in.ProcessText`; gtfparser applies priorities, fall-through, chance (`-c`), shots (`-n`), `-w`/`-T`, hilites and `/substitute`, and runs the bodies. The result is then applied to the line: substituted text replaces the spans, attributes paint, gag marks the line gagged, and bell/nolog/nohistory/noactivity become line tags. A background world with matches fires `BGTRIG`. Lua and JS run after TF and see its result, gagged or not. (design 08, "TF triggers keep TF's exact results"; the claim that this is current code was not re-checked against `lang/tf`.)

Observed with the batch runner (`gtfrun`, stock library loaded), 2026-12-15:

- Of two triggers matching the same line, the higher priority runs alone unless `-F` (fall-through) is used: `-p5 foo*` and `-p9 foo*` printed only "high".
- `-n2` (shots) ran the body for the first two lines only.
- `-ag` marks the line gagged; its body still runs.

## Engine events to TF hooks

CONNECT/CONFAIL/ICONFAIL/LOGIN/DISCONNECT, SEND, ACTIVITY/BGTEXT/BGTRIG, WORLD, RESIZE, GMCP/MSDP/ATCP/OPTION102, PROMPT, SIGHUP..., plus client events `SQUAT_*`, `HEAD_*`, `WPMU_BOOT_DONE`, `WORLD_READY`. Hook arguments and default messages are gtfparser's, so `% Connecting to...` keeps TF's wording (design 08 table; `boot.go` constants).

## Worlds: `tiny.world` and `/addworld`

`/addworld` and `/saveworld` live in gtfparser (world database, source of truth). The browser client keeps worlds in `~/tiny.world` (virtual path `/home/waypoint/tiny.world`), one `/addworld` line each:

    /addworld [-Ttype] [-x] [-s<src>] [-g<game_type>] [-i<id>] [-n<display name>] [-o<key>=<value>] name [char pass] host port [file]

The older two-line spelling (an `addworld()` call plus `/worldset`) is still read; lines the parser does not understand and comments are written back unchanged; the file is read, never run. `-g`, `-i`, `-n`, `-o` carry fields TF has no slot for and are WaypointMU additions. Source: `waypointmu-web/internal/webworlds/webworlds.go:1-40`; tests `TestFirstRun`, `TestHandEdits`, `TestOneLineWorlds`, `TestMoveLosesNothing` in `webworlds_test.go` (not re-run). The desktop parser is `defaultworlds` (seeds `tiny.world` in the home folder on first run, `defaultworlds/defaultworlds.go:53-65`); its switch handling was not compared with the web one (not verified).

## Timers, `/repeat`, `/quote`

gtfparser's `Runner` is not used by WaypointMU; `core.Loop` drives `RunDue`/`NextDue` on the engine clock (design 08). In the batch runner a `/repeat -0:00:01 1 ...` did not fire before the script ended (no clock is run), which is expected. `/quote` limits: not verified.

## Limits and runaway scripts

`gtfparser.Limits` (`limits.go`): `MaxRecur` (default 100 nested macro calls), `MaxInstr` (1,000,000 statements per top-level execution), `MaxLoadDeep` (32 nested `/load`), `MaxOutput`, `MaxString` (16 MiB). Scripts may lower `max_recur`/`max_instr` but not exceed the host ceilings. `Interp.Interrupt()` stops a running script (goroutine-safe). Verified with `gtfrun`: a recursive macro printed `% loop: recursion count exceeded %max_recur (100)`; `/while (1) /test 1` printed `% inf: instruction count exceeded %max_instr (1000000).` and the script continued. What limits wpmu configures at construction (`WithLimits`) was not found in the files read (not verified).

## Web client

The browser build has no raw sockets: connections go through the relay (`wpmu_relay`), and `webtf` gives TF's `/connect`, `/dc`, `/fg` real sessions (`webtf.go` header; `TestDisconnectAndReconnect`, `TestTwoWorldsAndBackground` in `webtf_test.go`, not re-run). Whether `/connect` to an arbitrary host is allowed depends on relay policy (not verified). Startup loads system files with the `tf-lib` package folder as base, then user files with `/home/waypoint` as base (`waypointmu-web/cmd/wpmu-web/main.go:270-310`). User file paths go through the virtual file system (`webtf/fs.go`: whole-file writes flushed on close).

## Performance

`gtfparser/docs/Concurrency-and-Performance.md` compares speed with the C client and says the C implementation is currently faster on triggers ("a faster trigger index is being worked on", line 77). I did not run `scripts/bench.py` (it needs real tf).

## Tests

| Test | How to run | Needs |
|---|---|---|
| Library macro table (747 macros equal real tf's) | `GTF_TF_LIB=<tf-lib files dir> go test -run TestLibraryMacroTable .` in gtfparser | the library dir; passed 2026-12-15 |
| Differential corpus | `python3 scripts/difftest.py testdata/cases/*.tf` | a built real `tf` (`TFREF_DIR`); not run |
| gtfparser unit tests | `go test -race ./...` | nothing; not run in full |
| `lang/tf`, `lang/tf/boot` | `GOWORK=off go test ./lang/tf/...` | not run (build cache damaged) |
| Web TF | `go test ./internal/webtf ./internal/webworlds` in waypointmu-web | not run |

Mudlet tests are never part of the TF tests.

## Recent/upcoming changes

- gtfparser has uncommitted work (`commands.go hostfuncs.go interp.go match.go proc.go timefuncs.go worlds.go`, new `fs.go`); the file-host/virtual-file seam may change.
- Pending ports (`lang/tf/README.md`): event bus for GUI heads, `/log` into the logs directory, `/version` wording; gtfparser v0.0.14 items (client hook events, `/localecho` handshake, `FileHost`) were planned; current tag is v0.0.24.
- The package host (tf-lib installation) is being changed by other work.
