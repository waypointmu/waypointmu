# waypointmu/ui

The widget tree model (docs/design/04-widget-display-standard.md, 03-go-client-api.md "ui"). Model only: nothing here draws.

- `Node`, `Layout`, `Action`, `Surface`: CMCP's node shape plus the generic catalogue, abs layout, `only` and per-front-end (`gui`/`tui`) overrides.
- `catalogue.go`: every widget of section 3 (containers, text, data, input, graphics, tool widgets, the workspace root, dialogs) with typed props and declared events; any `cmcp.<name>` is CMCP's domain catalogue and keeps CMCP 0.2's own props. Nodes are validated on mount and after every Apply; a failed Apply changes nothing.
- `Trees` (loop-owned): Mount, Apply, Unmount, Bind, SetData, Snapshot, Emit, Subscribe. Every change is an `Update` (tree, seq, ordered `Patch`es, JSON-stable op names); `Snapshot.Apply` replays updates, so heads and renderers follow a snapshot plus patches (05).
- Bindings: `@root.a.b` and CMCP's `@root.Pkg.Name:field.sub` paths, evaluated natively when data changes (`SetData`), producing `set_prop` patches only for values that changed. The first owner of a data root owns it.
- `Solve`: the layout solver: c, px, %, fr, auto, CMCP abstract units, sums (`100%-20px`), far-edge x/y (`-10c`); min/max; collapse; row reflow to a column when minimums do not fit; overflow; grid; stack; abs; overlay dialogs. Boxes in fractional cells, rounded cell edges that tile, and pixels (8 x 16 px cells unless measured).
- Workspaces: menubar, panes (splits with sizes), statusbar, key map, focus, dialogs (`Dialog`, `Prompt`, `Confirm`, `Pick`), commands and keys delivered as `workspace.command` / `workspace.key` / `workspace.change` / `workspace.closed`. Opening fails with `ErrUnsupported` when no head is attached.
- `Theme`: tokens as data.

## Differences from the original drafts (now recorded in docs/design/03 and 04)

- `Owner` is a string until `perm.Principal` exists.
- `Trees.Snapshot` returns a `Snapshot` (trees with surface, owner, session, seq) rather than `[]*Node`, because followers need the seq to detect a missed update.
- Bindings are data paths only. CMCP's expression language can be added behind the same `Bind` call when cmcp-0.2 needs it.
- `auto` sizes share free space like `1fr`; content-size measurement is a front-end matter.

## Still to do (later steps)

- Wiring: engine `UI()`, heads following `Subscribe` (forwarding 05, `ext.head` model stream), `gmcp` data root fed by waypointmu/gmcp, the event catalogue names (`ui.*` events, Mudlet sys* names via lang/lua).
- Renderers: `front/tui` (cells, colour quantising, the degradation tables of 04 section 3) and `front/gui` (React in the WaypointMU Client).
- Script APIs: `wpmu.ui.*` in lang/lua and lang/js, and `ws.*` workspace handles (dialogs returning promises / yielding).
- `wpmu.supports("widget.*")` answers per head (display package), `show_if` expressions, `a11y` handling, `KeySuspender` for TF while a workspace has focus.
- Opening a workspace on the first head that attaches (today it is refused when headless).

## Computed bindings and the window manager

A binding that starts with `=` is a computed value (`expr.go`): CMCP's small expression language,
evaluated natively after path bindings on every data change. Functions: `min max round floor ceil abs pct str upper lower len` and `fmt si has coalesce` (`ExprFunctions()` lists them). Names resolve to the node's `scope`
prop (name -> data path), its own props, its `vars`, then each ancestor's `vars`. A command action's
`{name}` placeholders are filled at the press from its args (data paths read then) and from the
event's value (a selected row). `ui/wm` is the window manager behind the object-oriented UI API
(docs/design/13-ui-api.md).

## 3D models (experimental)

`ui/mud3d` is the host renderer under cairn.mud3d (`wpmu.ui._raw.mud3d.load/unload/configure` and the
`mud3d` widget). Models are read by `gmcpkg/mud3d` (`.m3b`, or `.mud3d` in a folder under
development), kept once for the whole client and drawn as bitmaps away from the engine loop. The
engine sets a node's `picture` prop; a front end fetches `mud3d/<picture>&w=<pixels>`
(`mud3d.Serve`), adding `&draft=1` for a quick first look and `&next=<heading>` for the next step of
a turn. A terminal shows `alt`.

Unlike cairn's own renderer it does not round to 5 to 15 degrees or drop detail by size (both show):
angles are rounded to the degree and every size is drawn in full, unless a node sets `step` or `lod`.

## A viewscreen drawn by a package

A package's window with role `viewscreen` (`cairn.wm:window({ role = "viewscreen" }, stage)`) is
no panel: no head places, lists or numbers it. A front end draws its tree inside the `viewscreen`
widget of that package's GMCP+ screens, or of a package linked to it (`gplus.Node.Hosts`). A head
that draws no viewscreen shows the widget's fallback.
