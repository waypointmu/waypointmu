# Reusing squatClient in the WaypointMU Client

Status: approved 2026-12-02

## Most of squatClient's window carries over; its engine glue does not

The React frontend, the WebGL graphics runtime, the MUSH code tooling, the help system and the desktop integration are worth keeping. What has to go or be rewritten is everything that talks to squatClientDaemon: the bound `EngineAPI`, the TinyFugue bridge, the CMCP 0.2 Go glue and the settings dialog. The MUSH object editor moves out of the client into the `object-editor` QuickJS extension (11), written once for the WaypointMU Client and wpmu. Line counts are from the current tree (Go without tests; frontend TS, TSX and CSS without tests).

| Figure | Meaning |
|---|---|
| 12,813 | Go lines surveyed |
| 34,951 | frontend lines surveyed |
| 65% | kept as is (18%) or adapted (47%) |
| 13% | moved into the object-editor extension (MUSH tooling, editor UI, its bindings) |
| 15% | rewritten (EngineAPI bindings, api contract, Settings, CMCP 0.2 renderer) |
| 5% | moved into the engine |
| 2% | dropped with the TF bridge and daemon |

Verdicts: **keep** (as is), **adapt** (keep and change), **engine** (move into waypointmu), **extension** (move into the object-editor extension), **rewrite**, **drop**.

## Go side: keep the desktop shell, rewrite the bindings

The new client is a Wails app on `waypointmu` with the `front/gui` layer. Its Go side shrinks to bindings that call the engine through `Do`/`Post`, plus desktop pieces the engine never needs.

| Piece | What it is | Lines | Depends on sCD | Tests | Verdict | What changes |
|---|---|---|---|---|---|---|
| main.go, app_\*.go | Wails wiring: startup, bound app methods, about, attention, nudge, props/edit bindings at root | 1,366 | engine, proto, tfengine | badge_test | adapt | Bind the front/gui layer instead of app.Service; drop TF bridge entry points |
| menu\*, native\*, attention\*, badge.go | Native menus, macOS dock badge, taskbar flash, platform hooks (Obj-C on macOS) | 1,151 | none | badge, native hooks | keep | Rename strings and bundle ids only |
| internal/app service.go, api.go | The EngineAPI bound to Wails, events to the window | 754 | engine, proto | service_test | rewrite | Thin front/gui bindings calling the engine with Do/Post; events come from the head stream |
| internal/app props.go, edit.go, edit2.go | Object editor bindings: attributes, flags, locks, props | 723 | engine, proto | props, edit, edit2 tests | extension | Replaced by the object-editor extension, which uses `wpmu.session.capture` and `session:send` (11) |
| internal/app history.go | Per-world command history, O_APPEND log, search | 402 | engine | history_test | engine | Loop-owned history in session (03 mapping) |
| internal/app sound.go, sound_recipe.go, sounddata/ | Game sound recipes (TOS, TNG, DS9, Voyager, Klingon, Romulan, Ferengi), mute, cues | 815 | engine | sound, mute tests | adapt | Decisions move to the media package; playback stays in the web view; recipes kept as data |
| internal/app cmcp.go, cmcp_themes.go | CMCP 0.2 glue between the daemon engine and the window | 237 | engine | cmcp_themes_test | drop | CMCP 0.2 comes only from the built-in cmcp-0.2 extension (the first QuickJS module); no Go CMCP controller exists in the new client |
| internal/app layouts.go, dirsig.go | Layout folder watching and loading (stat-only change check) | 210 | none | layouts, dirsig tests | adapt | Compiled output becomes widget-tree specs; dirsig keeps |
| internal/app gfxbridge.go + internal/gfx | /gfx and /canvas command layer, scene mirror, op journal | 2,092 | none | gfx tests (403) | engine | Command layer under the engine's ui package so wpmu sees the same scenes (degraded); delivery to the window via front/gui |
| internal/app squatters.go | Pairing with and reconnecting to remote squatters | 316 | auth, engine | squatters_test | adapt | Becomes the swp client that attaches the window as a head to headless wpmu |
| internal/app tf.go, tfmirror.go, tfhelper.go, tfscripts/ | Mirror of a real TinyFugue behind tf-squatterd | 522 | engine, proto, wire | tf, tf_live tests | drop | The real-TF bridge is retired; TF runs in lang/tf |
| internal/app diaglog.go + internal/dlog | Always-on redacted diagnostics timeline (gzip segments and zip export today) | 1,459 | engine (diaglog) | dlog 360, diaglog tests | adapt | dlog subscribes to engine events instead of the daemon bus; segments become zstd (`.ndjson.zst`) and the export `.tar.zst` (R2c) |
| internal/diag | Help > Diagnostics platform facts | 477 | proto | diag_test | keep | Drop the proto import |
| internal/app files.go | Reads a user-chosen text file for /upload (5 MiB cap, binary check) | 190 | none | files_test | keep | Goes through vfs permissions when a script asks |
| internal/app syswatch.go, nudge.go, gametype.go | Sleep/wake and network watch, reconnect nudge, game type bridge | 123 | engine (gametype) | syswatch, nudge tests | adapt | Nudge heads and swp; game type moves to the engine |
| internal/config | worlds.json, settings.json, squatters.json, window.json, files.json; atomic, versioned | 820 | none | config_test (276) | adapt | worlds.json read by the engine's world.Book; settings schema per 06 with a migration |
| internal/secrets | Game passwords in the OS keychain (go-keyring), no plaintext fallback | 114 | none | secrets_test | keep | The GUI's SecretStore; new service name with a one-time copy |
| internal/desktop | Linux D-Bus notifications and desktop integration | 293 | none | desktop_test | keep | - |
| internal/layouts | Finds and compiles .layout/.tsx/.jsx/.ts/.js layouts with esbuild | 523 | none | layouts_test (227) | adapt | Compile target becomes the widget tree, not React components; esbuild also builds `ext/*` and `wpmupkg` packages |
| internal/themes | Theme folder discovery | 94 | none | themes_test | adapt | Themes map onto theme tokens |
| internal/stdlib + assets | stdlib.tf, gtfcompat.tf, gfx.tf, the squat-gfx Lua plugin (LCARS, TOS, Klingon, Romulan, Ferengi themes), OFL fonts; a TF library copy (780 KB) | 132 | lua, proto, tfengine (tests) | stdlib tests (1,757) | adapt | Assets kept and renamed to wpmu; the TF library copy is removed (one copy in lang/tf) |

