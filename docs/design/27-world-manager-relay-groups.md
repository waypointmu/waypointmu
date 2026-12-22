# 27. World manager: local groups and relay groups

> **Superseded by 35-38 (proposed), 2026-12-21, in part (35, 39, 40). Awaiting owner decision 20 (DECISIONS-OPEN.md); until it is
> accepted the text below stays in force.** Affected: the sentence "A rename never breaks the GUI's local render
> packages for that world: they are keyed by the address (`host:port @relay`), not the name" (under "One source of
> truth, edited from both sides"), the same statement under "Live rename", and the "Deviation" note about package
> keys. They are replaced by links by record id and per-world data keyed by world id (35, 39, 40); the
> relay-group tree, the `worlds.*` messages and the rename-follow code stay until migration step 4 of 40.

Status: decided by the owner 2026-12-04; built 2026-12-04 (engine, wpmu, WaypointMU Client, help: see "As built" below).

## The decision

The WaypointMU Client has **one place** for worlds and relays: the World manager. The separate relay
configuration area (today `SquattersDialog.tsx`, the relay list in Preferences and Quick connect's relay
picker as a configuration surface) **goes away**. A relay is a **group** in the World manager.

```
World manager
  Local
    MUSHes            (a local group: this computer's worlds)
      Achaea
      startrekkin.net,1701
    Testing
  Nexus-tailscale     (a relay group: the worlds defined on that relay, live)
    Star Trek         (the relay's own group, mirrored)
      startrekkin.net,1791   ● connected on the relay
    Dune
```

## Groups

| Kind | What it holds | Created by |
|---|---|---|
| **Local group** | this computer's worlds, organised by the user (today's groups) | "New group..." > Local |
| **Relay group** | the worlds defined on one relay, read live over the link (ext.head world list) and updated when the relay changes them; the relay's own groups appear inside it | "New group..." > Relay: the relay's address and pairing code (today's pairing flow, moved here) |

- A relay group's settings (address, name shown, pairing and re-pairing, the device's role, forget this
  relay, "open new worlds on") live on the group itself, in the World manager's group editor.
- Owner's answer to the open question, by recommendation: a local group may hold **shortcuts** to relay
  worlds; the world itself lives in its relay group.

## Opening and connecting

- Opening a world in a relay group attaches to the relay's session when it is connected there; otherwise
  the client asks the relay to connect it (`/connect -r`), and the game connection lives on the relay.
- Render packages stack on top **locally** (doc 25 5.3): packages for a relay world are installed on this
  computer under its relay key (`host:port @relay`) and run here; the relay's own packages are managed on
  the relay.

## Editing a relay's worlds

Adding, renaming, deleting or changing a relay world from the GUI changes the relay's own configuration:
it needs the **admin** link role (D9). Operators may connect and disconnect; viewers only see. Without the
right, the relay group's worlds are read-only except for connecting. Regrouping inside a relay group is the
relay's grouping and needs admin as well.

## One source of truth, edited from both sides (owner, 2026-12-04)

A relay world's definition (name, host, port, type, game type, character, TLS, group) lives on the
relay. Edits made on the relay's own terminal (wpmu's /addworld, /listworlds -g, renames) and edits made
in any attached GUI write the same record, with the same permission rules:

- **Relay terminal edits** are pushed to every attached display at once (change events over ext.head):
  a rename on the relay renames the world's tab and World manager entry in each GUI.
- **GUI edits** of a relay world are edit requests to the relay (admin link role, D9); the relay applies
  them to its world book, open session, scrollback and saved world file, then pushes the change to all
  displays, the requester included.
- A rename never breaks the GUI's local render packages for that world: they are keyed by the address
  (`host:port @relay`), not the name.
- Live rename of a connected world is supported on both sides (the session, scrollback, per-world data and
  layouts move to the new name without reconnecting).

## Live rename (built, 2026-12-04)

