# WaypointMU in the browser

Status: design, 2026-12-02 (owner: design now, build later). Nothing here is built yet except `make wasmcheck`, which keeps the seams open.

A WebAssembly build of the engine runs in a web page and connects to one game over WebSocket. The first target is cobraconnd, CobraMUSH's connection daemon, which serves the page and the game's WebSocket sessions on one port. This document says where the browser plugs into the engine, what the web build leaves out, and what has to stay true in the desktop code until the web client is built.

## Summary of recommendations

| Topic | Recommendation |
|---|---|
| Build | `GOOS=js GOARCH=wasm` selects the browser backends; no `wpmu_web` tag is needed for that. Two profile tags: `wpmu_single` (one game per page) and `wpmu_nolua` (no Lua); the opt-in `wpmu_speech` is never set here |
| Transport | WebSocket, subprotocol `telnet.mudstandards.org`: the telnet stream in binary frames, so telnet, GMCP, MXP, MSDP and CMCP above it are byte-for-byte the desktop code. `gmcp.mudstandards.org` only as a fallback |
| JavaScript | the page's own JS engine, one sandboxed Worker per package, behind lang/js's existing `vm` interface; same `wpmu.*` API, same `perm` grants |
| Lua | not in the single-game web build (owner ruling). gopher-lua is pure Go and stays wasm-clean for a possible full web build |
| TF | gtfparser and lang/tf are pure Go and build for js/wasm today; tf-lib is fetched like any library |
| Storage | `store` over SQLite's official wasm build on OPFS (IndexedDB as the fallback); `vfs` over OPFS |
| Libraries | the game mirrors the `.wpk` files and the signed registry manifest on its own web port (same origin as the page); the wasm verifies signatures and sha256 against the pinned registry keys, so the game cannot swap them |
| Size | measured today: about 18 MB raw, 3.2 MB brotli for a single-game engine without Lua; target under 2.5 MB brotli after the transport and fetch splits below |
| Where the code goes | browser backends live in waypointmu (`*_js.go` files next to the native ones); the page, its front end and the `main` package live in a new repository, `waypointmu-web` |

## What cobraconnd offers

Read from CobraMUSH-Fspace (`hdrs/connd/web.h`, `src/connd/web.c`, `game/web/`, `tests/connd/test_web.py`):

- **One port** for HTTP files and WebSocket sessions. The first byte decides: `0x16` is TLS (https, wss), anything else is plain (http, ws).
- **Subprotocols**, chosen in the server's preference order, not the client's: `telnet.mudstandards.org`, `gmcp.mudstandards.org`, `terminal.mudstandards.org`, plain `telnet`. A client that names none gets grapenut's channel format (`/wsclient`), cobraconnd's own HTML mode (`/html`, used by `game/web/index.html`), or the telnet stream, per `websocket_client` rules. A client that names only unknown subprotocols gets 400 with the list.
- **telnet.mudstandards.org**: the telnet stream exactly as on the telnet and TLS ports, in binary frames; GMCP is `IAC SB 201`. The test checks that the TTYPE probe (`IAC DO 34`) arrives in a binary frame and GMCP round-trips both ways.
- **gmcp.mudstandards.org**: game text in binary frames; each GMCP message is a text frame `Package.Name[ <json>]`, split at the first space, both ways. CAPS says GMCP on, telnet off: no negotiation at all.
- **Files**: GET and HEAD, read-only, under `game/web/`. No `..`, no `%`, no path segment starting with `.` (no hidden files), no listings, realpath checked to stay in the root, 256 MiB cap. `.wasm` is served as `application/wasm`, `.js`/`.mjs` as `text/javascript`, `.json` as `application/json`.
- **Blobs** (CMCP 8.4): a path ending `blob/<64 hex>` gets `ETag: "sha256-<hex>"`, `Cache-Control: public, max-age=31536000, immutable`, and 304 on `If-None-Match`. Other files get `Cache-Control: no-cache`.
- **Headers it does not send**: no `Content-Security-Policy`, no CORS headers, no COOP/COEP. The existing page sets its CSP with a `<meta>` tag. Client messages are capped at 1 MiB (`MSG_MAX`).

