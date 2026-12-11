# wp-mudart-render: specification (phase 1)

Owner decision: one central codebase for all of WaypointMU's graphical rendering. The Go software renderer stays in the
engine (waypointmu `ui/mud3d`, gmcpkg `mud3de`), which both apps already link. The web side is this package. It is
driven through one injected `RenderHost` and never calls an app's backend itself.

## 1. Survey (before this change)

Lines are of the file at the time of the survey.

### Studio frontend (`waypointmu-studio/frontend/src`)

| File | Lines | What it does | Called by | Now |
|---|---|---|---|---|
| lib/mud3deGL.ts | 617 | WebGL2 ship and planet-body renderer; decoders for the arrays Go sends (`decodeMesh`, `decodeTables`) | Mud3deView, PlanetView, StageTest, mud3deStageGL | package |
| lib/mud3deStageGL.ts | 829 | instanced WebGL2 fleet stage: log depth, one outline pass, LOD by size, rocks | StageTest, mud3deStageDemo | package |
| lib/mud3deStageDemo.ts | 63 | seeded demo fleet for the stage and the benchmark | StageTest | package |
| lib/planetGL.ts | 468 | WebGL2 planet and star renderer (`BodyGL`), `BodyData`, `applyView` | PlanetView, api.ts types | package |
| lib/planetRows.ts, planetParams.ts | 19, 138 | the table rows; viewer settings and recipe edits | PlanetView, planetGL | package |
| lib/rendererChoice.ts | 84 | Auto / WebGL / Go switch, software-GL detection | Mud3deView, PlanetView, StageTest | package |
| lib/perfStore.ts | 87 | per-file timings for the status bar | views, StatusBar, store, ImageView | package |
| lib/mud3d.ts, mud3dGlobe.ts, mud3dStage.ts | 805, 392, 265 | version 1 and 2 `.mud3d` drawn in TypeScript to SVG or canvas (globe, vortex, field, sprite) | Mud3dView | package (subpaths) |
| lib/mudart.ts | 431 | compiled `.mudart` frame rules and `renderArt` to one SVG (tested on cairn's vectors) | MudartView, ViewCanvas | package (`/mudart`) |
| lib/stageBench.ts | 20 | the viewer_benchmark request channel for the MCP server | StageTest, Mud3deView, mcpBridge | stays (Studio-only) |
| components/Mud3deView.tsx | 496 | `.mud3de` viewer: Go or WebGL, palette, damage, LOD, controls | EditorPane | stays (uses `renderHost`) |
| components/PlanetView.tsx | 572 | planet and star viewer, live parameters, bake, save | EditorPane | stays |
| components/StageTest.tsx | 527 | the stage test and benchmark window | Mud3deView | stays |
| components/M3bView.tsx | 158 | `.m3b` tabs: Live, Views (zone damage), Manifest, Sections | EditorPane | stays |
| components/Mud3dView.tsx, MudartView.tsx | 242, 63 | v1/v2 `.mud3d` and `.mudart` editors | EditorPane | stay |
| components/ViewCanvas.tsx | 1067 | the Design preview; `sanitizeSvg`; draws compiled art in layouts | Preview | stays |

### Client frontend (`waypointmu-client/frontend`)

| File | Lines | What it does |
|---|---|---|
| packages/model-view/src/artsvg.ts | 583 | SVG from packages: allow-list sanitiser, moving layers (`@waypointmu/model-view`; the Studio loads it too) |
| src/model/appHost.ts | 40 | `modelPicture` = `mud3d/<picture>`: the engine draws 3D ships to PNG and the app serves them |

The client has no WebGL ship, planet or stage renderer today and no `.mud3de` or `.m3b` reader in TypeScript.

### Go (stays Go)

| Where | What |
|---|---|
| waypointmu `ui/mud3d` (zbuf.go 765, zscene.go 1247, zbody*.go, render.go 846, globe.go, field.go, vortex.go, sprite.go) | depth-buffer renderer: ships, planets, stars, scenes, v1/v2 |
| waypointmu `ui/mudart` (mudart.go 1302, cells.go 408) | compiled art, and art as terminal cells |
| gmcpkg `mud3de`, `m3b` | parser, tessellator LOD 0-3, `.m3b` container |
| Studio `app_mud3de*.go`, `app_planet_live.go`, `app_m3b.go`, `internal/model3d` | the Wails methods the host maps to |

## 2. The package

```
wp-mudart-render/
  package.json        name wp-mudart-render, peer dependency zustand, no build step (TypeScript source)
  src/index.ts        public API
  src/host.ts         RenderHost, RENDER_API_VERSION, checkHost
  src/types.ts        wire types of the calls (MudeArgs, MudeMeshResult, StageFrame ...)
  src/m3bTypes.ts     M3bReport
  src/m3b.ts          pickView(surface, offer, prefer)
  src/cairnHost.ts    CairnModelHook, capabilitiesFor, stubCairnHook (section 8)
  src/governor.ts     govern(state, frameMs): render scale and detail bias inside a frame budget (new in this change)
  src/mud3deGL.ts  mud3deStageGL.ts  mud3deStageDemo.ts  planetGL.ts  planetRows.ts  planetParams.ts
  src/rendererChoice.ts  perfStore.ts
  src/mud3d.ts  mud3dGlobe.ts  mud3dStage.ts  mudart.ts     (subpath imports; their names collide)
  tests/              node --test; fixtures inside the folder
```

Rules: nothing here imports an app, Wails, `window.go` or a URL of its own. React is not needed (the views stay in
the apps). Studio-only tests that need the Studio's `examples/` (`mud3d.test.mjs`, `mud3dSmooth.test.mjs`) stay in the
Studio and import the package source.

## 3. RenderHost

`scope` is where a path is read from (the Studio's project root; the client's package id). The package passes it
through untouched. Every method is the engine call of the same name.

| RenderHost method | Studio Go (Wails) | Result |
|---|---|---|
| `ModelMesh(scope, path, lod)` | `ModelMesh(project, path string, lod int) (*MudeMesh, error)` | `MudeMeshResult` |
| `ModelTables(scope, path, lod, palette, outline)` | `ModelTables(project, path string, lod int, palette, outline string) (*MudeTables, error)` | `MudeTablesResult` |
| `ModelBody(scope, path)` | `ModelBody(project, path string) (*BodyData, error)` | `BodyData` |
| `RenderModel(scope, path, args)` | `RenderModel(project, path string, in MudeArgs) (*MudeResult, error)` | `MudeResult` (PNG) |
| `StageOpen(scope, paths, ships, rocks)` | `StageOpen(project string, paths []string, ships, rocks int) (*StageOpenResult, error)` | `StageOpenResult` |
| `StageFleet(session, ships, rocks)` | `StageFleet(session string, ships, rocks int) error` | |
| `StageRender(session, args)` | `StageRender(session string, in StageFrameArgs) (*StageFrame, error)` | `StageFrame` |
| `StageClose(session)` | `StageClose(session string)` | |
| `PlanetRecipe(scope, path)` | `PlanetRecipe(project, path string) (string, error)` | table text |
| `PlanetKey(recipe, width, textures)` | `PlanetKey(recipe string, w int, tex map[string]string) (string, error)` | map key |
| `PlanetBake(scope, path, recipe, haveKey, width, textures)` | `PlanetBake(project, path, recipe, haveKey string, w int, tex map[string]string) (*PlanetLive, error)` | `PlanetLive` |
| `PlanetRenderGo(scope, path, recipe, textures, req)` | `PlanetRenderGo(project, path, recipe string, tex map[string]string, in PlanetViewReq) (*MudeResult, error)` | `MudeResult` |
| optional `M3bOpen(path)` | `M3bOpen(path string) (*m3bReport, error)` | `M3bReport` |
| optional `M3bViewSVG(path, id)` | `M3bViewSVG(path, id string) (string, error)` | SVG text |
| optional `M3bThumbnail(path)` | `M3bThumbnail(path string) (string, error)` | data URL |
| optional `M3bLive(path, az, el, width, palette, damage)` | `M3bLive(path string, az, el float64, w int, palette string, damage []string) (string, error)` | data URL |

Out of the contract on purpose (editing, so they belong to the Studio): `PlanetSave`, `SavePlanetPicture`, file reads and writes.
Perf reporting needs no host method: `usePerf` is a store in the package that both apps show in their own chrome.

The Studio's host is `frontend/src/lib/renderHost.ts` (one line per method over `call`). The client writes the same
object over its own bindings. A host that lacks the engine call for a method rejects; the views show the error and
`rendererChoice` falls back (WebGL to Go, Go to the baked art, art to text; see `pickView`).

## 4. Versioning

`RENDER_API_VERSION` (now 1) is exported by the package; a host sets `apiVersion` to the version it was written for and
passes itself through `checkHost`, which throws at start-up on a mismatch. Removing a method or changing what one
means bumps the number. Adding an optional method or an optional field to a result does not.

## 5. How the client consumes it

Source of truth: this one folder. The client never copies files by hand. Options, in the order I recommend:

1. **Path dependency**, like `@waypointmu/model-view` today: `"wp-mudart-render": "file:<path>/packages/wp-mudart-render"`
   in `frontend/package.json`, plus a `paths` entry and a Vite alias (`vite.config.ts` and `tsconfig.json` here show both;
   the Studio uses the alias form). Both apps then read the same files on disk. Needs both checkouts side by side.
2. **Own repository, versioned**: move the folder unchanged to its own repo and depend on a tag (`git+ssh` or a
   registry). Needs a release step; right once the contract settles.
3. **Vendor script**: a script that only copies from the single source into `frontend/vendor/` and fails CI if the copy
   differs. Last resort for builds that cannot see the sibling checkout.

Where the folder lives (its own repo, the client repo beside `model-view`, or here) is the owner's decision; nothing
here depends on it.

## 6. What stays Go

The software renderer (depth buffer, cel bands, outlines, planets, stars, scenes), tessellation, `.m3b`
reading, mudart compiling and the cell art for terminals. The TUI cell renderer (half-block truecolor, 256 colours,
Braille or ASCII, text) is squat-95's Go code. This package covers a web view only; for a surface that cannot draw
WebGL, `pickView` returns `go` (a PNG from `RenderModel`), `mudart` (baked views from the `.m3b`) or `text`.

## 7. Not done in phase 1 (phase 2)

- One mudart renderer. Today there are three paths for compiled art: this package's `mudart.ts` (`frame`, `renderArt`: the
  Studio preview), the client's `artsvg.ts` (sanitiser and moving layers), and Go `ui/mudart`. `ViewCanvas.sanitizeSvg`
  duplicates `artsvg`'s sanitiser. Decide whether `mudart.ts` moves to the client's `artsvg` base or the reverse, then
  keep one.
