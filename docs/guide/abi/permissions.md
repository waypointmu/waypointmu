# Permissions

A permission is a capability string. The host decides each use with `perm.Manager.Check(principal, capability)`, which returns allow, deny or ask (`perm/perm.go`). Source: `perm/perm.go`, `perm/reach.go`, `lang/js/api*.go`, `gmcpkg/rules.json`.

## Who is asking (principal kinds)

| Kind | Meaning | Default |
|---|---|---|
| `User` | the player's own scripts and typed commands | allowed everything (`Check` returns Allow) |
| `WorldPkg` | a package for one world | implicit world reach; Client reach denied; Outside reach asked; `process` always denied |
| `Extension` | a client extension | allowed what its manifest declares, or asked; `OfficialOnly` capabilities denied unless `Official` |
| `Game` | the game itself | only `gmcp:*` except `gmcp:supports`; everything else denied |

Scripts switched off for a world (`/scripts off`) get deny for everything (`ScriptsOff`).

## Reach

`perm.Capability.Reach()`: `world` (own world), `client` (other worlds, app-wide), `outside` (beyond the client), `never`. Unknown strings are `outside`.

## Capabilities

Wording is the sentence the prompt shows, followed by the string in brackets (`perm.Prompt`: `<wording> (<string>)`).

| String | Reach | What it allows | Prompt wording |
|---|---|---|---|
| `ui:world` | world | panels and windows in the world | show panels and windows in this world |
| `session:send` | world | send commands to the world | send commands to this world |
| `session:capture` | world | send quietly and read the replies (`session.capture`) | send commands to this world quietly and read the game's replies to them |
| `session:lines` | world | read the game's text | read the text the game sends |
| `input` | world | see and change what the player types, passwords included | see everything you type, passwords included, and change it, drop it or send something else in its place |
| `gmcp:<pkg>` | world | send/claim GMCP package `<pkg>` (covers `<pkg>.*` sub-packages) | use the game's `<pkg>` data |
| `gmcp:supports` | world | edit Core.Supports | change what data the game sends (GMCP Core.Supports) |
| `store` | world | own key/value, db, files | keep its own data |
| `media` | world | sounds and music | play sounds and music |
| `fetch:game-packs` | world | download the game's packs | download the game's packs |
| `ui:commands`, `ui:menu` | world | add commands and menu items (one answer covers both); a world package's typed commands (`api.on("command")`) are checked as `input`, not `ui:commands` | add commands and menu items |
| `ui:focus` | world | take keyboard focus for a panel | take the keyboard focus for its panels |
| `ui:arrangement` | world | read and replace the world's arrangement of panels and widgets (`wpmu.ui.arrangement`); a client-level extension naming another world also needs `ui:worlds` | read and change how this world's windows and widgets are arranged |
| `ui:widgets` | world | list the widgets, switch one on or off in the world (its package must be installed), read when each is suggested (`wpmu.widgets`); a client-level extension naming another world also needs `ui:worlds`, and only it may change suggestion rules | see which widgets you have, switch them on or off, and (client-level) change when they are suggested |
| `ui:bar`, `ui:bar:input.above` | world | the row of buttons above the input line (`wpmu.ui.bar`); the blank form means any target of its kind and carries the harder warning for a third party; a click runs the package's function as the player's own act; a client-level extension naming another world also needs `ui:worlds` | show a row of buttons above the input line |
| `ui:slot`, `ui:slot:<slot>` | world | items in a place the shell lays out: `input.above`, `input.below`, `status.left`, `status.right`, `header.right` (`wpmu.ui.slot`, or `wpmu.ui.target("shell:<slot>")`). `ui:slot:status.right` is that slot only; the blank `ui:slot` is any slot; includes `ui:bar`; a click runs the package's function as the player's own act; a client-level extension naming another world also needs `ui:worlds` | put things in the `<slot>` place on your screen (blank: show buttons in the input area, the status bar or a corner of the game) |
| `ui:overlay` | world | attach items (inline, edge, over) to the package's OWN windows and to windows of packages in its own namespace, and inline or edge items to the text area (`wpmu.ui.target`). No warning, no target suffix | put items on its own windows (and those of packages from the same author) |
| `ui:overlay.cover` | world | draw items OVER the text area (`window:textport`, mode `over`). One target, so no suffix; never granted to a package a game delivered | draw over your game text |
| `ui:overlay.other:<window key>[#<region>]` | world | attach items to a window of a package in ANOTHER namespace, for example `ui:overlay.other:pkg:waypointmu/waypoint-chat/messages#feed`. The grant covers that window (a window covers its regions) and nothing else; a different window asks again. The blank `ui:overlay.other` is any such window and carries the hardest warning. Never granted to a package a game delivered | draw over the window `<key>` of another package (blank: over ANY window of ANY other package) |
| `ui:workspace` | world | take over the window | take over the whole window with a workspace |
| `ui:screen` | world | show a sandboxed web screen (official or developer-linked only) | show its own screen (a web page without network access) inside the app |
| `packages:install` | world | install other packages | install other packages |
| `net:<host>` | outside | `wpmu.fetch` and HTTP to that host (lower-cased) | connect to `<host>` |
| `fs:read:<dir>`, `fs:write:<dir>` | outside | files under a directory; write covers read | read files in / read and change files in `<dir>` |
| `exec:<path>` | outside | run one program at an absolute path; asked per path, never declared | run the program `<path>` |
| `process` | outside | run programs (`wpmu.exec`); never granted to a world package | run programs on this computer |
| `clipboard:write`, `clipboard:read` | outside | system clipboard | put text on the clipboard / read the clipboard |
| `notify` | outside | system notifications | show system notifications |
| `speech:listen`, `speech:speak` | outside | microphone, text to speech | use the microphone for speech to text / speak text aloud |
| `events:global` | client in practice | events to other worlds | send events to scripts in your other worlds |
| `lua:reflect` | outside | Lua debug reflection across packages when `lua_debug_reflection` is `ask` | read and change other scripts' variables in this world's shared Lua state |
| `session:connect:<host>` | world | move the connection to another host; asked every time, never remembered | move this world's connection to `<host>` |
| `call:<pkg>/<name>` | outside | call another package's export | call `<pkg>/<name>` in another package |
| `worlds:read` | client | world list and status | see your list of worlds and which are connected |
| `worlds:connect` | client | connect, disconnect, add worlds | connect, disconnect and add worlds |
| `worlds:all` | client | act in every world | see and act in EVERY world you play, including what you type there |
| `ui:client` | client | app-wide menus and toolbar | add menus and toolbar buttons to the whole window |
| `ui:window` | client | OS windows | open its own windows outside the client |
| `ui:all` | client | other packages' UI | find and change other packages' panels and menus |
| `keys:global` | client | key bindings in every world | add key bindings that work in every world |
| `settings:client` | client | client settings | read and change client settings |
| `packages:manage` | client | package manager API | install, turn on and turn off packages |
| `tf:eval` | client | run TF from a script (implies process) | run TF commands, and through them programs on this computer |
| `worlds:session` | client, official only | address a world by name (`wpmu.sessions.*`) | send commands to any of your worlds and read the game's replies, naming the world |
| `state:read`, `state:read:<path>` | client, official only | read the app-state tree (`wpmu.state.get/list/changed/providers`): the blank form every path, a target the paths below it (`state:read:worlds`, `state:read:worlds/trek/widgets`), as `ui:slot:<slot>` names a slot; answers are plain data with values named like a secret (token, password, key, ...) hidden. The player's own console and the remote-control inspector realms hold it; a world package or a game never can | read the state of this client: your worlds, windows, widgets, packages, settings and variables (secrets removed) |
| `ui:worlds` | client, official only | list worlds, world fields (`wpmu.worlds`), world events, name a world in `wpmu.ui.layout` and `wpmu.world.gplus` | list your worlds, add its own fields to them, and rearrange their windows |
| `session:reconnect` | client, official only | close and reconnect a named world with credentials | disconnect a world and log in to it again as an account it names |
| `dialog:files` | client, official only | native open/save panels (`wpmu.dialog`) | show open and save panels and read and write the files you pick in them |

