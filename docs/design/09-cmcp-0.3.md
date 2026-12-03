# CMCP 0.3

Status: approved 2026-12-02

## The game ships JavaScript, the client runs it like a website

0.3 keeps everything 0.2 got right (gating, the three planes, scopes and epochs, subscriptions with merge patches, verbs instead of text, content addressed by hash, origin pinning) and replaces JSON layout packs with **script packages**: JavaScript source that runs in a sandboxed QuickJS realm inside that world's runtime, without a prompt, and draws through the engine's widget tree. Anything beyond the sandbox asks once. 0.2 stays available for comparison through **cmcp-0.2**, the client's first QuickJS module: a built-in TypeScript extension that turns 0.2 JSON into widget-standard elements and holds the CMCP protocol core for both editions. No CMCP client logic is written in Go.

| Figure | Meaning |
|---|---|
| 0.3 | edition; wire token `Cobra 0.3` |
| 1 | QuickJS runtime per world, one realm per package |
| 0 | prompts for a package that stays in its sandbox |
| never | bytecode on the wire |

Route of a package: Announce (`Welcome.packs` kind script) -> Fetch (inline or announced route) -> Verify (sha256, sig, `.wpk`, manifest) -> Pin (version -> hash per origin) -> Compile (locally, bytecode cached) -> start in a realm of the world runtime (QuickJS, 64 MiB, one per world; realms e.g. `fs-vitals 1.2.0`, `fs-radar 0.4.1`, built-in `cmcp-0.2` holding the CMCP core) -> mount, patch into the `waypointmu/ui` widget tree (bindings evaluated natively, no JS per frame) -> every head renders it: GUI, terminal, reader, headless (forwards). Refused: other hosts, files, worlds, input, OS, unless granted.