- The three WebGL files each have their own shader compile helper; a shared `gl.ts` would remove the copies.
- The frame-time governor (`governor.ts`) is new and not wired into the views yet; impostors exist only in the Go
  stage (`StageFrameArgs.impostors`), not in TypeScript.
- The component views (Mud3deView, PlanetView, StageTest, M3bView) remain in the Studio; moving them needs React as a
  peer dependency and a decision on the controls' look.

## 8. The cairn host override

Where it applies. cairn-lua and cairn-js are the libraries a package script uses (`require("cairn")`,
`cairn.mud3d`). Each carries its own pure Lua or JavaScript model drawing. **On our platform (WaypointMU: the client and
the Studio) the embedded cairn library is not the renderer.** When it is installed, the host overrides the library's
model and render calls with ABI hooks that route into this package (WebGL in the web view) and the Go engine. Pure Lua
or JS drawing runs only on other platforms, which have no native ABI. A script is written once; which renderer answers is
the host's business.

Names. The cairn model API is squat-95's (cairn-lua `docs/mud3d.md`, `docs/api/mud3dmodel.md`; cairn-js `docs/mud3d.md`),
and is being extended for `.m3b`. The hook below uses the mud3d host ABI that exists today (`load`, `unload`,
`configure`, the `mud3d` widget with `model`, `heading`, `elevation`, `pixels`, `palette`, `damage`, `lod`, `step`,
`alt`) and proposes three more: `render`, `layers`, `capabilities`. Rename them in `src/cairnHost.ts` when squat-95's
names settle; the shape will not change.