`OfficialOnly` (`worlds:session`, `ui:worlds`, `session:reconnect`, `dialog:files`, `state:read`) are denied to anything but the client's own signed extensions, whatever the manifest says and whatever the user answers.

## Manifest permissions (gmcpkg)

From `gmcpkg/rules.json` (`permissions`). These are the names a manifest may declare; the packager rejects others.

| Name | Value | global_only |
|---|---|---|
| `net` | host | no |
| `fs:read`, `fs:write` | dir | no |
| `notify`, `media`, `process` | | no |
| `ui:menu` | | no |
| `ui:commands`, `ui:client`, `worlds:all` | | yes (extensions with global scope only; checked in `validate.go` line 171) |
| `lines`, `send`, `input` | | no (the "standard" short permissions) |

Game packages get `lines` and `send` implicitly (`game_package_implied_permissions`). The short names map to `session:lines`, `session:send` and `input` (`perm/perm.go` comment on `SessionLines`). In a standard package, `Realm.may("<short>")` consults the host's `Allowed` callback; `Realm.wants` asks the player.

## Which calls are gated

Per function: the Permission column of `wpmu-api-reference.md`. Cross-cutting rules in `Realm.contain` (`lang/js/api_core.go`), applied to packages of the standard:

- `triggers.add` with `kind: "alias"` needs `input` (and asks); other kinds need `lines`.
- every `input.*` needs `input` (the first use puts the question; the call fails until the player says yes).
- every `items.*` needs `send`, `lines` and `input`.
- `session.capture` needs `send` and `lines`.
- `session.disconnect`, `session.feed`, `session.setCharset`, `session.setGameType` fail with `permission denied: <pkg> may not call it, it is not for packages`.
- `wpmu.tf.eval` works only for the player's own scripts.
- `clipboard.set` is refused for world and game packages.

