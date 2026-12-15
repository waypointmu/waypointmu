# lang/tf

The TinyFugue binding. gtfparser (pinned, tagged on GitHub) keeps every TF meaning; this package is
the host gtfparser talks to. The design is `docs/design/08-tf-split.md`; ruling R1: gtf (now wpmu)
is the TF reference.

## What is here

- `Host` (host.go): the single gtfparser host. It answers the interpreter's host interfaces
  (Host, EchoHost, WorldHost, ConnectHost, FgHost, SocketHost, IdleHost, TermHost, KeyHost,
  Notifier, HelpHost, MoreHost, WindowHost, LineHost, PromptHost, LimitHost, AttrEchoHost,
  HookDisplayHost, WorldInfoHost; compile-time assertions) and keeps the decisions TinyFugue
  makes: where a hook message goes (world output, alert or the foreground screen), what /dc
  prints, how the socket list reads (dead sockets show `(null)`), what each Notify event asks
  for. Moved from gtf's `internal/client/hosts.go` without behaviour change.
- `Client` (client.go): what the embedding program provides: `Output`, `Sessions` and `Terminal`
  primitives keyed by world name. wpmu implements it in `internal/client/hosts.go`.
- `/reconnect [world]` (reconnect.go): the one command both clients add to TinyFugue's (TF has
  none). It connects the current world (or the one named) again at exactly the address it last
  connected to, through the client's normal connect path, so LOGIN, the automatic login and
  CONNECT run as for /connect. It reaches "(unnamedN)" worlds, which TF forgets when their
  connection closes and /connect by name therefore cannot. A world still connected (or
  connecting) prints `% world is still connected; /dc first` and nothing happens. `Host.Reconnect`
  is the same code for a client's own Reconnect button. Attach installs it.
- `AttrCtx`, `KeyCode`: the interpreter's attribute context and the xterm key-code table.
- The unmodified TinyFugue library is not here: per ruling R6 it is the `tf-lib` library in github.com/waypointmu/waypointmu-libs, installed next to the binary or downloaded on first run (package `pkg`), and lang/tf takes its directory.

Usage: `h := tf.NewHost(client); in := gtfparser.New(h, ...); h.Attach(in)`. Everything runs on the
engine loop (core.Loop).

## Still in wpmu, moving here in later steps

- The line pipeline (`processLine`, `showWorldLine` and the PREACTIVITY/ACTIVITY/BGTEXT/BGTRIG
  hooks) -> `dispatch.go`, `hooks.go`.
- Typed input and key handling -> `input.go`, `keys.go` (KeySuspender for workspaces).
- RunDue/NextDue on core.Loop (wpmu `internal/client/engine.go`) -> `loop.go`.
- /restart state carry (wpmu `restart*.go`).
- Attribute rendering to cells -> spans, once `line.Span` exists.
- gtfparser v0.0.14 items: client hook events, the /localecho handshake (`ConfirmLocalEcho`),
  `FileHost` over vfs.

## Pending ports from squatClientDaemon (features wpmu lacks; not ported yet)

- The multi-session event bus GUI heads need (sCD `pkg/engine`, `pkg/tfengine`).
- `/log` into the logs directory (sCD `pkg/tfengine/extension.go`).
- The `/version` wording for the desktop client (sCD `pkg/tfengine/extension.go`).

squatClient still runs on squatClientDaemon's `tfengine` until it retires.

Guide (TinyFugue compatibility, engine notes, writing scripts): `docs/guide/index.md`.