### Call surface the override must cover

| cairn call (script side) | Hook method (`CairnModelHook`) | Answered by |
|---|---|---|
| `mud3d.model(source)`, `:info()`, `view{model=...}` reading | `load(source, scope?) -> ModelInfo` (`id, hash, name, title, zones, palettes, faces, vertices, view`); `unload(id)` | Go: `gmcpkg` parser (`ModelMesh` info) |
| `mud3d.configure{limit, budget, interval}` | `configure?(options)` | the host; ignored by a renderer that needs no ticks |
| `view{model, size, heading, elevation, palette, damage, lod}` and its updates | `render(req) -> RenderedPicture` (`png`, `svg` or `mudart`; width, height, level) | WebGL (`Mud3deGL`) or Go (`RenderModel`) |
| zone layers for damage on a `.m3b` | `layers(req) -> ZoneLayer[]` (one SVG group per zone) | Go (`M3bViewSVG`, baked zone groups) |
| `mud3d.available()`, the new capability query | `capabilities() -> { backend, maxLevel, recipe, zoneLayers }` | the host |

A request is `{ model, size, heading, elevation, palette?, damage?, level? }`. `size` chooses the level unless `level`
is given, and the host rounds the angle and caches by (content hash, rounded view, level, palette, damage) as the cairn
Host ABI already requires. Ships are never drawn together in one picture.

