# WaypointMU

WaypointMU is a MU* client engine: one Go module that connects to MUDs and MUSHes and runs TinyFugue, Lua 5.1 (with Mudlet package compatibility) and JavaScript (QuickJS) scripts on one shared API. Scripts and games describe screens once, as a widget tree, and every front end draws it: a desktop window, a terminal, or a remote device.

**Status: early.** The design is approved (December 2026); the packages are scaffolds. Nothing here is ready to use yet.

## The family

| Project | What it is |
|---|---|
| **waypointmu** (this repository) | The engine module: sessions, telnet, the line pipeline, triggers, GMCP, MXP and Pueblo, widgets, packages, permissions, and the TF, Lua and JS bindings |
| **wpmu** | The TinyFugue-compatible terminal client (formerly gtf); `wpmu --headless` keeps sessions running for other devices |
| **WaypointMU Client** (`waypointmu-client`) | The desktop app, replacing squatClient |
| **waypointmu-packages** | The package registry: one signed manifest listing owner-hosted packages |
| **gtfparser** | The TinyFugue interpreter and its compatibility test suite |
| **cmcp** | The CMCP protocol: game-driven client interfaces |

squatClientDaemon and squatClient are being retired in favour of this engine, the WaypointMU Client and `wpmu --headless`.

## Documents

- [docs/STRUCTURE.md](docs/STRUCTURE.md): the frozen package layout and import rules
- [docs/adr/0001-waypointmu-architecture.md](docs/adr/0001-waypointmu-architecture.md): the architecture decision
- [docs/design/](docs/design/): the approved design
  - [00 Overview](docs/design/00-overview.md) and [01 Decisions](docs/design/01-decisions.md) (the authority when documents disagree)
  - [02 Concurrency](docs/design/02-concurrency.md), [03 Go Client API](docs/design/03-go-client-api.md), [04 Widget and display standard](docs/design/04-widget-display-standard.md), [05 Forwarding](docs/design/05-forwarding.md)
  - [06 Preferences and security](docs/design/06-preferences-security.md), [07 Lua and Mudlet](docs/design/07-lua-mudlet.md), [08 TF split](docs/design/08-tf-split.md)
  - [09 CMCP 0.3](docs/design/09-cmcp-0.3.md), [10 MXP and Pueblo](docs/design/10-mxp-pueblo.md), [11 Package repository](docs/design/11-package-repository.md), [12 Reusing squatClient](docs/design/12-squatclient-reuse.md), [15 Web (WebAssembly)](docs/design/15-web.md), [16 Standard library](docs/design/16-standard-library.md), [17 Developer Tools](docs/design/17-devtools.md)

## Building

```
go build ./...
go test ./...
```

Build tags: `wpmu_nodb` leaves out SQLite storage; `wpmu_nojs` leaves out QuickJS (and with it extensions and CMCP).

`make wasmcheck` checks that the packages a browser build needs still build for `GOOS=js GOARCH=wasm` ([15 Web](docs/design/15-web.md); the list is `internal/archtest/wasmclean.txt`).

## Licence

GPL-3.0-or-later. See [LICENSE](LICENSE).

## Versions

Consumers (wpmu today) require a tagged release (v0.0.1 onwards). To work on waypointmu and a consumer
together, use a `go.work` that lists both checkouts; never commit a `replace` to a local path.
