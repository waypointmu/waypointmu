# The WaypointMU client ABI: overview

The client ABI is what a package sees, whatever language it is written in: the `wpmu` host API, the permissions that gate it, the limits that bound it, the events it can listen to and the errors it gets back. JavaScript, Lua and TinyFugue (TF) reach the same host primitives; this section describes those primitives once. Per-language syntax is in `language-mapping.md`; the generated function list is `wpmu-api-reference.md`.

Pages in this section: `permissions.md`, `events-and-triggers.md`, `errors-and-limits.md`, `language-mapping.md`, `wpmu-api-reference.md`.

Everything here describes the code of this branch. The last section lists changes that were in progress while the page was written.

## 1. Package kinds and scope

From the gmcpkg rules (`gmcpkg/rules.json`, `kinds`):

| Kind | Targets | Entries | Permissions field | Scope |
|---|---|---|---|---|
| `world` | yes | yes | yes | world |
| `extension` | yes | yes | yes | global |
| `library` | yes | no (provides) | no | not fixed |
| `doc`, `skin` | no | no | no | not fixed |

Languages known to the packager: `lua`, `js`, `tf`, `mpackage`; `tf` is client-only and `mpackage` requires target `mudlet` (`rules.json`: `known_languages`, `client_only_languages`, `language_requires_target`).

Scope (docs/design/25-package-scope-activation.md, sections 1 and 3, written as a design; check the code before relying on details):