## Frontend: the most reusable part

React 18, zustand, CodeMirror 6, `@tanstack/react-virtual`, marked and DOMPurify. None of it depends on squatClientDaemon directly; everything reaches the engine through `src/api`, so that is the one seam to replace.

| Piece | What it is | Lines | Depends on | Tests | Verdict | What changes |
|---|---|---|---|---|---|---|
| components/output + lib/runs, linkify | Virtualised output, styled runs, block-art tiling, screen-reader live region | 575 | api types | output, runs, linkify tests | adapt | Spans come from the engine line package; links later include OSC 8 and MXP/Pueblo |
| components/input + lib input helpers | Input line, multi-line editor pane, password input, keymap, TF keys, drafts, block sender | 882 | api | input, keymap, tfkeys tests | adapt | Input goes to the engine as head input |
| components/codeeditor | CodeMirror 6 editor, undo-safe controlled value, themes | 494 | none | codeeditor tests | keep | Also the GUI implementation of the `editor` widget (04), driven by a package's grammar |
| lib/mushcode + softcode.ts | MUSH code tokenizer, brace balance, formatter, highlighting, 519-line function list | 751 | none | mushcode tests | extension | Ported into the object-editor extension (grammar for the `editor` widget, function list as data); its tests move with it |
| components/editor + lib/editor + editor stores | The MUSH object editor workspace: attributes, locks, flags, search, side-by-side diff | 4,774 | api | editor tests (6 files) | extension | Rebuilt as the object-editor extension on the workspace API (11); the React components are the reference for its behaviour and are deleted once the extension reaches parity |
| components/dialogs/SettingsDialog | Settings dialog | 700 | api | cmcp.settings test | rewrite | The 13-tab Preferences from 06 |
| components/dialogs (WorldManager, QuickConnect, Rename, Away, About, Diagnostics, DiagLog) | World manager and everyday dialogs | 1,600 | api | worlds.groups, diag tests | adapt | World manager edits both world formats through the engine |
| dialogs PackConsent, Layouts, Squatters | Pack consent, layout picker, squatter pairing | 600 | api | cmcp.consent, layout.dialog tests | adapt | Consent becomes the Ask prompt of the permission model; squatters become paired devices and heads |
| dialogs TFScripts, TFWorlds | Editing a real TinyFugue's scripts and worlds through the bridge | 340 | api | tf.ui test | drop | Retired with tf-squatterd |
| help system (help/, components/help, build scripts) | Topic tree, search index, renderer, content guards, 42 topics and imported references | 1,183 | none | help tests (4 files) | keep | Content rewritten for the new names; TF-COMPAT and LUA-API regenerated |
| gfx (WebGL2 runtime) | SDF shapes, meshes, atlas text, shaders, starfield, particles, tweens, expressions, frame loop that sleeps when idle | 4,602 | none | gfx tests (6 files) | keep | The GUI renderer for the scene/art widget of the widget standard |
| cmcp + cmcp/skins | DOM renderer for CMCP 0.2 screens, panes, overlays, audio, LCARS-style skins | 4,125 | api | cmcp tests (19 files) | rewrite | Not carried over as a controller: the WaypointMU Client gets CMCP 0.2 only through the built-in cmcp-0.2 extension; the widget drawing and LCARS skins are reused inside the one node renderer, and the 0.2 logic is rewritten in TypeScript inside `ext/cmcp-0.2` |
| layout + layout/components | TSX layout runtime, built-in layouts, Lua squat.ui windows (luaui) | 1,873 | api | layout tests (6 files) | adapt | User TSX layouts keep rendering as React (`only: gui`) and also compile to the widget tree where possible; a layout that fails to compile is never deleted, its error is shown (Q-SUR2); luaui is replaced by the widget renderer |
| state | zustand stores, controller, buffers, history view, sound mute | 2,285 | api | engine-events, history tests | adapt | Fed by the head stream instead of daemon bus events |
| api/types.ts, api/wails.ts | Typed contract and Wails bridge to the daemon engine | 1,473 | squatClientDaemon (via app.Service) | api.wails test | rewrite | Generated from the new front/gui bindings |
| api/mock.ts, mock-game.ts, mock-samples.ts | A mock engine and game for development without a server | 2,859 | none | api.mock test | adapt | Re-pointed at the new contract; keeps the window developable offline |
| styles, themes | App CSS (3,677) and built-in themes | 3,972 | none | css, themes tests | adapt | Colours become theme tokens |
| other components (tabs, statusbar, menu, search, history, upload, console) | Session tabs, status bar, menus, search, history browser, upload | 1,863 | api | menus, upload, connect.tab tests | adapt | Mostly unchanged; data from the new stores |

