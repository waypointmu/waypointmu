# Theme packs

A theme is one JSON file: here for the standard ones, `~/.wpmu/themes/<name>.json` for a player's own.
Only the v1 fields are required (`id`, `name`, `kind`, `fg`, `bg`, `cursor`, `selection`, `link`, 16 `ansi`
colours and the ten `chrome` colours; see `docs/guide/themes.md`). Everything below is optional, and a
theme that leaves it out looks as the client always has.

The 16 `ansi` colours are the theme's own palette. They colour the theme's chrome (syntax colours, row accents) and, only when
the player picks Settings > Appearance > Output colours > Theme palette, the game's text. By default (and in Game colours) the
game's colours are the standard palette whatever theme is chosen: a theme sets the chrome, the text area's background and the
default text, cursor and selection colours, not what the game sends. Give a theme a real palette only if it is meant to be one
(solarized-style).

## `chrome`: more colours (`#rgb` or `#rrggbb`)

| key | what it paints | when left out | CSS variable |
|---|---|---|---|
| `shadow` | drop shadows | black; in a light theme, `text` | `--ui-shadow` |
| `scrim` | the dimming behind dialogs and editors | `shadow` | `--ui-scrim` |
| `dangerText` | text on `danger` | black or white, whichever reads | `--ui-danger-text` |
| `edit` | the snap region editor | `warn` | `--ui-edit` |
| `editText` | text on `edit` | black or white, whichever reads | `--ui-edit-text` |
| `tertiary`, `quaternary` | a world view's third and fourth colour roles | from `ansi` | `--ui-tertiary`, `--ui-quaternary` |
| `headerAccent` | highlights in the window header | `accent` | `--ui-header-accent` |
| `rowSurface` | the surface behind a row of buttons (the bar above the input line) | `panelAlt` lifted toward `text` | `--ui-row-surface` |

## `shape`

| key | value | CSS variable |
|---|---|---|
| `radius` | corner radius in px (0-32); smaller and larger corners scale with it; 8 is standard | `--ui-radius` |
| `borderWidth` | widget frame and card border in px (0-6) | `--ui-border-width` |
| `spacing` | scale of widget padding and gaps (0.5-2) | `--ui-space` |
| `buttonRow` | the look of a row of buttons a package asks no variant for: `blocks` or `pills` | `data-row-variant` on the root |
| `font`, `mono` | CSS font family lists for the UI and for monospaced UI text (the game text's font is the player's setting) | `--ui-font`, `--mono` |

## `widgets`, by role

A paint is a `#rrggbb` colour or the name of one of the theme's own colours (`panel`, `panelAlt`, `border`,
`text`, `textDim`, `accent`, `accentText`, `danger`, `warn`, `ok`, `fg`, `bg`, `link`, or `transparent`).

- `titleBar`: `background`, `text` (paints)
- `card`: `background`, `border` (paints), `radius` (px)
- `gauge`: `height`, `radius` (px)
- `tab`: `radius` (px), `activeBackground`, `activeText`, `indicator` (paints)

## `layout`

Defaults for a world the player has not arranged. A saved arrangement always wins.

- `regions`: `left`, `right`, `top`, `bottom`, each `false` (no snap regions on that side), `true`, or a
  number: on, taking that share of the space (0.05-0.6).
- `input`: `"text"` (the input bar under the game text) or `"full"` (across the whole bottom).

## Example

```json
"shape": { "radius": 4, "borderWidth": 2, "spacing": 0.9, "font": "Georgia, serif" },
"widgets": {
  "titleBar": { "background": "panelAlt", "text": "accent" },
  "card": { "border": "accent", "radius": 6 },
  "gauge": { "height": 8, "radius": 2 },
  "tab": { "radius": 2, "indicator": "warn" }
},
"layout": { "regions": { "left": false, "right": 0.3 }, "input": "full" }
```
