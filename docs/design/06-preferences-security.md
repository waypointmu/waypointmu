# WaypointMU preferences and security

Status: approved 2026-12-02

## One place for every setting, one route for every package

The WaypointMU Client, which replaces squatClient, has a Preferences window with 13 tabs, a search box and a scope switch that shows per-world overrides. wpmu (today's gtf) keeps TinyFugue's model: everything is set in `~/.tfrc` or `~/.wpmurc` with `/set`, and the same names apply. Code a game sends runs only in that world's sandbox. What may reach past it is decided by the rows below.

| Content | Sent by | Runs code | Default |
|---|---|---|---|
| CMCP 0.2 interface packs | the game | no, data (interpreted by the built-in `cmcp-0.2` extension) | **Always**, as cmcp spec 8.8 today |
| CMCP 0.3 JS packages | the game | yes, sandboxed | **On, silent**, like a website's scripts |
| Mudlet package pushed (Client.GUI) | the game | yes, Lua | **Never** (Automatic / Ask / Never) |
| Game media (Client.Media) | the game | no | **On**, own media folder |
| Mudlet or JS package the player installs | the player | yes, sandboxed | **Install = consent**; extra permissions ask |
| Client extensions | the player | yes, privileged | **Manifest approved** at install and on every new permission |

## A Preferences window organised like a browser's settings

squatClient's dialog today has six tabs (Appearance, Display & input, History & scripts, Squatters, Game consoles, Sound) and mixes concerns: the screen reader switch sits beside the scrollback size, and the pack-consent choice is under Game consoles. Mudlet splits by area (General, Input line, Main display, Editor, Connection, Accessibility, Special options...). The new window takes Mudlet's split by area and a browser's search and site settings.

Rules:
- **Sidebar of 13 tabs in four groups**: Basics (General, Appearance, Display, Input & editor), Play (Connection, Game interfaces, Sound & media), Code (Scripting, Packages, Extensions), Safety (Security, Accessibility, Advanced). Each tab holds titled sections of rows; one row is one setting with its label, a one-line explanation and its control.
- **Search** filters rows across all tabs by label, explanation and setting key; matching tabs stay in the sidebar with a count.
- **Scope switch** at the top: *All worlds* or *This world: name*. In world scope every overridable row shows the effective value, an **Overridden** tag when the world differs, and Reset to global. Rows that cannot vary per world are dimmed with the reason.
- **Changes apply at once**, as today; no Save button. Undo appears for 10 seconds after a change.
- **Deep links**: every tab and row has an id (`prefs://security/mudlet-push`), used by notices ("enable it in Security") and by `/prefs security`.
- **Connection details stay in the world editor** (host, port, TLS, login). Preferences never edits them; world scope links to it.

Mock-up (Security tab, world scope, one row overriding the global value):

```
Preferences   [Search settings]                     [All worlds | This world: Nexus]
 Basics          | Code the game sends
   General       |   Mudlet packages the game offers [Overridden]  Global: Never   [Ask v]
   Appearance    |   Game JavaScript packages  (CMCP 0.3, sandboxed)               [On v]
   Display       |   Game media                                                      [On v]
   Input&editor  |   Allow plain http downloads (https only when off)               [Off v]
 Play            | Granted to packages in this world
   Connection    |   nexus-ui 2.1.0   net: maps.nexus.example, notify             [Manage]
   Game interf.  |   Stop every script in this world (until reconnect)              [Stop]
   Sound & media |
 Code            |
   Scripting / Packages / Extensions
 Safety          |
 > Security / Accessibility / Advanced
```

## Every setting has exactly one place

Every field of squatClient's `config.Settings` today (`internal/config/types.go`) is placed below by its key, as a WaypointMU Client preference. **new** marks settings the overhaul adds; **retired** marks ones that go. Defaults are today's unless stated.

| Tab | Section | Settings (key: default) | Per world |
|---|---|---|---|
| General | Notifications | `notifications`: off; `iconBadge`: on; `taskbarFlash`: on | no |
| General | Start-up | **new** reopen last worlds: on; **new** check for updates: on | no |
| General | Diagnostics | diagnostics mode (today a build flag, shown read-only); **new** open diagnostics folder | no |
| Appearance | Theme and text | `theme`: dark; `fontFamily`; `fontSize`: 14; `boldAsBright`: off; `timestamps`: off; `linkify`: on | no |
| Appearance | Layout | `layout` default layout: classic; `themesDir` | `layout` yes |
| Display | Output | `scrollbackLines`: 20000; `pauseOnScroll`: on | no |
| Display | Colour | **new** `colorDepth`: auto (replaces `truecolor`; choices auto, 24-bit, 256, 16, mono; same values as wpmu's `color_depth`); minimum contrast moves to Accessibility | no |
| Display | Terminal heads | **new** read-only: for a session held by a wpmu, the detected depth, mouse, images and probe state of each terminal head (wpmu's `mouse`, `images`, `links`, `term_probe`, `theme` have no GUI setting: the GUI always has a mouse, native images and links, and its light or dark look is the Appearance theme) | no |
| Input & editor | Command line | `inputHeight`: 0 (auto); `localEcho` shown as "Show what I type", drives `%kecho`: off; `historyMax`: 20000 | `localEcho` yes |
| Input & editor | Editor mode | `editorHeight`: 240; `softcodeJoin`: on; `stripBlankLines`: on; `sendLineDelayMs`: 0; `warnUnbalanced`: on | no |
| Input & editor | Keys | **new** key bindings table (TF `/bind` and Mudlet keys listed together, read from the engine) | no |
| Connection | Defaults for new worlds | `defaultEncoding`: utf-8; **new** TLS verification default: strict; **new** reconnect after a drop: off | world editor |
| Connection | Protocols | **new** MXP: auto; Pueblo: auto (10) | yes |
| Connection | Squatters | `autoReconnectSquatters`: on; `relayCompression`: off (offer link compression, wire feature `zlink`); `showGagged`: off (lines a squatter's /gag hid); `tfHideQueries` **retired** with tf-squatterd (wpmu ships squatcap.tf, as gtf does today) | no |
| Game interfaces | CMCP | `cmcp` advertise CMCP: on; `cmcpPackConsent` interface packs: always; `cmcpRoomScreens`: off; `cmcpStartCollapsed`: off; `cmcpPortDefault` text view size: balanced; `cmcpTextLayout`: auto. (The `cmcp-0.2` extension is listed under Extensions and can be switched off per world) | `cmcp` version yes |
| Game interfaces | Console look | `consoleThemeMode`: ship; `consoleTheme`: tng; `useShipTheme` **retired**, same meaning as consoleThemeMode=ship | no |
| Game interfaces | Alerts | `cmcpAlertRecolour`, `cmcpAlertPulse`, `cmcpAlertAmbient`, `cmcpHitShake`: theme decides. Motion settings from Accessibility override them | no |
| Sound & media | Volume | `soundVolume`: 70; `soundMuted`: off; `soundCategoryVolumes` | muted yes |
| Sound & media | Sources | `soundEra`: the game's; `soundFolder`; game media accept lives in Security | no |
| Scripting | Files | `scriptsDir`; `libDirs` | no |
| Scripting | Languages | **new** TF: on; Lua: on; JavaScript: on (a language that is off loads nothing and its packages are listed as disabled) | yes |
| Scripting | Errors | **new** show script errors: in the output (default) or in the log only | no |
| Scripting | Addon commands | **new** who may add commands to the toolbar, menu and command palette, each allow / ask / deny: your own scripts (`commands_user`, allow), packages and extensions you installed (`commands_installed`, ask), packages a world or game delivered, CMCP ones included (`commands_world`, ask); beside the script limits | yes |
| Packages | Installed | **new** list per world: name, kind (Mudlet, JS, CMCP pack), version, hash, signer, source, Disable, Remove, Roll back, Pin | yes |
| Packages | Available, Updates, Sources | **new** the registry (11): search, recommended for this game, update badge; sources: WaypointMU registry (on), Mudlet package repository (later, behind a setting, off by default), developer folders; install from file (first release) | no |
| Extensions | Installed | **new** list (built-ins `cmcp-0.2` and `object-editor` included), enable/disable, permissions, developer mode (load from a folder, reload on change); extensions ship as `.wpk` (tar + zstd) | enable per world |
| Security | Code the game sends | **new** Mudlet packages: never; JS packages: on; packages may send raw commands: on (off = catalogue verbs only); game media: on; plain http: off; max Mudlet package size: 20 MB | yes |
| Security | Links | **new** confirm before opening URLs: on (remembered per host); pictures the game names (Pueblo and MXP): auto, https or off, per world too (https; plain http only from the game's own host; see 10); MXP sounds: on | yes |
| Security | Granted permissions | **new** site-settings table: world, package or extension, permission, since, Revoke | yes |
| Security | Signatures and keys | **new** pinned hashes and keys per game origin (host:port) and package, shown under every world using that origin; official keys; registry key; Forget key | yes |
| Security | Disabled packages | **new** packages switched off after repeated limit breaches, with Re-enable | yes |
| Accessibility | Screen reader | `screenReader`: auto (the manual setting plus OS hints); **new** announce incoming lines: new since last input | no |
| Accessibility | Motion and contrast | **new** `motion`: full (replaces `cmcpCalm`; full, calm, none); `minContrast`: off; **new** focus ring: always | no |
| Advanced | Development | per-world `devHttp` (loopback http for a local game) shown here with a warning | yes |
| Advanced | Script limits | **new** every limit in "Limits that stop a runaway package": global values, and a per-world override where an empty field inherits the global value (stored as `core.ScriptLimits` JSON under the setting names below) | yes |

World fields that are connection details (name, group, host, port, tls, tlsVerify, encoding, via, notes, login, autoConnect, macrosFile, gameType) stay in the world editor. Squatter records lose `kind=tf-squatterd`, `automation` and `flavor` when tf-squatterd retires; every squatter is a wpmu.

## Per-world overrides are visible, and reset in one click

A world override is stored with the world, not in global settings, so it travels with exports. The effective value is: world override if set, else the global value, else the default. The engine resolves it once per change and pushes it to the session; scripts read the effective value.

Overridable today: `layout`, `localEcho`, `soundMuted`, `cmcp` version, `devHttp`. Added: the four Security choices, the three language switches, script limits, extension enablement.

```json
// worlds.json, one world (new keys under "overrides")
{"id":"w7","name":"Nexus","host":"nexus.example","port":4201,"tls":true,
 "overrides":{"localEcho":"on","mudletPush":"ask","jsPackages":"on",
              "httpDownloads":"off","lua":"on"}}
```

Today's top-level `localEcho`, `soundMuted`, `layout`, `cmcp` and `devHttp` move under `overrides` on first load; old builds ignore the new key.

## Where the files are: one folder, ~/.wpmu, for both clients

wpmu and the WaypointMU Client share one folder, `~/.wpmu`, the way two programs of one vendor share a folder with differently named config files (owner's decision, 2026-12-02). What both use is shared; each client's own settings have their own file. The table names the macOS and Linux places; "Per system" below gives Windows'.

| Path | Used by | What it is |
|---|---|---|
| `~/.wpmu/libs/`, `~/.wpmu/libs.lock` | both | the downloaded script libraries (tf-lib, cairn-tf, help, mudlet-lua), signed releases checked against the registry |
| `~/.wpmu/state.json` | both | **the ledger**: each library's decision (installed, declined, ask), update preference, last check and last offer (section `shared`), and what one client remembers (sections `tui`, `gui`); read into `%wpstate_*` variables at start, written only by Go (`/lib`, `/wpstate`) under a lock (08, "Startup: TF is the boot layer"). Replaces `libs.declined`, `libs.upgrade-declined` and wpmu's `update-state.json`, migrated once |
| `~/.wpmu/cache/` | both | download, fetch and compiled-script caches |
| `~/.wpmu/diagnostics/` | both | the diagnostics log: `gui-YYYYMMDD.log`, `tui-YYYYMMDD.log`, redacted, kept 14 days and under 50 MB; `/set diaglog`, `/diaglog` (20-bug-reports.md) |
| `~/.wpmu/cmcp/` | both | CMCP definitions and packs kept per game |
| `~/.wpmu/lua/`, `~/.wpmu/js/` | both | the person's Lua and JavaScript scripts (`/loadlua`, `/loadjs`) |
| `~/.wpmu/worlds.tf` | both | **the world list**, in TinyFugue's `/saveworld` format (below) |
| `~/.wpmurc` | both | the shared WaypointMU startup file (TF commands) |
| `~/.tfrc` | wpmu only | TinyFugue's startup file, read by wpmu before `~/.wpmurc`; the GUI never reads it |
| `~/.wpmu/worldsets.tf` | wpmu only | `/worldset` per-world values |
| `~/.wpmu/grants.tf` | wpmu only | wpmu's remembered permission grants |
| `~/.wpmu/client.json` | GUI only | the WaypointMU Client's settings: window, panes, theme, input and screen heights, every Preferences tab, squatters, and the client's own fields of each world (group, notes, login template, layout, overrides), keyed by the world's TF name |
| `~/.wpmu/clientrc` | GUI only | the GUI's own startup file, read after `~/.wpmurc`; created on the first start as a commented template |
| `~/.wpmu/client-history/` | GUI only | each world's command history (`<key>.ndjson`) |
| `~/.wpmu/client-grants.json` | GUI only | the GUI's remembered permission grants |
| OS keychain | GUI | world passwords (service `com.itsnotyoutoday.waypointmu`); never in any of these files |

**Per system.** waypointmu `paths` (DataDir, RCFiles, Starter) is the one place both clients take these from:

| | macOS and Linux | Windows |
|---|---|---|
| Data folder (libs, libs.lock, cache, cmcp, scripts, worlds.tf, client.json) | `~/.wpmu` | `%APPDATA%\WaypointMU` |
| wpmu (tui) startup files, in order | `~/.tfrc` (or `~/tfrc`), then `~/.wpmurc` | `%USERPROFILE%\.tfrc` (or `tfrc`), then `%APPDATA%\WaypointMU\wpmurc.tf` |
| WaypointMU Client (gui) startup files, in order | `~/.wpmurc`, then `~/.wpmu/clientrc` | `%APPDATA%\WaypointMU\wpmurc.tf`, then `%APPDATA%\WaypointMU\clientrc.tf` |
| Override of the data folder | `$WPMU_HOME` | `%WPMU_HOME%` |

On Windows the startup files carry `.tf` so they open in an editor. In every case `wpmu_front` is set, and cairn-tf's entry point (`stdlib.wpmu-tui.tf` or `stdlib.wpmu-gui.tf`) runs and loads tf-lib before any startup file (08, "Startup: TF is the boot layer"); `--safe` skips all of them; the GUI never reads TinyFugue's own `.tfrc` (a person who wants it puts `/load ~/.tfrc` in clientrc). A missing shared startup file, and the GUI's clientrc, are created on first run as commented starters (`paths.Starter`): a `wpmu_front` example for gui and tui, a startup banner, a `/load` and a sample `/addworld`, all commented out. Library checks belong to cairn-tf (TF), world loading and defaults to the clients; the starter is examples only.

**Startup files.** wpmu reads TinyFugue's file, then the shared WaypointMU file (above). The WaypointMU Client reads the shared file, then its clientrc, and never TinyFugue's. Both clients set the read-only TF variable `wpmu_front` before any startup file loads: `tui` in wpmu, `gui` in the WaypointMU Client (waypointmu `lang/tf.SetFront`; a `/set` or `/unset` is undone with a warning). Lua and JavaScript see the same value as `wpmu.front`. Stock TinyFugue leaves it unset, so a block in the shared file guarded by `/if (wpmu_front =~ "gui") ... /endif` runs only in the GUI and is skipped by TinyFugue.

**A program's own startup file (the phone apps).** `engine.Options.SystemLoader` is a startup file that comes with the program (`etc/wpmu/mobile.rc` in the app's system tree, `bridge.Options.SystemTree`). It runs before the player's files in every start mode, a safe one too, and is read-only to scripts. While it runs, `/wpmu_jail <command> [why]` replaces a builtin with a refusal that nothing typed or scripted can undo. `Options.LogDir` puts a bare `/log` name there. On a phone `wpmu_front` is `mobile`; `wpmu.front` in Lua and JavaScript stays `gui`, which to packages means the front draws.

**The world list is TinyFugue.** `~/.wpmu/worlds.tf` holds one `/test addworld(...)` line per world, exactly what `/saveworld` writes, so wpmu loads and saves it with its own interpreter and a person edits it as any TF world file. It carries what TinyFugue knows of a world (name, type, host, port, character, TLS). A world added in either client shows up in the other: the GUI reads the file again when it changes. TF format was chosen over JSON because wpmu, the TinyFugue-compatible client, then needs no second world store and `/saveworld` keeps working; the GUI's richer fields go to `client.json` keyed by the TF world name, so a `/saveworld` from wpmu loses none of them. The GUI never writes a password into `worlds.tf` (its passwords are in the keychain); a password wpmu put there is kept when the GUI rewrites the file, and used when the GUI connects that world. A world's TF name is its display name with blanks and characters TF macros cannot quote replaced by `_`.

**Migration.** On its first start with no `client.json`, the WaypointMU Client reads its earlier folder (`<OS config dir>/WaypointMU`), or else squatClient's (`<OS config dir>/SquatClient`), once, never changing either: settings, window, squatters and worlds go into `client.json` and `worlds.tf`, and each world's history into `client-history/`.

## wpmu: the rc file is the preferences window

wpmu (today's gtf) reads `~/.tfrc`, then `~/.wpmurc` (for lines a real TinyFugue would reject; `~/.wpmurc` is also read by the WaypointMU Client, so a GUI-only or wpmu-only block is guarded with `wpmu_front`, see "Where the files are"). If `~/.wpmurc` is missing and `~/.gtfrc` exists, wpmu reads `~/.gtfrc` instead and prints one notice suggesting the rename. On first start, if `~/.wpmu/` is missing and `~/.gtf/` exists, it is copied (never moved).

Every setting is a TF variable set with `/set` or a command. Real TinyFugue names are used where TF has the concept; gtf's existing `cmcp_*` and `squatter_*` names stay in wpmu; new names follow the same lowercase, underscore style with one prefix per area.

**Per-world values.** TF world records have fixed fields, so per-world values use a wpmu command, `/worldset <world> <var>=<value>`, written to `~/.wpmu/worldsets.tf`. TF world files stay pure TF and load in real TinyFugue unchanged. `/worldset <world>` lists a world's overrides; `/worldset -r <world> <var>` removes one.

| Setting | wpmu name | Default | Origin |
|---|---|---|---|
| Show what I type | `kecho` | off | TinyFugue |
| Echo macro output / quoted lines | `mecho`, `qecho` | off | TinyFugue |
| Server echo negotiation | `/localecho on\|off` | (command) | TinyFugue |
| Wrap width | `wrapsize` | TF's | TinyFugue |
| Split screen, input size, clock | `visual`, `isize`, `clock` | TF's | TinyFugue |
| Key bindings | `/bind`, `/dokey` | TF's | TinyFugue |
| Colour depth | `color_depth` | auto (detected: environment, then probe); also mono, 16, 256, 24 (`true` accepted for 24) | new |
| Mouse | `mouse` | auto (on, except under GNU screen, in screen reader mode or without a TTY); on; off | new |
| Images | `images` | auto (best detected: kitty, iterm, sixel, else halfblock); kitty; iterm; sixel; halfblock; off | new |
| Links (OSC 8) | `links` | auto (known terminals); on; off | new |
| Ask the terminal | `term_probe` | on (one query batch at start and on focus-in or resize; off = environment only) | new |
| Light or dark | `theme` | auto (from the terminal's background colour); dark; light | new |
| Glyph set | `glyphs` | auto (sextants and octants only on kitty, WezTerm, foot); on; off | new |
| Scrollback lines | `scrollback` | 20000 | new |
| CMCP on/off and version | `cmcp` | 2 | gtf |
| Interface packs consent | `cmcp_pack_consent` | always | gtf |
| Console theme and mode | `cmcp_theme`, `cmcp_theme_mode`, `cmcp_ship_theme` | tng, ship | gtf |
| Alerts and shake | `cmcp_alert_recolour`, `cmcp_alert_pulse`, `cmcp_alert_ambient`, `cmcp_hit_shake` | theme | gtf |
| Room screens, start collapsed | `cmcp_room_screens`, `cmcp_start_collapsed` | off | gtf |
| Text width beside screens | `cmcp_text_width`, `cmcp_layout` | gtf's | gtf |
| Sound folder and era | `cmcp_sounds_dir`, `cmcp_era` | none, game's | gtf |
| Local http for a dev game | `cmcp_dev_loopback_http` | off | gtf |
| Squatter | `squatter`, `squatter_port`, `squatter_bind`, `squatter_naws`, `squatter_scrollback`, `squatter_max_clients`... (the "squatter" name is kept everywhere) | off | gtf |
| Exclusive lock idle timeout | `head_lock_idle` | 10 (minutes) | new |
| Languages | `lua`, `js` | on | new |
| Mudlet packages the game offers | `mudlet_push` | never (auto, ask, never) | new |
| Game JS packages | `js_packages` | on | new |
| Game media | `game_media` | on | new |
| Plain http downloads | `pkg_http` | off | new |
| Packages may send raw commands | `pkg_raw_send` | on (off = catalogue verbs only) | new |
| Max Mudlet package size | `pkg_max_size` | 20M (JS packages and extensions: 4 MiB compressed, 16 MiB unpacked) | new |
| Package sources and updates | `pkg_sources`, `pkg_autoupdate` | wpmu; ask | new |
| Script limits | `script_soft_deadline`, `script_deadline`, `script_alias_deadline`, `script_load_deadline`, `script_memory`, `script_memory_ext`, `lua_max_instructions`, `script_send_rate`, `script_breach_max`, `script_breach_window`, `script_max_waits`, `script_max_waits_package`, `script_max_wait_time` | 100ms, 1000 ms, 5s, 5s, 64M, 128M, 50000000, 50, 3, 60s, 256, 64, 1h (sizes take K/M/G; a plain duration number is milliseconds; values below the minimums are refused with a % message) | new |
| Motion | `motion` (`cmcp_motion` stays as an alias) | full | new |
| Screen reader | `screenreader` | off | new |
| Packages | `/pkg search\|info\|install\|update\|remove\|list\|pin\|rollback\|disable [-w world]` | (commands) | new |
| Libraries | `/lib list\|offer\|install\|check\|update\|decide\|autoupdate`; `wpstate_lib_<id>_decision`, `wpstate_lib_<id>_autoupdate`, `wpstate_libdefaults_autoupdate` (recorded in the ledger; a `/set` holds for the session) | ask | new |
| Extensions | `/ext load\|list\|enable\|disable`, `ext_dir` | ~/.wpmu/extensions | new |
| Grants | `/grants [-w world]`, `/grant`, `/revoke` | (commands) | new |
| Stop scripts | `/scripts off\|on [-w world]` | on | new |

Ask prompts in wpmu appear as a TF prompt line in the world's output ("% nexus-ui wants net:maps.nexus.example. y = once, a = always, n = no"); the answer is one key. Remembered answers are written by wpmu to `~/.wpmu/grants.tf` as `/grant` lines, which the user can read and edit.

## Security: a package gets its own world's sandbox, and asks for anything more

**What every package gets without asking**
- Its world's session: send, echo, triggers, aliases, timers, keys, prompts.
- Its world's GMCP state and events, and `sendGMCP`.
- Widgets inside its world's screen area.
- A private folder (vfs) and its own store database, both under the world.
- Media and downloads from its own origin: the host that delivered it.
- Display capabilities (`wpmu.display()`).

**What no package ever gets**
- Another world's session, variables or files.
- Running programs (Mudlet's `os.execute`, `io.popen` return an error and log once).
- Files outside its folder, except through an explicit `fs:` grant.
- The player's credentials or the world editor's login fields.
- Client chrome outside its world (menus, other tabs) unless it is an extension.

**One route through the checks:** arrives (game announces or player installs) -> checked (https, size cap, hash, schema) -> consent (per kind: default, Ask, or Never) -> pinned (hash and key recorded per game origin host:port) -> runs (world sandbox, limits) -> asks (a permission beyond the sandbox, at first use).

## Permissions: named, scoped, remembered, revocable

The capability strings are defined in 03 (`perm`). The ones a person sees in prompts:

| Permission | Grants | Packages | Extensions |
|---|---|---|---|
| `net:<host>` | http(s) and websocket to that host | ask | manifest |
| `fs:read:<dir>` | read a folder the player picks | ask | manifest |
| `fs:write:<dir>` | write a folder the player picks | ask | manifest |
| `notify` | desktop notifications | ask | manifest |
| `media` | play sound | implicit in its world | manifest |
| `clipboard:write` | put text on the clipboard | ask | manifest |
| `session:capture` | quiet reads on the session it was opened on | implicit in its world | manifest, granted per world |
| `session:send` | send commands to the session it was opened on, after a user action | implicit in its world | manifest, granted per world |
| `gmcp:<package>`, `gmcp:supports` | read/send a GMCP package; add to Core.Supports | implicit in its world | manifest, granted per world |
| `ui:workspace` | open its own full-screen workspaces | ask | manifest |
| `store` | its own store and KV | implicit | manifest |
| `worlds:all` | see and act in every world | never | manifest |
| `ui:client` | menus, toolbars, panes outside a world | never | manifest |
| `process` | run a program | never | manifest, asked again at each install |

**How a grant is asked.** At first use, not at install, for packages: the call waits (async in JS, a coroutine yield in Lua) while the client shows one prompt naming the world, package, signer or "unsigned", and the permission. Choices: Allow once, Always allow in this world, Deny. Deny is remembered for the session only, so the package cannot nag; the next session asks again once. Extensions declare permissions in the manifest and the player approves them all at install; a new permission in an update blocks the update until approved. Session-scoped extension permissions are granted per world: opening an extension on another world asks once for that world.

**Key and revocation.** A grant is keyed by world, package id and the package's signer key, or its hash when unsigned. A new signer or a new hash of an unsigned package drops its grants. Revoke from the Security tab or `/revoke`; the running package sees the next call fail with a permission error.

**Manifest (packages and extensions)**

```
{
  "id": "nexus-ui",
  "version": "2.1.0",
  "kind": "world-package",        // or "extension"
  "language": "js",               // js | lua | tf
  "entry": "main.js",
  "publisher": {"name": "Nexus staff",
                "key": "ed25519:4Qm...b8"},
  "permissions": ["net:maps.nexus.example", "notify"],
  "needs": {"engine": "^0.1.0", "features": ["widget.gauge", "widget.map"]},
  "display": {"frontends": ["gui", "tui"]}
}
```

Packages and extensions we define ship as `.wpk`: a tar archive compressed with zstd, `manifest.json` first. Mudlet's `.mpackage` (zip) and `.xml` are read as they are. Mudlet packages carry no manifest; the importer synthesises one (id from the package name, language lua, no permissions) and their permission needs are asked at first use.

**Where grants are stored**

```
// WaypointMU Client: ~/.wpmu/client-grants.json
{"version":1,"grants":[
 {"world":"w7","subject":"nexus-ui",
  "key":"ed25519:4Qm...b8","perm":"net:maps.nexus.example",
  "since":"2026-12-02"}]}

; wpmu: ~/.wpmu/grants.tf  (written by wpmu, editable)
/grant -w nexus nexus-ui ed25519:4Qm...b8 net:maps.nexus.example
```

Both carry the same fields, so a squatter session sees the grants of the wpmu that runs the scripts. Grants belong to the machine that runs the code: a WaypointMU Client attached to a headless wpmu shows and edits wpmu's grants, it does not use its own.

## Packages the game signed (GMCP+ offers)

"Install this game's signed packages automatically" (`gameSignedInstall`, per world override, **default on**). A package installs and updates with no question when it:

- is signed, and approved by the current, unrevoked certificate of the game's host:port (verified on this computer, never merely claimed; through a relay the address is the one the relay recorded and connected to, and with none recorded nothing is approved);
- stays inside the sandbox (every permission it declares there is allowed);
- takes over nothing from someone else, and is signed by the same publisher key as the installed one, or by one a certificate or handover covers.

A package the player removed, switched off or declined is left alone, with no question. A package that cannot be installed is said and left out; the others install. Running outside the sandbox, replacing someone else's package, a changed signer key, and anything the game's certificate does not approve are asked about, and the question says why. Hashes, sizes, revocations and certificate validity are checked as for any install.

## Pushed Mudlet packages: Automatic, Ask or Never, default Never

Mudlet accepts a game's `Client.GUI` by default (`Host.h:1353`) with no prompt, no hash and http allowed, and names the saved file from the URL. We parse every form Mudlet does and add the checks it lacks. The setting has three values, like a browser's site permission.

| Value | What happens when a game sends Client.GUI |
|---|---|
| Never (default) | Dropped, as Mudlet does with its setting off. The JSON still reaches the Lua `gmcp` table. One notice per world: "This game offers a Mudlet interface. Security settings." |
| Ask | One prompt per new package or version: URL, size, SHA-256, version, signer or "unsigned". Allow installs; Deny is remembered for that version. |
| Automatic | Installs without asking, still under every check below. A changed signer switches that package back to Ask once. |

Checks on every value:

| Mudlet | Ours |
|---|---|
| GMCP JSON, raw `version\nurl`, ATCP | all three parsed; `baseui:false` honoured and `sysServerGuiInstalled` raised with no name |
| http or https | https only unless the world allows http; no `file:` or other schemes; at most 5 redirects |
| no size limit | 20 MB per package (setting), 200 MB per world cache |
| file named from the URL | stored as `<world>/packages/<sha256>.mpackage`; package name derived as Mudlet does, then limited to `[A-Za-z0-9_-]` |
| one server package per profile | version kept per world and package name; same version on reconnect does nothing |
| upgrade: uninstall, install | same order, previous copy kept and restored if the new one fails to load |
| full Lua access | the world's Lua sandbox |
| not in `Core.Supports.Set` | same list as Mudlet; `Client.Media 2` only when game media is on |
| preinstalled loaders per game host | none; a per-game "recommended packages" list the player installs |

CMCP 0.3 JS packages differ: no prompt, because they cannot leave the sandbox; hash pinned per game origin (host:port), package id and version on first run; a changed hash for the same version is refused; a new version replaces the old. Game media keeps every Mudlet field, cached in the world's media folder, with `..` and absolute names refused. `Client.Map` downloads only when the player asks.

## Addon commands: who may add toolbar and palette commands

A package can put named commands on the client's toolbar, menu and command palette (Mudlet 5.x's
`addCommand` family; the same for JS and TF; 16-standard-library.md, 4.8). They are useful, and they
are also screen space and keyboard shortcuts a package takes from the user, so adding one is a
permission, `ui:commands`, decided **per scope**:

| Scope | Setting | Default | Meaning |
|---|---|---|---|
| Your own scripts | `commands_user` | allow | `/lua`, the world's script folder, your own TF and JS |
| Installed packages and extensions | `commands_installed` | ask | asked once, at install or at the first `addCommand`; the answer is remembered as other grants are |
| World and game packages | `commands_world` | ask | packages a world or game delivered (Client.GUI, CMCP), asked once per package and signer |

Each is `allow`, `ask` or `deny`. A `deny` always wins, whatever was granted before. While the user
has not answered an ask, the command exists but is hidden; denied, it is removed and the script is
told why in the log. Where the settings live: **Preferences > Scripting > Addon commands** in the
GUI, beside the script limits; in wpmu, `/set commands_installed=ask` for every world and
`/worldset <world> commands_world=deny` for one (a world's own value wins, as with every per-world
setting). Every command shows its owning package; the user can remove any command (the GUI's
right-click on a toolbar button, `/command remove <id>` in wpmu), and a package's commands go when
it is disabled or uninstalled. Shortcuts: a command cannot take a shortcut another command holds.

## Limits that stop a runaway package without stopping the game

| Limit | Default (setting) | On breach |
|---|---|---|
| TF macros | no wall clock | only TF's own `max_iter` and `max_recur`, as in TinyFugue |
| Lua and JS handler call, soft | 100 ms (`script_soft_deadline`) | logged with the handler's name |
| Lua and JS handler call, hard | 1000 ms (`script_deadline`) | interrupted, error shown |
| Alias handler for typed input, hard | 5 s (`script_alias_deadline`) | interrupted, error shown |
| Package load, hard | 5 s (`script_load_deadline`) | load fails, previous version kept |
| Memory, world packages | 64M (`script_memory`) | JS: the world's QuickJS runtime limit, exact; the call fails, runtime kept. Lua: how much the process heap may grow during one call (gopher-lua cannot measure memory per Lua state, so this is a per-call ceiling, not a per-world total) |
| Memory, client extensions | 128M (`script_memory_ext`) | as above, for an extension's runtime |
| Lua instructions per call | 50,000,000 (`lua_max_instructions`) | the call stops |
| Commands sent per package | 50 a second (`script_send_rate`) | excess dropped, one notice; sent lines are echoed as package-sent |
| Repeated hard breaches | 3 (`script_breach_max`) within 60 s (`script_breach_window`) | that package is disabled (not the world), shown in Security with Re-enable |
| Mudlet package download | 20 MB | refused |
| CMCP 0.3 package or extension (`.wpk`) | 4 MiB compressed, 16 MiB unpacked | refused |
| World cache | 200 MB | oldest unused versions removed |

**Kill switch.** Per world: Security tab, the world tab's menu, or `/scripts off -w nexus`. It stops every Lua and JS runtime of that world and unloads its packages; TF macros the player wrote are not touched. Text play continues. It stays off until switched back on or the world reconnects. Global: `/scripts off` or the same menu item with no world. Safe mode (`wpmu --safe`, the Client's `--safe` or Help > Restart in Safe Mode, `WPMU_BOOTMODE=safe`) loads no libraries, packages, extensions or startup files for that run; `--no-stdlib`, `--no-rc`, `--no-ext` and `--stdlib=<path>` are the graded options (08, "Errors and safe mode").

Every limit is a setting: the WaypointMU Client stores the global values and a per-world override (Preferences > Advanced > Script limits; an empty field inherits); wpmu sets them with `/set` in its rc file. In code they are `core.ScriptLimits`: defaults, then the global settings, then the world's override (`Merge`), checked by `Validate`. Lua's per-call budgets (instruction count, wall clock, heap growth) are derived from them.

### Lua debug and reflection functions

**"Allow Lua debug and reflection functions"** (`lua_debug_reflection`, Preferences > Scripting,
default **off**; global, with a per-world override: `/set lua_debug_reflection=on`, `/worldset
<world> lua_debug_reflection=on`, the Client's per-world script limits). It is a field of
`core.ScriptLimits` (`LuaDebugReflection`, an on/off `core.Switch`), so scripts can never change
it (world.IsScriptLimit).

**The risk.** Every Mudlet package of a world runs in one shared Lua state (Mudlet's model). With
`debug.getupvalue` / `debug.setupvalue` a package reads and changes the variables another
package's functions captured (a stored password, an access token, a "this command is allowed"
flag); `debug.setlocal` changes a running caller's locals; `debug.getfenv` / `debug.setfenv`
reach and replace any function's environment past the sandboxed `getfenv` / `setfenv`;
`debug.setmetatable` changes the metatable of every string, number or function in the state. In
short, one package can rewrite another's behaviour and read its secrets. The sandbox itself (files,
no bytecode, no processes) still holds: these functions reach only the Lua state.

**What is gated** (lang/lua/mudlet reflect.go): `debug.getupvalue`, `setupvalue`, `setlocal`,
`getfenv`, `setfenv`, `setmetatable`; while off each raises an error naming the setting. Lua 5.1's
`debug.getregistry`, `sethook`, `gethook`, `upvalueid`, `upvaluejoin` do not exist in gopher-lua:
they raise the same error while off, and "not available in WaypointMU's Lua" while on. **Always
there**, because Mudlet's own library uses them: `debug.getinfo`, `debug.traceback`,
`debug.getlocal` (read only), `debug.getmetatable` (TableUtils reads raw metatables). Native Lua
(not Mudlet mode) has no `debug` library at all. Mudlet's spec harness runs with the setting on, as
Mudlet's test profile has these functions.

## Signatures: hashes pinned from day one, keys trusted on first use

CMCP 0.2 already defines the format (cmcp spec 8.8 and 10.1): `sig {alg:"ed25519", key, sig}`, the signature over the 32 raw bytes of the package's SHA-256. The same format signs every kind of package and extension, with three trust levels. (The registry, 11, uses the same `{alg, key, sig}` shape for detached signatures over the exact bytes of `manifest.json` and owner manifests.)

| Level | What it means | Applies |
|---|---|---|
| 1. Hash pin | identity is (id, version, sha256); the hash is pinned per (origin = game host:port, package id, version) at first install, like a web origin, so two world entries for one game agree about its code; grants stay per world; the same version with another hash is refused | everything, always |
| 2. Publisher key, trust on first use | the first key seen per (game host, package id), or per extension id, is recorded; later versions must carry the same key. For registry packages the key is the one the registry pins | signed packages and extensions |
| 3. Official keys | a short list shipped with the client, for our own packages, extensions and the registry; never prompts | first-party content |

On a mismatch:

| Kind | New key or hash for the same id |
|---|---|
| CMCP 0.2 pack | as spec 8.8: under always, applies with a notice line |
| CMCP 0.3 JS package | new version: applies with a notice line (the game is the trust root, as a website is). Same version, other hash: refused |
| Mudlet package | under Automatic, switches to Ask once; under Ask, prompts and says the key changed |
| Extension | update blocked until the player approves |

**Rotation:** an entry may carry `rotate {new_key, sig}`, the new key signed by the old one. The client switches the pin silently. A lost key means the next version prompts like a new key.

**Mudlet packages** carry no signature. A game may add `"sha256"` and `"sig"` fields to its `Client.GUI` JSON; Mudlet ignores unknown fields, so the same message works in both. Without them, only the hash pin applies and the Ask prompt says "unsigned".

**Revocation:** the official key list and a list of revoked keys ship with client updates; a revoked key's packages are disabled at load with a notice. Registry packages are also revoked through the registry (11).

## Accessibility settings

| Setting | Default | Effect |
|---|---|---|
| Screen reader mode | auto in the WaypointMU Client (manual setting plus OS hints); off in wpmu | output is a live region read line by line; widgets expose roles and names; decorative art and motion are skipped; wpmu prints widget changes as plain lines instead of redrawing |
| Announce incoming lines | new since last input | all, new since last input, none |
| Motion | full | full; calm (eased, 2.5x slower, today's `cmcpCalm`); none (no pulse, shake or animation). Screen reader mode implies none |
| Minimum contrast | off | off, 3:1, 4.5:1, 7:1: game colours are lightened or darkened to reach it against the background |
| Focus ring | always | always, keyboard only |
| Text size | 14 | the Appearance font size; widgets scale with it |

Rules for packages: scripts read these through `wpmu.display()` (`screenReader`, `motion`, `contrast`) and the `display` event. The renderer enforces them whatever a script asks: a package cannot force an animation under motion none or a colour below the contrast minimum. Every clickable widget needs a text label; the widget standard (04) rejects one without.

wpmu: `/set screenreader=on` turns off the status line clock and partial redraws, prints prompts on their own line, and renders gauges as "Hull 72 of 100".

## Migration from squatClient's settings file

| Today | Becomes |
|---|---|
| `truecolor: true \| false` | `colorDepth: auto` \| `256` |
| `cmcpCalm: true` | `motion: calm` |
| `useShipTheme` | removed; `consoleThemeMode` already carries it |
| `tfHideQueries`, squatter `kind`/`automation`/`flavor` | removed with tf-squatterd |
| world `localEcho`, `soundMuted`, `layout`, `cmcp`, `devHttp` | moved under the world's `overrides` |
| `screenReader`, `minContrast` | unchanged keys, shown in Accessibility |

The settings file keeps a `version`; the WaypointMU Client's `migrate()` (carried over from squatClient's internal/config) gains these steps and writes the new version. An old build reading a new file ignores unknown keys and falls back to defaults for removed ones.

## Decisions applied

Every open question is decided in 01-decisions.md and the text above follows it: packages ask at first use, extensions at install (Q-PRF1); a new signer on a CMCP 0.3 package applies with a notice line (Q-PRF2); wpmu reads `~/.tfrc` then `~/.wpmurc`, falls back to `~/.gtfrc` with a notice, and copies `~/.gtf/` (N2); "squatter" keeps its name and `squatter_*` settings (N1); limits as in the table, TF exempt from wall-clock limits, package disabled after 3 hard breaches in 60 s, all overridable per world (C7); install from file first, the mpkg index later behind a setting (Q-PRF5); minimum contrast off (Q-PRF6); hash pins per game origin (C11); size caps per kind (C24); screen reader auto in the GUI, off in wpmu (C23); `.wpk` archives (R2a); `head_lock_idle` (Q-FWD2); raw sends allowed, rate-limited, with a per-world switch (Q-C032). The session, gmcp, workspace and store permissions and the registry rows were added from 11.

Sources: squatClient internal/config/types.go and SettingsDialog.tsx (today's settings), gtf variable names in internal and docs, cmcp spec 8.8 and 10, Mudlet's profile preferences tabs (organisation only).
