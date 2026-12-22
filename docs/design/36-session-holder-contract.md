# 36. The session holder contract

Status: proposed 2026-12-21, awaiting the owner decisions listed in DECISIONS-OPEN.md (this document
depends on 5, 8, 11, 19). Nothing here is built unless a sentence says built. Identities are in
document 35, history in 37, control in 38.

Code references: wpmu `internal/relay` unless a repository is named.

## 1. What a holder is

One holder core inside wpmu serves every mode. The modes differ in safeguards and features, not in code.

Today there are three unrelated holders, each with its own sessions, history and ids:

- Direct: sessions in the client (`Client.sessions`, keyed by world name, `internal/client/client.go`).
  wpmu keeps scrollback in bufstore. The desktop keeps relay output in memory only: 5000 lines per relay
  session (waypointmu-client `internal/attach/conn.go:38`). The desktop has no disk scrollback; only wpmu
  opens bufstore (`internal/client/buffer.go`).
- Single-user relay (the squatter): its own registry (`internal/squatter/session.go`), a ring of 20,000
  entries, ids of the form `g<ms36>-<serial>`.
- Multi-user relay (the bridge): `Bridge.sessions` keyed by `sessionKey` (`bridge.go:492`), a random `sid`,
  256 KiB of history (kept up to 320 KiB) for signed-in, non-guest sessions
  (`held.go:244`, `bridge.go:444`; sessions that ask for `&mccp=1` get no history today, which the rule above ends), plus up to 512 KiB held while no browser is attached
  (`maxHoldBuffer`, `bridge.go:580`). It is not connected to `Client.sessions`, the squatter or the world
  database; it is a telnet-over-WebSocket proxy.

## 2. Kinds

- Engine: parses lines, has a screen, runs scripts. Direct sessions and single-user relay sessions.
- Pipe: the multi-user bridge. Forwards bytes. No screen, no parser, no player scripts.
- Mirror: an admin's private, read-only view of a pipe session, drawn by the admin's own engine
  (document 38). Mirrors are a distinct kind with an exclusion list (section 8).

One registry holds all kinds. Every list, command, function, hook, widget and API reads it. An
architecture test forbids reading the old maps. The data path of a pipe stays on its own goroutine; only
metadata is shared with the engine goroutine (the squatter's host calls run on the engine goroutine,
`squatQueue`).

Orphan bridges are folded in: every relay re-apply makes a new `Bridge` and keeps the old one in
`st.bridges` (`internal/client/squatter.go:62`, `:182`), stopping its background work
(`st.relayStop`, `:144`). Its sessions keep running with no idle check, recheck, moderation or limits,
and are invisible to `/relayadmin`, unreachable to resume and not carried by a handoff. The registry
takes them over and closes them.

## 3. Bridge fan-out

Not built. The bridge is single-attach: `attachWith` (`bridge.go:624`) closes the previous socket with
4001 "opened in another window" (`:668`), and `&if=free` only refuses with 4409 (`held.go:163`, `:40`).
Observers, several admins and look-only joins need a rewrite of `bridgeSession` (its single `ws`, `done`,
`stale`, `buf`), not a mode switch. The work item:

- Several sockets per session, each with its own replay mark.
- Only the controller's replies to the game's telnet offers pass. Today every attaching client is sent
  the standing offers again (`neg.replay()`, `bridge.go:656`) and answers them, so several heads would
  answer TTYPE, NAWS and GMCP `Core.Supports` several times. A control change must not renegotiate
  TTYPE, NAWS or CHARSET.
- Typing observers send line-atomic input. Today `writeGame` serialises per WebSocket message
  (`gwmu`, `bridge.go:775`), so two typists interleave mid-line.
- Per-head marks for replay without duplicates.
- Echo state: the bridge records the game's `WILL ECHO` as option state (`telnet.go`) and nothing reads
  it; masking exists only in the squatter (`maskedEcho`, `internal/squatter/session.go:20`). Any admin view
  needs masking built in the bridge. Games that never send `WILL ECHO` are not masked; worlds marked `-e`
  are not covered. Stated, not solved.
- Mirror decoding: a mirror drawn by gtfparser sees only the game side of the negotiation. Charset, MXP
  and GMCP support were agreed by the player's client, so the mirror may decode differently. The replayed
  part has telnet stripped (`held.go` history), so GA/EOR prompt marks and GMCP are missing from it.

## 4. Protocol versioning, and the 4401 trap

- Today a signed-in browser that sends a text frame that is neither `{"type":"active"}` (`idle.go:29`) nor a
  valid auth refresh is closed with 4401 "sign in" (`readClient`, `bridge.go:734`; `refreshToken`,
  `platform.go:480`, closes with `StatusSignIn`). A new client must never send a control frame to a relay
  that has not announced support.
- The relay announces control support in its auth reply. Clients send new frames only after that.
- The old browser protocol stays readable for one release. Features are additive with a flag, as ext.head
  v1 is (05).
