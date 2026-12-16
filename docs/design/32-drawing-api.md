# 32. Drawing API: a sketchpad a script paints and the client shows once

Status: proposal for review, 2026-12-16. Nothing is built. It adds drawing to the script-facing ABI
(Lua and JavaScript) and is the drawing route for MudForge plugins (`concepts/mudforge-comparison.md`).

## 1. The idea

A script gets a **sketchpad**: a surface it paints with calls such as `rect`, `text` and `path`. Painting does
not draw on the screen. The calls are recorded into a compact command list for that surface. When the script
**presents** the sketchpad, the list is sent to the client once, and the client renders the whole surface.

That is the model MudForge uses (immediate calls, one frame at a time), with two changes that make it cheap:
the calls are recorded, not drawn, so a frame costs one send, and nothing is sent when nothing changed.

## 2. Why this and not SVG or pixels

- **Not SVG per frame.** Building and parsing a document each frame is slow, and SVG can carry script.
- **Not a pixel buffer in the script.** Scripts run in gopher-lua or in JavaScript, which are slow for per-pixel
  work, and the MudForge API has no pixel calls (`getPixel` and `setPixel` are not provided). A pixel buffer
  would also be wrong for the terminal.
- **Recorded commands.** Each head draws them with its own renderer: the desktop client on a real canvas, the
  terminal into character cells. The same list works in both.

## 3. The surface

```
wpmu.draw.surface(width, height, opts?)  -> surface      (width and height in the surface's units)
surface:clear(color?)
surface:present()                          -> sends the list to the canvas; nothing is sent if unchanged
surface:close()
```
A surface is shown by a canvas widget: `canvas.props.ops` takes the surface (the canvas's existing `ops`
property, which today is only named, not defined). A package may keep several surfaces; each canvas shows one.

Units: the surface has its own coordinate space (`width`, `height`). A head scales it to the canvas, keeping the
aspect ratio. A terminal head maps it to cells.

## 4. The command list

Every drawing call appends to the list. The list is flat: a command is an opcode and its numbers, with strings
and images held in tables the list refers to by index. This keeps a frame to a few numbers per call.

| Group | Calls | Recorded as |
|---|---|---|
| State | `fill(color)`, `stroke(color, width)`, `font(id)`, `alpha(a)`, `blend(mode)`, `lineCap`, `lineDash`, `shadow(color, blur, dx, dy)` | set the state; emitted only when it changes |
| Transform | `save()`, `restore()`, `translate(x, y)`, `rotate(angle)`, `scale(sx, sy)`, `resetTransform()` | the head applies them |
| Shapes | `rect(x, y, w, h)`, `roundRect(x, y, w, h, r)`, `circle(x, y, r)`, `ellipse(x, y, rx, ry)`, `line(x1, y1, x2, y2)`, `polygon(points)`, `arc(x, y, r, a0, a1)`, `bezier(...)` | filled or stroked by the state |
| Paths | `path(commands)`: moveTo, lineTo, arcTo, bezierTo, closePath, in one list | one command |
| Text | `text(s, x, y)`, `textWrapped(s, x, y, maxWidth, lineHeight)` | the head shapes the text with the font |
| Images | `image(id, x, y, w?, h?)` where `id` comes from `loadImage` | refers to a decoded image |
| Clip | `clip(rect or circle or path)`, `resetClip()` | the head applies it inside save and restore |
| Gradients | `linearGradient(...)`, `radialGradient(...)` return an id used as `fill` | defined once per surface |

Colours are the packed value `0xRRGGBBAA`, one number. Coordinates are numbers in the surface's units.

## 5. Efficiency rules

1. **Record once, send once.** `present` sends one list for the whole surface.
2. **Send nothing unchanged.** The surface keeps a hash of its list; `present` with the same list is a no-op.
3. **Change state only when it changes.** `fill` and `font` add a command only if the value differs from the last.
4. **Flat numbers.** A rectangle is an opcode and four numbers, not a table.
5. **Strings and images are tables by id.** A label repeated each frame sends its text once and its id after that,
   until it changes.
