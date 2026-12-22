# 25. Packages: scope, activation, runtime and permissions

> **Superseded by 35-38 (proposed), 2026-12-21, for section 5.3 ("Attached worlds (relay)") only (in part: 38, 35). Awaiting owner
> decisions (DECISIONS-OPEN.md); until accepted, all of it stays in force.** Affected: the bullet "Several
> displays" (automatic sends only from the primary head or the takeover lock holder) becomes "game effects run
> only for the controller", and "the world's key is `host:port @relay`" becomes the holder-plus-session key of
> 35 with the old key kept as an alias for one release. Not affected: packages install on the rendering client,
> relay packages are managed on the relay, and no code is pushed to a relay. New in 38: the holder pauses its
> own game-effect scripts while a client controls.

Status: **design for the owner's review** (2026-12-04). Nothing here is built. It completes the
package manager against what 06, 11, 16 and 24 already specify, and answers the owner's question
whether the Client API should be split into capabilities jailed to one world versus the whole
client. It amends 06 ("Permissions", "Packages" rows of the Preferences table), 11 ("manifest.json"),
16 (2.5 to 2.7: where `needs` overrides live) and 24 (1.2: the `scope` field), and changes the code
in `perm`, `pkg/mpkg`, `front/remote` (ext.head `pkg`), wpmu's `/package` and the WaypointMU
Client's Package Manager and World manager.

**Short version.**

- **Install once, activate where wanted.** A package is installed into one **library** per machine.
  It runs only where it is **activated**: globally (client scope) or in a list of worlds (world
  scope), in an order per world. Today's per-world installs become library entries plus
  activations; nothing is lost (section 1).
- **Scope is declared, trust is separate.** `manifest.json` `scope: "global" | "world"` (24 1.2).
  Mudlet packages and everything a game delivers are world-scoped; JS and Lua extensions default to
  global. Who delivered a package (the user, or a game) is a second, independent axis that changes
  defaults and prompts but never widens reach (section 2).
- **Three reaches.** Every Client API function is classed **World** (its own world's session,
  triggers, GMCP/CMCP, panels, scrollback, storage, files), **Client** (other worlds, the world
  list, app-wide UI, settings, the package manager, other packages) or **Outside** (network hosts,
  files outside its area, clipboard, notifications, processes, speech, reflection, events to other
  worlds). World-scoped packages get World reach implicitly, **can never request Client reach**, and
  ask for Outside reach at first use. Global packages declare Client and Outside reach in their
  manifest, approved at install in a separate, explicit prompt (section 3, appendix A).
- **World-scoped menus** (owner, 2026-12-04): a world package may **add** menu items, shown only
  while its world is the selected tab, under **Tools > <world name>** (one submenu per package) or
  an optional top-level menu for that world. Append-only: it never removes, renames, reorders or
  rewrites anything it did not add. New World capability `ui:menu`, decided by the same per-scope
  `commands_*` policy as addon commands; app-wide menus stay Client reach (`ui:client`) (3.6, 5.4).
- **Runtime needs** per package (16 2.5): shown and overridden on the package's page, resolved per
  world into `runtime.lock.json`, conflicts across packages active in one world shown before
  activation (section 4).
- **Auto-require and require path** (owner, 2026-12-04): a manifest's `autorequire` lists the
  library modules and the package's own files that load before its code; `require_path` is its own
  folder first, then the libraries it declares, read-only. Each world's resolver merges every
  active package's list into one load order for the shared Lua state (4.4).
- **UI**: an app-wide Package Manager with a details page per package; a Packages section per world
  in the World manager; attached worlds routed to the host's package manager (section 5).
- **Commands**: `/package -w <world> -e|-d <pkg>`, `-g` for global, `-a` for every world, plus the
  existing subcommands, the same in wpmu, the GUI and over ext.head; API equivalents (section 6).
- Security review (7), migration and phases (8, about 7 weeks in all), open decisions (9).

---

## 1. The model

### 1.1 Library, activation, scope

```
                 LIBRARY (one per machine: ~/.wpmu/packages/library/)
  +--------------------------------------------------------------------------------+
  | id            kind     scope   versions        origin      trust     suspended  |
  | generic-map   wpk      world   1.2.0           registry    user      no         |
  | GUIFlex       mudlet   world   3.1 (sha 9f..)  mudlet-repo user      no         |
  | notes-ext     wpk      global  0.4.1           registry    user      no         |
  | cmcp-0.2      wpk      world   0.2.7           builtin     official  no         |
  | nexus-ui      wpk      world   2.1.0           game Nexus  game      no         |
  +--------------------------------------------------------------------------------+
          |                         |                               |
          | activations             | activation                    | activation
          v                         v                               v
  WORLD "Achaea"  order:      CLIENT (global)                 WORLD "Nexus"
   1 GUIFlex                   notes-ext  (excluded: Nexus)    1 nexus-ui   (game-delivered)
   2 generic-map                                               2 generic-map
   * cmcp-0.2 (every world)                                    * cmcp-0.2   (every world)
```

- **Library.** One copy of each installed package version, verified once (hash, signature, size
  caps, schema), stored read-only: `<data>/packages/library/<id>/<version>/` with
  `<data>/packages/library.json` listing the entries. A linked package (a folder the user develops
  in) is a library entry whose files stay in the user's folder.
