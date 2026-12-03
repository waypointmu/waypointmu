# front/tui

The terminal renderer for the widget tree and the window manager (docs/design/04, 13).

- **Scene** (`scene.go`): an immutable copy of one head's arrangement, window trees (variants applied), frame and theme. `SceneFromWM` builds it on the loop; `BuildScene` builds it from a `ui.Snapshot` plus a `Layout` message, which is what `Head` does.
- **Compose** (`paint.go`): draws a Scene into a cell `Buffer` (z-order by drawing order, clipping per window and widget, wide runes), painting every catalogue widget in its terminal form: LCARS frame with elbow column, bands, nav and LOG pill; pill buttons; eighth-block gauges coloured by level; radar dish with contacts by bearing and range; spark lines; tables, trees, kv; menubar with `&` accelerators; statusbar; editor with line numbers; unified diff; images, canvases, sprites and scenes as their alt text; `cmcp.*` (CMCP 0.2's widget vocabulary, `cmcp.go`) in the text forms wpmu's built-in CMCP client draws: section tabs, bars, pill buttons, tables, lists and logs with overflow markers, contact pickers, team assigners, helm controls, radar. Red and yellow alert use the theme's state palette.
- **CMCP arrangement** (`arrange.go`): a window whose tree holds `cmcp.*` widgets is laid out with wpmu's CMCP arranger (rows that do not fit restack as columns, rows of buttons wrap, the game text takes what the widgets leave and is framed as GAME OUTPUT, the last children are cut first) instead of `ui.Solve`. `WidgetRects` reports where a widget kind was drawn (a host puts its text view on the `textport`).
- **Renderer** (`render.go`): keeps the last frame and writes only changed cells, inside synchronized update (mode 2026) when `Caps.Features.Sync`; colours at `Caps.Depth`: 24-bit SGR, or the display package's OKLab quantiser for 256 and 16 (with its contrast guard), or attributes only in mono.
- **Input** (`input.go`): decoded `Event`s (keys, SGR mouse, paste, resize). Tab and Shift-Tab move the focus ring (reverse video) over focusable widgets; F6 and Shift-F6 cycle windows; Alt-; shows hint labels on every target (home-row letters, typed to activate, Esc leaves); Enter or Space activates; a left click activates the widget under it. Results come back as `Activation`s.
- **Reader** (`reader.go`): with `Caps.Reader`, a linear text form (role, label, value per line, no drawing characters).
- **Head** (`head.go`): a `head.Head` that follows `ui.Snapshot`, `ui.Update` (out of sequence calls `OnResync`), `Layout` and `display.Caps` payloads and redraws per batch; `HandleInput` routes activations to `OnActivate`.

## Not yet wired

- **wpmu**: its terminal UI still draws with its own compositor (internal/ui, internal/cmcpui, internal/layout). To switch: create a `tui.Head` for the local terminal with the resolved `display.Caps`, attach it to the hub, send `LayoutFromWM` messages (State class, key "wm.layout") whenever the arrangement or theme changes, feed decoded input events (wpmu's reader already decodes CSI and SGR mouse) to `HandleInput`, and route `Activation`s to the window manager (`focus`) and the trees' `On` actions (commands at the C14 send boundary, callbacks to their owner).
- **Input editing inside widgets** (typing into `input`, `editor`, `slider` adjustment): the focus and activation are here; text editing belongs to wpmu's line editor and the editor widget's own key handling.
- **Images**: kitty, iTerm2, sixel and half-block drawing of `image`/`sprite` sources; today their alt text is shown.
- **Links**: OSC 8 for `link` widgets with an `href`, and MXP links inside console lines (spans with link actions from the line decoder) as hint targets.
- **Animations** (`animate`) and a patch-rate cap.
