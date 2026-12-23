# 37. History and durability

Status: proposed 2026-12-21, awaiting the owner decisions listed in DECISIONS-OPEN.md (this document
depends on 5, 6, 7, 8 and 19). Nothing here is built unless a sentence says built. Identities are in
document 35, the holder in 36, the full list of stores in 39.

## 1. The rule

History lives in the relay that holds the connection, single-user or multi-user, so a client that
returns resumes with it (owner rule). Memory keeps a small tail. Disk keeps the rest. No mode keeps
months in memory.

## 2. What exists today

- bufstore (waypointmu `bufstore`, built): one SQLite file per kind of wpmu in `<data>/buffer/`
  (`wpmu.sqlite`, `headless.sqlite`; `internal/client/buffer.go`), held exclusively by one process,
  0600, WAL, `synchronous=FULL`. Per world the newest 20,000 lines (`DefaultMaxLines`,
  `store.go:26`); the file at most 256 MiB (`DefaultMaxBytes`, `:27`). A line is a `Record` (`record.go:43`:
  world, seq per world gapless and never reused, time, kind, spans as displayed, raw spans when a trigger
  changed them, gagged flag, author, session id, private flag). Line typed while the game has echo off
  is never stored (document 23). Tables: `buf_worlds (id, name UNIQUE)`, `buf_lines`, `buf_input`,
  `buf_marks`, `buf_meta` (`store.go:147`). `SchemaVersion` is 1 (`:22`); a file from a newer version is refused.
  Settings: `%scrollback_store` (default on), `%scrollback_restore`, `%scrollback_store_mb`. Only wpmu
  opens it; the desktop does not (document 23's "gui.sqlite" is conditional and unbuilt).
- The squatter's ring: 20,000 entries per session in memory, numbered per session; the per-device acks
  and those numbers are the SWP resume key and travel in the restart state (document 23, "Remote heads").
- The desktop: 5000 lines per relay session in memory (waypointmu-client `internal/attach/conn.go:38`),
  lost at app restart. What the desktop writes to disk is command input history
  (`client-history/`, `app/engine/history.go:388`), a different thing.
- The multi-user bridge: 256 KiB of text per game (kept up to 320 KiB, `held.go:244`, `:297`) for
  signed-in non-guest sessions (those that ask for `&mccp=1` get none today; pass-through is removed, document 36), plus up to 512 KiB held while detached (`bridge.go:580`), all in
  memory. The text is the game's output with telnet stripped; there are no line numbers and no typed
  input. At a planned restart the handoff writes both to a 0600 temp file (`restart.go:368`), removed
  once read (`:400`). So history on disk for a multi-user relay is already partly the case, for seconds.
- The browser: 2000 lines per world in `~/.wpmu/store.json`, key `scrollback:<worldId>` or
  `host:port:tls` (waypointmu-web `webui/src/scrollback.ts:15`). `store.json` is excluded from sync.
- Platform database: no session text reaches it by any path. `log.events` forbids game text by rule and
  caps `detail` at 8 KiB (waypoint-platform 5.8; `005_log_relay.sql`).
- TF's own per-world `/recall` history (gtfparser `World.hist`) is a separate store. It stays for TinyFugue
  compatibility and is out of scope here.

## 3. The tail and the spill, for every kind

- Engine sessions: bufstore is the one store. The squatter's ring reads from it. The squatter's session
  sequence number stays the resume key, so a client that attaches with `since` gets the same numbers as
  before. To keep that, each stored record carries its session id and session sequence number as well as
  the world sequence (the session id is already there, `Record.Session`; the session sequence is a new
  field). A session sequence is per session; a world sequence is per world; two sessions of one world
  (a reconnect) have independent session sequences.
- `%scrollback_store=off` is honoured: the ring is then the only history, resume reaches back only to its
  tail, and the docs say so. Today a "store=off" squatter has no history beyond the ring.
- Pipe sessions: bounded append-only segment files per session (section 4). Byte offsets are the
  sequence numbers.
- Mirror sessions: nothing is written (document 36, section 8).
- Desktop: it has no disk history. Either add a desktop spool for relay sessions (a `gui.sqlite` through
  bufstore, as document 23 sketches), or state plainly that desktop resume is relay, then data layer
  only. The plan leaves it open; recommended: the spool, because without it a restarted desktop with its
  relay offline has nothing to show. Decision to be recorded.
- Memory tails: engine ring 20,000 entries; pipe 256 KiB plus the held buffer; desktop 5000 lines per
  relay session. These are the only in-memory history.
- The pre-trigger line is kept only when a hilite or substitution changed it (`Raw`); displays get the
  pre-trigger form (`docs/SQUATTER.md`, "What remote clients see"). The spill keeps that rule.

## 4. The pipe segment format

Proposed; not built.

- One directory per session under the relay's data folder, `history/<sid>/` (the registry id, document 35;
  never the player's name, device id or account id in a path).
- A segment is a file named by the byte offset of its first record in the session's logical stream, with a
  fixed width: `0000000000123456.seg`.
- A record is `kind` (one byte), `length` (uvarint) and a payload. Kinds: game text (telnet stripped, as the
  in-memory history holds it), control record (document 38), marker (connected, resumed, disconnected,
  gap), and a header at the start of each segment with the format version.
- The sequence number of a record is the byte offset of its first byte in the logical stream. Offsets
  are never reused. The oldest segment is dropped whole when the session cap is reached, which raises the
  session's floor; a client resuming below the floor is told with a `gap`.
- Segment size about 1 MiB (proposed), session cap and total cap in settings (defaults proposed, not
  decided: decision 5). Segments are written by a background writer that never blocks the game; when the
  disk is full the oldest data is dropped and the game never waits.
- Compression: zstd per segment once it is closed (proposed; the same package bufstore uses).
- Echo-off input is never written. Typed input is not written to the spill at all; only game output and
  control records are. The bridge tracks the game's echo state (`telnet.go`) but never masks today;
  masking for any admin view is built in the bridge (document 36).
- A byte offset is cheap and exact and survives a handoff if it is saved in the handoff file. Line numbers
  on a pipe would need line splitting that does not match how each client counts lines, so they are not used.
- Exclusions: guests (section 8) and mirrors. Every other session is spilled; MCCP is decompressed at the relay (document 36).
- Two processes on one session directory: an exclusive lock file; the second process runs without a spill.
- A corrupt segment is quarantined (renamed with a `.bad` suffix), the session's floor moves past it, and the
  relay says so in its event log. Not silently skipped.
- Clock jumps: order by sequence, never by time.
- A huge line or binary data: records are length-prefixed and capped (a line over the cap is split with a
  marker; binary is kept as bytes). Cap values are proposed, not decided.

## 5. Sequence numbers and resume order

- One sequence per session: the squatter's session sequence for engine sessions, the byte offset for
  pipe sessions. Always the holder's numbering, whichever copy a client reads.
- The desktop derives its unread position from `LastSeq - Unread` on first sight of a session
  (waypointmu-client `internal/attach/conn.go:448`). A copy served by the data layer must keep the
  holder's numbering, or the unread position is wrong.
- Resume order for a returning client, merged by the shared per-session sequence (duplicates dropped by
  sequence, no gaps filled with guesses):
  1. the data layer's list, because the client's own relay list drops a dead relay within 30 seconds
     (`my_relays` returns only relays seen in the last 30 seconds, waypointmu-account migrations 008, 017);
  2. the live relay;
  3. the client's own local lines.
- Replay to several heads is without duplicates: each head has its own mark; a late head gets the spill
  from its mark, then live.
- A restarted holder re-lists sessions it lost from its durable records with the same ids, so a tab the
  player dismissed (the desktop stores dismissed relay session ids in `client.json`, `types.go:139`) does not
  reappear.
- Desktop route to the data layer: the plan reaches the data layer only through the relay's declared
  maps. A desktop with its relay gone has no data-layer client. Either the desktop gets one (a call using
  its sign-in token) or its resume order drops the data-layer step. Decision to be recorded alongside the
  desktop spool.

## 6. The data layer copy

Not built. Everything here needs the owner's yes on decisions 5, 6, 7 and 8.

When the relay can no longer serve a session (connection lost and player gone, crash, retired relay),
history is kept temporarily in the data layer, in the platform database, reachable when the original relay
is gone.

- Tables (names are suggestions): a row per held game (account, relay name as a column only, session,
  world tag, game address, since, ended, last reference, keep until, sealed flag) and segments (account,
  session, seq, time, data up to 1 MiB, primary key account plus session plus seq), with a byte-count
  trigger like `store.count_chunk`. Keyed by account and session, not by relay: a relay deleted by
  `admin_delete_relay` keeps a working token, and a relay with a new id leaves orphan rows.
- Functions: one for the relay to put segments, guarded by `relay_guard` and refusing unless `log.events` has
  a matching `connected` event for that relay, session and account; for the player, list, get, keep and
  forget. A prune function for cron, like `log.prune` and `store.gc`.
- Wire format: PostgREST passes a raw body only to a one-parameter function, and write maps send JSON body
  templates (waypoint-platform 5.3). So segments go as base64 in JSON, or through a raw-body function with
  metadata in headers. Which of the two the write map supports is not verified. Retries copy the
  `ON CONFLICT (event_id) DO NOTHING` pattern of `api.relay_event` (`005_log_relay.sql:178`).
- Quota: the only per-account byte quota is sync's (the account's group `quota_bytes`, read through
  `core.effective` by the trigger in `003_sync.sql:53`), which needs `sync.use`. History either counts against it or gets its own column; players without `sync.use`
  need a stated rule. Per-relay write caps use `core.rate_limit` (`002_core.sql`).