## What the user sees

- First use of an Outside capability by a world package: a prompt `<wording> (<string>)` with allow/deny; remembered per world and signer or hash, except `session:connect:*` (every time). `session:*` and `gmcp:*` grants are per world even for extensions (`sessionScoped`).
- Per-scope policy for `ui:commands`/`ui:menu`: settings `commands_user` (default allow), `commands_installed` and `commands_world` (default ask) (`perm.CommandScope`).
- `speech:speak` for user-installed packages follows the `speech_packages` setting (default allow); game-delivered packages ask.
- `exec:<path>` is a confirmation per path through `wpmu.exec.allow`; the reason is cut at 200 characters.
- The exact dialog layout is client UI; not verified here.

## Denial messages

| Message | Where |
|---|---|
| `wpmu.<fn>: permission denied: <pkg> needs the "<capability>" permission, which it does not have` | `Realm.check`, Check returned deny (capability such as `net:<host>`); `Realm.refusal` for the standard's short permissions; several missing ones are listed (`items.*` needs `send`, `lines` and `input`) |
| `wpmu.<fn>: permission denied: <pkg> needs the "<capability>" permission, which it does not have yet (ask with wpmu.perm.request)`, or, for a permission the package declared, `... (the player is being asked; the call is repeated if they agree)` (the player is asked at once and the call runs again on a yes) | `Realm.check`, Check returned ask |
| `wpmu.<fn>: permission denied: <pkg> may not call it, it is not for packages` | `Realm.contain` (`session.disconnect`, `feed`, `setCharset`, `setGameType`) |
| `permission denied: tf.eval is only for the player's own scripts` | `api.go` |
| `permission denied: a game's package may not write to the clipboard without your consent` | `api_ui.go` |
| `permission denied: wpmu.exec is only for the client's own client-level extensions` | `api_exec.go` |
| `permission denied: <folder> is only for the client's own client-level extensions` | `api_fsshared.go` |
| `permission denied: naming a world is for client-level extensions` | `api_sessions.go` |
| `permission denied: scripts are off in <world>` | `api_sessions.go` |
| `permission denied: only packages signed as waypointmu/* or a folder linked in developer mode may show a screen` | `api_screen.go` |
| `permission denied: ui:screen` / `ui:screen was declined` | `api_screen.go` |
| `permission denied: that file was not picked in a file panel by this extension` | `api_dialog.go` |
| `a world package cannot reach the whole client; ask its author for an extension` | install refusal, `perm.ErrWorldClientReach` |

## What the sandbox guarantees and how it is tested

The permission model is the sandbox. A package gets no raw host access: everything it can do to the
game, the network, files, other packages or the client goes through a `wpmu.*` (or `api.*`) call, and
every such call is checked in Go against the permissions the package declared and the player granted.
The package's identity and its grants are bound in Go (each host function closes over its realm), not
in script, so nothing the script does to its own globals can change them.

- **Dynamic code is allowed and gets no extra power.** `eval`, indirect eval, `new Function`, the
  `AsyncFunction`, `GeneratorFunction` and `AsyncGeneratorFunction` constructors reached through
  `.constructor`, and string-built code all run in the same realm with the same `wpmu` and the same
  checks. Code made this way can call exactly what the package could call directly, and is refused
  exactly where the package is refused. Timers take functions only, never strings.
- **Import is package-local.** Static and dynamic `import()` (and import attributes) resolve only to
  the package's own files, the declared libraries and the host's `cairn`. `..`, absolute paths,
  `file:`, `http(s):`, `data:`, `blob:`, backslashes, encoded dots, other packages' ids and files, and
  bare names are refused with an error, and nothing is loaded or fetched.
