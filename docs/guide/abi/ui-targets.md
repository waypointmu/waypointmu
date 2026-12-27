# Putting things on screen: wpmu.ui.target

One addressing model for everything a script puts on the player's screen outside the normal window API. Status: built for the desktop and web shells (JS packages; Lua: not yet). The terminal and mobile shells say "not available yet" (`wpmu.ui.targets()`).

## Addresses

```
address = [ scope "/" ] target
scope   = "world:" WORLD | "client"          omitted: the caller's own world
target  = "shell:" SLOT
        | "window:" KEY [ "#" REGION ]
KEY     = "textport"                          the text area (aliases console, main)
        | OWNER "/" ID                        pkg:c/waypointmu/waypoint-room/room, user/side, game/frame.side
        | ID                                  the caller's own window
```

- Slots: `input.above`, `input.below`, `status.left`, `status.right`, `header.right`. `input.above` is "a row of items directly above the input line" and is valid on every front end in principle: the desktop and web now, mobile (quick-access buttons) and the terminal (one line, Alt+1 to Alt+9) later.
- The bracket form `world[<name|id>].window[<name>].region[<name>]` (also `.shell[<slot>]`, `client.shell[<slot>]`) is read as the same address. `list()` and events show the normalised long form (`window:textport`, `world:Game/window:pkg:x/y/z#feed`).
- Regions: every window has `content` (all of it) and `top`, `bottom`, `left`, `right` (a quarter-wide band). A package window may declare more in its `WindowSpec.regions`; a declared region draws as the whole content rectangle until layout node ids map to regions.
- Names: a window's name is the id its author gave it; the key is `<owner>/<id>`. Both are stable across reconnects, package reloads and layout changes. A window opened without an id is `win<N>` and is not stable. Game-sent GMCP+ content maps to owner `game/`. `textport`, `main` and `console` are reserved: a package cannot open a window with such an id.
- Errors say what is wrong: `no such window "x" (wpmu.ui.windows() lists the open ones)`, `no such region "r" in window "k" (it has: ...)`.

## Calls

```js
const t = wpmu.ui.target("window:textport#bottom");
t.put(id, spec, opts?)   t.remove(id)   t.list()   t.need(mode?)   t.request(why?)
wpmu.ui.targets()        // what this front end supports: status "available", "not available yet", "not available"
wpmu.ui.windows(opts?)   // [{key, name, owner, title, regions}]
```

`wpmu.ui.slot.*` and `wpmu.ui.bar.*` are sugar over `target("shell:<slot>")`.

## Items

`spec` is the slot spec (`items`, `layout` fragment, or `canvas`) plus, for a window or region:

- `mode`: `inline` (a strip on a side of the region; the content gets less room), `edge` (a strip on an edge, anchor n/s/e/w), `over` (drawn over the content). Shell slots are inline.
- `anchor` (nw n ne w c e sw s se fill), `size {w, h}` (pixels or "30%"), `opacity`, `interactive` (over: the whole box takes clicks), `title` (required: the label for the owner badge and screen readers).
- `canvas`: `{surface: s.id, alt, hit: [{id,x,y,w,h,label}]}`, a `wpmu.gfx.sketch` surface of the package scaled into the box. `alt` is required; at most 4 hit regions covering at most 25 percent; the surface at most 1 megapixel; frames at most 30 a second (the newest wins). The shell draws every command of the frame; `resetClip` is approximate.
- `wpmu.screen` (an HTML page) is for whole windows only and is not an item form.

Over items are clipped to their region, never cover a window's own chrome or the input line (they live inside the content rectangle only), are click-through except on their buttons and hit regions, never take keyboard focus, run clicks as the player's own act, and carry an owner badge ("From <package>" on hover or focus). They are drawn at 85 percent opacity at most unless the player turns on "Allow overlays to dim the text", and take at most 30 percent of the text area (50 percent of another window). Limits: 4 entries per target, 16 items on windows per package per world.

## Player controls

Layout menu: "Show overlays" (per world, default on) and "Allow overlays to dim the text". Esc Esc hides every overlay and shell item of scripts at once and says so (again shows them). The Package Manager has a per-package "On-screen items" switch and, for a third-party package that holds a screen permission reaching beyond its own windows, the label "third party: can draw on screen". Items come after the main text and before the input line in reading order. See `permissions.md` for who may ask for what.


## Button rows (items)

`input.above`, `input.below` and the other slots take `items`, a row of buttons. Besides `{id, label, hint?, icon?, primary?, disabled?, run}` an item and the entry carry look fields. They are general: any package may use them, in JS or Lua (`cairn.bar.set` passes the spec through), and the shell draws them with theme tokens only.

| Field | Where | Meaning |
|---|---|---|
| `kind` | item | `button` (default), `divider` (a hairline between groups) or `spacer` (a flexible gap that pushes what follows to the end). A divider or spacer has an `id` (distinct) and no label or `run`. |
| `group` | item | A name (`[A-Za-z0-9._-]{1,64}`). Items of one group sit together, share the row's width evenly and fold as one. |
| `role` | item | The weight: `primary` (accent fill, sparingly), `secondary` (raised, the default), `ghost` (hairline outline) or `danger`. |
| `hue` | item | The colour family from the theme: `accent`, `tertiary`, `quaternary`, `ok`, `warn`, `danger`. |
| `active` | item | The current or hot item: glowing fill, `aria-pressed`. Colour is never the only signal (the fill also changes shape/weight). |
| `menu`, `fold` | item | `menu`: only in the overflow menu. `fold`: moves into the overflow menu when the row is narrow. The shell draws the overflow button itself when there is something in it. |
| `variant` | entry | `blocks` (big equal-width rounded buttons) or `pills` (fully rounded, outline and one glowing active pill). Absent: the theme or the player's choice. |
| `caption` | entry | A quiet line of text under the row (up to 120 characters). |
| `density`, `height` | entry | The height of the buttons: `density` `compact` (26 px), `normal` (30, the default), `comfortable` (38) or `touch` (44); or `height`, a whole number of pixels from 22 to 60, which wins. Text and icons follow (the text never goes under 12 px). A touch pointer keeps at least 44 px. |
| `fill`, `wrap` | entry | `fill`: the row spans the whole width. `wrap`: a long row takes a second line instead of scrolling (with fading edges). |

Up to 64 items. `icon` is a short text or emoji glyph (up to 32 characters), or the name of one of the shell's own monochrome icons, drawn in the button's theme colour: `look`, `inventory`, `who`, `score`, `settings`, `help`, `say`, `map`, `more`, and the arrows `arrow-n`, `arrow-ne`, `arrow-e`, `arrow-se`, `arrow-s`, `arrow-sw`, `arrow-w`, `arrow-nw`, `arrow-up`, `arrow-down`, `arrow-in`, `arrow-out`. Any other icon text is drawn as text. A row has no visible title (the entry `title` is its accessible name); `caption` is the optional quiet line under it. The row is a `toolbar`: arrow keys move inside it, Tab leaves it.
