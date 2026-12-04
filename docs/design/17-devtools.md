# Developer Tools

Status: design 2026-12-03 (owner: design and implement). Phase 1 is implemented in the engine, wpmu and the
WaypointMU Client (see "Phase 1 as built" at the end).

A browser has DevTools; a MU* client needs them more. Scripts in three languages run against live game
traffic, packages from strangers hook into everything, and the protocol underneath (telnet options, GMCP,
MSDP, MCCP, CMCP) is invisible until it goes wrong. Mudlet offers a Central Debug Console and an error
console: a scrolling list of trigger matches and Lua errors. Ours is modelled on a web browser's
DevTools and goes further: a console that evaluates in any of the three languages and shows real object
trees, a protocol inspector that shows every byte and decodes every option, the window tree, the
scripts and their hit counts, the event bus, storage and performance.

It builds on 03-go-client-api.md (event bus, heads, perm), 05-forwarding.md (ext.head), 13-ui-api.md
(windows, workspaces) and 16-standard-library.md (cross-language calls, the four Lua layers).

## What the user gets

| Panel | Like the browser's | Shows |
|---|---|---|
| **Console** | Console | per world: pick TF, Lua or JS, evaluate in that world's live VM; results as expandable object trees; script errors with stack traces and `file:line` links; warnings and log lines with levels; filter by text, level and source; *preserve log* across reconnects |
| **Network** | Network | the telnet stream both ways with timestamps; raw bytes (hex and text) and a decoded view; the IAC negotiation timeline (WILL/WONT/DO/DONT with option names); subnegotiations decoded (GMCP, MSDP, MSSP, ATCP, MXP, TTYPE, NAWS, CHARSET, NEW-ENVIRON, EOR, GA, MCCP start and stop); GMCP and other OOB payloads as JSON trees; CMCP traffic marked; filters; pause; export as a replayable capture |
| **Elements** | Elements | the native window tree (`ui/wm`: window manager, screens, windows, elements) like the DOM inspector: hovering a node highlights it in the client; live properties and bindings; which package or script owns each node |
| **Sources** | Sources | loaded packages and the resolved load order per world (16, 2.6), their files, and every trigger, alias, timer and key with hit count and last fire; enable and disable in place |
| **Events** | (none; Performance's event log) | the event bus: engine events (`session.*`, `gmcp.*`, `telnet.option` ...), Mudlet `sys*` names, custom `raiseEvent`s, with payloads as trees and the handlers that ran |
| **Storage** | Application | per package: `wpmu.store` key/value, `localStorage`, `db:` / SQLite tables; read, edit, delete |
| **Performance** | Performance / Memory | time per trigger and per script call, budget overruns, UI rate limits hit, VM heap per world (Lua, QuickJS), events per second |

Later phases add **breakpoints and stepping** for Lua and JS and **remote DevTools** for a headless
wpmu over ext.head (see Phases).

## Where it opens

DevTools is a **panel docked on the right**, like a browser's, in both front ends (owner, 2026-12-03).
General panel placement, focus and persistence: [19-window-management.md](19-window-management.md).
It is an ordinary panel of the window manager's dock surface (13-ui-api.md) and follows the panel
focus standard there (Ctrl-O, `^X` keys, focus shown by the accent border, the status line and the
prompt).

**WaypointMU Client.** Tools menu > Developer Tools, Cmd+Alt+I (Ctrl+Alt+I), or F12 where the
keyboard has one. Opening does not take the focus (`^X n`, or a click, moves in). The panel docks on the right of the world's output and is resized by dragging its
left edge (the width is remembered). It is tabbed (Console, Network, Events, Elements, Sources,
Storage, Performance), in the WaypointMU glass theme. A world picker in the toolbar picks the
session the panels look at. A **pop-out** button moves it into its own OS window, as the Help window
works: the same executable started as a second process (`--window=devtools`), talking to the main
window over a private unix socket (`helpwin.go` is the pattern), with the same panels; closing that
window docks DevTools again. Clicking a panel focuses it; focus mode's glow and the `^X ?` badges
match wpmu's.

**wpmu.** `/devtools` opens the panel docked on the right of the world's output (about 45% of the
width; below 72 columns, or zoomed with `^X z`, it covers the output area); window mode (`^X w`)
re-docks it on any edge or floats it, and the size and place are remembered. `/devtools net`,
`/devtools console`, `/devtools events` (and the other panel names) open on that panel. **Opening
does not take the focus**: `^X n` moves in, `/devtools -f` opens and moves in at once. Esc Esc,
`^X x` or `^X ^X` gives the input back to the world; `^X 0` closes the focused panel, and
`/devtools close` closes it from anywhere. When the Console has focus it has its own input line and
cursor inside the panel (with history and editing); the world's input line at the bottom dims.
**A line starting with `/` typed in the Console is a TF command**, never Lua or JS (their code never
starts a line with `/`), so `/quit`, `/winnav` and `/devtools` always work. Keys while it has focus:

