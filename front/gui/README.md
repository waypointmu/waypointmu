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

## Mudlet's windows (docs/design/14, "Phase 2")

A world in Mudlet mode shows its labels, miniconsoles, gauges and user windows through the window
manager: a float window `mudlet` whose root widget is `layer`, plus a window `mudlet:<name>` per user
window. They arrive in the model stream like any tree; the React side draws them with the CSS subset:

- `layer`: an overlay covering the output pane, no border or fill of its own; children are placed
  absolutely by their px layout (`x`, `y`, `w`, `h`, `hidden`). `inset` ({top, right, bottom, left}
  px) is the margin to keep free around the game text (Mudlet's borders), `bg` its colour.
- `label`: `style.css` is a declaration map already reduced to the honoured subset (colours,
  gradients, border and radius, font size/family/weight/style, text decoration, alignment, padding,
  margin, background images); apply it as the element's style and nothing else. `hover` is the
  style while the pointer is over it. `runs` are lines of styled runs (`t`, `fg`, `bg`, `b`, `i`,
  `u`, `s`, `size`, `font`, `link`); `align`/`valign` place the block; `image` is a path in the
  world's Mudlet home; events `click`, `dblclick`, `release`, `move`, `wheel`, `hover`, `leave` go
  back as activations with `{x, y, globalX, globalY, button}` as the value.
- `console`: `lines` are lists of runs; `bg`, `size` (pt), `font`, `follow` (stay at the end).
- `cmdline` (`submit` with the text) and `editor` (`change` with the text) as their catalogue forms.

Text written with Mudlet's `echoLink`/`echoPopup` carries links `mudlet:<n>`; a click goes back as
a command the assembly hands to the Mudlet layer (`Layer.ActivateLink`).
