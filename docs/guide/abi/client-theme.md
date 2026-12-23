# The client theme

The player picks a theme for their client (WaypointMU desktop: Preferences > Theme, for all worlds or for one world). The client tells each world which theme it is shown in, and packages read it. The names are the same in Lua and JavaScript.

## Reading it

Lua:

```lua
local t = wpmu.ui._raw.wm.theme.get()
if t.client then
  local accent = t.client.colors.accent   -- "#e8823a"
end
```

JavaScript:

```js
const t = wpmu.ui._raw.wm.theme.get();
if (t.client) {
  const accent = t.client.colors.accent; // "#e8823a"
}
```

cairn's `theme.get()` returns the same value. `client` is absent where the host publishes no theme (wpmu in a terminal, tests, a client from before this), so check for it.

In a widget binding the same values are under the `theme` data root: `@theme.client.colors.accent`, `@theme.roles.primary`.

## Following changes

There is no new event: the window manager's `theme` event fires, the same one a theme switch or a red alert raises. Read `theme.get()` again in the handler.

```lua
wpmu.ui._raw.wm.on(function(e)
  if e.kind == "theme" then repaint(wpmu.ui._raw.wm.theme.get()) end
end)
```

```js
wpmu.ui._raw.wm.on(e => {
  if (e.kind === "theme") repaint(wpmu.ui._raw.wm.theme.get());
});
```

## Token names

`client` has `id` (`waypointmu`, `dark`, `light`, `high-contrast`, `dungeon`, `sci-fi`, `parchment`, or the id of a theme from the player's themes folder), `name`, `kind` (`dark` or `light`), `ansi` (16 colours, ANSI 0 to 15), `colors`, and, when the host says, `themeAnsi` and `outputColours`. Every colour is `#rrggbb` and every name below is always present.

| `client.colors.` | What it is | Role of the `plain` theme it fills |
|---|---|---|
| `fg` | game text | |
| `bg` | behind the game text | |
| `link` | links in game text | `info` |
| `cursor` | the input caret | |
| `selection` | selected text | |
| `panel` | chrome surfaces: header, panels, dialogs | `background` |
| `panelAlt` | a second surface: fields, hovered rows | |
| `border` | lines and outlines | `tertiary` |
| `text` | chrome text | `text` |
| `textDim` | secondary chrome text | `secondary` |
| `accent` | the theme's accent | `primary` |
| `accentText` | text on `accent` | |
| `danger` | errors, destructive actions | `alert` (and `primary`, `accent` in state `red`) |
| `warn` | warnings, highlights | `accent` |
| `ok` | success, healthy | `quaternary` |

A widget that only uses colour roles needs nothing: the `plain` theme, which is what a world shows until a package or the player picks another, takes its roles from the table above. A theme a package registered, or one like `lcars`, keeps its own colours; `client` still reports the player's colours beside it. A theme made with `theme.extend("plain", ...)` copies the roles at that moment, so make it again on the `theme` event if it should follow.

Art kits that have colour slots should map them to `client.colors.*` names, and to the roles where a slot means a role.

### Game colours: `ansi`, `themeAnsi`, `outputColours`

A theme does not recolour the game's text. By default the text area paints the game's colours 0 to 15 with the standard palette, whatever theme is chosen; the theme controls the chrome, the background and the default text, cursor and selection colours. So `client.ansi` is **the 16 colours the game's text is painted with in this world**: draw game colours from it and your output matches the text area. `client.outputColours` is the player's mode (Settings > Appearance > Output colours, per client with a per-world override):

| `outputColours` | `ansi` is | |
|---|---|---|
| `game` (default) | the standard palette | |
| `theme` | the theme's own 16 colours | for themes that define a set (solarized-style) |
| `game-readable` | the standard palette | the text area also nudges the lightness of a foreground under 3:1 on its background; do the same with your own ground if you care |

`client.themeAnsi` is the theme's own 16 colours in every mode, for chrome that wants the theme's accents. Indices 16 to 255 (xterm cube and greys) and truecolor are never remapped in any mode. Either may be absent on a host from before this, so fall back to `ansi`.

## For hosts

`(*wm.WM).SetClientTheme(wm.ClientTheme{...})` on the world's loop, once the world's window manager exists and again on every change. Setting the same theme twice does nothing.

Checked: `ui/wm/clienttheme_test.go`, `lang/lua/clienttheme_test.go`, `lang/js/clienttheme_test.go`. Not verified: how a remote (attached) world's packages see the theme; the relay's host has to call `SetClientTheme` itself.
