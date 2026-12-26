# The component system: templates, holes, flex, XML and JSX

Status: approved 2026-12-25; steps 1-4 of the plan built (the MudForge converter is step 5).

One tree of plain objects is the format. XML, JSX, Lua and JavaScript produce it; `wpmu.ui.compile`
turns it into an ordinary widget tree whose live parts are bindings; every head draws that tree. No
new renderer is needed for templates, and nothing from a package runs in the window.

## 1. What exists and is kept

| Piece | Where | What it already does |
|---|---|---|
| Node | `ui.Node` | `{id, widget, props, bind, on, layout, children}`: the plain object tree |
| Catalogue | `ui/catalogue.go` | containers `box row col grid stack tabs split scroll spacer separator`, text `text label heading rich badge link console log notice code textport`, data `gauge meter spark graph list table bar-list tree kv`, input `button toggle select slider input cmdline menu`, graphics `image canvas sprite map mapview mud3d` |
| Layout | `ui.Layout`, `ui.Solve`, `model-view/layout.ts` | `dir` row/col/grid/stack/abs, `x y w h`, min/max, `gap pad weight cols overflow collapse hidden order only gui tui`; units c, px, %, fr, auto |
| Bindings | `ui.Trees` | `bind: {prop: "@gmcp.a.b"}` or `"=expression"`, evaluated in Go; changes leave as `set_prop` patches |
| Tones | prop `tone` | `ok warn alert accent dim`, painted by each theme. Templates use tones, not hex |
| XML layouts | cairn `layout.lua` / `layout.ts`, GMCP+ `gplus` | screens, slots, art, palettes, widget definitions. Unchanged |

Missing, and added here: holes written in place, reusable components with props and slots, `if` and
`each`, CSS-like flex in the terminal as well as the window, and XML / JSX spellings of the same tree.

## 2. Source form

```json
{"components": {
   "Vital": {"props": {"name": "", "value": 0, "max": 100, "tone": "ok"},
             "view": {"widget": "gauge", "props": {"label": "{name}", "value": "{value}",
                      "max": "{max}", "tone": "{tone}", "text": "{value}/{max}"}}}},
 "view": {"widget": "col", "layout": {"gap": "4px"}, "children": [
   {"widget": "Vital", "props": {"name": "HP", "value": "{gmcp.Char.Vitals.hp}",
                                 "max": "{gmcp.Char.Vitals.maxhp}"}}]}}
```

A source is either that document or a bare node. A node is the `ui.Node` shape. In the source:

- **Holes.** A string value holding `{expression}` is live. A string that is exactly one hole keeps
  the value's type; text around holes makes a string. `{{` and `}}` are literal braces. The language
  is the engine's expression language (`ui/expr.go`): arithmetic, comparisons, `&& || !`, `?:`,
  `pct min max round floor ceil abs fmt si str upper lower len has coalesce`.
- **Names** in a hole: `gmcp.…` (the world's GMCP tree), `var.…`, `data.…` (the package's own window data,
  `ui._raw.wm.data.set`), a component's props inside its view, an `each` item inside its body. Any other
  name is a compile error.
- **Control elements.** `if` (`props.test`, optional `else` sibling), `each` (`props.in`, `as`,
  `key`, `dir`, plus layout), `slot` (`props.name`).
- **Components** are expanded at compile time. Props not passed take their default. Children of a
  use fill `<slot>`; a child with a `slot` prop fills the named one; a slot's own children are its
  fallback. Slot content reads the caller's names, not the component's. 16 deep at most.
- **Layout keys** (`w h grow gap justify …`) may be written among `props` (XML attributes, JSX
  props): a key the widget has as a prop stays a prop.