- Close codes, not reason text, drive the web client's handling. It matches the substrings "open on
  another of your devices" and "the relay is restarting" (waypointmu-web `internal/webtf/refusal.go:12`,
  `:51`). The codes are 4409 (`held.go:40`), 4404 (`:38`), 4401, 4403, 4408 (`idle.go:20`), 4410
  (`moderation.go:28`), 4001 and 1012. Match codes before changing any wording.
- The handoff probe accepts a range of formats before any format bump. The probe looks for the exact
  string `relay-handoff ok 1` (`restart.go:43`, `:51`, `:223`, `handoffFormat = 1`). A new saved field that
  needs a bump makes the running relay refuse the update, and a forced restart drops every player. The
  new binary announces and reads every format back to 1 in a release before the first release that
  changes it.

## 5. One restart path

Today there are two, and neither knows the other:

- The client's `/restart` and `/update -r` carry engine sessions plus the squatter and door sections
  (`restart.go`, `update_restart.go`, `RestartCarrier`, `restart_sections.go:37`). Bridge sessions are not in
  `RestartPlan`, so `/restart` does not refuse, and their game sockets close on exec. Not verified by a run.
- The relay's `restart`, `force_restart` and `update` commands (`commands.go:89`, `:91`, `:98`) call
  `Bridge.Handoff`, which execs with only `WPMU_RELAY_HANDOFF` (`restart.go`). The same process's engine
  sessions, squatter peers and doorway get no restart state and are dropped.

Contract:

- A "relay" carrier registered with the client restart carries the bridge's sessions (descriptors, history,
  held buffer, people, guests, bans). The relay's commands call the client restart.
- Control state (holder, lease, observers) travels with it, so a restart does not make false notices.
  The handoff holds games at least 2 minutes (`restartHold`, `restart.go:45`); a 30-second grace would
  fire "control returned" on every restart.
- Games over TLS and games reached over a WebSocket (`relay_forward=xff`) cannot be carried
  (`restart.go:16`). They end at a planned restart, with a durable "lost" record and, if history is
  enabled, their history flushed to the data layer before the exec (document 37).
- The handoff file is on disk: `os.CreateTemp("", "wpmu-relay-handoff-*")` mode 0600 (`restart.go:368`),
  holding every game's buffer and history, guests' too, removed as soon as the new program reads it
  (`:400`). It is in the storage map (document 39). Guests' contents must not outlive the handoff.
- `SetCap` caps (`u:`, `d:`, `bridge.go:1195`) are held in memory only and are not in `handoffState`
  (`restart.go:127`). Either carry them or document that they are lost at restart. Default per-device cap
  is 3 (`DefaultMaxPerDevice`, `config.go:96`).

## 6. Auth modes

All three multi-user modes are covered by the contract:

- Anonymous (the default, `Anonymous: true`, `config.go:181`): no pairing, no account, no grant, no history,
  no `?sessions=1`, no join. The device id plus the target is the resume key (`sessionKey`).
- Users-file accounts (`access_token` in the URL, `relay_auth_file` and users file): same session model,
  authenticated by the file.
- Signed-in JWT (`relay_auth=jwt`): a grant per session, history, `?sessions=1`, `&join=1`, rechecks.

Where the device id is the key, it is a bearer secret. It is never shown raw (logs and events use
`DeviceHash`, `events.go`; lists and the admin view show a hash or a label).

Personal relays used from a browser (`relay.custom`) are single-user holders reached over the multi-user
transport. They need pairing and a fingerprint pin, which the platform plan promises (decision 11) and the
web client does not have (no fingerprint or pairing code in `webui/src/platform`; not verified by a full
search). The held-games logic is off for them (`held.ts:143`).

Logging in to a game through a holder (a hole the desktop review found): the desktop sends only name,
host, port and TLS for a plain via-relay world (waypointmu-client `internal/app/app.go:427`) and never a
character or password. Rule:

- Single-user relay: a write-only secret sent when the world is opened.
- Multi-user relay: the relay holds no game logins; the client sends the login as typed input after the
  game connects.
- After a holder-side reconnect, the holder re-logs in where it holds the secret (single-user). On the
  multi-user relay the attached client does, and if none is attached the session waits at the prompt.
- Connection upkeep (reconnect, keep-alive, logging, login after reconnect) is the holder's job
  (document 38).

## 7. Compression

Owner rule (2026-12-21): decompression always happens at wpmu. MCCP never reaches a final client and is not
considered on the relay-to-client leg. Passing MCCP through (`&mccp=1`, `passMCCP`, `bridge.go:314`) is removed
(not yet removed in code): a client that still sends the flag is accepted and the flag is ignored, so every
session is decompressed by the relay and plain to its client. Passed-through bytes garble output on the client
end. So spill, mirrors, join, masking, numbering, control records and restart apply to every session; the
relay's inflater state is carried by a restart (the handoff already saves it, `savedInflater`, `restart.go:72`,
`:16`).

Legs:

- Game to wpmu: MCCP is terminated at wpmu, for the bridge (`relay/mccp.go`, the stream decoder) and for engine
  sessions (`waypointmu/net`, which imports `net/proto/mccp2`). Verified by reading; no run.
