# TF split: what moves to the Client API

Status: approved 2026-12-02. Step 3 in progress: `lang/tf.Host` (the host adapter from gtf's hosts.go) is in waypointmu v0.0.8 and wpmu uses it; the line pipeline, input, restart carry and the v0.0.14 items follow (lang/tf/README.md).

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
| Triggers and matching | triggers.go, match.go, regex.go, pcre/ | stays | Priorities, fall-through, shots, hilites; Lua reuses pcre/ directly | high: the 99% lives here |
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
package tf // github.com/itsnotyoutoday/waypointmu/lang/tf

import (
	"github.com/itsnotyoutoday/gtfparser"
	wp "github.com/itsnotyoutoday/waypointmu"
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

wpmu reads `~/.tfrc` first, as TF does, then `~/.wpmurc`. If `~/.wpmurc` is missing and `~/.gtfrc` exists, it reads `~/.gtfrc` and prints one notice suggesting the rename. On first start, if `~/.wpmu/` is missing and `~/.gtf/` exists, it is copied, never moved.

## The wpmu compatibility gate (owner ruling, 2026-12-02)

Cases that start with `;;compat-server` run against a scripted telnet game in the harness (`scripts/compat.py`, `FakeGame`): it agrees to every ECHO request and its log of what it received is part of the output. `client_localecho_server` uses it for /localecho.

The refactor is gated against **gtf as it was when the overhaul started**, not stock TinyFugue: wpmu must print exactly what **gtf at commit `dc4b40a`** printed. `wpmu/scripts/compat.py` runs every case in `wpmu/testdata/compat/cases` (gtfparser's `testdata/cases` and `cases2`, plus `client_*.tf` cases for worlds, kecho and /localecho, hooks, the status line, bindings, client variables and identity) through the client in a pty and compares it with the goldens in `testdata/compat/golden`, recorded from that baseline binary. Intended differences are listed in `testdata/compat/deviations.txt` with a reason (today: the program name and the `wpmu/` library path, both from the rename); anything else fails. It runs as `make compat` and the `compat` GitHub Actions workflow in wpmu. Stock TinyFugue is not part of this gate; the gtfparser-level harness below stays as gtfparser's own check.

## gtfparser's own harness (not the overhaul gate)

gtfparser keeps its own interpreter test against real tf; it guards gtfparser releases, while the overhaul is gated by wpmu's `make compat` above: `scripts/difftest.py` drives real `tf` in a pseudo-terminal and `gtfrun` side by side over `testdata/cases` (68 scripts) and `testdata/cases2`; `testdata/deviations` holds the accepted differences; the golden library table checks the 747 stdlib macros; `pcre/` has its own differential and fuzz suite.

- **gtfparser's bar:** its results must not regress across gtfparser releases, and agreement stays at least 99%. Every accepted difference has a case in `testdata/deviations` and a row in `docs/deliberate-differences.md`; any new difference fails.
- **Follow-up, CI:** a GitHub Actions job in gtfparser and in wpmu that runs `difftest.py`, `GTF_TF_LIB=$TF_LIB go test -race .` and `doccheck.py` on every change. No CI runs it today.
- **Follow-up, oracle (Q-TFS1):** pin stock TinyFugue built from `~/mush/clients/tinyfugue` at `42a33ea^`, the last commit before the squat patches, as a UTF-8 (WIDECHAR) build (`scripts/pcre_build_tfwide.sh`), cached by commit, after confirming its commits past 5.0b8 are bug fixes only; that list is recorded in the harness README. The patched TF never serves as the oracle.

### The feel suite (wpmu)

Script output isn't the whole of TF. wpmu adds `testdata/feel/`: interactive scenarios run in gtf@`dc4b40a` (goldens) and in wpmu in a pseudo-terminal of fixed size, screens captured with `cmd/vtdump` and compared cell by cell after masking the clock.

- status line after connect, activity, `/fg`;
- `--More--` paging and its keys;
- input editing: `^A ^E ^W ^U`, history `^P ^N`, `/dokey`;
- `%visual` on and off, `%wrap`, `%wrapsize`, `%wrapspace`;
- % messages and warnings, `/beep`, `/recall`.

Same rule: zero undocumented differences.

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
| Startup | `~/.tfrc` as TF reads it, plus `~/.wpmurc`; the banner's shape, `/version`'s two-line shape | wpmu main |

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
