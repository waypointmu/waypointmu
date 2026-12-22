# The WaypointMU web client

> **Superseded by 35-38 (proposed), 2026-12-21, in part (36, 37). Awaiting owner decision 8 (DECISIONS-OPEN.md); until it
> is accepted the text below stays in force.** Affected: "keep the relay a stateless pipe" (Goal) and
> "content-free logging" (Security), which a disk spill of game text and a data-layer history copy would change
> (only the sealed form fits them unless the owner reverses them); and "Drop: attach/relay/SWP in the web client"
> (Decisions), which a versioned browser protocol with control records changes. Control frames are sent only after
> the relay announces support (36, section 4).

Status: approved 2026-12-13; implementation begins. This solidifies 15-web.md (the engine in a
browser) into the product: the real client at `play.waypointmu.net`, dialing MUDs through a wpmu
relay mode, with GMCP+, packages, the object editor, and a web admin console for the relay.

## Goal

Run the actual WaypointMU Client (TF + Lua + GMCP+ + packages + object editor + gfx + widgets) in a
browser, connect to any real MUD, need no account to play, and be administerable from the web, while
matching MudForge on fit and finish. MudForge relays a server-side core; we run the client in the
tab and keep the relay a stateless pipe.

## Decisions (locked)

- Engine in the browser (wasm). Lua is plain (`lang/lua`); the Mudlet emulation layer
  (`lang/lua/mudlet`) is not in the web profile.
- Keep: GMCP+ (`gmcp/gnext` + `gplus` + `gmcpkg/gmcpplus`), multi-world (profile-gated), the widget
  model, gfx/3D, layouts, history, packages (game + registry), the object editor.
- Drop: Mudlet, attach/relay/SWP in the web client, speech, the desktop shell (Wails + native OS
  integration), keychain.
- The relay is a wpmu mode, not a repo: `wpmu --headless -f relaymode.tf` serves a raw
  telnet-over-WebSocket bridge and the admin API on one server (`relay.waypointmu.net`).
- Files: VFS over OPFS; KV over IndexedDB; localStorage only for tiny flags. SQLite store is
  deferred (`wpmu_nodb` interim).
- `js/wasm` + FS seam is the default; a short `wasip1` spike decides if the seam refactor is too
  large (then WASI + a browser WASI VFS, with a socket import).
- Admin is a route of the client (`play.waypointmu.net/admin`), authenticated to the relay; the
  relay reads its users and passwords from a JSON file (`relay_auth_file`).
- Anonymous connections are dropped after `relay_hold_time` idle; a resume token re-attaches within
  the window. Persistent sessions and stored MUD credentials come later.

## Architecture

```
play.waypointmu.net (static: HTML, JS bundle, engine.wasm)
  main thread: React renderer (reused) + WorkerEngine adapter + /admin route
  Web Worker: wasm engine (core, net.WS, TF, Lua, gmcp/gnext+gplus, mpkg, perm)
       VFS over OPFS; KV over IndexedDB
  wss -> relay.waypointmu.net (/telnet) -> telnet/TLS -> any MUD
       also /admin (authenticated) -> relay admin API
  world manager can also dial wss:// games directly (telnet.mudstandards.org)
```

## Repositories

New: `waypointmu-web` (the wasm main, page, Worker glue, build/deploy).

Modified: `waypointmu` (browser backends, FS seams in gplus/mpkg/boot, js splits),
`gtfparser` (FS seam), `gmcpkg` (fs.FS reads), `waypointmu-client` (WorkerEngine adapter, admin
route, host/profile gating, responsive UI), `wpmu` (relay mode + bridge + admin API),
`waypoint-website` (play CTA), `waypointmu-libs`/`waypointmu-packages` (same-origin mirror).

## Workstreams

1. Phase 0: `js/wasm` vs `wasip1` spike against a test MUD; decide the FS approach.
2. FS seam: gtfparser opener; `gplus.PackageSpec` over `fs.FS`; mpkg/boot/paths through VFS.
3. Transport: `net/transport_ws.go` (`telnet.mudstandards.org`), `!js` native split; world manager
   wss-direct.
4. VFS: `vfs/opfs_js.go` (sync handles in a Worker, async fallback), memory FS; `store.KV` over
   IndexedDB; paths root.
5. Web main + Worker + `WorkerEngine` adapter; profiles (locked/free/full/lite/kiosk/demo).
6. GMCP+ + packages (game blob fetch, registry mirror, signatures) + object editor (browser JS +
   sandboxed screens).
7. Relay: `/telnet` bridge, SSRF guard, anonymous token, hold-time/quotas, TLS, metrics.
8. Admin: relay `admin.*` API + client `/admin` route.
9. Hosting: `play.waypointmu.net`, CSP, `relay.waypointmu.net`, deploy CI.

## Relay mode and relaymode.tf

`relaymode.tf` sets ordinary tf variables; `internal/relay` reads them at start. See
`wpmu/docs/relaymode.tf` for the example.

## Admin credentials

`relay_auth_file` points at JSON:

```
{
  "users": [
    { "name": "ops", "role": "admin", "passwordHash": "scrypt$..." }
  ]
}
```

The relay reads and validates it at start; `/relay admin add <user>` prompts for a password with
echo off and rewrites the file. Admin calls travel over `relay.waypointmu.net` and never share the
anonymous player token.

## Security

Relay: SSRF guard (deny loopback/private/link-local/metadata, resolve-then-connect, port policy),
anonymous-token expiry, per-IP quotas, content-free logging, TLS/ACME, one origin.
Client: strict CSP (`wasm-unsafe-eval`, `worker-src blob:`), sandboxed package Workers, sandboxed
screens, no host FS, OPFS per origin, `perm` grants unchanged, MXP link safety.
Packages: sha256 and signatures on both game blobs and the registry.