- **The bridge is not a back door.** `__wpmu_host`, `__wpmu_async` and `__core_host` are reachable by a
  script (they are globals), but a call by hand, with a forged name or arguments, passes through the
  same checks as the wrapper; a bad call is an exception. Overwriting or shadowing them, `wpmu`, or
  the built-ins (JSON, Promise, Array, Object, Function prototypes) changes only the package's own
  realm and cannot turn a refusal into an answer, because the refusal is made in Go.
- **Realms are separate.** Each package has its own VM: no shared globals, prototypes or storage, and
  `store`, `localStorage` and `fs` are per package. Events and shared files exist only where the API
  deliberately offers them.
- **Limits.** Handler time (soft and hard limit), memory, timers, recursion depth and regular
  expressions are bounded per realm: infinite loops (in eval and `Function` code too), promise and
  microtask loops, catastrophic regular expressions, runaway timers, huge strings and arrays are
  stopped by the watchdog or the memory limit, counted as breaches, and the client carries on.
- **The browser-style names add nothing.** `fetch` and `http.request` enforce the `net:<host>` grant
  (the same gate); `crypto`, `Blob`, `FormData`, `EventTarget`, `AbortSignal`, `navigator` and `self`
  only compute.

Tested by `lang/js/sandbox_hostile_test.go` (fixtures in `lang/js/testdata/hostile/`), which runs
hostile packages in real realms with a player that denies every question, holding only `input` or one
other short permission:

| Test | What it proves |
|---|---|
| `TestHostileDynamicCodeGetsNoExtraPower` | each sensitive call (net, session, items, triggers, exec, dialog, screen, clipboard, fs paths, forged bridge calls) is refused with the same text through all 13 ways of building code, and the server and game see nothing |
| `TestHostileTimersTakeNoCodeStrings` | timers do not evaluate strings |
| `TestHostileBridgeForgery` | forged names and arguments to the bridge are refused or are errors; overwriting `wpmu` and the bridge globals does not change what is checked; no Go failure text reaches the script |
| `TestHostilePrototypePollution` | polluting JSON, Promise, Array, Object and Function cannot make a denied call answer, and does not cross into another package |
| `TestHostileGlobalWalk` | a walk over `globalThis`, prototypes, getters and symbols finds only language, web and `wpmu` names; stack traces and `Error.prepareStackTrace` show no host paths or Go frames; `Proxy`, `WeakRef`, `structuredClone` give no host handles |
| `TestHostileImportsStayInThePackage` | the specifier list above, dynamic and static, with import attributes, never loads outside code and never reaches the network |
| `TestHostileResourceAbuseIsContained` | loops, microtask and promise loops, ReDoS, timer storms, deep recursion and huge strings, arrays and typed arrays, in plain and dynamic code, end with an error and a working realm |
| `TestHostileCrossPackageIsolation` | globals, prototypes, `store`, `localStorage` and `fs` of one package are invisible to another, including forged paths |
| `TestHostileStandardNamesAddNoCapability` | `fetch`, `self.fetch`, `Request`, odd hosts and encodings, `XMLHttpRequest`, `WebSocket`, `Worker` and others do not reach the network without the grant |
| `TestHostileEmptyStatementAndShortArgsDoNotCrash` | regression: an empty SQL statement used to panic on the loop and stop the client; short forged argument lists are exceptions |

Honest limits:

- The memory limit is exact in the built-in engine (desktop, terminal, and the web client's
  `builtin` engine). A web client that runs packages on the browser's own JavaScript engine
  (`js_engine=browser`) cannot enforce a memory limit, and its wall-clock limit is best effort on a
  single-threaded page unless the bridge runs scripts in a worker. The built-in engine on wasm stops
  a runaway at a polled deadline, so it is accurate to a few milliseconds, not exact.
- The tests deny with a test permission manager; which grants a real package holds follows the host's
  records (`pkg/mpkg`), which are covered by their own tests. The suite cannot prove the absence of a
  bug in the engine itself (QuickJS, go-quickjs); the sandbox assumes the engine keeps scripts inside
  their realm.
- A package can still spend its own allowed resources up to the limits (CPU up to the soft limit per
  handler, memory up to `script_memory`, 256 timers); it can slow its own world, not read another.
- A hostile package can write its own `Error.prepareStackTrace` (QuickJS honors it); it sees only the
  call sites of its own code.

## Changes since this page was first written

- The standard-names layer adds no capability strings; `fetch` and `http.request` keep `net:<host>`, and `crypto`, `navigator` and `Blob` need nothing.
- Denial wording is unified (table above). Commands need `input` (an earlier text of this page, which implied `ui:commands`, was wrong for world packages).