## Tests and tooling

| Piece | Verdict | Note |
|---|---|---|
| Makefile, wails.json | adapt | Version from the git tag (already done), new app and bundle names |
| scripts/build-from-head.sh | adapt | Builds one repo plus the engine module instead of two repos |
| scripts/genicon.go, sync-help.sh | keep | New icon art |
| scripts/gtf-integration.sh, gtf_integration_test.go | adapt | Become wpmu integration tests (headless wpmu plus the window as a head) |
| .github/workflows/build.yml (206 lines) | adapt | Keep the matrix: linux-amd64, windows-amd64 (NSIS installer), macos-universal |
| Diagnostics policy (`-X main.diagnosticsMode`) | keep | always / optin / off stays |
| docs/ (DESIGN, GFX, LAYOUTS, EDIT, THEMES, DIAGNOSTICS, ADRs) | adapt | TF-BRIDGE, SQUATTER-\* and PROTOCOL retire with the daemon |
| Live CMCP 2 tests | adapt | Kept as the parity gate: the built-in cmcp-0.2 extension must pass them, plus side-by-side screens in the GUI and the terminal, before gtf's native 0.2 is deleted |
| Object editor live-game test (888 lines, squatClientDaemon) | adapt | Kept as the parity gate for the object-editor extension; fixtures move to `testutil/fakemush` |

Test coverage today:

| Suite | Size |
|---|---|
| Go, `internal/app` | 4,559 test lines, incl. `gtf_integration_test.go` and live TF tests |
| Go, other internal packages | 3,367 test lines (stdlib 1,757, gfx 403, dlog 360, config 276, layouts 227) |
| Frontend (vitest + jsdom) | 86 files in `frontend/tests`: output, input, editor, mushcode, gfx, layout, help, cmcp, themes, smoke |
| Probes | WebKit probes for help and editor (`scripts/webkit-probe`) |

Tests for pure modules (runs, linkify, gfx core, help guards, keymap) move over untouched; mushcode and editor tests move with the object-editor extension. Tests through `api/wails` and the CMCP 2 suite are rewritten with their code.

