# front/gui

The WaypointMU Client's window as a head on the engine's hub (docs/design/05-forwarding.md). The
Wails bindings and the React front end live in `waypointmu-client`; this package has no Wails
dependency: it emits through an `Emitter` (the client wraps `runtime.EventsEmit`).

- **Head** (`head.go`): a `head.Head`. `Deliver` (on the hub's writer goroutine) follows the model
  stream and the output and emits:

  | Payload | Event | Data |
  |---|---|---|
  | `line.Line`, `Line`, `Lines` | `lines` | every line of the batch, in order, one event |
  | `ui.Snapshot` | `model.snapshot` | the trees (the head keeps its own copy) |
  | `ui.Update` | `model.update` | applied to the copy first; out of sequence it is not emitted and `OnResync` asks for a snapshot |
  | `Layout` | `model.layout` | a world's window-manager arrangement for this head (`LayoutFromWM`) |
  | `display.Caps` | `display` | what the engine believes the window can show |
  | `Event` | its `Name` | assembly-defined (session state, status, notices, bell, ...) |

  `Model()` returns the copy, for a window that reloads.

  A `ui.Snapshot` replaces the whole copy, so post `Trees.Snapshot("")` (every session). Post
  `ui.Update`s as `head.Entry` (ordered; an overflowing outbox falls back to the hub's `Snapshot`).
  As `head.Model` they coalesce to the newest per session, which leaves gaps the head turns into
  `OnResync`; answer a resync with `PostTo(head, Message{Class: head.Reply, Payload: snapshot})`
  (Reply is never coalesced or dropped).
- **Input** (`head.go`): `SendLine`, `Key`, `Activate` (an `Activation` on a widget), `Resize`
  (`display.GUICaps`), `Focus` and `Command` become `head.Input` handed to the hub's `Input`, which
  posts them to the loop; the assembly's `head.Options.OnInput` decides what they do (TF input,
  the send boundary, `ui.Trees.Emit`, `wm.Focus`).
- **Wire form** (`wire.go`): `Line` and `Span` as the frontend contract has them (`fg`/`bg` a
  palette index or `#rrggbb`, attribute flags, links with their kind), converted from `line.Line`.

Front ends never import each other or a language binding (`internal/archtest`), so the GUI's
assembly (sessions, TF, Lua, JS, the window manager) is in waypointmu-client.