## Asking a game for GMCP packages

A package that wants `Char.*`, `Comm.*`, `Room.*` or any other GMCP package announced to the game declares it in its manifest:

```json
"permissions": [{ "name": "waypointmu-engine/gmcp:supports", "reason": "Ask the game for your health and mana" }]
```

The name carries the `waypointmu-engine/` prefix, as every permission of the engine's does. Saying yes to the install question allows it. The calls are `wpmu.gmcp.supports.add("Char 1")` and `wpmu.gmcp.supports.remove("Char 1")`, the same in Lua and JavaScript (in Lua a refusal returns `nil, message`). Without the permission `add` is refused and the game decides what it sends.

## A slash command of the package's own

A package that answers a command of its own, such as `/mapper`, declares it and registers it with the slash:

```json
"permissions": [{ "name": "waypointmu-engine/command:mapper", "reason": "The /mapper command" }]
```

```js
api.on("command", "/mapper", (rest) => wpmu.echo("you asked for: " + rest));
```

```lua
api:on("command", "/mapper", function(rest) wpmu.echo("you asked for: " .. rest) end)
```

It hears only the lines that start with `/mapper` (any case), needs no `input` permission, and saying yes to the install question allows it. In the desktop client a command TinyFugue already has, or a macro of the player's with that name, comes first. `wpmu.echo(text)` shows the reply in the world's output without sending anything.

## Asking the player for a line of text

No permission is needed; the dialog names the package that asks, and a package has one question open at a time.

```js
const name = await wpmu.dialog.prompt({ title: "New layout", label: "Name", value: "Combat" }); // null when cancelled
```

```lua
wpmu.dialog.prompt({ title = "New layout", label = "Name", value = "Combat" }, function(name) if name then wpmu.echo(name) end end)
```

## What decides: the target

The screen permissions are decided by WHAT a call targets, not by the call (`wpmu.ui.target(address)`, `wpmu.ui.slot`, `wpmu.ui.bar`):

| Target | Needs | Third-party warning |
|---|---|---|
| a package's own window or region, and windows of packages in its namespace | `ui:overlay` | none |
| `window:textport`, mode `inline` or `edge` | `ui:overlay` | none |
| `window:textport`, mode `over` | `ui:overlay.cover` | yes |
| `shell:<slot>` | `ui:slot:<slot>` (or the blank `ui:slot`; `input.above` also `ui:bar`, `ui:bar:input.above`) | yes |
| a window of another namespace | `ui:overlay.other:<key>[#<region>]` (or the blank form) | yes |

The namespace is the part of a package id before the slash (`typhon/nexus-ui` is in `typhon`). `ui:overlay.other` therefore never covers the player's own windows, Mudlet's or the game's: those have no namespace a package can share.

A manifest declares the exact targets it wants; the prompt lists them, and a grant covers only those. Asking for a target the grant does not cover prompts again (`wpmu.ui.target(address).request(why)` asks for exactly the permission the target needs and names the target in the prompt).

### Warnings

For a package that is not the client's own (not `Official`, not under `waypointmu/`) the prompt carries a plain-words warning when it asks for a screen permission that reaches beyond its own windows: a shell slot, the text area, another namespace's window.

- Named target: "This package is not from WaypointMU. It will be able to put things on your screen (status.right). Only allow it if you trust it." (`draw over your game text`, `draw over another package's window (<key>)` for the others.)
- Blank form (any target): "This package is not from WaypointMU. It asks to put things on ANY part of your screen ... Only allow it if you completely trust it. Safer: ask its author to name the exact places it needs." (`ANY window of ANY other package` for `ui:overlay.other`.)

The Package Manager shows the label "third party: can draw on screen" (the blank form: "third party: can draw ANYWHERE on screen") for as long as the package holds such a permission, and a per-package "On-screen items" switch. A package changing only its own windows gets no warning and no label. The client's own `waypointmu/*` packages are never warned, and skip the prompt only for the plain shell slots (`ui:slot`, `ui:bar`, named or blank), never for `ui:overlay.cover` or `ui:overlay.other`.

### Who can ever hold them

These are client extension API rules, not GMCP+ rules. What a game server sends (GMCP+ layouts, frames, regions, widgets, game lines, OOB messages) never holds, requests or is granted any of them and cannot create, move or remove an item in `shell:*` or in a window it does not own: the only way in is the script API, called by code the player installed or enabled. A package that arrived through a game's own package offer (`Pushed`) may ask only for the shell slots and its own windows, never `ui:overlay.cover` or `ui:overlay.other`.