## squatClientDaemon pieces that served the app

03 already moves these into the engine; listed here so nothing the window relies on is lost when the daemon repo is archived.

| Piece | Lines | Used by the app for | Verdict | New home |
|---|---|---|---|---|
| pkg/testutil/fakemush | 728 | A scripted MUSH server in Go tests | engine | waypointmu test utilities |
| pkg/testutil/tftest | 475 | TF test helpers | engine | lang/tf test utilities |
| pkg/engine capture.go | in pkg/engine (10,875) | Object capture (SQUATCAP) | engine | `Session.Capture` (03) |
| pkg/engine mushobj\*.go | in pkg/engine | The object editor's reads and writes | extension | the object-editor extension (TypeScript); Go stays the reference until parity |
| pkg/engine gametype.go, fetch.go | in pkg/engine | Game type probes, attribute fetches | engine | session |
| pkg/selfupdate | 657 | Daemon self-update | drop | Releases update the desktop app; wpmu keeps gtf's updater |
| internal/daemon, internal/tfbridge, cmd/\* | 6,836 | squatterd, tf-squatterd, the real-TF bridge | drop | Headless wpmu replaces them |

## The most valuable assets to carry over

- **Graphics runtime.** A WebGL2 scene renderer with SDF shapes, atlas text, shaders and particles (4.6k lines, 6 test files). Nothing in the design replaces it; it becomes the GUI side of the art/scene widget.
- **Output pane and block-art tiling.** Virtualised output that tiles half and full blocks without gaps, keeps selection and copy, and has a screen-reader live region.
- **MUSH tooling.** The tokenizer, brace balancer, formatter and function list: they become the object-editor extension's grammar and data.
- **Code editor.** CodeMirror 6 with MUSH highlighting and undo that ignores loaded text; the GUI's `editor` widget.
- **Help system.** Deterministic build, search index and content guards that keep help self-contained.
- **Star Trek content.** Sound recipes per era and faction, LCARS and faction themes, OFL fonts: the Star Trek MUSH's look and sound.
- **Diagnostics.** dlog and diag: redacted session timeline with a size budget and an export (zstd segments, `.tar.zst` export in the new client).
- **Desktop integration.** Native menus, dock badge, taskbar flash, Linux D-Bus notifications.
- **Mock engine.** A full mock game so the window can be built and tested with no server.

## What blocks reuse

- **One contract for everything.** `api/types.ts` (1,066 lines) and `api/wails.ts` mirror app.Service on the daemon engine. Every component reaches the engine through them, so they must be replaced first, generated from the new bindings.
- **Event model.** The window is fed by daemon bus events. The new source is the head stream (snapshot plus patches); `state/controller.ts` carries most of that change.
- **CMCP 0.2 split across Go and DOM.** The renderer depends on Go glue that is being dropped. It survives only as the built-in extension.
- **The object editor is React and Go.** It must be rebuilt on the workspace API to run in wpmu too; the React version is the behaviour reference meanwhile.
- **Layouts compile to React.** User TSX layouts and Lua squat.ui windows render as React today; the widget standard wants one tree for GUI and TUI.
- **Settings schema.** SettingsDialog and `config/settings.json` change shape (retired keys, colorDepth, motion).
- **The squat name everywhere.** Config folder, keychain service, Lua and layout API names, bundle ids and help text.

## Migration order: get the new window running early

1. **New repo and shell.** Wails app, Makefile, workflow, diagnostics, native integration, config and secrets, frontend shell, styles, themes, help, running on the mock engine.
2. **Contract.** Generate api/types and the binding from front/gui; port state/controller to the head stream.
3. **Play a game.** Output pane, block tiling, input, history and world manager against the waypointmu engine.
4. **Preferences.** The new 13-tab Preferences with settings and keychain migration.
5. **Builder tools.** Code editor as the `editor` widget; the object-editor extension (MUSH tooling ported, capture on the engine) on the workspace API.
6. **Graphics and layouts.** gfx runtime as the scene widget; layouts and themes onto the widget tree and tokens.
7. **Remote and CMCP.** Attach to headless wpmu as a head; CMCP 0.2 through the built-in extension; sound through media.

Step 1 runs on the mock engine, so the new repo builds, tests and ships a window before the engine exists. Each later step plugs one more engine feature into an already-working window. squatClient keeps receiving fixes until step 7 lands, then is archived with squatClientDaemon.

