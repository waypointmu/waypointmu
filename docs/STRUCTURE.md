# WaypointMU project structure

Status: **frozen** by [ADR-0001](adr/0001-waypointmu-architecture.md), 2026-12-02; amended by [ADR-0002](adr/0002-cmcp-core-in-the-engine.md) (the `cmcp` package, rule 8) and [ADR-0003](adr/0003-help-corpus-module.md) (the help module), [ADR-0004](adr/0004-help-content-is-a-package.md) (its content is a library package). Changing anything on this page (adding, removing, merging or moving a package, or changing an import rule) needs a new ADR that supersedes the relevant part of ADR-0001. Adding files inside an existing package does not.

This page replaces the frozen `docs/STRUCTURE.md` of squatClientDaemon, whose copy also lives in squatClient. Both repositories are being retired.

## Repositories

| Repository | What it is | Depends on |
|---|---|---|
| `github.com/itsnotyoutoday/waypointmu` (this one) | The engine module: one Go module, every engine package, the language bindings, the front-end layers. Also, in `help/`, the separate module `github.com/itsnotyoutoday/waypointmu/help` (tags `help/vX.Y.Z`): the code of the help both clients show: parser, front-end and version filter, renderer, terminal pages, wiki (ADR-0003); the topics are the `help` library of waypointmu-libs (ADR-0004) | gtfparser, cmcp (sdks/go: protocol types and rules); the help module depends on nothing |
| `waypointmu-client` | The WaypointMU Client: Wails v2 desktop app, React frontend | waypointmu (`front/gui`) |
| `wpmu` (formerly gtf) | The TinyFugue-compatible terminal client and `wpmu --headless` | waypointmu (`front/tui`) |
| `waypointmu-packages` | The package registry: one signed `manifest.json` that points at owner-hosted packages | nothing |
| `gtfparser` | The TinyFugue interpreter (its own `scripts/difftest.py` tests it against real tf); the overhaul's compatibility gate is wpmu's `make compat` against gtf@`dc4b40a` | nothing |
| `cmcp` | CMCP specifications, conformance vectors and the Go SDK whose protocol rules the engine's `cmcp` package runs | nothing |

Retiring: `squatClientDaemon` and `squatClient` (bug fixes only until the WaypointMU Client and wpmu reach parity; see `docs/design/12-squatclient-reuse.md`).

## Packages in this module

Every package below exists (with a `doc.go`) from the first commit. Paths are relative to the module root.

### Engine (loop-owned unless noted)

| Package | Owns |
|---|---|
| `core` | The engine loop: Post/Do, `core.Async`, deadlines, watchdog, the fake clock for tests. The only package other engine packages may use for scheduling. |
| `event` | The event catalogue, including Mudlet-compatible `sys*` events. |
| `timer` | Timers and repeats on the engine clock. |
| `world` | The world model behind `worlds.json` and TF world files. |
| `net` | Telnet, TLS, MCCP, charset, MXP option 91 and the Pueblo handshake. Readers and writers run off-loop and only post. |
| `line` | The line pipeline: spans, gag, replace, highlight, prompts, MXP and Pueblo parsing. |
| `session` | One game connection: input, output, prompts, capture, per-world settings. |
| `trigger` | Trigger, alias, timer and key dispatch across TF, Lua and JS. |
| `gmcp` | GMCP state, merge, change events, send, `Cobra.*` routing, `Core.Supports`. |
| `cmcp` | The CMCP protocol core, one per game connection (ADR-0002, ruling R7): handshake, editions, scopes, contexts, subscriptions, live data, content transfers and their checks, commands, `Sound.*`; built on the cmcp Go SDK; read by scripts through `wpmu.cmcp.*`. |
| `display` | Display capabilities, `wpmu.supports`, terminal detection results. |
| `ui` | The widget tree and workspaces. |
| `media` | Sound and media: Client.Media, MSP, MXP/Pueblo sound, CMCP `Sound.*`. |
| `perm` | Permissions, grants, push settings, kill switches. |
| `pkg` | `.wpk` and `.mpackage` install, upgrade, rollback, hash pins, registry sources. |
| `vfs` | The permission-checked file layer. |
| `store` | SQLite storage (omitted under the `wpmu_nodb` build tag). |
| `fetch` | https downloads with size caps and a sha256-keyed cache (workers, results posted to the loop). |
| `head` | Heads (displays) and forwarding with its script hooks. |
| `swp` | The squatter wire protocol, pairing, scrollback, resync instead of drop for heads that understand it. |