- Size: 256 KiB per game times live players, checkpointed on a schedule, is `bytea` churn in PostgreSQL.
  Not sized against any load figure; not verified.
- Third-party text: game text carries other players' pages and whispers. A readable copy is a new privacy
  class, named in document 39.

### 6.1 Who uploads after a crash (decision 7)

After a crash the relay has no player token. Platform decision 10 says the relay uses the player's token
for that player's operations; access tokens are short-lived. Only the relay's service account remains.
Upload as that account is therefore a departure from decision 10 and needs the owner's yes. Guard: a
write is accepted only for a (relay, session, account) that has a `connected` event from that same relay.
A service-account function that writes into any account would let a compromised relay fill any player's
history; the guard narrows that to games the relay actually held.

### 6.2 Readable or sealed (decision 6)

Readable game text in database rows conflicts with the platform plan's rule ("plaintext files" in section 3,
no typed game text in a row in 5.8) and with the approved web design (stateless pipe, content-free logging,
document 31). Only the sealed variant fits unless the owner reverses those. Sealing, if chosen:

- One key per account, account-wide (not per device, or a second device cannot read the copy), kept by the
  relay with the durable session record. A key handed over only at attach is lost in a crash.
- It is not derived from the escrowed sync data key. The sync key has a spare sealed under a master secret
  in PostgREST's configuration (`015_sync_recovery.sql`), so anything derived from it is recoverable by
  the platform. If it is derived, the docs say plainly that the platform can recover it.