## 1. Transport seam

Browsers cannot open TCP sockets, so the only transport is WebSocket. A page loaded over https may only open `wss:` (mixed content is blocked), so a TLS web port means the game socket is TLS too, with the browser doing the TLS: no certificate pinning, no "skip verification" option, no self-signed certificates unless the player has accepted them in the browser.

**Where it sits.** `waypointmu/net` already has the seam: `net.Transport` (`net/transport.go`) is `Dial(ctx, host, port) (net.Conn, error)`, and `net.Dial` runs the telnet machine (`net.Conn`, `net/conn.go`) over whatever stream the transport returns. The web transport is one more `Transport`:

```go
// net/transport_ws.go (builds everywhere: desktop can use it against a web port too)
type WS struct {
    URL          string   // ws://host:port/path or wss://...; host and port fill in a URL without them
    Subprotocols []string // default {"telnet.mudstandards.org", "telnet"}
}
func (WS) Name() string { return "ws" }
func (t WS) Dial(ctx context.Context, host, port string) (net.Conn, error)
```

It dials with `github.com/coder/websocket` (already a dependency; on js/wasm it wraps the browser's `WebSocket`), checks that the server chose one of the subprotocols asked for, and returns `websocket.NetConn(ctx, c, websocket.MessageBinary)`: binary frames as a byte stream. The telnet machine, the option handlers in `net/proto/*`, the line pipeline, GMCP, MXP and CMCP above it do not change.

Files to split by build constraint (all small; none done yet because each needs a matching js file to replace what it removes):

| File | Today | Web |
|---|---|---|
| `net/transport.go` | `TCP` and `TLS` (with `tlsmigrate`, for `/restart`) | move to `transport_native.go`, `//go:build !js`; js gets only `WS` |
| `net/handoff.go` | export and import of a live connection for `/restart` (`*os.File`, `tlsmigrate.State`) | `//go:build !js`; a page reload is a reconnect |
| `net/tlsmigrate/...` | vendored, migratable crypto/tls | not linked on js |

The split matters for size more than for correctness: `net.NewConn` alone links 6.6 MB raw today, most of it two TLS stacks (crypto/tls and the vendored copy) that the browser never uses.

**telnet.mudstandards.org is the default.** Everything above the transport is identical to desktop: MXP and Pueblo negotiate (option 91), NAWS reports the window, TTYPE/MTTS identify the client, CHARSET, EOR/GA mark prompts, MSDP and MSSP work, CMCP rides GMCP. One code path to test.

**gmcp.mudstandards.org, the slim option, evaluated.** It drops the telnet parser (`net/telnet` and the eleven `net/proto` handlers, roughly 100 to 300 KB of wasm; `net/telnet` alone links almost nothing beyond the runtime) but loses, with no way to negotiate them:

- prompt marking (no EOR/GA; cobraconnd's gmcp mode sends text only)
- MXP and Pueblo (option 91 is never negotiated; the client would have to assume a mode)
- NAWS, TTYPE/MTTS, CHARSET, NEW-ENVIRON (the game never learns the window size or client name except through GMCP `Core.Hello`)
- MSDP

It would need its own small `Conn` front: binary frames into the line pipeline as `Text`, text frames as GMCP `Message` events, the reverse on send. `net.Conn` already has a `Raw` mode (no telnet layer) to build on. The saving is too small to pay for a second protocol path, so: **support it as a fallback for servers without the telnet subprotocol, never as the default.** `terminal.mudstandards.org` and plain `telnet` need nothing new (plain `telnet` is the same stream). grapenut's format and cobraconnd's html mode are for other clients and are not supported.

**Build tags.** `GOOS=js GOARCH=wasm` is the browser: every browser backend is in a `_js.go` file or behind `//go:build js`, because js/wasm has no other backend to choose. A `wpmu_web` tag would say nothing GOOS does not, so there is none. The profile tags are `wpmu_single` and `wpmu_nolua` (section 5).

## 2. JavaScript runtime seam

`modernc.org/quickjs` is QuickJS translated from C over `modernc.org/libc`, which has no js/wasm port, so it cannot build for the browser (and running a JS engine inside wasm inside a JS engine would be pointless anyway). The browser build uses the page's own engine.

**Where it sits.** `lang/js` already isolates its engine: `engine.go` defines `vm` (memory limit, interrupt, host functions taking and returning JSON, compile, run, eval, call, promise jobs, module loader) and `engine` (`newVM`, `fingerprint`). QuickJS implements it in `engine_quickjs.go` (`//go:build !wpmu_nojs`); `engine_nojs.go` is the stand-in. The browser engine is `engine_browser.go` (`//go:build js`), and `engine_quickjs.go` becomes `//go:build !wpmu_nojs && !js`.

**Sandbox: one Worker per package, created inside a sandboxed iframe.**

1. The page holds one hidden `<iframe sandbox="allow-scripts" srcdoc="...">`. Without `allow-same-origin` it has an opaque origin: no cookies, no storage, no access to the page's DOM or to the game's origin. Its `srcdoc` carries a `<meta>` CSP of `default-src 'none'; script-src 'sha256-<bootstrap>' blob:; worker-src blob:` (the page's own CSP still applies on top; policies only tighten).
2. For each package the wasm engine posts the verified source text to the iframe. The iframe makes a `blob:` URL from it and starts a dedicated Worker from that URL. A blob Worker inherits the creating document's CSP, so the package has `connect-src 'none'`: no `fetch`, no `XMLHttpRequest`, no `WebSocket`, no `importScripts` from the network.
3. The Worker's only channel is `postMessage` to the iframe, which relays to the engine. The `wpmu.*` API inside the Worker is a thin JS shim that turns each call into a message; the engine dispatches it exactly as QuickJS's host functions do today.
4. `Interrupt` is `worker.terminate()` (then the package is reloaded or marked failed, as after a QuickJS watchdog stop). Memory limits cannot be set exactly in a browser; the engine enforces message-size and message-rate limits instead and terminates a Worker that exceeds them.

Opaque-origin iframes creating blob Workers works in current Chromium, Firefox and Safari as far as the specs say, but it is the one part of this design that needs a spike in a real browser before building (phase W3).

**Same API, same grants.** The engine side of `lang/js` (the `wpmu.*` dispatch in `api*.go`, the matcher, the cache keyed by source hash) and `waypointmu/perm` do not change: grants are decided in Go, per principal, before any reply crosses to the Worker. A package asking for `net:<host>` gets `wpmu.fetch` through the engine (which applies the grant), never the browser's `fetch`.

**The one API constraint to keep now.** QuickJS host calls are synchronous. A Worker cannot call into the page synchronously without `SharedArrayBuffer` plus `Atomics.wait`, which need cross-origin isolation (COOP and COEP headers) that cobraconnd does not send. So in the browser, `wpmu.*` calls that change state are fire-and-forget messages, and calls that read state read a mirror the engine pushes into the Worker (GMCP data, world variables, UI state the package subscribes to). Desktop code should keep the API shaped that way: getters that read data the engine already publishes, mutations that return nothing the caller must wait for, and anything slow (fetch, store queries) already a Promise. A new synchronous host call that needs a round trip to Go is a web blocker and should be flagged in review.

**Bytecode.** The `vm` interface's `Compile`/`RunModule` pair is QuickJS bytecode. In the browser, `Compile` returns a handle (the source's sha256) and `RunModule` starts the Worker from the verified source; nothing is ever loaded as precompiled code, and the bytecode cache is not used (`fingerprint` reports `Engine: "browser"`, so desktop caches never mix with it).

**Lua and TF are pure Go: verified.** `GOOS=js GOARCH=wasm go build` and `go vet` pass today for `lang/lua`, `lang/lua/mudlet` (gopher-lua, gtfparser's `pcre`) and `lang/tf` (gtfparser). They are in `make wasmcheck`'s clean set. The single-game web build does not link Lua (section 5).

## 3. Storage and vfs seams

`modernc.org/sqlite` has the same libc dependency as QuickJS, and `os.Root` compiles for js/wasm but has no file system behind it in a browser.

**store.** `store` already exposes interfaces (`store.DB`, `store.KV`) with two backends selected by tag (`sqlite.go`, `!wpmu_nodb`; `nodb.go`, `wpmu_nodb`, a JSON-file KV). The browser backend is `store/browser_js.go`:

- **Recommended: SQLite's official wasm build** (`sqlite3.wasm` from sqlite.org, about 900 KB, loaded as a separate same-origin file) with its **OPFS** VFS, called from Go through `syscall/js`. It is real SQLite, so the schema, the SQL that packages send and the tests stay the same. OPFS's fast synchronous access handles exist only inside Workers, which fits: the engine runs in a Worker (phase W5). Each world's database is one OPFS file.
- **Fallback: IndexedDB** for `KV` only, with `DB` returning `ErrNoDB` (as `wpmu_nodb` does). Smaller and always available, but no SQL for packages.

The store's own API is synchronous Go; the browser calls are asynchronous JS. The Go side blocks on a channel until the JS promise settles, which is allowed because the engine's goroutines are not the browser's event loop (Go's js/wasm runtime yields to it while blocked).

**vfs.** `vfs.FS` is an interface; `vfs.Dir` implements it over `os.Root`. The browser gets `vfs/opfs_js.go`, an `FS` over an OPFS directory per world and per package, with the same rules (`MaxRead`, no escaping the root, names normalised by the same code). `vfs.Mux` is unchanged. `Real()` returns the vfs name: there is no host path to show.

**paths.** The data folder is a fixed OPFS root (`/wpmu`) on js; there is no `WPMU_HOME`.

## 4. Third-party script libraries (R6)

Libraries (`tf-lib`, `cmcp-0.2`, later `object-editor`; `mudlet-lua` only in a full web build) are never compiled into the wasm, as on desktop. The web client:

1. fetches the registry `manifest.json` and `manifest.json.sig`, verifies the signature against the registry keys pinned in the build (current and next, as doc 11 says);
2. fetches each needed `.wpk`, checks its sha256 against the verified manifest entry and the owner manifest's signature, exactly as `pkg` does on desktop (ed25519 and sha256 from Go's standard library, both fine in wasm);
3. caches the verified bytes in OPFS by sha256 (the same content-addressed layout as `DataDir/cache`), and records the resolved versions in a `libs.lock` kept in OPFS; a lock pin (exact version or `sha256:`) is honoured as on desktop, and a cached file is re-hashed before use;
4. never runs a file that failed a check, and never asks the player to "trust anyway".

**CORS.** GitHub release assets cannot be fetched from a page: the download redirects to a storage host that sends no `Access-Control-Allow-Origin`. And cobraconnd sends no CORS headers either, so the page can only fetch from its own origin. Two ways out:

- **Recommended: the game mirrors them.** The game puts the registry manifest, its `.sig`, the owner manifests and the `.wpk` files it needs under its web root, for example `game/web/libs/` (`libs/manifest.json`, `libs/manifest.json.sig`, `libs/<id>/<version>.wpk`). They are same-origin with the page, so no CORS is involved, and the file rules cobraconnd already enforces are enough (none of these names starts with a dot). **The game is not trusted**: the signatures are still checked against the registry keys pinned in the wasm and the sha256 values in the signed manifests, so a game (or anyone who can write its web root) can withhold a library or serve an old signed one, but cannot change one. A downgrade is limited by `libs.lock` and by the client's declared library ranges, the same rules as desktop. A `wpmupkg mirror <dir>` command can produce the folder (phase W2).
- **Alternative: a CORS-enabled CDN.** Publish the same files on a host that sends `Access-Control-Allow-Origin: *` (GitHub Pages does; a jsDelivr mirror of the waypointmu-libs repository would too). Simpler for games, but every player then fetches from a third party (doc 11's privacy note applies), and the page's `connect-src` must name that host. Offer it as a setting the game turns on, not as the default.

**CMCP packs and blobs** already come from the same origin: CMCP 8.4's `blob/<sha256>` paths on cobraconnd's web port, with immutable caching. The engine checks the sha256 of every blob it fetches (the path is a claim, not a proof) before using it.

## 5. Size and the single-game profile

Measured on 2026-12-02 with Go 1.27.4, `-trimpath -ldflags='-s -w'`, `GOOS=js GOARCH=wasm`. A throwaway `main` kept a reference to each package's constructor (so the linker keeps what a real wiring would reach at minimum; a real client will be somewhat larger). `store` and `lang/js` were built with their stand-in tags, so neither QuickJS nor SQLite is in these numbers.

| Build | raw | gzip -9 | brotli -q 11 |
|---|---|---|---|
| hello world (Go runtime and fmt) | 2.45 MB | 0.71 MB | 0.54 MB |
| engine: core, gmcp, line, net, mxp, pkg, session, store, trigger, ui, world, lang/js, lang/tf, lang/lua, lang/lua/mudlet | 19.79 MB | 4.88 MB | 3.47 MB |
| the same with `wpmu_nolua` | 18.13 MB | 4.53 MB | 3.23 MB |
| the same without lang/tf too | 15.10 MB | | |

Single packages on their own, for where the weight is:

| Kept | raw | brotli |
|---|---|---|
| `net.NewConn` | 6.59 MB | 1.36 MB |
| `crypto/tls.Client` | 7.41 MB | 1.47 MB |
| `net/http.Get` | 10.19 MB | 2.01 MB |
| `fetch.New` (net/http) | 5.54 MB | 1.18 MB |
| `pkg.Verify` (pkg imports fetch) | 6.60 MB | 1.37 MB |
| `session.NewManager` | 4.94 MB | 1.07 MB |
| `ui.NewTrees` | 3.04 MB | 0.66 MB |
| gtfparser `pcre.Compile` | 3.04 MB | 0.65 MB |

**Lua (owner ruling): the single-game web build has no Lua.** No gopher-lua, no `lang/lua`, no Mudlet layer: TF with tf-lib, and JS on the browser's engine. Measured saving: **1.66 MB raw, 0.35 MB gzip, 0.24 MB brotli**. Engine packages never import a language binding (archtest's import rule), so only the `main` package's wiring mentions Lua. The tag lives there:

```go
// waypointmu-web/cmd/wpmu-web/lua.go
//go:build !wpmu_nolua
package main
import "github.com/itsnotyoutoday/waypointmu/lang/lua" // and lang/lua/mudlet
func init() { languages = append(languages, luaBinding) }
```

The single-game build passes `-tags wpmu_single,wpmu_nolua`. Desktop builds (wpmu, the WaypointMU Client) never set `wpmu_nolua` and keep Lua. Speech to text is the opposite, opt-in: only builds with `-tags wpmu_speech` (the desktop release and dev builds) compile a speech backend; the web profile never sets it, so `wpmu.speech` reports "not available in this build" there (18-input-emoji-speech.md, B4). `make wasmcheck` keeps `lang/lua` and `lang/lua/mudlet` wasm-clean, so a full web build stays possible.

**What `wpmu_single` drops.** A page is one game: it opens one connection to the origin that served it, and the world is fixed at build or page time (a `<meta>` in the page, as cobraconnd's page does with `cobra-websocket`). Left out, each behind `//go:build !wpmu_single` in its wiring or as packages the web `main` simply never imports:

| Dropped | Why it is not needed | Saving |
|---|---|---|
| the world list and world book editing (`world.Book` beyond the one entry), worldsets | one world per page | small |
| the head hub (`head`), forwarding, squatter, SWP (`swp/...`) | no other devices attach to a page; SWP also needs pinned-certificate TLS a page cannot do | `swp/wire` is not even buildable on js |
| `/restart` and connection hand-off (`net/handoff.go`, `net/tlsmigrate`) | a reload is a reconnect | the vendored TLS stack |
| TCP and TLS transports | browsers have neither | crypto/tls: the largest single item |
| the multi-session manager's switching (`session.Manager` with one session) | one session | small |
| desktop front ends (`front/tui`, `front/gui`) | the page has its own | |

**Expected size.** With the transport split (no crypto/tls, no tlsmigrate) and `fetch` calling the browser's `fetch` directly through `syscall/js` instead of linking `net/http` (on js, `net/http`'s client is itself a wrapper over the browser's `fetch`, and costs about 7.7 MB raw to get there), the single-game engine should come to roughly 8 to 10 MB raw, **about 2 to 2.5 MB brotli**, plus `sqlite3.wasm` (about 0.9 MB, loaded only if a package uses SQL) and the page's own JS. cobraconnd sends no `Content-Encoding`, so the page should ship pre-compressed files only if the server learns to serve them; until then the raw size goes over the wire. Later options, measured before adopting: `wasm-opt -Oz` (binaryen, typically 10 to 15 percent), and TinyGo (much smaller binaries, but gopher-lua, `encoding/json` and reflection-heavy code need checking).

## 6. Security

**The page's CSP.** cobraconnd sends no CSP header, so the page sets one with `<meta http-equiv="Content-Security-Policy">`, as `game/web/index.html` already does. For the web client:

```
default-src 'self';
script-src 'self' 'wasm-unsafe-eval';
worker-src 'self' blob:;
frame-src 'self';
connect-src 'self' wss://<this host>:<port>;
img-src 'self' data: blob:;
media-src 'self' blob:;
style-src 'self' 'unsafe-inline';
object-src 'none'; base-uri 'none'; form-action 'none'
```

- `'wasm-unsafe-eval'` is needed to compile WebAssembly and allows nothing else: no `eval`, no `new Function`, no inline scripts.
- `connect-src` names only the page's own origin and its own WebSocket; `ws:` is allowed only for a plain-http page on a LAN or localhost. (The existing page allows any `ws:` and `wss:`; the web client should not.)
- A `<meta>` CSP cannot set `frame-ancestors`; a game that wants to stop being framed needs cobraconnd to send the header. That, `Content-Encoding` for pre-compressed files and a real CSP header for the page are the three server changes worth asking cobraconnd for (owner decision; nothing here depends on them).

**MXP links never run scripts.** MXP `<send>` and `<a>` produce a command sent to the game or a URL opened in a new tab with `rel="noopener noreferrer"`, only for `http:`/`https:` schemes, after the user clicks; `javascript:`, `data:` and `blob:` URLs are dropped; MXP text is never inserted as HTML (the front end builds DOM nodes from the parsed elements, as the terminal front end builds cells). This is doc 10's rule, unchanged, and the browser makes it more important, not less.

**Nothing loads code from the network unverified.** The wasm itself, `wasm_exec.js` and the page's JS come from the page's origin. Libraries and packages are verified (signature, sha256) before they reach a Worker. No precompiled bytecode is ever accepted: QuickJS bytecode does not exist in the browser, and the Worker only ever receives source text that passed verification.

**Same-origin rules.** The page talks only to its origin: game socket, files, libraries, blobs. Package code runs in an opaque origin with `connect-src 'none'`, so the only way a package reaches the network is through `wpmu.fetch`, checked by `perm` grants in Go. Storage (OPFS) belongs to the page's origin: two games on different hosts never share a cache, a lock file or grants; two pages on the same origin (the same game) do, which matches doc 06's per-origin hash pins.

## 7. Phasing

**Keep clean now (enforced by `make wasmcheck` and `TestWasmClean`):**

- The packages in `internal/archtest/wasmclean.txt` marked `clean` build and vet for js/wasm with default tags, and never depend on a `stub` or `skip` package or on `modernc.org/libc`, `sqlite`, `quickjs` or `libquickjs`.
- `store` and `lang/js` build and vet for js/wasm with `-tags wpmu_nojs,wpmu_nodb`: the stand-ins mark exactly where the browser backends go.
- New OS-specific code (process signals, `os/exec`, file descriptors, raw sockets) goes in a file with a build constraint, with the browser behaviour said in the doc comment.
- New `wpmu.*` JS API: no synchronous call that needs a round trip to Go (section 2).
- Engine packages keep their storage behind `store.DB`/`store.KV` and file access behind `vfs.FS`; nothing outside `store` and `vfs` opens files by path for package or world data.

**`make wasmcheck` results today (2026-12-02):**

| Package | Result |
|---|---|
| core, event, display, timer, perm, paths, gmcp, line, trigger, ui, ui/wm, media, world, session, head, net, net/telnet, all of net/proto, fetch, pkg, vfs, lang/tf, lang/lua, lang/lua/mudlet | build and vet clean with default tags |
| net/tlsmigrate and its internals, swp, swp/auth, swp/proto, swp/scrollback, swp/tlsutil, front/tui (and cmcpcell), front/gui, cmd/wpmupkg | build, but are not required (not part of a web build, or reached only as dependencies) |
| store | fails with default tags: `modernc.org/sqlite` needs `modernc.org/libc`, which has no js/wasm files. Builds with `wpmu_nodb` |
| lang/js | fails with default tags: imports `store` (above) and `modernc.org/quickjs` (same libc). Builds with `wpmu_nojs,wpmu_nodb` |
| swp/wire | fails: `websocket.DialOptions` has no `HTTPClient` field on js (the browser owns the HTTP connection). Not fixed: SWP is left out of web builds |
| internal/archtest | test-only package (nothing to build) |

Fixed while adding the check: `lang/js/cmcp_ext_test.go` and `lang/js/front_test.go` lacked the `!wpmu_nojs` constraint the other QuickJS tests have, so `go vet -tags wpmu_nojs ./lang/js` failed on every platform.

**Build later, in order:**

| Phase | Work | Size of change |
|---|---|---|
| W1 | `net.WS` transport (usable from desktop against a web port, so it is tested before any browser exists); split `transport.go` and `handoff.go` by `!js` | small |
| W2 | split `pkg` so signature and hash verification (`pkg/sig.go` and the manifest checks) is a leaf package that does not import `fetch`; give `fetch` a js backend over the browser's `fetch` via `syscall/js` instead of `net/http`; `wpmupkg mirror` for games | medium |
| W3 | spike: sandboxed iframe plus blob Workers in Chromium, Firefox and Safari; then `lang/js/engine_browser.go` and the Worker shim, with the mirrored-state API | large |
| W4 | `store/browser_js.go` over sqlite3.wasm and OPFS (IndexedDB KV fallback); `vfs/opfs_js.go` | medium |
| W5 | `waypointmu-web`: the page, a DOM front end that draws the widget tree (doc 04, doc 13), the `main` package with `wpmu_single` and `wpmu_nolua`, the engine in a Worker with the page as its head | large |
| W6 | measure against the size target; `wasm-opt`; decide on TinyGo | small |

## Decisions for the owner

1. A new `waypointmu-web` repository for the page and the web `main`, with the browser backends in waypointmu (recommended), or everything in waypointmu under `front/web` and `cmd/wpmu-web`.
2. Libraries from a game-hosted mirror on the game's web port (recommended), with a CORS CDN as a per-game option.
3. Whether to ask cobraconnd for a CSP header, `frame-ancestors`, and `Content-Encoding` for pre-compressed `.wasm` files (none is required).
4. gmcp.mudstandards.org as a fallback only (recommended), or not at all.