### Who owns what

| Piece | Owner |
|---|---|
| The hook interface, the capability ladder, the WebGL renderers, the choice of picture (`pickView`) | **this package**, exposed through `RenderHost` plus `CairnModelHook` |
| Software rendering, parsing, tessellation, `.m3b` reading, mudart compiling | Go engine (squat-95 owns the engine and gmcpkg) |
| The names and behaviour of the cairn model calls, and their documentation; the Lua and JS fallbacks | cairn-lua and cairn-js (squat-95) |
| Binding the hook into cairn: setting `abi.mud3d` / `wpmu.ui._raw.mud3d` and routing calls from the sandboxed script to the hook | **the host** (the client; the Studio for its own preview). Not this package |

The package never touches a script or a sandbox; the host does the call-by-call forwarding. The Studio's host is
the first user: `stubCairnHook()` lets the Studio wire the override up before `render` exists, and any call it refuses
raises a message starting `mud3d:` so cairn falls back to its own drawing.

### Capability ladder

| Where the script runs | `backend` | `maxLevel` | Notes |
|---|---|---|---|
| Our platform, native ABI present (host override) | `host` | 3 | WebGL or the Go engine, whichever the renderer switch picks |
| JavaScript with WebGL (a web view without the native ABI) | `webgl` | up to 3 | `rendererChoice` decides; software GL counts as no WebGL |
| Pure Lua, or JavaScript without WebGL | `script` | 0 | baked views only (`.m3b` mudart views, zone layers); no live recipe |

`capabilitiesFor({ nativeAbi, webgl, javascript })` returns this row. A script asks first and chooses: at `maxLevel`
below what it wants, it asks for a baked view (`pickView` returns `mudart`) or shows the alternative text.

Open point: cairn-lua's own renderer today draws levels 0 to 3 from a `.mud3d` (its docs, "Levels of detail"). The ladder above
says level 0 for pure script; read that as the new recipe formats (`.mud3de`, the recipe in a `.m3b`), which the script
renderers do not draw. squat-95 to confirm.

## 9. Audit: the common-code rules agreed with squat-95

Done on the Studio worktree at `641be9d` (Go and TypeScript). Nothing in a shared Go package was changed. Each finding has
a proposed fold-in for squat-95 to review.