### Language bindings

| Package | What it is |
|---|---|
| `lang/tf` | The TF binding: gtfparser host adapter, built from gtf's `internal/client` (ruling R1). |
| `lang/lua` | Lua 5.1 (gopher-lua): `wpmu.*` API; `lang/lua/mudlet` is the Mudlet compatibility layer. |
| `lang/js` | QuickJS: `wpmu.*` API, bytecode cache, built-in extension loading (omitted under `wpmu_nojs`). |

### Front-end layers

| Package | What it is |
|---|---|
| `front/gui` | Widget tree and output to the WaypointMU Client's React front end (the Wails bindings live in waypointmu-client). |
| `front/tui` | Widget tree and output to terminal cells (wpmu). |
| `front/remote` | SWP's `ext.head`: a remote display as a head on the hub (engine side), and the head side's `Link` that attaches a local head to a remote engine (wpmu `/attach`, the WaypointMU Client's attach). |

### Built-in extensions and internals

| Path | What it is |
|---|---|
| `cmcp-0.2` (waypointmu-libs) | The CMCP 0.2 presentation over the `cmcp` core: TypeScript, bundled with esbuild, installed as a script library (ruling R6, never embedded). The first QuickJS module. |
| `ext/<name>` | Further built-in extensions, each a QuickJS package with a manifest. |
| `internal/archtest` | The import-direction test that enforces this page. |
| `internal/...` | Test utilities (`fakemush`, `tftest`) and other private helpers. |
| `cmd/...` | Development tools only; the shipped programs live in wpmu and waypointmu-client. |
| `docs/design` | The approved design documents 00 to 12. |
| `docs/adr` | Architecture decision records. |

## Import directions

Dependencies point down: front ends and bindings sit on top of the engine; the engine never knows them.

```
        cmd/, internal/ (top: may import anything)
                 |
   front/gui  front/tui  front/remote  lang/tf  lang/lua  lang/js
        \         \               |        |        /
         \         +--------------+--------+-------+
          \                       |
           +----------------------+
                                  v
                       engine packages (core ... swp)
```

Rules, enforced by `internal/archtest` (`go test ./internal/archtest`):

1. An engine package never imports `lang/...` or `front/...`.
2. A language binding never imports another language binding. A layer inside one binding (`lang/lua/mudlet`) may import that binding (`lang/lua`).
3. Language bindings and front ends never import each other.
4. `internal/...` and `cmd/...` may import anything in the module.

Further rules, kept by review until the archtest grows checks for them:

5. Inside the engine, `core` imports no other engine package; `event` and `timer` import only `core`.
6. Loop-owned packages hold no mutexes; only `core`, `net` readers and writers, `fetch` workers and `swp` transport use synchronisation primitives.
7. Nothing outside `perm` decides a permission; nothing outside `vfs` opens a user or package file on a script's behalf.
8. CMCP protocol logic lives in one place, the engine's `cmcp` package (ADR-0002): no front end, binding or script applies a protocol rule; scripts read and act through `wpmu.cmcp.*`. CMCP presentation (layout packs to widgets) lives in the `cmcp-0.2` library and in the front ends.
9. No Mudlet (GPL-2.0) source is copied; Mudlet compatibility matches documented behaviour.

## Build tags

| Tag | Effect |
|---|---|
| `wpmu_nodb` | Builds without `store` (no SQLite); Mudlet `db:` reports unavailable. |
| `wpmu_nojs` | Builds without `lang/js`; no extensions, no CMCP. |

## Formats

Formats we define use zstd: `.wpk` (tar + zstd, `manifest.json` first), `.ndjson.zst` logs, `.tar.zst` exports. Compatibility formats stay as their ecosystems define them (`.mpackage` zip, Mudlet XML, TF world files, MCCP2 zlib).
