# Web APIs in the script realm: security review

Scope: `URL`, `URLSearchParams`, `TextEncoder`, `TextDecoder`, `atob`, `btoa`, added to the
JavaScript realm by `lang/js/api_webapis.go` (`webAPIsPrelude`), installed from `prelude()` in
`lang/js/api.go`. Governing rules: SPEC.3.PACKAGE.md section 3.1.2 (a script runs with only the
rights granted; packages stay in their sandbox; no executable content beyond verified entries),
3.1.3 (permissions: `net:<host>`, `fs:*`, and the rest are granted per package by the player; a
grant is never silent), and 3.3.12 (no network and no file access except through the checked
APIs; timers through `gnext.timer`). Earlier text of 3.3.12 also banned `eval`, the `Function`
constructor and dynamic `import()`. That is not what the engine does and not what the owner
decided: dynamic code stays allowed and gets no power the realm does not already give (see "What
the sandbox guarantees" below); dynamic `import()` resolves only inside the package.

## What the sandbox guarantees and how it is tested

Short form (the full text and the table of tests are in `docs/guide/abi/permissions.md`): the
permission model is the sandbox; every `wpmu.*` call is checked in Go against the realm's own
grants, so `eval`, `new Function`, the async, generator and async-generator constructors, indirect
eval and string-built code run with exactly the package's power and no more; `import` and
`import()` resolve only to the package's own files, its declared libraries and `cairn`; realms are
separate VMs; time, memory, timers and recursion are bounded and a runaway is stopped with the
client alive. The hostile suite is `lang/js/sandbox_hostile_test.go`
(`TestHostileDynamicCodeGetsNoExtraPower`, `TestHostileBridgeForgery`,
`TestHostilePrototypePollution`, `TestHostileGlobalWalk`, `TestHostileImportsStayInThePackage`,
`TestHostileResourceAbuseIsContained`, `TestHostileCrossPackageIsolation`,
`TestHostileStandardNamesAddNoCapability`, `TestHostileTimersTakeNoCodeStrings`,
`TestHostileEmptyStatementAndShortArgsDoNotCrash`). Honest limits: the memory limit and a hard
wall-clock stop depend on the engine (exact in the built-in engine; not available on a browser's own
JavaScript engine, where the wall-clock stop is best effort); the suite assumes the engine keeps
scripts inside their realm.

## What the sandbox already gives a package

Every package realm is its own VM (`rs.eng.newVM()`, `lang/js/runtime.go`, the `start` path around
line 447). A package can already:

- compute any string, byte or number it likes in pure JavaScript (so it can already write its own
  URL parser, base64 and UTF-8 code);
- send a string to `wpmu.fetch`, `wpmu.http.request`, `wpmu.fs.*`, which the host checks against its
  grants (below).

The question is therefore not "can a package do X" but "does a built-in class or function give a
package a power it lacks, or a way to make the host's checks decide differently from what the
package intends".

## The host side that decides reach

All network and file reach goes through host functions that receive a **string** and parse it in Go:

- `wpmu.fetch`: `lang/js/api.go`, the `"fetch"` entry. `raw := a.str(0)`, `url.Parse(raw)`,
  `r.check(perm.Net(u.Hostname()))`, then `c.Async(..., raw, ...)` (`fetch/fetch.go:124`, which
  parses the same string again and calls `checkURL`).
- `wpmu.http.request`: `lang/js/api.go`, the `"http.request"` entry. `URL: a.str(0)`, then
  `gate().Do` (`fetch/gate.go:60`: `url.Parse(req.URL)`, `checkURL`, `perm.Net(u.Hostname())`), then
  `fetch/request.go:58` parses it a third time for the transport.
- `args.str(i)` (`lang/js/api.go`): `json.Unmarshal` into a Go `string`. Anything that is not a JSON
  string yields `""`.
- `perm.Net(host)` is `"net:" + strings.ToLower(host)` (`perm/perm.go:64`).

Every JS-to-Go value crosses as JSON (`enc` and `JSON.stringify` in `prelude()`). No JavaScript
object is passed to Go by reference, so **no Go code can read a JS `URL` object**. The engine's
origin and grant checks see only the string the package wrote.

## Per-API verdict

### URL: real risk? No escalation. Mitigated; implemented.

- Can a package do more with `URL` than with its own string code? No. The output is a string the
  package can already compute.
- Origin or scheme confusion: the grant check and the transmission both use Go's `url.Parse` on the
  same string, so a grant for one host cannot be spent on another. A `URL` instance passed to
  `wpmu.fetch` is serialised by `JSON.stringify` as `{}` (the instance has no own enumerable
  properties, and there is deliberately no `toJSON`), so `a.str(0)` returns `""`, which names no
  host and cannot match any grant. Verified by reading `args.str`; `api_webapis.go` has no
  `toJSON`, and `TestWebAPIsURLParsesAndResolves` asserts `typeof u.toJSON === "undefined"` and
  `JSON.stringify(u) === "{}"`.
- **Real but non-escalating: the two parsers disagree.** Measured (`go run` of `net/url` and the
  realm's `URL`):

  | input | JS `URL` hostname | Go `url.Parse` |
  |---|---|---|
  | `http://good.com\@evil.com/x` | `good.com` (the realm converts `\` to `/` for special schemes) | error: invalid userinfo, so the fetch fails |
  | `http://0x7f.1/` | `0x7f.1` (no IPv4 normalisation) | host `0x7f.1` (no normalisation) |
  | `http://[::1]:8080/` | `[::1]` | `::1`, port 8080 |

  A package that checks `new URL(x).hostname` against its own allow-list before sending a secret
  could be tricked by an attacker-supplied `x`. The grant check still applies to the host Go
  computes, so the package would need its own grant for that host and would be sending to a host
  it had chosen. The risk is limited to the package's own logic and is no worse than the same bug
  in hand-written parsing. Mitigation: the engine's Go checks are the authority; the parser is for
  building and reading strings, not for trust decisions; the file header and this section say so.
  Not fixed by matching WHATWG exactly, because exact WHATWG (IDNA, IPv4 number forms) would be
  far larger code and would still not make the JS result authoritative.
- Scope kept small on purpose: `file:` is refused; non-ASCII hosts are refused (no IDNA); the
  setters for `protocol`, `username`, `password`, `host`, `hostname`, `port` throw instead of
  silently doing nothing.

### URLSearchParams: no risk beyond URL; implemented.

Pure data over an array of pairs. No host call, no reach. Owner write-back goes only to the
package's own `URL` record. Decoding uses the same bounded `pctBytes` (8 MiB cap, `MAX_BYTES`).

### TextEncoder: no risk; implemented.

Produces a `Uint8Array` from a string, capped at 8 MiB of input and 8 MiB of output (`utf8Encode`
throws `RangeError` before allocating). Lone surrogates become U+FFFD.

### TextDecoder: memory use is the only exposure; capped; implemented.

A package can already allocate large buffers, so the decoder adds no power. Real exposure is memory:
decoding a large input builds a large string. Mitigations: `bytesOf` refuses input over 8 MiB
(`RangeError`) without copying; the realm has a hard QuickJS allocator ceiling, applied after the
prelude is installed (`SetMemoryLimit` at `runtime.go` around line 461; 64 MiB for world packages,
128 MiB for extensions, `core/limits.go:74`). Input is read through a view (`new Uint8Array(buffer,
offset, length)`), never copied. Only UTF-8 is accepted (other labels throw `RangeError`); `stream:
true` throws `RangeError` instead of silently giving wrong output.

### atob and btoa: no risk; capped; implemented.

Pure string and byte work, 8 MiB cap on input. `btoa` throws `InvalidCharacterError` for code units
above U+00FF; `atob` removes ASCII whitespace, strips up to two trailing `=` when the length is a
multiple of 4, and throws `InvalidCharacterError` for a length that is 1 mod 4 or any byte outside
the alphabet.

## Cross-cutting checks

- **Prototype pollution of globals.** The code never assigns to `Object.prototype`, `Array.prototype`,
  `String.prototype` or any other built-in. It writes only to its own classes' prototypes and to
  `globalThis` through `Object.defineProperty`, and only when the name is absent (`name in
  globalThis`), with non-enumerable, writable, configurable descriptors like the built-ins. The test
  `TestWebAPIsDoNotOverwriteGlobals` runs the installer a second time and checks every existing
  identity is unchanged. Pollution would only affect the package's own realm, which the package
  already controls.
- **ReDoS.** No regular expression in `api_webapis.go` (checked: `grep` for `RegExp`, `.match(`,
  `.test(` and regex literals finds none). Every loop is bounded by the input length. Inputs over
  8 MiB are refused before any scan (`clean`, `utf8Encode`, `bytesOf`, `btoa`, `atob`).
- **Code added to the realm.** About 22 KB of hand-written JavaScript in the repo, no third-party
  code, no vendored library. It is parsed and run once per realm at install. It runs before
  `SetMemoryLimit`, so its fixed cost is not counted against the package's ceiling. Its contents are
  part of the binary and cannot be changed by a package.
- **`eval` and `Function`.** Not used by the new code (checked: `grep` for `eval(` and `Function(`
  in `api_webapis.go`).
- **Globals.** Exactly six added: `URL`, `URLSearchParams`, `TextEncoder`, `TextDecoder`, `atob`,
  `btoa`. No helper leaks to the global object (everything is inside one IIFE). `APIShape()` and
  `testdata/api.golden` describe the `wpmu` API and are unchanged; these six are standard web
  globals, so `core.APIVersion` is not bumped.

## Decision

No risk in this review lets a sandboxed package reach anything it could not already reach, so all
six APIs are implemented. The only real but non-escalating risk is the parser disagreement for
URLs, which is mitigated by the Go-side checks being authoritative and by the documented rule that
`URL` is not a trust boundary. Nothing was withheld.

## Changing this

- If a future change lets a host function accept a JS object (for example, via `toJSON` or a
  structured argument), revisit the URL section: the grant check would then see a string the realm
  built, so the parser-disagreement risk would become one a package could weaponise against the
  player's grants. Keep `toJSON` absent unless that is reviewed.
- If a future change adds IDNA, IPv4 normalisation or `file:`, update the table above.

# Standard names (second review): self, DOMException, EventTarget, AbortSignal, crypto, Blob, File, FormData, navigator

Scope: `lang/js/api_stdnames_prelude.go` (`stdNamesPrelude`, installed at the very end of `prelude()`, after
`console` and the timers exist) and `lang/js/api_stdnames.go` (three host functions). Same rules as above:
every name is defined only when absent, strict mode, no `eval`/`Function`, no regular expressions in the
code (the one test regex lives in a test), every loop bounded by an input or a cap. About 23 KB of source.
Owner priorities: cheapest correct implementation over spec fidelity; third-party compatibility is minor.

## New host functions (the only Go added; `core.APIVersion` 27)

| Function | What it gives | Limits | Permission |
|---|---|---|---|
| `wpmu.crypto.random(n)` | `n` bytes from Go `crypto/rand`, base64 | 1..65536 per call | none: random bytes reveal nothing and spend no resource worth gating |
| `wpmu.crypto.digest(algo, b64)` | SHA-1/256/384/512 of the bytes, base64 (async) | input 16 MiB; other algorithms refused | none: pure computation on bytes the package already holds |
| `wpmu.navigator.info()` | `{version, front, platform, language}` | fixed four strings | none: see navigator below |

`http.request` also accepts a `bodyBase64` option (up to 16 MiB, decoded in Go); the permission check
(`net:<host>`) and everything after it are unchanged. `fetch` and `http.request` themselves are untouched
except for that option; the new code wraps them in JavaScript (below).

## Per-name verdict

- **`self`** is `globalThis`. `window` and `document` are deliberately **not** defined: libraries test
  `typeof window`/`document` to decide they are in a page and then expect a DOM (`document.createElement`,
  `addEventListener` on `window`). Leaving them undefined makes those libraries take their worker/Node path,
  which is the one that works here. (`typeof self !== "undefined" ? self : globalThis` works.)
- **`DOMException`**: standard names and legacy codes (a table of 22); `name`/`code` are non-enumerable own
  properties, not prototype getters; the `*_ERR` constants and `cause` are not provided. `structuredClone`
  is wrapped to throw it for `DataCloneError`. Pure data, no power.
- **`Event`, `CustomEvent`, `EventTarget`**: pure JS, no tree: capture/bubble do not exist (there is no
  parent chain), so at the target the capturing listeners run first, then the others, each in
  registration order; the list is snapshotted per dispatch (a listener added during dispatch runs next
  time), de-duplicated by (callback, capture), `once`/`signal`/`passive` honoured, `handleEvent` objects
  honoured, `stopImmediatePropagation` and `preventDefault` (cancelable only) work; a throwing listener is
  reported through `reportError` and the rest still run. At most 4096 listeners per type per target
  (`QuotaExceededError`). Not provided: `returnValue`, `cancelBubble`, `composedPath` detail, `on<type>`
  handler attributes (except `AbortSignal.onabort`). It does **not** touch `wpmu.events`; the two are separate.
- **`AbortController`/`AbortSignal`**: `abort(reason)`, `aborted`, `reason`, `throwIfAborted`, `onabort`,
  `AbortSignal.abort/timeout/any`. `timeout(ms)` uses `wpmu.timer.after` (so the 10 ms minimum and the 256
  timers per package apply; the timer is not unref'd). `any` takes at most 1024 signals.
  **Fetch cancellation:** the new wrapper around `wpmu.fetch`/`wpmu.http.request` honours `{signal}` by
  *rejecting the promise at abort time with `signal.reason` and dropping the late result*. The Go request is
  **not** cancelled: it runs to its own limit (fetch timeouts, `maxSize`) and its result is discarded. This
  keeps the permission path untouched; a real cancel primitive would need the request to carry an id into
  `fetch.Client`, which was not simple. A pre-aborted signal rejects before any host call. The `signal`
  option is stripped before the host call (it would serialise as `{}`).
- **`crypto`**: `getRandomValues` (integer typed arrays only, `TypeMismatchError` otherwise, over 65536 bytes
  `QuotaExceededError`), `randomUUID` (v4), `subtle.digest` (SHA-1/256/384/512, `NotSupportedError`
  otherwise). **No other `crypto.subtle` method exists** (no encrypt/sign/importKey/generateKey) and none is
  planned: a partial `subtle` invites misuse. The existing `wpmu.crypto.sha256` is unchanged. The `crypto`
  object is frozen.
- **`Blob`, `File`, `FormData`**: in memory, pure JS. `Blob` up to 16 MiB each; live bytes across the realm
  are tracked with `FinalizationRegistry` (when the engine has it) and refused above 32 MiB (half of the
  default 64 MiB `script_memory`, because every Blob is a copy and the realm limit also covers the
  package's own heap; exceeding the realm limit would be a hard breach). No `stream()`; `text`,
  `arrayBuffer`, `bytes`, `slice` exist. `FormData` has no form-element constructor and at most 65536
  entries. No new permission and no new way to reach files: bring file contents in with
  `new Blob([await wpmu.fs.read(path)])` (a string, or a `Uint8Array` for binary) and out with
  `wpmu.fs.write`. Bodies: `http.request({body})` accepts a string (as before), `URLSearchParams`
  (urlencoded content type), `FormData` (multipart with a random boundary from `crypto.random`; quotes,
  CR and LF in names are percent-encoded; text values get CRLF newlines), `Blob`, and ArrayBuffer views; non-string
  bodies are converted in JS and sent as `bodyBase64`, with a default `Content-Type` unless the caller set
  one. **`Response`, `Request` and `Headers` do not exist here** (`wpmu.fetch` returns `{text, sha256,
  fromCache}` and `http.request` a plain object), so `Response.blob()/formData()` are not added.
- **`fetch(url, init)`** (lazy global): a ~25-line alias over `wpmu.http.request`, so the `net:<host>` check, `maxSize` and the gate are exactly those of `http.request`; returns a minimal Response-like object built from the plain result (text body: binary responses are not byte-exact). `Headers`, `Request`, `Response` classes are not defined and `wpmu.fetch`/`http.request` keep their own shapes.
- **`navigator`**: frozen `{userAgent, language, languages, onLine: true, hardwareConcurrency: 1, platform}`.
  `userAgent` is `WaypointMU/<version> (<front>)` (`gui`/`tui`), parts omitted when unknown. The facts are the
  player's own build, front end, OS family (`MacIntel`/`Win32`/`Linux`/'') and locale tag from `LC_ALL`/
  `LC_MESSAGES`/`LANG`, none of them a hardware or user identifier. No `plugins`, `mimeTypes`,
  `userAgentData`, `connection`, `geolocation`, `clipboard`, `mediaDevices`, `serviceWorker`.
- **`reportError`**: logs `Uncaught <stack>` at error level. **`setTimeout`/`setInterval`** are re-wrapped
  to pass extra arguments. **`console`** gains `debug`, `assert`, `count`, `countReset`, `time`, `timeEnd`,
  `timeLog`, `trace` (routed through `console.info`/`error`; at most 256 labels).
- **Lazy globals.** `Blob`, `File`, `FormData`, `navigator` are accessor properties that build the real class
  on first read and then replace themselves with a plain data property (non-enumerable, writable), so
  `typeof Blob` is `"function"`, `Object.keys(globalThis)` does not list them, and assignment works. This
  saves the execution of the class set-up, not the parse of the source.

## Residual risk

- A package can hold up to 32 MiB of Blobs per realm and 16 MiB per request body; both are inside
  `script_memory`. `FinalizationRegistry` callbacks run on GC; without the registry only the per-Blob cap applies.
- An aborted request keeps a network worker busy until its own deadline (documented above).
- The wrappers around `wpmu.fetch`/`wpmu.http.request` are JavaScript the package could replace; that gives
  it nothing, because the host still checks `net:<host>` on every call.
- Cost: the prelude grows by about 23 KB parsed per realm start (see the README for the measurement).