- **Aliases** from the XML layouts: `vbox` = `col`, `hbox` = `row`, `bar` = `gauge`.
- **Events**: `on: {"click": {"command": "drink {item.name}"}}`. Holes naming a prop or an item are
  filled when the node is made (control characters removed); other `{name}` text keeps its old
  meaning (a row's field, an `args` entry).

## 3. Compiled form

`ui.compile(source)` returns one `ui.Node`: data only.

- the static template is `props` and `layout`;
- each dynamic hole is a `bind` entry (`"@gmcp.Char.Vitals.hp"`, or `"=…"` for an expression);
- `if` becomes a bound `show_if` on the elements it guards (no wrapper element);
- `each` becomes a `col` or `row` node with `each: {in, as, key, body}`. The engine makes its
  children from the data and sends only what changed: `set_prop` for a changed item, `insert` and
  `remove` for items that come and go, `replace` of the list when the order changes. Heads never see
  the body.

Mount it as any tree (`ui._raw.wm.window(spec, tree)`, `ui._raw.mount(surface, tree)`). The window
gets the layout once; a data change sends values.

A value that does not fit its prop (GMCP sends numbers as text) is converted: text to number or
bool, anything to text; what cannot be converted leaves the prop unset.

Limits: 500 items per `each`, 5000 nodes a tree, and the window manager counts an `each` body
against the owner's node and binding limits.

## 4. Flex

New layout keys, used by `row` and `col`. Weight and fr behave as before.

| Key | Values | Window (CSS) | Terminal |
|---|---|---|---|
| `grow` | number | flex-grow | share of spare cells |
| `shrink` | number, default 1 | flex-shrink | share of missing cells, scaled by basis |
| `basis` | a length | flex-basis | starting size in cells (rounded at edges) |
| `justify` | start center end space-between space-around space-evenly | justify-content | spare cells placed before or between children |
| `align` | stretch start center end | align-items | position across the line |
| `align_self` | as `align` | align-self | the same for one child |
| `wrap` | bool | flex-wrap, lines packed at the start | a child that does not fit starts a new row (column) |

A container is solved as flex when it has `justify`, `align` or `wrap`, or a child has `grow`,
`shrink`, `basis` or `align_self`; otherwise the older rules apply unchanged. A child with nothing to
measure (a gauge, a list, a box) and no size takes a share of the spare space.

## 5. Every feature in a terminal and for a reader

| Feature | Terminal |
|---|---|
| holes | the same cells repainted |
| `if` | a hidden element takes no cells and is not read |
| `each` | rows added and removed in place |
| components, slots | expanded before any head sees them |
| flex | table above |
| tones | the theme's ok, warn, alert, accent and dim colours |

Art (`canvas`, `image`, `mud3d`) still needs `alt`.

## 6. Writing it

**XML.** Elements are widgets or components, attributes are props, `on-click="cmd"` is an event,
element text is `text`/`value`.

```xml
<ui>
  <component name="Vital" props="name,value,max,tone=ok">
    <bar label="{name}" value="{value}" max="{max}" tone="{tone}" text="{value}/{max}"/>
  </component>
  <vbox gap="4px">
    <Vital name="HP" value="{gmcp.Char.Vitals.hp}" max="{gmcp.Char.Vitals.maxhp}"/>
    <if test="{gmcp.Char.Vitals.hp &lt; 20}"><label text="Low health" tone="alert"/></if>
    <each in="{gmcp.Char.Afflictions}" as="a" dir="row" wrap="true" gap="1c">
      <badge value="{a.name}" tone="warn"/>
    </each>
  </vbox>
</ui>
```

The XML layouts' binding form `{@Char.Vitals:hp|default:-}` is read too (filters `upper lower %d
%.Nf si:UNIT default:TEXT`). This is the component XML, not a GMCP+ layout file: screens, art,
palettes and widget definitions keep their loader in cairn.

**Lua and JavaScript** write the object tree directly and call `wpmu.ui.compile`.

**JSX** is compiled when the package is built (esbuild, `--jsx-factory=h
--jsx-fragment=Fragment`, `h` from cairn-js `src/jsx.ts`). The result is plain script that returns
the object tree; `{…}` in JSX is ordinary JavaScript run once by the package, and live values are
holes in strings: `value="{gmcp.Char.Vitals.hp}"`. No JSX or package code reaches the window.

## 7. Asking the client

`wpmu.supports(name)`: `ui.compile`, `ui.each`, `ui.components`, `ui.xml`, `layout.flex`,
`layout.wrap`, `layout.justify`. A package for older clients checks `ui.compile` first.

## 8. Measured

One vitals update of four bars, engine time and the JSON sent to the window
(`go test ./ui/wm -run VitalsUpdateCost -v`, Apple silicon; script run time is not counted, which
only flatters the first two):

| way | bare panel | with 20 fixed lines around it |
|---|---|---|
| rebuild the panel and replace it | 628 B, 12.5 us | 2118 B, 31 us |
| set element properties from a script | 903 B, 25 us | 2853 B, 71 us |
| compiled template bound to GMCP | 456 B, 3.7 us | 456 B, 4.5 us |

The compiled cost follows the number of values that changed, not the size of the panel. A layout
that already binds natively (cairn's `bind`) sends `set_prop` today and gains nothing here.

## 9. GMCP+ screens

This is extra flexibility in drawing, not a change of GMCP+: no message, document schema or model
shape changes, and a layout that does not opt in is read exactly as before.

A GMCP+ screen is not a widget tree on the wire: the engine resolves the package's layout against
the game's data into a `gplus.Model`, and each front end draws that. So the component system is
applied where the layout is resolved, on every model build: front ends receive the same plain nodes
as before. The hole language and expressions are the compiler's (`ui.ParseHoles`); `ui.compile`
itself is not run, because its output (a bound widget tree) is not what this path carries.

**Opt-in.** A `<layout>` alternative in `gmcp.xml` asks with the standard `requires` tokens. A
client that lacks a token takes another alternative, as it does today for any feature.

| token | who claims it | what it turns on |
|---|---|---|
| `components` | the engine, for every front end that draws the model | `component`, `insert`, `if`, `else`, `each`, `{…}` holes |
| `flex` | a front end that lays out flex (desktop: yes; terminal: not yet) | `grow shrink basis justify align align-self wrap` |

```xml
<layout file="layouts/console.layout.xml" requires="components flex layout widgets"/>
<layout file="layouts/console-plain.xml" requires=""/>
```

**Writing it.** New element names inside a `<screen>`; the compiled JSON form carries them as
ordinary nodes (`w`, `props`, `children`).

```xml
<screen id="main">
  <component name="Vital" props="name,value,max,tone=ok">
    <bar label="{name}" value="{value}" max="{max}" tone="{tone}"/>
  </component>
  <vbox gap="4">
    <Vital name="HP" value="{@Char.Vitals:hp}" max="{@Char.Vitals:maxhp}"/>
    <if test="{gmcp.Char.Vitals.hp &lt; 20}"><label text="Low health" tone="alert"/></if>
    <else><label text="HP {gmcp.Char.Vitals.hp}"/></else>
    <each in="{@Char.Items:list}" as="it" key="id" dir="row" wrap="true">
      <button text="{it.name}"><on event="click" cmd="use" args='{"id":"{it.id}"}'/></button>
    </each>
  </vbox>
</screen>
```

Differences from section 2, forced by what GMCP+ already means:

- `component` is written inside the `<screen>` that uses it (the layout compiler drops unknown
  children of `<layout>`).
- A component's placeholder is `<insert name="">`, and content picks one with `into="name"`:
  `<slot region>` is already the core widget that shows another region.
- `{@Package:path|filters}` keeps its GMCP+ meaning; `{gmcp.Package.path}`, props and `each`
  entries are the added holes. A `{` that does not parse stays text.
- `each` is a `vbox`, or an `hbox` with `dir="row"`; `if` and `else` add no box.
- Holes never reach what names code or a command line: `on-change`, `fallback`, `key`, an action's
  `cmd` and `send` (`send` stays a literal, SPEC.3 3.2.6). Data goes to a command in `args`.
- Tones are the `tone` property GMCP+ already has.

Limits: 500 entries in one `each`, components 16 deep, and the model's 4000 nodes. Catalogue
widgets (`widgets.xml`) do not opt in yet: they have no `requires` of their own here.

## 10. Not built

- No package build step runs esbuild: a package ships the JavaScript its own build made.
- GMCP+: the terminal client (`wpmu` `internal/gpcell`) does not lay out flex, so it must not claim
  `flex`; catalogue widgets and `widgets.xml` do not opt in.
- No holes in layout values, and no live `tabs`/`table` row templates beyond `each`.
- The window still copies and redraws the whole tree on an update; skipping unchanged nodes is a
  renderer change of its own.

## The `dom` document

`dom.create` (ui/dom) is one more producer of the tree: HTML and CSS held in Go as an element tree, which
scripts in both languages change with the browser's names. `compile()` cascades the CSS and maps elements
to widgets; `changes()` diffs the new tree against the last and returns ordinary patches. It adds no
widgets and no patch operations, so every front end that draws a tree draws a document. There is no layout
engine: what needs measurement is refused or listed (`dom.unsupported()`).