- **Activation.** A record "package P runs in place X": X is `global` (client scope, one execution
  context, 24 1.1) or a world (world scope, P loads into that world's context). A world-scoped
  package may also be activated for **every world** (`*`), with per-world exclusions; this is how
  the built-in `cmcp-0.2` runs today and how a user runs a generic mapper everywhere. Each copy is
  still jailed to its own world. A global package may have **excluded worlds**: worlds it may not
  act on (today's per-world extension switch, `extensions.json`).
- **Order.** Each world keeps the order of its activations. The resolver (16 2.6) still orders by
  dependencies first; the world order breaks ties (today: install order, Mudlet's module priority).
- **Per-world data** stays with the world, never in the library: a Mudlet package's writable copy
  of its folder (1.4), its databases (16 3.3), its item-tree edits, its store and KV, its grants and
  its settings values.

### 1.1a Auto-add rules (owner, 2026-12-04, D2)

A package in the library may carry an **auto-add rule**, a setting on its library entry, so a
package like a mapper does not have to be added world by world:

| Rule | Effect |
|---|---|
| off (default) | added only where the user adds it |
| all worlds | added to every world, existing and new |
| game types `[cobramush, pennmush, ...]` | added to every world whose game type (26: the world's setting, or detection when it is Auto) is one of the listed kinds; a family (`mush`) matches all its kinds |

- Each world gets its **own world-scoped activation**, confined to that world exactly as one added by
  hand (no cross-world reach; a rule is a shortcut for adding, not a widening of scope).
- **New worlds** get matching packages when created; a world whose game type is only known after
  connecting gets them when detection settles (the activation is `waiting` until then and the world's
  scripts load the package without a reconnect). A world whose type later changes away from the rule
  keeps the package until the user removes it (no silent removal of a running package).
- **Removing** an auto-added package from one world records an exclusion for that world, so the rule
  never adds it there again; "Include again" clears it.
- **Prompts.** Turning a rule on lists the worlds it will add the package to and asks once for the
  install-time consent (world reach) for all of them; Outside grants still ask per world (or "every
  world where it is active", D4).
- **Manifest hint.** A manifest may suggest a rule (`"suggest_auto_add": {"game_types": ["mush"]}`);
  the install dialog pre-fills it, unticked. Game-delivered packages never carry a rule.
- Stored in `library.json` on the entry (`auto_add: {all: bool, game_types: [...], excluded:
  [world...]}`); the World manager's Packages section shows such activations as "added by rule"
  with "Remove from this world".
- Commands: `/package autoadd <pkg> off|all|<type>[,<type>...]` (6.1).
- The built-in `cmcp-0.2` is simply a package with the rule "all worlds".

### 1.2 States

Library-level (the package, everywhere):

| State | Meaning | Shown as |
|---|---|---|
| installed | in the library, verified, active nowhere | "Installed, not active" |
| active | at least one activation | "Active: Achaea, Nexus" or "Active: client-wide" |
| suspended | the user switched it off everywhere without losing its activations (`/package suspend`), or the registry pulled it, or its key was revoked (06 "Revocation") | "Suspended (by you)", "Pulled by the registry" |
| broken | the library copy fails verification (files changed on disk, missing) or cannot be read | "Broken: files changed since install; Repair" |
| update available | a newer version is in its source; pinned versions say so | badge |

Activation-level (the package in one world, or global):

| State | Meaning | Leaves by |
|---|---|---|
| running | loaded in the context | deactivate, suspend, kill switch |
| waiting | activated but not loadable yet: the world's Lua runs native and the user chose native (Mudlet mode off), a runtime module needs downloading (`mudlet-lua`, R6 consent), a dependency is not active, or a consent question is open | the cause clears |
| failed | the last load raised an error (shown with the error and file:line) | reload, update, deactivate |
| breached | switched off after `script_breach_max` hard limit breaches (06 "Limits"); per activation, so the same package keeps running in other worlds | Re-enable |
| stopped | the world's or the global kill switch (`/scripts off`) | `/scripts on`, reconnect |
| excluded | (global packages) this world is on its exclusion list | include again |

"Disabled" in today's wording splits in two: **deactivate** (this world no longer runs it; its
data in that world is kept) and **suspend** (every activation off, kept for later).

### 1.3 Files

| Path | What |
|---|---|
| `<data>/packages/library.json` | the library index: one entry per package id with its versions, kind, scope, origin, trust, signer, needs override, suspended flag, pinned version |
| `<data>/packages/library/<id>/<version>/` | the verified files, read-only for scripts |
| `<data>/packages/activations.json` | global activations and their excluded worlds; "every world" activations and their exclusions |
| `<data>/packages/<world>/index.json` | the world's activations in order, each with its per-world needs override (rare) and state; schema 2 of today's file |
| `<data>/packages/<world>/runtime.lock.json` | the world's resolution (16 2.6), unchanged |
| `<data>/packages/<world>/data/<id>/` | the package's per-world writable data (1.4) |
| `<data>/packages/global/<id>/` | a global package's own data and its `runtime.lock.json` (Lua) |

Grants stay in `grants.tf` and `client-grants.json` (06), keyed by world, package and signer.

### 1.4 Mudlet packages: one library copy, a writable view per world

Mudlet copies a package into `<profile>/<name>/` and many packages write there (settings files,
downloaded plugins, caches), reading their own files through `getMudletHomeDir().."/<name>/..."`.
With one library copy, each world sees `/profile/<name>/` as an **overlay**: reads fall through to
the library copy, writes go to `<data>/packages/<world>/data/<name>/`, deletions are recorded as
whiteouts. A package therefore behaves exactly as under Mudlet in every world, and two worlds
running one package never see each other's writes. "Reset this world's data" removes the overlay.
This is a vfs feature (03 "vfs"), sized in section 8. Mudlet's module sync (`enableModuleSync`,
one `.xml` shared by several profiles) falls out naturally: a linked module active in several
worlds is one file; its item edits are saved back to that file only when module sync is on, as in
Mudlet.

Built (phase C): `vfs.Overlay` (whiteouts as OCI marker files, 03 "vfs"), `mpkg.OpenView`,
`Manager.ResetData`, `DataDir`/`GlobalDataDir`, and `SetModuleSync`/`ModuleSync`/`SaveModule`
behind Mudlet's `enableModuleSync`, `disableModuleSync` and `getModuleSync` (a synced module's edits
are written back after the autosave delay and the other worlds running it with sync on load it
again). An upgrade starts the world's view clean, as Mudlet's upgrade replaces the package's folder;
the old data is kept until the new version loads. The old per-world folders
(`MudletHome/packages/<name>`, schema 1 and phase B's interim copies) are moved into the view at
the first start: files that differ from the library copy become the view's writes, library files
the folder no longer had become whiteouts, and the folder is kept as `*.pre-library`; a folder that
cannot be moved keeps the package running from it and is tried again at the next start.
`/profile/packages/<name>/` names the same view as `/profile/<name>/`.

### 1.6 Client-wide Mudlet packages (owner, 2026-12-04, D5)

Mudlet has packages that act as extensions of the whole client rather than of one game. We
support them as a second home for Mudlet packages:

- **One client-level Mudlet state.** Client-wide Mudlet packages share one Lua state in the global
  execution context (24 1.1), built from the same layers as a world's (mudlet-compat abi, the
  resolved Mudlet library, 16 2.6), with its own `runtime.lock.json` under
  `<data>/packages/global/mudlet/`. World packages never load into it, and it never loads into a
  world's state.
- **The current world follows focus.** Mudlet's profile-shaped calls (`send`, `sendGMCP`, `echo`
  and friends on `main`, `gmcp`, `getProfileName`, `getMudletHomeDir`'s game half, `getNetworkLatency`)
  act on the **world in front**, like a Mudlet window whose profile changes. On a focus change the
  state receives Mudlet's `sysProfileFocusChangeEvent`, and `gmcp`/`msdp` are swapped to that world's
  tables. With no world in front, those calls fail softly (`nil, "no world in front"`).
- **Only with client-level permission** (owner, 2026-12-04). A world-scoped Mudlet package is
  restricted to its world: it cannot see, listen to or send to any other world, whatever it asks
  for. Everything below applies only to a Mudlet package the user has explicitly run client-wide and
  approved in the client-level prompt (7.2); without that approval it is a world package.
- **Events from every world.** Triggers, aliases and keys of a client-wide package match in every
  world (not only the one in front); handlers see the world through `getProfileName()` and a new
  `wpmu.mudlet.world()` returning the matching world, and `send` inside a trigger handler goes to
  the world that fired it (the "current world" is the firing world for the handler's duration).
  Excluded worlds (1.1) are skipped.
- **Files.** `getMudletHomeDir()` is `/profile/` over `<data>/packages/global/mudlet/profile/`
  (one view for all client-wide Mudlet packages, as Mudlet's profile folder is one), with the same
  overlay over each library copy (1.4).
- **Reach.** Client reach, declared by the user's choice at install ("Run client-wide"), approved in
  the client-level prompt (7.2) naming what Mudlet's API gives it (every world's input and output,
  sending to any world). Outside capabilities still ask. Never for game-delivered packages.
- **UI.** Its Geyser windows live in the app area (19 "app windows"), not inside a world; its menus
  are app menus (3.6's rules for client-level packages).

### 1.5 What maps from today (migration)

| Today | Becomes |
|---|---|
| `<data>/packages/<world>/index.json` record, enabled | a library entry (deduplicated by sha256; same name with different hashes keeps both versions) and an activation in that world, at the same position |
| the same record, disabled | the library entry, **not active** in that world; its per-world data kept |
| the package folder `MudletHome(world)/packages/<name>/` | the original archive's files go to the library; files that differ from the archive (written by the package) become that world's overlay (1.4) |
| `Record.Grants` (`fs:` grants) | grants keyed by world, as today |
| `Record.Priority` | the world order |
| `Record.Linked` | a linked library entry; the link's folder stays where it is |
| game offers (`OriginGame`), `Declined`, `PushNoticed` | library entries with trust `game`, active only in that world; the per-world offer state stays in the world index |
| `extensions.json` `global[id]=true` | a global activation; `worlds[w][id]=false` an exclusion; `worlds[w][id]=true` with global off: see below |
| `extensions.json` dev folders | linked library entries |
| extensions installed as libraries (`~/.wpmu/libs/<id>/`, `libs.lock`) | **stay where they are**: libraries (R6) keep their own store and lock; the library index refers to them by path, kind `lib`, so they show in the Package Manager without moving bytes |
| built-in `cmcp-0.2` (one realm per world, switched per world) | world scope, trust official, activated for every world with exclusions |

An extension that today is off globally but on in one world (`worlds[w][id]=true`) becomes, for a
global-only extension, a global activation that excludes every other world; for an extension that
declares world scope too, a world activation in `w`.

Migration runs once, on the first start of a build with the library; it writes the new files,
leaves every old file and folder in place, renamed `*.pre-library`, and logs each move. A world
whose migration fails keeps running from its old index (read-only) and says so in the Package
Manager. Both clients run the same code (pkg/mpkg), so the first one to start migrates; the other
waits on the file lock already used for the ledger (06).

---

## 2. Scope and trust

### 2.1 The manifest field

`manifest.json` (11) and an extension's `extension.json` carry:

```json
"scope": "world"                // or "global", or ["global", "world"]: both, the first is the default
```

| Package | Default scope | May the user change it? |
|---|---|---|
| Mudlet package (`.mpackage`, `.zip`, `.xml`) | **world**: Mudlet's API is a profile's API (`send`, the main console, `gmcp`, `getMudletHomeDir`) | yes (owner, 2026-12-04, D5): some Mudlet packages are extensions of the whole client (themes, a generic mapper, chat routers, multi-character tools). The user may install or re-activate one **client-wide**; it then runs in the client-level Mudlet state of 1.6, behind the client-level prompt (7.2). A game-delivered Mudlet package stays world-only |
| Game-delivered (CMCP 0.3 `.wpk`, CMCP 0.2 packs, Client.GUI Mudlet packages) | **world**, always; a game package declaring `global` is refused (24 1.2) | no; and it is active only in the world that delivered it (2.3) |
| `.wpk` `kind: "world-package"` | world | to global only if its manifest lists `global` |
| `.wpk` `kind: "extension"` (JS or Lua) | **global** | to world only if its manifest lists `world`; then each world gets its own jailed copy with world reach only |
| `.wpk` with `lang: "tf"` | **global** (TF is one interpreter for every world, 24 1.1) | no; see 7.5: a TF package has the user's full power |
| The user's own scripts (`~/.wpmu/lua`, `~/.wpmu/js`, a world's script folder, `/lua`) | not packages; principal `perm.User` | - |

**Changing scope** is a re-activation, not an edit of the package: the Package Manager offers
"Run in worlds instead" (global to world, narrowing; no prompt beyond the world's own) or "Run
client-wide" (world to global, widening: the client-level prompt of 7.2). Only scopes the manifest
lists are offered; a package's code written for one scope cannot be assumed to work in the other.
The chosen scope is stored on the library entry.

Built (phase F): `pkg.Scopes` reads `scope` as a string or a list (`Check`, `Norm`, `Default`,
`Has`); `pkg.WPKManifest.Scope` and `mpkg.ExtManifest.Scope` (`Scopes()`, default global) carry it.
A `.wpk` world package's scope is read at install (`manifestScopes`, default world) and stored on
the library entry (`Scope`, `Scopes`); one whose manifest does not list `world` is refused when
installed into a world ("runs client-wide only") and goes into the library with `-n`. A new
version's list replaces the entry's; when it no longer allows the chosen scope the entry moves to
its default and loses its client-level approval, so a move to global waits for the 7.2 prompt
(7.4). `Manager.Rescope(id, scope, approved, worlds, done)` is the re-activation: to global it
needs the approval (or an earlier one), stops the package in every world it was active in (data
kept) and activates it client-wide; to world it drops the client-wide activation with its
exclusions, sets world scope (the approval is cleared) and activates it in `worlds`. `/package
scope <pkg> global|world [-w <world>]` calls it (global behind the client-level prompt).

### 2.2 The trust axis

| Trust | Who delivered it | Effects |
|---|---|---|
| **official** | ships with WaypointMU or signed with an official key (06 "Signatures", level 3) | no install prompt; still classed by scope like any package |
| **user** | the user installed it: file, URL, registry, Mudlet repository, link, or a script the user's package ran (`installPackage`, with the user's consent) | install = consent for world reach (06); Outside reach asks at first use; client reach (global scope) approved in the client-level prompt |
| **game** | a game sent it (CMCP 0.3, 0.2 packs, Client.GUI) | world scope only, in the delivering world only; never `process`, `speech:listen`, `ui:focus` (existing rules, `perm.Principal.Pushed`); addon commands under `commands_world`; panel placement under `ui_place` (19 5.3) |

Trust never widens reach: a game package has at most world reach plus asked Outside grants; a user
world package the same; only a global package has client reach. `perm.ScopeOf` (user, installed,
world: the per-scope addon-command and focus settings) is the trust axis in code and keeps its
names.

### 2.3 Game-delivered packages and the library

A game-delivered package is stored in the library like any other (one verified copy, hash-pinned
per origin host:port, 06), but its activation is owned by the delivering world: it cannot be
activated elsewhere, and it is removed from the library when no world of its origin uses it. A
second world entry for the same game (same host:port) receives its own delivery and shares the
library copy when the hash matches. **Adopting** a game package (owner, 2026-12-04, D3): yes, from the
**world/connection editor** of the other world. Its Packages section (5.2) may add **any** library
entry, including a package another world's game delivered; that is non-standard, so the list marks
such entries "delivered by the game of world <W>" and adding one shows a notice ("This package
was delivered by the game of world <W> for that game; it may not work here") before the world's
normal install prompt. **Where it is managed** (owner, 2026-12-04): this is a choice in the
**rendering client** (the GUI or wpmu the user is looking at), in its world/connection editor. For a
world attached from a relay the activation is this computer's too, since packages run in the
rendering client (5.3); nothing is sent to the relay. The activation is
a fresh user activation in that world: trust `user` for the new world (the user chose it), the
library copy is shared (same hash), and it is no longer removed when its origin world drops it while
another world uses it.

---

## 3. Capabilities: world reach, client reach, outside reach

### 3.1 The question, and the answer

The owner asked whether the Client API should be split into capabilities jailed to one world
versus the whole client, "some Mudlet packages are client-changing like our JS extensions; others
are constrained to a world". **Yes**, and the split is by **reach**, not by language or package
format:

| Reach | What | World-scoped package | Global package |
|---|---|---|---|
| **World** | its own world: session, input line, triggers, aliases, timers, keys while the world is in front, GMCP/CMCP, MXP, its panels and windows inside the world's area, its scrollback and logs, its own store, KV and files, its world's map, sound, the world's script-visible settings | implicit for its own world; a few ask (3.3) | per world it acts on: `session:*`, `gmcp:*` granted per world (existing rule), every world when `worlds:all` |
| **Client** | other worlds, connect and disconnect them, the world list, app-wide UI (menus, toolbar, global keys, app windows, workspaces over every world), client settings, the package manager, other packages' internals, the TF interpreter | **never**: not implicit, not askable, refused at install if declared | declared in the manifest, approved at install in the client-level prompt (7.2); undeclared ones are denied, not asked |
| **Outside** | beyond the client: network hosts, files outside its area, clipboard, notifications, processes, speech, debug reflection, events to other worlds' scripts, calls into a global package's exports | asks at first use (06), remembered per world | declared in the manifest and approved at install, or asked at first use when not declared |
| **Never** | the debug protocol (24 3.8), credentials and the world editor's login fields, security settings (script limits, push policies, `commands_*`, `ui_place`, grants), `process` for any world package | never | never (security settings and credentials); `process` only declared and re-approved at every install |

The jail is the world, not the package: inside one world, packages share Mudlet's model (one Lua
state, shared globals, one item tree; `disableTrigger("x")` reaches another package's trigger).
That is what Mudlet does and what the corpus relies on. Isolation inside a world exists where 16
designs it (isolated states, 2.6; reflection gating, 06), not as a general rule.

### 3.2 Capability strings, old and new

Existing strings keep their meaning; the new ones fill the Client and Outside rows. `perm` gains a
`Reach(c)` classification; the table is its source of truth.

| Capability | Reach | Exists | World package | Global package |
|---|---|---|---|---|
| `ui:world` | World | yes | implicit | per world, with `session:*` |
| `session:send` | World | yes | implicit | per world |
| `session:capture` | World | yes | implicit (06 says so; `perm.implicit` lacks it today: fix) | per world |
| `gmcp:<pkg>` | World | yes | implicit | per world |
| `gmcp:supports` | World | yes | ask (unchanged) | per world |
| `store`, `media`, `fetch:game-packs` | World | yes | implicit | own store; media declared |
| `ui:commands` | World for a world package (its commands show while its world is in front), Client for a global one (app-wide) | yes | `commands_installed` / `commands_world` policy | `commands_installed` policy |
| `ui:menu` | World: append items under Tools > <world> or its world's own top-level menu, shown only while its world is in front (3.6) | **new** | the same `commands_installed` / `commands_world` policy (one answer covers commands and menus) | app-wide menus are `ui:client` |
| `ui:focus` | World (its own panels) | yes | user trust: manifest + `focus_installed`; game trust: never (unchanged) | manifest + policy |
| `ui:workspace` | World (a workspace over its own world) | yes | ask | declared |
| `session:connect:<host>` | World | **new** | connect its own world to another address (Mudlet `connectToServer` with a different host): ask **every time**, never remembered; autologin never sent to a host other than the world's own | declared |
| `packages:install` | World | **new** | Mudlet `installPackage`, `installModule` from a script: the install prompt, as a user install into the library, activated in this world | declared |
| `worlds:read` | Client | **new** | never | the world list, each world's status, focus |
| `worlds:all` | Client | yes | never (today it could be asked and granted: fix) | act in every world |
| `worlds:connect` | Client | **new** | never | connect, disconnect, add, open other worlds |
| `ui:client` | Client | yes | never (fix as above) | menus, toolbar, status bar, panes outside a world |
| `ui:window` | Client | **new** | never | app-level OS windows (13 "Games vs extensions") |
| `keys:global` | Client | **new** | never | key bindings active in every world |
| `settings:client` | Client | **new** | never | read and write client settings other than security settings |
| `packages:manage` | Client | **new** | never | the package manager API: list the library, install, activate, deactivate |
| `ui:all` | Client | (13, not in perm) | never | find and change other packages' UI elements |
| `tf:eval` | Client | (user only today, `lang/js`) | never | declared; implies `process` (TF has `/sh`), so it is approved like `process` |
| `net:<host>` | Outside | yes | ask | declared or ask |
| `fs:read:<dir>`, `fs:write:<dir>` | Outside | yes | ask | declared or ask |
| `clipboard:write` | Outside | yes (06) | ask (game trust today) | declared |
| `clipboard:read` | Outside | **new** | ask (Mudlet `getClipboardText`) | declared |
| `notify` | Outside | yes | ask | declared |
| `speech:listen` | Outside | yes | ask; game trust never | declared |
| `speech:speak` | Outside | **new** | ask, or allowed by a setting `speech_packages` (9, D7) | declared |
| `events:global` | Outside | **new** | ask: send events to scripts in the user's other worlds (Mudlet `raiseGlobalEvent`); receiving them needs nothing | declared |
| `call:<pkg>/<name>` | Outside | yes (16 5.4) | ask | declared |
| `lua:reflect` | Outside | **new** (today the setting `lua_debug_reflection`) | per the setting (3.5) | per the setting |
| `process` | Outside | yes | never | declared, re-approved at every install |

### 3.3 World reach that still asks

A world package's own world is its sandbox, so nearly everything there is implicit. Four things in
the world still ask, because they spend the user's attention or their account rather than the
world's state: `gmcp:supports` (changing what the game sends), `ui:workspace` (taking the whole
screen), addon commands and world menus (`ui:commands`, `ui:menu`) under their per-scope policy, and `session:connect:<host>` (moving the
world to another server). `packages:install` asks because it adds code.

### 3.4 Mudlet's API, by reach

Mudlet's C++ groups (16 3.1) mapped:

| Mudlet group | Reach for a Mudlet package |
|---|---|
| Output and cursor, temp and permanent triggers/aliases/timers, item tree, events (`raiseEvent`), GMCP/MSDP/ATCP, windows and widgets, accessibility, SVG, links, popups, mapper, media, stopwatches, command line, history, `getConfig`/`setConfig` of script settings, profile name, `saveProfile`, logging | World, implicit |
| `tempKey` and permanent keys | World: active while its world is in front (Mudlet keys are per profile) |
| `addCommand` family | World, `commands_installed` or `commands_world`; a command with a menu path (`addCommand` surfaces `menu`) becomes a `ui:menu` item under Tools > <world> > <package>, the toolbar surface stays `ui:commands` |
| `addMenu`, `addMenuItem`-style helpers of popular packages, `tempButtonToolbar` menus | World: `ui:menu` items in its world's submenu (or the world's own top-level menu) |
| Files: `io`, `lfs`, `getMudletHomeDir`, `loadRawFile`, `downloadFile` targets | World inside `/profile` (the world's shared Mudlet area, 03 "Engine.Files") and the package's overlay; Outside (`fs:`) beyond |
| HTTP (`getHTTP` ... `downloadFile`) | World for the origin host (06: "media and downloads from its own origin"); Outside `net:<host>` for others |
| `connectToServer`, `reconnect`, `disconnect` | World; `session:connect:<host>` when the host differs |
| `raiseGlobalEvent` | Outside, `events:global` |
| `getClipboardText` / `setClipboardText` | Outside, `clipboard:read` / `clipboard:write`. Mudlet's `copy`/`paste` (its internal line clipboard) stay World |
| `showNotification`, `alert` with OS attention | Outside `notify` (window attention inside the client is World) |
| `tts*`, `stt.*` | Outside, `speech:speak`, `speech:listen` |
| `installPackage`, `uninstallPackage`, `installModule`, `getPackages`, `getModules`, `setModulePriority` | World: list and order its world's packages; `packages:install` for installs; uninstalling only deactivates in this world (the library is the user's) |
| `openUrl`, `openWebPage` | World: the Links setting's confirm (06 "Links") |
| `spawn`, `closeMudlet`, Discord, process and memory stats | Never (stubs, unchanged) |
| `os.execute`, `io.popen` | Never for world packages (06) |
| `debug.getupvalue` and the other gated reflection functions | Outside `lua:reflect` (3.5) |
| `getProfileStats`, `getMudletVersion`, `getOS`, display queries | World, implicit |

### 3.5 Mapping onto today's perm, without breaking it

- **Kinds stay.** `perm.WorldPkg` is now "a package running with world scope" (a Mudlet package, a
  game package, a world copy of an extension); `perm.Extension` is "a package running with global
  scope". The principal's kind comes from the **activation**, not the file format. `Principal.World`
  is the activation's world (world scope) or `""` (global; session-scoped grants are still keyed
  per world, as `keyFor` does today). `Principal.Pushed` stays the game-trust flag.
- **New: `perm.Reach(c) Reach`** (World, Client, Outside, Never) and in `Manager.Check`: a
  `WorldPkg` asking for a Client capability gets **Deny**, never Ask; `Grant` refuses to record one
  (as it already refuses `process`). Loaded grants (`Load`) that would give a world package Client
  reach are dropped with a log line. This closes today's gap where `worlds:all` or `ui:client` fell
  through to Ask for a world package.
- **Extensions**: unchanged: what the approved manifest lists is allowed (`SetManifest`), anything
  else asks; new: an undeclared **Client** capability is denied rather than asked (a global package
  must say up front that it reaches the client).
- **Per-scope policies** stay as they are: `commands_user|installed|world` (`CommandDecision`),
  `focus_user|installed` (`FocusDecision`), `ui_place` (`ui/wm` placement policy for game owners),
  `mudlet_push` (`PushPolicy`), the kill switch (`ScriptsOff`). Addon commands of a world package
  carry their world and are shown only while that world is in front (new in `wm.CommandSet`; today
  they are app-wide). `ui:menu` is decided by the same `commands_*` policy through a generalised
  `CommandDecision` (the capability becomes a parameter; `UICommands` and `UIMenu` share the scope
  settings and one remembered answer per package and world, so the user is asked once for "this
  package wants to add commands and menu items").
- **`lua_debug_reflection`** keeps its keys and values (`on`, `off`, global and per world) and gains
  `ask`: `off` denies every package, `on` allows every package of that world (today's behaviour),
  `ask` makes it the per-package grant `lua:reflect`, asked at the first gated call and remembered
  per world. The gated functions (lang/lua/mudlet `reflect.go`) learn the calling package from the
  running item's owner, which the Mudlet layer already tracks for items and scripts.
- **Grants keyed per world** stay (06: "Always allow in this world"). New prompt choice for user
  packages active in several worlds: "Allow in every world where it is active", stored with world
  `*` (9, D4).
- **Enforcement is structural first**: a world context's `MainPort` (24 2.4) carries only its own
  world's targets; a call naming another world (`send(text, "Other")`, `wpmu.session` of another
  world, a UI path outside its subtree) is refused at the port, before `perm` is asked. `perm` is
  the second line and the place prompts come from.

**Built (phase F, engine): scope at the port.** The owner's rule is enforced structurally: a
world-scoped package, Mudlet ones included, is strictly confined to its own world (no seeing,
listening to or sending to another world, and no way to ask); only a package the user made
client-wide and approved reaches other worlds, never one excluded from its activation.

- **Who is confined** (`mpkg.Confined(world, owner)`, also `Manager.Confined`): every package
  (`pkg:<id>`) running in a world context, because a world context runs only world activations; the
  user's own scripts never; nothing in the global (`user`) context. It is the `confined` hook of
  `lua.Worlds.SetContexts`: `wpmu.send`, `wpmu.echo` and `wpmu.tf` of a confined owner naming
  another world answer `nil, err` (`core.ErrOtherWorld`), from its scripts, handlers and Mudlet
  triggers alike, and `wpmu.tf` is refused to it outright (TF could `/send -w` anywhere; `tf:eval` is
  Client reach). Mudlet's own `send`, `sendGMCP` and the rest only ever name the package's world.
  JS needs no hook: no function of the realm API takes a world, and `wpmu.tf.eval` is the user's.
- **Principals from the activation** (`Manager.Principal(world, owner)`): a package in a world
  context is `perm.WorldPkg` with that world (Hash, Pushed from its activation); in the global
  context one the user made client-wide and approved, with a client-wide activation in force, is
  `perm.Extension` with World `""` (Hash: signer, else sha256); any other package stays a
  `WorldPkg` (so Client capabilities are denied, 3.5); anything else is `perm.User`. It replaces the
  clients' own `scriptPrincipal`/`commandPrincipal`/`speechPrincipal`.
- **Exclusions at the port** (`Manager.Excluded(owner, world)`, used as
  `core.ContextsOptions.Excluded`; `MainPort.CheckExcluded`, `core.ErrExcludedWorld`): a world
  excluded from a package's client-wide or every-world activation in force is refused to that
  package in every context: Lua targets naming it fail, Lua calls acting for it (events, triggers,
  timers) are not run, and a JS realm of the package in that world is refused every call, its load
  included. It reads a snapshot of `activations.json`, read again when the file changes, so it is
  safe from any context's goroutine. The world is matched as the script names it (the client's
  world name; a display name that differs is not recognised, see `ContextsOptions.SameWorld`).
- **World-tagged addon commands**: built in phase I (3.6, `wm.Command.World`, the world's set,
  `wm.Menus`); nothing was left for F in the engine.
- **Tests** (7.1 rows the port enforces): `pkg/scope_test.go`, `pkg/mpkg/reach_test.go`,
  `core` `TestMainPortExcluded`, `lang/lua/scope_test.go` (native), `lang/lua/mudlet/scope_test.go`
  (a Mudlet package's script and trigger), `lang/js/scope_test.go`.
- **What the clients call to turn it on** (wpmu `internal/client`, the GUI's `internal/engine`;
  nothing changes until they do): `cs, _ := core.NewContexts(loop, core.ContextsOptions{Excluded:
  pm.Excluded})` with their `*mpkg.Manager`; `luaWorlds.SetContexts(cs, mpkg.Confined)` and
  `jsRuntimes.SetContexts(cs)` before the first world runtime is made (earlier runtimes keep running
  without a context until closed); `pm.Principal(world, owner)` wherever they build a principal
  for a runtime owner; `pm.Rescope` behind the GUI's "Run client-wide" (after the 7.2 prompt) and
  "Run in worlds instead". Client-wide `.wpk` and Mudlet packages still have no runtime of their
  own (phase K); when they get one, it opens the global context, so they are unconfined and
  subject to exclusions by the same hooks.

### 3.6 World-scoped menus (owner, 2026-12-04)

A world package may add menu items. They exist only for its world: the menu bar shows them while
that world is the selected tab and hides them when another tab is selected.

- **Where.** The standard place is **Tools > <world name>**, a submenu that groups that world's
  package items **per package** (Tools > Achaea > GUIFlex > ...). A package may instead ask for a
  **top-level menu for its world** (`wpmu.ui.menu.add{top = "Achaea tools", ...}`), placed after
  the app's own menus (before Help), shown only while its world is in front; it is still
  append-only, and its title is prefixed with the world when the user turns on "label world menus"
  (default: the menu title is the package's, the hover text names package and world).
- **Append-only.** A package can add items, separators and submenus to **its own** part and can
  change or remove only items it added. It can never remove, rename, reorder, disable, check or
  rewrite the host app's menus, another package's items, or a global extension's items; there is no
  API that names them. Items are appended in the order the package adds them; packages within a
  world's submenu follow the world's package order (5.2).
- **Reach and policy.** `ui:menu` is World reach, decided by the per-scope addon-command policy:
  `commands_user` (allow), `commands_installed` (ask), `commands_world` (ask; game-delivered
  packages). One answer covers a package's commands and menu items in that world. While the user
  has not answered, the items exist but are hidden, as for commands. Denied, they are removed and
  the package is told so in the log.
- **Client extensions** keep app-wide menus (anywhere in the menu bar, always shown) under
  `ui:client`, also append-only toward the host app's and other packages' items.
- **Shortcuts.** A world menu item may carry a shortcut only if it does not shadow an app shortcut,
  a global extension's shortcut, another command's shortcut, or a TF `/bind` in effect; a clash is
  refused at `add` with the reason (the item is added without the shortcut). Shortcuts of world
  items work only while the world is in front.
- **Spoofing.** Every item shows its owner: in the GUI a package's items sit under a submenu with
  the package's title (no item of a world package appears directly in an app menu), and the item's
  tooltip and the status bar name "package <title> in world <name>"; a package cannot use the
  titles of the app's own menus (File, Edit, View, Window, Tools, Help, the World menu) for a
  top-level menu, nor titles reserved for the security UI ("Preferences", "Security",
  "Permissions", "Package Manager", "Install..."). The user can hide any package's items by
  right-click > Remove (as for commands), and `/command remove` covers menu items too.
- **Engine side.** `wm.CommandSet` (16 4.8) already holds commands with a menu path and surfaces;
  world menus are its `menu` surface with the owner's world recorded, plus the top-level request.
  Front ends draw Tools > <world> from the focused world's set. wpmu (no menu bar) lists them in the
  command palette under the world and package, and in `/commands`.
- **Built (phase I, engine).** `wm.Command` carries `World` (stamped by the world's set),
  `Top` and `Separator`; `wm.CommandSet.Append` checks reserved titles (`wm.ReservedMenuTitles`),
  a top menu owned by another package, and shortcuts (a clash, including a prefix of a key
  sequence, drops the shortcut with a notice); `Update`, `Remove` and `SetShortcut` check the owner;
  `AddAsked` is the shared ask flow. `wm.Menus` (one per client) holds the app-wide set and every
  world's (`Attach`), the world in front (`SetFocus`), the app's shortcuts (`SetAppShortcuts`),
  key bindings (`Bound`), the package order and "label world menus", and gives front ends
  `Model()` (app menus, Tools > <world> per package, the world's top menus, the toolbar),
  `Palette(q)`, `Shortcut(keys)` and `Run(world, id)`; its changed callback fires on every change
  and focus change. Bindings: `wpmu.ui.menu` in Lua (`lua.MenuHost`) and JS
  (`Options.MenuTarget`), Mudlet `addCommand` (the world's set). Mudlet's `removeCommand` and the
  setters keep Mudlet's shared model inside the world (3.1; Mudlet's specs rely on it), and a key
  another command of the world holds is refused outright as Mudlet does; append-only holds toward
  the app's and other worlds' items, which no Mudlet function names. Drawing them in the GUI and
  wpmu's palette belong to their repositories.

---

## 4. Runtime needs per package

16 2.5 to 2.9 define the needs, the resolver and the verified-equivalence defaults. This section
places them in the library model and the UI.

### 4.1 Where needs live

| Needs | Stored | Applies |
|---|---|---|
| the package's own (`manifest.json` `needs.lua`; for a Mudlet package the default: `abi` at the installed level, `any` per module) | the library copy | everywhere |
| the user's override ("Use Mudlet's Geyser for this package") | the **library entry** (`needs` in `library.json`; 16 put it in the world record, which no longer holds packages) | every world it is active in |
| a per-world override (rare: "isolate it in Achaea only") | the world's activation (`index.json`) | that world |
| `lua_force_mudlet` (16 2.7) | the world's settings | that world, all packages |

As built (16 P3, 2026-12-04; 16 2.6a): `pkg/mpkg/runtime.go` applies the three in this order (the
package's own, the library entry's, the world's); `lua_force_mudlet` comes in through
`Options.ForceMudlet`.

### 4.2 Per module, per world

The resolver runs per world over that world's **active** packages and the user's scripts, as 16
2.6 specifies; `runtime.lock.json` stays per world. For each module the package page shows what the
package accepts, what the world resolved and **why** (the compatibility table's reason, 16 2.9):
"ours, verified against Mudlet 5.1.2", "Mudlet's: ours is partial at 5.1.2", "Mudlet's: GUIFlex
in this world requires it". The resolution can differ between worlds, so the Runtime section has a
world selector.

Global Lua packages each run in their own context (24 1.1) and resolve alone, into
`<data>/packages/global/<id>/runtime.lock.json`; they may need cairn modules but not
`mudlet-compat/abi` (there is no profile in a global context): a global package declaring Mudlet
needs is refused at activation with that reason.

### 4.3 Conflicts across packages in one world

Activation is where conflicts surface: activating P in world W runs a **dry resolution** of W with
P added. If it resolves, the dialog shows the changes it causes to other packages' modules ("DB for
GUIFlex: ours to Mudlet's") and applies on confirm; if not, it offers 16's choices: (a) one
implementation for the world when all accept it, (b) run P isolated in its own Lua state, (c)
cancel. "Activate in every world" runs the dry resolution in each world and lists the worlds where
it conflicts, activating only where it resolves unless the user picks a resolution per world.
Deactivating never conflicts but may relax a choice; the dialog says so.

As built (16 P3; 16 2.6a): the dry resolution is `Manager.DryActivate(world, id)` and, for an
override, `Manager.DryNeeds(world, id, override, oneWorld)`, returning `resolve.Dry` (joins or not,
conflicts, offers `isolate`/`cancel`, changes to the others' modules); nothing is applied. A world
whose packages conflict anyway (an override set without the dialog, an upgrade) resolves first come:
the package later in load order waits with the reason (`ActivationState`), the others run. Phase G
puts the dry run in the dialogs.

### 4.4 Auto-require and the require path (owner, 2026-12-04)

16 designs the world's runtime manifest as an **auto-require list plus a require search path**
(2.2: `package.path` is the include path, load order is link order; 2.6: the chosen
implementation's folder first on the path). Doc 25 makes that per package and gives it a manifest
field:

```json
"autorequire": [
  "mudlet-compat/abi",          // a library module (16 2.5 names)
  "cairn", "cairn.ui",          // our standard library
  "mudlet:Geyser",              // Mudlet's real module (the mudlet-lua library)
  "lib/util.lua",               // the package's own file
  "widgets/"                    // the package's own directory: its .lua files in name order
],
"require_path": ["./", "lib/", "cairn", "mudlet-lua"]
```

- **`autorequire`** is an ordered list of what must be loaded **before the package's own entry
  code**: library modules (by the names of 16 2.5; a module's implementation is still chosen by
  `needs` and the resolver, so `Geyser` here means "whichever Geyser this world resolved", and
  `mudlet:Geyser` insists on Mudlet's, which is a `needs` constraint as well), and the package's own
  files or directories (relative paths, inside its folder). It is the per-package form of Mudlet's
  behaviour that a package's script items run when it loads.
- **`require_path`** is where the package's own `require "x"` looks: **its own folder first**
  (`./` and any subfolders it lists), then the libraries it declares (`needs` and `autorequire`
  entries; named, not paths). Nothing else: no absolute paths, no `..`, no other package's folder,
  no `/profile` of another world. Reaching outside the package's folder is allowed **only
  read-only, into installed libraries it declares** (the `mudlet-lua` library folder, filtered to
  the chosen files as 16 2.6 says; cairn; `mudlet-compat`). The vfs enforces it; a `require` that
  finds nothing reports the path it searched.
- **Defaults.** A `.wpk` Lua package with no `autorequire` gets `["cairn"]` when it needs cairn, or
  nothing; a Mudlet package gets the defaults below.

**The world's merged load order.** The world has one shared Lua state (16 2.6), so its resolver
merges every active package's `autorequire` into **one load order**: `mudlet-compat/abi`; the
library modules, once each, from their chosen implementation, in 16 2.6's order (Mudlet's
`LuaGlobal.lua` order; an all-Mudlet world runs Mudlet's own `LuaGlobal.lua`); then per package,
**dependencies first, then the world order** (5.2), each package's own `autorequire` files then its
entry code; then the user's scripts. A module already loaded is not loaded again (like `require`).
`runtime.lock.json` records the merged list (`load`, 16 2.6) and, per package, its own list and
where each item resolved. **Conflicts** are found by the activation's dry run (4.3): a module two
packages want from different implementations (`mudlet:Geyser` against `wpmu:Geyser`), an
`autorequire` naming a library that is not installed (the download is offered, R6), a file that
does not exist in the package, or a cycle through dependencies. An isolated package (16 2.6 (b))
resolves its list in its own state.

**Directories (owner, 2026-12-04, D12).** An `autorequire` entry is a file or a directory of the
package (never inside a library: library modules are named, not walked). A directory is loaded by
the **autoloader**:

- **Order.** In each directory: `init.lua` first if present, then the `.lua` files in byte order of
  their names (so `01-core.lua`, `02-ui.lua` order as written), then subdirectories in byte order,
  depth-first. `dir/` loads one level; `dir/**` recurses. Hidden files, `*_spec.lua`, `*_test.lua`
  and files listed in an optional `.wpmuignore` in the directory are skipped.
- **Indexed once, not walked per load.** The walk happens when the package is installed or updated
  (and for a linked package, when its files change): the result, with each file's hash, is stored
  in the library entry, and the world's `runtime.lock.json` records the expanded list. Loading reads
  that list; it never lists directories at run time. A file added later in the overlay (1.4) is not
  autoloaded (the library copy is the source), matching Mudlet, where a package's script items are
  fixed at install.
- **Compiled once per machine.** Each file is compiled from source by our own compiler the first
  time any world loads it, and the compiled form is cached in memory keyed by the file's hash, so
  ten worlds running one package compile it once. Nothing compiled is ever read from disk or the
  network (06: source only).
- **Mudlet compatible.** Each loaded file runs as a Mudlet script item would: a chunk named
  `@<package>/<path>` (so errors and the debugger show the file), with the package's `require_path`
  and Mudlet's own `package.path` additions (`getMudletHomeDir().."/?.lua"`,
  `getMudletHomeDir().."/?/init.lua"`), so a Mudlet package that `require`s or `dofile`s its own
  files from its folder finds them, and so does one we synthesised (below). A `require` of a file the
  autoloader already ran returns its result instead of running it twice (`package.loaded` is filled
  with the module name derived from the path, `widgets/gauge.lua` -> `widgets.gauge`).
- **Lazy option.** `"lazy": ["widgets/"]` in the manifest indexes a directory for `require` without
  running it at load; useful for large libraries a package ships.

**Mudlet `.mpackage` contents.** A Mudlet package has no manifest; pkg/mpkg synthesises the list on
install: its **script items**, in the order of the package's item tree (Mudlet runs a package's
scripts top to bottom when it loads), become the package's own `autorequire` entries (as item
references, `items:<path>`, not files); the **Mudlet library's own autorun** (`LuaGlobal.lua` and
what it loads) is the library part, chosen module by module by `needs` (the default `any`, 16 2.5);
files the package ships beside its XML (`Resources/`, Lua files it `dofile`s from
`getMudletHomeDir()`) stay reachable through `/profile/<name>/` (1.4) as Mudlet expects, not
through `require_path`. Triggers, aliases, timers and keys are registered, not run, so they are not
in the list.

**JS packages.** The same field drives ES modules: `autorequire` lists modules imported for their
effect before the entry module (`"cairn"`, `"cairn.ui"`, the package's own `"lib/setup.js"`), and
`require_path` is the import resolution: a bare specifier (`import {Gauge} from "cairn.ui"`)
resolves to a declared library, a relative one (`./lib/x.js`) inside the package folder; nothing
else resolves. JS realms of one world share UI objects, not module instances (16 2.15), so JS lists
are resolved per realm and conflicts are only "library not installed" and "file missing".

**Where it shows.** The Runtime tab (5.1) lists the package's `autorequire` items with what each
resolved to in the selected world (module and implementation, or file), the merged position in the
world's load order, and the `require_path`; `/package info` and `/package needs <pkg>` print the
same (6.1).

### 4.5 Libraries on demand (owner, 2026-12-04; implemented)

Script libraries (R6: never in a binary, verified by registry signature and sha256, installed only
with consent; 11 "Libraries") are split in two by `pkg.Need.OnDemand`:

| Library | Kind | Asked for |
|---|---|---|
| `cairn-tf` | start | the first start (wpmu before its screen, the Client's Libraries dialog) |
| `tf-lib` | start | at start, by cairn-tf (`lib_missing()`, `/lib offer missing`) |
| `cmcp-0.2` | installed as a package (owner, 2026-12-04) | never offered by a game's offer: CMCP 0.2 is a package the user installs (Package Manager, `/package install cmcp-0.2`, or the registry), activated per world or by an auto-add rule (1.1a). **Until it is installed and active for a world, the client does not negotiate CMCP 0.2 with that world**: it does not advertise it and the game sees a plain client (both clients; wpmu's built-in Go screens are its presentation once the package is active). Installing it installs its dependencies; from the next connection (or a re-negotiation where the protocol allows) the world negotiates CMCP 0.2 |
| `wpmu-ui` | retired | it was the `wpmu.ui` class library; those classes are cairn's now (compiled into both clients, nothing to install), and no library of that name is offered |
| `mudlet-lua` | on demand | when a Mudlet package is installed and chooses it (below), or a world whose packages need it loads without it |

**CMCP 0.2 as a package, as built** (pkg/mpkg `cmcppkg.go`). cmcp-0.2's activation is its
every-world activation in `activations.json` (the "all worlds" rule, with excluded and included
worlds); unlike the other extensions it is **off until the user activates it** (`ActivatedByUser`:
no record means off). `CmcpActive(data, world, installed)` is the clients' gate: they hold
"Cobra 2" in Core.Supports, make the CMCP core and draw screens (the extension, or wpmu's built-in
Go screens) only when it is true; switching it on for a connected world sends Core.Supports.Add
(CMCP 0.2 3.1 allows a late declaration), off sends Core.Supports.Remove. `/package install
cmcp-0.2` installs it through the client's library store (asking with version, size and licence,
even after an earlier "not now"), then the libraries its `extension.json` lists in `needs.libs`,
then activates it in the world it was typed in (`-g`: every world; `-n`: install only);
`/package -e|-d cmcp-0.2` and `/package autoadd cmcp-0.2 all|off` switch it. **Migration**
(`MigrateCmcpPackage`, once per data folder, at the client's start): when cmcp-0.2 is installed
and has no activation (it ran by default), an "all worlds" activation is written; worlds switched
off stay excluded; without it installed nothing is written. **The hint**: a world whose game type
is CobraMUSH (`GameMayOfferCmcp`; a game never reveals CMCP to a client that has not declared it)
and that does not have cmcp-0.2 active gets one line, once per world (`HintOnce`,
`packages/hints.json`, shared by both clients): `CmcpHint`.

**Start.** lang/tf/boot offers start needs only: `lib_missing()` and `/lib offer missing` leave
on-demand libraries out, so cairn-tf's unchanged entry point asks about tf-lib alone. `/lib list`
still lists every library (an on-demand one that is missing shows "offered when first needed"),
the daily update check covers the installed ones, and `/lib install <id>` installs any. The old
first-run "not now" file (`libs.declined`) migrates as a decline of the start needs only.

**On demand.** A feature asks `boot.Offer(id, why, done)`: usable already, `ok`; declined in the
ledger, `declined` (named once per session with `/lib install <id>`); otherwise one question,
"<why> Download <id> now?", with the version, size, licence and source, shared by concurrent asks.
Yes installs (`boot.Fetch`: verified, recorded in `libs.lock` and the ledger, `Host.Installed`), no
records the decline in the shared ledger. Offline: `offline`, asked again the next time it is needed.

**Mudlet packages: which Lua library (16 2.5, 2.6, 4.1 above).** Installing a Mudlet package
(`.mpackage`, `.zip`, `.xml`, Mudlet's repository, a game's offer once accepted) asks, after the
install consent, which library it runs on (pkg/mpkg `lualib.go`, `Consent.Question` =
`lua-library`):

> The package "X" was written for Mudlet. Which Lua library should it run on?
> Mudlet's library: Use Mudlet's own Lua library (download mudlet-lua 5.1.2, 289 KiB, GPL-2.0;
> recommended for Mudlet packages).
> WaypointMU's own: Use WaypointMU's own libraries (cairn and mudlet-compat). It cannot run this
> package yet: 13 of Mudlet's 13 library modules (...) are not yet verified against Mudlet 5.1.2,
> so the package stays installed but does not run until you switch it to Mudlet's library
> (/package needs X mudlet).

The honesty line comes from the compatibility table (16 2.9; `mpkg.VerifiedModules`, empty until
16 P4/P5/P9 mark modules ✅). The answer is stored as the package's needs in its **library entry**
(`{"mode":"mudlet"}` or `{"mode":"wpmu"}`, the `mode` of phase D's `NeedsOverride`, which now
takes `wpmu` as well), so it holds in every world and across upgrades; a world override
(`index.json`) still wins, and `/package needs <pkg> mudlet|wpmu` changes it later. Choosing
Mudlet's library is the consent to download it (the question names it, its size and licence), so
it is fetched then. A second Mudlet package in a world whose others run on Mudlet's library joins
them without a question (one shared Lua state). The resolver (16 P3, built; 16 2.6a) chooses per module
inside a Mudlet-mode state; `LuaLibrary(world)` still decides whether the world's state is Mudlet
mode at all: Mudlet's when any Mudlet package runs on it (chosen,
or undecided, the default while nothing of ours is verified), native when every one chose ours;
`WantsMudlet` follows it. `EnsureLua(world)` offers mudlet-lua (boot.Offer) when the world needs it
and it is missing: the client calls it where it used to say "mudlet-lua is not installed".

**Without a person** (wpmu `--headless`, no terminal; `boot.Config.Interactive` false): nothing is
asked and nothing on demand is downloaded. Start needs keep the existing policy (headless wpmu
refuses to start without tf-lib and names `wpmu --fetch-libs --yes`; `/lib offer` reports
"skipped"). `boot.Offer` answers `deferred` and names the library once per session with the
command that installs it; the feature falls back. A Mudlet package installed with no one to ask
(no display asked for it, no asker) records the recommendation, Mudlet's library, without
downloading it. On a relay the questions are the relay's own (5.3: its packages are managed there).

---

## 5. UI

### 5.1 The Package Manager (app-wide)

Today the GUI's Package Manager is per world (`Package Manager · Achaea`) and lists that world's
records. It becomes **app-wide**, opened from the menu, from a world's Packages section (with that
world preselected as a filter) or by `/package` in the GUI.

```
+- Package Manager -------------------------------------------------------------------------+
| [Search packages...]   Show: (All) Client-wide  World: [Achaea v]  Updates(2)  Problems(1)  |
|------------------------------------------------------------------------------------------|
| Name                Version  Scope    Active in                    State                  |
|> GUIFlex            3.1      world    Achaea                       running                |
|  generic-map        1.2.0    world    Achaea, Nexus                running   update 1.3.0 |
|  notes-ext          0.4.1    CLIENT   client-wide (not Nexus)      running                |
|  cmcp-0.2  [built-in] 0.2.7  world    every world (not Dune)       running                |
|  nexus-ui  [game]   2.1.0    world    Nexus (delivered by it)      running                |
|  old-chat           0.9      world    -                            installed, not active  |
|  strict-ui          1.0      world    Achaea                       failed: init.lua:12    |
|------------------------------------------------------------------------------------------|
| [Install from file...] [Install from URL...] [Registry...] [Mudlet repository...] [Link...] |
+------------------------------------------------------------------------------------------+
```

Selecting a package opens its **details page** (same window, back arrow; sections as tabs on wide
windows, stacked on narrow ones and in screen-reader mode):

```
+- Package Manager > generic-map ----------------------------------------------------------+
| < Back   generic-map 1.2.0   "A mapper for any MUD"   by mapfolk   signed (registry)      |
|  [Overview] [Activation] [Runtime] [Permissions] [Settings] [Files]                       |
|------------------------------------------------------------------------------------------|
| ACTIVATION                                                                                |
|  Scope: World  (one jailed copy per world)        [Run client-wide...] (not offered:     |
|                                                   its manifest lists world only)          |
|  [ ] Every world, including new ones                                                     |
|  Worlds:   [x] Achaea     running     position 2 of 3   [Move up] [Move down]            |
|            [x] Nexus      running     position 1 of 2                                    |
|            [ ] Dune       -                                                              |
|            [ ] Discworld  -                                                              |
|  [Suspend everywhere]                                                                     |
|------------------------------------------------------------------------------------------|
| RUNTIME  in world [Achaea v]                                                              |
|  Module             accepts        resolved here    why                                  |
|  mudlet-compat/abi  >=5.1          5.1.2-1          highest installed in range           |
|  Geyser             any            ours 1.0.0       verified against Mudlet 5.1.2        |
|  DB                 any            Mudlet's 5.1.2   ours is partial at 5.1.2             |
|  GUIUtils           mudlet|wpmu    Mudlet's 5.1.2   GUIFlex in this world needs Mudlet's |
|  [Use Mudlet's library for this package] [Override a module...] [Run isolated]            |
|  [Reset to the package's own needs]                                                       |
|  Auto-require (loads before its code)        resolved here              load position    |
|   1 cairn                                    cairn 1.0.0 (library)      3 of 41          |
|   2 Geyser                                   ours 1.0.0                 9 of 41          |
|   3 lib/util.lua                             own file                   27 of 41         |
|  Require path: ./  lib/  cairn (read-only)  mudlet-lua[DB.lua] (read-only)               |
|------------------------------------------------------------------------------------------|
| PERMISSIONS                                                                               |
|  Has in every world it runs in: its world's session, triggers, GMCP, panels, storage      |
|  Granted:  net:tiles.mapfolk.example   Achaea   since 2026-12-01   [Revoke]              |
|            notify                      Nexus    since 2026-12-03   [Revoke]              |
|  Denied this session: clipboard:read (Achaea)                       [Forget]              |
|  May never have: other worlds, client menus, settings, running programs                   |
|------------------------------------------------------------------------------------------|
| SETTINGS  for [Achaea v]   (from its manifest)                                            |
|  Room size         [ 3 ]   Show exits   [x]        [Reset to defaults]                    |
|------------------------------------------------------------------------------------------|
| OVERVIEW  From: WaypointMU registry  Installed 2026-11-30  sha256 9f2c...  Signer key ... |
|           Update: 1.3.0 available (needs nothing new) [Update] [Pin 1.2.0] [Roll back]    |
| FILES     Library: ~/.wpmu/packages/library/generic-map/1.2.0  (412 KB) [Open folder]     |
|           Achaea data: 38 KB [Open] [Reset]   Nexus data: 2 KB [Open] [Reset]             |
|  [Uninstall...]  (deactivates it in Achaea and Nexus first; their data is kept unless     |
|                   you tick "also delete its data in every world")                         |
+------------------------------------------------------------------------------------------+
```

For a **global** package the Activation section shows one switch ("Run client-wide") and an
"Except in these worlds" list, the Permissions section lists its **client-level** capabilities
first, under the heading "This extension can act on your whole client", with the date approved.

**Package settings.** A `.wpk` manifest gains an optional `settings` list
(`{key, type: bool|int|string|choice, default, label, help, choices, perWorld}`); values are stored
per world (world packages) or globally, readable by the package (`wpmu.pkg.settings()`), writable by
the user from this page or `/package settings`. A Mudlet package has no schema: the section says
"This package keeps its settings itself" and links its Files.

As built (phase H):

- **Schema** (`pkg.SettingSpec`, `pkg/settings.go`): `{key, type, default, label, help, choices, min,
  max, secret, perWorld}`; types `bool`, `int`, `number`, `string`, `choice` (alias `enum`) and
  `colour` (alias `color`, stored `#rrggbb`). Keys start with a letter (letters, digits, `_ . -`, at
  most 64, unique in any case); at most 64 settings, 100 choices each; `min`/`max` only on numbers;
  a missing default is the type's zero (the first choice; the nearest bound when 0 is out of range).
  The `.wpk` manifest carries it as `settings`; it is checked at install (`commitWPK`, both the
  activating and the `-n` path) and a package whose schema fails is refused before anything is
  written. The checked schema is kept on the library version (`LibVersion.settings`); an extension
  whose version has none is read from its `extension.json` `settings`. `perWorld` matters to a
  client-wide package only. `choices`/`perWorld` follow this section's spelling; `type: choice`
  replaces the earlier `choice` list name.
- **Storage** (`pkg/mpkg/settings.go`): only values that were set, beside the per-world data and
  never in the library copy: `<data>/packages/<world>/data/<id>.settings.json` for a world package
  (and a client-wide package's `perWorld` settings), `<data>/packages/global/<id>.settings.json` for a
  client-wide package's own; mode 0600. A stored value a newer schema refuses reads as the default
  and is kept. Uninstalling here removes the world's file with its data; `everywhere` removes every
  world's and the global file unless `-k`.
- **Engine API**: `Manager.Settings(world, id)` is the Settings section's data (`SettingsView`:
  id, kind, scope, fields with schema, value in force, `isSet`, where it is kept; a Mudlet package
  gets `note` "This package keeps its settings itself (its files)." and no fields); secrets are
  masked there (no value, no default). `SetSetting` (a script's or JSON value), `SetSettingText` (as
  typed), `ResetSettings`, `SettingValues` (secrets included: the package's own read) and
  `OnSettingChange`. `Manager.PackageSettings(world, "pkg:<id>")` is the handle the bindings take.
- **Scripts**: `wpmu.pkg.settings()` (all values), `.get(key)`, `.set(key, value)` (checked against
  the schema), `.reset([key])`, `.schema()`, `.on(fn(key, value))` / `.off(id)` in Lua
  (`lang/lua/pkgsettings.go`; the host or an extension implements `PkgSettingsHost`, and the Mudlet
  layer does when its `Options.Packages` is the Manager) and JS (`lang/js/api_pkgsettings.go`,
  `Options.PkgSettings`; core.APIVersion 15). The package is the script's own environment
  (`pkg:<id>`) or, in Mudlet mode's shared environment, the running call's owner. Change handlers
  run after the change on the loop (never inside it), for the user's changes and the package's own,
  and stop when the package unloads. A secret is the package's to read.
- **Mudlet packages** get no settings: no sidecar schema is defined (the section's note stands).
- `/package settings` and ext.head's `settings` read: see 6.1 and 5.3.

### 5.2 The World manager's Packages section

The World manager's editor (today: Name, Group, Host, Port, ... Notes) gains a **Packages** section
below Connection:

```
+- World manager > Achaea ------------------------------------------------------------------+
| ...  Host [achaea.com]  Port [23]  ...                                                     |
| PACKAGES IN THIS WORLD                                    Mudlet mode: on (needed by 2)    |
|   #  Package        Version  Kind     State         Runtime                               |
|   1  GUIFlex        3.1      Mudlet   running       Geyser: Mudlet's                [^][v]  |
|   2  generic-map    1.2.0    JS       running                                       [^][v]  |
|   3  strict-ui      1.0      Mudlet   failed        isolated                        [^][v]  |
|      [Deactivate] [Details...]                                                            |
|   Every world:  cmcp-0.2 0.2.7  running          [Exclude this world]                     |
|   Client-wide extensions acting here:  notes-ext 0.4.1   [Exclude this world]              |
|   [Add a package...]  (from your library, or install a new one into this world)          |
+------------------------------------------------------------------------------------------+
```

- Order is drag or the arrow buttons (keyboard: select, Alt+Up/Down); it is the world's tie-break
  order after dependencies (16 2.6). Changing it reloads the world's scripts after a confirm.
- "Add a package..." lists library entries not active here (with their scope; global ones are not
  offered here, they are in the extension row) and the install buttons; picking one runs the dry
  resolution (4.3) and the world's prompts.
- The section is also what the world's tab menu "Packages..." opens.

### 5.3 Attached worlds (relay) (owner, 2026-12-04: rendering client hosts packages)

**Packages and scripts of a world always run in the rendering client**, the GUI or wpmu the user
is looking at, including a world attached from a relay (`@host/world`, 05). The relay holds the
game connection and its scrollback; it does not run the user's packages for that world. This
replaces the earlier rule (GUI commit d092c8b, "packages of an attached world are its host's",
which stretched R7, a rule about the CMCP protocol core, to packages), which the owner rejected: installing GUIFlex for a relayed world must install it on
this computer, not on the relay.

- **The attached world gets a local runtime.** The rendering client keeps, per attached world, a
  local script context (Lua state in the world's dialect, JS realm, packages, triggers, aliases,
  timers, keys, GMCP/MSDP tables) fed by the relay's stream: game lines, prompts, GMCP/MSDP/CMCP
  arrive over the link and run through local triggers exactly as for a direct connection; `send`,
  `sendGMCP` and typed commands go to the relay as the world's input. Gags, substitutions and
  echoes are local display effects (the relay's scrollback keeps the raw game text).
- **Packages install here.** The Package Manager, the Mudlet repository browser, Install from
  file/URL, drops and `/package` typed in an attached world act on this computer's library and
  this computer's activation for that world (the world's key is its relay identity, `host:port
  @relay`, so it is distinct from a direct connection to the same game unless the user links them).
  Dialogs say "Installs on this computer for world <name>".
- **Several displays.** Each rendering client attached to one relayed world runs its own packages.
  Automatic sends from two displays can double up (two auto-healers); automatic sends (from triggers,
  timers, events: not from what the user typed) go out only from the session's **primary head**
  (05 "Focus for scripts", the NAWS head) or the holder of a takeover lock (05 "Takeover"); on other
  displays they are dropped with a once-per-session notice naming the primary display. Display-only work (gauges, maps, windows) runs on
  every display.
- **A game's GMCP+ packages are offered to each rendering client** (owner, 2026-12-07), which
  asks and installs for itself; the relay only passes the session on (05 "GMCP+ through a relay").
- **Relay packages are managed on the relay, never from a rendering client** (owner,
  2026-12-04). A package that should run on the relay (unattended work: logging, auto-responders
  while no display is attached) is installed and managed **on the relay itself**: its own terminal,
  `wpmu` commands run there, or its own config. A rendering client never installs, activates,
  removes or configures packages on a relay, whatever its link role. Over ext.head a display may
  only **read** what the relay runs for a world (`pkg.req library` / `list`, shown read-only as
  "Runs on <relay>: manage it there"); every mutating `pkg.req` operation is refused with that
  message.
  As built (phase H): `pkg.req settings` (Name; Session for a world, or `global`) answers `settings`,
  the same `SettingsView` the Settings section draws: schema and values in force, secrets masked
  (neither value nor default sent), so a secret never leaves the relay; a Mudlet package answers its
  note. Setting a value over ext.head is not an operation.
- **No pushing code to a relay.** Shipping script code from a display to run on the relay (a
  `wpmu.relay.code(...)` closure or similar) is **not provided**: it would make every display link
  a remote-code-execution channel into the machine holding all sessions. If unattended relay logic
  is ever needed beyond packages installed on the relay, it is designed separately (signed, installed
  by the relay's own owner, reviewed against 06), not as a link feature.
- **Migration.** Packages earlier builds installed on a relay for an attached world are listed
  read-only under that relay ("Runs on <relay>"), with **Install on this computer** (installs a
  local copy from its source: Mudlet repository, URL, registry) and a note that removing it from the
  relay is done on the relay. The earlier "Move to host" action is removed.

### 5.4 World menus

```
 File  Edit  View  World  Tools  Window  Help              [ Achaea | Nexus | Dune ]   <- Achaea in front
               +--------------------------+
               | Command palette...  ^K   |
               | Package Manager...       |   (the app's own items: untouchable)
               | ------------------------ |
               | Achaea                 > +--------------------------+
               +--------------------------| GUIFlex                > +-------------------+
                                          | generic-map            > | Show map     ^M   |
                                          +--------------------------| Find room...      |
                                                                     | ----------------- |
                                                                     | Map settings...   |
                                                                     +-------------------+
   hover: "generic-map (package) in world Achaea"
```

With Nexus in front, Tools shows "Nexus >" with Nexus's packages instead; a world with no package
items shows no submenu. A world package's optional top-level menu appears between Tools and
Window while its world is in front. Preferences > Scripting > Addon commands gains "label world
menus with the world name" and lists menu items beside commands, each with Remove.

---

## 6. Commands

### 6.1 `/package`, the same in wpmu and the GUI's input line (built, phase D)

Always on this computer's library, attached worlds included (5.3); a relay's own packages are
managed on the relay, and `-r` is refused with a pointer there.

```
/package [list] [-g | -w <world> | -l]          list: client-wide, one world (default: current), or the
                                                 whole library (also with no world in front)
/package -w <world> -e <pkg>                     activate in a world (current world when -w is left out)
/package -w <world> -d <pkg>                     deactivate in a world (its data there is kept)
/package -g -e <pkg>   /   /package -g -d <pkg>  activate / deactivate client-wide (global packages)
/package -g -x <world> <pkg>   /  -g -i <world>  exclude a world from (include it in) a client-wide
                                                 activation; without -g, from the package's auto-add rule
/package autoadd <pkg> [off|all|<type>[,<type>...]] [-x <world> | -i <world>]
                                                 the auto-add rule (D2, 1.1a; no -a: every world is a rule)
/package install <name|file|url> [-w <world> | -g | -n]
                                                 install into the library, then activate: in the
                                                 current world for a world package, client-wide for a
                                                 global one; -n installs without activating
/package link <folder|file> [-w <world> | -g]    a linked library entry, activated likewise
/package order [-w <world>] <pkg> <n|first|last|before <p>|after <p>>
/package info <pkg> [-w <world>]                 scope, activations, runtime (its auto-require list and
                                                 where each item resolves, its require path), grants,
                                                 menus and commands, settings, files
/package update [<pkg>]   /   pin <pkg> [<version>|off]   /   rollback <pkg>
/package suspend <pkg>    /   resume <pkg>       off everywhere, keeping activations
/package uninstall <pkg> [-k] [here|everywhere] here: out of this world; everywhere: every world and
                                                 the library (-k keeps each world's data); neither,
                                                 while other worlds run it: asks (D8)
/package scope <pkg> global|world                change scope where the manifest allows (7.2 prompt)
/package needs <pkg> [-w <world>] [<module>=<impl> | mudlet | isolate | reset]
                                                 without an argument: its needs, auto-require list and
                                                 merged load position in the world
/package grants [<pkg>] [-w <world>]   /   grant|revoke <pkg> [-w <world>] <capability>
/package settings <pkg> [-w <world> | -g] [<key> [<value>] | <key>=<value> ... | reset [<key> ...]]
/package yes | no | here | everywhere            answer the question waiting in this world
```

As built (phase D): `-e` of a library package not yet in the world shows the install prompt's
warning for a Mudlet package and, for a package another world's game delivered, the adoption notice
(D3) before adding it; `-g -e` asks the client-level prompt (7.2) once per package; `autoadd` lists
the worlds it adds to now and asks once; `settings` was a stub until phase H; `needs` stores the override (`{"mode": "mudlet"|"isolate", "lua": {module: impl}}`) for
the resolver of phase G; `rollback` needs the earlier version still in the library and pins there.

As built (phase H): `/package settings <pkg>` lists each declared setting with its value in force
(`(default)` when none is stored), type, range or choices and label; `<key>` shows one value; `<key>
<value>` or `<key>=<value> ...` sets (checked against the schema; the first refusal stops the
rest); `reset [<key> ...]` puts values back to their defaults (a setting called `reset` is set with
`reset=<value>`). A world package's values are the world's (`-w`, else the world typed in; none
asks "which world?"); a client-wide package's are the client's, `-g` showing only those. A secret
is listed and read as "(secret: set, not shown)" or "(secret: not set)", and setting one does not
echo it (what was typed may still be in the input history). A Mudlet package answers that it keeps
its settings itself; one with no schema, that it declares none. `/package info` lists the keys.

Compatibility: today's `/package enable <name>` and `disable <name>` keep working and mean
`-w <current> -e` and `-d`; `/package uninstall <name>` typed in a world where other worlds also
run the package asks "deactivate here only, or uninstall everywhere?". `/extensions on|off <id>
[-g]` becomes an alias of `/package -g -e|-d` and `-x` (with a one-line notice), `/extensions dev`
of `/package link`. 06's `/pkg` spelling stays an alias of `/package`.

### 6.2 API equivalents

| Operation | TF | Lua (native and Mudlet layer) | JS | Needs |
|---|---|---|---|---|
| list own world's packages | `/package list` (TF is the user) | `wpmu.packages.list()`; Mudlet `getPackages()`, `getModules()` | `wpmu.packages.list()` | World (own world), implicit |
| own package's info and settings | - | `wpmu.pkg.info()`, `wpmu.pkg.settings()` | `wpmu.pkg.info()` (exists), `wpmu.pkg.settings()` | implicit |
| install into own world | `/package install` | Mudlet `installPackage(url)`, `installModule(path)`; `wpmu.packages.install(src)` | `wpmu.packages.install(src)` | `packages:install` (prompt) |
| reorder own world | `/package order` | Mudlet `setModulePriority`; `wpmu.packages.order(id, n)` | same | World, implicit (its own world's order) |
| deactivate in own world | `/package -d` | Mudlet `uninstallPackage(name)` (deactivates here only); `wpmu.packages.deactivate(id)` | same | World, implicit |
| library, other worlds, global activations | `/package -l`, `-g`, `-w` | `wpmu.packages.library()`, `.activate(id, {world=..., global=true})` | same | `packages:manage` (global packages only) |
| add a world menu item | (TF is the user: `/command add -m "Tools/..."`) | `wpmu.ui.menu.add{path = "Find room", fn = f, shortcut = "Ctrl+Shift+F", top = nil}`; Mudlet `addCommand` with a menu surface and package menu helpers map onto it | `wpmu.ui.menu.add({path, onClick, shortcut, top})`, `.remove(id)`, `.update(id, {...})` (its own items only) | `ui:menu`, `commands_*` policy |
| grants | `/package grants` | `wpmu.perm.has(cap)`, `wpmu.perm.request(cap)` (own) | same (exist) | own grants only; others' never |

TF commands typed or run by the user's TF are the user's (TF has no package principal); a TF
package is global with full power (7.5). The GUI calls the engine's methods
(`packages`, `packageAction`, `packageInstall`, `packageLink` today) with the new operations
mirroring the subcommands.

---

## 7. Security review

### 7.1 A world package that tries to act client-wide

| Attempt | Stopped by |
|---|---|
| a world package's manifest declares `worlds:all`, `ui:client` or another Client capability | **install**: refused with "a world package cannot reach the whole client; ask its author for an extension"; for registry packages also refused by the registry's CI (11) |
| `wpmu.perm.request("worlds:all")` at runtime | `perm.Check`: Deny without a prompt (3.5); logged once |
| `send(text, "OtherWorld")`, `wpmu.session` or `wpmu.gmcp` naming another world, a UI path outside its world's subtree | the world context's `MainPort` (24 2.4) refuses before perm is asked |
| `raiseGlobalEvent` | `events:global` asked; without it the event stays in its world; a granted one delivers data only, the receivers run with their own principals (16 5.4) |
| registering a global key, a menubar entry, an OS window | Client capabilities: denied; Mudlet keys are world keys by construction |
| addon commands | tagged with the world; shown only while the world is in front; per-scope policy as today |
| menus: removing, renaming or reordering the app's or another package's items; putting an item straight into File or Help | no API names anything it did not add; items go only under Tools > <world> > <package> or its world's own top-level menu (3.6) |
| menus: spoofing ("Install update...", "Security...", a top-level "File") | items always sit under the package's titled submenu and name package and world on hover; reserved titles refused (3.6) |
| menus: a shortcut that shadows an app or other shortcut | refused at `add`; world shortcuts act only while the world is in front |
| reading the world list, other worlds' scrollback, connecting other worlds | no API reaches them from a world context |
| calling a global extension's export that does client-wide things | `call:<pkg>/<name>` asked; the extension runs with its own principal and must itself be written not to act for callers it does not trust (no privilege borrowing, 16 5.4); the export's visibility `public` is required |
| editing its own manifest or library files to widen scope | the library is read-only to scripts and verified at load; a changed hash marks the entry broken |
| `wpmu.tf.eval` | Client (`tf:eval`), never for world packages (today it is already user-only) |
| debug protocol, reflection into other packages | Never (24 3.8); `lua:reflect` per 3.5 |
| loaded grants (hand-edited `grants.tf`) giving a world package a Client capability | dropped at `Load` with a log line |

Tests to add: one per row, for Lua (native and Mudlet mode) and JS, in `perm`, `lang/lua`,
`lang/js` and the context port; plus a corpus run showing no regression in the Mudlet package
corpus (21).

### 7.2 Making a client-level extension's power explicit

A global package (and any change of a package to global scope, and an update adding a Client
capability) gets its **own prompt**, visually different from the world-package install prompt
(warning colour, no default button, the Install button enabled only after the user ticks the
acknowledgement):

```
+- Install a CLIENT EXTENSION -------------------------------------------------------------+
|  notes-ext 0.4.1  by notesfolk                       signed, key seen before (2026-10)   |
|                                                                                          |
|  This is not a package for one game. It runs once for your whole client and can:        |
|    - see and act in EVERY world you play, including what you type there    (worlds:all) |
|    - add menus and toolbar buttons to the whole window                     (ui:client)   |
|    - connect to notes.example                                              (net:...)    |
|  It cannot: run programs, read your passwords, change security settings.                 |
|                                                                                          |
|  Install it for one world instead?  Its manifest allows that.   [Install for a world...] |
|                                                                                          |
|  [ ] I understand this extension can read and act in all my worlds.                      |
|                                              [Cancel]   [Install client-wide]            |
+------------------------------------------------------------------------------------------+
```

- Wording names each Client capability in plain words first and the capability string second;
  the list is generated from `perm.Reach` and a wording table, so a new capability cannot appear
  without a sentence.
- `process` and `tf:eval` add a separate line in the alert colour ("It can run programs on this
  computer"), and are asked again at every install and update (06).
- Unsigned or development (linked) global packages add "Nobody has checked this code" and are
  offered only when developer mode is on (06 Extensions).
- wpmu shows the same text as `%` lines and asks for the word `yes` typed in full, not one key.
- Over ext.head, the prompt goes to the display that asked and names the host ("on host den, for
  every world it holds").

### 7.3 Mudlet packages that want things beyond their world

| What the package does | Outcome |
|---|---|
| `io.popen`, `os.execute` (listing a folder, opening a browser, playing a sound with a player program) | **refused** with an error naming the setting-free reason, logged once; the layer's notes point to the in-sandbox way (`lfs.dir`, `openUrl`, `playSoundFile`). No grant exists for world packages |
| read another profile's files (`getMudletHomeDir().."/../OtherProfile/..."`) | the path escapes `/profile`; refused unless an `fs:read:` grant names that folder; the prompt says "files of your world Dune" when the folder is another world's area |
| Arkadia's `/profile/plugins` (loads plugin Lua from its profile folder, downloads plugins) | **allowed**: `/profile` is the world's own Mudlet area; the downloads ask `net:<host>` once (github.com, codeload.github.com); the loaded code runs as the package that loaded it |
| `raiseGlobalEvent` to coordinate several characters | `events:global`, asked once per world |
| `connectToServer` to another host | `session:connect:<host>`, asked each time; the world's autologin is not sent |
| `installPackage(url)` of a dependency | the install prompt, as a user install; the new package is active in this world only |
| `getClipboardText` | `clipboard:read` asked |
| `setConfig` of a security setting, `closeMudlet`, `spawn`, Discord | refused (Never) |
| `debug.setupvalue` and friends | per `lua_debug_reflection` (off, ask, on), 3.5 |

### 7.4 Other risks

- **One package, many worlds.** Copies share nothing (separate contexts, per-world data, per-world
  grants unless the user chose "every world"). A compromise in one world does not move to another
  except through granted `events:global` or a global extension's exports.
- **Library tampering.** The library is verified at load against its recorded hashes; a mismatch
  marks the entry broken and loads nothing from it.
- **Update widening reach.** An update that adds a Client capability, or changes `scope` from world
  to global, blocks until approved in the 7.2 prompt; one that adds an Outside capability to a
  world package just asks at first use (06).
- **Exclusions.** A global extension's excluded world is enforced at the port: messages naming
  that world are refused and its events are not delivered.

### 7.5 TF packages

TF has no sandbox: one interpreter, `/sh`, `/quote !`, `/send -w` to any world, every hook. A TF
package (`.wpk` with `lang: "tf"`) therefore is global and has the user's power. Proposed: install
it only through the 7.2 prompt with the `process` line ("It can run programs"), never from a game.
A restricted TF profile for packages (a command allowlist in gtfparser) is possible later (9, D6).

---

## 8. Migration and phases

| Phase | Work | Size |
|---|---|---|
| **A. perm reach** | `perm.Reach`, the new capability constants and wording table, Deny for Client capabilities of world packages in `Check`, `Grant`, `Load`; `session:capture` implicit; `lua_debug_reflection=ask` and `lua:reflect`; tests of 7.1 rows for perm | 3 days |
| **B. Library and activations** (pkg/mpkg) | `library.json`, `activations.json`, world index schema 2, the states of 1.2, migration of 1.5 with `*.pre-library` backups, dedupe by hash, games' offers, `extensions.json` mapping; the Target interface keyed by activation; suspend; every-world activations | 1.5 weeks |
| **C. Overlay** (vfs) | `/profile/<name>/` as a copy-on-write view over the library copy (1.4), whiteouts, "reset this world's data", module sync | 1 week |
| **D. Commands and ext.head** | `/package` flags and subcommands of 6.1 with the compatibility aliases; `pkg.req` operations and rights of 5.3; help topics regenerated | 1 week |
| **E. GUI** | app-wide Package Manager with the details page (5.1), World manager Packages section (5.2), the host source selector (5.3), the client-level prompt (7.2), wpmu's text version of the prompt | 1.5 weeks |
| **F. Scope and the port** | manifest `scope` (string or list), scope changes, global principals from activation, the context port's world check (lands with 24 P2), exclusions at the port, world-tagged addon commands | 1 week (after 24 P2) |
| **G. Runtime on the page** | the Runtime section, dry resolution on activation, per-world selector; needs override moved to the library entry. Depends on 16 P3 (the resolver, 2 weeks there) | 3 days on top of 16 P3 |
| **I. World menus** | `ui:menu`, the generalised scope decision, world-tagged menu surface in `wm.CommandSet`, Tools > <world> and the top-level option in the GUI, wpmu palette listing, reserved titles and shortcut checks, `wpmu.ui.menu` in Lua and JS, Mudlet menu mapping, tests of the 7.1 menu rows | 4 days |
| **J. Auto-require** | manifest `autorequire` and `require_path`, the read-only library view in vfs, synthesis for Mudlet packages from script items, the merge into the world's load order and `runtime.lock.json`, JS import resolution, conflicts in the dry run, Runtime tab and `/package info`/`needs` output. Builds on 16 P3 | 1 week |
| **K. Client-wide Mudlet packages** | the client-level Mudlet state (1.6), focus-following current world, per-world trigger dispatch with the firing world as current, `/profile` for the global state, the install-time "Run client-wide" choice and prompt, tests that a world package never reaches it | 1 week (after B, with F's port) |
| **H. Package settings** | manifest `settings`, storage per world/global, `wpmu.pkg.settings`, the Settings section and `/package settings` | 3 days |

About 10 weeks in all beyond 16 P3 and 24 P2. A and B can start at once and are independent of the
context work; F needs 24 P2's `MainPort`; until then the world check is done in the bindings, as
the per-world grants are today. Every phase keeps `make compat` (78/2/0), the Mudlet spec results
and the corpus unchanged.

---

## 9. Decisions (owner, 2026-12-04)

| # | Question | Decision |
|---|---|---|
| D1 | Library layout | **One verified copy per version, a writable view per world** (1.1, 1.4) |
| D2 | "Active in every world" for world packages | **An auto-add rule per package**: off, all worlds, or by game type (CobraMUSH, PennMUSH, a family...), each world getting its own confined copy (1.1a) |
| D3 | Adopting a game-delivered package elsewhere | **Yes, from the world/connection editor**: any library package may be added to any world, non-standard ones with a notice (2.3) |
| D4 | Grants for a package active in several worlds | **Both**: per world (default in the prompt) and "every world where it is active" |
| D5 | Mudlet packages world-only, or client-wide too | **Client-wide supported** for Mudlet packages that extend the whole client (1.6); game-delivered ones stay world-only |
| D6 | TF packages | **Client-wide behind the strongest prompt, never from a game**; a restricted TF set may come later |
| D7 | `speech:speak` | **Setting `speech_packages`, default allow** for user-installed packages; game packages ask |
| D8 | Uninstall from one world | **Scripts deactivate in their own world; the command asks "here only, or everywhere?"** |
| D9 | Client-wide changes over ext.head | **Admin link permission required** (owner, 2026-12-04): a rendering client changing client-wide packages or settings on a relay must be attached with the admin role; operators manage per-world packages only (5.3) |
| D10 | Toolbar commands of world packages | **Shown only while their world is in front**, like menus |
| D11 | World package's own top-level menu | **Kept**, behind `ui:menu`, append-only, only while its world is in front |
| D12 | `autorequire` of directories | **Files and directories**, with the indexed, compile-once autoloader of 4.4 |

---

## Appendix A. Every Client API area, by reach

"W" world reach (implicit for a world package in its own world unless marked ask), "C" client
reach (global packages only, declared), "O" outside reach (ask or declared), "N" never for
packages, "U" the user's own scripts only. Section names are 03's unless noted.

| Area | Functions (Go / TF / Lua / JS) | World package | Global package | Capability |
|---|---|---|---|---|
| Engine services | `Engine.Worlds`, `Sessions`, `Heads`, `Perm`, `Packages` | N (no handle) | C via the APIs below | - |
| Client commands | `Commands.Add` (`wpmu.commands.add`), `LinkMenu` (`wpmu.menu.add`) | W ask (world-tagged) | C | `ui:commands` |
| world menus | `wpmu.ui.menu.add/update/remove`, Mudlet `addCommand` menu surface: Tools > <world> > <package>, or its world's top-level menu; append-only | W ask (`commands_*`) | app-wide: C | `ui:menu`; app-wide `ui:client` |
| require and auto-require | `require` within its folder and declared libraries, read-only; `autorequire` (4.4); JS `import` likewise | W | own context | - |
| world: the book | `world.Book` list, add, edit; TF `/addworld`, `/world`, `/listworlds`; Lua/JS `wpmu.worlds` | N | C | `worlds:read`, `worlds:connect` |
| world: script settings | `world.ScriptSettings`; Mudlet `getConfig`/`setConfig`; `/worldset` of script keys | W | per world | `session:*` |
| world: security settings | limits, `mudlet_push`, `commands_*`, `ui_place`, `lua_debug_reflection`, TLS, routes | N | N | - |
| session: own world | `send`, `echo`, `Session.Charset`, `Feed`, `Disconnect`, latency; TF `/send`; Mudlet `send`, `sendAll`, `feedTriggers`, `disconnect`, `reconnect` | W | per world | `session:send` |
| session: capture | `Session.Capture` | W | per world | `session:capture` |
| session: another address | Mudlet `connectToServer(host, port)` | W ask each time | declared | `session:connect:<host>` |
| session: other worlds | `/send -w`, `/connect`, `/dc` of other worlds, `wpmu.session(world)` | N | C | `worlds:all`, `worlds:connect` |
| line and pipeline | `line.*`, gag, replace, substitute, cursor (Mudlet `selectString`, `replace`, `deleteLine`...) | W | per world | `session:capture` |
| triggers, aliases, timers | `trigger.Registry`, `wpmu.trigger/alias/timer`, Mudlet `temp*`, `perm*`, item tree (`wpmu.items`, pkg/itemtree) | W | own context; per world for world lines | - |
| keys | Mudlet `tempKey`, permanent keys (world in front) | W | - | - |
| keys: global | key bindings in every world | N | C | `keys:global` |
| gmcp | `gmcp.State`, `sendGMCP`, `wpmu.gmcp`, events | W | per world | `gmcp:<pkg>` |
| gmcp: Core.Supports | `gmcp:supports` | W ask | per world | `gmcp:supports` |
| CMCP 0.2 / 0.3 | packs, `cmcp.views.register` | W (game trust) | per world | - |
| MXP, Pueblo (10) | entity reads, MXP links | W | per world | - |
| event bus | `wpmu.on`, `wpmu.emit`, Mudlet `raiseEvent` | W (own world) | own context | - |
| events to other worlds | Mudlet `raiseGlobalEvent`, cross-world `emit` | O | O | `events:global` |
| vfs: own files | `Engine.Files`, `wpmu.fs`, Mudlet `io`, `lfs`, `/profile`, overlay | W | own folder | - |
| vfs: elsewhere | paths outside its area, other worlds' areas | O | O | `fs:read:`, `fs:write:` |
| store, KV, db | `Engine.Store`, `KV`, `wpmu.store`, `wpmu.db`, `luasql.sqlite3`, `db:` | W | own | `store` |
| fetch, http | `Engine.Fetch`, `wpmu.fetch`, `wpmu.http.request`, Mudlet `getHTTP`..., `downloadFile` | W (origin host), O other hosts | O | `net:<host>` |
| net: sockets, MMCP (later) | `wpmu.net`, `mmcp.*` | O | O | `net:<host>` (listening: open, 9) |
| timers, suspension | `timer`, `wpmu.timer`, `sleep`, Mudlet `tempTimer`, `wait` | W | own | - |
| stopwatches | `core.StopWatches`, Mudlet `createStopWatch`... | W | own | - |
| media | `media.Player`, `wpmu.media.play`, Mudlet `playSoundFile`, MSP, Client.Media | W | declared | `media` |
| display | `display.Registry`, `wpmu.display()` | W (read) | read | - |
| ui: world panels | `ui.Trees` own subtree, `wpmu.ui`, Mudlet labels, miniconsoles, user windows, gauges, Geyser, cairn.ui | W (`ui_place` for game trust) | per world | `ui:world` |
| ui: focus | take keyboard focus for its panel | W ask (user trust); N (game trust) | declared + policy | `ui:focus` |
| ui: workspace | `ui:workspace` (11) | W ask | declared | `ui:workspace` |
| ui: app-wide | menubar (anywhere, always shown), toolbar, status bar, panes outside a world, app windows, other packages' elements | N | C | `ui:client`, `ui:window`, `ui:all` |
| images and style sheets | `ui/img`, `ui/qss`, Mudlet `setBackgroundImage`, `setMovie` | W (own files) | own | - |
| input line | `head.InputLine` own world: Mudlet `printCmdLine`, `getCmdLine`, `appendCmdLine`, suggestions | W | per world | - |
| history | own world's command history | W | per world | - |
| scrollback (23) | own world's lines, search, `getLines` | W | per world | - |
| scrollback of other worlds | - | N | C | `worlds:all` |
| logging | Mudlet `startLogging`, `appendLog` | W (own folder) | own | - |
| map (14) | `wpmu.map`, Mudlet mapper functions | W | per world | - |
| accessibility | `announce`, live regions, element roles | W | per world | - |
| notifications | Mudlet `showNotification`, `wpmu.notify` | O | O | `notify` |
| clipboard | `wpmu.clipboard`, Mudlet `getClipboardText`, `setClipboardText` | O | O | `clipboard:read`, `clipboard:write` |
| speech (18) | `tts*`, `wpmu.speech.speak`; `stt.*`, `speech.Manager` | O (listen: N for game trust) | O | `speech:speak`, `speech:listen` |
| processes | `os.execute`, `io.popen`, `spawn` | N | O declared, re-approved each install | `process` |
| reflection | `debug.getupvalue`, `setupvalue`, `setlocal`, `getfenv`, `setfenv`, `setmetatable` | per `lua_debug_reflection` | same | `lua:reflect` |
| cross-language calls (16 5) | `wpmu.call`, exports `self`/`world`/`public` | W (`world` exports in its world) | own exports | `call:<pkg>/<name>` for extensions' exports (O) |
| TF from scripts | `wpmu.tf.eval`, `wpmu.tf.var` | N | C (implies `process`) | `tf:eval` |
| packages: own world | Mudlet `getPackages`, `getModules`, `setModulePriority`, `uninstallPackage` (here), `wpmu.packages.list` | W | - | - |
| packages: install | Mudlet `installPackage`, `installModule`, `wpmu.packages.install` | W ask | declared | `packages:install` |
| packages: library and other worlds | `wpmu.packages.library`, `.activate` | N | C | `packages:manage` |
| perm: own grants | `wpmu.perm.has`, `wpmu.perm.request` | W | own | - |
| perm: others' grants, policies | - | N | N | - |
| settings: client | Preferences values other than security | N | C | `settings:client` |
| heads (05) | attached displays, roles, forwarding | N | N (user and engine only) | - |
| swp, ext.head | the link protocol | N | N | - |
| debug protocol, DevTools (24 3) | `debug.Server` | N | N | - |
| credentials | keychain, login fields | N | N | - |
| Mudlet never-stubs | `closeMudlet`, Discord, process and memory stats, spell check | N | N | - |

### TF commands

TF code is the user's (rc files, tf-lib, cairn-tf, typed commands): principal `perm.User`, every
command allowed, as in TinyFugue. The table matters for TF **packages** (7.5) and for which TF
commands a world-scoped script could reach through `tf:eval` (none: N).

| TF commands | Reach |
|---|---|
| `/send`, `/echo`, `/def`, `/trig`, `/hook`, `/repeat`, `/gag`, `/hilite`, `/substitute`, `/recall`, `/log` on the current world | W |
| `/send -w`, `/world`, `/fg`, `/connect`, `/dc`, `/addworld`, `/unworld`, `/saveworld`, `/listworlds`, `/bind` (global keys), `/set` (client variables), `/visual`, `/status_*` | C |
| `/sh`, `/quote !`, `/sys`, `/load` of any path, `/save` | O (process, files) |
| `/package`, `/grant`, `/revoke`, `/scripts`, `/worldset` of security keys | N for packages; the user's |

---

Sources read: 03 (Engine, perm, capability strings), 06 (security, permissions, grants, addon
commands, reflection), 11 (manifest), 13 (games vs extensions), 16 (2.1, 2.5 to 2.9, 3.1 to 3.3,
5.4), 19 (`ui_place`), 24 (1.2, 2.4, 3.8), 05 (ext.head `pkg`); code: `perm/perm.go`, `perm/file.go`,
`pkg/mpkg` (`store.go` Record and world index, `manager.go` Target and Options, `commands.go`,
`extensions.go` ExtSwitches and ExtManifest), `front/remote/pkg.go`, `lang/js/api.go` (`tf.eval`
user-only), waypointmu-client `PackageDialogs.tsx` and `WorldManager.tsx`, help `cmd-package.md`.
