# Design note: the engine's central event bus and registry

Status: design, partly built. Stage 1 (the variable bus, `app/engine/vardata.go`) exists; the rest is planned.

## Why

Parts of the client each keep their own copy of the same facts and tell each other nothing:

* `/wrap 130` changes the TinyFugue variable `wrapsize`; the Preferences box (a shell setting) keeps showing the old
  number. Nothing carries a Preferences change back into TinyFugue either.
* Six TinyFugue variables reach the window as layout, and no Lua or JavaScript package can hear any of them change.
  Packages get `connect` and `disconnect` and nothing else.
* A world is found three ways (direct session, relay key, relay tab), each lookup written separately, so a relay
  world was missed by `/send -wtrek` (`world_resolve.go` is the first fix).
* Things happen in the Home window while the player is on another tab, and no one is told.

One cause: there is no single place where engine data lives and changes are announced. Each consumer is wired to its
producer by hand, so every missing wire is a bug.

## Goal

One registry and event bus in the engine. Everything that has data or wants to know about a change is a participant:
TinyFugue, Lua and JavaScript packages, every shell (desktop, TUI, web), and the engine's own code. To bind to
something is to subscribe to it and, where allowed, to set it.

## The model

* **Item**: a named piece of engine data with a type, an owner, a default and a visibility. A TinyFugue variable is
  an item (`wrapsize`, integer, owned by TinyFugue). A shell setting with no TinyFugue counterpart is an item owned by
  the shell. A world's connection state is an item.
* **Topic**: a dotted name for an item or a kind of event: `var.wrapsize`, `world.trek.state`, `relay.sq.session`,
  `settings.scrollbackLines`, `notify.home`. A subscription takes one topic or a prefix ending in `*`.
* **Event**: topic, new value (or payload), old value, source (who changed it) and time.
* **Registry**: the table of items. A shell asks it what exists, so Preferences rows, status-bar entries and widgets
  are built from items instead of being hand-wired.

## Scope, names and types

* **Global items** live at `var.<name>` and are seen as `wpmu.vars.<name>` in Lua and JavaScript. TinyFugue's
  variables are these: its user variables are all global.
* **World items** live at `world.<id>.var.<name>` and are seen as `wpmu.worldvars.<id>.<name>`. `<id>` is the canonical
  world key from `world_resolve.go`, so a direct world and a relay world are named the same way. TinyFugue has no
  per-world user variables, so this scope is new (see the open questions for how TinyFugue reaches it).
* **Values are typed:** `null`, `bool`, `int`, `real`, `string` and `json` (a list or an object). TinyFugue is
  dynamically typed at the value (integer, real, string, time, enum), and its special variables have declared types
  that it enforces. A scalar passes between TinyFugue, Lua and JavaScript exactly; a `json` value reaches TinyFugue
  as a string. An item may declare a type, and a set of the wrong type is refused like a bad enum value.

## Consumers

| Consumer | Subscribes by | Sets by |
|---|---|---|
| Engine code | a Go callback on the loop | direct call |
| TinyFugue | `/hook` on the topic; variables already read as `%{name}` | `/set`, `/wrap` and friends |
| Lua and JavaScript packages | a new `var`/item lifecycle event, like `connect` | `set` through a granted capability |
| Shells | the existing event channel to the window or TUI | a set call that goes through TinyFugue's `/set` |

## Rules

1. The engine is the single owner. A shell never keeps its own copy of an item; it reads the registry and shows it.
2. A set goes through the item's owner, so its checks apply (`/set` for a TinyFugue variable: an enum refuses a bad
   value). A refused set is an error to the caller, not a silent no-op.
3. Subscribers run on the engine loop and must not block. Slow work is handed to the subscriber's own queue.
4. A change that sets an item to its current value is not an event. That ends the loop where a handler sets the
   thing it watches.
5. Visibility: an item is `public` (any package may read it), `granted` (a package needs a capability) or `private`
   (engine only). Passwords and keys are never items a package can see.
6. Event order per topic is the order of change.
7. Nothing existing changes meaning. TinyFugue scripts keep working as written: the new TinyFugue pieces are optional
   events or switches a client turns on, and typing exists only at the bus, never in the interpreter.
8. A default interpreter imports the process environment as TinyFugue variables (tokens and paths included). The engine
   does not (`WithoutEnvironment`, `engine.go`), and the engine's feed to Lua also drops any name the interpreter
   marks `IsEnvVar`, so a client that does import it stays safe. Such names are `private`: a trusted shell may see them,
   a script or package never.

## Stages

1. **Variable bus** (done, `app/engine/vardata.go`, uncommitted): get, set, subscribe, unsubscribe for TinyFugue
   variables, fed by the interpreter's own change hook. Tested with `/set`, `/wrap` and a refused enum.
2. **Shell channel**: expose subscribe and set to the desktop window and the TUI; replace the hard-coded six-variable
   list in `tfvars.go` with subscriptions.
3. **Preferences binding**: a row names its item; the control reads and writes through the registry. Start with
   `wrap` and `wrapsize`, then audit every Preferences row that changes behaviour and bind it or mark it shell-only.
4. **Packages**: a lifecycle event for Lua and JavaScript, then `get` and `set` behind a capability. Needs the
   language SDK docs and the standard's capability list updated first.
5. **World and relay events**: connect, disconnect, attach and session state as topics, with the world resolver
   (`world_resolve.go`) as the one lookup everything uses.
6. **Notifications**: a `notify.*` topic the shell turns into a toast, a tab badge and, for important events, an OS
   notification, so activity in Home while the player is elsewhere is not missed.

## Open questions

* How TinyFugue reaches a world-scoped item: it has no per-world user variables (its `world_*` names are read-only
  properties of the current world), so this needs a function or command, not a new `%{...}` form.
* The capability name for package access, and whether reading public items needs a prompt at all.
* Whether the TUI and web clients take the same channel as the desktop window or keep their own.

## Status (2026-12-19)

| Stage | State |
|---|---|
| 1 Variable bus | Built: `app/engine/vardata.go`, `varvalue.go`. Global and world items, typed values, topic watches, declared kinds, no event for an unchanged value. |
| TinyFugue side | Built in `gtfparser` (see its CORE-CHANGES.md): the optional `VARCHANGE` hook (`/def -h"VARCHANGE hp*"`), `WatchAllVars`, `SpecialVarInfo`. The engine enables the event and types special variables from the interpreter. |
| 2 Shell channel | Not built. The six-variable `tfvar` list in `tfvars.go` is unchanged. |
| 3 Preferences binding | Not built (needs 2). |
| 4 Lua and JavaScript | Lua scripts: built. `wpmu.on("var", [pattern,] fn)` (`lang/lua`, `app/engine/luavars.go`) delivers `{name, value, old}` for a TinyFugue variable change to the player's own scripts only; the feed starts when a script first asks. Not built: packages (they need a permission in the standard), JavaScript (no player-script API and no variable store), and Lua's own `wpmu.var` store, which has an unused `OnVar` hook and is not yet on the bus. |
| World variables in TinyFugue (`/set -w`) | Not built. A change to `gtfparser`; the bus side (`world.<id>.var.<name>`) exists. |
| 5, 6 World and relay events, notifications | Not built. |