The WaypointMU Client lives in a new repository, `github.com/itsnotyoutoday/waypointmu-client`; code is carried over from squatClient, whose repository keeps its history and is archived when the new client reaches parity (01, note on Q-SUR1). The client stays on Wails v2 (2.10.x) for the first release; v3 is revisited after it has a stable release (Q-SUR3).

## User data to migrate on first start

squatClient stores everything in the OS user-config directory under `SquatClient/`, and game passwords in the keychain under the service `com.itsnotyoutoday.squatclient`. The new client imports once, never deletes the old data, and records that it did.

| Data | Where today | In WaypointMU |
|---|---|---|
| worlds.json | SquatClient/worlds.json | Read in place by world.Book on first start, then saved as WaypointMU/worlds.json; also exportable as a TF world file |
| settings.json | SquatClient/settings.json | Mapped key by key to the new Preferences; retired keys (useShipTheme, tfHideQueries, TF-bridge squatter fields) dropped; truecolor to colorDepth, cmcpCalm to motion |
| squatters.json | SquatClient/squatters.json | Paired devices; TinyFugue-bridge entries dropped with a notice |
| window.json, files.json | SquatClient/ | Window geometry and recent files, copied as is |
| Game passwords | Keychain service com.itsnotyoutoday.squatclient, keyed by world id | Copied to the new service on first start; old entries kept until the user removes squatClient |
| Layouts and themes folders | SquatClient/ user folders | Copied; TSX layouts keep rendering as React and are compiled to the widget tree where possible, never deleted (Q-SUR2) |
| TF scripts, Lua plugins | Installed stdlib and user plugins | stdlib reinstalled under the new name; user edits preserved; Lua plugins keep working through a `squat` alias for one release, with a deprecation notice (N3) |
| Object editor drafts | squatClient editor store | Imported into the object-editor extension's store on first open |
| Command history | Per-world history logs | Copied; becomes the engine's per-world history |
| Diagnostics logs | dlog segments | Not migrated (current and previous session only) |

## Risks

- **Two clients at once.** squatClient needs fixes while the new client is built; keep its scope to bug fixes from step 1.
- **CMCP comparison gap.** The WaypointMU Client gets 0.2 only through cmcp-0.2, so it shows 0.2 screens once the extension passes the CMCP 2 live tests; until then squatClient (bug fixes only) and gtf's native 0.2 remain the comparison clients.
- **Object editor parity.** The editor is the feature builders use most; the extension must pass the 888-line live-game test before the React editor and the Go mushobj code are deleted.
- **Keychain migration.** Linux Secret Service may be absent or locked; the copy must retry and never lose a password.
- **Losing user layouts.** Some TSX layouts will not translate to the widget tree; they keep rendering as React with the compile error shown, never deleted (Q-SUR2).
- **Test suite churn.** About a third of the frontend tests go through api/wails or CMCP 2 and must be rewritten alongside their code.
- **Licence carry-over.** Copied code is GPL-3.0-or-later; the new client inherits it.

## Decisions applied

- **Repository (Q-SUR1):** the WaypointMU Client is a new repository, `waypointmu-client`; squatClient keeps its history and is archived at parity (owner's choice, 2026-12-02, recorded in 01).
- **User TSX layouts (Q-SUR2):** keep rendering as React (`only: gui`) and compile to the widget tree where possible; never delete a layout that fails to compile, show its error.
- **Wails (Q-SUR3):** stay on Wails v2 (2.10.x) for the first release; revisit v3 after it has a stable release.
- **Licence (Q-SUR4):** GPL-3.0-or-later, continuing today's repos.
- **CMCP 0.2 renderer (Q-SUR5, superseded by R4):** not carried over. The WaypointMU Client gets CMCP 0.2 only through the built-in `cmcp-0.2` extension, the client's first QuickJS module (`ext/cmcp-0.2/`, TypeScript, esbuild, `go:embed`), which turns 0.2 JSON into widget-tree elements with `wpmu.ui` and `wpmu.ui.bind`. Only wpmu keeps a native 0.2 client, until the extension passes the same tests (C19).
- **Lua and layout namespace (Q-SUR6, N3):** `wpmu`, with a `squat` alias for one release and a deprecation notice.
- **Diagnostics format (R2c):** zstd segments and a `.tar.zst` export.
- **Object editor (11):** moves into the object-editor QuickJS extension on the workspace API; the React editor and Go mushobj code are the reference until parity.