| Key | Does |
|---|---|
| Tab / Shift-Tab | next / previous DevTools panel |
| typing, Enter | Console: its own input line; Enter evaluates (`/...` goes to TF) |
| Up / Down | Console: history; other panels: move the selection |
| Ctrl-Up / Ctrl-Down, PgUp / PgDn | move the selection, scroll |
| Enter on an empty line, Right, Left | open, close a tree row (an object result, a GMCP payload, a frame's bytes) |
| `:lua`, `:js`, `:tf`, `:world name`, `:clear` | Console: choose the language or the world, clear |
| `/` | Network, Events: type the filter inside the panel |
| Space | pause / resume following (Network, Events) |
| `c` | clear the panel |
| `x` | export a capture (Network) |
| `w` | next world (Network, Events) |
| Esc | close the menu or filter, else back to the world's input (the panel stays open) |
| Esc Esc | back to the world's input, always |
| `^X m` | the panel menu (tabs, Clear, Pause, Filter, Export, Wider, Narrower, Zoom, Arrange, Back to the world, Close) |

The footer reads `Esc Esc world · ^X m menu · ^X -/+ size ...`. `/devtools eval lua <code>` (and
`tf`, `js`) evaluates without opening the panel and prints the object tree in the game window.

**Capability tiers.** wpmu has no pointer hover, so Elements will select with the keyboard and
highlight by outlining on the game pane; `wpmu --headless` has no DevTools of its own (it is reached
remotely, a later phase); a `wpmu_nojs` build hides JS in the language picker. 16-colour and
monochrome terminals mark focus with reverse video and `▶` on the title.

## Architecture

```
 WaypointMU Client                           wpmu
 main process            devtools window     (one process)
 engine + devtools.Hub <--socket--> React    engine + devtools.Hub --> workspace panels (TUI)
        ^   ^   ^                                   ^   ^   ^
        |   |   +-- Console: Hub.Eval(lang, world, code) -> client's evaluators (on its loop)
        |   +------ Events: the client's buses report every raise to Hub.Event
        +---------- Network: net.Options.Tap -> telnet.Machine tap -> Hub (per-session decoder)

 later: a remote head <--ext.head feature "devtools"--> the same Hub messages
```

### The tap in Go

The engine owns one `devtools.Hub` per client process (package `waypointmu/devtools`, an engine-layer
package: it imports `net/telnet` and the protocol decoders, never a language or a front end).

- **Zero cost when nothing is attached.** The telnet machine holds its tap in an atomic pointer; with
  no tap it does nothing extra. With a tap, the hub's first check is one atomic load: frames are decoded
  and stored only while a DevTools view is attached (or recording was turned on with
  `/devtools record on`, or the GUI's *Record from connect* setting). The current option states are
  read from the machine when a view attaches, so Network shows them even when recording started late.
- **Bounded ring buffers.** Network keeps the last 20,000 frames or 16 MiB, whichever comes first;
  Events and Console keep 5,000 entries each. The oldest go first; a panel shows "older entries
  dropped" where the ring wrapped.
- **Where bytes are seen.** Incoming bytes are tapped as the scanner sees them (after MCCP inflation),
  with the wire byte count beside them, so the compression ratio is shown; outgoing bytes at the one
  `write` every send goes through. A reply the machine writes while it is scanning a chunk is held
  until that chunk is recorded, so the timeline reads request before reply.
- **Decoding** is done by the hub, not the telnet machine: one stateful decoder per direction per
  session turns the stream into frames (text runs, commands, negotiations, subnegotiations), so
  sequences split across reads decode whole. The machine stays as it was.

A frame (JSON on every transport):

```json
{"seq": 812, "t": 1764787200123, "session": "Evennia", "dir": "in",
 "kind": "sb", "opt": 201, "optName": "GMCP", "proto": "gmcp",
 "name": "Char.Vitals", "value": {"hp": 92, "maxhp": 100},
 "raw": "//rJQ2hhci5WaXRhbHMgeyJocCI6OTJ9//A=", "wire": 41}
```

`kind` is `text`, `cmd` (GA, EOR, NOP, AYT ...), `neg` (`cmd` WILL/WONT/DO/DONT and the option),
`sb`, `mccp` (`on`/`off`) or `note` (connect, disconnect, recording gaps). `raw` is the exact bytes of
the frame (base64 in JSON); `wire` is set on compressed input. `cmcp: true` marks GMCP `Cobra.*`
traffic.

| Option | Decoded as |
|---|---|
| GMCP (201) | package name and JSON value (raw text kept when it is not valid JSON) |
| MSDP (69) | variables to values, tables to objects, arrays to lists |
| MSSP (70) | variable to value, repeated values to a list |
| ATCP (200) | package name and text |
| TTYPE (24) | `IS` name / `SEND` |
| NAWS (31) | `{cols, rows}` |
| CHARSET (42) | REQUEST (the offered list), ACCEPTED, REJECTED, TTABLE-* |
| NEW-ENVIRON (39) | IS / SEND / INFO with the VAR and USERVAR pairs |
| MCCP2 (86) | compression start; the stream end is a `mccp off` frame |
| MXP (91) | MXP start |
| EOR (25), GA | a prompt mark |
| any other | the option name from IANA's telnet registry and the bytes |

### The hub's interface

```go
package devtools

func NewHub(o Options) *Hub

// Network
func (h *Hub) Session(name string) *SessionTap      // a telnet.Tap for net.Options.Tap
func (t *SessionTap) SetStates(f func() []telnet.OptionState)
func (t *SessionTap) Note(text string)              // connect, disconnect

// Events and Console
func (h *Hub) Event(session, name, source string, args ...any)
func (h *Hub) Log(e LogEntry)                       // script errors, warnings, info

// Console evaluation: each client registers its evaluators; they run on its loop.
func (h *Hub) RegisterEval(lang string, fn Evaluator)
func (h *Hub) Eval(lang, session, code string) Result

// Views
func (h *Hub) Attach(fn func(Msg)) (detach func())  // starts recording while any view is attached
func (h *Hub) Snapshot(session string) Snapshot      // rings plus option states, for a new view
func (h *Hub) SetRecording(always bool)
func (h *Hub) Clear(panel string)
func (h *Hub) Export(w io.Writer, session string) error // the capture format below
```

Every message a view receives is a `devtools.Msg` (`{"t":"net"|"event"|"log"|"eval"|"clear"|"state", ...}`),
the same JSON in process, over the GUI's socket and, later, over ext.head. A view never gets Go pointers
into the engine.

### Console evaluation and object trees

`Hub.Eval` calls the evaluator the client registered for the language; the client runs it on its engine
loop (`Engine.Do`) as the **user's own principal** (`perm.User`), never a package's, under the ordinary
call budget (so `while true do end` is stopped by the watchdog, not the client).

| Language | Evaluates | Result |
|---|---|---|
| Lua | in the world's Lua state, in the persistent console environment `/lua` uses; tried first as `return <code>` (an expression), then as statements | every returned value as a tree |
| JS | in the world's console realm (the one `/js` uses), as global code; the value of the last expression | the value as a tree; a promise is shown as `Promise` |
| TF | a TF command line, as typed; `= expr` evaluates an expression (`$[expr]`) | the expression's value, or the command's return value |

A value tree (`devtools.Value`) is `{type, text, children, more}`: Lua tables and JS objects and arrays
become children with keys, functions show where they were defined (`console:3`, `pkg/init.lua:12`),
cycles show as `[circular]`. Trees are built eagerly to depth 4 and 200 children per level; deeper
levels and longer lists are marked `more` (lazy expansion through handles is a later phase).

Errors carry `message` and `stack` (`[{func, file, line}]`), parsed from gopher-lua's traceback and
QuickJS's `Error.stack`. Script errors raised anywhere (a trigger, a timer, a package load) reach the
Console the same way: each client's log hooks for Lua and JS call `Hub.Log` with the level, the owner
(package or script) and the stack. A `file:line` link opens Sources at that line (phase 2); in phase 1
it is shown, and in the GUI copied on click.

### Events

The engine's event catalogue (03, event) is raised by several buses today: lang/js's `EventBus`, the
Lua runtime's `FireEventFor`, TF hooks. Each client reports every raise to `Hub.Event` with the name,
the source (`engine`, `lua`, `js`, `tf`, `mudlet`) and the arguments; the view shows the payload as a
tree. When the engine gets its single bus (03, event), the report moves into it and the clients'
calls go.

### Captures you can replay

Export writes the Network ring for a session (or all sessions) as a **capture**: zstd-compressed NDJSON,
file name `<world>-<yyyymmdd-hhmmss>.wpcap.zst` (R2: zstd for our own formats). The first line is a
header:

```json
{"format": "wpmu-capture", "version": 1, "client": "WaypointMU 0.1.0", "created": "2026-12-03T10:00:00Z",
 "sessions": ["Evennia"], "redacted": true}
```

then one frame per line, exactly as above. `devtools.ReadCapture` reads one; `devtools.Replay` writes
a session's incoming frames back as a byte stream (MCCP start frames dropped, so the replayed stream is
plain) with their timing, optionally scaled, to any `io.Writer`. `devtools.ReplayServer` serves that to
one TCP client: point either client at it and the game session plays again. This is how the Mudlet
package corpus gets recorded fixtures: connect, play, export, and the capture becomes a test input that
needs no live game.

### Secrets never reach the tap

The rule from history and logging stands: **lines typed while the game has echo off are never
recorded.**

- Outgoing application data written while the server has ECHO on (WILL ECHO: a password prompt) is
  recorded as a frame with `redacted: true`, the length, and no bytes or text.
- Outgoing lines that carry a password by their shape (`connect <name> <password>` and its short
  forms, `@password`, `@newpassword`, the same patterns as the input history) keep the command and the
  name; the password is replaced by `•••`.
- Outgoing GMCP whose JSON has a key containing `pass` (Char.Login's `password`) has that value
  replaced by `"•••"`; `raw` is re-encoded from the redacted value.
- The redaction happens in the hub before the frame is stored, so it is in no ring, view or capture.
  Captures say `"redacted": true` in the header.

### Security

- DevTools is for the local user. Evaluating code runs with the user's own principal. A package cannot
  open DevTools, read its rings or register an evaluator; there is no `wpmu.devtools` script API.
- The GUI's DevTools socket is a unix socket in the user's temp folder, mode 0600, and the window
  process is started by the main process with the socket path; the first connection is the only one
  accepted.
- Remotely (a later phase) DevTools data travels over ext.head only to a head whose device role is
  Admin or Local (05, Security), under feature `devtools`, which an engine offers only when
  `devtools=remote` is set. Viewer and Operator heads never get it: the stream shows everything the user
  types (bar the redactions) and evaluation is code execution.

## Remote DevTools over ext.head (later phase)

> Superseded by [24-execution-contexts.md](24-execution-contexts.md) section 3: DevTools is a
> client of the debug protocol; ext.head carries it as feature `devtools` (`devtools.cmd`,
> `devtools.res`, `devtools.evt`); the Network, Events and Console streams are its `Stream`
> domain; the four messages below were the earlier sketch.

Feature `devtools` adds four messages; the payloads are the hub's `Msg` unchanged:

| t | Dir | Fields |
|---|---|---|
| `devtools.attach` | to engine | `panels` (list), `session` (optional); answered with `devtools.snapshot` |
| `devtools.msg` | to head | one `Msg` |
| `devtools.eval` | to engine | `reqId`, `lang`, `session`, `code`; answered with `devtools.result` {reqId, result} |
| `devtools.detach` | to engine | - |

A WaypointMU Client attached to `wpmu --headless` opens its DevTools window on the remote engine this
way; wpmu's `/devtools` does the same for a session that is `world@host`.

## Phases

| Phase | Delivers |
|---|---|
| **1 (built)** | the tap and hub; Console (eval in TF, Lua, JS with object trees and errors with stacks, script errors and warnings); Network (both directions, IAC decode, subnegotiation decoders, GMCP and OOB JSON trees, filter, pause, export of a replayable capture); Events; the other panels as placeholders that say what is coming; `/devtools` in wpmu; Tools > Developer Tools in the WaypointMU Client; help topic |
| 2 | Elements (window tree from `ui/wm`, hover highlight, live properties, owner); Sources (load order, files, triggers/aliases/timers/keys with hit counts and last fire, enable and disable); `file:line` links open Sources |
| 3 | Storage (store, localStorage, db: per package, editable); Performance (per-trigger and per-script time, budget overruns, UI rate limits, heap per VM) |
| 4 (now 24's P1 to P3) | Breakpoints and stepping: Lua through gopher-lua's debug hooks (line hook per call, paused on the loop with the game held), JS through QuickJS's debugger interface or a source-instrumenting fallback; watch expressions; lazy object expansion through handles |
| 5 | Remote DevTools over ext.head (above) |

## Phase 1 as built

- **Engine** (`waypointmu/devtools`; the `net/telnet` tap with `net.Options.Tap`; `lang/lua`
  `Runtime.Inspect` and `lang/js` `Realm.Inspect`; `wpmu.ui.focus` in both, APIVersion 6): the hub,
  rings, decoders, redaction, value trees, captures with `ReadCapture`, `Replay` and `ReplayServer`.
  Replies the machine writes while it handles a negotiation are handed to the tap right after the
  sequence that caused them, so the timeline reads request, reply. Tests cover split sequences,
  every decoder, redaction, MCCP, ring bounds, the zero-cost path and a capture replayed through a
  real `net.Conn`.
- **wpmu**: `/devtools [console|net|events|elements|sources|storage|perf|close]`,
  `/devtools eval <lang> <code>`, `/devtools record on|off`, `/devtools export [file]`; the panel
  docked on the right of the output with the keys above; `/winnav` and the focus model of
  13-ui-api.md (status-line focus, prompt that names the target, focus mode, `^X ?` badges, mouse
  click). The keys are cairn-tf's `cairn-kbbind.tf`; wpmu's tests load it from a pinned copy.
- **WaypointMU Client**: Tools > Developer Tools (Cmd/Ctrl+Alt+I, F12), the docked, resizable panel
  with Console (TF/Lua/JS, object trees, stacks, history), Network (timeline, option states, detail
  tree and hex dump, filter, pause, clear, export through a save dialog, record-always), Events,
  placeholders for the rest; the pop-out window (`devtoolswin.go`) and back; `/winnav` in its engine
  and View menu items for the same actions; Ctrl-O and Ctrl-X chords run TF's bindings from any
  panel.
- **Revised after the first test (2026-12-03)**: the user could be trapped in the console without
  cairn-tf. Now Esc Esc always returns to the world; Ctrl-O and the Ctrl-X keys have built-in
  defaults when TF binds nothing; unknown Ctrl-X chords are dropped, never typed; `/` lines in the
  console are TF's; the console has its own input line and cursor (the bottom bar dims); opening
  does not focus; `^X m` panel menu; `^X w` window mode; `/winnav resize|dock|float|mode|menu|numbers`;
  layout kept in `~/.wpmu/state.json` (`tui.panels.devtools`). The GUI mirrors Esc Esc, the
  defaults, the dropped chords, the `/` rule, opening without focus, the menu and Arrange Panel
  (arrows, presets, Enter, Esc on its right dock).
- **Not yet**: cairn-tf's release and its loading at startup (the TF bootstrap library work); the
  GUI's preference checkbox for focus mode (it is kept per window, toggled with `^X f` or View >
  Focus Mode); remote DevTools.