Scripts run where the session is held (wpmu, `wpmu --headless`, or the WaypointMU Client's in-process engine). Remote heads never run game code; they receive the widget model over `ext.head`.

## 1. What changes from 0.2, and why

0.2 was data only: a layout pack could describe a screen but never compute anything, so every game-specific idea (a radar mode, an inventory that sorts, a map that follows the player) had to become a new widget in both clients. 0.3 moves that logic to the game, in a language every web developer already writes, under a sandbox strict enough to run without asking.

| 0.2 rule | 0.3 |
|---|---|
| Part 1, non-goals: "does not run code from the game on the client" | Replaced: the client runs game JavaScript **only** as script packages under parts 4 and 5 of this document. Nothing else a game sends is ever executed. |
| 12.1.2 "No remote code. No script, shader or plugin is ever downloaded or executed" | Replaced by: "Remote code is JavaScript source in a script package, compiled by the client, run in a realm of the world's sandboxed runtime. No bytecode, native code, shader, WebAssembly or plugin is ever accepted." |
| 12.6 Reserved: scripted themes, jailed remote Lua | Closed. The jailed tier is JavaScript, and covers themes, screens and logic alike. No remote Lua tier will be added. |
| Content kinds `layout, sounds, art, theme, definition` | Adds `script`. `layout` packs are a 0.2-only kind; 0.3 has no JSON screens on the wire (a package may bundle JSON and mount it itself). |
| Each squatter peer fetched and rendered packs itself (4.5) | The squatter (wpmu, formerly gtf) runs script packages; peers are heads and receive the widget model. Sound and art files are still fetched by hash. |
| 12.1.6 textport and input bar inviolable | Kept, and enforced by the renderer, not by trusting the package. |
| Everything else: gating, handshake shape, scopes, epochs, contexts, subscriptions, envelope, merge patches, verbs, events, sound, origin pinning, hash-before-use, cache, limits | Kept as written in 0.2, with the additions in part 10. |

### Why JavaScript, and why without a prompt

A web page runs its site's scripts with no prompt because the browser, not the user, keeps them contained: the page cannot read your files, reach other sites' data, or run programs. 0.3 makes the same promise per world. A package can do everything a 0.2 pack could, plus logic, and nothing that leaves its world. That is why 0.3 packages are **on and silent** by default (Security tab: "Game JavaScript packages: On"), while Mudlet packages, which can reach the shell, stay **Never** by default.

### Decisions

- **Source, not bytecode.** Games ship ES module source (TypeScript compiled to JS). QuickJS treats untrusted bytecode as untrusted native code; the client compiles and caches its own.
- **One runtime per world.** All of a world's packages share one QuickJS runtime and its 64 MiB cap; each package gets its own realm (global object) inside it. Packages cannot see each other.
- **Bindings stay native.** A package builds the tree once and binds props to data paths. Live data updates the screen without calling JavaScript, so busy screens cost no script time.
- **One CMCP core, in TypeScript.** Handshake, scopes, epochs, seq, merge patches and pack decisions are handled once, by the CMCP core inside the built-in `cmcp-0.2` extension (QuickJS), not by Go. A package reads clean, current state through `wpmu.cmcp.*`; it cannot apply stale data or skip a check.
- **The game is the trust root.** As with a website, a 0.3 package is trusted exactly as much as the game that sent it, within the world's sandbox. The client protects the player's machine, other worlds and the player's input, not the game from itself.

## 2. Negotiation: two editions on one server

1. A client that speaks 0.3 **MUST** announce `Core.Supports.Set` with the token `Cobra 0.3`, matched by first word as in 0.2 (3.1). A client that also speaks 0.2 adds `Cobra 0.2`: the 0.2 wire rename (0.2 part 12.4) ships in the same release as `Cobra 0.3`, and a server **MUST** accept both `Cobra 2` and `Cobra 0.2` as edition 0.2 (Q-C035).
2. The version is an **edition string**. The integer `2` on the wire means edition `0.2`. Editions compare numerically part by part: `0.3 > 0.2`.
3. `Cobra.Server.proto` lists the editions the server speaks for this connection, as strings, with `2` kept as an integer for 0.2: `["0.3", 2]`. The client **MUST** pick the highest common edition and send it in `Cobra.Hello.proto` (a string for 0.3).
4. A server **MUST** keep one protocol state per connection and **MUST NOT** change edition on a live connection (0.2 3.1.2). One game serves 0.2 and 0.3 clients side by side; the test game on nexus does this already for v1 and 0.2.
5. A 0.3 server with an old client follows 0.2 part 3.2 unchanged: serve what the client speaks, or nothing and the upgrade line. Every pairing still ends in a working text game.
6. A client with JavaScript switched off (Security: "Game JavaScript packages: Off", wpmu `/set js_packages=off`) **MUST NOT** announce `Cobra 0.3`. A wpmu built with the `wpmu_nojs` tag has no `lang/js` and announces no CMCP at all (C19).

### Client setting: which edition

| Value | Announces |
|---|---|
| `auto` (default) | `["Cobra 0.3", "Cobra 0.2"]` |
| `0.3` | `["Cobra 0.3"]` |
| `0.2` | `["Cobra 0.2"]`: the comparison mode; screens come from the built-in interpreter (part 7) |
| `off` | nothing; plain text |

WaypointMU Client: Game interfaces tab, per world. wpmu: `/set cmcp=auto|0.3|0.2|off` and `/worldset <world> cmcp=...`, extending today's `cmcp` variable.

### Handshake for 0.3

```
Client -> Core.Hello         {"client":"wpmu","version":"0.1.0"}
Client -> Core.Supports.Set  ["Cobra 0.3", "Cobra 0.2"]

Server -> Cobra.Server       {"proto":["0.3",2],"server":"Evennia","game":"Frontier Space",
                              "max":65536,"def":{"id":"fspace","version":"3.0.0","sha256":"9f1c...","size":9120}}

Client -> Cobra.Hello        {"proto":"0.3",
                              "client":{"name":"wpmu","version":"0.1.0","kind":"squatter"},
                              "max":262144,
                              "render":{"kind":"cell","surfaces":["screen","panel"]},
                              "scripts":{"api":1,"lang":["js"],"max_pkg":4194304,
                                         "cache":[{"id":"fs-vitals","version":"1.1.0","sha256":"77ab..."}]},
                              "widgets":{"cmcp.radar":1},"audio":{"play":true,"formats":["ogg","wav"]},
                              "packs":{"formats":[1],"inline":true,"https":true,"cache":[]},"defs":[]}

Server -> Cobra.Welcome      {"proto":"0.3","session":"s-7f3a91","commands":[...],
                              "assets":{"origin":"https://game.example:4443","base":"/cmcp/v1"},
                              "packs":[{"id":"fs-vitals","kind":"script","version":"1.2.0",
                                        "sha256":"c3d0...","size":48211,"inline":true,
                                        "url":"https://game.example:4443/cmcp/v1/blob/c3d0...",
                                        "sig":{"alg":"ed25519","key":"<b64>","sig":"<b64>"},
                                        "needs":{"proto":"0.3","api":1},"start":"auto"}]}
```

Surfaces wpmu announces: `screen, panel` today; `screen, panel, dock, overlay` once front/tui implements them (C25). `float` and `window` are not terminal surfaces.

`Hello.scripts` is new: `api` is the JS API version the client offers (part 4.3), `lang` is always `["js"]` in 0.3, `max_pkg` the largest archive it accepts, `cache` the script packages it already holds (at most 16). `render` describes the richest attached head, as in 0.2 4.5; a headless wpmu with no heads still runs packages, so the server **MUST NOT** withhold script packages because `render` is absent.

## 3. The script package

### Archive

A script package is a **`.wpk`** file: a tar archive compressed with zstd, with `manifest.json` as the first entry (R2a: our own formats use zstd; `.mpackage` zip is only read for Mudlet compatibility). Only regular files and directories are allowed. Its identity is `(id, version, sha256)` where `sha256` is over the `.wpk` bytes, exactly as 0.2 packs (10.1).

| Path | What |
|---|---|
| `manifest.json` | required, first in the tar, below |
| entry (e.g. `main.js`) | an ES module; the only file the client runs first |
| `*.js` | further modules, imported by relative path only |
| `*.js.map` | optional source maps, used for error reports |
| `assets/` | images (png, webp, gif) and JSON data, read with `wpmu.pkg.asset()`; fonts are not allowed |

### Limits (client MUST enforce, reject whole)

| Item | Limit |
|---|---|
| Archive | 4 MiB (`Hello.scripts.max_pkg` may be lower) |
| Unpacked total | 16 MiB; ratio to the compressed archive at most 20 (decompression bomb); zstd window at most 8 MiB |
| Files | 512; names match `[A-Za-z0-9._/-]{1,200}`, no `..`, no leading `/`, no symlinks, hard links or device entries, no duplicates |
| One JS module | 2 MiB |
| Inline delivery | up to 128 KiB, as 0.2 10.2 |
| Running packages per world | 8 |

### manifest.json

The manifest uses the shape of 06 and 11, with a `cmcp` block for the protocol.

```
{
  "id": "fs-vitals",                 // [a-z0-9][a-z0-9._-]{0,63}
  "version": "1.2.0",                // semver
  "kind": "world-package",
  "language": "js",
  "entry": "main.js",
  "publisher": {"name": "Frontier Space",
                "key": "ed25519:4Qm...b8"},  // optional; must match the pack's sig key
  "permissions": [],                 // asked at first use, never at load
  "needs": {"engine": "^0.1.0", "api": 1, "edition": "0.3",
            "features": ["widget.gauge", "widget.slider", "widget.button"]},
  "display": {"frontends": ["gui", "tui"]},
  "cmcp": {
    "scopes": ["ship"],              // unloads with these scopes' owner changes
    "views": {"ship.console": "helm"},   // context type -> view name
    "subscribe": ["Space.Nav"]       // held while the package runs
  }
}
```

- `id` and `version` **MUST** equal the pack entry's; a mismatch rejects the package.
- `needs.api` greater than the client's `scripts.api`: not loaded, reported `refused/needs`. `needs.engine` and `needs.features` follow the registry rules (11).
- `display.frontends` omitting the primary head's front end: the package still runs (it may serve a GUI head that attaches later) but its views mount nothing on that head.
- Unknown manifest keys are ignored.

### Delivery, pinning, caching, upgrade

| Step | Rule |
|---|---|
| Announce | A `kind:"script"` entry in `Cobra.Welcome.packs` (or a re-Welcome). `start`: `auto` (run when fetched) or `context` (run when a context whose type is in its `cmcp.views` is pushed). Default `auto`. |
| Fetch | 0.2 part 10 unchanged: inline with `Cobra.Pack.Get` up to 128 KiB, otherwise HTTPS from this connection's announced route; native side only; same origin rule, timeouts and retries. |
| Verify | SHA-256 of the archive, size, signature if present (over the 32 raw hash bytes, ed25519), archive limits, manifest schema, then every module parsed. Any failure rejects the whole package; the previously pinned version, if any, keeps running. |
| Pin | Per origin (game host:port), package id and version (C11): the client records `version -> sha256` at first successful load; every world entry for the same game shares the pin, while grants stay per world. The same version with another hash **MUST** be refused (`Cobra.Pkg.State refused/hash_mismatch`, one notice line). A higher version replaces it. |
| Signer | Signed: the first key seen per (game host, id) is pinned (trust on first use); a new key with a new version applies with one notice line; a rotation entry signed by the old key switches silently. Unsigned: only the hash pin applies. |
| Compile and cache | The client compiles each module and caches bytecode locally, zstd-compressed (R2b), keyed by `sha256(module source) + engine id + engine version + api`. Bytecode is never sent, shared between machines, or loaded from any other source. |
| Cache file header | Every cached bytecode file starts with: magic `WPBC` and the cache format version; the **fingerprint**: QuickJS module and version, QuickJS bytecode format number, the **Client API version** (one number waypointmu bumps whenever `wpmu.*` changes shape) and build options such as stripped debug info; the waypointmu version (diagnostics only); the source sha256. On load the header is checked against the running build: any mismatch discards the file and recompiles from source, so a stale file costs one compile and never a crash. |
| Cache layout and eviction | One folder per fingerprint: `~/.wpmu/cache/js/<fingerprint>/<sha256>.wpbc`, so two clients of different versions (wpmu and the WaypointMU Client, or an old and a new build sharing `~/.wpmu`) never write over each other's files. Writes are atomic (temp file, then rename). Each run touches a marker in its own folder; a folder unused for 30 days (`script_cache_keep`, configurable) is deleted at startup. Bumping the cache format version gives a new folder, which is how a forced wipe is done. |
| Built-in extensions | Built-ins (cmcp-0.2, later others) are not embedded in the binary (R6): they are libraries installed from waypointmu-libs and loaded from disk like any package, compiled into the cache on first run. |
| Upgrade | Fetched and verified while the old version runs. At the next idle point: old version's `stop("upgrade")`, its realm destroyed, new version started. No in-memory state is carried; packages persist what they need in `wpmu.store`. |
| Rollback | The previous version is kept. If the new one fails to load, or throws 3 uncaught errors in its first minute, the client reverts to the previous one and reports `failed/rolled_back`. |
| Grants on upgrade | Keyed by signer key, or by hash when unsigned (06): a signed upgrade keeps its grants; an unsigned upgrade asks again. |
| Cache size | Archives share the 0.2 pack cache (256 MiB, per game host, LRU of unreferenced entries). |

## 4. The runtime contract

### 4.1 Lifecycle

1. **Load.** Realm created in the world's runtime; `wpmu` global installed; the entry module evaluated. Package load (module evaluation plus `start`) has a hard 5 s deadline (C7). Top-level code **MUST NOT** mount UI (mounting is refused until start).
2. **Start.** `start(ctx)` exported by the entry is called once CMCP is `ready` and the package's scopes have current owners (or immediately for `scopes: []`), within the same 5 s load budget. Returning a promise is allowed; it must settle within that budget.
3. **Run.** Handlers fire on events, timers, data, contexts and widget actions, each a separate call under the call budget (4.4).
4. **Scope change.** When the owner of a scope listed in `cmcp.scopes` changes, the CMCP core first clears that scope's contexts, subscriptions and the trees their views mounted (0.2 6.1 atomic clear), then raises `scope` to the package. The package itself keeps running.
5. **Stop.** `stop(reason)` if exported, deadline 500 ms; then the realm, its timers, triggers, trees and hooks are destroyed. Reasons: `disconnect`, `bye`, `upgrade`, `server` (`Cobra.Pkg.Stop`), `user` (kill switch), `overrun`, `error`.

A reconnect is a new handshake and a new start. The runtime itself lives as long as the world has a running package.

```ts
// entry module shape
export function start(ctx: StartContext): void | Promise<void>
export function stop(reason: StopReason): void   // optional

interface StartContext {
  world: string            // world name
  session: string          // session id
  edition: "0.3"
  pkg: { id: string, version: string, sha256: string }
}
```

### 4.2 Views: how contexts become screens

0.2 named a layout pack in a context; 0.3 names a **view** a package registers. The definition's context type carries `"view": "fs-vitals/helm"`, or the package maps types itself in `cmcp.views`.

1. `Cobra.Context op:"push"` arrives; the CMCP core applies it (rev, priority, subscriptions) exactly as 0.2 part 8.
2. The core finds the view: `Cobra.Layout` for that context if set (a view name such as `fs-vitals/helm-compact`), else the definition's `view`, else the package's `cmcp.views` entry, else the built-in text screen.
3. It calls the view function with a `View` handle. Anything the view mounts belongs to that context.
4. On `pop`, `Cobra.Context.Close`, scope change or stop, the core unmounts the context's trees itself; the view's `onClose` runs afterwards, for cleanup only.
5. The surface (screen, panel, dock, float, overlay) is chosen by the context type's `presentation` list and the head, as 0.2 11.1 and 04 say; a view does not choose it.

```ts
wpmu.cmcp.views.register("helm", (view: View) => {
  const tree = view.mount({ widget: "col", children: [ ... ] })
  view.on("evade", () => wpmu.cmcp.cmd("helm.evasive"))
  view.onClose(() => { /* nothing to unmount: the engine did */ })
})
```

### 4.3 The JavaScript API a package sees (api 1)

One global, `wpmu`, with the same names as the Lua binding (07; Lua spells multi-word names in snake_case) and the Go packages (03). Standard ECMAScript built-ins and `setTimeout`/`setInterval`/`clearTimeout`/`queueMicrotask`/`console` are present. There is no `fetch`, `XMLHttpRequest`, `WebSocket`, `process`, `require`, DOM, `WebAssembly` or worker. `import` resolves only relative paths inside the package. Calls that touch disk, database or network return promises.

| JS | Does | Go | Lua (Mudlet name where one exists) |
|---|---|---|---|
| `wpmu.cmcp.edition, .definition(), .commands()` | edition, current definition, command catalogue | CMCP core in cmcp-0.2 (TypeScript), relayed by the engine | wpmu.cmcp.\* |
| `wpmu.cmcp.scopes(), .contexts()` | current owners and context stack | CMCP core in cmcp-0.2, relayed | wpmu.cmcp.\* |
| `wpmu.cmcp.data(pkg)` | current frozen data document | CMCP core in cmcp-0.2, relayed | wpmu.cmcp.data |
| `wpmu.cmcp.on(ev, ...)` | scope, context, data, event, sound, msg, welcome | event.Bus | registerAnonymousEventHandler |
| `wpmu.cmcp.subscribe(pkg, {rate_ms}) / unsubscribe` | held while the package runs | CMCP core in cmcp-0.2, relayed | wpmu.cmcp.subscribe |
| `wpmu.cmcp.cmd(verb, args) -> Promise<Reply>` | catalogue verbs only | CMCP core in cmcp-0.2, relayed | - |
| `wpmu.cmcp.post(type, data) -> Promise` | Cobra.Pkg.Msg to the game | CMCP core in cmcp-0.2, relayed | - |
| `wpmu.cmcp.views.register(name, fn)` | view provider for contexts | ui.Trees | - |
| `wpmu.cmcp.pack(id), .theme(id)` | verified content packs | CMCP core in cmcp-0.2 (fetched with wpmu.fetch) | - |
| `wpmu.gmcp.get(path), .tree()` | merged GMCP state | gmcp.State | gmcp table |
| `wpmu.gmcp.on(pkg, fn), .send(pkg, data)` | GMCP events and sending (cmcp-0.2 receives Cobra.\* this way) | gmcp.State, event.Bus | registerAnonymousEventHandler("gmcp.X"), sendGMCP |
| `wpmu.gmcp.supports.add(entry) / .remove(entry)` | Core.Supports entries (cmcp-0.2 adds "Cobra 2" while enabled for the world) | gmcp.State.AddSupports, RemoveSupports | wpmu.gmcp.add_supports |
| `wpmu.events.on/off/raise` | engine and custom events | event.Bus | registerAnonymousEventHandler, raiseEvent |
| `wpmu.ui.mount(spec, tree) -> Tree` | a widget tree on a surface | ui.Trees.Mount | wpmu.ui.mount |
| `wpmu.ui.bind(tree, node, prop, path)` | bind a prop to a data path; the host updates it without a JS call | ui.Trees.Bind | wpmu.ui.bind |
| `wpmu.ui.setData(root, value)` | publish a data tree bindings can read (cmcp-0.2 uses "cmcp") | ui.Trees.SetData | wpmu.ui.set_data |
| `Tree.patch(ops), .set(id, prop, v), .unmount(), .on(ev, fn)` | change and listen | ui.Trees.Apply, Emit | wpmu.ui |
| `wpmu.ui.workspace(spec) -> Workspace` | a full-screen tool workspace (needs `ui:workspace`) | ui.Trees.OpenWorkspace | wpmu.ui.workspace |
| `wpmu.ui.notice(text, tone)` | one notice line | ui | echo / cecho |
| `wpmu.display(), wpmu.supports(name)` | primary head capabilities, feature levels | display.Registry | wpmu.display, wpmu.supports |
| `wpmu.head.on("attach"\|"detach"\|"display", fn), .list(), .echo(id, text), .variant(id, session, patch)` | forwarding hooks for its own world | head.Hooks, Hub | wpmu.head.\* |
| `wpmu.media.play/stop/pause/load(cue)` | sounds and music | media.Player | playSoundFile, Client.Media |
| `wpmu.session.send(text), .echo(spans), .world, .capture(cmds, opts) -> Promise` | its own session; capture needs `session:capture` | session.Session | send, echo, wpmu.session.capture |
| `wpmu.triggers.add({pattern, style, fn}) / remove` | triggers on its own world's lines; cursor highlight and gag | trigger.Registry (js matcher) | tempRegexTrigger, ... |
| `wpmu.commands.add(name, fn, opts)` | a client command (extensions) | Engine.Commands | wpmu.commands.add |
| `wpmu.store.kv.get/set/delete/keys -> Promise` | private key/value | store.KV | wpmu.kv (sync) |
| `wpmu.store.db.query/exec -> Promise` | private SQLite | store.DB | db: (sync) |
| `wpmu.fs.read/write/list/remove -> Promise` | private folder; granted dirs under /granted | vfs.FS | io, lfs (sync) |
| `wpmu.fetch(url, {sha256, maxSize}) -> Promise` | https; announced routes; other hosts need `net:<host>`; sha256-checked cache | fetch.Client (worker) | wpmu.fetch (sync), getHTTP |
| `wpmu.perm.has(cap), .request(cap, why) -> Promise<boolean>` | permissions beyond the sandbox | perm.Manager | wpmu.perm.\* |
| `wpmu.pkg.info, .asset(path) -> Promise<bytes\|json>` | its manifest and files | pkg | - |
| `wpmu.timer.after/every, setTimeout/setInterval` | timers on the loop clock | timer.Timers | tempTimer |
| `wpmu.log.info/warn/error, console.*` | script console | engine log | debugc, display |

The complete signatures are the TypeScript declaration file of part 8; it is generated from the same table `lang/js` registers, so the two never drift. A call outside a package's rights returns a rejected promise or throws `PermissionError`; a GUI-only feature on a terminal returns `{ok:false, how:"none"}` and never throws.

### 4.4 Deadlines, memory and errors

| Limit | Value | On breach |
|---|---|---|
| Handler call (event, data, timer, trigger, widget action, hook) | soft 100 ms, hard 1000 ms | soft: logged with the handler name; hard: interrupted, error |
| Alias handler for typed input | hard 5 s | interrupted, error |
| Forwarding hook call | 2 ms | hook switched off for that head (05) |
| Package load (module evaluation and `start`) | hard 5 s | package fails to load, previous version kept |
| `stop` | 500 ms | realm destroyed anyway |
| Memory, per world runtime | 64 MiB (`script_memory`) | allocation fails inside the call; the call fails |
| Stack | 1 MiB | RangeError |
| Hard breaches (deadline or memory) | 3 in 60 s per package | that package (not the world) is disabled (`overrun`), shown in Security with Re-enable |
| Timers | min interval 10 ms, 256 live per package | clamped; excess refused |
| Text sent to the game | 50 lines a second per package | excess dropped, one notice |
| `Cobra.Cmd` from a package | the verb's `rate_per_s` and `limits.cmd_rate_per_s` | rejected promise `rate` |
| `Cobra.Pkg.Msg` | 20 a second, 64 KiB each | rejected promise |
| Widget trees | 2048 nodes, depth 32 per tree; 16 trees per package | mount or patch rejected |
| Private files, store | 32 MiB each per package per world | write rejected |

All limits can be overridden per world (C7).

**Errors**
- An uncaught exception or rejected promise in a handler ends that call only. The error, with its stack mapped through the package's source maps, goes to the script console (WaypointMU Client: Scripting tab; wpmu: a `%` line when `/set script_errors=show`, the log otherwise).
- The client reports errors to the game with `Cobra.Pkg.Error` when the player allows it (Security: "Send script errors to the game", default **on** for 0.3 packages, since it is the game's own code; Q-C031). Reports carry package id, version, message, the mapped stack in package paths only, and a count; at most one report per distinct message per 10 s. No local paths, no other packages' frames.
- 3 uncaught errors within the first minute after an upgrade trigger rollback (part 3).

**Kill switch**
- Per world (Security tab, world menu, wpmu `/scripts off -w world`) and global. It stops every package of the world with reason `user`, unmounts their trees, and sends `Cobra.Pkg.State stopped/user` for each, so the game can fall back to text hints. The session continues.
- The game **MUST NOT** re-offer a stopped package on the same connection; the client ignores it until reconnect or the player switches packages back on.

## 5. Security model

**What a 0.3 package gets without asking**
- Its world's CMCP state: scopes, contexts, subscribed data, events, the command catalogue, and `Cobra.Cmd` for catalogue verbs.
- Its world's GMCP state and `sendGMCP` for that session.
- Its world's output lines: triggers, highlight, and gag on its own world only; the player's "show gagged" reveals gagged lines (Q-C033).
- Sending raw text to its own session, rate-limited to 50 lines a second and echoed as package-sent; a per-world switch in Security limits a world's packages to catalogue verbs only (Q-C032).
- Typed input reaches a package's JS aliases after gtfparser's path and Lua aliases, at the send boundary (C14).
- Widget trees inside its world's area on the surfaces the head offers.
- Sound and music through `wpmu.media`, from its sound packs or its own assets.
- A private folder and a private store, per package per world.
- `wpmu.fetch` to this connection's announced asset routes (0.2 10.3, 10.4 rules), sha256-checked and cached.
- `wpmu.display()` and `wpmu.supports()`.
- Forwarding hooks on its own world's traffic: attach, detach, display, head-only echo and per-head variants. Not input hooks.

**Asked at first use, remembered per world:** `net:<host>`, `notify`, `clipboard:write`, `fs:read:<dir>`, `fs:write:<dir>`, `ui:workspace` (06 names). The call waits on a promise while the head that owns prompts asks; Deny is remembered for the session. Requests never interrupt typing: the prompt waits until the input line is empty or the player opens it.

**What a game can never do**
- Run anything except JavaScript source in its world's runtime: no bytecode, native code, WebAssembly, shaders, plugins, Lua.
- Reach another world, another package's realm, or a client extension.
- See what the player types while the server has echo off (passwords) or any no-echo send; read the input bar; read keystrokes other than those sent to its own focused widgets; read the clipboard.
- Cover, clip, imitate or take focus from the textport and the real input bar (0.2 12.1.6), or flash more than 3 times a second.
- Contact any host other than the announced routes without a grant; follow cross-origin redirects; open URLs, windows or links without a player click on a link widget.
- Run programs (`process` is never granted to a game package), touch files outside its folder without a grant, read the player's credentials or world records.
- Change Security settings, grants, other packages, or the client's own UI outside its world.
- Install input hooks, or forwarding filters on other worlds' traffic.
- Run on a remote head, or keep running after the kill switch, a disconnect, or `Cobra.Bye`.
- Bypass a check by declaring a permission in its manifest: manifest permissions are only a list of what it may later ask for.

0.2's hostile-content limits (10.3) still apply to every message and file. A package that breaks a rule is stopped and reported; the session continues as text.

## 6. The three planes carry over; the built-in CMCP core applies them, packages read them

| Plane | 0.2 | 0.3 | How a package reads it |
|---|---|---|---|
| Content | definition, layout, theme, art, sounds packs; cached by hash | adds `script`; `layout` only on 0.2 connections. Themes, art and sound packs unchanged | `wpmu.pkg.asset(path)` for its own files; sound packs by name through `wpmu.media`; theme tokens through the widget standard |
| Control | `Cobra.Scope`, `Cobra.Context`, `Cobra.Layout` with one shared `rev` | unchanged; `Cobra.Layout.layout` and the definition name views instead of packs | `wpmu.cmcp.scopes()`, `.contexts()`, events `scope` and `context`, and views (4.2) |
| Live data | envelope `{seq, owner, epoch, full, d}`, RFC 7386 merge patches, subscriptions with `rate_ms` | unchanged | `wpmu.cmcp.data(pkg)` returns the current frozen document; `on("data", pkg, fn)` after each applied message; widget `bind` paths with no JS at all |

### What the CMCP core does before a package sees anything

The core is TypeScript in the built-in `cmcp-0.2` extension's realm. A 0.3 package calls `wpmu.cmcp.*`; the engine relays those calls to the core's realm in the same world runtime (a host call table, no shared objects). Go supplies only generic services: GMCP transport and `Core.Supports`, `wpmu.fetch` with its sha256 cache, `.wpk` verification, pinning and compiling, widget trees and binding evaluation, permissions.

- Applies control messages in `rev` order, drops old revs, and does scope clears atomically.
- Checks `owner` and `epoch` on every data message and drops stale ones; applies `full` snapshots and merge patches; requests `Cobra.Resync` on a seq gap.
- Holds subscriptions as the union of contexts, packages (`cmcp.subscribe`, `wpmu.cmcp.subscribe`) and peers, within `limits.max_subs`.
- Assigns `Cobra.Cmd` ids, checks the verb is in the catalogue and its `args` spec, applies rate limits, and routes `Cobra.Reply` to the promise.

A package therefore never sees a stale owner, a half-applied patch or a reply meant for someone else.

### Bindings: data to screen with no JavaScript

A widget's `bind` maps a prop to a 0.2 data path (`@Space.Damage.Stat:hull.cur`) or to a CMCP expression (0.2 6.8: total, side-effect free, depth 16, length 512). The core publishes each applied document with `wpmu.ui.setData("cmcp", ...)` and registers bindings with `wpmu.ui.bind`; the host evaluates them natively whenever their data changes, at most once per head frame, and sends patches to heads. JavaScript runs only for logic: a package that only displays data spends no script time after start.

Also bindable: `@gmcp.Char.Vitals.hp` (the merged GMCP tree), `@store.<key>` (the package's own KV, for state it computes), `@display.depth`.

## 7. cmcp-0.2: the client's first QuickJS module

The 0.2 JSON style is retired as a design but kept for comparison. Instead of the two native screen implementations that exist today (gtf `internal/client/cmcp*.go`, about 3.3k lines, and squatClientDaemon `pkg/engine/cmcp*.go`, about 3.4k), both clients run one built-in extension, **cmcp-0.2**, written in TypeScript against the public `wpmu.*` API, with no private hooks. It is the client's first QuickJS module: it converts the 0.2 JSON blobs (definitions, layout packs, merge-patched data) into widget-standard design elements, and so proves that QuickJS and the widget tree can carry a real interface. Per R6 it is a script library, not part of any binary: the source lives in waypointmu-libs at `cmcp-0.2/src` (strict TypeScript modules: model for negotiation, definitions, scopes, contexts and live data; core for the handshake, transfers, packs, commands and sound; layout and view for packs, themes and windows), is bundled with esbuild (`make cmcp-0.2`), installed next to the binary, loaded into each world's QuickJS runtime with `js.Runtime.LoadExtension`, and can be switched off per world like any extension. It is also listed in the package registry (11) so it can update between client releases. The engine services it needs are generic API entries (API version 3): `wpmu.gmcp.claim/release` (a per-session namespace whose messages arrive one by one), `wpmu.crypto.sha256`, `wpmu.encoding.base64ToText`, and `ui._raw.cmcpEval/cmcpCheck`; bindings use the native `=cmcp:` dialect so data never wakes JavaScript. No CMCP client logic is written or merged in Go.

### Switch-over (C19)

1. The WaypointMU Client gets 0.2 only through the extension. squatClient's Go and TypeScript 0.2 controller and renderer are not carried over.
2. wpmu keeps gtf's native Go 0.2 client until the extension passes the same tests: the existing CMCP 2 live tests against the test game, plus side-by-side screens in the GUI and the terminal.
3. Then gtf's native 0.2 code is deleted.
4. The cmcp repo keeps the spec, schemas and Go types for servers and tests; client-side logic lives only in the extension.

On a 0.3 connection the same TypeScript CMCP core (waypointmu-libs `cmcp-0.2/src/core.ts`) runs in the extension's realm and serves `wpmu.cmcp.*` to 0.3 packages; the 0.2 layout translator stays idle.

### Who does each part of 0.2

| Part of 0.2 | Done by |
|---|---|
| Negotiation | extension: `Cobra.Hello` after `Cobra.Server`; it calls `wpmu.gmcp.supports.add("Cobra 2")` while enabled for the world, so the host advertises the gate |
| Scopes, owners, epochs | extension state, one instance per world runtime |
| Context stack, subscriptions | extension, sending `Cobra.*` through `wpmu.gmcp.send` |
| Live data | extension: snapshot, RFC 7386 merge patches, `seq` and stale-owner checks; the applied document goes to `wpmu.ui.setData("cmcp", ...)` |
| Packs | extension decides what to fetch; the host does the work: `wpmu.fetch` (https, size caps) and a cache keyed by sha256 |
| Layout packs | extension maps 0.2 widgets, `props`, `bind` and `on` onto widget-standard nodes with `wpmu.ui` (mostly 1:1: the widget standard is built on CMCP's node model) |
| Bindings | registered with `wpmu.ui.bind`; the host re-evaluates them on data change, without a JS call per value |
| Clicks | widget event, catalogue and rate check in the extension, then `Cobra.Cmd` through `wpmu.gmcp.send` (or the verb's text form through `wpmu.send`) |
| Themes, art, sound | 0.2 theme packs to theme tokens; sprites to image widgets; `Sound.*` to `wpmu.media` |
| Native in Go (generic, not CMCP) | GMCP transport, widget trees and binding evaluation, the `cmcp.*` domain widgets (radar, scope, helm-controls...), fetch and cache |

### How it receives 0.2 and draws

1. The extension is signed with an official key, ships inside both binaries, and is loaded into the world's runtime as a realm with the **extension** principal and only the permissions it needs: `gmcp:Cobra`, `gmcp:supports`, `fetch:game-packs`, `ui:world`.
2. It subscribes to `Cobra.*` with `wpmu.gmcp.on("Cobra", ...)` and to the data packages it holds; the engine has no CMCP code of its own.
3. It fetches layout, theme and definition packs with `wpmu.fetch`, which checks the sha256 and caches the bytes.
4. For each context it picks the layout (0.2 5.5 fallback chain), mounts the translated tree with `wpmu.ui.mount`, and binds props to its `cmcp` data tree with `wpmu.ui.bind`, so live data needs no JavaScript per value.
5. Clicks come back as widget events; it checks the verb and sends `Cobra.Cmd`.

```ts
// waypointmu-libs cmcp-0.2/src/index.ts (bundled with esbuild; a library, R6)
import { Core } from "./core"        // gating, scopes, epochs, contexts, subscriptions, merge patches, Cmd ids
import { translate } from "./layout"  // 0.2 layout pack node -> widget-standard node

export function start() {
  const core = new Core()
  wpmu.gmcp.supports.add("Cobra 2")                  // the gate, while enabled for this world
  wpmu.gmcp.on("Cobra", (m) => core.control(m))      // Server, Welcome, Scope, Context, Layout, Reply
  core.onData((pkg, doc) => wpmu.ui.setData("cmcp", { [pkg]: doc }))  // after seq, owner, epoch checks

  core.onPack(async (p) => {                         // announced in Welcome
    const r = await wpmu.fetch(p.url, { sha256: p.sha256, maxSize: p.size })
    core.packReady(p, JSON.parse(new TextDecoder().decode(r.body)))
  })

  core.onContext((ctx) => {                          // push: 0.2 5.5 fallback chain
    const { pack, screen } = core.layoutFor(ctx)
    const tree = wpmu.ui.mount(translate(screen.root, pack.tokens), { surface: ctx.presentation })
    for (const b of core.bindings(screen)) wpmu.ui.bind(tree, b.node, b.prop, "@cmcp." + b.path)
    tree.on("action", (a) => core.command(a))        // catalogue and rate check, then Cobra.Cmd via wpmu.gmcp.send
    core.onClose(ctx, () => tree.unmount())
  })
  core.onSound((s) => wpmu.media.play(core.cue(s)))
}

// translate: CMCP node -> widget tree node (04, section 1)
function translate(n: CmcpNode, tokens: Tokens): UiNode {
  return {
    id: n.id, widget: coreName(n.widget),           // "bar" -> "gauge", "radar" -> "cmcp.radar"
    props: n.props, bind: n.bind, on: n.on,          // paths and expressions unchanged
    layout: n.layout, label: n.label, show_if: n.show_if,
    children: (n.children ?? []).map(c => translate(c, tokens)),
  }
}
```

Consequence (C19): wpmu links `lang/js` by default, because CMCP of any edition will need it once the native 0.2 path is removed. QuickJS here is pure Go, so no cgo. A `wpmu_nojs` build tag builds without it and speaks no CMCP. The binary size is measured and reported, not gated.

## 8. Developer tooling

### Types

`@waypointmu/api` (npm) ships `wpmu.d.ts` for api 1. It is generated by `go generate` in `waypointmu/lang/js` from the registration table that also builds the runtime bindings and the Lua reference, so the declarations, the runtime and the Lua names cannot disagree. Each declaration carries its doc comment, the Go function it calls, and which front ends support it.

### wpmupkg

One Go command (and a library the WaypointMU Client and wpmu embed) that game developers run; it is the same tool the registry (11) uses:

| Command | Does |
|---|---|
| `wpmupkg init` | a starter package: manifest, `main.ts`, `tsconfig.json`, the types |
| `wpmupkg build` | bundles with esbuild (embedded in squatClient today, carried into the WaypointMU Client) to ES2023 modules, external source maps, checks the manifest, the size and archive limits and the API version, writes the `.wpk` (tar + zstd) and prints its sha256 |
| `wpmupkg sign` | ed25519 signature over the hash; key rotation entries |
| `wpmupkg verify` | what a client will check, offline |
| `wpmupkg serve` | serves `/cmcp/v1/blob/<sha256>` for a local game, as `cmcp-host` does |

### Reload during development

A developer points a world at a folder instead of the game's package: WaypointMU Client Extensions tab, developer mode, "Use folder for *fs-vitals* in this world"; wpmu `/pkg dev -w frontier fs-vitals ~/src/fs-vitals`. The client builds the folder with its embedded esbuild, watches it, and on change stops and restarts the package in place (`stop("upgrade")`, new realm, `start`). Pinning is suspended for that package only, a banner shows "development copy", and the setting never syncs or persists past the session unless saved.

### Errors reach the developer

- Stacks are mapped through the package's `.map` files before they are shown or reported, so the developer sees `src/helm.ts:42`, not bundle offsets.
- `Cobra.Pkg.Error` delivers them to the game (part 4.4); the reference game logs them per package and version.
- `console.log` and `wpmu.log` go to the script console, tagged with the package, rate-limited to 100 lines a second.
- `/pkg inspect fs-vitals` (wpmu) and the Packages tab (WaypointMU Client) show memory, call time per handler, overruns, mounted trees and grants.

## 9. Worked example: a helm console package, end to end

### src/main.ts

```ts
import type { StartContext, View } from "@waypointmu/api"

export function start(ctx: StartContext) {
  wpmu.cmcp.views.register("helm", (view: View) => {
    const narrow = wpmu.display().frontend === "tui"
    view.mount({
      widget: "col", label: "Helm",
      children: [
        { id: "hull", widget: "gauge", label: "Hull",
          bind: { value: "@Space.Damage.Stat:hull.cur",
                  max:   "@Space.Damage.Stat:hull.max" },
          props: { gradient: !narrow } },
        { id: "speed", widget: "slider", label: "Warp",
          props: { min: 0, max: 9, step: 1 },
          bind:  { value: "@Space.Nav.speed" },
          on:    { change: { cmd: "helm.speed", args: { warp: "$value" } } } },
        { id: "evade", widget: "button", props: { text: "Evasive" },
          on: { click: { callback: "evade" } } },
      ],
    })
    view.on("evade", async () => {
      const r = await wpmu.cmcp.cmd("helm.evasive", {})
      if (!r.ok) wpmu.ui.notice(r.hint ?? "Refused", "warn")
    })
  })

  wpmu.cmcp.on("event", (ev) => {
    if (ev.type === "hit" && ev.data?.cid === "self")
      wpmu.media.play({ name: "hull-hit", tag: "combat" })
  })
}

export function stop() {}
```

### Build and announce

```
$ wpmupkg build
fs-vitals 1.2.0  48211 bytes  sha256 c3d0...  api 1  modules 3
$ wpmupkg sign --key ~/.keys/frontier.ed25519
$ cp dist/fs-vitals-1.2.0.wpk game/cmcp/blobs/c3d0...
```

The game adds the pack entry to its `Welcome.packs` and sets the context type's view in its definition:

```json
"contextTypes": {
  "ship.console": {"scope":"ship","view":"fs-vitals/helm",
                   "presentation":["dock","panel","screen"],"dock":"right"}
}
```

### On the wire

```
Server -> Cobra.Welcome   {... "packs":[{"id":"fs-vitals","kind":"script",
                            "version":"1.2.0","sha256":"c3d0...","size":48211,"inline":true,...}]}
Client -> Cobra.Pack.Get  {"id":"fs-vitals","version":"1.2.0","sha256":"c3d0..."}
Server -> Cobra.Pack.Data {"id":"fs-vitals","sha256":"c3d0...","part":1,"parts":4,"data":"..."}   x4
          (client: hash, sig, .wpk limits, manifest, parse; pin 1.2.0 = c3d0...; compile; start)
Client -> Cobra.Pkg.State {"id":"fs-vitals","version":"1.2.0","sha256":"c3d0...","state":"started"}
Server -> Cobra.Scope     {"rev":1,"scope":"ship","owner":{"id":"acs-resolute","epoch":1}}
Server -> Cobra.Context   {"rev":2,"op":"push","context":{"key":"console","ctx":1,
                            "type":"ship.console","subscribe":[{"pkg":"Space.Nav","rate_ms":500}],
                            "commands":["helm.speed","helm.evasive"]}}
          (engine: view fs-vitals/helm -> mount; bindings fed by data, no JS per update)
Server -> Space.Nav       {"seq":1,"owner":"acs-resolute","epoch":1,"full":true,"d":{"speed":3,...}}
          (player drags Warp to 5 in the WaypointMU Client, or presses Right in wpmu)
Client -> Cobra.Cmd       {"id":7,"cmd":"helm.speed","args":{"warp":5},"epoch":1}
Server -> Cobra.Reply     {"id":7,"ok":true}
          (player clicks Evasive: callback "evade" runs in the realm)
Client -> Cobra.Cmd       {"id":8,"cmd":"helm.evasive","args":{},"epoch":1}
Server -> Cobra.Reply     {"id":8,"ok":false,"err":"denied","hint":"Engines offline"}
```

The same package draws a gradient gauge and a slider in the WaypointMU Client, and an eighth-block bar with a `├──●──┤` slider in wpmu, from one tree.

## 10. Message catalogue

Every 0.2 message keeps its fields and rules. Listed: what 0.3 adds or changes. A 0.3 message is sent or accepted only on a connection that negotiated 0.3.

### Changed

| Message | Dir | 0.3 change |
|---|---|---|
| `Core.Supports.Set` | C->S | token `Cobra 0.3`; may be listed with `Cobra 0.2` (servers also accept the old `Cobra 2`) |
| `Cobra.Server` | S->C | `proto` is an array of edition strings, with integer `2` meaning 0.2: `["0.3",2]` |
| `Cobra.Hello` | C->S | `proto` `"0.3"`; new `scripts` `{api, lang, max_pkg, cache[{id,version,sha256}]}`; `render` describes the richest attached head and may be absent while packages still run |
| `Cobra.Welcome` | S->C | `proto` `"0.3"`; `packs` entries of `kind:"script"` with `start` `auto\|context` and `needs {proto, api}`; `layout` kind not used |
| `Cobra.Layout` | S->C | `layout` names a view `<package>/<view>` |
| definition `contextTypes` | content | `view` replaces the layout reference |
| `Cobra.Pack.Get/Data/Cancel/Fail` | both | also carry `kind:"script"` packs; limits as 0.2 10.2 |
| `Cobra.Error` | S->C | new codes below |

### New

| Message | Dir | Fields | Rules |
|---|---|---|---|
| `Cobra.Pkg.State` | C->S | `id`, `version`, `sha256`, `state` `loaded\|started\|stopped\|failed\|refused\|disabled`, `reason`, `text?` | sent on every change. Reasons: `user`, `overrun`, `error`, `upgrade`, `rolled_back`, `hash_mismatch`, `needs`, `limits`, `signature`, `policy` (JS packages switched off). Lets the game fall back to text |
| `Cobra.Pkg.Error` | C->S | `id`, `version`, `message`, `stack[{file,line,col,fn}]`, `count`, `t` | only if the player allows; package paths only; one per distinct message per 10 s |
| `Cobra.Pkg.Msg` | both | `id` (package), `type`, `data` | a private channel between a game and its own package, outside the data plane: one-off replies, bulk data on request. 64 KiB, 20 a second each way; unknown package ids ignored |
| `Cobra.Pkg.Stop` | S->C | `id`, `reason` | the game asks the client to stop a package (e.g. before announcing a fix); the client stops it with reason `server` and answers `Cobra.Pkg.State` |

### New error codes

| Code | Meaning |
|---|---|
| `pkg_unknown` | `Cobra.Pkg.Msg` or `Pkg.Stop` for a package the server did not announce on this connection |
| `pkg_rate` | a package exceeded its `Pkg.Msg` rate |
| `view_unknown` | reported in `Cobra.Pkg.State` text when a context names a view no running package registered; the client shows the built-in screen |

## Decisions applied

Every conflict and open question is settled in 01-decisions.md and applied above: call and load limits with the per-package disable rule (C7); typed-input order (C14); `.wpk` tar+zstd packages (R2a, Q-C036) and zstd bytecode caches (R2b); hash pins per origin (C11); the surfaces wpmu announces in two stages (C25); `wpmu_nojs` and the native 0.2 path kept until the JS extension reaches parity (C19); error reports on by default with package paths only (Q-C031); raw text allowed but rate-limited, with a per-world verbs-only switch (Q-C032); gagging on a package's own world only (Q-C033); `Cobra 0.2` renamed in the same release as `Cobra 0.3` (Q-C035); CMCP 0.2 via the cmcp-0.2 extension (R4). The cross-document rulings are in the other documents too: `wpmu.head.*` and `head.Hooks` (C1, C2), slow-head resync (C3), one runtime per world with realms (C5), the Preferences permission names (C8), the manifest kind (C9), grants on upgrade (C10), widget callbacks (C12), node layout fields (C13), native `cmcp.*` widgets (C20), layout pack format 1 (C21) and async JS file and store calls (C22).

Built on: cmcp/spec CMCP-0.2.md (parts 1-4, 8, 10, 12), 10-security.md, 11-evolution.md (11.x scripted themes), 20-protocol-v2.md; and 02 to 06.
