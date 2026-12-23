# Window chrome: the launcher, the command registry and chrome info

The window's top (title bar, toolbar, session row) and the brand launcher that opens from the WaypointMU button are shared by every platform. Packages shape them with three small pieces. All of them are for client-level extensions and need only `ui:client` (the permission the old brand-menu sections already used, so no new prompt), except `chrome.info`, which is read-only and needs nothing.

## The launcher: sections and manifest items

The launcher's "From packages" part is a list of sections, ordered by `order` (lower first, default 100) and grouped under the heading `group`.

```js
wpmu.ui.menu.section.set({
  id: "recent", title: "Recent layouts", order: 20, group: "Layouts", icon: "layout",
  items: [{ id: "night", label: "Night", checked: true, icon: "star", run: (world) => load("night") }],
  footer: [{ id: "manage", label: "Layout manager...", run: () => openManager() }],
});
wpmu.ui.menu.section.remove("recent");   // also removed when the package stops or is switched off
```

A section is replaced as a whole whenever it is set again; `package` (the source) is filled in by the engine. Icons are lowercase tokens the host maps to a glyph (`layout`, `star`, `folder`, `gear`...); an unknown token draws none.

A package with no script, or one that only needs fixed entries, declares them in its manifest (`mudpackage.json` or `extension.json`) with no permission:

```json
"launcher": [
  { "id": "layouts", "label": "Layout manager...", "icon": "layout", "command": "/favlayouts", "group": "Layouts", "order": 20 }
]
```

`command` is a slash command sent as a line to the world in front, or, with no leading slash, the id of an app action (`settings`, `packages`, `widget-manager`, `files`, `about`). At most 12 items; invalid or repeated ids are dropped. The engine reads the manifests of enabled packages only (`Engine.MenuSections` merges them with the scripts' sections), so a package that is switched off disappears from the launcher.

## The command registry

One registry feeds the toolbar, the menus and the Quick palette. A package adds to it, and may hide built-in commands:

```js
wpmu.ui.commands.set({
  id: "tools",
  hide: ["layouts"],                       // built-in ids the host leaves out while this set exists
  items: [{ id: "mapper", label: "Map", icon: "map", order: 30,
            where: ["toolbar", "menu", "palette"],      // default: all three
            menu: "Tools/Mapper", hint: "Ctrl+M", run: (world) => openMap(world) }],
});
wpmu.ui.commands.remove("tools");
```

Built-in ids: `worlds`, `quick`, `packages`, `widgets`, `layouts`, `files`, `settings`, `help`, `object-editor`, `search`. At most 24 items and 24 hidden ids per set, 4 sets per package. The host sends `chrome-commands` events with the whole list; `Engine.RunChromeCommand(package, set, item)` runs a click.

## Chrome info

```js
wpmu.ui.chrome.info()
// { platform: "mac"|"windows"|"linux"|"web", titleBar: "system"|"themed"|"integrated"|"none",
//   menuStyle: "menubar"|"hamburger"|"native", widthClass: "narrow"|"medium"|"wide", launcher: true }
```

Read-only. Use it to decide, for example, whether to add a menu entry (`menuStyle: "menubar"`) or only a toolbar button. The window updates it when the menu style, title bar or width class changes.

## Existing hooks that still apply

Shell slots (`wpmu.ui.slot`, `wpmu.ui.bar`, the `header.right` slot on the session row), the world menus (`wpmu.ui.menu.add`) and the tab/session events are unchanged.