A world is renamed with TF's `/renameworld [old] new`, the World forms (wpmu's `/listworlds -g`, the GUI's
World manager) or the GUI tab's Rename...; all three end in gtfparser's `RenameWorld`, which keeps the
connection and fires the `"renameworld"` notification and then the optional hook `WORLD_RENAMED old new`
(tf has no such hook; it is off unless a WaypointMU client enables it). The client then moves, on the loop
and before anything else runs, everything kept by the name: its session and screen (the GUI's session id
is the TF name: the window gets `session-renamed {from, to}` before the session is published under its new
id, and moves the tab, its lines and its layout data in place), the persistent scrollback
(`bufstore.Store.Rename`), `/worldset` values (`world.Book.Renamed`), the trigger registry, Lua
(`lua.Worlds.Rename`; a world in Mudlet mode restarts its Lua under the new name), JS runtimes, realms
and storage (`js.Runtimes.RenameWorld`, `js.Stores.RenameWorld`), widget trees and window managers
(`ui.Trees.RenameSession`, `wm.WM.RenameSession`), world menus, the CMCP hub and GMCP state, DevTools
taps, TLS pins, grants (`perm.Manager.RenameWorld`), packages (`mpkg.Manager.RenameWorld`: the folders
`packages/<world>/` and `mudlet/<world>/` with index.json, runtime.lock.json, data, settings and .wpk
files, and the world's keys in activations.json, library.json and hints.json), the scripts' databases,
saved element layouts and the panel-layouts file. A folder the new name had already (a deleted world's)
is kept aside as `<name>.replaced-<n>`. Only a name another world has, or an invalid name, is refused.
Macros defined with `-w<old>` keep naming the old world, as in tf. On a relay, attached displays are
told the new name with `session.state` (same session id): they stay attached and keep the stream. A
saved world file line is rewritten with the new name when the form saves it; a typed `/renameworld`
does not write the file (tf).

The GUI's render packages for a relay world are keyed by the address (`host:port @relay`), so a rename
on the relay never moves them.

## Next slice: relay world edits over ext.head (design)

One source of truth on the relay; displays read it and send edit requests. New ext.head messages
(engine `front/remote` client side, wpmu's squatter server side; `wire` types next to `world.changed`):

| Message | Direction | Role | Payload |
|---|---|---|---|
| `worlds.list` | display -> relay (request) | any | -> `{worlds: [TFWorld + group, gameType, connected session id], rev}` |
| `worlds.changed` | relay -> every display | any | `{op: put\|delete\|rename, name, oldName?, world?, rev, author}` (today's `world.changed`, sent to every display, not only peers with the gtf `worlds` feature) |
| `worlds.put` | display -> relay | admin (D9) | `{world, baseRev, password?}`: add or change; `baseRev` refuses a stale edit (`conflict`, with the current record) |
| `worlds.rename` | display -> relay | admin | `{name, newName, baseRev, save}` |
| `worlds.delete` | display -> relay | admin | `{name, baseRev}`; a connected world is refused (`busy`) |

Operators and viewers get `worlds.list` and `worlds.changed` only; an edit request from them is refused
with `forbidden`. The relay applies an edit as its own terminal would (gtfparser `PutWorld`/`RenameWorld`/
`DeleteWorld`, then the live rename above, then the world file when `squatter_world_save` is on) and
answers the requester after the change was broadcast, so every display, the requester included,
updates from `worlds.changed`. The GUI's relay group in the World manager is the `worlds.list` result
kept current by `worlds.changed`; its tab for a relay world follows `session.state`'s name (keyed by
session id, already) and its World manager entry follows `worlds.changed` (keyed by relay + name, with
`oldName` for a rename). Group and game type travel as world settings (`/worldset <world> group=...,
game_type=...`) so they stay outside TF's world file format.

### Engine half, as built (2026-12-04)

Feature `worlds` of ext.head (`front/remote/worlds.go`; wire types in `swp/wire/msgs_worlds.go`),
offered when the engine sets `Server.Worlds` (a `WorldsHost` over the client's `WorldBook`):

| Piece | What it does |
|---|---|
| `wire.RelayWorld` | `proto.TFWorld` (no password; `rev` is the record's revision, the base of an edit) + `group`, `gameType`, `session` (the relay's session id while connected) |
| `worlds.list` -> `worlds.res {list}` | `{worlds, groups (the relay's, in order, empty ones included), rev (the book's), role (the asker's: viewer, operator, admin)}`; any role |
| `worlds.changed` | `{op put\|delete\|rename, name, oldName, world, created, rev, author}` to every display that agreed the feature, `author` `local` for the relay itself; Reply class (never dropped from a full outbox); `rev` is the book's and counts up by one per change |
| `worlds.put` / `worlds.rename` / `worlds.delete` -> `worlds.res {change, saved, saveError}` | admin only (`forbidden` otherwise, before the book sees it); `baseRev` is the world's `rev` (0: a new world); refusals `conflict` (data `{current}`), `not_found`, `exists`, `busy`, `bad_request`; a macro file cannot be set; `save` also writes the world file |
| `WorldBook` (client) | `Worlds()` and `EditWorld(WorldEdit)` on the loop; `EditWorld` reports the change through `WorldsHost.Changed` before it returns, and the answer is posted to the requester's outbox after it |
| `WorldsHost.Changed` | the client calls it for every change to its book, whatever made it (terminal, script, display) |
| `Link.Worlds`, `PutWorld`, `RenameWorld`, `DeleteWorld` | the head side; a conflict comes back as `*remote.WorldConflict` with the current record; `ErrNoWorlds` from a relay without the feature |
| `remote.WorldsChanged` | what a Link delivers to its sink: each change once (the answer and the broadcast both carry it; deduplicated by `rev`), the requester's before its call returns; and op `reset` on every new connection and after a resync: list again |

### wpmu and the WaypointMU Client, as built (2026-12-04)

- **wpmu as relay** (`internal/client/relayworlds.go`) serves its TF world list as the `WorldBook`: every
  named world but DEFAULT and `(unnamedN)`, with `group` and `game_type` from `/worldset`, sorted by name;
  `groups` are the groups its worlds name. Every engine world event (`/addworld`, the `/listworlds -g` form,
  which gains a **Group** field, `/renameworld`, `/unworld`) and a `/worldset group=` or `game_type=` is a
  `worlds.changed`. A display's edit runs through the same edit path as tf-squatterd's `world.put` (base
  revision, validation, live rename), sets group and game type, is broadcast once (its own events are quiet
  meanwhile), prints one audit line on the terminal, and, with `save` or `squatter_world_save`, rewrites only
  that world's line in the world file (a delete drops it).
- **The WaypointMU Client.** `internal/attach/worlds.go` keeps each relay's book from `worlds.list` and
  applies `worlds.changed` (a revision gap or a reset lists again), emits `relay-worlds` and
  `relay-world-renamed`; `RelayWorlds`, `PutRelayWorld`, `RenameRelayWorld`, `DeleteRelayWorld` (refused
  before sending when the link role is not admin) and `OpenRelayWorld` (the held session by the book's
  `session`, else `session.connect` with `ref`) are the App's bindings. The World manager's tree is Local and
  one group per paired relay (`RelayGroups.tsx`): the relay group's editor has the relay's state, role,
  certificate, "Open new worlds on", Pair again (`PairSquatter` with `replace`: the relay keeps its id),
  Reconnect, Forget, and the settings every relay shares (what Preferences' Relays page held); a relay
  world's editor is the relay's record (admin) or read-only with Connect. A shortcut is a local world with
  `via` = the relay and `relayWorld` = its name there; `Connect` opens the relay's world, and the App
  renames shortcuts on `relay-world-renamed`. Removed: `SquattersDialog`, Preferences' Relays page and
  "Open new worlds on" row, and Quick connect's relay picker (it says where it opens and links to the relay
  group). Session > Relays..., the tab bar's cloud button and the `squatters` dialog event open the World
  manager on a relay group (pairing a new one when none is paired). Pairings needed no migration: every
  paired relay is a group.
- Deviation: the relay's **name** and **address** change by pairing again (the device key is the device's
  identity, so a relay that knows it accepts it without a new code); render packages are keyed by
  `host:port @<relay name>`, so a new name files them anew.

## Migration

- Every paired relay today becomes a relay group; its settings move from the relay dialog and Preferences.
- Local worlds and groups are unchanged.
- `SquattersDialog`, the Preferences relay page and the relay picker as a settings surface are removed;
  menu items that opened them open the World manager on the relay group.

## To build (GUI, engine where needed)

1. ext.head: the relay's world list and groups, change events, and world edits gated by role (engine
   front/remote; wpmu as relay serves them).
2. World manager: Local / relay group tree, group editor with the pairing flow, live updates, role-gated
   editing, local shortcuts to relay worlds.
3. Remove the separate relay screens; migrate settings; update menus and Quick connect.
4. Help: the World manager pages (gui blocks).