### Rule 1: a `.m3b` is read only through `gmcpkg/m3b`

**Result: the rule holds in the Studio.** No Studio Go or TypeScript code parses `.m3b` bytes itself. There is no
magic-number check, CRC or section walk outside `gmcpkg/m3b`.

| Where | What it calls |
|---|---|
| `app_m3b.go` (the window: `M3bOpen`, `M3bViewSVG`, `M3bThumbnail`, `M3bLive`) | `m3b.Parse`, `File.Recipe`, `View`, `Thumbnail`, `Check`, `Techniques`, `Rungs`, `Skipped`, `Bytes` |
| `app_mcp_m3b.go` (`model_bake_svg`, `model_pack_m3b`, the `.m3b` half of `model_info`) | `m3b.Write`, `m3b.Parse`, `m3b.Input`, `m3b.View`, `m3b.Bake`, `m3b.Manifest`, `m3b.Hint`, `m3b.KindView` |
| TypeScript (`M3bView.tsx`, this package) | only the report (`M3bReport`) the Go side builds; it never sees the bytes |

Gaps, none of them parsing: the Studio does not call `File.Nearest` (the nearest baked view for an angle; `M3bView`
lets the user pick a view by id, and a viewer that shows a baked view for a given heading should use `Nearest`) or
`File.Mesh` / `File.Meshes` (pre-tessellated levels). **Fold-in:** none needed; when the client's host
implements `RenderHost.M3bOpen`/`M3bViewSVG`, it should use the same `gmcpkg/m3b` calls, and `pickView` in this
package leaves the choice of baked view to `Nearest`.

### Rule 2: tessellation and rendering live only in `gmcpkg/mud3de` and `waypointmu/ui/mud3d`

Tessellation is shared everywhere in the Studio Go code: every path (`view.go`, `bake.go`, `app_mud3de*.go`,
`compare.go`, `fit.go`) gets its mesh from `gmcpkg/mud3de` (`m3e.Mesh`). **No Studio Go code tessellates a recipe.**
The shaded and outlined renderers also come from `ui/mud3d` (`ZFromMesh`, `NewZRenderer`, `ZRenderer.Render`/`Layers`,
`Export`/`ExportTables`) in `app_mud3de.go`, `app_mud3de_gl.go`, `app_mud3de_body.go`, `app_mud3de_scene.go`,
`app_planet_live.go` and `internal/model3d/bake.go`.

Copies and reimplementations found:

