# 32. Drawing: the `gfx` namespace and its sketch part

Status: phase 1 in progress on branch gfx/abi, 2026-12-16. The sketch part (`gfx.sketch`) is specified here and
built in phase 1 at the engine and script level; the desktop and web heads draw canvas items (wpmu.ui.target). The scene part (`gfx.scene`) is designed
here and not built. It adds drawing to the script-facing ABI (Lua and JavaScript) and is the drawing route for
MudForge plugins (`concepts/mudforge-comparison.md`).

## 1. The namespace

All drawing lives under one namespace, `gfx`, with the same names and the same results in every script language:

- **Lua:** `wpmu.gfx.sketch.surface(...)`, then methods on the surface: `s:rect(...)`.
- **JavaScript:** `wpmu.gfx.sketch.surface(...)`, then methods on the surface: `s.rect(...)`.
- **TinyFugue:** `/gfx ...` commands (section 11), for building and changing a surface. Not for per-frame painting.

The namespace has two parts:

| Part | Status | What it is |
|---|---|---|
| `gfx.sketch` | phase 1 | Immediate drawing into a surface. The script paints each frame; the calls are recorded; `present` sends the frame to the client once. Sections 3 to 7. |
| `gfx.scene` | later | Retained nodes (the old `/gfx` node model) that a renderer keeps and animates between frames. Not in this phase. |

The **three-language rule**: a call exists in Lua and JavaScript with the same name, the same arguments and the same
result, and the encoded frame for the same drawing is byte-identical in both (the parity test in section 12).
TinyFugue follows the same names where it has a form for them.

## 2. Why this and not SVG or pixels

- **Not SVG per frame.** Building and parsing a document each frame is slow, and SVG can carry script.
- **Not a pixel buffer in the script.** Scripts run in gopher-lua or in JavaScript, which are slow for per-pixel
  work, and the MudForge API has no pixel calls (`getPixel` and `setPixel` are not provided). A pixel buffer
  would also be wrong for the terminal.
- **Recorded commands.** Each head draws them with its own renderer: the desktop client on a real canvas, the
  terminal into character cells. The same list works in both.

## 3. The surface

```
wpmu.gfx.sketch.surface(width, height, opts?)  -> surface    (integers; 1 to 4096 each)
  opts: { alt = "text" }                                       (the text a screen reader or headless head shows)
surface:clear(colour?)                          default colour 0x00000000 (transparent)
surface:present()                               sends the frame (section 4); nothing is sent if it is unchanged
surface:close()                                 the surface is gone; the head drops it
```

A surface belongs to the package (Lua script or JavaScript package) and the world it runs in. Its key is
(world, owner). A package may hold at most 8 surfaces per world. A canvas widget shows a surface through its
`ops` property (the property is named in `ui/catalogue.go` and defined by this phase as accepting a surface; the
heads do not draw it yet).

Units: the surface has its own coordinate space, `width` by `height`. A head scales it to the canvas, keeping
the aspect ratio. A terminal head maps it to cells.

## 4. The frame and the command list

### 4.1 What a frame is

A **frame** is the calls made on a surface since it was last presented. `present` sends the frame and starts a new
one. Every frame starts from the **default state** (section 4.3). A script that redraws everything each tick gets
the same frame each tick, and `present` sends nothing when the frame equals the last one sent.

`clear(colour)` is an ordinary command in the frame; it paints the whole surface with the colour.

### 4.2 Shape of a call

Every drawing call appends to the frame. A command is an opcode and its operands. Operands are flat numbers, so a
rectangle is one opcode and four numbers. Strings are inline in this phase (a string table is a later
optimisation; section 12).

### 4.3 Painting rules and defaults

Colours are the packed value `0xRRGGBBAA`, one number, 0 to 4294967295.

