# 27. World manager: local groups and relay groups

Status: decided by the owner 2026-12-04; not built yet.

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