| # | Where | Size | What it is | Can it call the shared code? | Proposed fold-in |
|---|---|---|---|---|---|
| 1 | `internal/model3d/view.go` `Buf` | was ~215 lines | A second depth-buffer rasteriser for the fit scorer (from `d1012ba`). | **Done.** `Buf` now wraps the engine's `mud3d.ZDepth` (`ZRenderer.Depth` with `ZOptions.Extent`; reference triangles through `ZDepth.Fill`); the Studio's rasteriser is deleted, scores are unchanged, and the scoring and IoU functions stay in the Studio. |
| 2 | `internal/model3d/accel.go` | 254 lines | The scorer interface of `accel auto\|cpu\|gpu` (from `d1012ba`); the CPU backend uses `Buf` | Follows #1 | The GPU backend, when built, should live where the renderer lives (`ui/mud3d`), not in the Studio; the interface can stay. |
| 3 | `internal/model3d/silhouette.go` (248), `outline.go` (242), `clay.go` (144) | 634 lines | Picture masks, outline tracing and clay panels for the comparison images: they work on pictures, not on recipes. | No: it is image analysis, not tessellation or model rendering. | Stays in the Studio. |
| 4 | `internal/model3d/meshio.go` (688), `align.go` (323), `measure.go` (283), `ref.go` (211) | ~1,500 lines | Reading and measuring **reference meshes** (STL, OBJ, 3MF) used only to fit a model. They are never shipped. | No: not `.mud3de` code. | Stays in the Studio (reference tooling). |
| 5 | `internal/workbench/luamod.go`, `runner.go` | 686, 523 | The Lua API over the Go tools. No rendering of its own. | n/a | none |
| 6 | `frontend` `mud3d.ts` (805), `mud3dGlobe.ts` (392), `mud3dStage.ts` (265), now in this package | 1,462 lines | The version 1 and 2 `.mud3d` drawn in TypeScript: BSP face sort and painter's algorithm to SVG, the per-pixel globe, an inflater (`inflateRaw`) and the parser. It duplicates `ui/mud3d` `render.go` (846), `globe.go` (416), `vortex.go`, `field.go`, `sprite.go`, and cairn-lua's `mud3d.lua` (1,336) and cairn-js `mud3d.ts` (515) draw the same old format again. | **Yes**, through `RenderModel`-style Go calls. The Studio's `Mud3dView` only needs a picture, and `ui/mud3d` already draws these kinds. | Retire the TS drawing of v1/v2 once `Mud3dView` takes its pictures from Go (a `RenderLegacy`-type call, or `RenderModel` for the kinds Go draws), keep only the `parseModel` the editor needs, and mark `.mud3d` v1 legacy in the format notes. Not small; left in place, now isolated in this package under subpaths. |
| 7 | `mud3deStageGL.ts` `rockMesh` | ~30 lines | An icosphere for rocks, in TypeScript, and the colour tables for it (`rockTables`); Go has its own rocks in `zscene_bodies.go`. | **Yes.** | Ask Go for the rock through `ModelMesh`/`ModelTables` (a built-in rock model) or add `StageRock(lod)`; delete the TS copy. |
| 8 | `mud3deStageDemo.ts` (63) | 63 lines | The seeded demo fleet; the comment in `app_mud3de_scene.go` says `ZFleet` is its twin "with the same random numbers". | **Yes.** | The fleet should come from Go only (`StageOpen` already builds one); delete the TS twin and the seeded-RNG test, or keep it only as a benchmark fixture. |
| 9 | `planetParams.ts` `lightVector`, `planetGL.ts` `applyView` | small | The default light and the layer switch-off rules, written twice (`app_planet_live.go` `bodyOff` says it does "the same"). A test pins the light. | Partly | Have Go return the defaults (light vector, layer table) in `PlanetLive` and have the TS read them; until then the test keeps them from drifting. |
| 10 | The WebGL renderers `mud3deGL.ts`, `mud3deStageGL.ts`, `planetGL.ts` | 1,914 lines | They are a renderer in a different technology (GPU), not a copy of the Go one; they must give the same look (cel bands, outline, crease passes) as `ui/mud3d`. | n/a (different engine) | Keep one set; a **golden-image check** (the same recipe through Go and through WebGL in a real GPU, compared by difference) is the way to keep the two looks together. Not built. |

### Rule 3: RenderHost names

`RenderHost` keeps exactly the names of the SPEC (section 3): `ModelMesh`, `ModelTables`, `ModelBody`, `RenderModel`,
`StageOpen`, `StageFleet`, `StageRender`, `StageClose`, `PlanetRecipe`, `PlanetKey`, `PlanetBake`, `PlanetRenderGo` and the optional
`M3bOpen`, `M3bViewSVG`, `M3bThumbnail`, `M3bLive`, with `apiVersion`. The Studio adapter (`frontend/src/lib/renderHost.ts`) is
checked by TypeScript against them and `checkHost`. The cairn hook names (`load`, `unload`, `configure`, `render`, `layers`,
`capabilities`) are separate and still open (section 8).

### What I changed in the Studio because of the audit

Nothing beyond phase 1: every fold-in above needs either a new export in a shared package or a change of a view's source
of pictures, which is not small and safe from here.

## 10. Camera follow modes

Modes: `forward`, `aft`, `port`, `starboard`, `track`, `follow`, `free` (the names of `viewscreen.set`).