| State | Default | Set by |
|---|---|---|
| fill | `0xFFFFFFFF` (opaque white) | `fill(colour)` |
| stroke | none (width 0) | `stroke(colour, width)`; width 0 means no stroke |
| font | `""` (the head's default face) | `font(name)` |
| alpha | 1 | `alpha(a)`, 0 to 1 |
| blend | `"source-over"` | `blend(mode)`: source-over, multiply, screen, overlay, darken, lighten, lighter |
| lineCap | `"butt"` | `lineCap(cap)`: butt, round, square |
| lineDash | empty | `lineDash(list)`; an empty list is solid |
| shadow | none | `shadow(colour, blur, dx, dy)` |

Closed shapes (rect, roundRect, circle, ellipse, polygon, a path with `closePath`) are filled with the fill colour,
then stroked if a stroke is set. Open shapes (line, arc, bezier, an open path) are stroked only. Text is filled
with the fill colour. The transform and the clip apply to all of them.

### 4.4 The calls

| Group | Calls | Encoded as |
|---|---|---|
| Frame | `clear(colour?)` | `CLEAR colour` |
| State | `fill(colour)`, `stroke(colour, width)`, `font(name)`, `alpha(a)`, `blend(mode)`, `lineCap(cap)`, `lineDash(list)`, `shadow(colour, blur, dx, dy)` | `FILL colour`, `STROKE colour width`, `FONT name`, `ALPHA a`, `BLEND mode`, `LINECAP cap`, `LINEDASH n d...`, `SHADOW colour blur dx dy` |
| Transform | `save()`, `restore()`, `translate(x, y)`, `rotate(angle)`, `scale(sx, sy)`, `resetTransform()` | `SAVE`, `RESTORE`, `TRANSLATE x y`, `ROTATE a`, `SCALE sx sy`, `RESETTRANSFORM` |
| Shapes | `rect(x, y, w, h)`, `roundRect(x, y, w, h, r)`, `circle(x, y, r)`, `ellipse(x, y, rx, ry)`, `line(x1, y1, x2, y2)`, `polygon(points)`, `arc(x, y, r, a0, a1)`, `bezier(x1, y1, c1x, c1y, c2x, c2y, x2, y2)` | `RECT`, `ROUNDRECT`, `CIRCLE`, `ELLIPSE`, `LINE`, `POLYGON n x y...`, `ARC`, `BEZIER` (each with its numbers) |
| Path | `path(commands)`: a list of `moveTo x y`, `lineTo x y`, `arcTo x1 y1 x2 y2 r`, `bezierTo c1x c1y c2x c2y x y`, `closePath` | `PATH n sub...`: one command, sub-commands by kind byte. The first sub-command must be `moveTo` |
| Text | `text(s, x, y)`, `textWrapped(s, x, y, maxWidth, lineHeight)` | `TEXT s x y`, `TEXTWRAPPED s x y maxw lineh` |
| Clip | `clip("rect", x, y, w, h)`, `clip("circle", x, y, r)`, `clip("path", commands)`, `resetClip()` | `CLIPRECT`, `CLIPCIRCLE`, `CLIPPATH n sub...`, `RESETCLIP` |
| Present | `present()`, `close()` | not in the frame |

Not in this phase: gradients (`linearGradient`, `radialGradient`), images (`image`, `loadImage`), and dirty
rectangles (section 12).

## 5. Encoding

The frame is a byte list with a fixed layout, so a head and a test read it the same way.

- **First field:** the format version as an unsigned varint. Version 1 is this document. A decoder refuses any other
  version.
- **Then the commands,** back to the end of the list. Each command is one opcode byte and its operands.
- **Numbers:** float64, little-endian, 8 bytes each. Colours: uint32, little-endian, 4 bytes.
- **Counts and lengths:** unsigned varints.
- **Strings:** a varint byte length, then UTF-8 bytes.
- **Opcodes:** CLEAR 1, FILL 2, STROKE 3, FONT 4, ALPHA 5, BLEND 6, LINECAP 7, LINEDASH 8, SHADOW 9, SAVE 10,
  RESTORE 11, TRANSLATE 12, ROTATE 13, SCALE 14, RESETTRANSFORM 15, RECT 16, ROUNDRECT 17, CIRCLE 18, ELLIPSE 19,
  LINE 20, POLYGON 21, ARC 22, BEZIER 23, PATH 24, TEXT 25, TEXTWRAPPED 26, CLIPRECT 27, CLIPCIRCLE 28,
  CLIPPATH 29, RESETCLIP 30. Path sub-commands: MOVETO 1, LINETO 2, ARCTO 3, BEZIERTO 4, CLOSEPATH 5.

The Go encoder and decoder live in package `gfx`. A JSON dump of a decoded frame is for tests and debugging.

## 6. Limits and errors

| Limit | Value | Error names |
|---|---|---|
| Commands per frame | 20,000 | the commands-per-frame limit |
| Bytes per frame | 4 MiB | the frame-size limit |
| Surface width or height | 4096 | the surface-size limit |
| Surfaces per package per world | 8 | the surfaces-per-package limit |

Over a limit, the call raises an error naming the limit, and the call records nothing (its state changes are not
kept either). Coordinates must be finite numbers. Colours must be integers in range. Unknown option keys are an error.

## 7. Efficiency rules

1. **Record once, send once.** `present` sends one frame for the whole surface.
2. **Send nothing unchanged.** The surface keeps a hash of the last frame sent; `present` of the same frame is a
   no-op. The first present always sends.
3. **Change state only when it changes.** `fill` and `font` add a command only if the value differs from the
   state the frame has so far. `save` and `restore` keep the state stack in step with the head.
4. **Flat numbers.** A rectangle is an opcode and four numbers, not a table.
5. **Strings inline** in this phase.
6. **Dirty rectangles** (later): a surface may mark a region; the head redraws only that region.

## 8. Text and fonts

Text needs metrics before it can be laid out, so `measureText(s, font)` and `fontMetrics(font)` are part of the
design. A head answers from its real font. Without a real font, a head answers with its cell size (the terminal)
and says so in the answer (`approx = true`). Fonts are declared by the package (family and file) and given an id,
as the canvas `fonts` property already does. Not in this phase (section 12).

## 9. Images

`wpmu.gfx.sketch.loadImage(url_or_path)` returns an id at once and loads in the background. A PNG or SVG from a
file of the package, or from a URL the package may download (the same network permission as `wpmu.http.request`).
`imageInfo(id)` returns its size once loaded, `nil` before. SVG images are rasterised by the head, with scripts
removed. Images are held per package and limited (64 images, 16 MiB decoded). Not in this phase.

## 10. Heads and the seam

The engine has no renderer. It hands each present to a **sink**, which the head implements. The Go type is in
package `gfx`:

```go
// Sink receives the sketch surfaces of the scripts. The engine calls it on the engine loop, so it must not block.
type Sink interface {
    // Present is called with the whole frame of surface id. list is the encoded frame (section 5); the sink owns it.
    Present(world, owner string, surface SurfaceID, list []byte)
    // Clear is called when a surface is closed or its package is unloaded. The head drops what it holds for it.
    Clear(world, owner string, surface SurfaceID)
}
```

- `owner` is the package name (JavaScript) or the script name (Lua), prefixed `js\x00` or `lua\x00` as the key
  bindings do, so the two never collide.
- The script options carry the sink: `Options.Surface` for JavaScript (`lang/js`) and the optional `SurfaceHost`
  interface for Lua (`lang/lua`, the same pattern as `KeysHost`). A nil sink is headless: calls are recorded and
  checked, and nothing is shown. The screen reader and headless heads use this path, and the surface's `alt` text
  is their output.
- A head that wants a canvas to show a surface reads the frame from `Present` and keeps the last one per
  (world, owner, surface).

Desktop head: runs the frame on a 2D canvas, scaled to the widget. Terminal head: rasterises into cells (fills
become block characters with colour, text is placed in cells, lines use box characters). Approximations are fine;
the head sets `approx` in `fontMetrics` and in any result it cannot draw exactly.

## 11. TinyFugue

TinyFugue builds and changes surfaces; it does not paint each frame. Planned forms (not in phase 1):

```
/gfx surface <name> <width> <height>        create a surface for the current package (or the named one)
/gfx rect <surface> x y w h colour           append one shape to the surface's next frame
/gfx present <surface>
/gfx close <surface>
```

## 12. The queue (not in phase 1)

In the order to build:

1. **Heads:** desktop renderer (2D canvas) and terminal renderer (cells), each implementing `gfx.Sink`, plus the
   screen-reader text path. Files: the desktop and terminal head packages (owners' trees).
2. **TinyFugue commands:** `/gfx` (section 11). Files: the TF command code (`tf` or `cmd` packages).
3. **Scenes (`gfx.scene`):** retained nodes, the old `/gfx` node model (section 1). Files: `gfx/scene*` (new), `lang/js/api_gfx_scene.go`, `lang/lua/gfxscene.go`.
4. **Images:** background loading, decoding (PNG, SVG), the per-package store and limits (section 9). Files: `gfx/image*`, `lang/*/api_gfx_image*`.
5. **Font metrics:** `measureText`, `fontMetrics`, font registration (section 8). Files: `gfx/text*`, the canvas `fonts` property in `ui/`.
6. **Gradients:** `linearGradient`, `radialGradient` as sketch calls. Files: `gfx/encode.go` (new opcodes, format version 2).
7. **String table:** strings by id instead of inline (efficiency rule 5). Changes the encoding: format version 2.
8. **Dirty rectangles** (efficiency rule 6). Files: `gfx/surface.go`, the heads.
9. **cairn wrappers:** `Surface` helpers in `cairn-lua` and `cairn-js` (the calls are the same, so this is a thin layer). Files: `cairn-lua/`, `cairn-js/`. Libraries are the owner's; not changed by this phase.
10. **Converter rules for MudForge draw calls:** a mapping from MudForge's `drawRect` and the rest to `surface` calls, and a helper library for hit tests and ANSI and text helpers. Files: `pkgconvert/`, `pkgconvert-js/`.
11. **Performance test:** a 60-frame animation of 1,000 rectangles must present within a time to be set once measured.

## 13. Open questions

- One surface per canvas, or several stacked (a background and a sprite layer)? Phase 1 assumes one per canvas.
- The terminal head approximates shapes (recommended) rather than refusing them; the head says so in results.
- Whether a `present` of an empty frame should blank the surface (phase 1: it sends an empty frame, which shows blank).
