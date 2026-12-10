# The 3D viewscreen: scene ABI and widget

Status: a draft for the pack and the wp-mudart-render side to bind against. Nothing here is built yet. One picture path:
the engine's ZScene (ui/mud3d). Clients draw the picture with the renderer they have; the engine decides what is placed
and where; the host draws labels.

## Names

- ABI (Lua and JS, the same names): `mud3d.scene_open(spec) -> id`, `mud3d.scene_set(id, patch)`,
  `mud3d.scene_close(id)`. On the raw table these are `wpmu.ui._raw.mud3d.scene_open` and so on.
- Widget: the node `viewscreen`, with the prop `scene3d = id`. **`viewscreen` already exists** in the GMCP+ widget
  catalogue (gplus/widgets.go, optional; hosts the package's own viewscreen window, role `viewscreen`), and the
  presentation format uses `cmcp.viewscreen` with a `scene` prop that names a composed scene (docs/design/22). So
  `viewscreen` is not a new name. A 3D scene is the content of the same node, through a new prop `scene3d`. Without
  `scene3d` the node behaves as today. Props `scene` (composition) and `scene3d` (3D feed) must not mean the same thing.
  The catalogue gains `scene3d` as a delta prop (the pack sends only changed keys).

## scene_open(spec)

| field | meaning | default |
|---|---|---|
| `fov_h` | horizontal field, degrees, when the view gives none | 90 |
| `backdrop` | `{ svg = text }` or `{ png = bytes }`: a picture behind the contacts, stage units | none |
| `units` | `"metres"` (the only one today) | metres |

Returns an id string. An id lives until `scene_close` or until the package stops.

## scene_set(id, patch)

A patch is partial: only the keys present change. Contacts are keyed, so a data-rate update sends only the contacts that
moved. The host interpolates between the last two states of each contact for smooth motion; it never invents a state.

```
{
  own     = { bearing, mark, roll, x, y, z },              -- degrees; x, y, z metres (the ship's place)
  view    = { bearing, mark, roll, frame_m, fov_h, mag },  -- CameraFor / FromFeed view; mag is the magnification
  contacts = {
    [key] = {                                             -- set a contact; false removes it
      model = "path",                                     -- .m3b or .mud3de, relative to the pack or a linked package
      -- or: body = { kind = "planet" | "star", recipe = "path" }
      bearing, mark,                                      -- absolute, degrees: the direction to the contact
      distance_m,                                         -- centre to the own ship's centre, metres
      size_m,                                             -- the diameter, metres; 0 or missing: generic by band
      heading, mark_angle, roll,                          -- the contact's attitude, degrees
      palette, damage = { zone, ... },
      kind, class, faction                                -- for the fallback choice only; never a class model for an unidentified contact
    },
  },
  markers = { [key] = { bearing, mark, distance_m, glyph } },  -- unidentified contacts: drawn as markers, not models
  target  = key | false,                                   -- the bracket
  labels  = { [key] = "text" },                            -- the host draws them; it declutters
}
```

Placement is the engine's: a contact is `distance_m` along its absolute bearing and mark from own, in metres, oriented
with the stage axes (bearing 0 is +X, starboard is bearing minus 90, nose-up is positive). A contact whose apparent size
(ApparentPx, with the view's `fov_h` and `mag`) is under a few pixels is drawn as a marker by the engine, not a model.

Model paths: a path is resolved by the host against the pack's own files and its linked packages' `requires`. A path
outside them is refused. A missing model falls back by `size_m` to a generic model of that band; an unidentified
contact never gets a class model.

## scene_close(id)

Frees the scene and its cached contacts. A closed id is a no-op on a second call.

## The widget (`viewscreen` with `scene3d`)

The host draws the scene in the node's box with the renderer it has. The node takes its `view` and `contacts` from the
scene; the pack does not draw into it. Labels are drawn by the host over the picture, staggered, with leader lines, and
never over the bracket.

Backends, reported by the host in its capability report: `webgl` (wp-mudart-render, GUI and Studio), `go` (ZScene),
`fallback` (the baked views or text from the `.m3b` plan). The node carries the backend that drew it, so a pack can tell.

## Who builds what

- Engine ABI and scene state, placement and markers: ui/mud3d and ui/wm (`rawscene.go`), engine side, with this file.
- Client widget mount: the GUI client (`viewscreen` with `scene3d`).
- Scene stage (WebGL, behind RenderHost `SceneOpen`, `SceneSet`, `SceneClose`), the Studio's mount in the preview and
  engine run, labels in the web host, and the pack: wp-mudart-render and the Studio side.

## Checks before a patch is applied

- `scene_set` refuses a key that is not a string, a number outside its range (mark outside ±90, fov outside 1..179),
  a model path outside the allowed packages, and a patch larger than the limits (256 contacts, 64 markers, 4 KiB labels).
- A refused patch changes nothing and says why.

## Decisions (from squat-44's review)

- **Precision:** positions are float64 and camera-relative: a contact is distance times its direction, projected in
  float64 before any screen value is rounded. Tested at 1e11 m with a magnification of 1e6 (scene_test.go).
- **Facing:** a tracked contact with `facing_bearing` and no `heading` is oriented by the face it shows us: heading =
  its bearing to us minus the facing (0 is its nose towards us, 90 its port). Explicit `heading` wins.
- **Markers** take a `label` the same way as contacts: the `labels` table by key.
- **Roll:** contacts are placed in world axes (absolute bearing and mark); the view rolls with the ship, so the picture
  tilts with `view.roll`, and the contacts stay where they are in the world.
- **Support:** `mud3d.scene_support` reports `state` (scenes can be opened, set and placed) and `pictures` (whether the
  host draws them). Until the picture path is wired, `pictures` is false, and a pack should use baked art.
- **Partial updates:** a patch merges per contact and per marker; a key set to false removes it; a refused patch
  changes nothing.
- **Scope:** scenes are not yet owned by the package that opened them, and model paths are not yet resolved or checked
  against `requires`: the host adds both with the picture path.
