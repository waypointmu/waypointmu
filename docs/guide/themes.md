# Themes

A theme is the colours of the WaypointMU window, the game text and the panels of packages that
follow the theme. Every theme is a JSON file.

## Where they live

- The standard themes ship inside WaypointMU (`themes/standard/<id>.json` in this repository):
  `waypointmu`, `dark`, `light`, `high-contrast`, `dungeon`, `sci-fi` and `parchment`.
- Your own themes go in the themes folder of the data folder: `~/.wpmu/themes/` on a normal
  install. Preferences > Appearance has **Open themes folder**, and lets you choose another folder.

Put a theme there as `<anything>.json`, or as `<anything>/theme.json` if you want a folder of its
own. It appears in the Theme list without a restart. A file whose `id` is a standard theme's id
replaces that theme; delete the file to get the standard one back. Of two files with the same id,
the first by file name is used.

## Format

`~/.wpmu/themes/midnight.json`:

```json
{
  "id": "midnight",
  "name": "Midnight",
  "kind": "dark",
  "fg": "#d4d7dd",
  "bg": "#0b0d12",
  "cursor": "#f0c674",
  "selection": "#2f4a6d",
  "link": "#6cb6ff",
  "ansi": [
    "#000000", "#e8391c", "#00ca00", "#b8b700", "#3a21d6", "#cc33cc", "#00c8d4", "#cccccc",
    "#909090", "#ff5638", "#00f100", "#f2f200", "#7e43ff", "#ff33ff", "#00f8f6", "#ededed"
  ],
  "chrome": {
    "panel": "#12151c",
    "panelAlt": "#191d26",
    "border": "#2a303c",
    "text": "#d4d7dd",
    "textDim": "#8a919c",
    "accent": "#4c8dff",
    "accentText": "#ffffff",
    "danger": "#e5484d",
    "warn": "#e5a13b",
    "ok": "#46a758"
  }
}
```

Every field is required, and every colour is `#rgb` or `#rrggbb`.

| Field | What it colours |
| --- | --- |
| `id` | What settings remember. Lower case `a-z`, `0-9`, `-`, `_` (anything else becomes `-`). |
| `name` | The name in the Theme list. |
| `kind` | `dark` or `light`. |
| `fg`, `bg` | Game text and its background. |
| `cursor`, `selection`, `link` | The text cursor, selected text, links. |
| `ansi` | The 16 ANSI colours: black, red, green, yellow, blue, magenta, cyan, white, then the bright eight. |
| `chrome.panel`, `chrome.panelAlt`, `chrome.border` | Panels, their alternate rows and their borders. |
| `chrome.text`, `chrome.textDim` | Interface text and secondary text. |
| `chrome.accent`, `chrome.accentText` | Buttons and highlights, and the text on them. |
| `chrome.danger`, `chrome.warn`, `chrome.ok` | Errors, warnings, success. |

A file is skipped, with the reason shown, if it is not valid JSON, a field is missing or not a
colour, it is larger than 256 KB, or it is a link that leads out of the themes folder.

How packages see the theme is in [abi/client-theme.md](abi/client-theme.md).

## For programs

Go: `themes.Load(themes.Dir(dataDir))` from `github.com/waypointmu/waypointmu/themes` returns the
standard themes plus the folder's, and the files it skipped.
