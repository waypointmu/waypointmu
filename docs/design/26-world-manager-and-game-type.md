# 26. World manager parity and game-type detection

Status: implemented (waypointmu v0.0.70, wpmu v0.0.3-beta24, WaypointMU Client next build). The owner revises afterwards.

The WaypointMU Client's world manager had fallen behind squatClient's, and game-type detection had not been ported: the Game type menu was there, but no connection ever got a type, `setGameType` was not bound, so the Object Editor module never appeared and a world could not effectively be "CobraMUSH". This page records what squatClient had, what replaced it, and how detection works now in the engine, shared by both clients.

## 1. Gap table

Columns: squatClient (and squatClientDaemon), the WaypointMU Client before this change, after it, and wpmu.

### World fields and per-world options

| Feature | squatClient | Client before | Client now | wpmu |
|---|---|---|---|---|
| Name, host, port | yes, required, port 1..65535 | yes | yes, plus checks in the dialog: unique name (case-insensitive), not `default`, no blanks in host, no `telnet://`, port 1..65535 | `/addworld` (TF rules) |
| Group | yes ("My Worlds" default), datalist | yes | yes | no (TF has none); client.json only |
| Notes | single line | single line | multi-line text | `/worldset w notes="..."` (free-form) |
| Connect via (squatter) | Direct or a squatter | Direct or a paired wpmu | same, with a hint explaining relays | n/a (wpmu is the relay: `/attach`) |
| Layout | yes | yes | yes | `/layout` |
| Game type | Auto + 19 kinds + Something else; no detected value shown | menu present, never applied (no detection, `setGameType` not bound) | Auto-detect shows what was detected (source and confidence) for a connected world; 19 kinds + Something else; applied on the next connection and at once to a live one | `/worldset w game_type=...`, `/addworld ... game_type=...`, `/gametype` |
| Local echo | follow / on / off | same | same | `/kecho` (global) |
| CMCP version | default / 2 / 1 | same | same | `/worldset w enable_builtin_cmcp2=...` |
| Local development game (dev http) | checkbox | same | same | n/a |
| Encoding | UTF-8 / Latin-1 | same | same | `/addworld` charset (TF) |
| TLS | on/off, "do not verify" | on/off, verify / pin / insecure | same, plus the pinned certificate's fingerprint and "Forget pin" | `-x`, `/worldset w tls=verify|pin|insecure` |
| Auto-connect | yes | yes | yes | TF has none (`/connect` in the rc file) |
| Login template, character, password (keychain) | yes; `{name} {password} {world}` | yes | yes, plus "Remove password", a warning when the template uses `{name}`/`{password}` that are not set (no login is then sent) | TF login hooks by `-T` type |
| Login delay | in struct, not in UI | in struct, not in UI | in the dialog (ms) | n/a |
| Macros file | in struct, unused, not in UI | same | in the dialog (stored in worlds.tf as TF's file field; still not loaded automatically, as in TF) | TF `[file]` |
| Sound muted | tab menu only | tab menu only (`setWorldSoundMuted` unbound) | checkbox in the dialog | n/a |
| Emoji, typed emoticons | no | yes | yes | `/worldset w emoji=..., emojitype=...` |
| MXP, Pueblo | no | Preferences "This world" only | in the dialog (follow / auto / on / off) | `/set mxp`, `/set pueblo` |
| Lua / JavaScript switches | no | Preferences "This world" only | in the dialog | n/a |
| Lua mode | no | Preferences "This world" only | in the dialog: Automatic / Native / Mudlet | `/worldset w lua_mode=...` |
| Mudlet interfaces from the game | no | Preferences | in the dialog | `/worldset w mudlet_push=...` |
| New panels from the game | no | Preferences | in the dialog | `/worldset w ui_place=...` |
| Script limits | no | Preferences "This world" only | in the dialog (each limit, blank inherits; bad values refused with the parser's message) | `/worldset w script_*=...` |
| Packages | no | no | placeholder section, ready for per-world package activation (a separate design) | `/pkg` |

### World manager behaviour

| Feature | squatClient | Client before | Client now |
|---|---|---|---|
| Search (name, host, group) | yes | yes | yes, also notes and game type |
| Groups, default first, A-Z | yes | yes | yes |
| Drag a world to a group | yes | yes | yes |
| New group (dialog session only) | yes | yes | yes |
| Double-click connects | yes | yes | yes |
| Row shows host:port | yes | yes | yes, plus a game-type badge and TLS/relay marks |
| Delete | no confirmation | no confirmation | confirmation; refused for a connected world by the engine |
| Duplicate | no | no | yes ("Copy of X") |
| Unsaved-changes guard when switching worlds | no | no | yes (asks before dropping edits) |
| Import/export | no | no | not added: worlds.tf is the shared file (both clients, `/saveworld` format) |
| Seed worlds on first run | CMCPTest, Typhon Accords (CobraMUSH), M*U*S*H | none | none (intentionally: the owner's worlds are not shipped) |

### Intentionally dropped or replaced

* **Via a squatter** (squatterd, tf-squatterd, gtf) became **relays**: a WaypointMU Client attaches to a wpmu (`wpmu --headless`) as a head; the TinyFugue bridge and its TFWorldsDialog, control presets and automation hand-off are gone.
* **TinyFugue world mirroring** (squatClient wrote TF's records into a tf-squatterd) is replaced by one shared `worlds.tf` that both clients read and write in `/saveworld` format; what TF has no slot for stays in the client's `client.json` (GUI) or `worldsets.tf` (wpmu).
* **`@version` second probe** is not sent: one `think [version()]` answers for every MU* we know, and its answer is hidden by a marker, so no capture window is needed.
* **Strict probe on taking TinyFugue's keyboard** went with the TF bridge.

## 2. Game-type detection (engine `session.Detector`)

One loop-owned `Detector` per connection, fed by the client. Kinds, families and banner patterns are squatClient's (`pkg/engine/gametype.go`), in the same order: pennmush, cobramush, tinymux, tinymush, rhostmush, tinymuse, mush, circlemud, rom, smaug, diku, lpmud, lambdamoo, evennia, muck, coldmud, coffeemud, ironrealms, custom; `other` is a valid override with no family.

| Signal | Source | Confidence | Notes |
|---|---|---|---|
| World's setting (worlds.json `gameType`, `/worldset game_type`) | world | 1 | always wins |
| `/gametype`, `setGameType`, the tab's settings | user | 1 | this connection only; `auto` returns to detection |
| MSSP `CODEBASE` | mssp | 0.95 | new: squatClient sniffed CODEBASE too |
| GMCP `Cobra.Server` `server` field | gmcp | 0.9 | new; CMCP spec 20.2 |
| `think [version()]` answer naming a MU* | probe | 0.9 | answer recognised by a marker and hidden |
| `think [version()]` answer, unknown name | probe | 0.6 | generic `mush` |
| Welcome text (first 120 lines) | banner | 0.7 | squatClient's patterns |
| MSSP `FAMILY` (DikuMUD, LPMud, MOO, TinyMUD...) | mssp | 0.6 | new |
| MSSP `NAME` naming the software | mssp | 0.5 | squatClient sniffed NAME |
| TF world type (`tiny.mush`, `lp`, `diku`) | hint | 0.3 | new, a guess |

Rules: a detection replaces the current one when it is more confident, except that a family's catch-all (`mush`, `diku`) never replaces a named server of that family, and a named server of the same family replaces the catch-all whatever the confidence. squatClient kept the first detection.

The probe: the client asks `ProbeDue()` 3 s after the automatic login (plus the login delay) and 3 s after the player types `connect`/`conn`/`co`; it is due when there is no override and nothing better than a hint (or the generic MU*) is known, at most 3 times. The command is `think WPMU-GT<n>:[version()]`; the answer line is hidden. A game that does not know `think` answers "Huh?" (and similar); that line, within 3 lines, is hidden too. The probe expires after 4 s.

TTYPE/MTTS and GMCP `Core.Hello` are not signals: the game asks for TTYPE and the client sends Core.Hello, so neither carries the server's identity.

Exposure: the client's SessionInfo (`gameType`, `gameFamily`, `gameTypeName`, `gameTypeSource`, `gameTypeConfidence`, `gameTypeDetected`), the `gametype` event (Lua `wpmu.events`, DevTools `session.gametype`), Lua `wpmu.session.game_type()`/`set_game_type()`, JS `wpmu.session.gameType()`/`setGameType()` (API version 13), TF `/gametype`, `gametype()`, `gametype_info()` (`lang/tf.RegisterGameType`). Modules stay keyed by family in the client (`frontend/src/lib/modules.ts`: the Object Editor for `mush`).

Recorded data in the tests: the local Evennia test game (127.0.0.1:4101: MSSP CODEBASE=Evennia, FAMILY=Evennia; its banner does not name Evennia) and a local CobraMUSH (127.0.0.1:4201: no MSSP; the banner " CobraMUSH + Frontier Space"; version() "CobraMUSH v1.0-ALPHA [modernizations/lattice]"). Live runs: wpmu detected the Evennia game as evennia (mssp, 0.95) and the CobraMUSH as cobramush (banner, 0.7). Cobra.Server is covered by its spec shape. The owner.s remote CobraMUSH worlds were not contacted.

## 3. Decisions for the owner

1. The GUI keeps its world type in `client.json` (`gameType`) and wpmu in `worldsets.tf` (`game_type`); they are not shared. Sharing would mean the GUI reading wpmu's worldsets.tf.
2. The probe sends one `think` to games that gave no better signal. It can be avoided per world by choosing a type. A global off switch was not added.
3. No seed worlds on first run.