- Without the sync capability there is no sealing and so no data-layer copy.
- A sync reset makes a new key (`009_sync_keys.sql`); old sealed history is unreadable and is deleted in the
  same call. Account deletion deletes it.
- Sealing is optional per owner choice, not the default for every deployment.

## 7. Checkpoints, restarts and crashes

- The relay checkpoints held history on a schedule and uploads the rest from its disk spill when it
  restarts. Interval: decision 5.
- Planned restart: TLS and xff games cannot be carried, so their history is flushed to the data layer at
  the drain, before the exec, not after (document 36).
- Crash: game sockets and the in-memory tail are lost; the disk spill survives. On the next start the relay
  uploads what is above the data layer's last sequence, as the service account (6.1). Sessions that were
  live get a durable "lost" record.
- The relay's local event log (`relay_event_log`, `internal/relay/events.go`) is the existing durable
  session record: connected, resumed and disconnected entries with session id, user, device hash, address
  and time, drained into `log.events` and read back by `admin_connections` (`013_connections_reports.sql`).
  Two additions: a world tag, and a "lost" event kind. After a crash a `connected` row has no
  `disconnected` row, so `admin_connections` shows the session as never ended.
- The relay leaves `my_relays` 30 seconds after a crash. If it never returns under the same relay id the
  data-layer copy is the only history. A relay that returns under its old id uploads under the account
  and session keys, not under its own name.
