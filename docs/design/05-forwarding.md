# Head forwarding protocol

> **Superseded by 35-38 (proposed), 2026-12-21. Awaiting owner decisions (DECISIONS-OPEN.md); until they are
> accepted the text below stays in force.** Affected sections, by name:
>
> - "Focus for scripts" (under "Several heads at once"), and the paragraph "Attached worlds' scripts run on
>   the display: `Local` and ext.head `scripts`" where it gives automatic sends to the lock holder, else the
>   primary (NAWS) head: replaced by the control levels of 38. The NAWS rule for the game's size is not affected.
> - "Takeover: an exclusive lock, not a mode", including its rule table, and the "Exclusive lock" row of the
>   rights table under "Security: today's pairing, clearer rights": replaced by `/assume` and `/release` and
>   the lock-as-control of 38 (any paired operator or admin may take control; viewers never). `head.lock` is
>   listed here as not built and is still not built.
> - "Rights" otherwise (viewer, operator, admin, local) stays, and observers are mapped onto viewer and operator.
> - The sessions model it assumes (one name per world, session ids that change on reconnect) is replaced by 35.

Status: approved 2026-12-02

## One engine, many heads, and none of them waited on

wpmu (today's gtf; interactive or `wpmu --headless`) owns every game session and runs every script. Everything a person sees or touches goes through one forwarding layer, `waypointmu/head`, to any number of **heads**: wpmu's own terminal, the WaypointMU Client's window in the same process, or remote clients over SWP. The engine posts and moves on: a slow head resyncs, a missing head is ignored, and scripts can shape what each head gets without ever being able to stall it.

| Figure | Meaning |
|---|---|
| 0 | times the engine waits for a head |
| 6 | message classes, each with its own drop rule |
| ext.head v1 | one new SWP extension; today's peers unchanged |
| 2 ms | budget per forwarding hook call |

```
                 Game server (telnet, TLS, GMCP, MSDP)
                   | bytes in        ^ send, NAWS, DO/DONT ECHO
         waypointmu/net + session (telnet options, charset, prompts, spans)
                   |
   Engine loop (one goroutine owns all state): line pipeline, TF/Lua/JS,
   seq ring (entries), widget model (rev), status/state/cues
                   | Post: enqueue and return, never waits
   waypointmu/head: classify (6 classes), hooks (filter, input),
   per-head outbox, resync from ring, writer per head
      |               |                  |                       x (dropped)
 Local TUI head   Local GUI head     Remote heads             Detached head
 (wpmu terminal,  (WaypointMU Client (WaypointMU Client,      (silently ignored,
  front/tui)       window, front/gui) another wpmu; swp, TLS)  replays on return)
```

Output flows down and is classified, filtered by hooks and queued per head. Input (lines, keys, clicks as verbs, workspace commands) flows back up through the same layer, where roles and input hooks check it before the engine sees it. Headless wpmu runs with no local head at all; the engine behaves the same.

## The decisions, in one place

- **Build on SWP v1, don't replace it.** Same WebSocket transport, JSON envelope `{"v":1,"t":...}`, ed25519 device keys, pairing codes, TLS with a pinned fingerprint, seq ring and the attach/replay algorithm of PROTOCOL.md 5.1. New behaviour arrives as one extension, `ext.head`, negotiated exactly like `ext.gtf`.
- **Every display is a head.** wpmu's terminal and the WaypointMU Client's in-process window are heads too, behind the same Go interface as a remote peer. There is no special "local" code path in the engine, and headless wpmu is just wpmu with zero local heads.
- **The engine never waits.** The engine hands each message to `head.Hub`, which classifies it and puts it in each head's bounded outbox without blocking. A full outbox triggers that head's drop rule. A missing head is skipped.
- **Slow heads resync, they aren't dropped.** Today a client with 1000 queued frames is disconnected. Instead its outbox is cleared and it is replayed from the seq ring, with latest-value state re-sent. A connection is closed only if a write blocks for 10 s.
- **One model, rendered per head.** The engine keeps one copy of scrollback, widget model (including workspaces), status rows and session state. Each head draws it with its own size and capabilities; the engine never formats for a head.
- **Hooks can shape, never stall.** Scripts can filter, rewrite or add to what one head gets, and see input before the engine does. Each call has a 2 ms budget; a hook that overruns, errors or panics is switched off for that head and forwarding carries on unchanged.

## What is forwarded, and what happens when a head falls behind

Everything the engine forwards belongs to one of six classes. The class decides whether it is retained, how it is replayed, and what is thrown away when a head's outbox is full. Outbox size per head: 1000 messages or 4 MiB, whichever comes first.

| Class | Messages | Retained | When the outbox is full |
|---|---|---|---|
| Entries | `line` (game, echo, system, prompt), `gmcp`, `msdp`, notifications marked `keep` | Yes: per-session seq ring (50 000 entries), replayable | **resync**: clear the head's queued entries, send `head.resync`, replay from its last delivered seq |
| Model | `model.snapshot`, `model.patch` (the widget tree per session, including open workspaces) | Latest tree only, with a `rev` | **coalesce**: drop queued patches, send one fresh snapshot |
| State | `session.state`, `status` rows, `state` (GMCP/MSDP snapshot), `head.display.all`, `gtf.naws` | Latest value per key | **coalesce**: keep only the newest value per key |
| Cues | `media.cue` (sound and music events) | No | **drop** anything older than 2 s; a cue never plays late |
| Ephemeral | `gtf.typing`, `gtf.presence`, `head.echo`, transient notifications | No | **drop** oldest first; presence is re-sent as a snapshot |
| Replies | answers to a head's own requests (`reqId`), `error`, `head.prompt`, `capture.result` | No | **never dropped**: they bypass the limit; their count is tiny |

### Relay-local output stays local (owner, 2026-12-04; built in wpmu)

A display runs its own scripts on an attached world (see "Attached worlds' scripts run on the display" below), so the engine holding the game connection (the relay) forwards the game's stream and the session's state, and nothing it does for itself:

- **Forwarded:** each game line exactly as the game sent it, taken before the relay's triggers, gags, substitutions, hilites, Lua and JS run: a line the relay gags still reaches the display, and the relay's substitutions, hilites and added lines do not. Prompts as sent, the echoes of what is sent to the game, connection status (`session.state`), GMCP/MSDP and CMCP data.
- **Not forwarded:** the relay's own client output: its messages and errors (`% ...`), command output, `/recall`, what its TF macros, hooks, Lua and JS print (`/echo` included), what its triggers add to a game line, and the output of a command a display typed (the typed line is echoed; `tf.exec` returns output in its reply). None of it is put in the session's seq ring, so it is not replayed on attach or resync, nor seeded from the persistent scrollback after a restart.
- **Terminal notes never go:** what the relay prints about its own terminal or UI (mouse, tmux, clipboard, panel and screen keys, pager, visual mode, window size, DevTools and panel tips) is a local-only line (wpmu `termNote`, a private scrollback line), whatever the opt-in below says, and is not stored in the persistent scrollback.
- **Opt-in:** `squatter_local=on` (default off) forwards the relay's other own text as `system` lines, for a relay whose displays run no scripts of their own.

### Input, the other direction

| Input | Message | Becomes | Needs |
|---|---|---|---|
| Typed line | `send` (unchanged), `noEcho` for secrets | Text to the game, or a `/command` in the session's world (admin, `squatter_commands=on`) | operator; admin for commands |
| Key | `head.key` | Runs the engine's key bindings (`/bind`, Lua `tempKey`, JS) for that session, as if pressed in wpmu; while a workspace has focus on that head, goes to the workspace's key map | operator, feature `keys` |
| Click or widget action | `head.act` with widget id and action name | The verb the widget's binding names, or the package callback it names. Never script source: a click can only do what the model already allows | operator, feature `act` |
| Workspace command | `head.ws` | A menu command, key-map command, dialog answer or close for an open workspace; delivered to its owner as `workspace.*` events | operator, feature `workspace` |
| Telnet echo request | `telnet.echo` | The same engine call as `/localecho`: DONT ECHO or DO ECHO to the game. The answer arrives as `session.state.remoteEcho` | operator, feature `telnet` |
| Quiet read | `capture.run` | `Session.Capture` in the holding engine; answered with `capture.result` | operator, feature `capture`, and the requesting extension's `session:capture` grant on the client side |
| Size | `resize` (unchanged) | Candidate width and rows for NAWS (below) | operator, feature `naws` (ext.gtf) |
| Display capabilities | `head.display` | This head's record in `wpmu.head.list()`; fires the `display` event | any role |

This fills the gap found earlier: `/localecho` had no SWP message. An operator head can now ask for it with `telnet.echo`; an admin can still type `/localecho` itself.

## One model, drawn by each head its own way

Lines travel unwrapped as spans with RGB or palette colours; each head wraps and quantises for itself (a 256-colour terminal gets the nearest colour). The widget model travels as a tree with ids; a head renders what it supports and degrades the rest by the widget standard (04). The engine never sends a head-specific rendering.

**Capabilities per head.** Each head sends `head.display` after attach and whenever it changes: front end (`gui`, `tui`), colour depth, size in cells and pixels, images, mouse, links, Unicode, sound, screen reader, workspace support. Today's `hello.caps` (truecolor, utf8, screenreader) is still read for peers that send nothing more.

**Which head scripts see.** `wpmu.display()` answers for the session's **primary head**: the head whose size the game is told (the NAWS rule below). `wpmu.head.list()` gives every head's record. With no head attached, `display()` answers `headless`.

**Workspaces.** An open workspace is part of the session's model (surface `workspace`). Every attached head that supports workspaces draws it; a head that does not (headless) ignores it. Each head keeps its own focus inside the workspace and its own peek state; menu commands and dialog answers from any operator head reach the owner, tagged with the head id.

### Whose size the game is told

Kept from today's `squatter_naws`, generalised to heads. The local terminal is no longer special: it is a candidate like any other head.

| Policy | Width and rows |
|---|---|
| `active` (default) | The head that last sent input to this session |
| `local` | The local head only; ignored by headless wpmu, which falls back to `active` |
| `min` / `max` | The smallest or largest of the attached candidates |

- Rows now follow the same head as columns. Today rows always came from gtf's own terminal, which headless wpmu doesn't have.
- No candidates: keep the last size sent; a brand-new session uses 80x24.
- Clamp 10..1000, 300 ms debounce, viewers excluded, unchanged sizes not re-sent: all as today.

## What the game sees: one host, many displays

The host (wpmu with `squatter=on`, or `wpmu --headless`) holds the single game connection, so the game only ever sees the host. If the host described itself as its own terminal, a GUI attached on the far side would get a terminal's content. So the host describes **the displays it serves**, through both of the game's channels: CMCP's `Cobra.Hello` (renegotiable) and telnet's one-shot TTYPE/MTTS (fixed at connect). Plain GMCP needs nothing: it is consumed on the host by scripts and packages, and the displays get the results (raw GMCP still reaches each display's DevTools as SWP `gmcp` entries).

### CMCP: the union of the displays (built)

The CMCP core and the game's presentation (the cmcp-0.2 extension, 0.3 script packages) stay on the host; displays receive widget trees and each draws or degrades them by its own capabilities and the levels of CMCP 0.2 part 11.4. The host's `Cobra.Hello` follows CMCP 0.2 part 4.5 as built here (`cmcp.HostConfig`, `Session.SetConfig`):

| Hello | From |
|---|---|
| `client.kind` | `squatter` whenever the host serves displays or is configured to (headless, or `squatter=on`); a plain wpmu stays `tty` |
| `render` | the richest display present, the host's own terminal included: `gpu` over `cell`; `surfaces` the union |
| `widgets`, `audio`, `themes`, `input` | the union over the displays |
| `peers` | one `{id, kind, role, widgets}` per display: `local` for the host's own terminal (role admin), the hub's head id for a remote one |
| no display attached | the class `%headless_display` names (default `gui`), with `peers:[]`, so content exists before the first attach; `headless` announces no renderer and no audio |

A display counts once its `head.display` record arrived. Attach, detach and a changed record recompute the Hello; the core sends a re-Hello only when it differs (`SetConfig` compares the whole announcement), and the game answers with a fresh `Cobra.Welcome` while contexts, subscriptions and seq carry on. Per display, what a front end announces is: GUI `gui`, `gpu`, surfaces `screen panel dock float`, the optional widgets the GUI draws natively, audio when it plays sound; terminal `tty`, `cell`, surfaces `screen panel`, no optional widgets, no audio.

0.3 adds two proposals (09, "The host and its displays"): per-display notes in `Hello.peers` and a light `Cobra.Peers` notice instead of a full re-Hello.

### Telnet: a ceiling at connect, down-conversion per display (built)

TTYPE and MTTS are answered once, when the game asks, and there is no portable way to re-announce them. So a host advertises a **ceiling**: the most any display may need. Each display then down-converts the same line for itself; lines travel as spans with RGB or palette colours (above), a GUI draws 24-bit, a terminal display quantises to its own depth (`display.Quantizer`, OKLab nearest: 24-bit to 256 to 16), and glyphs fall back by the display's `Glyphs`.

| `squatter_caps` | TTYPE / MTTS the game is told |
|---|---|
| `ceiling` (default for a host) | `XTERM-256COLOR`; MTTS ANSI, VT100, UTF-8, 256 colours, truecolor (and SSL on TLS). Mouse reporting is **not** claimed: a game's mouse sequences cannot be down-converted for a display that has none |
| `host` | the host's own terminal, as a plain wpmu (`$TERM`, `$COLORTERM`, the probed depth). A headless host has no terminal and falls back to `tui` |
| `gui` | what the GUI needs: as `ceiling` |
| `tui` | a conservative terminal: 256 colours, UTF-8, no truecolor |

Use a lower setting for a game that misbehaves with a richer terminal (some send 24-bit colour no matter what and look wrong on 16-colour displays either way; some switch to a different line layout for "XTERM"). The setting applies at connect; a game that asks for TTYPE again later (a renegotiation it starts) gets the current answer. wpmu never re-requests on its own. A plain wpmu (squatter off, not headless) keeps today's answers.

### Whose size the game is told, as built

`squatter_naws` takes `active` (default), `local`, `min` and `max`; `primary`, `smallest` and `largest` are accepted as aliases of `active`, `min` and `max`. Verified against the code: candidates are the host's own terminal and every peer of role operator or better that agreed ext.gtf `naws`, attached the session and sent a `resize` (the WaypointMU Client and wpmu's `/attach` send one with each size change). **Headless**, the host has no terminal: its nominal 80 columns count only while no display is a candidate, so `min` with one 200-column GUI tells the game 200, not 80. Rows: today the game is told the host's rows with the chosen width (80x24 headless); "rows follow columns" above is still to do.

### Window management over the link: ext.head `wm` (built)

Each display keeps **its own** panel layout and focus: a big GUI and an 80x24 terminal cannot share one. The engine's window managers already resolve per head (19 §1.6); the `wm` feature carries it.

| Direction | Message | What |
|---|---|---|
| to head | `head.layout` | that head's arrangement of one world (unchanged; now resolved from its own profile) |
| to head | `wm.panels` | `{session, focus, panels[]}`: the world's panels as this head has them (`window`, `key`, `owner`, `title`, `number` badge, `state` shown/hidden/pending/minimised, `pinned`, `hiddenByUser`, `edge`, `float`, `attention`, `attentionText`, `count`, `since`) and the window this head has focused; State class, key `panels` |
| to engine | `wm.place` | `{session, window, op, arg}`: the user's move: `dock` (edge), `float` (`x,y,w,h` fractions), `tab` (other window), `untab`, `hide`, `show`, `reset`, `depth` (cells), `cycle` (on/off), `accept` (window = an owner: show its pending panels) |
| to engine | `wm.focus` | `{session, window}`: the user focused a panel (`""` or `world`: the world) |
| to engine | `wm.nav` | `{session, op, arg}`: a `/winnav` step resolved on the host for this head: `next`, `prev`, `left`, `right`, `up`, `down`, `goto N`, `world`, `attention` |

- **Profiles** persist on the host per display per world, keyed by the display's **identity** (its paired device id, not the connection id), in the host's `panel-layouts/<world>.json` under the front key `head:<device>`; they are saved at each change (as the WaypointMU Client saves its own) and loaded when that device's head attaches again, on any connection. The display needs no layout store of its own for remote worlds.
- **Keys.** A display that handles `^X` itself (the WaypointMU Client) moves focus in its own ring and reports `wm.focus`/`wm.place`; a key a display does not handle arrives as `head.key`, and a window key there (`^O`, `^X` + `n p o O arrows 0-9 a`) acts on **that head's** layout through the same path as `wm.nav`, never on the host terminal's.
- **Attention and badges** are part of `wm.panels`, so they work remotely; a panel's attention clears when that head focuses it.
- **Roles.** A viewer may change its own layout and focus (presentation only); `accept` needs operator.
- Old peers (no `wm`) get the proposal-only arrangement, as before.

### Media cues: only to displays that play sound (built)

Feature `media`: the host relays each CMCP `Sound.*` request (and wm theme sounds) as `media.cue` `{session, op, event, id, category, pack, volume, loops, tag, ts}` to every head that agreed `media` **and** whose `head.display` says `sound:true`; others never get it. Cues are the Cue class: never replayed, dropped when older than 2 s. A display plays an event from its own sound pack or recipe. Fetching sound files from the host by hash (`media.get`) is still to do.

### Packages over the link: ext.head `pkg` (built; read-only since 25 5.3)

An attached world's packages and scripts run in the rendering client and are installed into that
computer's library (25 5.3, owner 2026-12-04); `/package`, `/mudletrepo` and `/extensions` typed in
an attached world act on this computer (`RouteTyped`). A relay runs only packages installed on the
relay itself, managed there (its own terminal, wpmu's `/package`). Feature `pkg` (front/remote
`PkgHost`, served only when the engine sets `Server.Pkg`) lets a display **read** what the relay runs,
shown as "Runs on <relay>: manage it there":

| Message | Direction | Payload |
|---|---|---|
| `pkg.req` (with `id`) | to the engine | `{session, op, name, refresh, global}`; reads: `list`, `info`, `library` (the relay's library with each entry's state in the session's world; session optional), `grants`, `needs`, `settings` (not available yet), `scope`, `autoadd`, `repo`, `repoicon` |
| `pkg.res` (`reqId`) | to the head | `{world, msg, error, packages[], library[], grants, needs, rule, scope, repo, icon}` |
| `pkg.changed` | to every head | `{session, world, library}`: the relay's packages for a world changed (by its own `/package`), or with `library: true` its library |

Every operation that would change anything (`install`, `enable`, `disable`, `reload`, `uninstall`,
`update`, `activate`, `deactivate`, `order`, `suspend`, `resume`, `revoke`, `exclude`), and the older
`pkg.put` and `pkg.answer`, is refused `forbidden` with "Runs on <relay>: manage it there", whatever
the display's link role; the head side (`Link.Package`, `PackageUpload`) refuses them before sending.
There is no way to push packages or code to a relay from a display.

### Attached worlds' scripts run on the display: `Local` and ext.head `scripts` (built)

25 5.3 (owner, 2026-12-04) supersedes "packages of an attached world are its host's" above: an
attached world's packages and scripts run in the rendering client. front/remote `Local` is the
Link's sink: it keeps each attached session's world key (`host:port @relay`, `mpkg.RelayWorld`;
its folder is `@<relay>+<host>+<port>`, apart from every directly connected world), runs game
lines, prompts and GMCP/MSDP entries through the client's own pipeline (`LocalRunner`: the one a
direct connection uses) on the scripts' loop, and hands the front end's head what the scripts leave
(gagged lines are not shown, substitutions and added lines are; echoes and the relay's notices pass
unchanged). Entries from an attach's or a resync's backlog carry the key `replay` and run with
`live` false: display effects only. Scripts' `send`/`sendGMCP` go to `Local.Send`/`SendGMCP`, which
send over the link as the world's input; sends inside `Local.Typed` (the client's alias pass over
what the user typed) and `SendTyped` always go out.

