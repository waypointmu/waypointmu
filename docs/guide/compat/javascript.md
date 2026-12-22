# JavaScript compatibility

What WaypointMU supports of the technologies its JavaScript is based on: the language
(ECMAScript, as implemented by go-quickjs), the web-style globals a package sees, and where it differs from
V8, Node and browsers. Written against the `web-docs` worktree of the core, lang/js at commit `7081876`
and go-quickjs at the fork commit named in `go.mod`. Anything not checked is marked "not verified".

Contents: [the language](#the-language) | [conformance](#conformance) | [not implemented](#not-implemented) |
[Intl and Temporal](#intl-and-temporal) | [modules](#modules) | [differences from V8, Node and browsers](#differences-from-v8-node-and-browsers) |
[globals a package sees](#globals-a-package-sees) | [the `wpmu` and `api` objects](#the-wpmu-and-api-objects) |
[changes since the first version of this page](#changes-since-the-first-version-of-this-page)

## The language

Packages run on go-quickjs: a JavaScript engine written in pure Go (no cgo, no C engine, no WebAssembly
engine inside), with its own register interpreter. It began as a reimplementation of QuickJS-NG and keeps its name
and embedding model. WaypointMU uses the public fork `github.com/itsnotyoutoday/go-quickjs`
(upstream `go-quickjs/go-quickjs`), swapped in with a `replace` directive in `go.mod`
(see [the engine implementation page](../impl/javascript-engine.md)).

The engine does not follow a numbered ECMAScript edition; it tracks the current specification and the stage 3 and
later proposals that test262 covers. The upstream status table lists as implemented:

| Area | Notes (from the engine's status table) |
|---|---|
| Core language | Full operator set including `??`, `?.`, `**`, BigInt; `let`/`const` with TDZ; classes with fields, private members, static blocks; destructuring; generators; `async`/`await`; proper tail calls in strict code; `with` and all of Annex B |
| Exceptions | `try`/`catch`/`finally`; V8-style stack traces with `Error.captureStackTrace`, `Error.prepareStackTrace`, `Error.stackTraceLimit` |
| Resource management | `using`, `await using`, `DisposableStack`, `AsyncDisposableStack`, `SuppressedError` |
| Built-ins | `Object`, `Function`, `Array`, `String`, `Number`, `Boolean`, `Symbol`, `BigInt`, `Error`, `Math`, `JSON`, `Date`, `RegExp`, `Map`, `Set`, `Promise`, `Proxy`, `Reflect`, `ArrayBuffer` (resizable, immutable), `SharedArrayBuffer`, `Atomics`, `DataView`, typed arrays, `WeakRef`, `FinalizationRegistry` |
| Recent additions | Set methods, `Array.fromAsync`, `Object.groupBy`, `Promise.try`, `Promise.allKeyed`, `RegExp.escape`, `Error.isError`, `Math.sumPrecise`, `Uint8Array` base64 and hex, `Map.getOrInsert`, `JSON.rawJSON`, `Atomics.pause`/`waitAsync`, `ShadowRealm`, Iterator helpers (`map`, `filter`, `take`, `drop`, `flatMap`, `reduce`, `toArray`, ...), `Iterator.concat`, `Iterator.zip` |
| Regular expressions | Backtracking engine: backreferences, lookbehind, named groups, modifier groups, Unicode 17 property escapes, the `v` flag |
| Modules | Static and dynamic `import`, top-level `await`, live bindings, cycles, import attributes (JSON, text, bytes), `import defer`, source phase imports |
| Temporal | All eight types, `Temporal.Now`, non-ISO calendars, IANA zones (see below) |
| `Intl` | `Locale`, `NumberFormat`, `DateTimeFormat`, `Collator`, `PluralRules`, `ListFormat`, `RelativeTimeFormat`, `DisplayNames`, `Segmenter`, `DurationFormat` |
| WebAssembly | Exists in go-quickjs as opt-in; **not** enabled by WaypointMU (`typeof WebAssembly` is `undefined` in a bare `quickjs.New()`, and lang/js does not enable it; not verified inside a package realm) |

Source: `go-quickjs/docs/status.md` ("Implemented"), `go-quickjs/README.md`;
`WebAssembly` probe: a scratch program calling `quickjs.New()` and `typeof` on globals, run against the fork.

The Packaging Standard names `ECMAScript 2020` as the baseline for `lang: "js"` (see
[inconsistencies](#differences-from-the-packaging-standard)). A package that must also run on other hosts should
stay inside ES2020; WaypointMU itself accepts much more.

## Conformance

go-quickjs is tested against test262. Its own documentation reports a run over `language`, `built-ins`, `intl402`
and `annexB` at test262 commit `e4fbf577` (6 November 2026): 100,277 variants pass, none fail, 42 skipped
(decorators).

A later full run on the WaypointMU fork, against a newer test262, gave:

| Result | Count |
|---|---|
| Pass | 100,609 |
| Fail | 76 |
| Skipped | 42 (decorators) |

The 76 failures are attributed to test262 being newer than the fork: `built-ins/Temporal` 50,
`intl402/Temporal` 20, `intl402/Locale` 2, `built-ins/Iterator` 2, `ArrayIteratorPrototype` 2. This run was
reported to me by the owner; I did not repeat it (the disk was full when I tried to build, and the test262
checkout is large). Not verified by me.

Source: `go-quickjs/docs/status.md` ("Conformance"); the 100,609 / 76 / 42 breakdown is the task brief's
measurement, not a file in a repository.

How the suite is run is on [the engine implementation page](../impl/javascript-engine.md#running-the-tests).

## Not implemented

| Item | Detail |
|---|---|
| Decorators | Skipped in test262 (42 variants) |
| DevTools-protocol profiling | CPU profiles and heap snapshots; debugging is supported |
| Bytecode serialization | No bytecode format; see [the engine page](../impl/javascript-engine.md#bytecode-cache) |
| `WeakMap` ephemerons | A value that refers to its own map keeps the map alive while its key lives; documented as a known gap |
| Node streams, brotli, BYOB readers | Standard-library items of go-quickjs, not available to packages anyway (see globals) |
| Cross-engine sharing of `SharedArrayBuffer` | No host API yet |

Source: `go-quickjs/docs/status.md` ("Not implemented").

## Intl and Temporal

`Intl` comes from go-intl, a pure-Go implementation of ECMA-402 written to answer as ICU 78.3 does in Node 26,
with CLDR 48.2 data. `Temporal` is go-intl's port of `temporal_rs` 0.2.3 (the library Node 26 builds Temporal from).
`Date` follows V8's `Date`, including the localized zone name in `toString()`.

| Build | Locale data | Effect |
|---|---|---|
| Desktop and terminal client | Full data set | `new Intl.DisplayNames(['en'], {type: 'region'}).of('DE')` answers `Germany` (checked with the fork) |
| Web client | Slim data set, build tag `gointl_zstd_slim` | `DisplayNames` lacks names: the same call answers `DE`. Number, date, plural, relative-time and list formatting for en, de, fr, ja, sv and tr were correct in the web verification run |

The time zone is the host machine's (`TZ` honoured); in the web client it is the browser's. A package that
needs a stable zone should name it (`timeZone: "UTC"`).

Source: `go-quickjs/docs/status.md` ("Internationalization"); `demo-js-packages/results/web.md` row 5;
`waypointmu-web/jspkg/QJS-BUILD.md` (flag sets). The `Germany` answer was produced by a scratch Go program
against the fork on a desktop build.

## Modules

A package is ES module source. The entry file is declared in the manifest (`entries[].file`).

| Form | Supported | Notes |
|---|---|---|
| `import ... from "./x.js"`, `"../x.js"` | Yes | Relative to the importing file, inside the package; leaving the package is an error: `import "../x" leaves the package` |
| Bare specifiers (`"lodash"`, `"node:fs"`) | No | Error: `only relative imports inside the package are allowed` |
| `import "cairn"` | Yes | The client's own UI library, compiled in |
| `import "@<id>/<path>"` | Yes | A linked package (standard part III, 7.8) |
| Libraries a package declares | Yes | By their declared name |
| Dynamic `import("./x.js")` | Yes | Same resolution rules; verified by `demo-modules` on desktop, terminal and web |
| Top-level `await` | Yes in the engine | Not verified in a package entry. In Studio's engine harness a top-level `await` on a never-settling promise gives the error "the module has not finished loading" |
| `export function start(api)` / `stop(reason)` | Yes | Also works through `export { start }` and `export * from` (a wrapper module re-exports the namespace) |
| `export default` as entry | No | Only `start` and `stop` are read as entry points |
| `require`, CommonJS | No | |
| JSON/text/bytes import attributes | In the engine | Not verified in a package |

Source: `lang/js/runtime.go` (`normalize`, `entryTail`, `reExportRoot`);
`demo-js-packages/packages/demo-modules`; `demo-js-packages/results/studio.md` ("Engine edges").

## Differences from V8, Node and browsers

WaypointMU's JavaScript is not a browser and not Node. The engine has no DOM and the host installs no Node API.

| Topic | Here | In V8/Node/browsers |
|---|---|---|
| DOM (`window`, `document`, `XMLHttpRequest`, `WebSocket`, `indexedDB`) | Absent; `window` and `document` are deliberately not defined, and `WebSocket` is not built (design note `docs/design/web-std-websocket.md`) | Present in browsers |
| Node (`process`, `Buffer`, `require`, `module`, `fs`) | Absent by design; `typeof process`, `Buffer`, `require` are all `undefined`. go-quickjs ships a `stdlib` with these, which lang/js never installs | Present in Node |
| `fetch` | A lazy global alias over `wpmu.http.request` (permission `net:<host>`) returning a minimal Response-like object; text body only. `Headers`, `Request`, `Response` classes do **not** exist | Full `fetch` |
| Error message texts | Not V8's: `null.x` gives `cannot read property "x" of null`; calling a missing method gives `undefined is not a function`; `new Array(-1)` gives `invalid array length`; `JSON.parse("{x")` gives `expected a property name in JSON at position 1` | `Cannot read properties of null (reading 'x')`, `o.f is not a function`, `Invalid array length`, ... |
| `e.constructor.name` for these | Same class (`TypeError`, `RangeError`, `SyntaxError`) | |
| Stack traces | V8 style (`Error: x\n    at f (<eval>:1:21)`), with line and column; module names appear as `<name>` for the compiled entry | |
| `eval` and `new Function` | Work (the realm is created without `WithoutCodeGeneration`) | Work, unless CSP forbids |
| `Date` local time and `toLocaleString` | Follow the host's zone and the Intl data; web build uses slim locale data | |
| `console` | `log`, `info`, `warn`, `error` join their arguments (strings as is, others as JSON) into `wpmu.log.*`; `debug`, `assert`, `count`, `countReset`, `time`, `timeEnd`, `timeLog`, `trace` are added by the standard-names layer. No `table`, `group` | Full console |
| `setTimeout(fn, ms, ...args)` | Extra arguments are forwarded; minimum delay 10 ms; at most 256 timers per package | Min 1 to 4 ms; unlimited |
| `queueMicrotask`, `performance.now` | Present; `performance` has only `now()` (ms since the package's realm started, real time) | |
| `structuredClone` | A reduced implementation: plain objects, arrays, `Date`, `Map`, `Set`; throws `DataCloneError` for functions and symbols; depth over 64 is an error. Typed arrays, `RegExp`, class instances do not round trip | Full |
| `localStorage` | Present; `sessionStorage` absent | |
| Unhandled promise rejections | An async handler's rejection is logged like a sync throw (`js: <pkg>: <handler>: <error>`) and counted for its listener; unobserved rejections elsewhere: not verified | |
| Memory | A per-package ceiling, `script_memory`, default 64 MiB (extensions 128 MiB); exceeding it throws an out-of-memory error | |
| Time limits | A call longer than the soft deadline (100 ms) is logged; past the hard one (1 s handlers, 5 s commands and loads) it is interrupted | No limit |
| Speed | Interpreted, JIT off; see [performance](../impl/javascript-engine.md#benchmarks) | JIT |
| Threads, workers | None (`Worker`, `SharedArrayBuffer` sharing across packages) | |

Source: `lang/js/ENGINE-DIFFERENCES.md`; `lang/js/api.go` (prelude, lines 212-237); `core/limits.go`
(`DefaultScriptLimits`); scratch-program probes of the fork for error texts and the absent globals;
`demo-js-packages/results/web.md` row 7 ("Hostile package": `fetch`, `XMLHttpRequest`, `WebSocket`,
`importScripts`, `postMessage`, `indexedDB`, `navigator`, `self` all `undefined` at that time; `navigator` and `self` are defined now, the rest still are not).

### Differences from the Packaging Standard

| Standard says | This engine does | Source |
|---|---|---|
| `js` is ECMAScript 2020 (part III, 2) | Current ECMAScript plus proposals | `gmcpkg-std/docs/03-languages-kinds-libraries.md:54` |
| A sandbox means no `eval`, no `Function`, no dynamic `import()` (part III, 2.2) | All three work | `03-languages-kinds-libraries.md:71`, `lang/js/engine_goqjs.go:131` |
| `api.timer` is at least 50 ms; a callback has a 50 ms budget (part IV, 2.2) | Timers at least 10 ms; soft 100 ms, hard 1 s | `04-entry-points-and-events.md`, `lang/js/api.go:415` |
| Three errors in ten seconds disable a callback | Three hard breaches in 60 s disable the package (`script_breach_max`, `script_breach_window`) | `core/limits.go:78` |

## Globals a package sees

All of these are installed by WaypointMU's prelude into each package's realm; a bare go-quickjs runtime has only
the ECMAScript intrinsics and `queueMicrotask`.

| Standard name | Supported? | How it differs | Source |
|---|---|---|---|
| `globalThis` | Yes | | engine |
| `setTimeout`, `clearTimeout` | Yes | Backed by `wpmu.timer.after`; min 10 ms; `...args` forwarded; `ms` default 0; returns a number handle | `api.go:212-214` |
| `setInterval`, `clearInterval` | Yes | Backed by `wpmu.timer.every` | `api.go:213` |
| `queueMicrotask` | Yes | Throws `TypeError` for a non-function; an exception in the callback is logged (`queueMicrotask: ...`), not rethrown | `api.go:215` |
| `performance.now()` | Yes | Only `now`; no `mark`, `measure`, `timeOrigin` | `api.go:219-220` |
| `structuredClone` | Partly | See above | `api.go:221` |
| `console.*` | Yes | Go to the package's log; `table` and `group` absent | `api.go:237`, `api_stdnames_prelude.go` |
| `URL`, `URLSearchParams` | Yes | Pure JavaScript, WHATWG-style; inputs over 8 MiB refused; some setters throw `TypeError: ... cannot be set in this implementation` | `api_webapis.go` |
| `TextEncoder`, `TextDecoder` | Yes | UTF-8 only; `new TextDecoder("latin1")` throws `RangeError: unsupported encoding`; `fatal` and `ignoreBOM` supported | `api_webapis.go:464-490` |
| `atob`, `btoa` | Yes | Forgiving base64, errors are `InvalidCharacterError` | `api_webapis.go:502-560` |
| `localStorage` | Yes | String keys and values, synchronous; 5 MiB quota (keys and values, UTF-8) per package per world, `QuotaExceededError` beyond it; kept across restarts; writes go to the store behind the scenes | `api_storage.go:26`, `:178-194` |
| `sessionStorage` | No | A package's memory is per connection | `api_storage.go:177` |
| `fetch` | Yes (lazy) | Alias of `wpmu.http.request`, so `net:<host>` applies; returns a minimal Response-like object (`ok`, `status`, `headers.get/has/forEach`, `text`, `json`, `arrayBuffer`, `blob`, one read); body text only (binary is not byte-exact); `{signal}` rejects at abort and drops the late result | `lang/js/README.md` "Standard names" |
| `Headers`, `Request`, `Response` | No | Not defined | |
| `wpmu.fetch(url, {sha256, maxSize})` / `wpmu.http.request(url, {method, headers, body, bodyBase64, maxSize})` | Native | `fetch` resolves `{text, sha256, fromCache}`; `request` resolves `{status, reason, url, ok, headers, cookies, text}`. `body` may also be `URLSearchParams`, `FormData`, `Blob` or an ArrayBuffer view. Both need `net:<host>`; a denial rejects (see the permission text below) | `api.go:841-905`, `api_stdnames_prelude.go` |
| `self` | Yes | `globalThis` | `api_stdnames_prelude.go` |
| `DOMException` | Yes | Named errors with legacy `code`; no `*_ERR` constants, no `cause` | same |
| `Event`, `CustomEvent`, `EventTarget` | Yes | Separate from `wpmu.events`; no capture or bubble tree, no `on<type>` attributes | same |
| `AbortController`, `AbortSignal` | Yes | `abort`, `timeout`, `any`, `throwIfAborted`, `onabort`; `fetch`/`http.request` honor `{signal}` by rejecting at abort (the Go request runs on to its own limit) | same |
| `crypto` | Partly | `getRandomValues` (up to 64 KiB), `randomUUID`, `subtle.digest` (SHA-1, 256, 384, 512; input up to 16 MiB) over `wpmu.crypto.random` / `wpmu.crypto.digest`; no other `subtle` method | same |
| `Blob`, `File`, `FormData` | Yes | In memory, 16 MiB each and 32 MiB live per realm; no `stream()` | same |
| `navigator` | Yes | `userAgent` `WaypointMU/<version> (<gui\|tui>)`, `language(s)`, `onLine`, `hardwareConcurrency` 1, `platform` | same |
| `reportError` | Yes | Alias of `wpmu.log.error` | same |
| `WebAssembly` | No | | probe |
| `process`, `Buffer`, `require`, `module` | No | By design | lang/js never calls go-quickjs's `stdlib.Install` (its `stdlib` import is WaypointMU's cairn) |
| `window`, `document` | No | | |

The permission needed is declared in the manifest; the player grants it. See
[writing a JavaScript package](../writing/javascript-packages.md#permissions).

## The `wpmu` and `api` objects

Two host objects carry the game-facing API.

- `wpmu` is the engine's own namespace (non-writable global). Functions are synchronous (call and
  return) or asynchronous (return a Promise settled on a later loop turn).
- `api` is what a package of the packaging standard receives as the argument of `start(api)`: the standard's core
  API (`on`, `off`, `timer`, `log`, `send`, `read`, `storage`, `panel`) laid over the GMCP+ `gnext` object.
  Everything on `gnext` is also on `api`.

The table below is the shape the golden file `lang/js/testdata/api.golden` records (kind `sync`, `async`, or
`stub` which throws "is not implemented yet"). A selection of what a package author uses:

| Name | Kind | Needs |
|---|---|---|
| `api.on("command", name, fn)` | sync | `input` (`ui:commands` for client-wide packages) |
| `api.on("line"/"prompt", fn)` | sync | `lines` |
| `api.on("input", fn)` | sync | `input` |
| `api.on("install"/"upgrade"/"enable"/"disable"/"remove"/"connect"/"disconnect", fn)` | sync | |
| `api.send(text)` | sync | `send` |
| `api.storage.get/set/delete` | sync | Client must provide package storage |
| `api.read(path)` | sync | String for UTF-8 files, `Uint8Array` otherwise; `null` if absent |
| `api.panel({x, y, w, h, text, align})` | sync | A host with panels |
| `wpmu.triggers.add/remove/enable` | sync | `lines` (alias: `input`) |
| `wpmu.line.text/gag/replace` | sync | inside a trigger |
| `wpmu.timer.after/every/cancel`, `wpmu.sleep(ms)` | sync / async | |
| `wpmu.events.on/off/raise` | sync | |
| `wpmu.store.kv.get/set/delete/keys`, `wpmu.store.db.query/exec` | async | client storage |
| `wpmu.fs.read/write/list/remove` | async | a file permission (not verified which) |
| `wpmu.fetch`, `wpmu.http.request` | async | `net:<host>` |
| `wpmu.perm.has/request` | sync / async | |
| `wpmu.crypto.sha256` | sync | |
| `wpmu.log.info/warn/error` | sync | |
| `wpmu.gmcp.get/tree/on/send` | sync | `gmcp:<pkg>` for send |
| `wpmu.ui.*` (cairn: windows, gauges, ...) | sync | public UI API built on the unstable `wpmu.ui._raw` |
| `wpmu.head.on`, `media.play`, `session.send`, `commands.add`, `pkg.info`, `pkg.asset`, `ui.notice` | stub | throws `wpmu.<name> is not implemented yet` |

Calls cross into Go as JSON text; values must be JSON-serializable. A function argument is passed as a callback
handle. See [the engine implementation page](../impl/javascript-engine.md#the-host-function-bridge).

The page of the common ABI (`../abi/`) is the reference for each call.

Source: `lang/js/api.go` (the `API` table, lines 47-132), `lang/js/api_core.go` (`corePrelude`, `coreOn`),
`lang/js/testdata/api.golden`, `lang/js/README.md` ("wpmu.* today"; its status column is partly out of date:
it lists `session.*` and `commands.add` as stubs, and `api.go` still marks `session.send` and `commands.add` as stubs).

## Changes since the first version of this page

These are in the text above; the list is for readers who knew the earlier page.

- The standard-names layer (commits `326ed4b`, `d3d5ba2`; `lang/js/api_stdnames.go`, `api_stdnames_prelude.go`; security review in `lang/js/WEBAPIS_SECURITY.md`) added the globals in the table above, the host functions `wpmu.crypto.random`, `wpmu.crypto.digest` and `wpmu.navigator.info`, and the `bodyBase64` option; `core.APIVersion` is 27. Source: `core/apiversion.go`.
- An async handler's rejection is logged like a synchronous throw (`7081876`).
- A package switched off after hard breaches is shown in state `breached` by `/package list`, stays off across restarts, and `/package -e <id>` runs it again (reason `limits`; `pkg/mpkg/std.go`, test `TestStdBreachedStaysOffUntilEnabled`).
- Denials have one text: `wpmu.<fn>: permission denied: <pkg> needs the "<permission>" permission, which it does not have` (several missing permissions are listed, as for `items.*`, which needs `send`, `lines` and `input`); a permission that would be asked reads `... which it does not have yet (ask with wpmu.perm.request)`, or, for a permission the package declared, `... (the player is being asked; the call is repeated if they agree)` (the player is asked at once and the call runs again on a yes); the session functions say `permission denied: <pkg> may not call it, it is not for packages`. Source: `lang/js/api.go` (`check`), `api_core.go` (`deniedNeeds`, `contain`).
- `api.on("command", name, fn)` needs the `input` permission for a world package (`ui:commands` is accepted for client-wide packages); a second package registering the same name logs a warning, and the first registered answers. `api_core.go` (`warnDuplicateCommand`).
- A trigger without a name is called `trigger (unnamed: <pattern>)` in errors and breaches (`api.go`).
- `headless.Options.StorageDir` gives headless JavaScript packages `wpmu.store` (kv, db) and `wpmu.fs`.
- The `lang/js/README.md` entry-module and bytecode paragraphs were corrected (renamed exports work through the root module; no bytecode with go-quickjs).

Still in progress: a persistent compiled-code store for the core (the fork's serializer is not consumed; see the engine page).