6. **Limits.** At most 20,000 commands and 4 MiB of list per present. A longer list is refused with an error
   naming the limit. Surfaces at most 4096 by 4096. At most 8 surfaces per package.
7. **Dirty rectangles** (later): a surface may mark a region; the head redraws only that region. Not in the first
   version.

## 6. Text and fonts

Text needs metrics before it can be laid out, so `measureText(s, font)` and `fontMetrics(font)` are part of the
API. A head answers from its real font. Without a real font, a head answers with its cell size (the terminal) and
says so in the answer (`approx = true`). Fonts are declared by the package (family and file) and given an id, as
the canvas `fonts` property already does.

## 7. Images

`wpmu.draw.loadImage(url_or_path)` returns an id at once and loads in the background. A PNG or SVG from a file of
the package, or from a URL the package may download (the same network permission as `wpmu.http.request`).
`imageInfo(id)` returns its size once loaded, `nil` before. SVG images are rasterised by the head, with scripts
removed. Images are held per package and limited (64 images, 16 MiB decoded).

## 8. Heads

- **Desktop client:** runs the list on a 2D canvas. The engine sends the list; the client owns the drawing.
- **Terminal (wpmu):** rasterises into cells: fills become block characters with colour, text is placed in cells,
  lines use box characters, images use the cell art the head already has. Approximations are fine; the head sets
  `approx` in `fontMetrics` and in any result it cannot draw exactly.
- **Screen reader and headless:** the list is kept, nothing is drawn; the surface's `alt` text is the output.

## 9. Permissions

Drawing needs none. Loading an image from a file of the package needs none (the package's own files); from a URL,
the network permission already in `wpmu.http.request`. Nothing here reads the screen or the player's input.

## 10. Where it goes in the ABI

- Lua and JavaScript: `wpmu.draw.*` as above, and `canvas` takes a surface.
- The reference table gets one row per call; the golden file and the API version change once, together.
- `cairn-lua` and `cairn-js` get a `Surface` helper that wraps the calls. The `mudart` path stays for compiled art.
- The MudForge functions map onto this (`drawRect` is `surface:rect` and so on; the comparison file has the list).

## 11. What else has to be built

1. **Engine:** the surface store per package and session; the command list encoder with the limits above; `present`
   with the unchanged check; the `ops` property on `canvas` accepting a surface.
2. **Heads:** the desktop renderer (2D canvas); the terminal renderer (cells); the approximation flags; the
   screen-reader text path.
3. **Fonts and text:** font registration, real metrics in the desktop head, cell metrics in the terminal head.
4. **Images:** background loading, decoding (PNG and SVG), the size limits, the per-package store.
5. **ABI plumbing:** Lua and JavaScript bindings, permissions (none), reference rows, golden file, API version bump,
   tests for the encoder, the limits, the unchanged check, and each head's renderer against recorded lists.
6. **Libraries:** `Surface` wrappers in cairn-lua and cairn-js; docs.
7. **Converter:** mapping rules from MudForge's draw calls to `surface` calls, and the helper library for the
   pieces with no direct call (hit tests, ANSI and text helpers).
8. **Tests:** golden lists for common drawings, the terminal approximation against expected cells, and a
   performance test: a 60-frame animation of 1,000 rectangles must present in under a set time on the test
   machine (to be set once measured).

## 12. Open questions

- One surface per canvas, or can a canvas show several surfaces stacked (useful for a background and a sprite
  layer)?
- Should the list be JSON (easy to debug, larger) or a packed binary (small, faster)? Recommendation: packed
  binary inside the engine, with a JSON dump for tests.
- Does the terminal head get shape approximations only, or should the terminal refuse drawings it cannot show?
  Recommendation: approximate, and say so in the result.