| What | Owner | Where |
|---|---|---|
| which way a mode looks, and the framing | the engine (Go) | `ui/mud3d/camera.go`: `CameraFor`, `FromFeed` |
| carrying it to the window | the app | `RenderHost.CameraFor(mode, own, target)`, `CameraFromFeed(viewBearing, viewMark, fov)`, `VerticalFov(fovH, width, height)` (all optional, so `RENDER_API_VERSION` stays); Studio: `app_camera.go` |
| smoothing, drag to free | this package | `src/camera.ts` `CameraController` (ease between answers, bearings the short way; ask at data rate, read `current()` each frame) |
| answer to renderer camera | this package, one place | `toOrbitView` (single-model viewer), `toStageCamera` (stage) |

There is no mode maths in TypeScript. When the viewscreen feed is present use `CameraFromFeed`; `CameraFor` is the
fallback and the local modes.

Frames: the game's (and the stage's) world is bearing 0 = +X, counter-clockwise, Z up, so port is the bearing plus 90.
A `.mud3de` model is x forward, **y starboard**, z up, so for the viewer `az = modelBearing - bearing - 180`,
`el = -mark`. `frameM` is half the frame height in metres: for the viewer the model's `size_m` (a diameter) gives the
metres per unit, and the radius cancels; for the stage it is the orthographic height `2 * frameM`.

Roll sign: confirmed by the engine side (positive roll lifts the port side; `rollRight = -1`). Neither renderer draws
the picture rolled yet. The feed's `fov` (90) is the horizontal field (confirmed by the engine side). A view carries it as `fovH`; the stage camera takes the vertical, which only Go computes (`mud3d.VerticalFov`, 73.74 for 90 at 800x600): the controller asks the host for it (`setSize`, then `fovV`). The stage places model +y (starboard) at heading - 90 in both renderers (`placement()` here, `stageAxes` in Go). Open: the stage's pitch is not fed from the engine's mark anywhere yet. When the viewscreen feeds the stage a mark, check the sign first: the engine's positive mark is nose up, while the stage's nose z is -sin(pitch) (positive pitch puts the nose down).

Finding for the engine owner: the stage places a model with its +y (starboard) 90 degrees counter-clockwise from its
heading. In the game frame that is the port side, so models in the stage scene are mirrored left to right
(`mud3deStageGL.ts`; check `ui/mud3d` zscene too).

### Magnification

Same hook pattern as the camera calls: the maths is Go's (`ui/mud3d/magnify.go`), once; the window asks through
optional `RenderHost` calls (Studio: `app_camera.go`), so `RENDER_API_VERSION` stays.

| Call | Go | Answer |
|---|---|---|
| `MagFov(baseDeg, mag)` | `MagFov` | horizontal field at a magnification |
| `AutoMag(sizeM, distanceM, wantFraction, steps, current)` | `AutoMag` (hysteresis on `current`) | the magnification to use; `steps` null is the engine's 17 |
| `ApparentPx(pictureW, sizeM, distanceM, fovH)` | `ApparentPx` | width in pixels; null at distance 0 or less |

### Placement contract

There is one placement pass, `Scene.Place` in waypointmu `ui/mud3d/scene.go`, read through `Scene.Snapshot`. Nothing
on the web side places, orients, magnifies or computes a field of view: it draws what it is given and interpolates
between two answers.

## 3D views (the "mud3d" node)

A `mud3d` node with `objects` (or a model path) carries the engine's placement in its `scene` prop (waypointmu
`ui/mud3d/SCENE.md`). `mountNodeScene(canvas, base)` (`nodeScene.ts`) draws it: `placeNodeScene` scales it to the box,
`SceneView` draws ships from their polygons (WebGL), planets and stars with the body shader, the starfield, markers,
bracket and labels (`sceneLayout.ts`), and `assetHost` fetches each asset by key from the server of the engine's
pictures (`mud3d/a/<key>/mesh|tables|body`). An app only hands the node to it (model-view's `renderWidget`). Where
there is no WebGL, or no host at all, the node's `picture` (drawn by Go, no labels) shows instead.

Each ship is a sprite seen from one direction (orthographic), which holds at any magnification; very close ships lack
perspective.
