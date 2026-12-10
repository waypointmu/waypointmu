# 3D views: the "mud3d" node

The generic `mud3d` widget draws one loaded ship (as before), one model file, or a 3D view of many objects. There is
no widget or ABI call of its own for a view: a script opens a window with a `mud3d` node and patches its props
(`wm.window`, `wm.patch`), and a GMCP+ screen shows such a window in its `viewscreen` widget (role `viewscreen`).

## Props

| prop | meaning |
|---|---|
| `model` | an id `mud3d.load` gave (one ship, as before), or a path: `.mud3de`, `.m3b` or `.mud3d`; the path form is seen by `heading` and `elevation` |
| `objects` | a list of tables with `key`, or a table by key (below); makes the node a 3D view |
| `camera` | `{ bearing, mark, roll, fov, mag, track, mode, own }` (below) |
| `alt` | shown where nothing can be drawn |
| `scene` | the engine's: the placement for a front end that draws |
| `picture` | the engine's: the name of the picture for a front end that does not |

An object: `model` (a path; a planet or a star is its `.mud3de`, which says so), `bearing`, `mark` (absolute degrees,
bearing 0 = +X, counter-clockwise), `distance` (metres, centre to centre), `size` (diameter, metres; the model's own
`size_m` when left out), `heading`, `mark_angle`, `roll` (its attitude), `facing_bearing` (used when there is no
heading), `palette`, `damage` (zone names), `label`, `target` (bracket), `marker` (true: a marker, never a model).

Camera: `bearing`, `mark`, `roll` of the view; `fov` horizontal degrees (90); `mag` a number or `"auto"` (AutoMag on
the tracked object or target); `track` a key to look at; `mode` one of `forward aft port starboard track follow`
with `own = { bearing, mark, roll }` (CameraFor).

Model paths name a file of the calling package, or of a package it requires and is linked to. Nothing else can be
read. At most 256 objects and 64 markers.

## Placement contract

One pass places everything: `Scene.Place` (scene.go), used through `Scene.Snapshot` (scenesnapshot.go) by the node
(nodescene.go). A front end draws and interpolates; it computes no position, attitude, magnification or field of view.

`scene` is `{ v = 1, fov, mag, error?, parts }`, parts far first. A part: `key`, `kind` (`model`, `body`, `marker`,
`none`), `asset` (a content key), `x`, `y` (from the middle of the box, **in parts of its width**), `s` (apparent
diameter, in parts of the width), `az`, `el` (the side of the model seen: 0,0 ahead, 90 starboard), `roll`
(clockwise), `depth` (metres), `marker`, `target`, `label`, `palette`, `damage`, `error`.

A drawing front end fetches an asset's data from the same server as the pictures: `mud3d/a/<asset>/mesh?lod=n`,
`.../tables?lod=n&p=<palette>`, `.../body` (wp-mudart-render's wire types). It never sees a path.

`picture` is a name like any `mud3d` picture (`mud3d/<name>&w=<pixels>`), drawn by the engine at 4:3, without labels.
