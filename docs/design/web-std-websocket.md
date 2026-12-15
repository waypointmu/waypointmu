# Design note: `WebSocket` for packages (not implemented)

Status: design only. The standard-names work (`lang/js/api_stdnames_prelude.go`) deliberately leaves
`WebSocket` out: it needs a host transport, a permission, caps and a lifecycle, none of which are pure
JavaScript. This note says how to add it later with the seams that exist.

## Goal

`new WebSocket("wss://host/path", protocols?)` with `onopen/onmessage/onerror/onclose`, `addEventListener`
(it is an `EventTarget` from the standard names), `send(string | ArrayBuffer | view | Blob)`, `close(code, reason)`,
`readyState`, `bufferedAmount`, `binaryType` ("arraybuffer" or "blob"), `url`, `protocol`. JavaScript written for
browsers runs unchanged in packages on every client.

## Permission

- New capability `net:wss://<host>` (and `net:ws://<host>` only for loopback/LAN hosts the player already allows).
  Today `net:<host>` gates `fetch`/`http.request` by host name (`perm.Net(host)`). A WebSocket grant must not be
  implied by an `https` grant for the same host and the reverse also holds: the player's prompt names the scheme
  ("connect to wss://chat.example.com with WebSocket"), because a socket is a long-lived two-way channel.
- Checked in the host function `ws.open` (a `Realm.check` like `fetch`), on the host and port parsed by Go's
  `url.Parse`, never from a JS `URL` object (same rule as WEBAPIS_SECURITY.md: the grant check sees only the string).
  Redirects do not exist for WebSocket; the handshake's final address equals the checked one.
- `ws:` to a non-loopback host is refused (`SecurityError`), as in a secure page.

## Host API (table entries, async where noted)

- `ws.open(url, protocols) -> id` (sync; the handshake result arrives as events), `ws.send(id, b64|text)`,
  `ws.close(id, code, reason)`; events come back to the realm through one registered callback
  (`open`, `message {text|b64}`, `error`, `close {code, reason, wasClean}`), the way timer callbacks are fired,
  so every delivery runs under the package's watchdog budget on the loop (no goroutine calls into JS).
- JS wraps them in a `WebSocket extends EventTarget` that maps ids to instances in a Map.

## Caps (per realm unless stated; all player settings with these defaults)

- connections: 4 open per realm, 16 per world; opening more throws `QuotaExceededError`.
- message size: 1 MiB per message in either direction (the transport reads with a limit and closes with 1009).
- send rate: token bucket of 64 messages/s and 256 KiB/s; `bufferedAmount` counts queued bytes and `send` over
  a 4 MiB queue closes the socket (1008) rather than growing memory.
- receive backpressure: at most 256 undelivered messages or 4 MiB per socket are queued for the loop; beyond
  that the reader stops reading the socket (TCP backpressure) instead of dropping.
- idle: no keep-alive traffic from the host except protocol ping/pong answers; a socket idle with no pong for
  60 s closes with 1006.
- handshake time-out 15 s; total lifetime unbounded while the package runs.

## Transport per platform (existing registration seams)

- Desktop/terminal (Go): `nhooyr.io/websocket` or `gorilla/websocket` behind a `ws.Transport` interface analogous to
  `fetch.Transport`: `Dial(ctx, TransportRequest) (Conn, error)`. TLS verification is not configurable by packages.
- Web wasm (`GOOS=js`): `fetch/transport_js.go` shows the pattern: the browser build carries no `net/http`, the
  program that builds it calls `fetch.RegisterTransport` once. A sibling `ws.RegisterTransport` is registered by
  the web client's `main`, implemented with the browser's own `WebSocket` through `syscall/js`; message and close
  callbacks are posted onto the core loop (never run JS-in-Go directly).
- Studio: the same Go transport as desktop, in the Studio process.
- A client without a transport leaves `WebSocket` **undefined** (`typeof WebSocket === "undefined"`), exactly as
  libraries expect to feature-detect; the prelude defines it only when the host reports a transport.

## Lifecycle

- Realm close, package disable, upgrade or `stop`: every socket of the realm is closed (1001, "going away") before the
  runtime is torn down, and queued events are discarded. Sockets are never inherited by a later realm of the package.
- A package that breaches its script limits is disabled; its sockets close with it.
- Errors: a refused permission or a failed handshake fires `error` then `close` (1006) as in browsers; the reason text
  is not leaked beyond "connection failed" (no DNS or TLS detail to the page, as browsers do).

## How the web client constrains it

- The web client page runs under a Content-Security-Policy; `connect-src` must list the WebSocket origins. A package
  cannot widen it, so in the web build only origins in the client's `connect-src` can work, regardless of grants.
  Practical consequence: either the relay (`relay.waypointmu.net`) proxies package sockets (a `/ws?target=` route
  that applies the same host allow-list server-side and the same caps), or the policy allows `wss:` broadly and the
  permission prompt is the only gate. The first is safer and is the recommendation; it needs a relay change and a
  decision on who pays for the relayed traffic.
- Browsers add `Origin` to the handshake and forbid custom headers; packages get the same: no header option.
- Mixed content: a page served over https cannot open `ws:`; the web build refuses it.

## Out of scope

- `WebSocketStream`, extensions negotiation options, custom headers, subprotocol-specific helpers, compression tuning.
- Server sockets, raw TCP/UDP, WebRTC, EventSource (SSE could ride `http.request` streaming later).
- Reconnect logic (libraries do that), cookies on the handshake (the existing cookie jar rules would need a review).
- Telnet/MUD connections themselves: those stay the client's own connection layer, not a package API.