- Handoff temp file: in the storage map, mode 0600, removed after reading, never used for guests'
  durable history.

## 8. Expiry, sign-out, guests, deletion

- Expiry: a copy ends once its connection is fully closed on the client side and nothing refers to it,
  with a hard maximum age and a scheduled prune. A resume counts as a reference. A list that merely shows
  the copy does not: the web client lists every 4 seconds while a tab is visible (`held.ts:28`), which would
  keep every copy alive for ever. Default periods (24 hours or 7 days): decision 5.
- Sign-out: "Log out" deletes the copy and the relay spill for that player; "Log out and keep files" keeps
  them. Today "Log out" disconnects every open tab's game, then drops the keystore (waypointmu-web
  `webui/src/platform/Leave.tsx:83`); games the player had closed here or never opened as tabs are not
  ended (not verified).
- Guests: no upload and no spill. A guest's pass dies with idle; a guest's held games die with it; guests
  see notices live and in history only (document 38).
- Guest to signed-in: signing in replaces the saved guest pass as soon as a token exists (`relay.ts:88`), and a
  signed-in player cannot claim a guest session (`held.go:142`), so held guest games stay unreachable until
  they idle out. The contract: a held guest game and its history are either adopted by the account or ended,
  and the player is told which. Adoption is the proposed default when the player signs in on the same
  device within the guest game's hold time.
- Disabled, expired or banned accounts: recheck ends the sessions with a "kicked" event
  (`platform.go:535`). That is not "account ends": the history rule is that deletion of the copy
  follows account deletion or sign-out, and a ban keeps it for the expiry period, so a reinstated player
  keeps it. A kick made from /admin reaches the relay through `api.relay_moderation`, which lists kicks of
  the last 2 minutes (`017_moderation.sql:216`), so the relay must poll more often than that.
- Account deletion: the database has no path for it today; `core.accounts` rows are only switched off with
  enabled, expires and bans, and only a hand-run DELETE would cascade (`002_core.sql`, `ON DELETE CASCADE` in
  003 and 009). Add one that deletes history. Until then "account ends" means disabled or expired and the
  copy follows the expiry.
- Player-visible: the player is told when a copy is kept and for how long; a close reason is all the
  web client shows today.

## 8b. Owner decision (2026-12-21): history is a rolling window of lines per world

This replaces the time-based expiry of section 8 as the main rule (section 8's days and "keep" flag are superseded; see the
list at the end of this section for what stays).

- Each world a player is connected to keeps its OWN rolling window of the newest N lines. A busy world never pushes a quiet
  one out. N is configurable per relay and per account, default 5000, adjustable from 1000 up. A second socket of the same
  world is its own connection and has its own window (assumption, to confirm).
- The window is what is kept on the relay (memory tail, spill) and, when the cloud services exist, in the data layer. Local
  clients keep what they decide on their own machine (the desktop spool is larger by default: it is the player's own disk).
- Closing the connection completely in the player's client purges everything kept for that session: relay ring, spill files,
  data-layer copy. "Completely" means the player explicitly ends the session (a disconnect command or closing its tab) and no
  other device of the account is still attached. One device closing its tab only detaches that device.
- A dropped link, a client crash, or a relay restart is NOT a close: the session and its window stay so the player can reattach.
- If the GAME closes the connection, the last lines stay readable for a short grace period, then are purged (period to choose).
- The data layer cannot read sealed text, so it cannot count lines itself: each uploaded chunk carries its line count; the
  platform drops the oldest chunks once a session's retained lines exceed N (the cut lands on a chunk boundary, so the kept
  amount is close to N, not exact).
