# Widget and display standard

Status: approved 2026-12-02

## Describe the screen once; every display draws what it can

Scripts in Lua, JavaScript and TF, and CMCP packs, all build one widget tree in `waypointmu/ui`. Each display (the WaypointMU Client's GUI, wpmu at 24-bit, 256 or 16 colours, a screen reader, or no display at all) renders that same tree by fixed rules. Scripts always give full intent: RGB colours, images with alt text, pixel or cell sizes. The renderer downgrades. Scripts call `wpmu.supports()` only when they want a different design, never to avoid a crash.

- **Base: CMCP's node model.** widget, props, bind, on, layout, show_if, label, fallback. Extended with a generic core catalogue.
- **One unit system.** c (cell), px, %, fr, auto and Geyser-style expressions. 1 cell = 8 x 16 px nominal.
- **Colour is the renderer's job.** OKLab nearest over xterm 16-255, then a contrast guard.
- **Readers get a linear view.** No redraws, announcements throttled, every control keyboard-operable.

```
 Lua + Mudlet compat     JavaScript      TF                  CMCP pack, TSX
 (Geyser -> tree)        (wpmu.ui)       (/panel, .layout)   (compiled to nodes)
          \                  |               |                   /
           +---- build ---> waypointmu/ui: the widget tree <-----+
                nodes + layout + bindings + theme tokens + accessible names;
                snapshot then patches to every head
           +---- render ------+---------------+-------------------+
          /                   |               |                    \
 GUI (WaypointMU Client)   Terminal (wpmu)    Screen reader         Headless
 React, 24-bit, images,    24-bit/256/16/mono linear text, no       keeps the model, draws
 mouse, ARIA roles         cells, kitty/sixel  redraws, throttled    nothing, forwards it
```

The tree is the contract. Each head renders the same model, and a session can move between heads (a squatter session viewed from the WaypointMU Client, then from wpmu) without the script noticing anything except a `display` event.

## 1. Build on CMCP's node model, add a generic core catalogue

Today the same idea exists four times: CMCP 0.2 packs (`cmcp/spec/06-layout-packs.md`), squatClient's TSX layouts (`frontend/src/layout/components`: App, Row, Dock, Gauge, Table, ...), the Lua `squat.ui` spec (`squatClientDaemon/docs/LUA-API.md` §7b: column, row, grid, tabs, table, gauge, input, ...) and gtf's `.layout` files (`/panel -dock left -w 26 ... {bar ...}`). Mudlet packages add a fifth: Geyser.

**Decision.** The widget tree uses CMCP's node shape unchanged, because it is already the only one that is data, renders in both a GPU and a cell client, has bindings, a total expression language, server-checked actions and keyboard rules. It is extended with:

- a **generic core catalogue** (section 3) covering what TSX, `wpmu.ui` and Geyser need: containers, text, consoles, inputs, tables, images, canvas, and the workspace widgets;
- CMCP's starship widgets (radar, helm-controls, viewscreen, ...) kept as the **`cmcp.*` domain catalogue**, unchanged and native in the engine (C20: cheap per frame and already in both renderers);
- the **absolute layout** Geyser needs (`x, y, w, h` constraints), alongside CMCP's flex/grid;
- a per-node **`a11y`** block (role override, announce policy) and **`only`** (`gui`/`tui`) for front-end-specific nodes.

### What compiles into the tree

| Source | How |
|---|---|
| CMCP 0.2 pack | translated by the built-in `cmcp-0.2` extension (the client's first QuickJS module, TypeScript, `ext/cmcp-0.2/`) through `wpmu.ui.mount` and `wpmu.ui.bind`; no Go code reads layout packs. Core widgets map 1:1, starship widgets become `cmcp.*`. The layout pack `format` stays 1 and applies to 0.2 connections only; CMCP 0.3 has no layout packs (C21) |
| Lua `wpmu.ui` (today's `squat.ui`) | its spec is already a node tree; names map to the core catalogue |
| Geyser (Mudlet compat) | Container/HBox/VBox -> `box/row/col`; Label -> `label`; MiniConsole -> `console`; Gauge -> `gauge`; CommandLine -> `cmdline`; UserWindow -> `window` surface; AdjustableContainer -> `float` surface; Mapper -> `map` |
| gtf `.layout` | `/panel` -> a docked `box`; its template body -> one `rich` node (spans with inline `bar`, `spark`, `radar`) |
| squatClient TSX | components map to nodes; a TSX file using arbitrary React is kept as `only: gui` (never removed) and the layout editor warns that it will not show in wpmu, which shows the default layout instead |

Why not React/TSX as the base: it is GUI code, not data, cannot render in cells, and cannot be forwarded to a terminal head. Why not Geyser: absolute pixel boxes with Qt stylesheets, no bindings, no keyboard model.

## 2. Layout: one unit system, cells as the common grid

A node's `layout` keeps CMCP's keys (`dir` = `row|col|grid|stack`, `gap`, `pad`, `weight`, `size`, grid positions, `align`) and adds `dir: "abs"` with `x, y, w, h` for Geyser-style placement, plus `min_w, min_h, max_w, max_h` and `overflow`.

| Unit | Means | In a terminal |
|---|---|---|
| `12c` | cells of the console font (Geyser's `c`) | exact |
| `120px` | CSS pixels at 100% zoom | / cell size: real if the terminal reports it (`CSI 16 t`), else 8 x 16 |
| `30%` | of the parent's content box | same |
| `2fr` | share of space left after fixed sizes (CMCP `weight`) | same |
| `auto` | fit content (current waypointmu/ui behaviour: `auto` shares free space like `1fr`; measuring content size is left to the front end) | same |
| `100%-20px`, `50%+2c` | sum of terms (Geyser) | evaluated in fractional cells |
| `-10c` (x/y only) | from the far edge (Geyser) | same |
| bare number | CMCP abstract unit: 1/8 cell wide, 1/16 cell tall | kept for 0.2 packs |

Precedence when space is short follows ratatui's order, which suits small grids: **min, max, fixed (c, px), %, fr**. Percentages are of the whole parent, not of what fixed siblings left.

Example: a `100%-20px` box in a GUI parent of 800 px is 780 px; in a terminal parent of 100 columns with an 8 px cell it is 100 - 2.5 = 97.5 columns, rounded to 97 or 98. Edges, not sizes, are rounded: each child's start and end are rounded to whole cells, so the remainder never opens a one-column gap between siblings (largest-remainder rule).

### Rules

1. **Cell size.** wpmu uses the measured cell size when the terminal reports it (`CSI 16 t` or `TIOCGWINSZ` pixels) and the nominal **8 x 16 px** otherwise; CMCP's abstract units assume the nominal size, and GUI cells come from the mono font's real metrics. Scripts that need exact pixels check `supports("layout.px.exact")` (GUI only).
2. **Rounding.** Layout is computed in fractional cells; child *edges* are rounded, so children tile exactly.
3. **Minimums win, then reflow.** A row whose children's minimums do not fit stacks into a column (CMCP 6.13); still too small: the node gets `overflow: scroll`; a node marked `collapse: true` hides first.
4. **The textport is sacred.** CMCP 6.13.1 applies to every tree, not only packs: the text and the input line are never covered, never reflowed below their floors, and keep working during any animation. The one exception is a workspace (section 3b), which the user opens and closes deliberately and which always offers a peek back to the game.
5. **Overflow:** `clip` (default for labels), `wrap` (text), `scroll` (lists, consoles, boxes). In a terminal, a scrollable box shows a one-column scrollbar `▐` only when focused or overflowing.
6. **Per-head hints**: `layout.gui` and `layout.tui` (aliases of CMCP's `gpu`/`cell`) with `hidden` and `order`.
7. **Surfaces** (CMCP 11.1): `screen`, `panel`, `dock`, `float`, `window`, plus `overlay` (modal) and `workspace` (section 3b). wpmu announces `screen, panel` today and `screen, panel, dock, overlay` once `waypointmu/front/tui` implements them (C25); `float` and `window` are not terminal surfaces and become docks on the side named by `dock` (default right).

## 3. The widget catalogue and how each one degrades

Columns: what the GUI draws, what wpmu draws at each colour depth, what a screen reader gets, and headless (which always keeps the node in the model and forwards it). `full`, `degraded`, `none` are what `wpmu.supports("widget.<name>")` returns for that head. Every widget also takes `id`, `label` (accessible name), `tone` (`ok|warn|alert|accent|dim`), `tip` (tooltip), `show_if`, `style` (token overrides) and `a11y`.

### Containers

| Widget | Props, events | GUI | TUI 24-bit | TUI 256 | TUI 16 | Screen reader |
|---|---|---|---|---|---|---|
| `box` | title, border (`none\|line\|rounded\|double\|heavy`), collapsible, open; `toggle` | panel with border, radius, gradient bg | box-drawing border; rounded = `╭╮╰╯`; gradient sampled per cell | same, colours quantised; gradient becomes steps | border in nearest of 16; gradient = mid colour | a group: "Vitals, group"; children read in order; border not read |
| `row`, `col`, `grid`, `stack` | layout only | laid out as section 2; `stack` = children overlaid, last on top | same | same | same | read in document order; `stack` reads the top child only |
| `tabs` | selected; `select` | tab strip | one line of labels, selected in reverse video; Left/Right in focus mode | same | same | "tab 2 of 4, Inventory" |
| `split` | dir, ratio, resizable; `resize` | draggable divider | divider line; resize with Ctrl+arrows in focus mode; drag if mouse drag is reported | same | same | not announced |
| `scroll` | follow (stick to end) | scrollable area | viewport + `▐` bar when overflowing; PgUp/PgDn in focus mode | same | same | all content, linear |
| `spacer`, `separator` | - | space, rule | `─` rule | `─` rule | `-` if no box glyphs | skipped |

### Text and output

| Widget | Props, events | GUI | TUI 24-bit | TUI 256 | TUI 16 | Screen reader |
|---|---|---|---|---|---|---|
| `textport` | - (exactly one per screen, CMCP) | the real output pane | the real scrollback region | same | same | the primary live log; everything else is secondary |
| `text` | value (spans), wrap, align, mono; `link` | styled spans | spans, truecolor | quantised | quantised, contrast guard | read as plain text; styles dropped |
| `rich` | template with inline widgets (gtf `.layout` body) | spans + inline mini widgets | as gtf draws today | same | same | text, inline gauges read as "HP 45 of 100" |
| `label` | text, image, align, hover, click (Geyser Label); `click`, `hover`, `leave` | box with text and/or image, hover state | text in its box; image per section 6; hover none | same, quantised | same, quantised | name + text; clickable labels are buttons |
| `console` | lines, wrap, max, font, cmdline; `link`, `select` | a mini output pane (Geyser MiniConsole) with its own scrollback and font | scroll region with its own buffer; font choice none | same | same | `log`; new lines announced only if `a11y.announce` is set |
| `log` | rows, kinds, max; `select` | scrolling list of entries | scroll region | same | same | log, polite |
| `heading`, `code`, `badge` | value, tone | styled | bold / mono / reverse-video badge | same | badge in its tone colour; tone also as text | heading level; badge read with its text |
| `link` | text, href or cmd; `click` | native link | OSC 8 if supported, else underlined text activated in focus mode | same | same | link |
| `notice` | text, tone, ttl | toast | CMCP's notice line (6.16) | same | same | status (polite); `tone: alert` -> assertive |

### Data

| Widget | Props, events | GUI | TUI 24-bit | TUI 256 | TUI 16 | Screen reader |
|---|---|---|---|---|---|---|
| `gauge` (CMCP `bar`) | value\*, max, label, text, orient (`h\|v`), gradient, fill image | bar, gradient, image fill, vertical | eighth-blocks `▏...█` (1/8-cell resolution), gradient per cell; vertical with `▁...█` | same glyphs, quantised | blocks in tone colour; gradient = end colour; image fill none | meter: "HP 45 of 100, 45 percent" |
| `meter` (CMCP `gauge`) | value\*, max, label | round or arc dial | falls back to `gauge` (bar) as CMCP 6.4 says | same | same | as gauge |
| `spark` / `graph` | value\*, samples, min, max | line chart | braille line `⣀⡠⠔⠊` (2x4 dots per cell); falls back to `▁▂▃▅▇` | same | `▁▂▃▅▇` | "latest 45, range 10 to 80" |
| `bar-list`, `list`, `table` | rows\*, columns, selectable, sort; `click`, `select` | list / sortable table | column-aligned rows, selection in reverse video; sort with a key in focus mode | same | same | list / table with row and column headers |
| `tree` | nodes, expanded; `select`, `toggle` | tree view | `▸ ▾` with `├ └` guides | same | `+ -` guides if box glyphs are missing | tree: "level 2, expanded" |
| `kv` | rows (key, value) | two-column panel | padded `key  value` lines | same | same | "key: value" per line |

### Input

| Widget | Props, events | GUI | TUI (all depths) | Screen reader |
|---|---|---|---|---|
| `button` | text\*, enabled, hold_ms, key; `click` | button | `[ Heal ]`, mnemonic underlined; Enter/Space; mouse click if reported | button; disabled stated |
| `toggle` | text\*, value\*; `change` | switch | `[x] Autoloot` | switch, on/off |
| `select` | options, value; `change` | dropdown | `< Fire >` cycles with Left/Right; Enter opens an overlay list | combobox |
| `slider` | value\*, min, max, step; `change` | slider | `├────●───┤ 40`; Left/Right step, Home/End | slider with value |
| `input` | value, placeholder, secret; `change`, `submit` | text field | one-line field in focus mode; never the main input line | textbox |
| `cmdline` | target console, prompt; `submit` | extra command line (Geyser CommandLine) | degraded: shown as a field; typing goes there only while focused | textbox |
| `menu` | items; `pick` (also as right-click on any node: `on.menu`) | context menu | overlay list from the focused node (key `m`) | menu |

### Graphics

| Widget | Props, events | GUI | TUI 24-bit | TUI 256 | TUI 16 | Screen reader |
|---|---|---|---|---|---|---|
| `image` | src (pack file, hash), alt\*, fit, animate | image | ladder in section 6: kitty -> iTerm2 -> sixel -> half-blocks -> alt text | same | same | alt text only |
| `canvas` | draw ops (lines, shapes, text, sprites) | Canvas2D / WebGL | rasterised to half-blocks (gtf's rasteriser); braille for line-only drawings | same | half-blocks quantised, ordered dither | alt text; no drawing read |
| `sprite` | CMCP sprite (07-art) | exactly as CMCP 7.3 and 7.4 specify (Path2D; rasteriser to cells) | same | same | same | alt / sprite name |
| `map` | rooms, links, here, zoom; `select` | 2-D map, zoom, pan | one cell per room, `─│╱╲` exits, here in reverse; zoom out = fewer rooms | same | ASCII `-\|/\`, here as `@` | "here: Market Square; exits north, east" plus a room list |
| `cmcp.*` | radar, scope, schematic, viewscreen, helm-controls, ... (06 §6.4) | as CMCP 0.2 defines, including its fallback chains (`scope` -> `radar`, `joystick` -> `helm-controls`, `lights` omitted) | same | same | same | their `label` + data as text; decorative ones skipped |

Headless, for every row: the node stays in the model, bindings keep evaluating, events from attached heads are accepted; nothing is drawn. Mono terminals (`NO_COLOR` or `TERM=dumb`-like): as TUI 16 with all colour dropped and tones shown by attributes (section 5).

### Tool widgets (used by workspaces, section 3b)

| Widget | Props, events | GUI | TUI 24-bit | TUI 256 / 16 | Screen reader |
|---|---|---|---|---|---|
| `menubar` | menus: `[{label, items:[{label, cmd, key, enabled, sep}]}]`; `&` in a label marks the mnemonic; `command` | in-window menu strip, mnemonics, Alt opens | top line, mnemonic letter underlined (bold if no underline); F10 or Alt opens; drop-downs as boxes with shadow | same, quantised | menubar / menu / menuitem |
| `statusbar` | segments `[{id, text, align, tone}]` | bottom strip | bottom line, reverse video; right-aligned segments for key hints | same | status, polite on change |
| `editor` | value, lang, grammar, completions, diagnostics, readonly, wrap, tabsize; `change` (debounced), `cursor`, `save`, `complete` | CodeMirror with the package's grammar | in-cell editor with standard keys; syntax colour truecolor | colour quantised; at 16 colours tokens use the 16-colour syntax palette; mono uses bold/underline | multi-line textbox; syntax not read |
| `diff` | left, right, mode (`side\|unified\|auto`), lang | side-by-side | side-by-side at 100+ columns, unified when narrower | same, change colours quantised | unified, with "added" / "removed" prefixes |

- **`editor` grammar.** A package supplies a declarative grammar (token rules: regexes mapped to syntax token names) that each front end runs natively, so no script call happens per keystroke. `completions` is a static list; the optional `complete` event lets a script add dynamic completions. `diagnostics` are `[{from, to, severity, message}]`.
- **Dialog forms.** A dialog body is an ordinary node tree of `input`, `select`, `toggle` and `list` widgets; `prompt`, `confirm` and `pick` are shorthand dialogs (Go: `ui.Workspace.Dialog`, `Prompt`, `Confirm`, `Pick`; script: `ws.dialog`, `ws.prompt`, `ws.confirm`, `ws.pick`). GUI: modal; TUI: centred box with shadow, Enter / Esc, Tab between fields; reader: dialog with focus trapped.

## 3b. The workspace surface

A workspace is a tool environment a script opens beside the game: menu bar, panes, status bar, dialogs, its own key map (API in 03 `ui.WorkspaceSpec` and 11). It is a surface kind, `workspace`, with these rendering rules:

| Part | GUI (WaypointMU Client) | TUI 24-bit | TUI 256 / 16 | Screen reader | Headless |
|---|---|---|---|---|---|
| Workspace | window, tab or dock (user setting, default tab) | alternate screen (`ESC[?1049h`); restored on close; game screen redrawn from scrollback | same | a named region; panes are landmarks | not drawn; opening rejects with `unsupported` unless a head is attached, and the workspace opens on the first head that attaches |
| Panes | resizable split views | box-drawn panes; `Ctrl+arrows` resize; F6 / Tab cycle; ASCII borders when box glyphs are missing | same | one pane read at a time, F6 moves | - |
| Activity | badge on the game tab | `● Nexus 12 new (F12)` in the status bar | same | announced once per burst | - |
| Mouse | yes | when reported: click menus, panes, list rows, scroll; never required | same | - | - |

Rules:
- Game output keeps arriving and is recorded as normal while a workspace is open. A **peek** key (F12 in wpmu, a toolbar button in the GUI) toggles to the live game view and back without closing anything.
- While a workspace has focus its key map wins, except reserved keys: the peek key, the menu key (F10 / Alt) and the front end's quit key. Typed game input needs a peek. In wpmu, TF key bindings are suspended (lang/tf `KeySuspender`) and restored on close.
- wpmu shows one workspace at a time (others stack, switch with `Alt+W`); the GUI can show several.
- Below 80x24 cells wpmu shows one pane at a time with a pane switcher in the status bar.
- A workspace belongs to its owner and closes when the owner unloads.
- Workspaces are part of the forwarded model (05): a remote head draws them like a local one.

## 4. Theme tokens, and how Mudlet's stylesheets map onto them

Tokens are CMCP's set (`color.bg, panel, text, dim, accent, accent2, ok, warn, alert`, `font.body, font.title, radius, stroke`) plus `color.border, color.focus, color.link, color.selection`, `font.mono`, `space.1-4` and `border.style`. A node's `style` may override any token for itself and its children. Values are `#rrggbb[aa]`, `@token`, or a gradient `{from, to, angle}`.

**Syntax tokens** for the `editor` and `diff` widgets: `syn.keyword`, `syn.function`, `syn.string`, `syn.number`, `syn.comment`, `syn.escape` (MUSH `%r %t`), `syn.bracket`, `syn.error`, each with a 16-colour fallback in the theme. Diff colours use `color.ok` (added) and `color.alert` (removed).

Mudlet packages style everything with Qt stylesheets (`setStyleSheet` was the single most called method in the sample packages). The Lua compat layer parses the subset below into a node `style`; the renderers never see CSS. Unknown properties are ignored and logged once per package (and listed in the pre-install usage report, Q-LUA4).

| Qt property | Becomes | Terminal |
|---|---|---|
| `background-color`, `background` | `bg` | quantised |
| `color` | `fg` | quantised + contrast guard |
| `qlineargradient(...)` | gradient `{from,to,angle}` | per cell at 24-bit; steps at 256; mid colour at 16 |
| `border`, `border-width/style/color` | `border`, `color.border` | box glyphs; width > 2px -> heavy |
| `border-radius` | `radius` | > 0 -> rounded corners |
| `padding`, `margin` | `pad`, `gap` in px | / cell size, rounded |
| `font-family` | `font.body/mono/title` by match | ignored |
| `font-size` | size class (`s, m, l`) | ignored; `l` -> bold |
| `font-weight: bold`, `font-style: italic`, `text-decoration` | attributes | SGR bold, italic, underline |
| `qproperty-alignment`, `text-align` | `align` | same |
| `border-image`, `background-image` | `image` (fill) | section 6, else dropped |
| `:hover`, `:pressed` | `style.hover`, `style.active` | pressed only; hover none |
| `rgba(...)` alpha | alpha | pre-blended over the parent bg |

## 5. Colour: scripts give RGB, the renderer quantises

Every colour in the tree, in spans and in Mudlet's `decho/hecho` is 24-bit (Mudlet is 24-bit too). Scripts never pick palette indices; `cecho` names resolve to RGB first.

### Algorithm (wpmu, per frame, cached)

1. **Resolve** tokens and alpha: blend `rgba` over the resolved parent background in linear sRGB.
2. **24-bit**: emit `38;2;r;g;b`. Done.
3. **256**: nearest in **OKLab** (Euclidean) over indices **16-255** only (the 6x6x6 cube and 24 greys have standard values; 0-15 are themed by the user and unknown). If the terminal answers `OSC 4` palette queries, 0-15 join the search with their real values. The search is exact and cached per renderer (a renderer reuses few colours); a 32,768-entry lookup table (5 bits per channel, within about 0.05 OKLab of exact) serves bulk work such as dithering images, where one array read matters more than the last step of a grey ramp.
4. **16**: nearest in OKLab over the 16 standard xterm values, with chroma preserved: a colour with OKLab chroma > 0.08 never maps to black, white or grey.
5. **Contrast guard** (all quantised depths): if foreground and background land on the same index, or their OKLab lightness differs by less than 0.25, the foreground is replaced by the nearer of the theme's `color.text` and its inverse.
6. **Mono** (`NO_COLOR` set, or depth 2): colours dropped; tones become attributes: `alert` bold + reverse, `warn` bold, `ok` plain, `dim` dim, `accent` underline.
7. **Gradients**: sampled at each cell's centre at 24-bit; at 256 the steps follow the quantised samples (no dithering in UI); at 16 the gradient's middle colour.

Dithering is used for images and canvases only (ordered 4x4 Bayer at 16 colours), never for text or controls.

Example: a saturated orange `#ff8c1a` maps to index 208 at 256 colours and to red (chroma kept) at 16, never to grey. Plain RGB distance can pick grey for dim saturated colours; OKLab with the chroma rule does not.

### How wpmu finds the depth

| Order | Signal | Result |
|---|---|---|
| 1 | `/set color_depth=auto\|mono\|16\|256\|24` (`true` accepted for 24; also `WPMU_COLOR`) | wins |
| 2 | `NO_COLOR` set | mono |
| 3 | `COLORTERM` = `truecolor` or `24bit` | 24-bit |
| 4 | terminfo `RGB` or `Tc`, or `TERM` ends `-direct` | 24-bit |
| 5 | probe: XTGETTCAP `RGB`/`Tc` or an exact DECRQSS read-back of an RGB colour (section 10; batch ends with DA1, capped at about 1 s) | 24-bit |
| 6 | terminfo `colors >= 256` or `TERM` contains `256` | 256 |
| 7 | otherwise | 16 |

COLORTERM is often lost over ssh and inside multiplexers, hence the probe and the override. A change of depth (the user's `/set`, or a different head attaching) raises the `display` event.

## 6. Images and art: one ladder, alt text always

Every `image` and every `canvas` must carry `alt`; a node without it is accepted but logged, and readers hear the widget's `label`. Images come from the package's files (by hash), never from URLs the renderer fetches itself.

1. **GUI**: native image; animated formats animate unless reduced motion is on.
2. **kitty graphics**: detected by sending `a=q` with a 1x1 image followed by DA1; an `OK` reply before the DA1 answer means supported. Placed with unicode placeholders so scrolling and multiplexers keep it in place.
3. **iTerm2 inline images** (`OSC 1337`): when `TERM_PROGRAM` is iTerm.app or WezTerm.
4. **Sixel**: DA1 answer contains parameter `4` (parsed as a separate parameter: `14` is not sixel).
5. **Half-blocks** `▀` with foreground = top pixel, background = bottom: 1 x 2 pixels per cell; quantised per depth, ordered dither at 16.
6. **Alt text** in a box: mono terminals, readers, and anything that cannot place the image.

Sextant and octant glyphs (Unicode 13 and 16, Symbols for Legacy Computing) give 2x3 and 2x4 resolution but font support is uneven, so they are on automatically only for terminals known to render them (kitty, WezTerm, foot, identified by XTVERSION or `TERM_PROGRAM`) and off elsewhere; `/set glyphs` turns them on or off. Braille (2x4 dots, one colour per cell) is used for line drawings: sparks, radar sweeps, map lines.

Probes run once at start and again when a different terminal head attaches. Inside tmux, kitty and sixel need `allow-passthrough`; a rung whose probe is unanswered when the DA1 reply arrives is skipped (section 10).

## 7. `wpmu.supports()`: every feature name

`ok, how = wpmu.supports(name)` in Lua, `wpmu.supports(name) -> {ok, how}` in JS, `supports("name")` in TF. `how` is `"full"`, `"degraded"` or `"none"`; `ok` is true for full and degraded. It answers for the **foreground head**; a change raises `display`. Unknown names return `false, "none"`. On Mudlet, `wpmucompat.lua` returns `true, "full"` for everything.

| Group | Names | GUI | wpmu |
|---|---|---|---|
| Front end | `frontend.gui` `frontend.tui` `frontend.headless` `reader.active` `lang.js` | gui | tui; `lang.js` none in a `wpmu_nojs` build |
| Colour | `color.truecolor` `color.256` `color.16` `color.alpha` `color.gradient` | all full | by depth; alpha and gradient degraded |
| Text | `text.bold` `text.italic` `text.underline` `text.underline.curly` `text.strike` `text.blink` `text.wide` `text.emoji` `text.font` `text.size` `text.proportional` | all full | attributes per terminfo; font, size, proportional none |
| Glyphs | `glyph.box` `glyph.box.rounded` `glyph.blocks.half` `glyph.blocks.eighths` `glyph.sextant` `glyph.octant` `glyph.braille` | full | full except sextant/octant (on for kitty, WezTerm, foot; `/set glyphs`) |
| Images | `image.native` `image.kitty` `image.iterm` `image.sixel` `image.halfblock` `image.alpha` `image.animated` | native, alpha, animated | as probed; half-block always |
| Links, mouse | `link.native` `link.osc8` `mouse.click` `mouse.wheel` `mouse.motion` `mouse.drag` `mouse.pixel` `input.mouse` | full | OSC 8 and SGR mouse (1006) as detected; pixel (1016) if answered |
| Surfaces | `surface.screen` `surface.panel` `surface.dock` `surface.float` `surface.window` `surface.overlay` | full | float, window degraded (docked) |
| Workspace | `ui.workspace` `ui.workspace.multi` `ui.workspace.window` | full | `ui.workspace` full, `multi` degraded (stacked), `window` none |
| Layout | `layout.abs` `layout.px.exact` `layout.resize` | full | abs degraded (cell-rounded); px.exact none |
| Terminal | `term.probed` `term.sync` (2026) `term.focus` (1004) `term.paste` (2004) `term.theme_reports` (2031) `keyboard.kitty` `mux.tmux` `mux.screen` `remote.ssh` | none (not a terminal) | as detected in section 10 |
| Widgets | `widget.<name>` for every name in section 3 (incl. `widget.editor`, `widget.menubar`, `widget.statusbar`, `widget.diff`), and `widget.cmcp.<name>` | per the tables in section 3 | per the tables in section 3 |
| Widget features | `gauge.gradient` `gauge.vertical` `gauge.image` `label.image` `label.hover` `label.style` `console.font` `console.cmdline` `map.zoom` `map.pan` `canvas.draw` `canvas.animate` `table.sort` `tip` `menu.context` `editor.syntax` | full | gradient, image, hover, font, pan, animate: degraded or none as section 3; `editor.syntax` full |
| Engine features | `session.capture` `gmcp` `ui.bind` `fetch` | full | full (none when headless has no session) |
| Motion, sound, other | `motion` (false when reduced motion is on) `sound.play` `sound.positional` `tts` `clipboard.write` `notify.desktop` | full | sound via the client's player if any; positional none |

Fail soft: a GUI-only call on a terminal is a no-op that returns `nil, "unsupported"` and logs once per package; it never stops the script. Headless: every `widget.*` and `ui.workspace*` name is `none`.

## 8. Accessibility rules

MUD players include many screen-reader users, and terminal UIs that redraw a 2-D grid are hostile to them. These rules are normative for every head.

1. **Text first.** The textport is the primary live content. Widgets never take focus from the input line on their own, never cover the text, and never announce over it unless marked.
2. **Names.** Every interactive node has an accessible name: `label`, else its visible text, else its `id` (and a warning when a package loads).
3. **Keyboard.** Every interactive widget works from the keyboard in both front ends (CMCP 6.12 focus mode in the terminal; tab order in the GUI). Focus is always visible.
4. **Screen reader mode** (`screenreader = auto|on|off`; default `auto` in the WaypointMU Client, from the manual setting plus OS hints where Wails exposes them, with no per-OS detection yet; default `off` in wpmu, `/set screenreader=on`):
   - wpmu stops drawing panels and boxes and stops in-place redraws; output stays a plain linear stream;
   - widget changes are spoken only for nodes with `a11y.announce` = `polite` or `assertive`, as one text line each, coalesced per widget at most every 2 s;
   - defaults: `notice` polite, `tone: alert` notices assertive, everything else off;
   - a key (default **Ctrl+F6**; F6 alone cycles workspace panes) reads the focused widget's current value on demand.
5. **Colour is never the only signal.** A tone also shows as text or a glyph (`!` for alert); quantised colours pass the contrast guard; GUI themes keep text at 4.5:1 or better.
6. **Motion.** `motion = full|calm|none` (the OS reduced-motion setting in the GUI, `/set motion=none` in wpmu); reduced motion makes tweens instant, stops the hit shake and blinking; nothing ever flashes more than 3 times a second.
7. **Decoration is silent.** Borders, separators, `lights`, art without meaning: `aria-hidden` in the GUI and skipped in reader mode.

### GUI roles (ARIA)

| Widget | Role |
|---|---|
| textport, console, log | `log` with `aria-live="polite"` (console only if announced) |
| gauge, meter | `meter` with `aria-valuenow/min/max` and `aria-valuetext` "45 of 100"; changes announced through a separate polite status line, not the meter |
| notice | `status`; alert tone `alert` (not both `aria-live` and `alert`) |
| list (selectable), table | `listbox` / `grid`; otherwise `list` / `table` |
| tabs, tree, menu, menubar | `tablist`+`tab`, `tree`, `menu`, `menubar` |
| button, toggle, select, slider, input, editor | `button`, `switch`, `combobox`, `slider`, `textbox` (editor: multi-line `textbox`) |
| statusbar | `status` |
| image, canvas, sprite, map | `img` with alt; map also offers a room list |
| box | `group` with its title |
| workspace | `region` with its title; panes are landmarks |

Live regions must exist before their content changes; the GUI creates them at screen build time, never on first update.

## 9. What changes

### gtf (becoming wpmu)

1. **Colour depth.** `internal/ui/ui.go:94` fixes `Depth: layout.Depth256`; replace with the detection in section 5 and re-detect on `/set color_depth`. COLORTERM is read today only for the MTTS answer.
2. **Quantiser.** `internal/layout/cell.go` `rgbTo256` rounds each channel to the cube and has a separate grey rule; replace with OKLab nearest over 16-255, the chroma rule for 16, the contrast guard and the lookup table. `Quantize`'s signature stays.
3. **Probes.** The three-layer detection of section 10: environment hints, one probe batch ending with DA1 (reply awaited, capped at about 1 s, answers consumed by the input parser), re-detection on resize, focus-in and theme reports. Today gtf only handles resize (`internal/ui/term_unix.go:68`).
4. **Render the tree.** Generalise `internal/cmcpui` (which already draws every CMCP core widget in cells, with focus mode and mnemonics) to draw `waypointmu/ui` nodes; `internal/layout` templates compile to `rich` nodes. Add the workspace surface (alternate screen, menubar, statusbar, editor, diff).
5. **Images, links, mouse.** Add the image ladder and OSC 8 links. SGR mouse (`?1000h?1006h`) exists today; make it follow `/set mouse=auto|on|off`, give every clickable element a keyboard path (section 10 rules), and turn it off by default under GNU screen and in screen reader mode.
6. **Multiplexers.** Detect tmux and screen from the environment and the probe (no shelling out to `tmux show-options`), wrap image escapes for tmux passthrough, document the recommended tmux settings in the help, and be conservative under screen.
7. **CMCP through JavaScript.** wpmu links `waypointmu/lang/js` by default; a `wpmu_nojs` build tag builds without it and that build speaks no CMCP. gtf's native CMCP 0.2 client stays until the built-in `cmcp-0.2` JS extension passes the same CMCP tests in wpmu (C19).
8. **Screen reader mode** (`screenreader`) and **motion** settings, and report capabilities to the engine (and over SWP for heads).

### The WaypointMU Client (built from squatClient's code)

1. **One React renderer for the tree.** Today three draw similar things: `src/layout/components` (TSX components), `src/layout/components/luaui.tsx` (the `squat.ui` spec) and `src/cmcp` (CMCP widgets and skins). Merge them into one node renderer; skins and themes stay.
2. **TSX layouts** compile to nodes where they use only catalogue components; files with custom React stay allowed as `only: gui`, with a warning in the layout editor that they will not show in wpmu. A layout that fails to compile is never deleted; its error is shown.
3. **ARIA** roles and live regions as section 8; reduced motion from `prefers-reduced-motion`; contrast check in shipped themes.
4. **Capabilities**: report `frontend = gui`, 24-bit, images, fonts and pixel and cell sizes from the console font.
5. **gfx scenes** (`src/gfx`) become the GUI implementation of `canvas`; the idle frame-loop fix stays.
6. **CMCP 0.2** screens arrive as ordinary widget-tree nodes from the built-in `cmcp-0.2` extension; squatClient's own 0.2 controller (Go and TypeScript) is not carried over. The `src/cmcp` widget drawing and skins are reused inside the one node renderer.
7. **Workspace surface**: window, tab or dock; the `editor` widget is CodeMirror (squatClient's `CodeEditor` component) driven by the package's grammar.

Neither client needs to change what CMCP 0.2 packs look like today; they gain the generic catalogue alongside.

## 10. Terminal detection and adaptation: ask the terminal, then keep asking

wpmu (today's gtf) adapts to whatever terminal it is drawn in, including one that changes under it (a tmux session detached at work and re-attached at home). Detection has three layers; the user's `/set` always wins over all of them. Everything found lands in one capability record that feeds `wpmu.display()`, `wpmu.supports()` and the `display` event, and goes to the engine like any head's capabilities.

### What gtf does today

- Redraws on resize: `SIGWINCH`, `internal/ui/term_unix.go:68`.
- Turns on SGR mouse with `?1000h?1006h` (`term_unix.go:117`, `cmcpmouse.go:91`).
- Reads `COLORTERM` only to tell the game what it supports (`internal/client/session.go:265`); renders at 256 colours always (`internal/ui/ui.go:94`).
- Sends no queries to the terminal.

### Layer 1: environment hints, at start

| Variable | Hint |
|---|---|
| `TERM` | terminfo entry; `-256color`, `-direct`; `tmux-*`, `screen-*` mean a multiplexer |
| `COLORTERM` | `truecolor`/`24bit` -> 24-bit (often lost over SSH) |
| `TERM_PROGRAM`, `_VERSION` | known terminals (iTerm.app, WezTerm, Apple_Terminal, vscode, ghostty): images, OSC 8 |
| `TMUX`, `STY` | inside tmux, inside GNU screen |
| `SSH_CONNECTION` | remote: expect latency and lost `COLORTERM` |
| `NO_COLOR` | mono |
| `LANG`, `LC_ALL`, `LC_CTYPE` | UTF-8 or not: box, block and braille glyphs |

Layer 1 alone is the result when stdin is not a terminal, when `/set term_probe=off`, or when the probe gets no DA1 reply.

### Layer 2: one probe batch, ended by DA1

All queries are written in one write, last of all DA1 (`CSI c`), which every terminal answers. Replies come back in order, so anything still unanswered when the DA1 reply arrives is unsupported: no per-query timeouts. wpmu waits for the DA1 reply, capped at about 1 s for slow SSH links; past the cap it uses layer 1 and marks the probe `partial`.

The input parser recognises the replies and consumes them: they never reach the screen, the input line, key bindings or the game. A key typed during the probe is kept and delivered after it.

| Query | Reply | Tells |
|---|---|---|
| DA1 `CSI c` | `CSI ? 62;4;22 c` | end of batch; parameter `4` = sixel |
| XTVERSION `CSI > 0 q` | `DCS >\| name version ST` | terminal and version (tmux answers `tmux 3.5a`) |
| XTGETTCAP `DCS + q 524742 ST` (RGB), `5463` (Tc) | `DCS 1 + r ... ST` | truecolor declared |
| `CSI 38;2;1;2;3 m`, DECRQSS `DCS $ q m ST`, `CSI m` | `DCS 1 $ r ...1:2:3m ST` | the exact RGB kept: 24-bit (a 256-colour terminal answers an index or nothing) |
| kitty `ESC _G i=31,s=1,v=1,a=q,t=d,f=24;AAAA ESC \` | `ESC _G i=31;OK ESC \` | kitty graphics |
| DECRQM `CSI ? 2026 $ p`, also 1004, 2004, 2031, 1016 | `CSI ? 2026;1 $ y` (0 unknown) | synchronized output, focus events, bracketed paste, theme reports, pixel mouse |
| OSC 10 / 11 `OSC 11;? ST` | `OSC 11;rgb:1e1e/1e1e/2e2e ST` | foreground and background: dark if the background's OKLab L < 0.5 |
| OSC 4 for 0-15 | `rgb:...` per index | the user's real 16 colours for the quantiser (section 5) |
| `CSI 16 t`, else `TIOCGWINSZ` pixels | `CSI 6;h;w t` | cell size in pixels: `px` layout, images |
| `CSI ? u` | `CSI ? flags u` | kitty keyboard protocol |

OSC 8 links have no query. They are on for terminals known from XTVERSION or `TERM_PROGRAM`, and inside tmux when its `hyperlinks` feature is set; otherwise off (`/set links=on` forces them).

### Layer 3: re-detection while running

```
Start -> 1. Environment (TERM, COLORTERM, TMUX...) -> 2. Probe batch (queries, then DA1)
      -> Running (capability record -> display event)      [DA1 reply, or 1 s cap]
          ^        ^             ^                    ^
   resize (SIGWINCH)  focus-in (1004)   theme report (2031)   /set by the user
   size, cell pixels  re-run the probe  dark or light         override wins
```

Focus-in and resize both re-run the probe; focus-in is what catches a tmux re-attach from a different terminal: the new client's focus and resize events reach wpmu, the probe runs again (at most once every 2 s), and colour depth, images and mouse follow the new terminal. Every change updates the record and raises `display` to Lua, JS and TF scripts.

### Multiplexers

**tmux.** Inside tmux, tmux answers the probe, and its answers describe what actually reaches the screen, which is what matters. wpmu relies only on those answers and never shells out to `tmux show-options`; the help documents the recommended tmux settings below.

- 24-bit needs the outer terminal declared RGB, else tmux silently quantises.
- Mouse needs `mouse on`; tmux's default bindings then pass clicks to a program that asked for the mouse.
- Focus events need `focus-events on`, or re-attach is caught by resize only.
- Images only with `allow-passthrough on`; wpmu wraps kitty and sixel escapes in tmux's passthrough sequence. Otherwise half-blocks.
- OSC 8 through tmux's `hyperlinks` terminal feature.

```
; recommended ~/.tmux.conf for wpmu (outer TERM xterm-256color)
set -g default-terminal "tmux-256color"
set -as terminal-features ",xterm-256color:RGB,xterm-256color:hyperlinks"
set -g mouse on
set -g focus-events on
set -g allow-passthrough on
```

**GNU screen** (`STY` set). macOS still ships 4.00.03 from 2006. It answers little, so wpmu is conservative: 256 colours unless a probe proves 24-bit or the user sets it, no images, mouse off by default, no focus events (re-detect on resize only).

### Rules

1. **The keyboard is primary.** Every interactive element (links, menus, buttons, clickable Mudlet labels, MXP and Pueblo links, workspace menus) has a keyboard path: Tab and Shift-Tab in focus mode (CMCP 6.12), or the hint key **Alt-;**, which tags every visible target with a letter, including MXP and Pueblo links in the visible scrollback (rebindable with `/bind`); Enter activates. Nothing requires a mouse.
2. **The mouse is an enhancement** under the user's control: `/set mouse=auto|on|off`. `auto` is on, except under GNU screen, in screen reader mode, or with no TTY.
3. **Mouse mode takes normal text selection away.** Shift-drag restores it in most terminals; the help says so, and `mouse=off` gives it back entirely.
4. **The user's `/set` always wins** over every layer: `color_depth`, `mouse`, `images`, `links`, `theme`, `term_probe`, `glyphs`. Overridden fields are listed in the record.
5. **Probing is invisible.** One batch at start, one per re-detection (on focus-in and on resize), never more than once every 2 s; replies never reach the game or the screen; `term_probe=off` disables it.
6. **Detection reports reality, scripts never test escapes themselves.** They read `wpmu.display()` and `wpmu.supports()`.

### The capability record

```lua
display = {
  frontend = "tui",
  term   = {name = "WezTerm", version = "20240203", via = "xtversion"},
  mux    = "none",            -- none | tmux | screen
  remote = true,              -- SSH_CONNECTION
  color  = {depth = 24, source = "probe",   -- override | probe | env
            fg = "#d0d0d0", bg = "#1e1e2e", theme = "dark",
            palette16 = {...}},           -- when OSC 4 answered
  cell   = {cols = 132, rows = 40, px_w = 9, px_h = 19},
  images = "kitty",           -- kitty | iterm | sixel | halfblock | none
  mouse  = "sgr",             -- off | sgr | sgr-pixel
  links  = "osc8",            -- osc8 | none
  unicode = true,
  glyphs = {box = true, blocks = true, braille = true, octants = false},
  features = {sync = true, focus = true, paste = true,
              theme_reports = false, kitty_keys = 1},
  workspace = "altscreen",    -- altscreen | none
  probe  = {state = "done", ms = 38},     -- done | partial | skipped
  overrides = {"mouse"},
}
```

## Decisions applied

Every open question on this page is decided in 01-decisions.md and the text above follows it: TSX layouts kept as `only: gui` with an editor warning (Q-WID1); sextants and octants automatic for kitty, WezTerm and foot (Q-WID2); screen reader setting plus OS hints in the GUI (Q-WID3); starship widgets stay native as `cmcp.*` (C20); measured cell size when reported (Q-WID5); layout pack format stays 1, 0.3 has no layout packs (C21); hint key Alt-; including MXP and Pueblo links (Q-WID7); no shelling out to tmux (Q-WID8); OSC 8 only when confirmed (Q-WID9); "squatter" keeps its name everywhere, including SWP (N1); re-probe on focus-in and resize, at most every 2 s (Q-WID11); surfaces announced by wpmu in two stages (C25); `wpmu_nojs` builds speak no CMCP (C19). The workspace surface, tool widgets and syntax tokens were added from 11.

Sources: cmcp/spec 06, 07, 19, CMCP-0.2.md parts 9 and 11; gtf internal/cmcpui, internal/layout, internal/ui; squatClient frontend src/layout, src/cmcp, src/gfx, docs/LAYOUTS.md; squatClientDaemon docs/LUA-API.md §7b; Mudlet Geyser constraint behaviour (read only to learn behaviour, nothing copied). Web: ratatui Constraint, Textual scalar units, termstandard colours (COLORTERM), notcurses capabilities, kitty graphics protocol, sixel DA1 probe, perceptual xterm-256 quantisation, Unicode Symbols for Legacy Computing, OSC 8 adoption, MDN live regions, W3C ARIA25, "The text mode lie" (TUI accessibility).
