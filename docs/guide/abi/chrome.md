# Window chrome: the launcher, the command registry and chrome info

The window's top (title bar, toolbar, session row) and the brand launcher that opens from the WaypointMU button are shared by every platform. Packages shape them with three small pieces. All of them are for client-level extensions. `chrome.info` is read-only and needs nothing.

## Tiers

How much a package may change is set by its permission and its signer, never by a claim in its own manifest:

| tier | who | may |
|---|---|---|
| 1 | any package with `ui:client` | add its own launcher blocks, menu entries, toolbar buttons and palette commands; update and remove only its own; order items inside its own block. Its launcher block sorts after the built-in blocks (an `order` below 100 is raised to 100). |
| 2 | `ui:chrome.arrange` (declared in the manifest, asked like other sensitive permissions: "rearrange the window's menus and toolbar: put its items between the built-in ones and hide built-in buttons") | an `order` below 100 (between built-in blocks: RECENT is 10, the update strip 15), `hide` built-in command and block ids |
| 3 | first-party: signed for `c/waypointmu/*` by the registry root (`perm.Principal.Official`, set by the package manager from the registry's signer, shipped list or a linked developer folder) | everything in tier 2 without a prompt, and `replaces: "<built-in id>"` on a command item to take a built-in's place |

A third-party package can never reach tier 3. Every item carries the package that made it (`package`), shown as the item's tooltip; the launcher's item menu has Hide this item and Manage package, and the Package Manager lists where a package runs.

## Presentation

A package's launcher items arrive as a block set off by a divider with no heading. `group` keeps sections together in one block; a heading shows only when the package sets `heading`. Items look like built-in rows.

## The launcher: sections and manifest items

What packages add to the launcher is a list of sections with no heading of their own: items look like built-in rows (the package name is only a tooltip), `group` is the only heading (shown when set), and sections sort with the built-in blocks by `order` (RECENT is 10, the update strip 15; lower first, default 100).

```js
wpmu.ui.menu.section.set({
  id: "recent", title: "Recent layouts", order: 20, group: "Layouts", heading: "Layouts", icon: "layout",
  items: [{ id: "night", label: "Night", checked: true, icon: "star", run: (world) => load("night") }],
  footer: [{ id: "manage", label: "Layout manager...", run: () => openManager() }],
});
wpmu.ui.menu.section.remove("recent");   // also removed when the package stops or is switched off
```

A section is replaced as a whole whenever it is set again; `package` (the source) is filled in by the engine. `heading` (optional) is the only label the block gets. Icons are lowercase tokens the host maps to a glyph (`layout`, `star`, `folder`, `gear`...); an unknown token draws none.

A package with no script, or one that only needs fixed entries, declares them in its manifest (`mudpackage.json` or `extension.json`) with no permission:

```json
"launcher": [
  { "id": "layouts", "label": "Layout manager...", "icon": "layout", "command": "/favlayouts", "group": "Layouts", "order": 20 }
]
```

`command` is a slash command sent as a line to the world in front, or, with no leading slash, the id of an app action (`settings`, `packages`, `widget-manager`, `files`, `about`). At most 12 items; invalid or repeated ids are dropped. The engine reads the manifests of enabled packages only (`Engine.MenuSections` merges them with the scripts' sections), so a package that is switched off disappears from the launcher.

### Hidden launcher items

"Hide this item" in the launcher's item menu is a client setting the engine keeps (`state.json`, gui section, `launcher.hidden`), not a page-local preference, so the launcher on every window, the Package Manager's "In the app's menus" list and the native macOS Window menu all agree. An id is `<package>/<section>/<item>` (the section of a manifest item is `manifest`). The sections themselves are never filtered: each surface hides the ids it is given and the Package Manager shows a hidden item as hidden with an Unhide action.

| Engine / binding | |
|---|---|
| `Engine.LauncherHidden() []string` (`LauncherHidden`) | the hidden ids, sorted |
| `Engine.SetLauncherHidden(ids []string) error` (`SetLauncherHidden`) | replace the list; ids are trimmed, de-duplicated and sorted; the empty list clears it |
| event `launcher-hidden` | the new list, sent after every change |

A page that finds an older `wpmu.launcher.hidden` list in its local storage moves it into the engine once and removes it. Hosts without the setting (the browser build, for now) keep the list in local storage.

## The command registry

One registry feeds the toolbar, the menus and the Quick palette. A package adds to it, and may hide built-in commands:

```js
wpmu.ui.commands.set({
  id: "tools",
  hide: ["layouts"],                       // built-in ids the host leaves out while this set exists (tier 2)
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
// { platform: "mac"|"windows"|"linux"|"web"|"ios"|"android", device: "phone"|"tablet"|"desktop", titleBar: "system"|"themed"|"integrated"|"none",
//   menuStyle: "menubar"|"hamburger"|"native", widthClass: "narrow"|"medium"|"wide", launcher: true }
```

Read-only. Use it to decide, for example, whether to add a menu entry (`menuStyle: "menubar"`) or only a toolbar button. The window updates it when the menu style, title bar or width class changes, and `chrome.changed` is raised with the new object:

```js
wpmu.events.on("chrome.changed", info => { if (info.device === "phone") { /* fewer columns */ } });
```

An iPad is `platform: "ios"`, `device: "tablet"`. `device` is what the app runs on; `widthClass` is the room there is now (a tablet in split view can be `narrow`). Desktop and web clients report `desktop`, also a web page on a phone.

## Existing hooks that still apply

Shell slots (`wpmu.ui.slot`, `wpmu.ui.bar`, the `header.right` slot on the session row), the world menus (`wpmu.ui.menu.add`) and the tab/session events are unchanged.
