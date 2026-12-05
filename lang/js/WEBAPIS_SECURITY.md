# Web APIs in the script realm: security review

Scope: `URL`, `URLSearchParams`, `TextEncoder`, `TextDecoder`, `atob`, `btoa`, added to the
JavaScript realm by `lang/js/api_webapis.go` (`webAPIsPrelude`), installed from `prelude()` in
`lang/js/api.go`. Governing rules: SPEC.3.PACKAGE.md section 3.1.2 (a script runs with only the
rights granted; packages stay in their sandbox; no executable content beyond verified entries),
3.1.3 (permissions: `net:<host>`, `fs:*`, and the rest are granted per package by the player; a
grant is never silent), and 3.3.12 (no `eval`, no `Function` constructor, no dynamic `import()`,
no network, no file access; timers through `gnext.timer` only).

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