Every other send is automatic and goes out only while this display holds the session's scripts
focus. Feature `scripts`: the engine sends `head.scripts {session, auto, lock, by}` to each head
when it changes (head attached or left, a `head.view`, or `Server.ScriptsChanged` from the engine
on a NAWS or lock change). The focus is the takeover lock's holder (`Server.Locked`), else the
primary head (`Server.Primary`, default `Hub.Primary`), else the first head of role operator or
better, so one display alone runs its background worlds. `auto` says this head is it, `by` names
it. On other displays automatic sends are dropped with one notice per session naming `by`;
display-only work (gauges, maps, windows) runs everywhere. An engine without the feature (older,
or no `Server.Sessions`) is treated as `auto` for every session, as before.

### Relays: what a typed line acts on, connecting there, reconnecting (built)

People call an engine a display is attached to a **relay** (a relay group in the WaypointMU Client's World manager, 27; wpmu's `/attach`). A world held by a relay runs its scripts there (R7), but the person typing in its tab sits at this computer, and some commands are plainly about this computer. The rule, kept in one table (`front/remote` `RouteTyped`, `LocalCommands`):

- **Client-level commands run here, whatever tab they are typed in.** `/connect` (it opens a world here, or on a relay with `-r`), the world list (`/addworld`, `/unworld`, `/listworlds`, `/saveworld`, `/renameworld`, `/worldset`, `/addtiny`), packages (`/package`, `/pkg`, `/mudletrepo`, `/extensions`), the program (`/quit`, `/exit`, `/restart`, `/suspend`, `/version`, `/features`, `/sh`, `/lcd`), the window and its tools (`/devtools`, `/winnav`, `/hints`, `/emoji`, `/help`, `/shortcuts`, `/copy`, `/speech`, `/bugreport`, `/diaglog`), libraries and the client's state (`/lib`, `/fetch_libs`, `/wpstate`, `/wpask`, `/wpmu_boot`), and `/attach`, `/detach`. `/@name` counts as `/name`.
- **Everything else typed in a relay's world goes to the relay** with the world's other input: game text, `/send`, `/def`, `/set`, `/trigger`, `/lua`, `/js`. `/package`, `/mudletrepo` and `/extensions` are client-level too: they act on this computer's library, attached worlds included (25 5.3).
- **wpmu** runs every command typed in an attached world itself, as TinyFugue does (its TF semantics do not change); only game text goes to the relay. The rule holds there as it is.