- WHO TRIMS WHAT (owner, 2026-12-21): the ACTIVE side (the live relay) may trim its own copies as it goes, because that is cheap: the
  in-memory tail is a bounded ring, and the spill is segmented and drops whole segments at rotation. The DATA LAYER (the database)
  trims ONLY by a scheduled maintenance purge, never per upload: N is a soft limit there. A session may run over N between purges;
  a scheduled job (hourly by default, daily as an option; the platform already has `store.prune_history()` on that pattern) trims every
  session back to its newest N lines, cutting on a chunk boundary. Nothing in the database is deleted on each upload.
- Overshoot is bounded: the per-account byte quota (50 MiB) is enforced at upload time, so a burst between two purges cannot grow
  without limit (the existing refusal path). Purge on explicit close stays immediate: it is one delete of one session, not churn.
- There is no "keep" flag and no "Log out and keep files" choice any more.
- Kept as backstops, not as the rule: a time limit for orphaned sessions whose player never returns (suggested 7 days after the
  last activity), and the per-account byte quota (50 MiB) as a hard cap on total storage.
- All of this stays behind the hidden cloud flag until the cloud services are built: nothing changes for users now. Local
  relays are unaffected (they already keep their own ring and spill).

## 8c. A relay world's history in the client and /recall (2026-12-22)

What a relay-attached world's history is, as built:

- **The tab's text area.** The window loads a tab's scrollback when it first hears of the session
  (a relay's sessions attach after the window started: the controller reads their first page then,
  as it does for sessions known at start). The page is the lines this computer kept of the tab in
  earlier runs (the spool, seq 0, oldest first), then a client-only line
  `--- history restored from this computer (N lines) ---`, then the session's own lines. Lines the
  relay replays at attach are shown as live lines and merge by seq, once.
- **/recall.** TinyFugue's /recall reads the history of the current world; for an attached world
  that history is its own (`AddHistoryWorld` in the core), not the global one. It holds the relay's
  backlog (replayed lines are recorded, with their time), what the client kept before this run
  (`SeedAttachedHistory`, from the same spool lines), and the live lines, each once (a replay never
  records a seq already held). Lines keep their colours (`HistLine.Styled`) and /recall prints them
  as game output (`RecallHost`), not as client messages. `-w<world>` names another world, `-g` the
  global history (the client's own messages included), as in TinyFugue. The client's own output is
  recorded in the local and global histories only.
- **What is not built: older than what the client holds.** The relay's `attach` replays from `since`
  (or the newest `maxBacklog` entries); there is no request for entries older than a seq. A relay
  session's log (`swp/scrollback`, ring plus `log.ndjson`) holds them. Proposed for the relay to add
  (feature `history`, offered in hello like `ids`): a request `history` `{session, before, limit}`
  answered with `history.page` `{session, entries (as a backlog's), first, complete}`, newest entry
  below `before` first-to-last in seq order, `complete` when `first` is the session's first seq.
  The client would call it when the window pages up past the page it holds (`beforeSeq` at the
  start of the session's own lines, before the earlier-history block), merge by seq like a backlog
  and, for /recall, seed the world's history in front. Until the relay has it, the client's own
  spool is what lies behind the relay's ring.

## 9. Edge cases the tests must cover

Disk full (oldest dropped, the game never waits); corrupt file (quarantined, said); two processes on one
file (exclusive lock); clock jumps (order by sequence); huge or binary lines; world deleted (history keyed by
id stays until the player removes it); replay to several heads without duplicates; `%scrollback_store=off`;
a kicked or banned session (kept for the expiry period); history reached when the data layer is down
(the live relay and local lines still serve); a session whose game uses MCCP (spilled decoded; the inflater state is carried by a handoff); handoff with a spill present
(offsets saved and continued); a relay restored from backup (offsets below the data layer's last sequence
are not uploaded again).
