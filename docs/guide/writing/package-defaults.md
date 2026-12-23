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