- A package is installed once into a library and runs only where it is activated: **global** (client scope, one execution context) or in a list of **worlds**.
- A world package gets "world reach" implicitly: its own world's session, triggers, GMCP, panels, scrollback, storage and files. It can never hold "client reach" (other worlds, the world list, app-wide UI, settings, the package manager, other packages, the TF interpreter). In code, `perm.Manager.Check` denies `CrossWorld` capabilities to a `WorldPkg` and `ErrWorldClientReach` rejects a manifest that declares one (`perm/perm.go`, `perm/reach.go`).
- Outside reach (network hosts, files outside the package's area, clipboard, notifications, processes, speech) is asked at first use for a world package; a global package declares it in its manifest.
- A package a game delivers is a world package, flagged `Pushed`; some capabilities (microphone) are never granted to it (`perm.Principal`).

Realms: the JS runtime keeps **one realm per package per world** and one runtime per world (`lang/js/runtime.go`, comment near line 134: realms are fully isolated and `script_memory` is enforced exactly per realm). A global (client-level) package has its own context outside every world (docs/design/24-execution-contexts.md).

## 2. Three languages, one host API

| Language | How it reaches the host | Source |
|---|---|---|
| JavaScript (QuickJS) | the global `wpmu` object, built from a table (`API` in `lang/js/api.go`); sync calls return values, async calls return Promises. A package of the standard also gets `start(api)`. | `lang/js/api.go`, `api_core.go` |
| Lua 5.1 (gopher-lua) | the global `wpmu` (the old `squat` is a deprecated alias) plus, in a world with the Mudlet layer, Mudlet-style functions; Go `(value, error)` becomes `value` or `nil, "message"` | `lang/lua/README.md`, docs/design/07-lua-mudlet.md |
| TinyFugue (gtfparser) | TF commands and functions; `/lua` and `/js` call into the other two, and scripts call `wpmu.tf.eval` | `lang/tf/README.md`, docs/design/08-tf-split.md |

The Lua `wpmu` table is smaller or differently shaped than the JS one in places (`wpmu.fs`, `wpmu.kv`, `wpmu.fetch` in Lua are separate modules in the design; the JS table has `fs`, `store`, `fetch`). Treat `wpmu-api-reference.md` as the JS shape only. See `language-mapping.md`.

## 3. Event model

All script code runs on the engine's single loop (`core.Loop`); there is no preemption between handlers. Three kinds of entry points:

- **Handlers** (line and prompt triggers, events, timers, GMCP listeners, UI callbacks): hard limit 1 s by default.
- **Aliases and commands** (typed input): hard limit 5 s.
- **Load** (script or package start): hard limit 5 s.

Callbacks passed to `wpmu` functions are registered by id; a callback that returns a rejected Promise is logged and counted like a throw (`cberr` in `lang/js/api_core.go`). Details in `events-and-triggers.md`.

## 4. Permission model

- A package declares permissions in its manifest (`permissions`, `rules.json` `permissions`); the player approves at install (world and global reach are separate prompts, docs/design/25 section 7). A capability that is not declared is asked for at first use (`wpmu.perm.request`) or denied, depending on reach and on who delivered the package.
- At call time the host asks `perm.Manager.Check(principal, capability)` and gets `Allow`, `Deny` or `Ask` (`perm/perm.go`). `Ask` surfaces as a denial that tells the package to call `wpmu.perm.request`.
- Denial text (one wording, `Realm.check` in `lang/js/api.go`, `deniedNeeds` in `api_core.go`): `wpmu.<fn>: permission denied: <pkg> needs the "<perm>" permission, which it does not have`; for a permission that would be asked: `... which it does not have yet (ask with wpmu.perm.request)`, or, for a permission the package declared, `... (the player is being asked; the call is repeated if they agree)` (the player is asked at once and the call runs again on a yes). A call needing several lists all of them. Calls never open to packages say `permission denied: <pkg> may not call it, it is not for packages`.
- Packages of the standard (`start(api)`) have a second layer, the short permissions `send`, `lines`, `input`, `ui:commands`: `permission denied: <pkg> needs the "<permission>" permission, which it does not have` (`Realm.refusal`, `lang/js/api_core.go`).
- Developer mode and unsigned packages: a grant is keyed by the signer key (`ed25519:...`) or, for an unsigned package, by its content hash (`sha256:...`) (`perm.Principal.Hash`). `wpmu.screen` is limited to packages signed as `c/waypointmu/*` or a folder linked in developer mode (`lang/js/api_screen.go`, `errScreenTrust`). What else developer mode changes is not verified here; see docs/design/29 (the file named in the task, `29-trust-system.md`, does not exist in this tree; the nearest is `docs/design/11-package-repository.md`).

Full list: `permissions.md`.

**The permission model is the sandbox.** Dynamic code (`eval`, `Function`, dynamic `import()`) is allowed and gets no extra power: it runs in the same realm, with the same `wpmu` and the same checks, and `import` resolves only inside the package (plus its declared libraries and `cairn`). Time, memory, timers and recursion are limited per realm. What this guarantees, how it is tested (`lang/js/sandbox_hostile_test.go`) and the honest limits are in `permissions.md`, "What the sandbox guarantees and how it is tested".

## 5. Limits and the watchdog

From `core/limits.go` (`DefaultScriptLimits`); each is a setting of the same name:

| Setting | Default | Meaning |
|---|---|---|
| `script_soft_deadline` | 100 ms | a handler running longer is logged |
| `script_deadline` | 1000 ms | handler hard limit; the call is interrupted |
| `script_alias_deadline` | 5 s | hard limit for typed-input aliases and console |
| `script_load_deadline` | 5 s | hard limit for loading |
| `script_memory` | 64M | world packages; exact per realm in JS |
| `script_memory_ext` | 128M | client extensions |
| `lua_max_instructions` | 50,000,000 | per Lua call |
| `script_send_rate` | 50 per second | excess sends are dropped |
| `script_breach_max` / `script_breach_window` | 3 / 60 s | hard breaches within the window disable the package |
| `script_max_waits` / `_package` / `_time` | 256 / 64 / 1 hour | scripts waiting (`wpmu.sleep`) |

JS-specific: at most 256 timers per package, minimum interval 10 ms, 16 widget trees per package (`MaxTimers`, `MinTimer`, `MaxTreesPerPk`, `lang/js/api_core.go`).

A hard breach (interrupt, or out of memory) is counted per realm; the third within the window switches the package off and tears the realm down (`Realm.breach`, `lang/js/runtime.go`). Messages: `errors-and-limits.md`. The user can stop a running script with "Stop this script" (watchdog `Call.Stop`), reported as `stopped by the user`.

## 6. Storage

| Mechanism | Per | Quota | Source |
|---|---|---|---|
| `localStorage` (JS, web style) | package per world | 5 MiB of keys and values (`DefaultLocalStorageQuota`); over it throws `QuotaExceededError` | `lang/js/api_storage.go` |
| `wpmu.store.kv` / `wpmu.store.get/set/...` | package per world | not verified in the JS binding; gmcpkg lists `storage` 16 MiB as a package limit (`rules.json` `limits`) | `api.go` |
| `wpmu.store.db` (SQLite) | package per world | not verified | `lang/js/stores.go` |
| `wpmu.fs` | package's own `files/` folder | not verified | `lang/js/stores.go` |
| `api.storage` (standard packages) | package | host-defined (`PackageStorage`) | `api_core.go` |

Layout on disk: `<Root>/<world>/<kind>-<id>/` with `files/` and `store.sqlite` (`store.json` in a `wpmu_nodb` build). All names are escaped, so a package cannot reach outside its folder. With no storage wired, calls fail with `storage is not available`.

## 7. Errors

Sync calls throw; async calls reject with an `Error` carrying `name` and `message` (`__wpmu_settle`). A stub throws `wpmu.<name> is not implemented yet`. Handler failures are logged as `js: <pkg>: <handler>: <error>`. Catalogue: `errors-and-limits.md`.

## 8. Lifecycle

For a package of the standard (`lang/js/api_core.go`, `startLifecycle`, `end`): `start(api)` runs, then `install` (first run, no last-run version) or `upgrade` (`{from, to}` when the stored version differs), then `enable`; the host stores the version as last run. `disable` is raised when the package is about to go; `remove` follows on uninstall and clears last-run. `connect` and `disconnect` follow the world's connection. `forget` is raised when the player closes the world's tab (`Engine.Dismiss`, and the attached tab's close through `Engine.ForgetWorldHistory`); a package that keeps channel or chat history clears it. Library-level states (installed, active, suspended, broken) and activation-level states (running, waiting, failed, breached, stopped, excluded) are defined in docs/design/25 section 1.2 (design).

`reload` re-runs the package with a fresh realm. Not verified beyond the design.

## 9. Differences between clients

| Capability | Desktop client | Terminal `wpmu` | Web (wasm) | Studio / headless |
|---|---|---|---|---|
| Panels, windows, menus (`wpmu.ui.*`) | yes | no: GUI-only calls return unsupported/throw (design 07: `nil, "unsupported"` in Lua) | planned: React renderer on the main thread (docs/design/31) | `headless/headless.go` only grants `ui:world`, `store`, `media` (line 945) |
| Mudlet compatibility layer | yes | not verified | no (docs/design/31) | not verified |
| Native dialogs, exec | official extensions only | not verified | no | no |
| Storage (`Stores`) | yes (disk) | yes | designed as OPFS plus IndexedDB, SQLite deferred; whether wired is not verified | not verified |
| Network from packages (`fetch`) | host-gated by `net:<host>` | same | page CSP applies; package Workers get `connect-src 'none'` in the design (docs/design/15-web.md, section on sandboxing); game mirrors libraries same-origin because of CORS | not verified |
| Speech | yes | not verified | dropped | not verified |

Use `wpmu.display()` and `wpmu.supports(name)` at run time instead of assuming a client (`api.go`: `display`, `supports`).

## 10. Standard names and package-host behaviour added with this version

- Standard browser-style names (`self`, `DOMException`, `Event`/`CustomEvent`/`EventTarget`, `AbortController`/`AbortSignal`, `crypto`, `Blob`/`File`/`FormData`, `navigator`, `reportError`, a lazy `fetch`) are installed by a prelude when the name is absent; the three host primitives behind them are `wpmu.crypto.random`, `wpmu.crypto.digest` and `wpmu.navigator.info` (in the golden and the generated reference). `window` and `document` are not defined; `WebSocket` is not built. See [JavaScript compatibility](../compat/javascript.md#globals-a-package-sees). Source: `lang/js/api_stdnames.go`, `lang/js/README.md`.
- The golden file's `globals:` line (`setTimeout setInterval clearTimeout clearInterval queueMicrotask console`) is a fixed string written by `lang/js/api.go`; it does not list the standard names above.
- An async handler's rejection is logged like a synchronous throw; a package that hits the breach limit is marked `breached`, stays off across restarts and is revived by `/package -e <id>` (see [errors and limits](errors-and-limits.md)).
