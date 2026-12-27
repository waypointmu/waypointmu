# Writing a JavaScript package

A practical guide to writing, testing, building and installing a JavaScript package for WaypointMU. It uses the
demo packages in the `demo-js-packages` repository, which were verified end to end on the desktop client, the
terminal client `wpmu`, Studio's engine host and the web client (2026-12-15). Where something was seen on only some
clients, that is stated. "Not verified" marks what I could not check.

Contents: [what a package is](#what-a-package-is) | [the manifest](#the-manifest) | [file layout and the entry module](#file-layout-and-the-entry-module) |
[commands, triggers and aliases](#commands-triggers-and-aliases) | [sending](#sending) | [storage](#storage) | [timers](#timers) |
[async patterns](#async-patterns) | [errors and logs](#errors-and-logs) | [permissions](#permissions) |
[testing without a game](#testing-without-a-game) | [building](#building) | [installing in developer mode](#installing-in-developer-mode) |
[debugging](#debugging) | [common mistakes](#common-mistakes) | [worked examples](#worked-examples) |
[changes since the demos were run](#changes-since-the-demos-were-run)

## What a package is

A package of the packaging standard (`format: 1`) is a `.mudcpk` archive: a manifest `mudpackage.json` plus files. A
JavaScript package has an entry of `lang: "js"`. The engine loads that file as an ES module in a realm of its own (one
realm per package per world, with its own memory limit), calls its exported `start(api)`, and from then on delivers
events (lines, typed commands, timers) to the functions the package registered.

What a package can use is described in [the compatibility page](../compat/javascript.md): the language is modern
ECMAScript; there is no DOM and no Node API; the game-facing calls are on `api` and `wpmu`.

## The manifest

`mudpackage.json` at the package root. The smallest runnable JavaScript package (this is `demo-hello`'s):

```json
{
  "format": 1,
  "id": "demo/demo-hello",
  "kind": "world",
  "version": "1.0.0",
  "title": "Demo: hello",
  "description": "Demo: hello: a WaypointMU JavaScript engine demo package (see README.md).",
  "scope": "world",
  "targets": [{ "platform": "waypointmu-engine", "versions": "*", "sandbox": "enforced" }],
  "permissions": [
    {"name":"lines","reason":"react to a line"},
    {"name":"send","reason":"send the reply"},
    {"name":"input","reason":"add /demo-hello"}
  ],
  "entries": [{ "lang": "js", "file": "main.js", "priority": 1 }]
}
```

| Field | Meaning |
|---|---|
| `format` | `1` |
| `id` | `<namespace>/<name>`, each part matching `[a-z0-9][a-z0-9._-]{0,63}` |
| `kind` | `world` for a package that runs for one world; `extension` (global) for client-wide packages |
| `version` | Semantic version; a change from the last run fires `upgrade` |
| `title`, `description` | Shown in the package manager |
| `scope` | `world` (default), `global`, or both |
| `targets` | `platform: "waypointmu-engine"` runs on the WaypointMU engine; `sandbox: "enforced"` says the code is written for a sandboxed host |
| `permissions` | What the package asks for, each with a reason shown to the player. See [permissions](#permissions) |
| `entries` | `{lang: "js", file, priority}`; the file is the entry module |

The `files` list (paths, sizes, sha256) is written by the build; you do not write it. The full manifest reference is
part II of the packaging standard (`gmcpkg-std/docs/02-declarations.md`).

## File layout and the entry module

```
my-package/
  mudpackage.json
  main.js          <- entry
  lib/
    helpers.js     <- imported relatively
```

Imports must be relative (`./lib/helpers.js`, `../x.js`) and stay inside the package, or one of `"cairn"` (the
client's UI library), a library the package declares, or `"@<id>/<path>"` (a linked package). Bare npm names and
`node:` modules are an error. There is no bundler step required, but a package may be bundled into one file. Imported
files are loaded from source each time the package starts.

The entry module exports `start`:

```js
export function start(api) {
  // register commands, triggers, timers here
}
export function stop(reason) {  // optional
  // tidy up; listeners, timers and triggers are removed for you afterwards
}
```

- `start(api)` is called once, after the module has evaluated, inside a 5 s load deadline. `api` is the standard's core
  API (`on`, `off`, `timer`, `log`, `send`, `read`, `storage`, `panel`) laid over the GMCP+ `gnext` object. The global
  `wpmu` is also available.
- `start` may be `async`; if it rejects, the error is logged.
- `export default` is not read as the entry. `export { start }` and `export * from` lists also work.
- `api.package.id` and `api.world` hold the package id and world.
- Lifecycle events: `api.on("install", fn)` (first ever run), `"upgrade"` (with `{from, to}`), `"enable"`, `"disable"`,
  `"remove"`, `"connect"`, `"disconnect"`.

Source: `lang/js/runtime.go` (`entryTail`, `rootSource`, `start`), `lang/js/api_core.go`, `lang/js/api.go` (`__wpmu_start`),
`demo-js-packages/packages/*`.

## Commands, triggers and aliases

**Typed commands** are the simplest way to give the player something to type.

```js
api.on("command", "demo-hello", (rest) => { /* rest is what followed the name, "" if nothing */ });
```

- The name matches `^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`.
- Needs the `input` permission (a client-wide package may declare `ui:commands` instead).
- It matches the **raw typed line**, with **no leading slash**: typing `demo-hello there` runs it; typing
  `/demo-hello there` did not in the terminal client (`% demo-hello: no such command or macro`) and whether other clients
  strip a `/` was not verified. The permission prompt says "add /demo-hello", which is misleading.
- The command consumes the line: it is not sent to the game.
- If two packages register the same command name, only one answers (observed with `demo-ok` in two demos); the host now logs a warning naming both packages.

**Line events**, for lines from the game:

```js
api.on("line", (text) => { ... });       // every line and prompt; needs "lines"
api.on("prompt", (text) => { ... });
```

**Typed-input events**:

```js
api.on("input", (text) => {
  return "replacement";   // a string replaces the typed text
  // return false;        // swallow it (nothing is sent)
  // return true / undefined: leave it unchanged
});
```

Needs `input`. A command already consumed for the same line is not seen.

**Triggers with patterns** (the `wpmu` API) give regular expressions and captured groups:

```js
const h = wpmu.triggers.add({
  pattern: '^(\\w+) says, "hello demo"$',     // default style is regex
  fn: (m) => { m.line; m.groups[1]; m.named; },
});
wpmu.triggers.enable(h, false);
wpmu.triggers.remove(h);
```

Spec fields: `pattern`, `style` (`regex` default, plus `substr`, `exact`, `begin`), `kind` (`line` default,
`prompt`, `alias`), `name`, `group`, `priority`, `shots`, `nocase`. Inside a line trigger `wpmu.line.text()`,
`wpmu.line.gag()` (hide the line) and `wpmu.line.replace(text)` change what is shown. A line trigger needs `lines`; an
`alias` trigger (matches typed input) needs `input`.

Source: `lang/js/api_core.go` (`coreOn`, `coreRule`), `lang/js/api.go` (`addTrigger`),
`demo-js-packages/results/wpmu-terminal.md` (finding 1, finding 5).

## Sending

`api.send(text)` sends one line to the game. It needs `send` and returns `true`; without the permission it throws
(a catchable `Error`). The limits table has a send rate (`script_send_rate`, default 50); whether it applies to JavaScript sends was not verified. `api.send(text, ...)` with further
arguments goes to the richer GMCP+ `gnext.send` instead.

```js
api.send(`say Hello, ${name}!`);
```

Typed input that a command consumed is never sent; a package that wants the original sent calls `api.send` itself.

## Storage

`api.storage` is a small key-value store private to the package: `get(key)` returns the stored value or `null`,
`set(key, value)` stores any JSON value, `delete(key)` removes it. It is synchronous and kept across restarts.

```js
const n = (api.storage.get("greeted") || 0) + 1;
api.storage.set("greeted", n);
```

Other stores, for larger or structured data:

| API | Kind | Notes |
|---|---|---|
| `localStorage` | sync, strings | Browser semantics; 5 MiB per package per world; `QuotaExceededError` beyond |
| `wpmu.store.kv.get/set/delete/keys` | async, JSON values | Promises |
| `wpmu.store.db.query/exec` | async, SQL | Promises; `exec("CREATE TABLE ...")`, `query("SELECT ... ?", arg)` |

Storage depends on the client providing it. On the desktop client, `wpmu` terminal and Studio's run host it works. In
the headless host and in the web client as first verified, `store.*` rejects with `storage is not available` and
`api.storage` throws `api.storage.get: storage is not available in this client`; write code that catches it if you
target the web client. Another package's keys are not visible.

Source: `lang/js/api_core.go` (`coreStorage`), `api_storage.go`, `demo-js-packages/results/*.md`.

## Timers

```js
setTimeout(fn, ms); setInterval(fn, ms); clearTimeout(h); clearInterval(h);
api.timer(ms, fn);                 // once
wpmu.timer.after(ms, fn); wpmu.timer.every(ms, fn); wpmu.timer.cancel(h);
await wpmu.sleep(ms);              // a promise
```

The minimum delay is 10 ms (smaller values are raised), a package may hold 256 timers, and `setTimeout` does not pass
extra arguments to the function. Timers are removed when the package stops.

## Async patterns

Handlers may be `async`; `await wpmu.sleep(ms)` waits without blocking the client. Rules to know:

1. Every call into your code gets a deadline. The synchronous slice of an async handler (up to the first `await`, and
   each slice after it) has the handler limit, 1 s for triggers and events, 5 s for typed commands. The total time of an
   async handler is not capped.
2. Microtasks run before the call returns, before any host callback. With `await null`, `Promise.then` and
   `queueMicrotask` the order is: sync part, then the microtasks in queue order, then timers and `wpmu.sleep` by time.
3. `Promise.all`, `race`, `allSettled` work as usual.
4. Host calls (`wpmu.store`, `wpmu.fs`, `wpmu.fetch`, `wpmu.sleep`) return promises settled on a later turn, never
   inside the call that created them.

## Errors and logs

| What happens | What you see |
|---|---|
| A handler throws synchronously | Logged as `js: <pkg>: <handler>: <error>` (terminal: `% js <pkg> error: js: <pkg>: command x: Error: ...`) |
| An `async` handler rejects | Logged the same way (the worktree logs it through the callback-error path); in the terminal client before this fix the failure was silent |
| `start` throws or rejects | The package fails to load; the error is reported |
| A call runs past the hard deadline | `js: call interrupted at its hard limit`; counts as a breach |
| Memory over the limit | `out of memory (script_memory): out of memory`; counts as a breach |
| Three breaches within 60 s | `package disabled after 3 hard breaches within 1m0s`; the package stops answering until it is disabled and re-enabled |

Writing logs: `api.log("info"|"warn"|"error", text)`, `wpmu.log.info/warn/error(text)` and `console.log/info/warn/error`
(arguments joined; non-strings as JSON).

**Where to read logs, per client** (from the verification reports):

| Client | Where |
|---|---|
| Desktop | The Developer Tools console; `api.log` is not shown in the ordinary window |
| `wpmu` terminal | The client log as `log` lines (the demo harness showed them); errors appear as `% js ...` lines |
| Studio | The Run panel's report (the engine host's `log` reports) |
| Web | The browser console (debug level); errors and warnings are shown as `% pkg: text` lines in the page. The Script Log dialog crashed when verified, so it is not a usable view |

To see output from inside the page without logs, `wpmu.events.raise("name", text)` raises an engine event; the demos use
it for their harness.

## Permissions

Declare what the package needs in `permissions`; the player grants it at install or at first use. A call without its
permission throws a catchable `Error`.

| Permission | Needed for |
|---|---|
| `lines` | `api.on("line"/"prompt")`, line triggers |
| `send` | `api.send`, `wpmu.items.*` (with `lines` and `input`) |
| `input` | `api.on("input")`, alias triggers, `api.on("command")`, `wpmu.items.*` |
| `ui:commands` | `api.on("command")` (client-wide packages only; a world package declares `input`) |
| `net:<host>` | `wpmu.fetch`, `wpmu.http.request` to that host |
| `fs:read:<dir>`, `fs:write:<dir>` | Files in a folder the player picks |
| `notify`, `media`, `process`, `ui:menu` | Notifications, sound, starting a process, menu items |

Never available to packages: `wpmu.session.disconnect` (`permission denied: <pkg> may not call it, it is not for packages`). `wpmu.perm.has("net:host")`
answers whether you have a grant; `await wpmu.perm.request(cap, why)` asks the player.

A denial has one wording for every call: `api.send: permission denied: demo/demo-permissions needs the "send" permission, which it
does not have`, or `wpmu.fetch: permission denied: demo/demo-permissions needs the "net:example.org" permission, which it does not have`. A call needing several permissions lists all of them.

Source: `gmcpkg-std/docs/02-declarations.md` (section 3 table), `lang/js/api_core.go` (`contain`),
`demo-js-packages/packages/demo-permissions/README.md`.

## Building a page with `dom`

`dom` is a global (like `json`): a small element tree with the browser's names, which the client turns
into its own components. It is for converted widget scripts and for anyone who would rather write HTML
and CSS than a component tree. There is no browser behind it: nothing is laid out or measured.

```js
const doc = dom.create(`<style>.hp { color: #e66 }</style>
  <div id="hp" class="hp">100</div><button id="heal">Heal</button>`);
doc.getElementById("heal").addEventListener("click", () => {
  wpmu.send("cast heal");
  doc.getElementById("hp").textContent = "healing";
  wpmu.ui._raw.patch(tree, doc.changes());
});
const tree = wpmu.ui._raw.mount({ kind: "panel" }, doc.compile());
```

(`wpmu.ui._raw.wm.window(spec, doc.compile())` puts it in a window instead.)

- `doc.compile()` gives the component tree; `doc.changes()` gives the patches since the last `compile()`
  or `changes()`. Nothing is redrawn until you apply one of them.
- A component's id is the element's `id` when that is unique on the page.
- `click`, `change`, `input`, `submit` and `keydown` (Enter in a text box) reach listeners, and bubble to
  the document. `e.target.value` and `.checked` are what the player entered. A click listener on a box
  also makes its buttons, links and `data-*` elements clickable, so delegation works.
- A flex box is a row or column, a grid a grid, a box with a CSS border a framed box, a table rows of
  cells; `input`, `select`, `progress`, `svg` and `img` are their components. An empty child with a
  percentage width and a background, in a box with a height or a background, is a gauge.
- `el.scrollTop = el.scrollHeight` or `el.scrollIntoView()` make a scrolling box follow its newest content.
- `dom.unsupported()` lists the CSS properties read and what is never done; `doc.unsupported()` lists
  what this page used that was left out.
- Limits: 8 documents a script (`doc.close()`), 512 KiB of markup at once, 20000 nodes and 2 MiB a
  document, 5000 components a tree.

In Lua the same objects take `:` calls (`doc:getElementById("hp")`, `el.classList:add("low")`), properties
keep the dot, and lists count from 1.

## Testing without a game

The demo repository ships a native check that loads each package into the real engine host (`waypointmu/headless`: loop,
trigger registry, window manager, the lang/js runtime with default limits), feeds game lines and typed input, and asserts
what each package's README documents:

```
sh scripts/check-engine.sh            # all packages, about 18 s
sh scripts/check-engine.sh -short     # skips the 15 s auto-disable test
```

It needs only Go and the sibling checkouts named in its `go.work` (`../waypointmu`, `../gmcpkg`, `../go-pcre`). The
headless host has no package storage, so `store.kv`/`store.db` reject there and `api.storage` is unavailable. Use the
harness in `check/check_test.go` as a template: it records `log`, `send` and `error` reports and waits for expected text.

Studio's Run panel (the same engine host, with storage) is the interactive route. Studio's design preview does not run
`wpmu`/`api` packages: it is for GMCP+ `start(g)` scripts, and shows `wpmu is not defined`.

Source: `demo-js-packages/README.md`, `scripts/check-engine.sh`, `check/check_test.go`, `results/studio.md`.

## Building

```
gmcpkg check SRC                                       # check a source folder, list what ships
gmcpkg build -dir packages/demo-hello -out demo-hello.mudcpk   # unsigned, for developer mode
```

`gmcpkg build` writes the `files` list into the manifest and produces an **unsigned** `.mudcpk`, which clients install
only in developer mode. The demo repository builds all of its packages with `sh scripts/build.sh` (to `dist/<name>.mudcpk`).
To publish a signed package, see `gmcpkg pack` (`-key`, `-cert`) and the trust parts of the packaging standard.

## Installing in developer mode

An unsigned package installs only after developer mode is on.

| Client | Steps |
|---|---|
| `wpmu` terminal and the desktop client's input line | `/package developer on` (answer yes to the consent), then `/package install /path/to/demo-hello.mudcpk`. The player is asked for the permissions (`input` is a one-key prompt: 1/2/3/n, which swallows typed lines meanwhile). `/package list`, `/package -d demo/demo-hello` (disable), `-e` (enable), `/package uninstall demo/demo-hello` |
| Desktop client window | Package manager, turn Developer mode on, install the `.mudcpk` from disk. Not driven by me; the verification drove the same engine through code |
| Web client | Preferences, Scripting: Developer mode, then the Package Manager's "Install from URL or name" box with a **file path in the browser's file system** (upload the file with the File Manager first). An http URL is refused (`not an https address`). The package list in the manager was empty when verified, so there is no uninstall button |
| Studio | Open the folder `packages/<name>` as a package source directly, run it in the Run panel |

After a client restart the installed, enabled packages start again. A package the runtime switched off after hard breaches shows state `breached` in `/package list`, stays off across restarts, and `/package -e <id>` runs it again.

Source: `demo-js-packages/README.md`, `results/desktop-client.md`, `results/wpmu-terminal.md`, `results/web.md`.

## Debugging

- Put an `api.log("info", ...)` at the top of `start` and in each handler; read the log where your client shows it.
- Watch for `js: <pkg>: ...` error lines: a missing permission, a thrown error or a breach.
- A command that does nothing: check the permission (`input` or `ui:commands`) and that you typed it with no slash.
- A trigger that never fires: `wpmu.stats()` returns the world's JavaScript definitions and timers.
- `wpmu.perm.has("send")` tells you whether a grant exists.
- A script that hangs is stopped at its hard deadline (1 s trigger, 5 s command) and the client stays responsive.
- Studio's engine host runs your package with the real engine and shows reports.

## Common mistakes

Collected from the four verification reports.

1. **Typing `/name` for a package command.** The command is the raw line; no leading slash. (Terminal client.)
2. **Forgetting a permission.** `api.send` without `send`, `api.on("input")` without `input`, `triggers.add` alias without
   `input`. Declare it in `permissions` and handle the denial with `try`/`catch`.
3. **Relying on storage in every client.** Headless and the first web verification have no package storage; catch the
   rejection.
4. **Two packages registering the same command.** Only one answers.
5. **An unhandled error in an `async` command used to disappear** in the terminal client; log in a `try`/`catch` of your own
   if you must see it on older builds.
6. **A busy loop.** `while (true) {}` or a long computation is cut at 1 s (triggers) or 5 s (commands) and counts toward
   disabling the package after three in a minute. Break long work into pieces with `await wpmu.sleep(0)`, a timer, or
   `setTimeout`.
7. **Memory growth.** A package is limited to 64 MiB (`script_memory`); the failure is an out-of-memory error and a breach.
8. **Assuming V8 error text.** Messages differ (`cannot read property "x" of null`); do not match on them.
9. **Importing npm names or `node:` modules.** Only relative paths, `"cairn"`, declared libraries and linked packages.
10. **Expecting the whole browser.** `self`, `AbortController`, `EventTarget`, `crypto.getRandomValues`/`randomUUID`/`subtle.digest`, `Blob`, `FormData`, `navigator` and a minimal `fetch` exist; `window`, `document`, `WebSocket`, `Headers`, `Request`, `Response` and the rest of `crypto.subtle` do not (see the compatibility page).
11. **Passing non-JSON values to host calls.** Functions are carried as callbacks, but other values travel as JSON.
12. **`export default function start`.** Only the named `start` and `stop` exports are read (also through `export { init as start }`); a default export is not.
13. **Expecting `setTimeout(fn, 0)` to be immediate.** The minimum is 10 ms.
14. **A command defined in a trigger fires on lines you did not expect** because patterns are regular expressions: anchor
    them (`^...$`).

## Worked examples

These are copied from the demo repository (`packages/<name>`) with their manifests trimmed to the permissions that matter.
Each is verified by the repository's check and by at least the clients listed.

### 1. demo-hello: a trigger, a command, send and storage

Permissions: `lines`, `send`, `input`. Verified on desktop, terminal, Studio and web (storage on web: not wired at the
time).

```js
// demo-hello: a line trigger, a command, send, storage-backed state.
export function start(api) {
  const say = (t) => { api.log("info", t); wpmu.events.raise("demo", t); };

  // trigger: 'Bob says, "hello demo"' -> reply "say Hello, Bob! (greeting #N)" and echo it
  wpmu.triggers.add({
    pattern: '^(\\w+) says, "hello demo"$',
    fn: (m) => {
      const n = (api.storage.get("greeted") || 0) + 1;
      api.storage.set("greeted", n);
      api.send(`say Hello, ${m.groups[1]}! (greeting #${n})`);
      wpmu.line.replace(`[demo-hello] ${m.groups[1]} greeted (#${n})`);
      say(`greeted ${m.groups[1]} #${n}`);
    },
  });

  // command: /demo-hello [word]
  api.on("command", "demo-hello", (rest) => {
    const n = api.storage.get("greeted") || 0;
    say(`demo-hello: hello ${rest || "world"}; greeted ${n} so far`);
  });
  say("demo-hello started");
}
```

Observed: the game line `Bob says, "hello demo"` sends `say Hello, Bob! (greeting #1)` and shows
`[demo-hello] Bob greeted (#1)`; typing `demo-hello there` logs `demo-hello: hello there; greeted 2 so far`. The counter
survived a client restart.

### 2. demo-modules: several files, re-exports, dynamic import, `cairn`

Permission: `input`. Files:

```js
// main.js
import add, { PI2, square } from "./lib/index.js";
import * as everything from "./lib/index.js";
import { renamed } from "./lib/index.js";
import { version, abiVersion, EASINGS } from "cairn";

export function start(api) {
  const say = (t) => { api.log("info", t); wpmu.events.raise("demo", t); };
  api.on("command", "demo-modules", async () => {
    say(`default add(2,3)=${add(2, 3)}`);
    say(`named square(7)=${square(7)} PI2=${PI2}`);
    say(`re-export renamed=${renamed()}`);
    say(`namespace keys=${Object.keys(everything).sort().join(",")}`);
    say(`cairn smooth(0.5)=${EASINGS.smooth(0.5)} cairn is ${typeof version === "string" ? "versioned" : "unversioned"} abi=${typeof abiVersion}`);
    try {
      const lazy = await import("./lib/lazy.js");
      say(`dynamic import: ${lazy.default()}`);
    } catch (e) {
      say(`dynamic import failed: ${e}`);
    }
  });
  say("demo-modules started");
}
```

```js
// lib/index.js
export { default, PI2, square } from "./math.js";
export { hidden as renamed } from "./math.js";

// lib/math.js
export default function add(a, b) { return a + b; }
export const PI2 = 6.28;
export function square(x) { return x * x; }
export function hidden() { return "from math"; }

// lib/lazy.js
export default () => "lazy module loaded";
```

Observed (identical on desktop, terminal and web): `default add(2,3)=5`, `named square(7)=49 PI2=6.28`,
`re-export renamed=from math`, `namespace keys=PI2,default,renamed,square`, `cairn smooth(0.5)=0.5 cairn is versioned
abi=number`, `dynamic import: lazy module loaded`. In Studio the design preview cannot load this package (no `cairn`
module); the Run panel can.

### 3. demo-async: ordering and Promise combinators

Permission: `input`. The package queues work in five ways and logs the order they ran in.

```js
export function start(api) {
  const say = (t) => { api.log("info", t); wpmu.events.raise("demo", t); };

  api.on("command", "demo-async", async () => {
    const order = [];
    const mark = (s) => order.push(s);
    mark("sync-start");
    Promise.resolve().then(() => mark("promise-then"));
    queueMicrotask(() => mark("queueMicrotask"));
    (async () => { mark("async-fn-body"); await null; mark("after-await"); })();
    const timer = new Promise((res) => setTimeout(() => { mark("timer-10ms"); res(); }, 10));
    const slept = wpmu.sleep(50).then(() => mark("sleep-50ms"));
    mark("sync-end");
    say("sync part done: " + order.join(" | "));
    await Promise.all([timer, slept]);
    say("order: " + order.join(" | "));
    const race = await Promise.race([wpmu.sleep(80).then(() => "slow"), wpmu.sleep(20).then(() => "fast")]);
    say("race winner: " + race);
    const settled = await Promise.allSettled([wpmu.sleep(5), Promise.reject(new Error("boom"))]);
    say("allSettled: " + settled.map((s) => s.status).join(","));
    const t0 = performance.now();
    await wpmu.sleep(30);
    say("slept >= 30ms by performance.now: " + (performance.now() - t0 >= 25));
  });
  say("demo-async started");
}
```

(The full file also runs `wpmu.store.kv` and `wpmu.store.db` calls guarded with `.catch`, so a client without storage
reports `kv-unavailable: storage is not available` and goes on; it is trimmed here.)

Observed on all four clients: `sync part done: sync-start | async-fn-body | sync-end`, then
`order: sync-start | async-fn-body | sync-end | promise-then | queueMicrotask | after-await | timer-10ms | sleep-50ms`
(store results in between where storage exists), `race winner: fast`, `allSettled: fulfilled,rejected`,
`slept >= 30ms by performance.now: true`.

### 4. demo-permissions: being refused and carrying on

Permission: `lines` only (do not grant `send` or `input`). Receive the game line `DEMO-PERM`.

```js
export function start(api) {
  const say = (t) => { api.log("info", t); wpmu.events.raise("demo", t); };
  const attempt = (label, fn) => {
    try { const r = fn(); say(`${label}: ok ${r === undefined ? "" : JSON.stringify(r)}`.trim()); return true; }
    catch (e) { say(`${label}: DENIED ${e.message}`); return false; }
  };

  wpmu.triggers.add({ pattern: "^DEMO-PERM$", fn: async () => {
    attempt("api.on(line) [lines granted]", () => { const h = api.on("line", () => {}); api.off(h); return "handle"; });
    attempt("api.send [send NOT granted]", () => api.send("say should not be sent"));
    attempt("api.on(input) [input NOT granted]", () => api.on("input", () => {}));
    attempt("wpmu.session.disconnect [never for packages]", () => wpmu.session.disconnect());
    attempt("wpmu.perm.has('net:example.org')", () => wpmu.perm.has("net:example.org"));
    try { await wpmu.fetch("https://example.org/"); say("fetch: ok"); }
    catch (e) { say(`fetch [net NOT granted]: DENIED ${e.message}`); }
    // the script is still alive: a granted call still works
    attempt("still working: wpmu.crypto.sha256('abc')", () => wpmu.crypto.sha256("abc").slice(0, 16));
  } });
  say("demo-permissions started");
}
```

Observed with the earlier denial texts (identical on desktop, terminal, Studio, web; the texts below were unified afterwards, see above): the first call succeeds, `api.send` is `DENIED api.send:
permission denied: demo/demo-permissions needs the "send" permission, which it does not have`, `api.on(input)` likewise
for `input`, `session.disconnect` is `permission denied: not for packages`, `perm.has` is `false`, fetch is
`permission denied: net:example.org`, and `wpmu.crypto.sha256("abc")` still answers `ba7816bf8f01cfea...`. A second
`DEMO-PERM` repeats the same lines. (The shipped file also tries a denied alias trigger and `wpmu.items.add`.)

### 5. demo-runaway: what the watchdog does

Permissions: `input`, `lines`.

```js
export function start(api) {
  const say = (t) => { api.log("info", t); wpmu.events.raise("demo", t); };
  api.on("command", "demo-runaway", () => { say("demo-runaway: spinning..."); while (true) {} });
  api.on("command", "demo-ok", () => say("demo-ok: still alive"));
  wpmu.triggers.add({ pattern: "^RUNAWAY$", fn: () => { for (;;) {} } });
  say("demo-runaway started");
}
```

Observed: typing `demo-runaway` spins for about 5.0 s (5.01 s desktop, 5.07 s terminal, 5.098 s web), then
`command demo-runaway: js: call interrupted at its hard limit`; `demo-ok` answers within about 20 ms afterwards. The line
`RUNAWAY` is interrupted at about 1.0 s. A third breach inside a minute logs `package disabled after 3 hard breaches
within 1m0s`, after which `demo-ok` is no longer answered by the package. Do not run this in a world you care about.

## Changes since the demos were run

- The package-host fixes (async rejection logging, the `breached` state, unified denial texts, the `input` permission for commands, duplicate-command warning) and the standard-names layer have landed; the text above reflects them except for the quoted demo output, which was recorded earlier.
- The web client's package storage, `api.panel`, the Package Manager list and the Script Log were not working when the web verification ran; not re-verified.
- The leading-slash behaviour of package commands and the "add /demo-hello" wording in the permission prompt were open findings and are not re-checked here.

## Files of a library you require

A package that lists a library (`kind: library`) in its manifest's `requires`, and is linked to it, reads that
library's files as `@<namespace>/<name>/<path>`: `api.read("@c/waypointmu/waypoint-art-kit/widget-kit.mudart")`.
The same path works wherever the UI takes a file of the package: `wpmu.ui._raw.read`, `wpmu.ui._raw.mudart.info`
and `.frame`, a canvas layer's `png` and its fonts. It is read-only and needs no permission. A package that is not
required, a path with `..`, and a symlink out of the library all read as `null`. Lua is the same, with `api:read`.

## Adding a Lua script

An entry may also run a script in Lua as part of the same package (`also`, with `"requires": ["entry-also"]`). The two talk through `wpmu.pkg.on` and `wpmu.pkg.raise`. See [packages with scripts in two languages](../abi/events-and-triggers.md#packages-with-scripts-in-two-languages), and [what an event carries](../abi/events-and-triggers.md#what-an-event-carries).