**Connecting on a relay** is part of `/connect` (`lang/tf` `WrapConnect`, used by both clients): `-r [relay]` opens the world on a relay (its address is sent when the world is defined here, otherwise it names the relay's own world), `-L` opens it here. After `-r` the next word is the relay when it names a paired relay (a relay beats a host or world of the same name; `-r --` or a quoted word forces the host reading); otherwise the relay used last, else the default relay, else the only paired relay; with several and none chosen, or none paired, `/connect` says so. A plain `/connect` follows the default ("Open new worlds on" in a relay group of the WaypointMU Client's World manager, `%connect_via` in wpmu: this computer unless set). TinyFugue's `-l -q -x -f -b` keep their meaning, and a `/connect` with no relay involved is TinyFugue's builtin, untouched. The last relay used is kept in `state.json` (section `gui`, or `tui` for wpmu). cairn-tf defines `/lconnect` (`/connect -L`) and `/rconnect` (`/connect -r`).

**Reconnecting** an ended world held by a relay is feature `session`: `session.reconnect` {session} (with `id`; operator), answered with SWP v1's `session.created` (`reqId`, the new session, which may have a new id) or an error. The relay connects that world again as its own `/connect` would (by name while the world is defined there, else at the session's address). A relay that does not serve the feature (a gtf `tf-squatterd`, a wpmu before it) is too old: the display says so in the world's ended strip instead of asking.

