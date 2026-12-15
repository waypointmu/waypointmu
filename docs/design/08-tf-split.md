# TF split: what moves to the Client API

Status (updated 2026-12-15): `go.mod` pins gtfparser v0.0.24; the v0.0.14 release named below has long been superseded. The pending items are listed in `lang/tf/README.md` (event bus for GUI heads, `/log` into the logs directory, `/version` wording, `FileHost` over vfs). Original status line, approved 2026-12-02. Step 3 in progress: `lang/tf.Host` (the host adapter from gtf's hosts.go) is in waypointmu v0.0.8 and wpmu uses it; the line pipeline, input, restart carry and the v0.0.14 items follow (lang/tf/README.md).

## gtfparser keeps every TF meaning; waypointmu owns every side effect

Almost nothing moves *out of* gtfparser. What moves is the glue: gtf's adapter (`internal/client`), the TF reference because gtf branched first and stayed TF-exact, becomes `waypointmu/lang/tf`, answering gtfparser's existing host interfaces with Client API services. squatClientDaemon's `tfengine` is retired; only features gtf lacks are ported. gtfparser needs one small release, and the existing TinyFugue harness, at today's baseline, gates every step.

```
+---------------------------------------------+   host        +------------+      +------------------------------+
| gtfparser (GitHub, tagged)                  |   interfaces  |  lang/tf   |      | waypointmu                   |
|  language: expressions, substitution, macros|  - - - - - -> | one adapter| ---> |  session: connect, send, echo|
|  triggers, hooks, priorities, fall-through  |               | (replaces  |      |  line: spans, cursor, gag    |
|  world database, /saveworld, world_info()   |               |  2 today)  |      |  world.Book over the TF DB   |
|  status-line model, key bindings, input buf |               +------------+      |  head: status, more, prompts |
|  history and /recall, /limit, attributes    |                                   |  gmcp, media (bell), event   |
|  /repeat /quote processes, streams, /log    |                                   |  vfs, perm (origins)         |
|  policy and origins, state export, pcre     |                                   |  core.Loop timers            |
| decides what TF means; does no I/O of its   |                                   +------------------------------+
| own except /sh and files                    |
+---------------------------------------------+
```

- **No TF semantics move:** every rule TF defines stays in gtfparser.
- **gtf's adapter becomes lang/tf:** sCD tfengine retired; its missing features ported.
- **One gtfparser release:** v0.0.14: hooks, echo, files.
- **Gate:** wpmu's compatibility gate: gtf at `dc4b40a` goldens, `testdata/compat/deviations.txt` for intended differences (see below).

## The line between them

**If stock TinyFugue would print, store or decide it differently when it changes, it belongs to gtfparser.** If it touches a socket, a screen, a file outside the user's own TF files, another language or another device, it belongs to waypointmu, reached through a host interface gtfparser already defines.

That makes the split mostly a move of glue code, not of TF code. gtfparser already delegates sockets, display, prompts, status drawing, paging and key codes through about 20 optional host interfaces (`host.go`, `terminal.go`, `triggers.go`, `limit.go`, `attrs.go`, `hooks_fire.go`). Today two programs implement them twice: gtf directly in `internal/client/hosts.go`, squatClientDaemon through its own second interface `tfengine.Host` plus an adapter `corehost.go`.

### Decisions in this document

- gtfparser's host interfaces are the contract and are kept as they are. No new "v2 host" interface.
- `waypointmu/lang/tf` is the only implementation, built from gtf's `internal/client` (`hosts.go`, `glue.go`, `session.go`, `keys.go`, `attrs.go`, `restart*.go`). Where gtf and squatClientDaemon differ, gtf wins. From sCD's `pkg/tfengine` only what gtf lacks is ported: the multi-session event bus for GUI heads, `/log` into the logs directory, and the `/version` wording. `tfengine.Host` is deleted (R1).
- gtfparser's own input editor (`in.Input()`, wired in gtf at `client.go:161`) stays the input line of wpmu's TUI and the input path for typed lines from every head; gtf's `/restart` state carry is kept.
- TF macros (triggers, hooks, bindings) live only in gtfparser's macro table; lang/tf registers no per-macro entries in `trigger.Registry`.
- gtfparser's `Runner` stays for other embedders (`gtfrun`), but waypointmu does not use it: `core.Loop` drives `RunDue`/`NextDue`.
- The world database stays inside gtfparser; `world.Book` uses its existing API. No standalone export.
- The gate is the compatibility gate in wpmu (`make compat`, `scripts/compat.py`, `testdata/compat`): wpmu must print exactly what **gtf at commit `dc4b40a`** (gtf when the overhaul started) printed for every case, apart from the documented `testdata/compat/deviations.txt`. That baseline is the owner's ruling; stock TinyFugue is not the gate. gtfparser's own `scripts/difftest.py` against real tf stays gtfparser's internal test (see "The compatibility gate" below).

## Inventory: every gtfparser subsystem, and the glue around it

Side: **stays** in gtfparser untouched; **host** = stays, calls the Client API through a host interface lang/tf implements; **moves** to waypointmu.

| Subsystem | Files | Side | Why | TF risk |
|---|---|---|---|---|
| Language: parser, substitution, expressions, values, control flow | interp.go, compile.go, expr.go, value.go, call.go, special\*.go, opts.go | stays | The language itself | high if touched; untouched |
| Macros and /def, getopts | macro.go, commands.go, glob.go | stays | TF semantics: numbering, options, /list output | high; untouched |
| Builtin functions | funcs.go, strfuncs.go, timefuncs.go, nativelib\*.go, zbuiltins.go | stays | Pure TF; clock via Interp.Now | low |
| Triggers and matching | triggers.go, match.go, regex.go | stays | Priorities, fall-through, shots, hilites; Lua reuses the PCRE engine directly | high: the 99% lives here |
| Hooks | hooks.go, hooks_fire.go | host | Events come from the engine; lang/tf fires them; client events via v0.0.14 | medium: event timing |
| World database | worlds.go | stays | Source of truth; world.Book wraps it | medium: field round-trip |
| Connection commands (/connect /dc /fg /listsockets, is_open) | worlds.go, misc_state.go | host | Commands stay; sockets are session | medium: error wording |
| /localecho, %kecho, %mecho, %qecho, /beep | terminal.go | host | Decision in TF, effect in session and media; v0.0.14 echo handshake | medium |
| Status-line model | status.go | host | TF fields and format stay; heads draw rows | medium: feel suite checks it |
| Paging, visual mode, window size | terminal.go | host | MoreHost and friends answered by the TUI head | medium: feel suite checks it |
| Key bindings, input buffer, kbfuncs | keys.go, inputbuf.go | stays | TF editing; the TUI head drives it; suspended while a workspace has focus | medium |
| History and /recall | history.go | stays | TF per-world history; engine scrollback is separate | low |
| /limit | limit.go | host | Filter is TF's; display stage asks LimitHost | low |
| Attributes and @{} markup | attrs.go | stays | lang/tf converts to line.Span | low |
| /repeat, /quote processes | proc.go | host | Scheduled on core.Loop via RunDue/NextDue; Runner unused | medium: timing under fake clock |
| Shell (/sh, /quote !, tfopen "p") | proc.go, streams.go, zbuiltins.go | stays | gtfparser code behind OpShell; user only | low |
| Files (/log, tfopen, /save\*, state logs) | logging.go, streams.go, match.go, timefuncs.go, state_sections.go | host | v0.0.14 FileHost over vfs | low |
| Policy and origins | policy.go, origin.go, limits.go | stays | lang/tf maps principals to origins | low |
| State export (/restart carry) | saveload.go, state\*.go | stays | wpmu /restart keeps working | low |
| Runner (actor) | runner.go | stays | Kept for gtfrun; waypointmu uses core.Loop | low |
| Extension and registry | extension.go, registry.go | stays | How lang/tf adds client commands | low |
| gtf adapter | gtf internal/client/hosts.go, glue.go, attrs.go, session.go (hook firing), keys.go, restart\*.go | moves | Becomes lang/tf: the reference (R1) | medium |
| sCD adapter | sCD pkg/tfengine/\*, pkg/engine/host_tf.go | retired | Not merged; only the features gtf lacks are ported (event bus for GUI heads, /log in the logs directory, /version wording); tfengine.Host deleted | medium |
| Sending, sockets, display, prompts, NAWS, bell, notifications, GMCP data | host implementations in gtf and sCD | moves | Client API: session, line, head, media, gmcp | low |

## The host interface lang/tf implements

One struct answers every gtfparser host interface. Compile-time assertions make a missing method a build error instead of a silent "not supported by this client". Each method is a thin call into a waypointmu service; everything runs on `core.Loop`, so there are no locks and no `ExecInCallback`.

```go
package tf // github.com/waypointmu/waypointmu/lang/tf

import (
	"github.com/waypointmu/gtfparser"
	wp "github.com/waypointmu/waypointmu"
)

// host is the single gtfparser host, built from gtf's internal/client/hosts.go
// (the TF reference). squatClientDaemon's tfengine.Host and corehost.go are retired.
type host struct {
	e    *wp.Engine
	in   *gtfparser.Interp
	tui  *teeHead // the local TUI head when there is one (wpmu); nil in the WaypointMU Client and wpmu --headless
}

var (
	_ gtfparser.Host            = (*host)(nil) // Echo, Send
	_ gtfparser.EchoHost        = (*host)(nil) // /echo -w -a -p
	_ gtfparser.AttrEchoHost    = (*host)(nil)
	_ gtfparser.HookDisplayHost = (*host)(nil) // hook default messages ("% Connecting...")
	_ gtfparser.WorldHost       = (*host)(nil) // /connect /dc /fg
	_ gtfparser.ConnectHost     = (*host)(nil)
	_ gtfparser.FgHost          = (*host)(nil)
	_ gtfparser.SocketHost      = (*host)(nil) // /listsockets, nactive()
	_ gtfparser.WorldInfoHost   = (*host)(nil) // xworld, /def -T -w
	_ gtfparser.IdleHost        = (*host)(nil)
	_ gtfparser.TermHost        = (*host)(nil) // columns() lines()
	_ gtfparser.WindowHost      = (*host)(nil)
	_ gtfparser.MoreHost        = (*host)(nil) // paging: the TUI head only
	_ gtfparser.VisualHost      = (*host)(nil)
	_ gtfparser.TTYHost         = (*host)(nil)
	_ gtfparser.KeyHost         = (*host)(nil)
	_ gtfparser.LineHost        = (*host)(nil) // /recall output, /quote -dsend display
	_ gtfparser.PromptHost      = (*host)(nil)
	_ gtfparser.StatusHost      = (*host)(nil) // status fields the client fills (@world, @clock...)
	_ gtfparser.LimitHost       = (*host)(nil)
	_ gtfparser.HelpHost        = (*host)(nil)
	_ gtfparser.RebootHost      = (*host)(nil) // gtf /restart carry
	_ gtfparser.Notifier        = (*host)(nil) // beep, localecho, kecho, status, world, log...
	_ gtfparser.FileHost        = (*host)(nil) // new in v0.0.14
)

// Examples of the mapping (each method is a few lines).

func (h *host) Send(world, text string) bool {
	s, ok := h.e.Sessions().ByWorld(world) // "" = foreground
	if !ok {
		return false
	}
	return s.Send(text, session.SendOptions{Origin: h.principal()}) == nil
}

func (h *host) EchoAttr(a gtfparser.AttrString) {
	h.session().Print(line.Line{Spans: spansFrom(a), Origin: line.Local}) // attrs.go
}

func (h *host) Connected(world string) bool {
	s, ok := h.e.Sessions().ByWorld(world)
	return ok && s.State() == session.Connected
}

func (h *host) MorePaused(world string) bool {
	if h.tui == nil {
		return false // GUI and headless have their own scroll-pause; TF's more is a TUI feature
	}
	return h.tui.MorePaused(world)
}

func (h *host) Notify(ev gtfparser.Event) {
	switch ev.Kind {
	case "localecho": // v0.0.14: ("localecho", world, "request", "on"|"off")
		s, _ := h.e.Sessions().ByWorld(ev.Args[0])
		s.RequestEcho(ev.Args[2] == "on") // the state follows the server's answer
	case "kecho":
		h.e.Sessions().SetKEcho(ev.Args[0] == "on")
	case "beep":
		h.e.Media().Bell()
	case "world", "renameworld":
		h.e.Worlds().Changed(ev) // world.Book re-reads the record and raises world.*
	case "status":
		h.e.Heads().Status(h.statusRows())
	}
}
```

lang/tf also implements the `KeySuspender` hook from 03: while a workspace has focus in wpmu, TF key bindings are suspended and keys go to the workspace; they are restored when it closes or loses focus.

### What each language sees of TF

- Lua and JS call `wpmu.tf.eval(code)` and `wpmu.tf.var(name)`; lang/tf runs it with `in.ExecAs(origin, code)` on the loop.
- TF calls into Lua and JS with `/lua` and `/js`, extension commands lang/tf installs. Both run on the same loop, directly: today's `ExecInCallback` deadlock workaround disappears.
- Client commands registered by packages and extensions (`wpmu.commands.add`, 03) appear as TF commands; registration refuses names that shadow TinyFugue's.

### Principals and origins

lang/tf maps each `perm.Principal` to a gtfparser origin string: `user` -> none (unrestricted, exactly TF), a remote head -> `peer:<device>` at the level its role allows, a package -> `pkg:<id>` at `RestrictFile`. gtfparser's `Policy` asks lang/tf, which asks `perm`. Shell (`/sh`, `/quote !`, `tfopen "p"`) stays gtfparser's own code, allowed for `user` only.

## gtfparser changes: one release, v0.0.14

Client hook events, the confirmed `/localecho` and `FileHost` ship together as one release, so every consumer bumps once (Q-TFS5). It follows the repo's rule: one `CORE-CHANGES.md` entry, `difftest.py` green, the golden library table (747 macros) unchanged, and no change visible to a script that doesn't use the new API.

### Client hook events and the echo handshake

```go
// Extension gains client-defined hook events. They are optional:
// /def -h<NAME> refuses them until the client registers them, exactly
// as tf refuses ATCP or GMCP when built without them.
type Extension struct {
	// ... existing fields ...
	HookEvents []HookEventInfo // Name must not collide with tf's table
}

// /localecho no longer changes state itself. It notifies
// ("localecho", world, "request", "on"|"off"); the host negotiates and
// reports what the server agreed:
func (in *Interp) ConfirmLocalEcho(world string, on bool)
// LocalEcho(world) keeps answering from the confirmed state, as tf does.
```

- Lets lang/tf add `HEAD_ATTACH`, `HEAD_DETACH`, `HEAD_DISPLAY` (05) without a gtfparser release per event. `SQUAT_CONNECT`, `SQUAT_DISCONNECT`, `SQUAT_PAIR` stay as they are.
- Fixes the gap left by today's echo change: gtfparser records the state before the server answers.

### One door for TF's own files (same release)

```go
// FileHost, when the host implements it, opens every file gtfparser
// opens: /log, tfopen(), /save*, state-export logs, /quote '"file'.
// Without it gtfparser keeps using the os package, as today.
type FileHost interface {
	OpenFile(name string, flag int, perm fs.FileMode) (io.ReadWriteCloser, error)
	Stat(name string) (fs.FileInfo, error)
}
```

- Seven call sites today (`logging.go:270`, `match.go:353`, `streams.go:99,101`, `timefuncs.go:300`, `state_sections.go:763,965`).
- lang/tf answers with the user's `vfs` rooted at the home folder for `user`, and the private folder for any other origin. Paths and messages stay TF's.
- Shell stays as gtfparser code behind `OpShell`; it is not routed.

Not needed: a clock (`Interp.Now` already exists), a scheduler (`RunDue`/`NextDue` exist), an interrupt (`Interp.Interrupt` is goroutine-safe), world events (`"world"` and `"renameworld"` notifications exist).

## TF triggers keep TF's exact results

TF is stage 3a of the line pipeline. lang/tf's `Matcher.Dispatch` ignores the registry's defs and does what gtf does today:

1. Build `LineInput{Line: attrString(spans), World: w}` and call `in.ProcessText`. gtfparser applies priorities, fall-through, `-c` chance, shots, `-w`/`-T`, hilites and `/substitute`, and runs the bodies, exactly as now.
2. Apply the `LineResult` to the cursor: `Substituted` replaces the spans with `Line`; attributes paint; `Gag` marks the line gagged; `Bell`, `NoLog`, `NoHistory`, `NoActivity` become line tags the later stages honour.
3. If the world is in the background and `Count > 0`, fire `BGTRIG`, as TF does.
4. Lua and JS run next and see TF's result, gagged or not. Nothing they do changes what TF matched or ran.

Prompts take the same route with `-hPROMPT` semantics and `/prompt`. With only TF loaded the pipeline is exactly today's gtf, which is what the gate measures.

### Engine events -> TF hooks

| Engine event | TF hook fired by lang/tf |
|---|---|
| session.connecting / failed | CONNECT (after), CONFAIL, ICONFAIL |
| session.connected, login sent | CONNECT, LOGIN |
| session.disconnected | DISCONNECT |
| plain typed line about to be sent | SEND (inside TF's own input path) |
| background text | ACTIVITY, BGTEXT, BGTRIG |
| foreground changed | WORLD |
| display.changed (size) | RESIZE |
| gmcp.\* / msdp / atcp / option 102 | GMCP, MSDP, ATCP, OPTION102 (enabled with EnableHookEvents) |
| prompt line | PROMPT |
| squatter device events | SQUAT_CONNECT, SQUAT_DISCONNECT, SQUAT_PAIR |
| head.attached / detached / display | HEAD_ATTACH, HEAD_DETACH, HEAD_DISPLAY (v0.0.14) |
| signals (wpmu process) | SIGHUP, SIGTERM, SIGUSR1, SIGUSR2 |

Hook arguments and default messages are gtfparser's (`HookEvents()`), so "% Connecting to..." keeps TF's wording.

## Typed input: TF's path first, aliases at the send boundary

C14. Every typed line, from any head, enters gtfparser exactly as in gtf today, so TF's path stays byte-identical and the 99% gate cannot move:

1. A line that starts with TF's command character (`/`) runs in TF.
2. Any other line goes through TF's input path: `%kecho` echo, history, `SEND` hooks (a `-ag` SEND hook can swallow it).
3. At the send boundary (`Host.Send`, gtf's `hosts.go:159`), Lua aliases and then JS aliases see the line; a matching alias consumes it unless it sends.
4. Whatever is left goes to the world.

```
gtfparser input -> TF SEND hooks -> [Host.Send boundary] Lua aliases -> JS aliases -> world
      |
      +-- / commands: TF only
```

With only TF loaded this is exactly TF. A Mudlet user without TF SEND hooks sees the raw line in Lua; Mudlet aliases whose pattern starts with `/` never fire (a documented difference in 07).

### Key bindings and the input line

- The TUI head owns gtfparser's input buffer: `/bind`, `/dokey`, kbfuncs, `%isize`, history keys keep TF behaviour (`keys.go`, `inputbuf.go`).
- The GUI head keeps its own text editing, but a submitted line enters through gtfparser's input path like every other head's. TF's `/input` inserts into the GUI editor through the host; TF key bindings apply to keys the GUI forwards as key events, not to its text editing.
- A remote head's typed line arrives as input from that head and takes the same route, under the head's origin.
- While a workspace has focus, its key map wins and TF key bindings are suspended (`KeySuspender`); the peek key returns to the game screen.

## Worlds: gtfparser's database is the source

- `world.Book` reads and writes through the Interp's existing API: `Worlds()`, `World()`, `PutWorld()`, `DeleteWorld()`, `RenameWorld()`, `WorldDefinitions()`, `WorldFile()`. It follows changes from `/addworld` and `/unworld` through the `"world"` and `"renameworld"` notifications. Revisions (`Rev`) come from gtfparser.
- Fields TF has no slot for (group, notes, route, layout, game type, per-world settings) live in `world.Book` beside the record, keyed by world name, and follow renames.

### Both formats, without changing TF's

| File | Holds | Read by |
|---|---|---|
| TF world file (`WORLDFILE`) | stock `/test addworld(...)` lines, passwords as TF stores them | `/loadworld` (TF's stdlib macro, a `/load`), stock TF |
| `~/.wpmu/worldsets.tf` | extra fields as `/worldset` commands (06) | wpmu's rc file (`~/.wpmurc`) |
| `worlds.json` | every field; passwords in the keychain | WaypointMU Client |

`/loadworld` is a stdlib macro that `/load`s the file, so comment lines never reach the Book: extras go in `/worldset` lines instead. Importing a TF world file into the WaypointMU Client runs it through gtfparser under an `import:worlds` origin at `RestrictFile` (no shell, no files), then moves passwords to the keychain. wpmu imports worlds.json with `/worldimport`. `/worldimport` and `/worldset` keep these names, with no prefix: stock TF has neither (Q-TFS4).

### rc files and the data folder (N2)

wpmu reads `~/.tfrc` first, as TF does, then `~/.wpmurc`, both after cairn-tf and tf-lib ("Startup: TF is the boot layer" below). If `~/.wpmurc` is missing and `~/.gtfrc` exists, it reads `~/.gtfrc` and prints one notice suggesting the rename. On first start, if `~/.wpmu/` is missing and `~/.gtf/` exists, it is copied, never moved.

## The wpmu compatibility gate (owner ruling, 2026-12-02)

Cases that start with `;;compat-server` run against a scripted telnet game in the harness (`scripts/compat.py`, `FakeGame`): it agrees to every ECHO request and its log of what it received is part of the output. `client_localecho_server` uses it for /localecho.

The refactor is gated against **gtf as it was when the overhaul started**, not stock TinyFugue: wpmu must print exactly what **gtf at commit `dc4b40a`** printed. `wpmu/scripts/compat.py` runs every case in `wpmu/testdata/compat/cases` (gtfparser's `testdata/cases` and `cases2`, plus `client_*.tf` cases for worlds, kecho and /localecho, hooks, the status line, bindings, client variables and identity) through the client in a pty and compares it with the goldens in `testdata/compat/golden`, recorded from that baseline binary. Intended differences are listed in `testdata/compat/deviations.txt` with a reason (today: the program name and the `wpmu/` library path, both from the rename); anything else fails. It runs as `make compat` and the `compat` GitHub Actions workflow in wpmu. Stock TinyFugue is not part of this gate; the gtfparser-level harness below stays as gtfparser's own check.

## gtfparser's own harness (not the overhaul gate)

gtfparser keeps its own interpreter test against real tf; it guards gtfparser releases, while the overhaul is gated by wpmu's `make compat` above: `scripts/difftest.py` drives real `tf` in a pseudo-terminal and `gtfrun` side by side over `testdata/cases` (68 scripts) and `testdata/cases2`; `testdata/deviations` holds the accepted differences; the golden library table checks the 747 stdlib macros; `github.com/waypointmu/go-pcre` has its own differential and fuzz suite.

- **gtfparser's bar:** its results must not regress across gtfparser releases, and agreement stays at least 99%. Every accepted difference has a case in `testdata/deviations` and a row in `docs/deliberate-differences.md`; any new difference fails.
- **Follow-up, CI:** a GitHub Actions job in gtfparser and in wpmu that runs `difftest.py`, `GTF_TF_LIB=$TF_LIB go test -race .` and `doccheck.py` on every change. No CI runs it today.
- **Follow-up, oracle (Q-TFS1):** pin stock TinyFugue built from `~/mush/clients/tinyfugue` at `42a33ea^`, the last commit before the squat patches, as a UTF-8 (WIDECHAR) build (`scripts/pcre_build_tfwide.sh` in the go-pcre repository), cached by commit, after confirming its commits past 5.0b8 are bug fixes only; that list is recorded in the harness README. The patched TF never serves as the oracle.

### The feel suite (wpmu)

Script output isn't the whole of TF. wpmu adds `testdata/feel/`: interactive scenarios run in gtf@`dc4b40a` (goldens) and in wpmu in a pseudo-terminal of fixed size, screens captured with `cmd/vtdump` and compared cell by cell after masking the clock.

- status line after connect, activity, `/fg`;
- `--More--` paging and its keys;
- input editing: `^A ^E ^W ^U`, history `^P ^N`, `/dokey`;
- `%visual` on and off, `%wrap`, `%wrapsize`, `%wrapspace`;
- % messages and warnings, `/beep`, `/recall`.

Same rule: zero undocumented differences.

## Startup: TF is the boot layer (cairn-tf)

Status: R6a (01-decisions.md), owner 2026-12-03.

In both clients TF script is the platform's boot layer. The binaries know one thing about start-up: how to find and load WaypointMU's own TF standard library, **cairn-tf**. Its entry point brings the whole platform up: it checks the libraries and asks about missing ones, loads them, and then hands over to the person's startup files. Which libraries to check, when to ask, what to load and in what order is TF in that library, so it changes with a library release, not a client release (R6). cairn-tf is the TF member of the cairn family (16: `cairn` for Lua and JS, `cairn-tf` for TF). It is a signed waypointmu-libs release like tf-lib, listed in the registry (`kind: "library"`) and in both clients' `libNeeds` (`cairn-tf ^0.1.0`).

| File (cairn-tf) | Loaded by | Holds |
|---|---|---|
| `stdlib.wpmu-tui.tf` | wpmu | the terminal entry point: the shared logic, then `cairn-kbbind.tf` |
| `stdlib.wpmu-gui.tf` | WaypointMU Client | the window's entry point: the shared logic; no key bindings (below) |
| `stdlib.wpmu.tf` | both entry points, first | library checks, consent, loading tf-lib, the hand-over to the startup files, update checks |
| `cairn-kbbind.tf` | the tui entry point | the panel keys (`^O`, the `^X` family to `/winnav`, `^X e` to `/emoji pick`) |

The binary picks the entry point by front end, the same value as `%wpmu_front`: `stdlib.wpmu-<front>.tf`. The GUI entry point binds no keys. The window has native menus and shortcuts, its own emoji picker and its own panel focus, so TF bindings of `^O` and `^X` would only shadow them in the input bar. A person's own `/bind` and `/def -b` still work in the GUI input bar.

### The boot sequence, both front ends

| Step | What | Who does the work |
|---|---|---|
| 1 | the ledger, `~/.wpmu/state.json`, is read into `%wpstate_*`; `%wpmu_front` and `%wpmu_cairn` are set; tf-lib's folder goes on the search path | Go, before any TF |
| 2 | `stdlib.wpmu.tf`: library checks, consent for missing ones (`/lib offer`), installs. Boot waits for the answer | TF, through `/lib` |
| 3 | tf-lib's `stdlib.tf`, when installed (it loads TF's `kbbind.tf`) | TF `/load` |
| 4 | the front end's own cairn-tf parts: tui `cairn-kbbind.tf`, gui nothing | TF `/load` |
| 5 | the saved world list, `~/.wpmu/worlds.tf` (`/wpmu_boot worlds`) | wpmu: its own scripts (wpmu-lib: identity, layout, squatcap, startup), `WORLDFILE`, then wpmu-lib's `gtf_startup` `/loadworld`s it (in safe mode, with no tf-lib, the file is loaded directly). The Client: `WORLDFILE` and its saved worlds |
| 6 | the person's startup files (`/wpmu_boot startup`): wpmu `~/.tfrc`, `~/.wpmurc` and the worldsets; the Client `~/.wpmurc` and then `~/.wpmu/clientrc` | Go, once; `-f` and `--no-rc` skip the files |
| 7 | activation (`/wpmu_boot_finish`, a cairn-tf macro): `/ext activate-enabled` (the global extension layers and enabled modules), `/wpmu_boot restore` (wpmu: the `-c` commands and the world named on the command line; Client: worlds marked "connect at start"), then `/wpmu_boot done`, which fires the `WPMU_BOOT_DONE` hook | TF orders it, Go does each step |
| after | the daily library update check (`/lib check`), in the background | TF, through `/lib` |

The startup files (6) come before activation (7), so their `/set` values, such as `enable_builtin_cmcp2` or `emojitype`, are in place when the extensions start and worlds connect. They load after cairn-tf and tf-lib, so they override them: for example, `/load kb-emacs.tf` in `~/.tfrc` takes `^X1`. tf-lib's files are never edited.

**The saved world list moved ahead of the startup files.** In the fixed order, wpmu loaded `worlds.tf` after `~/.tfrc` so that worlds the config defines were first. Under cairn-tf, saved worlds are defined first and the config can change them. A config that relies on "the first world defined" should name its world in `/connect`.

TF has no hook that runs after the startup files. So cairn-tf runs the steps itself, as one chain of macros (`wpmu_boot_start` > `wpmu_boot_libs` > `wpmu_front_boot` > `wpmu_boot_finish`; the macro names differ from the Go command `/wpmu_boot`, since a macro of the same name would hide it), and each Go step (`/wpmu_boot <step>`) runs once. The safety net: whenever nothing started at boot is pending (a question or a download), Go checks whether steps 5 to 7 have run. If they have not, because the entry point is missing, failed or stopped, Go runs the remaining ones in order, with one `%` line saying so.

**Hooks for scripts.** Both are ordinary TF hooks (`/def -h"WPMU_BOOT_DONE" ...`); Lua and JavaScript see them as the events `wpmuBootDone` and `worldReady`.
- `WPMU_BOOT_DONE`: fired once, at the end of step 7.
- `WORLD_READY <world>`: fired when a world has connected and its scripts are attached (below).

**Per world, not at boot.** When a world opens or connects:
1. its Lua state is created for its resolved runtime (`runtime.lock`: native with cairn, or Mudlet with mudlet-lua) and its packages are loaded;
2. its JavaScript world packages are loaded;
3. CMCP is attached when the game offers it.

Then `WORLD_READY` fires. Libraries and packages in other languages are still resolved and loaded by the Go package loader (`pkg`, `pkg/mpkg`), never by TF; TF boot only decides *when*. Nothing in Lua or JavaScript runs before step 6. During step 6, Lua or JavaScript run only when a startup file runs `/connect`, `/loadlua` or `/loadjs` itself, and that world's scripts then start at once. `mudlet-lua` and `cmcp-0.2` are found through the same library lookup the TF boot checked, so a library the boot installed is used by the next world that connects.

**What exists now and what is stubbed** (2026-12-03):

| Step | State |
|---|---|
| `/ext activate-enabled` | **stub**. Both clients start extensions per world: `cmcp-0.2` when a world's GMCP comes up, and the Lua state on first use. There is no global extension layer yet, so the command reports that it has nothing to start and succeeds. When a global layer arrives (an extension with `scope: "global"` in its manifest, or a global Lua layer), it is started here |
| `/wpmu_boot restore` | wpmu: the `-c` commands and the command-line world (these used to run right after start). Client: worlds with "connect at start" (`autoConnect`) are connected. Preferences > General > "Reopen the last worlds" is not built yet; when it is, it belongs here |
| `WORLD_READY` | fired after a world's connection is set up, after the CONNECT hook. Per-world `runtime.lock` resolution belongs to the Mudlet 5.1.2 work (16); until it lands, the world's Lua state still starts on first use, after `WORLD_READY` |

### What stays in Go, and why

- **Finding and loading the entry point.** It cannot be TF, since TF is what it loads.
- **Fetching cairn-tf itself.** R6 forbids compiling it in. When it is missing, the binary offers it: wpmu on the terminal before the screen starts ("cairn-tf 0.1.0, 9 KiB, licence GPL-3.0-or-later, from ... Download now? [Y/n]"), the Client in its Libraries dialog. A no is recorded in the ledger (`declined`). The binary then runs the fixed order: tf-lib's `stdlib.tf` if installed, then the startup files.
- **The network, signatures and files.** The `/lib` commands do their work in Go (`pkg.Libs`: registry signature, owner manifest, sha256, `libs.lock`). They run on a worker, never on the engine loop, and report back to a TF macro.
- **The prompt itself.** `/wpask` is a TF command; each front end answers it in its own way.
- **The safety net**: `/wpmu_startup` runs once, and safe mode (below).

### Errors and safe mode

A broken boot script must not lock anyone out.
- **Errors are reported and do not stop the client.** A failed load of the entry point is reported as `% cairn-tf: <file>: <error>; started without it (wpmu --safe, /lib status)`. TF errors inside it are reported as usual, as `%` lines naming the file and line. The client always opens.
- **The startup files always run.** Each `/wpmu_boot` step runs once. When the entry point is missing, fails, or stops early, the binary runs the remaining steps (5 to 7) as soon as nothing started at boot is still pending (a question or a download).
- **Graded start options** (owner, 2026-12-03), the same in both clients:

| Option | Skips | Still runs |
|---|---|---|
| `--safe` | steps 2 to 7 except the world list: cairn-tf, every library (tf-lib, mudlet-lua, cmcp-0.2; wpmu's built-in CMCP client still works), the startup files, activation, packages and extensions | step 1, the saved world list |
| `--no-stdlib` | cairn-tf and its library checks (steps 2 and 4) | tf-lib if installed, the world list, the startup files, activation (the fixed order, run by Go) |
| `--no-rc` | the startup files (step 6). wpmu's `-f` with no file means the same, as in TF | everything else |
| `--no-ext` | activation (step 7): extensions, enabled modules, session restore; no package or extension loads for that run | everything else, and `WPMU_BOOT_DONE` still fires |

  The options combine. Each mode opens the client and prints one banner line naming the mode, with the repair commands: `/lib status`, `/lib install <id>`, `/lib decide <id> ask`, `/package disable <id>`, then a normal start. The read-only variable `%wpmu_bootmode` is `normal`, or the active modes separated by spaces (`safe`, `no-stdlib`, `no-rc`, `no-ext`), so scripts can tell. Ways in:
  - wpmu: `wpmu --safe`, `--no-stdlib`, `--no-rc`, `--no-ext`.
  - The Client: the same arguments to its binary, and Help > Restart in Safe Mode, which starts the Client again with `--safe`.
  - Either client: `WPMU_BOOTMODE` (for example `WPMU_BOOTMODE=safe`).

  `/lib` and `/wpstate` work in every mode.
- **Another standard library: `--stdlib=<path>`** (both binaries; `WPMU_STDLIB=<path>` does the same, and the flag wins). The path can be a file or a folder:
  - a **file** is used as the entry point in place of `stdlib.wpmu-<front>.tf`. The files it loads are found next to it, then in cairn-tf;
  - a **folder** holds its own `stdlib.wpmu.tf` and `stdlib.wpmu-<front>.tf`, plus anything they load relative to it.

  It is for developing and testing the standard library, custom distributions, and debugging. The path need not be signed, because the person chose it on the command line. The client prints `% Booting the standard library from <path>.`, sets the read-only `%wpmu_stdlib` to the path (`""` otherwise) and points `%wpmu_cairn` at its folder. A missing or unreadable path is reported and the client starts in safe mode, not with the default library, so the mistake is noticed. It combines with `--no-rc` and `--no-ext`.

### Commands and functions

| Command | Does |
|---|---|
| `/lib`, `/lib list`, `/lib status` | every library this client needs: range, installed version, folder, decision, auto-update |
| `/lib offer [-c<macro>] <id>...\|missing` | asks the registry in the background, shows the version, size, licence and source of each library, asks once (`/wpask`) and installs on yes. A no records `declined` (for an installed version outside the range, declined for that range only). Calls `/<macro> <result> <ids>`, where the result is `installed`, `declined`, `failed`, `offline`, `none` or `skipped` (no prompt possible, as in headless) |
| `/lib install [-c<macro>] <id>...\|missing` | installs without asking (typing it is the consent) and records `installed` |
| `/lib check [-f] [-c<macro>]` | asks the registry for newer releases within the client's ranges. At most once a day unless `-f`. Offline-safe: a failed check is silent and retried at the next start. Records `lastCheck` and `latest`, then calls `/<macro> <ids with an update>` |
| `/lib update [-a] [-c<macro>] [<id>...]` | installs the newer releases (all, or the ids given). `-a` asks first, and a no skips that version (`skip`) until a newer one appears. New versions are used from the next start |
| `/lib decide <id> installed\|declined\|ask` | records a decision (`ask` forgets it) |
| `/lib autoupdate [<id>] ask\|on\|off` | sets the update preference of one library, or the default |
| `/wpask [-c<macro>] [-d<y\|n>] [-t<title>] <question>` | asks one yes/no question in the front end's way, then calls `/<macro> y` or `/<macro> n` |
| `/wpstate [list]`, `/wpstate get\|set\|unset [-s] <path> [<value>]` | reads and writes the ledger (below). `-s` is the shared section, otherwise this front end's |
| `/wpmu_boot worlds\|startup\|restore\|done` | the binary's boot steps 5, 6 and 7 (each runs once; `done` fires `WPMU_BOOT_DONE`) |
| `/ext activate-enabled` | starts the global extension layers and enabled modules (step 7; a stub today) |

Functions (no I/O beyond local files, so they are safe in expressions):

| Function | Returns |
|---|---|
| `lib_needs()` | the ids of the libraries this client needs |
| `lib_missing()` | the ids that are not usable and not declined |
| `lib_state(id)` | `ok`, `missing`, `outdated` or `unknown` |
| `lib_dir(id)` | the library's folder |
| `lib_version(id)` | the installed version |
| `lib_decision(id)` | `installed`, `declined` or `ask` |
| `lib_autoupdate(id)` | `ask`, `on` or `off` |
| `lib_check_due()` | 1 when the daily check may run |

**Prompts in each front end.**
- **wpmu** prints the question and its details as `%` lines in the output and takes the answer from the next key: `y`, `n`, Enter for the default, Escape for no. Other keys go to the input line as usual.
- **The Client** shows a dialog with a title, the question, the details, and Yes and No; closing it counts as No. A window that reloads asks again.
- **`wpmu --headless`, and any run without a terminal,** never prompts. `/wpask` answers its default at once without recording anything, and `/lib offer` reports `skipped`. `wpmu --fetch-libs --yes` installs every library beforehand.

### The ledger: ~/.wpmu/state.json

The ledger is one file both clients share, because a library decision belongs to the person, not to one front end. It is `~/.wpmu/state.json`; on Windows `%APPDATA%\WaypointMU\state.json`; with `$WPMU_HOME` set, `$WPMU_HOME/state.json`. The libraries themselves stay in `~/.wpmu/libs`, and `libs.lock`, the integrity record, is unchanged.

```json
{"version": 1,
 "shared": {"lib": {"tf-lib": {"decision": "installed", "autoUpdate": "ask",
                               "lastCheck": 1764756000, "lastOffered": 1764750000,
                               "latest": "5.0.8"},
                    "mudlet-lua": {"decision": "declined"}},
            "libDefaults": {"autoUpdate": "ask"},
            "libCheck": 1764756000},
 "tui": {"update": {"lastCheck": 1764756000, "available": ""}},
 "gui": {}}
```

- **Sections.** `shared` holds the library decisions and update preferences. `tui` and `gui` hold what one front end remembers: wpmu's own update check, and answers to questions that only one front end asks.
- **TF variables.** Before the entry point loads, each client turns `shared`, then its own section, into global variables. Each name is `wpstate_` followed by the path: every key is lowercased, every character outside `a-z0-9` becomes `_`, and the keys are joined by `_`. So `shared.lib["tf-lib"].autoUpdate` is `%wpstate_lib_tf_lib_autoupdate`, and `tui.update.lastCheck` is `%wpstate_update_lastcheck`. Times are Unix seconds. When a shared name and a front-end name come out as the same variable, the front end's value wins; `/wpstate list` shows each value with its section.
- **Writes go through Go**: `/lib decide`, `/lib autoupdate`, the other `/lib` commands and `/wpstate set`. Each write:
  1. takes the lock file `state.json.lock`, created exclusively. It waits up to 2 s for it, and treats a lock older than 10 s as stale.
  2. re-reads the file and changes only its own key.
  3. writes a temporary file and renames it over `state.json`.
  4. updates the variable.

  So both clients may run at once.
- **Session overrides.** A plain `/set` of a `wpstate_` variable is not written to the file. It holds for that session, so `~/.wpmurc` can override a recorded choice in every session (`/set wpstate_lib_tf_lib_autoupdate=off`). The `lib_*` functions read the variables, so an override counts from the moment it is set. The consent for missing libraries is asked before the startup files run, so it reads the ledger only.
- **Refresh.** Each client checks the file's modification time about once a second, and on every `/lib` and `/wpstate` call. When the other client has changed it, the variables whose recorded values changed are set again; a session override of an unchanged value stays.
- **A missing or corrupt file** means every decision is `ask`. A corrupt file is renamed to `state.json.bad` on the next write. It never stops the client from starting.
- **Migration, once**, when `state.json` does not exist yet:
  - `libs.declined` becomes `declined` for every library the client needs.
  - wpmu's `libs.upgrade-declined` lines become `declined` with that range.
  - wpmu's `update-state.json` becomes `tui.update`.

  The old files are left in place. For one release, wpmu still reads `update-state.json` when the ledger has no `tui.update`.

### Conventions kept

- `-f` (no personal config) and `-f<file>`: the bootstrap and the libraries still load; `/wpmu_boot startup` skips the startup files, or loads the given file instead, just as TF's `-f` keeps its library. `-n` (no automatic connection) makes `/wpmu_boot restore` connect nothing.
- `-L<dir>` (wpmu) or `$TFLIBDIR`: that tf-lib is the one loaded. With `-L` given and cairn-tf not installed, wpmu does not offer cairn-tf and runs the fixed order silently, since a person who passes `-L` manages their own libraries.
- Compat: `make compat` runs `wpmu --no-stdlib -n -L<pinned tf-lib>` with a temporary home, so it takes the fixed order and prints exactly what it printed before; the goldens do not change (78 match, 2 accepted deviations). It must never load cairn-tf: every `/def -b` in `cairn-kbbind.tf` takes a macro number, which renumbers TF's own output against the gtf baseline (measured: 78 to 62 matches). wpmu's `TestCompatNeverLoadsCairn` fails if the harness's arguments ever load it. In normal use the bindings take macro numbers like TF's own `kbbind.tf` (gtfparser has no unnumbered macro, and adding one would depart from TF). When cairn-tf is present, `stdlib.wpmu.tf` prints nothing unless it has something to ask.
- `/restart` restores state and does not run the bootstrap again.

## What wpmu's TUI must keep for TF feel

| Area | Kept as TF does it | Owner after the split |
|---|---|---|
| Screen layout | output above, status line(s) (`%status_height`, `status_fields`), input line(s) at the bottom (`%isize`); `%visual` off works | front/tui, model from gtfparser |
| Paging | `--More--`, `%more`, `/more`, TAB and keys; TUI only, GUI heads have their own scroll-pause (Q-TFS2) | front/tui through MoreHost |
| Input | TF key bindings and kbfuncs, history, `/input`, `/dokey` | gtfparser input buffer, front/tui draws |
| Messages | `% ` prefix, warning wording, hook default messages | gtfparser |
| Echo | `%kecho`, `%mecho`, `%qecho`, `/localecho` as negotiation | gtfparser decides, session shows |
| Wrapping | `%wrap`, `%wrapsize` (also what NAWS reports), `%wrapspace` | front/tui |
| Worlds | `/fg`, activity indicator, world switching keys, background text rules | session + front/tui |
| Colour | TF attributes (`@{BCred}`, hilites) look as in TF at 16 colours; truecolor only adds | widget standard renderer |
| Startup | `~/.tfrc` as TF reads it, plus `~/.wpmurc`, after the library; the banner's shape, `/version`'s two-line shape | wpmu main, cairn-tf (load order) |

New things (widget panes, images, CMCP screens, workspaces) appear only when a script asks for them; a plain TF session looks like TF.

## Refactor steps

1. **Hold the baseline.** wpmu's `make compat` (goldens from gtf@`dc4b40a`, in CI) is the gate; every step below must keep it at zero unexpected differences.
2. **gtfparser v0.0.14 (one release).** `extension.go`: `HookEvents`, validated against `hookTable`; `hooks.go`: lookup includes extension events; `terminal.go`: `/localecho` notifies a request, add `ConfirmLocalEcho`; `FileHost` at the seven open sites with the os fallback. Cases in `testdata/cases/hooks*.tf` unchanged; new unit tests for each. Tag, update `CORE-CHANGES.md`.
3. **Create `waypointmu/lang/tf` from gtf's adapter** (R1): `gtf/internal/client/hosts.go` -> `host.go`; `attrs.go` -> `attrs.go`; the hook firing in `session.go` and `glue.go` -> `hooks.go`; `keys.go` and gtfparser's input editor (`in.Input()`, `client.go:161`) -> `input.go`; `restart*.go` state carry -> kept for wpmu's `/restart`; `client.go`'s `gtfparser.NewRunner` -> `loop.go` (schedule `RunDue` at `NextDue` on `core.Loop`).
4. **Port only what gtf lacks from squatClientDaemon:** the multi-session event bus GUI heads need, `/log` into the logs directory, and the `/version` wording (`pkg/tfengine/extension.go` -> `ext.go`). Status rows and the world bridge are written on gtf's model, not copied from `tfengine/status.go` and `worlds.go`. `corehost.go`, `engine/host_tf.go` and `tfengine.Host` are deleted.
5. **Add the rest of lang/tf:** `input.go` (the input order above), `dispatch.go` (LineResult -> Cursor), `policy.go` (Principal -> origin), `more.go`, `keys.go` (`KeySuspender`), `ext.go` commands from other documents: `/worldset`, `/worldimport`, `/head_echo`, `/lua`, `/js`, `/pkg`, `/ext`, `/grants`, `/scripts`.
6. **Switch gtf (becoming wpmu)** to waypointmu + lang/tf + front/tui. Gate: the harness and feel suite unchanged from the baseline.
7. **Build the WaypointMU Client** on front/gui with lang/tf; squatClient's `internal/app` tfmirror and the sCD TF packages retire with squatClient and squatClientDaemon.

### lang/tf files

| File | Holds |
|---|---|
| `tf.go` | `Language`: Name, Attach, Matcher, Load, Eval, Interrupt |
| `host.go` | the host struct and assertions |
| `loop.go` | RunDue/NextDue on core.Loop timers |
| `dispatch.go` | ProcessText -> line.Cursor, BGTRIG |
| `input.go` | command vs plain lines, SEND path |
| `hooks.go` | engine events -> TF hooks |
| `attrs.go` | AttrString <-> line.Span |
| `worlds.go` | world.Book bridge, extra fields, import |
| `status.go` | status model -> head rows |
| `more.go` | MoreHost for the TUI head |
| `keys.go` | KeySuspender for workspaces |
| `policy.go` | Principal <-> origin, Policy |
| `ext.go` | client commands and functions |
| `files.go` | FileHost over vfs (v0.0.14) |

gtfparser keeps `runner.go`, `cmd/gtfrun` and the harness. Nothing in gtfparser imports waypointmu.

## Decisions applied

Every conflict and open question is settled in 01-decisions.md and applied above: gtf is the TF reference and sCD's tfengine is retired (R1); every typed line goes through gtfparser first and Lua and JS aliases run at the send boundary (C14); one gtfparser release, v0.0.14 (Q-TFS5); the oracle at `42a33ea^` after confirming bug-fix-only commits (Q-TFS1); `%more` paging is TUI only (Q-TFS2); `/worldimport` and `/worldset` keep their names (Q-TFS4); rc files and the data folder (N2); the existing harness is the gate (C26). The world database stays inside gtfparser (C16), extra world fields use `/worldset` (C17), TF macros stay in gtfparser's table (C15), and the `HEAD_*` hooks ship with v0.0.14 (C18). Key suspension for workspaces was added from 11.
