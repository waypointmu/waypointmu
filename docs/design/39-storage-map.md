# 39. The storage map

Status: proposed 2026-12-21, awaiting the owner decisions listed in DECISIONS-OPEN.md (this document
depends on 5, 6, 7, 9, 19). It records what exists now (from reading the code; a datum nobody checked is
marked "not verified") and what the contract documents 35 to 38 propose. A proposed datum is marked
"proposed, not built".

Each entry reads: owner; where; how long it lasts; writer; conflict rule; recovery; privacy class.

Privacy classes:

- secret: credentials, keys, tokens. Never in a list, a log or a row in the clear.
- content: game text, typed input, history. Third parties' words are in it.
- personal: the player's worlds, addresses, settings, identity.
- operational: events and counters that carry no text.
- public: the catalog.

## 1. A computer running the desktop client or wpmu directly

The data folder is `~/.wpmu` (`%APPDATA%\WaypointMU` on Windows; `$WPMU_HOME` overrides). The GUI and an
interactive wpmu on one computer share it (`app/config/store.go:3`).

- World file `worlds.tf`: owner the person; shared folder; lasts until deleted; writers the GUI config store,
  wpmu (`/saveworld`, a peer's world edit when `squatter_world_save` is on); conflict: the GUI reloads when
  the file's modification time changes (`reloadWorlds`, `store.go:203`), no lock, last writer wins; recovery:
  wpmu copies a hand-edited file to `<file>.gtf-bak-<date-time>` before its first rewrite (`docs/SQUATTER.md`),
  the GUI has no backup (not verified); privacy: personal, and wpmu-written lines may carry the game password
  (`FilePassword`, `store.go:399`), file mode 0600.
  Proposed: the world id as a `-i` switch or a /worldset line (decision 9), written before anything is
  re-keyed (document 40).
- `client.json`: owner the GUI; settings, window, paired relays (id, name, host, port, fingerprint, kind,
  dismissed relay session ids), and per-world client fields (the GUI's world id, via, relay world, theme,
  extension values, login template) keyed by TF name (`store.go:133`); lasts until deleted; single writer
  (the GUI); conflict none; recovery none (not verified for a backup); privacy personal. Today a name not found
  here gets a new id, so a rename made elsewhere loses the id (document 35).
- OS keychain: owner the OS; the world passwords and the device's ed25519 key (`attach.go:257`); the keychain
  entry for a password is addressed by the world (key format not verified: `internal/secrets` was not read);
  writers the GUI; recovery none; privacy secret. Never in a file.
- `worldsets.tf`, `grants.tf`: wpmu only; per-world values and grants keyed by name; same rules as the world
  file; privacy personal.
- `client-history/`: the GUI's command input history, one file per `w-<id>` or `h-host:port` (`history.go:388`);
  the same file is shared by direct and relay use of one address when no saved id exists; privacy content.
- Package and script stores keyed by world: `packages/<world>/`, `mudlet/<world>/`, `activations.json`,
  `library.json`, `hints.json`, `db/<world>/`, `ui-layouts/<world>/`, `panel-layouts/<world>.json`,
  `<world>.gndata.json`, `extensions.json`; key `SafeWorld(name)` for direct worlds and
  `@<relay name>+<host>+<port>` for relayed ones (`pkg/mpkg/relayworld.go`); writers the GUI and wpmu both
  (the GUI and an interactive wpmu share most of them: `panels.go:7`); conflict: none, no lock, a rename by
  one program is not seen by an older copy of the other; recovery: a replaced folder is kept as
  `<name>.replaced-<n>` (`worldrename.go`), nothing indexes them; privacy personal (packages), content
  (script databases). Proposed: keyed by world id, with the name key read as an alias for one release
  (document 40).
- `tls-pins.json`, `perm` grants (`client-grants.json`): keyed by world name; they follow a rename; a pin set for
  "trek" does not apply to "trek-2" or to the same game through another name or relay; privacy personal.
- bufstore `<data>/buffer/wpmu.sqlite` or `headless.sqlite`: owner wpmu; one file per kind of program, held
  exclusively by one process (a second one runs without it); lasts until the size cap drops it (256 MiB, 20,000
  lines per world); writer a background writer, committed every 250 ms; conflict none (exclusive); recovery:
  crash-safe, a gapless prefix survives SIGKILL; privacy content (echo-off input is never stored). Keyed by
  world name (`buf_worlds.name UNIQUE`, `bufstore/store.go:147`); proposed schema 2 keyed by world id plus
  session id and session sequence (documents 37, 40). The desktop does not open it.
- In memory only: the desktop's 5000 lines per relay session (`conn.go:38`); the engine's screens; the
  squatter ring (20,000 entries per session). Proposed: a desktop spool (document 37).
- wpmu restart state `<data>/restart-<pid>.state` (`restart.go:168`): written for `/restart`, read by the
  new process; carries screens, scripts' state, squatter and door sections, `reconnect` records by world name;
  privacy content; lasts one restart.
- wpmu `state.json` (`tuiStatePath`): last relay used and similar; personal.
- Squatter state `<data>/squatter/`: `devices.json` (paired devices, role, trust) and `tls/`
  (certificate); written by the squatter; recovery: re-pair; privacy secret (keys) and personal. Ring
  sequence numbers and per-device acks travel only in the restart state.

## 2. A single-user relay (wpmu with the squatter on)

Everything on it is the owner's. It also holds the devices of other people if the owner paired them as
viewers (roles, optional per-device world allow-list; `05`, "Security"; the allow-list is not built).

- World file, worldsets, bufstore, squatter state: as in section 1. The relay is the holder, so bufstore
  is the history of record (document 37).
- Relay book view: `relayBook` is a view of the engine's world list, filtered by `listed()`
  (`relayworlds.go:52`); `squatHost.Worlds()` is another, unfiltered (`squatter.go:664`); `managerWorlds()` a
  third (`worlddlg.go:436`). Three filters for three audiences; document 35 makes them one.
- Session records: squatter sessions in memory (`squatter/session.go`), ids minted per connection; ended
  ones are evicted beyond `MaxSessions` (`:98`). Proposed durable session records (document 37).
- Held guests: none.

## 3. A multi-user relay (the bridge)

It is a broker. It does not hold the user base (platform decision 8). It never reads a player's stream
except as the Go core's own parser for the held history.

- Bridge sessions: in memory (`Bridge.sessions`): id, key, device, user, game connection, history, held
  buffer; lasts until the game ends, the hold time (`relay_hold_time`, group `hold`) or an admin closes it;
  privacy content. Crash: lost. Planned restart: carried by the handoff, except TLS and xff games.
- Held history: 256 KiB per signed-in non-guest game, up to 320 KiB, in memory (`held.go:244`); held
  buffer up to 512 KiB while detached (`bridge.go:580`); content. Proposed spill: a segment directory per
  session under the relay's data folder (document 37); content; written by a background writer; recovery:
  upload to the data layer at restart; expiry: the session's end plus the hard maximum.
- Handoff file `wpmu-relay-handoff-*` in the system temp folder (`restart.go:368`): mode 0600; every game's
  buffer and history (guests' too), guest passes, people, bans; removed once read (`:400`); lasts
  seconds; privacy content and secret (guest passes). Crash during handoff: it is left on disk (not
  verified: the code removes it on a failed exec, `restart.go:383`, not after an abrupt crash).
- Caps set with `SetCap` (`bridge.go:1195`): memory only, not in the handoff; lost at restart (or to be
  carried, document 36). Default per-device cap 3.
- Bans and idle clocks: carried by the handoff; the moderation map re-reads kicks of the last 2 minutes and
  standing bans (`017_moderation.sql`), so the database is the record of bans.
- Guest passes: memory; carried by the handoff; die with idle; never uploaded.
- Users file and auth file (paths set by `relay_users_file` and `relay_auth_file`, `config.go:39`): owner the operator; JSON written through a
  temporary file and a rename, mode 0600 (`users.go:168`); version check and one write function proposed
  (plan section 6); conflict: last writer; recovery: a copy by the operator; privacy secret (password hashes).
- Event log `relay_event_log` (JSON lines, `events.go`): owner the operator; written by the relay; the buffer
  that the events map drains into `log.events`, so an outage loses nothing; no text, device as a hash,
  address only on connect and refusal events; lasts until the operator rotates it; privacy operational.
  Proposed: a world tag, and a `lost` kind for a session that ends without a disconnect row.
- Proposed durable session record, no game bytes: id, owner (account), address, world tag, since, control
  state. It is the event log plus the world tag (document 37), not a new store.
- TF recipe files binding the maps: private, in `~/mush/squat/tf-scripts/` (platform plan 5.8); not in the
  wpmu repo.

## 4. The web client

In the browser's OPFS and IndexedDB. Without the sync capability nothing leaves the browser.

- Synced home area (needs `sync.use`): `tiny.world`, `common.rc`, `gui.rc`, `clientrc`, `personal-relay.json`
  (`webui/src/platform/sync/scope.ts:9`); encrypted chunks in PostgreSQL; the data key is the account's sync
  key; conflict: manifest revision (not read in detail); recovery: the key's escrowed spare (`015`); privacy
  personal.
- Browser only: `store.json` (engine settings and scrollback, 2000 lines per world, `scrollback.ts:7`,
  excluded from sync), `localStorage` `wpmu-relay` (the chosen relay and the guest pass, `relay.ts:22`), the
  per-session "seen" and "closed" ids (`held.ts:95`). A second device has none of these.
- Without `sync.use`: the worlds exist only in that browser's OPFS image, so a second device has no world ids
  for the same game (the web client derives `w-<name>` where no id is stored, `webworlds.go:310`).
- The key store (`keystore`) for the sync key: dropped at sign-out (`Leave.tsx:97`).
- Personal relays (`relay.custom`): address, name and fingerprint in the player's own blockfs; no fingerprint
  code exists in `webui/src/platform` (not verified by a full search).

## 5. The platform database

PostgreSQL through PostgREST (platform decisions 9 and 10). Migrations in `waypointmu-account/db/migrations`;
there is no 011 (the sequence runs 010, 012; the Makefile records each applied file in `ops.migrations`, so the
gap is harmless; whether a deployed database has an 011 row is not verified).

- Accounts, groups, capabilities, per-account grants, settings (`core.*`): operators write through `api.admin_*`
  functions; audit rows in the same transaction; privacy personal.
- World catalog (`core.catalog_worlds`): `id` is the catalog id and the relay's offered-world id; public.
- Relay registry, assignment, heartbeats, endpoints, kicks and bans: relays write through guarded functions
  (`relay_guard`); operational.
- `log.events`: operational events, partitioned by month, pruned after a set period (90 days); players read their
  own rows by row-level security; no text, size cap 8 KiB per `detail` (`005_log_relay.sql`). The only
  record of sessions; after a crash a `connected` row has no `disconnected` row.
- `audit.events`: administrative changes, long, no role may update or delete it; privacy operational.
- Sync manifests and chunks (`store.*`): encrypted; the data key in `store.keys` with a spare sealed under a master
  secret in PostgREST's configuration (`015_sync_recovery.sql`), so the platform can recover it; `sync_reset`
  makes a new key and old data is lost.
- Quotas: `quota_bytes` per group, read by the sync trigger; per-relay and per-account rate limits in
  `core.rate_limit`.
- Account deletion: no function exists; rows are only disabled, expired or banned, and a hand-run DELETE would
  cascade (`ON DELETE CASCADE` in 003 and 009). Proposed: one that deletes history.
- Proposed, not built (document 37): history sessions and segments (content, sealed or not, 6 and 7), history
  keys per account (secret), a `notices_seen_at` marker, relay kinds `viewed`, `controlled`, `released`, `lost`, and
  capabilities `sessions.view` and `sessions.control`.

## 6. Cross-mode conflict rules

- One owner per datum. Where two programs share a file (the world file, the package folders) a marker file
  gates the migration and both honour aliases for one release (document 40).
- A world id is written once, never changed. A stale or colliding id on import is re-minted.
- A relay and a desktop on one computer sharing one data folder: either forbid pairing to such a relay or treat
  its book as the local book. The plan lists this case; the rule is not chosen here and goes to the owner with
  decision 3.
- A data folder restored from backup: ids in the world file win over any in `client.json`; a session id the
  holder does not know is an ended record.
- Two engines on one machine each hold their own sessions, world database, scrollback and squatter (a plain
  `wpmu` is a doorway to its own background engine, `launchSplit`, `internal/client/detach_cli.go:29`). Nothing lists sockets across
  engines; `doctor` (phase 0) reports each engine and holder.