- wpmu to a browser: WebSocket permessage-deflate. The bridge accepts it when the browser offers it, without
  context takeover, and `&compress=0` declines it (`bridge.go:47`, `compressionFor`, `:510`). Built.
- wpmu to the desktop and to other wpmu heads over the session protocol (SWP, ext.head): a negotiable
  link-compression feature, chosen by us, never MCCP. Proposed, not built; its name and wire form are open.
  What exists: the squatter's WebSocket upgrade is hand-written (`swp/wire/wsconn.go:127`) and no
  permessage-deflate handling was found in `swp/wire` (searched `server.go`, `client.go`, `dialopts.go`,
  `wsconn.go`; not verified beyond that). Doc 05 names a `zstd` feature for binary frames over 16 KiB; no code
  for it was found (doc 05 itself lists it as not built).
- Heads receive decoded lines, not compressed bytes: SWP entries carry spans produced by the engine (05, "One
  model, drawn by each head its own way"), after MCCP and telnet are handled. Verified from the doc and the
  engine's packages; not run.
- The pipe's history and spill hold decoded, telnet-stripped text (document 37).

## 8. Mirrors: the exclusion list

A mirror is a session in the admin's engine fed from the relay's history and then live. Unless told
otherwise it would be an ordinary `Session`, so the contract lists what it is kept out of. An architecture
test enforces each line:

- no squatter publish: `SessionOpened` (`internal/squatter/session.go:83`) sends every session to every
  paired display, viewers included, with no role filter in `backend.List`;
- no bufstore and no disk history (`bufLine`, `bufGagged`, `bufPrompt` in `internal/client/buffer.go`);
- no `World.hist` and no state export, so nothing reaches the restart file (gtfparser `worlds.go:38`);
- no `/log`;
- not in the restart plan (it would be listed in `Ends` and make `/restart` refuse);
- no remote control (`remotectl.go`);
- no widgets (`userwidgets.go`, which lists `c.sessions`);
- no `/attach` heads, or the head's own bufstore stores the mirror on another machine;
- not in /listsockets for scripts, nor in `nactive()`, `is_connected()` or `world_info()`.

Also:

- gtfparser gets a no-send socket flag: a mirror's socket refuses sends, `/quote` and `/repeat -w`. Today a
  send is routed by world name to a host connection. Not built; it belongs in the core.
- The admin's own triggers, hooks (CONNECT, LOGIN, ACTIVITY, WORLD), `/repeat -w`, `/log` and `/sh` must not
  run on the player's text. Only display scripts run in view.
- The mirror's connection object swallows the engine's own telnet replies and takes charset and MXP state
  from elsewhere than negotiation.

## 9. Limits and caps

- Admin heads and mirrors are excluded from per-device and per-account limits and from heartbeat counts.
  Today `limitReason`, `playerDeviceLimit`, `fullFor` and `playerCounts` count every entry in
  `Bridge.sessions` (`bridge.go:1237`, `:1272`, `limits.go:312`, `:369`), and the heartbeat counts
  `Attached` (`platform.go:601`). "Attached" needs a definition once there are observers: a player's own
  client attached.
- An admin's typing is not the player's activity (`idle.go`), and `expireIdle` (`idle.go:71`) must not end a
  session an admin controls. Whether an admin's view stops the hold timer is decided by the same rule:
  the hold timer follows the player's presence only.
- Revocation: a signed-in session is re-asked every `relay_recheck` (default 5 minutes, 1 to 86400 seconds,
  `config.go:59`, `:370`) through the accounts map with a 60 second cache. Moderation and limits are polled
  every 3 seconds (`limitsPoll`, `limits.go:29`); idle is checked every second. While the database is down a
  backend that cannot answer ends nothing (`recheckSessions`, `platform.go:501`), so the delay is unbounded. Decision 19: fail
  closed or keep serving.
- Squatter evicts the oldest ended sessions beyond `MaxSessions` (`squatter/session.go:98`), so "ended
  ones stay until dismissed" needs an eviction rule: ended sessions are kept as durable records (document
  37) and only the live ring is bounded.
- Turning the relay off and on again drops the attached clients (said by `internal/client/relayadmin.go:50`);
  it is listed with the restart rules.

## 10. Relay messages are control records

`Wall` writes `"\r\n*** RELAY: ... ***\r\n"` straight into every game stream and every held buffer
(`bridge.go:1317`). The MCCP failure notice (`bridge.go:850`) does the same, and goes away with pass-through. Those bytes are indistinguishable from game
text and would be written to the history spill. The contract makes them control records with their own
frame type (document 38). The web client shows them and fires the CONTROL hook from `webtf`.

## 11. Tests the contract needs

- An architecture test (nothing outside the registry reads the old maps; mirror sessions touch no excluded
  store).
- A conformance test across list surfaces (document 35).
- Restart tests with a bridge session, a TLS game, an xff game, a held game, a mirror and a control lease.
- Handoff format range test: the new binary against format 1.
- Cross-mode matrix on local test beds only: direct, single-user relay, multi-user relay with the local
  accounts stack, desktop plus relay, GUI and wpmu on different pins. Never the live game.