**Labels.** A relay world made with `/connect host port` has no name of its own (TinyFugue's `(unnamedN)`); a display shows it as `host:port @relay`, and the tab's hover text says which relay holds it.

## Several heads at once

gtf's model from SWP-GTF stays: every head has its own input line, its own current session (view) and its own size. Nobody's view moves anyone else's. Whoever sends, sends; every echo carries its `author`.

- **Presence:** `gtf.presence` lists every head, the local one included, with view and typing. Unchanged.
- **Attach vs view:** a head attaches to the sessions it wants entries for, and views one of them. It gets model and status traffic only for sessions it attached.
- **Focus for scripts:** the primary head of a session is the NAWS head. Prompts that need a person (a package Ask, a permission request) go to the local head if there is one, otherwise to admin heads; viewers and operators never get them. With no eligible head attached, the prompt is queued until an admin or local head attaches; the engine never answers for the player.

### Takeover: an exclusive lock, not a mode

Shared input stays the default. For the cases where one person must type alone (a password change, a fight), an admin head can take an exclusive lock on one session.

| Rule | Detail |
|---|---|
| Take | `head.lock` with `session` and `on:true`; admin or local only |
| Effect | Other heads' `send`, `head.key`, `head.act`, `head.ws` to that session get `locked`; they keep receiving |
| Ends | The holder releases it, detaches, or is idle for `head_lock_idle` minutes (`/set head_lock_idle`, default 10). The local user can always break a lock (`/squatter unlock`); an admin may break another admin's lock, and the holder gets a notice |
| Seen by all | `gtf.presence` shows `lock` on the holder |

## Sequencing, replay and backpressure

| Counter | Scope | Used for |
|---|---|---|
| `seq` | Per session, entries only | Attach and replay (unchanged), `ack`, unread counts, resync after overflow |
| `rev` | Per session, the widget model | Patches name the `base` rev they apply to; a head that sees a gap asks `model.get` |
| `rev` | Per key, state | Latest-value coalescing; stale values are discarded on arrival |
| `hseq` | Per head connection, all frames | Restart carry (`/restart`) and debugging; never replayed |

**Reconnect.** Unchanged algorithm from PROTOCOL.md 5.1 for entries (`attach` with `since`, `backlog` in chunks of 500, live entries buffered across the seam, `gap` when the ring lost them). After `backlog.done` the head also receives the current `model.snapshot`, `state` and `session.state`, so it is whole without replaying model history.

**Disk history.** Superseded by 23-persistent-scrollback.md: every world's lines are objects in one SQLite file (zstd-compressed records, batched crash-safe appends, bounded), written by wpmu interactive and headless alike; it survives a crash, `/restart` and (with `%scrollback_restore`) a normal start. `/scrollback export` still writes NDJSON.

### How a slow head is handled

1. The engine posts; `Hub` copies a reference into each head's outbox (no serialisation on the engine loop for remote heads: the writer goroutine encodes).
2. Outbox over 1000 messages or 4 MiB: apply the class drop rules above. Entries switch the head to **resync**: its queued entries are discarded and it is sent `head.resync` with the seq it will restart from.
3. The writer replays from the ring at the head's pace (chunks of 500, 256 KiB), then joins live traffic, exactly as on attach.
4. If the ring has moved past the head's position, the replay carries `gap`, as today.
5. A write blocked for 10 s, or no pong for 60 s: the connection is closed. Sessions and other heads are untouched.
6. Local heads use the same outbox and rules; the local TUI draws from it on its own goroutine, so a frozen terminal can't stall the engine either.

**Compression.** Feature `zstd`: frames over 16 KiB (backlog chunks, model snapshots) may be sent as a binary frame: one byte `0x01`, then the zstd-compressed JSON message (pure Go, `klauspost/compress/zstd`). `media.get` binary chunks are zstd too. Without the feature binary frames stay forbidden, as today; plain SWP v1 peers keep exactly what they negotiate today. Small live frames are never compressed.

## Security: today's pairing, clearer rights

Unchanged: TLS required except on loopback, self-signed certificate pinned by fingerprint, ed25519 device keys, one-time pairing codes (8 characters, 10 minutes, single use), rate limits per address, frame limits, state files 0600 in a 0700 directory, no secrets in logs, `noEcho` sends never recorded.

New: each paired device has a **role** and an optional **world allow-list**. A world hidden from a device is hidden in every message: lines, GMCP and MSDP state, the widget model, `state`, `tf.exec` output, `capture.result`, `session.list`, `gtf.presence` and `world.list`. Partial hiding would leak.

**What a remote head can never do:**
- Install, upgrade or remove packages, or answer a package Ask
- Change Security settings, grants or permissions, or pair devices
- Read world passwords, other secrets, or `noEcho` text
- Read or write files through the engine's vfs
- Run code that isn't a typed `/command` under the owner's execution policy (`squatter_commands`, `/restrict`)
- Push scripts, hooks or widget models into the engine

| Right | viewer | operator | admin | local |
|---|---|---|---|---|
| Receive entries, model, state, cues | yes | yes | yes | yes |
| View, presence, display | yes | yes | yes | yes |
| Send text, keys, widget actions, workspace commands | no | yes | yes | yes |
| resize, telnet.echo, typing | no | yes | yes | yes |
| capture.run (on an attached, visible session) | no | yes | yes | yes |
| Connect, disconnect, dismiss sessions | no | yes | yes | yes |
| gmcp.send, msdp.send | no | yes | yes | yes |
| Typed /commands, tf.exec | no | no | if allowed | yes |
| Edit worlds (no password read) | no | no | yes | yes |
| Exclusive lock | no | no | yes; may break another admin's (holder notified) | yes, and break any |
| Package and permission prompts | no | no | only with no local head | yes |
| Packages, Security settings, pairing | no | no | no | yes |

Legacy `owner` devices count as admin. Today's roles keep their meaning; only the last two rows are new restrictions, and today no remote peer can do those anyway.

## Script hooks: shape each head's view, never block it

Scripts (TF, Lua, JS) hook into the forwarding layer through one Go interface. Hooks run on the engine loop, against a per-head copy of the message, so they can never change the retained scrollback or another head's copy.

```go
package head

// Info is one head as scripts see it.
type Info struct {
    ID       string   // "local", "gui", or the connection id ("7")
    Device   string   // device id for remote heads, "" for local ones
    Name     string   // device or front-end name shown to people
    Role     Role     // Viewer, Operator, Admin, Local
    Remote   bool
    View     string   // session the head is looking at, "" for none
    Display  display.Caps
}

// Verdict is what a filter decides for one head.
type Verdict int

const (
    Keep    Verdict = iota // forward unchanged (the default)
    Replace                // forward the hook's modified copy
    Skip                   // don't show it to this head; seq stays contiguous
)

// Hooks are registered by language bindings (lang/tf, lang/lua, lang/js).
// Every method runs on the engine loop with a 2 ms budget per call.
type Hooks interface {
    Attached(h Info)                                  // a head attached a session
    Detached(h Info, reason string)                   // detach, disconnect, drop
    DisplayChanged(h Info)                            // h.Display changed
    FilterEntry(h Info, e *Entry) Verdict             // before an entry is queued for h
    FilterModel(h Info, p *ModelPatch) Verdict        // before a model patch is queued for h
    Input(h Info, in *Input) Verdict                  // before h's input reaches the engine
}

// Hub is the forwarding layer the engine posts to (full method set in 03).
type Hub interface {
    Post(m Message)                       // non-blocking; never fails
    Echo(headID string, spans []line.Span) // head-only text: not retained, not replayed
    SetModelVariant(headID, session string, p *ModelPatch) // per-head overlay on the shared model
    List() []Info
    AddHooks(owner string, h Hooks) (remove func())
}
```

### Hook points

| Point | Lua and JS | TF |
|---|---|---|
| Head attached | `wpmu.head.on("attach", fn)` | `/def -hHEAD_ATTACH` |
| Head detached | `wpmu.head.on("detach", fn)` | `/def -hHEAD_DETACH` |
| Display changed | `wpmu.head.on("display", fn)` | `/def -hHEAD_DISPLAY` |
| Before an entry goes to a head | `wpmu.head.filter(fn)` | not offered |
| Before a model patch goes to a head | `wpmu.head.filterModel(fn)` | not offered |
| Before a head's input | `wpmu.head.onInput(fn)` | not offered |
| Head-only text | `wpmu.head.echo(id, text)` | `/head_echo -h<id> text` |
| Per-head widget overlay | `wpmu.head.variant(id, session, patch)` | not offered |
| List heads | `wpmu.head.list()` | `head_list()` |

TF gets the events and head-only text only, so wpmu's TF surface stays small and TF compatibility isn't touched. The `HEAD_ATTACH`, `HEAD_DETACH` and `HEAD_DISPLAY` hooks ship after gtfparser v0.0.14 adds client-defined hook events; the existing `SQUAT_*` hooks stay. Mudlet packages see `sysWindowResizeEvent` when the primary head's size changes.

### Rules that keep forwarding solid

1. **Budget.** 2 ms per call, measured per hook and head. Overrun, error or panic: the hook is switched off for that head, a one-line warning goes to the local head, and the message is forwarded as `Keep`.
2. **Copies only.** A filter gets that head's copy. The ring, the model and other heads never see its changes.
3. **Seq stays contiguous.** `Skip` sends `{seq, skip:true}` so replay and acks still line up.
4. **Filters run on replay too.** A reconnecting head is filtered by today's hooks, so it sees what a live head would.
5. **No waiting.** Hooks can't do I/O or wait for anything: the language bindings refuse blocking calls inside them.
6. **Input hooks can't escalate.** They can rewrite or drop a head's input, never change its role. Rewritten input is checked against the role again.
7. **Secrets never reach hooks.** `noEcho` sends bypass `Input` hooks entirely.

## Versioning and today's clients

Nothing changes for a peer that doesn't ask. SWP stays version 1; `ext.gtf` v1 keeps its features (`author`, `presence`, `typing`, `naws`, `worlds`). The new behaviour is a second extension, `ext.head` v1, negotiated in `hello`/`welcome` with the same rules: `v`, `minV`, feature intersection, unknown names ignored, no message of an unagreed feature.

```
hello   {"v":1,"t":"hello", ...,
         "ext":{"gtf":{"v":1,"features":["author","presence","typing","naws","worlds"]},
                "head":{"v":1,"features":["display","model","status","media","notify",
                                          "keys","act","telnet","resync","zstd","lock",
                                          "workspace","capture"]}}}
welcome {"v":1,"t":"welcome", ...,
         "ext":{"head":{"v":1,"serverV":1,"id":"7","features":[...agreed...],
                "limits":{"outboxMsgs":1000,"outboxBytes":4194304,"hookMs":2,"cueMaxAgeMs":2000}}}}
```

| Peer | Gets |
|---|---|
| Plain SWP (old squatClient, squatterd-era) | Exactly today's traffic. A slow plain peer is still dropped at 1000 frames: it can't understand `head.resync` |
| ext.gtf only | Today's shared-control behaviour |
| ext.head | Everything on this page, per agreed feature |
| Wire break ever needed | SWP v2 with its own `v`; the server keeps serving v1 for two releases |

**Restart carry.** wpmu's `/restart` carries connections (Quiesce, Export, Adopt). As built: `remote.Server.Export`/`Adopt` carry each `ext.head` peer's agreed features, display record and view; the new process attaches it to its hub, which queues a full model snapshot (the outbox is not carried: the snapshot replaces it, and SWP text continues by seq). Lock and workspace focus join when those features are built.

## ext.head v1 as built

The extension lives in `front/remote` (it encodes the hub's messages, so it sits with the front ends; `internal/archtest` keeps engine packages from importing front ends). The wire half of resync is `swp/wire/resync.go`.

| Piece | What it does |
|---|---|
| `remote.Server` | Plugged into a `wire.Backend`: `Welcome` (from `WelcomeExt`) negotiates, arms resync and attaches a `remote.Head` to the hub; `Handle` (from `HandleExt`) turns the head's frames into hub input; `Left` (from `PeerLeft`) detaches it |
| `remote.Head` | A `head.Head`: `Deliver` encodes what the hub gives it. `ui.Snapshot` is `model.snapshot`, `ui.Update` is `model.patch` (its `seq` is the tree's rev; a head that sees a gap asks `model.get`), `gui.Layout` is `head.layout`, `gui.Event` is `head.event` (`keep` for the State class) |
| `remote.Link` | The head side: dials with TLS and a pinned fingerprint (trust on first use when none is stored), the device key and a one-time pairing code; attaches every session from the last seq it holds; delivers everything to a local `head.Head` with the payloads the engine posts in process (`line.Line` for SWP entries, `ui.Snapshot`, `ui.Update`, `gui.Layout`, `gui.Event`). `Link.Input` takes a `head.Input`, so a front end's head is wired to a remote engine by passing it as the head's input function |

**Features built:** `display`, `model`, `layout`, `status`, `notify`, `keys`, `act`, `telnet`, `resync`, `view`, `lines`, `wm`, `media`, `pkg`, `session` and `worlds` (the relay's world book, read by every display and edited by admin displays: 27; "What the game sees" and "Relays" above). Three are additions to the list above: `layout` (window-manager arrangements per head, `head.layout`), `view` (`head.view` {session}: the session the head looks at, for NAWS and `wpmu.display()`) and `lines` (`head.lines`: output for an engine that posts lines to its hub instead of serving SWP entries; wpmu serves entries, so it does not use it). `head.cmd` {session, name, args} carries the window's non-typed requests (`gui.Command`) under feature `act`. Status rows and notices travel as `head.event` {session, key, keep, name, data} rather than separate `status` and `notify` messages: the engine already names them for its in-process heads.

**Resync, as built.** The hub's per-head outbox resyncs a head's model and state from its snapshot (`Hub.Resync`). SWP entries are resynced on the wire: when an armed peer's queue fills, everything queued is dropped, `head.resync` {reason} is queued alone and every further frame is dropped; the head answers `head.resynced`, the engine detaches it from every session and lets frames through again, and the head re-attaches each session with `since` = the last seq it holds. Because nothing reaches the head between `head.resync` and its own attaches, its de-duplication floor never passes an entry it lost; replay comes from the ring with the PROTOCOL.md 5.1 seam. Plain peers are still dropped.

**Link states** are squatClient's: `attached` (live), `detached` (`Suspend`: sessions detached, connection kept, sessions keep running in the engine), `unreachable` (with a problem: `unreachable`, `fingerprint_mismatch`, `auth_failed`, `rate_limited`, `connection_lost`), plus `connecting`, `idle`, `closed`. `Resume` re-attaches (connecting again first when needed) and the ring replays what was missed. `AutoReconnect` retries a lost link with backoff, never after a fingerprint or auth refusal.

**In wpmu.** `wpmu --headless` with `squatter=on` serves ext.head: a peer that offers it is a `remote.Head` on wpmu's hub (a plain or ext.gtf-only peer is served as before). The hub forwards the widget trees (snapshot on attach and resync, then every `ui.Update`) and each world's window-manager arrangement for that head, once its `head.display` has attached it to every world's window manager at its size. Headless, `wpmu.display()` answers for the primary remote head, or before any has attached for `%headless_display` (`gui` by default, so a CMCP game's screens exist for the first window), and cmcp-0.2 keeps its own view (wpmu does not take the screen over with `cmcp.host`), so its screens are widget trees in window-manager windows that every head draws. An interactive wpmu is a head of another with `/attach host[:port] [code]`, `/attach suspend|resume|status` and `/detach`; the engine's sessions appear as `world@host` worlds (text only: their CMCP screens are drawn by the WaypointMU Client). The end-to-end test is wpmu's `TestHeadlessAttachLive` against the Evennia test game.

**Not built yet:** `media.get`, `zstd`, `lock`, `workspace`, `head.prompt`/`head.answer`, `head.display.all`, the world allow-list per device, and the script hooks beyond the Go interface.

## GMCP+ through a relay

Owner, 2026-12-07: a game's packages are not installed on the relay. They pass through it to the
rendering client, which installs them. Someone at the relay itself may still install there, for
the relay.

**The relay holds one GNext session and shares it** (`gmcp/gnext/mux`, which imports neither the
presentation nor the packaging standard). Every attached display that joins is a port. The relay
never installs, runs or asks about a game's package for a display. A headless relay ignores the
game's offers and speaks GNext for itself only when its owner installed GMCP+ packages there. An
interactive wpmu that is also a relay is one more port, with its own consent for its own screen.

**ext.head feature `gplus`** (operator or better; a viewer gets text):

| Frame | Direction | Meaning |
|---|---|---|
| `gplus.join {session, caps}` | to engine | this display presents the session; caps: classes, widgets, `GNext` (and `GNext.Integrity`), the parts of the standard it lacks, max body |
| `gplus.leave {session}` | to engine | |
| `gplus.send {session, pkg, data}` | to engine | `GNext.Subscribe`, `Unsubscribe`, `Resync`, `Cmd`, `Package.State`, `Support.Report`, `Relay.Listen`; anything else is dropped |
| `gplus.fetch {session, pkgId, version, manifest, offset}` | to engine | the relay fetches an offered archive; answered `gplus.blob` in chunks |
| `gplus.open {session}` | to head | (re)start: drop what was presented and attach |
| `gplus.msg {session, pkg, data}` | to head | the game's GNext and subscribed data messages |
| `gplus.close {session, reason}` | to head | no GNext session now |

**Several displays with different capabilities.** The game is told the union of classes and widgets, only those parts of the standard that every
display lacks (`unsupported` in `GNext.Core.Client`, ADR 0011), and the smallest max body, so it
offers what any display can draw; each display picks its own layout variants. When a join widens
the union the relay sends the `GNext` entry of `Core.Supports` again, which asks the game for a new
welcome (GMCP+ 2.2.3). Packages of other specifications (`Char.*`, `Room.*`) are never subscribed: a
display names them in `GNext.Relay.Listen` and the relay lists them in `Core.Supports` (ADR 0009).
Names under `GNext.Relay.` are never sent to the game, and are ignored if a game sends one (ADR 0007). Subscriptions are the
union; a package is unsubscribed when no display wants it. Command ids are rewritten and a reply
goes only to its sender. A package is reported `running` to the game while any display runs it. A
command made by the player's action is sent from any display; an automatic one only from the
display holding the scripts focus.

**Listened messages** (GMCP+ 2.3.3). A display says what its packages listen for with
`GNext.Relay.Listen {names}`, all of it each time; it never reaches the game. The relay holds the
union in `Core.Supports` while the displays want it. The messages are ordinary GMCP and reach a
display as any GMCP does: live ones are heard, replayed ones are not.

**Attach, detach, reattach.** The relay keeps, per game session and only as data: the welcome, the
offers (with inline chunks, 2 MiB), and the current document of each subscribed package (merge
patches applied; 1 MiB each, 8 MiB in all; a document is passed on as the bare message body, and wrapped only when integrity is negotiated), places included (`Player.Place` is a data package). A
joining display gets `open`, the welcome, offers and chunks; its subscriptions are answered from
the kept documents at once and passed to the game as well. Events and sounds are not kept. A
display that leaves, suspends or loses its link drops out of the union. Nothing GNext is announced
for a world until a display (or the relay's own screen) wants it. A new game connection is a new
session the displays join. A slow display that is resynced is opened again.

While a display is joined, `GNext.*` and the data it subscribed are not put in the scrollback ring.

**Install on the rendering client.** Its own consent, trust, developer mode, store and
`<world>.gndata.json`, with the world keyed `host:port @relay` (27). It fetches the archive itself;
an address it cannot reach is fetched by the relay: only the address of an offer the game made on
that session, https on the game's own host (or http when game and address are both on the relay's
computer, which needs developer mode on the display), at most 16 MiB. Size, hash and release are
checked on the display. An offer's "127.0.0.1" is the relay's computer, never the display's, and
such a game's origin is filed as `<relay>.relay.invalid`, so trust given to a local game does not
carry to it.

**Older ends.** Without `gplus` on either side the world is text, as before, with no errors.

## Message catalogue

Existing messages keep their fields from PROTOCOL.md and SWP-GTF.md; only additions are listed for them. Every new message is only sent or accepted when its feature was agreed.

### Kept, with additions

| t | Direction | Addition |
|---|---|---|
| `hello` / `welcome` | both | `ext.head` as above |
| `line` | to head | `skip:true` (filtered out for this head), `author` unchanged; spans may carry `lk` (the whole link: `k` send\|prompt\|url, `url`, `hrefs`, `hints`, `hint`, `expire`, `src`), `ov`, `hid`, `tags` (23); `link` is still set for older peers |
| `session.state` | to head | `remoteEcho` also changes after `telnet.echo`; `lock` holder; optional `gameType` and `gameTypeSource` (the holder's game type for the connection and what decided it; omitted while unknown; re-sent when detection changes it) |
| `attached` | to head | `modelRev`: the rev the snapshot after `backlog.done` will carry |
| `gtf.presence` | to head | `lock`, `front` (gui or tui) per head |
| `send`, `attach`, `detach`, `ack`, `resize`, `caps`, `gmcp.send`, `msdp.send`, `tf.exec`, `world.*`, `session.*`, `ping`/`pong`, `error` | both | none |

### New in ext.head v1

Feature `devtools` (24-execution-contexts.md section 3.5, 17): `devtools.cmd` (head to engine),
`devtools.res` and `devtools.evt` (engine to head) carry the debug protocol's JSON unchanged,
including the Network, Events and Console streams. Offered only when the host's
`devtools_remote` is `admin` (Local and Admin heads) or `operator` (Operator heads too); Viewer
heads never.

| t | Dir | Feature | Fields |
|---|---|---|---|
| `head.display` | to engine | display | `front` gui\|tui, `color` 16\|256\|24, `cols`, `rows`, `px` {w,h}, `cell` {w,h}, `images` kitty\|sixel\|none, `mouse`, `links`, `unicode`, `sound`, `screenreader`, `workspace` window\|altscreen\|none |
| `wm.panels` | to head | wm | `session`, `focus`, `panels` [{`window`, `key`, `owner`, `title`, `number`, `state`, `pinned`, `hiddenByUser`, `edge`, `float`, `attention`, `attentionText`, `count`, `since`}] |
| `wm.place` | to engine | wm | `session`, `window`, `op` dock\|float\|tab\|untab\|hide\|show\|reset\|depth\|cycle\|accept, `arg` |
| `wm.focus` | to engine | wm | `session`, `window` (`""` or `world`: the world) |
| `wm.nav` | to engine | wm | `session`, `op` next\|prev\|left\|right\|up\|down\|goto\|world\|attention, `arg` |
| `head.display.all` | to head | display | `heads`: [{`id`, `display`}], sent on change; lets a GUI show what other heads can do |
| `model.snapshot` | to head | model | `session`, `rev`, `tree` (widget standard, including workspace surfaces), `variant` (per-head overlay, optional) |
| `model.patch` | to head | model | `session`, `base`, `rev`, `ops` (JSON Merge Patch on nodes by id) |
| `model.get` | to engine | model | `session`; answered with `model.snapshot` |
| `status` | to head | status | `session`, `rows`: [{`id`, `spans`}], `rev` |
| `media.cue` | to head | media | `session`, `ts`, `op` play\|stop\|pause\|update, `event`, `id`, `category`, `pack`, `sha256`, `volume`, `loops`, `tag`; sent only to heads whose `head.display` has `sound`. As built the head plays `event` from its own sound pack or recipe; fetching the file from the engine by hash (`media.get`) is to do |
| `media.get` | to engine | media | `sha256`; answered with the bytes in chunks (zstd binary with `zstd`, base64 otherwise). Media always comes from the engine by hash; heads never fetch the game's URLs |
| `notify` | to head | notify | `session`, `title`, `body`, `level` info\|alert, `keep` (retain as an entry) |
| `head.key` | to engine | keys | `session`, `key` (wpmu key name, e.g. `F5`, `^X`), `mods` |
| `head.act` | to engine | act | `session`, `rev`, `node` (widget id), `action`, `value` (for inputs and sliders) |
| `head.ws` | to engine | workspace | `session`, `workspace` (id), `op` command\|key\|dialog\|focus\|close, `cmd`, `key`, `dialog` (id), `button`, `values` |
| `telnet.echo` | to engine | telnet | `session`, `local` (true = DONT ECHO, false = DO ECHO) |
| `capture.run` | to engine | capture | `id`, `session`, `cmds` [string, at most 256], `timeout` (ms, max 30000, default 10000), `accept` (Go regular expression, optional), `marker` (marker command template, optional) |
| `capture.result` | to head | capture | `reqId`, `lines` [string] or `error` (`timeout`, `forbidden`, `no_session`, `bad_request`, `internal`) and `message` |
| `head.resync` | to head | resync | `session`, `from` (first seq to be replayed), `reason` overflow\|filter |
| `head.echo` | to head | notify | `session`, `spans`; not retained, never replayed |
| `head.lock` | to engine | lock | `session`, `on`; reply `head.locked` {session, holder} |
| `head.prompt` / `head.answer` | both | notify | package and permission prompts to an eligible admin head: `id`, `kind`, `text`, `choices`; answer `id`, `choice` |

New error codes: `locked`, `stale_rev` (a `head.act` or `model.patch` base no longer current), `policy_denied` (reserved by SWP-GTF, now emitted).

**Remote capture.** When an extension in the WaypointMU Client (for example the object editor, 11) calls `wpmu.session.capture` on a session held by `wpmu --headless`, the client's engine checks the extension's `session:capture` grant locally, then sends `capture.run`; the holding engine runs `Session.Capture` with the same marker rules and returns the captured lines in `capture.result`. Captured lines are not entries: they are never retained, replayed, or shown to other heads.

As built (2026-12-04, `front/remote/capture.go`): feature `capture` is offered when the engine sets `Server.Capture` (called on the loop; the engine answers `remote.ErrCaptureForbidden` for a session hidden from the device and `session.ErrCaptureEnded` for one it does not hold); a viewer device is answered `forbidden` without asking the engine; `Link.Capture(ctx, session, cmds, opts)` returns the lines or an error wrapping the session package's capture errors, and `remote.ErrNoCapture` from an engine older than the feature. A remote capture never shows its lines (`visible` is not sent). wpmu's and the WaypointMU Client's wiring (the held session's `session.Capturer` behind `Server.Capture`, and `Link.Capture` behind the scripts' capture for a relay world) is step 2 of 11's object editor plan.

## Refactor steps from today's code

1. **One SWP copy.** Move gtf's `internal/squatter/{wire,proto,auth,scrollback,tlsutil}` (the newer copy, with `carry`, `wsconn`, `Ext`) to `waypointmu/swp`. squatClientDaemon's `pkg/{wire,proto,auth}` retire with it.
2. **Extract the hub.** The forwarding decisions in gtf's squatter backend (origin tagging: what remote clients see) become `head.Hub` with the class table and per-head outboxes. Behaviour identical; tests from `squatter_test.go` and `gtf_test.go` move with it.
3. **gtf's terminal (becoming wpmu) becomes a head.** front/tui reads from its outbox. The "local" pseudo-peer in presence and NAWS becomes a real head. `wpmu --headless` starts with none.
4. **The WaypointMU Client is a head.** In-process: front/gui on the same hub (replaces today's direct engine use in squatClient's `internal/app`). Remote: the swp client with `ext.head` (replaces attaching to squatterd).
5. **Resync instead of drop.** Overflow switches an ext.head peer to resync; plain peers keep today's drop.
6. **ext.head features.** In order: `display`, `telnet`, `status`, `resync`, `model`, `act`, `keys`, `media`, `notify`, `lock`, `zstd`, `capture`, `workspace`.
7. **Hooks.** Go interface first, then Lua and JS bindings, then the three TF hooks and `/head_echo`.

### Tests that must exist before each step ships

- A frozen head (never reads) and a frozen local TUI: engine latency for other heads unchanged; benchmark gate
- Overflow then resync: no entry lost or duplicated at either seam
- Replay seam with filters on: a filtered head sees the same as live
- Hook overrun, error and panic: forwarding continues, hook disabled for that head only
- Plain, ext.gtf-only and ext.head peers attached at once, as SWP-GTF already tests
- NAWS: rows follow columns; headless with no heads keeps the last size
- Restart carry with hub state, including a head mid-resync
- Role table: every forbidden pair answered `forbidden`
- Remote capture: markers never shown on any head; timeout and hidden-world cases answered with the right error

## Decisions applied

Every open question is decided in 01-decisions.md and the text above follows it: disk logs on headless wpmu are opt-in, per session, `.ndjson.zst` (Q-FWD1, R2c); the lock idle timeout is `/set head_lock_idle` (default 10 minutes) and an admin may break another admin's lock with a notice (Q-FWD2); prompts with no eligible head are queued (Q-FWD3); media goes by hash through the engine (Q-FWD4); a hidden world is hidden in every message (Q-FWD6); compression is zstd, not deflate (R2d); the TF head hooks follow gtfparser v0.0.14 (C18); "squatter" keeps its name everywhere, including SWP and its `gtf.*`/`ext.gtf` wire names (N1). The `workspace` and `capture` features were added from 11.

Built on: squatClientDaemon `docs/PROTOCOL.md` (SWP v1), gtf `docs/SQUATTER.md` and `docs/SWP-GTF.md`, gtf `internal/squatter` (wire, carry, wsconn, naws, ext).
