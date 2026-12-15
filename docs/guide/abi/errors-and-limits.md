# Errors and limits

Source: `lang/js/runtime.go`, `lang/js/api*.go`, `core/limits.go`, `core/watchdog.go`. Messages are quoted from the code; `<...>` is filled in at run time.

## How errors reach a package

- Sync call: the JS function throws an `Error`.
- Async call: the Promise rejects with an `Error` whose `name` and `message` come from the host (`__wpmu_settle` in `lang/js/api.go`).
- Handler (trigger, timer, event, command) that throws or whose Promise rejects: logged as `js: <pkg>: <handler>: <error>`, counted for the listener (`gnError`), and the realm carries on.
- Stub function: `wpmu.<name> is not implemented yet`. Stubs in the current golden: `commands.add`, `head.on`, `media.play`, `pkg.asset`, `pkg.info`, `session.send`, `ui.notice`.

## Limit errors

| Message | Cause | Fix |
|---|---|---|
| `js: <pkg>: <handler>: js: call interrupted at its hard limit` | a handler ran past `script_deadline` (1 s), alias past `script_alias_deadline` (5 s), load past `script_load_deadline` (5 s). The log also carries `script call interrupted at its hard limit`. Counts as a breach. | Yield (use `wpmu.sleep` or timers), split the work; raise the setting only for your own use. |
| `js: <pkg>: <handler>: out of memory (script_memory): <engine error>` | the realm hit the memory ceiling (default 64M world package, 128M extension). Counts as a breach. | Hold less data; use `wpmu.store`. |
| `package disabled after <n> hard breaches within <window>` (logged at error level; for the defaults `3 hard breaches within 1m0s`) | `script_breach_max` breaches inside `script_breach_window`; the realm is torn down. Error value: `js: package disabled after repeated limit breaches`. | Fix the cause; the player re-enables the package (state "breached", docs/design/25). |
| `js: <pkg>: <handler>: stopped by the user` | the player used "Stop this script". Not counted as a breach. | None. |
| `js: realm closed` | call into a realm that was closed | Do not keep callbacks after unload. |
| `a package may hold 256 timers` | `MaxTimers` | Cancel unused timers. |
| `localStorage quota exceeded` (name `QuotaExceededError`) | over 5 MiB | Use `wpmu.store`. |
| `a script wait over the limit` kinds (`script_max_waits`, `_package`, `_time`) | too many or too long `wpmu.sleep` waits; the exact text is not verified | Wait less. |

Soft limit: a call over `script_soft_deadline` (100 ms) is only logged, not interrupted. Sends over `script_send_rate` (50/s) are dropped, not errors (`core/limits.go`).

## Permission errors

See the denial table in `permissions.md`. Cause is always that the capability was not declared, not granted, or is not available to that kind of package. Fix: declare it in the manifest, call `wpmu.perm.request(cap, why)`, or move the code to an extension.

## Availability errors

| Message | Cause |
|---|---|
| `storage is not available` | the host passed no `Storage` option or an empty storage root (`Realm.storage`, `Stores.Open`) |
| `storage is not available in this client` | `api.storage` with no `PackageStorage` |
| `key/value store is not available` | storage exists but has no KV |
| `files are not available` | storage has no file system |
| `storage is closed` | the runtime shut down |
| `fetch is not available` | no fetch client wired |
| `GMCP is not available` | no GMCP state wired |
| `triggers are not available` | no trigger registry |
| `this client delivers no lines or input` | `api.on("line"/"input"/...)` with no registry |
| `no event "<x>" in this client` | unknown name given to `api.on` |
| `the clipboard is not available in this client` / `panel focus is not available in this client` / `sending is not available in this client` / `running programs is not available in this client` / `<folder> is not available in this client` | the host did not provide that service (web, terminal) |
| `TF is not available` | no TF host |
| `no current line (only inside a trigger handler)` | `wpmu.line.*` called outside a handler |
| `no such trigger` | `triggers.enable` with an unknown handle |
| `add({pattern, fn, ...}): pattern and fn are required` | bad trigger spec |
| `unknown trigger kind "<k>"` | `kind` not `line`, `prompt` or `alias` |
| `a command is a short word` | `api.on("command", name, fn)` name not `^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$` |
| `text: one line, no line breaks` | `sessions.send` text with CR, LF or NUL |
| `world: a world name expected` | bad world name |
| `encoding "<e>" is not supported (utf-8, utf-8-bom, latin1)` | `wpmu.dialog` |
| `http.request: opts: <err>` | bad options |

## After a breach: the package state

When the runtime switches a package off after `script_breach_max` hard breaches, it tells the package manager (`StdHost.Breached`); the activation gets reason `limits`, `/package list` shows state `breached` ("switched off after script limit breaches (/package -e <id> runs it again)"), the state is stored and survives a restart of the client, and `/package -e <id>` runs the package again and clears the mark. A client-wide package has no world to be switched off in, so it is not marked. Source: `pkg/mpkg/std.go` (`stdOffForLimits`), `std_ops.go`, `std_run.go`; test `TestStdBreachedStaysOffUntilEnabled`.

Messages of the script_max_waits limits and the KV and database quotas were not verified.

## More memory for a package of WaypointMU's own

A package's scripts run under the player's `script_memory` (64M by default; in Lua it bounds what one call may add). One of the client's own packages (shipped or signed as official, or a folder linked in developer mode) may ask for more in its manifest, up to 256:

```json
"attributes": { "script_memory_mb": 256 }
```

The same attribute applies to a JavaScript and a Lua entry. For any other package it does nothing.
