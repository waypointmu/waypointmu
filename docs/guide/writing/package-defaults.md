# Package defaults: what a package asks to be on by default

A package that comes with WaypointMU says in its manifest whether it wants to be on in every world
that made no choice of its own. It does this in the client's namespace of `attributes`; there is
no function to call. (Third-party packages are not heard: only a package that comes with the client,
or that an installer put in a shared folder, can ask to run everywhere.)

```json
"attributes": {
  "waypointmu-client": {
    "widget": { "id": "chat", "...": "..." },
    "defaults": {
      "activeByDefault": true,
      "scope": { "gameTypes": ["cobramush", "pennmush"], "never": ["space"] },
      "reason": "Chat is how the game talks to you.",
      "widgets": {
        "chat": { "activeByDefault": true, "scope": "all", "reason": "..." }
      }
    }
  }
}
```

| Field | Meaning |
| --- | --- |
| `activeByDefault` | On in every world that made no choice (default false). |
| `scope` | `"all"` (the default), or an object: `gameTypes` limits the default to those game types (until the world's type is settled it waits), `never` lists game types where it is not on by default. |
| `reason` | One line, shown by the Package Manager next to "On by default". |
| `widgets` | One entry per widget id for a package that has more than one; an entry replaces the package-level values for that widget. A package whose only declaration is in `widgets` counts as asking. |

The older flat `attributes["waypointmu-client"].activeByDefault: true` still works and means the
same as `defaults.activeByDefault`.

## How the state is resolved

Each layer beats the one before it:

1. the built-in default (off);
2. the manifest default (`defaults`, inside its `scope`);
3. the game type's rules (the widget's `when` and `never` trees: a matched `when` switches it on, a
   matched `never` holds it back);
4. the player's setting for the world (switched on, off, or taken out of it; turning the package's
   default off applies here too);
5. the player's "never" (the package switched off for every world).

The engine records the result and its reason; nothing is guessed from what happens to be running:

* `widgetset.Status.Resolved` for a package widget (`{on, source, text, reason}`; source is `builtin`,
  `package`, `gametype`, `you` or `never`; text reads like `on (package default)`, `on (game type
  rule: it sent Room.Info)`, `off (you switched it off here)`, `off (held back: ...)`);
* `LibraryItem.defaultState` for the Package Manager (`declared`, `on`, `text` such as "On by
  default", `reason`, and the same record per known world), with `widgetOn` listing the worlds where
  a widget of the package is on; a row that is on by default or by a rule no longer reads "not active";
* the remote-control package report carries `default` and `defaultWhy`.

## The widgets a package provides

A package is a set of widgets with preferences over other widgets. List them in the manifest under
`attributes.provides` (the top-level `provides` member is for libraries, and `gmcpkg check` refuses
widgets there):

```json
"attributes": {
  "provides": [
    { "role": "chat", "window": "mf-comms", "title": "Comms",
      "handles": ["Comm.Channel", "comm.channel"],
      "insteadOf": ["c/waypointmu/waypoint-chat"] }
  ]
}
```

| Member | Meaning |
| --- | --- |
| `role` | the part the widget plays: `chat`, `map`, `vitals`, `room`, `who`, `group`, or `other` |
| `window` | the window's id, as the package opens it. Windows named `<window>-<tab>` belong to it |
| `title` | the name the player sees |
| `handles` | the game messages it shows, spelled as the game sends them |
| `insteadOf` | optional: package ids this one is preferred over |

One package owns each role in a world, in this order: the player's choice, then the world package
(`"kind": "world"`), then the client's own widget, then a package that alone offers the role. Another
kind of package that names a client widget in `insteadOf` ranks above it. When two packages of the
same rank offer a role, the player is told and picks. `other` claims nothing.

Naming the client's own window (`map` for the map) means the package uses the client's widget there.

The widget that loses a role has its window closed. Its package is never switched off, and the
player can bring it back from the Widget Manager, Add a widget, or `/widget use ROLE ours`. When the
client's widget lost a role and the game sends a message it shows that the preferred widget's
`handles` does not list, the client's window opens once. A widget with an empty `handles` is taken
to show everything of its role. Message names are compared without regard to letter case, but
`Comm.Channel.Text` and `comm.channel` are different messages.

### What the player is shown of them

Each widget can also be described, so the Widget Manager shows it as one of the client's own: under
`attributes["waypointmu-client"].widgets` (plural: a package has many), the members of the single
`attributes.widget` descriptor plus the window it is. Converted, native and Mudlet-converted packages all
use the same list.

```json
"waypointmu-client": {
  "widgets": [
    { "id": "comms", "name": "Comms", "icon": "✉", "description": "Channel messages by tab.",
      "region": "right", "window": "mf-comms", "role": "chat", "handles": ["comm.channel"],
      "when": { "op": "any", "items": [{ "kind": "oob", "values": ["comm.channel"] }] },
      "source": { "plugin": "chat" } }
  ]
}
```

`name` is at most 100 bytes, `icon` 16, `description` 500; `region` is `left`, `right`, `top` or
`bottom`; an entry whose name, icon, region or `when` is not valid is left out. The two lists are
joined by `window`: what `widgets` says wins, and `provides` adds what only it names. `settings` is
reserved and not read.

`attributes` as a whole may be at most 16384 bytes.
