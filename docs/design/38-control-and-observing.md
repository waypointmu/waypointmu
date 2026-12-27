# 38. Control, observing and admin access

Status: proposed 2026-12-21, awaiting the owner decisions listed in DECISIONS-OPEN.md (this document
depends on 4, 11, 12, 13, 14, 15, 16, 17, 18). Nothing here is built unless a sentence says built. When
accepted it supersedes, for the parts named in section 12, documents 05, 25 (5.3), and wpmu's
`docs/SQUATTER-CONTROL.md` and the control parts of `docs/SWP-GTF.md`. Identities are in document 35 and
the holder in 36.

Implementation note (2026-12-21): the model of sections 2, 6, 8 and 9 and the admin view of 7.1 are built on the
integration branches (the manager is `head/control`; the relay side is wpmu's `internal/squatter/control.go`,
`internal/relay/lock.go` and `adminview.go`), and wpmu's `docs/SQUATTER-CONTROL.md` has been rewritten to describe what is
built; the "supersedes" list in section 12 is applied to that document. tf-squatterd `control.set` is retired: the
Go types and client calls in `swp/wire` are marked Deprecated, and wpmu still answers it with today's answers for third-party
peers. The web client's control UI over the multi-user bridge is built too (a second lock-head socket, typed `/assume`
and `/release`, and View and Take control buttons beside Kick in the admin page, with a required reason of at least 3
characters and the audit result shown). Caveats: pausing the web client's scripts is a no-op until the gtfparser release
that brings `SetWorldAutomationPaused` is out and wpmu's `go.mod` is bumped, and the lost-game line on the web is only
partly wired. Not built: the `control_caps` setting beyond "ask".

## 1. What exists, and what does not

Three control mechanisms exist or are specified, and they conflict:

- ext.head `head.scripts` and the takeover lock (doc 05). Built: the `scripts` feature and the focus rule
  (`front/remote/scripts.go`, `scriptsFocus`): the lock holder, else the primary (NAWS) head, else the first
  head of role operator or better. `Server.Locked` is an optional hook on the server
  (`front/remote/server.go:239`); wpmu sets `Primary` (`internal/squatter/squatter.go:215`) and does not set
  `Locked` (its comment at `:212`: "wpmu has no takeover locks yet, so Locked stays nil"). `head.lock` is not built: doc 05 lists `lock` under "Not built yet" (05, "Not built yet"), and no
  handler for it exists in `front/remote` or wpmu. The plan says to build control on the head.lock holder; that
  holder exists only as a design.
- tf-squatterd `control.get`, `control.set`, `control.state` and `control.pending`, with two axes (input
  `tf`, `remote` or `both`; automation `tf` or `client`), four presets and `squat_takeover=ask`, an approval
  prompt (`swp/wire/msgs_tf.go:16`, `:85`, `:98`). wpmu's answer is always input both, automation tf, and
  `control.set` changes nothing (`internal/squatter/ext.go:75`).
- `docs/SQUATTER-CONTROL.md`: modes `shared`, `ask`, `polite`, `takeover`, `watch`; commands `/allow`,
  `/deny`, `/release`, `/takeback`, `/squatter trust`; the hook `SQUAT_CONTROL`; wire `control.request`,
  `control.release`. Only `shared` exists. None of the commands or the hook is registered in the Go code
  (searched wpmu; `SQUAT_CONNECT`, `SQUAT_DISCONNECT` and `SQUAT_PAIR` are the only squatter hooks,
  gtfparser `hooks.go:148`).

There is no control UI in the desktop client. Its only control signal is the dropped-send notice in
`front/remote/local.go:443`, which prints the display's name.

## 2. The model

Build on what exists. Map:

- Control is the holder of the per-session lock (the head.lock holder of doc 05, built as part of this
  work). Observer is a head with the existing role viewer (reads) or operator (reads and types). No new
  role is added. "View" in this document is a level, and the squatter already uses "view" for which
  session a head looks at (`head.view`); the wire fields keep distinct names.
- Retire tf-squatterd `control.set` and its approval prompt for clients and relays we build. A third-party
  daemon that only offers it keeps its own model, and a client that talks to one keeps speaking it. A plain
  peer of wpmu keeps getting today's answers (`input: both`, `automation: tf`, `control.set` changes nothing),
  which stay true for it: it runs no scripts, and the holder's scripts run.
- Rights change in one place: doc 05's table lets only admin and local take the lock. A paired device of role
  operator or admin may `/assume` control of a session its relay lets it type in. Viewers never. The local
  user of the relay can always take control back, so a lock can never trap them (SQUATTER-CONTROL keeps this
  idea; doc 05's "/squatter unlock" survives as the same act).
- Levels: background, view, control. Background means the session exists and the head is not looking at it;
  view means the head views it (`head.view`) and receives its stream; control means it holds the lock.
  `/assume` steps up one level; `/release` steps down one. Control returns to the holder when the controller
  drops, after a grace period (decision 13; for example 30 seconds). Doc 05's `head_lock_idle` (10 minutes)
  remains as the idle release of a controller that is attached but silent.
- No client in control means the holder is. A single-user relay runs your relay-side scripts. A multi-user
  relay has no player scripts. The relay's own terminal is a head like any other (05); the primary-head
  rule of 05 and 25 5.3 no longer decides who runs game effects (it still decides the NAWS size). Typing
  at the relay's terminal does not take control by itself (the plan's rule; the doc 05 rule it replaces made
  the first local head the scripts focus).
- Observers may type depending on role and setting. A phone with no scripts may leave automation on the relay.
- The lease (controller, observers, level, last heartbeat) travels through a restart (document 36). A restart
  does not start the grace period.

## 3. Scripts, split by effect

- Display effects (gag, hilite, substitution, sounds, widgets, layouts): run on every rendering client for its
  own view. This is doc 05's rule for display-only work, unchanged.
- Game effects (anything that sends or changes shared state): run only for the controller.
- Connection upkeep (reconnect, keep-alive, logging, login after a reconnect): the holder's job. A
  client-owned world opened on a relay needs a login rule (document 36, section 6): a write-only secret at
  open for a single-user relay, a client-sent login on the multi-user relay, and a stated owner for
  re-login after a holder-side reconnect.
- Typed input and aliases: run on the typer's side.

What this changes in code: doc 25 5.3 says every rendering client runs its own packages and automatic
sends go out only from the scripts focus. That stays for display effects. "The holder pauses its own game-effect
scripts while a client controls" is new: today wpmu's triggers always run (`ext.go:75`). The pause is defined per
script kind above, and recorded in 25. The web client's player scripts run in the tab (`webtf.go`); when an
admin takes control the tab must pause its game-effect scripts or both send. Today the bridge closes the old
socket on a takeover (4001), so the player loses the view altogether, which contradicts "drop to observers".

## 4. Heads, observers and mirrors

- Single-user relay: ext.head heads. Control by `head.lock`. Observers are the other heads.
- Multi-user relay: pipe sessions have no engine, so observers need bridge fan-out (document 36, section 3).
  A browser attached as a viewer sees the stream; a typing observer sends line-atomic input.
- A mirror (document 36, section 8) is a different thing: an admin's private view of a pipe session, drawn
  by the admin's own engine. It is not an observer head of the player's session.
- Default controller on multi-user: the player's own client. The web client's automatic take-over of a game
  this browser has not seen, on page load (`take: first && !seen.has(g.id)`, `held.ts:178`), is a control
  change on every load. It becomes an explicit setting under "control on attach" (decision 12), so a page
  load does not send "control has moved to another client application".
- The accessible shell's "Reconnect automatically" and start-up autoconnect attach to a held session first.
  Only the controller, or the holder, reconnects. Two desktops auto-connecting one relay world do not
  double-connect.

## 5. Command names

- `/control` is a TinyFugue builtin (gtfparser `tfnames.go:12`; gtfparser registers a placeholder that fails
  loudly, `registry.go:33`). It is not used.
- `/assume` and `/release` are the commands (decision 11). `/release` already has a meaning in
  SQUATTER-CONTROL.md (take a grant from a device), next to `/takeback`, `/allow` and `/deny`; that design is
  unbuilt and is superseded, so the document is rewritten, not aliased. Neither name is registered in gtfparser
  or wpmu today (searched).
- `/assume` and `/release` take an optional session. Without one they act on the foreground session.
- Status is shown by `/relay who` (built: `internal/client/squatter.go:791`, `squatWho`), the status line and
  a tab badge. Not by a new `/control`.
- The accessible shell needs a spoken equivalent of the badge and a key to ask "who has control".
- Desktop routing: `/assume`, `/release`, `/listsockets` and `/fg` are not client-level commands, so typed in
  a relay tab they go to the relay (`front/remote/route.go:35`; its local list is at `:37`). A routing table
  fixes which are local and which remote, in a relay tab and in the console. Proposed: `/assume` and
  `/release` typed in a relay tab act on that session's control on that relay; typed in the console they
  act on the foreground session; `/fg` in a relay tab moves the desktop's tab, not the relay's foreground;
  `/listsockets` in a relay tab lists the relay's sessions. To be confirmed when the desktop's phase 5 starts.

## 6. The CONTROL hook

- A TF hook `CONTROL` fires on each level change for a session the player's scripts can see, with the
  session, the new level and the actor kind (client, relay, admin). It follows the pattern of `SQUAT_CONNECT`
  and its siblings (optional hook events enabled by a client that serves remote peers). It replaces
  SQUATTER-CONTROL's `SQUAT_CONTROL`, which was never built.
- Needs a gtfparser release (client-defined hook events; the RELAY_* hooks of the platform plan wait on the
  same thing and are not built, `RELAY_CONNECT` appears nowhere in wpmu).

## 7. Admin access on a multi-user relay

- Privacy wall: the relay's scripting never sees a player's stream. Player bytes stay in the Go core. The
  operator's scripts see only metadata through /listsockets and the relay's event sink. The sink is a write map
  to the database, not a TF hook, and its `Event` has no byte or idle counts (`internal/relay/events.go:16`).
  Either extend it, or say /listsockets is the interface. `/listusers`, which the plan names, does not exist in
  wpmu today (searched).
- `/assume <user>` steps the admin's wpmu into that player's context. /listsockets, /fg and the world list
  then show only that player's sessions. The player's saved world list is encrypted and unreadable, so only
  session labels and addresses show. Whether the operator may also see the player's world names, or only
  owner, address and label, is decision 4.
- A mirror session is fed from the relay's history and then live, drawn by gtfparser, under the exclusion list
  of document 36. No telnet replies, no sends.
- `/assume` works only when typed at the keyboard, never from a script or remote control. The guard is
  `tf.PlayerTyped`, as `/relayadmin` uses it (`internal/client/relayadmin.go:38`).
- `/assume` again takes control of the foreground session; `/release` steps back; `/release` at view level
  leaves the context and tears down every mirror.
- Refused on: guests' sessions with no history (a mirror would start empty;
  allowed to view live only), games whose catalog flag forbids it (decision 18).
- Several admins may view; one holds control. If the controlling admin drops, control returns to the holder
  after the grace period. Whether the player may `/assume` it back while an admin holds it: decision 15.
  Two `/assume`s racing (the player's device against an admin, two admins): the plan says the last explicit
  request wins, with decision 15 deciding the player-against-admin case.
- `/assume` on a held session (no player attached): output goes to the mirror and the session's buffer
  keeps filling as before.
- Echo-off input is masked in the view (document 36 and 37). The game sees the player's address while an
  admin types: with PROXY or xff forwarding the game was told the player's address once, at dial
  (`bridge.go:142`), and may treat an admin's commands as the player's. This is stated in the admin
  prompt and per catalog game (decision 18).

### 7.1 Admin identity and audit

No admin identity exists today. `/relayadmin` is allowed only when the operator typed it at the keyboard or a
start-up file ran it (`relayadmin.go:38`); remote admins are SWP paired devices with roles, or users of the
HTTP admin API from the users file. The platform's admin surface is the web `/admin` page, which kicks by
session (`017_moderation.sql`). The plan says capabilities live in the accounts database, which needs:

- The admin signs in at the relay with a GoTrue token or a users-file account. Under `relay_auth=jwt` the
  relay terminal has no GoTrue identity today; a token is entered at the relay.
- Capabilities come through a map role (decisions 4 and 6 of the platform plan): the relay asks a map, not a
  fixed Go call. Separate capabilities for view and for control, per admin. They are not granted to the
  admin group by default; migration `002_core.sql` granted the group only the capabilities that existed then.
  Which admins hold them is a privacy choice the owner makes (decision 4 and 16 apply).
- Each step (assume, release, view, control) calls a database function that writes the audit row in the
  same transaction and fails closed: if it fails, the step is refused. `audit.events` is written only by
  the database's own functions (platform plan 5.8). The relay's local-buffer pattern is not used for this,
  or viewing would be possible during an outage and audited later or never.
  Decided: `release` and the admin's `leave` are the exception. They act first and are audited after, best effort,
  because ending one's own access must never be held back by a failed audit write. View and control stay audit-first.
- Optional reason on each step (decision 16).
- The web admin page offers View and Take control beside Kick, with the reason required (built).
- Guests have no account: the audit target is the guest subject; guests get notices live and in history only.
- Excluded from limits, heartbeat counts and idle activity (document 36, section 9).

## 8. Activity notices

Sent to the player, in every mode, whenever anyone other than their current client changes a session's
level. The wording is in TF's `%` style and never names a device or machine of its own accord (section 8.1
adds the one optional exception, the name the player chose):

    % Session activity has moved to Relay1 foreground.
    % Relay1 has assumed control of your session.
    % Relay1 has released control of your session (still viewing).
    % Session activity has moved to Relay1 background.
    % Session control has returned to your client.
    % Another client application has taken control of this session. Type /control take to take it back.
    % Relay1 (the relay) now controls this session: its scripts run there. Type /control take to take over.
    % Session control has returned to Relay1 (your client stopped answering).

The "another client application" notice goes only to the client that held control and lost it to another
client; "Relay1 (the relay) now controls this session" is what a client that lets go of control (or is closed
while holding it) makes for the others. A client that never held control is told neither, and a client does
not show them again when it replays the history at its next start (a replayed record is shown only to the
connection that was its previous holder; the head id is per connection, so a relaunch is not).

"Relay1" is each client's own label for that relay. The relay cannot know what each device calls it
(`Squatter.Name` is what each device typed at pairing, waypointmu-client `internal/attach/attach.go:318`), so a
text notice from the relay would show the relay's own name. Notices are therefore structured control records
(actor kind, holder id, level change) that each client renders with its own label. Decision 17 says whether the
admin account is named as well as the relay; the wording above names only the relay.

- Protocol fields that name a display (`head.scripts` `by`, `control.state` `deviceName`) stay on the wire. A
  client must not print them in these notices. The existing dropped-send notice (`local.go:443`) is replaced
  by the new notice.
- Notices are control records, not game bytes, so the game cannot fake them. Relay messages such as `Wall` are
  made control records too (document 36, section 10). A record is its own frame kind on the pipe and its own
  entry kind on SWP; it is stored in the history with the time (document 37).
- Each client renders them with its own relay label, exempt from the speech filter and from verbosity, through
  the native announce path (`app_announce.go`, `a11y/nativeAnnounce.ts` in the desktop client and shared UI).
  Nothing may silence them without the player knowing: the speech filter's downloadable rules and the
  verbosity levels skip them.
- Delivery: live to every attached client; kept in history with the time; a "while you were away" summary at
  next sign-in; audit log on multi-user; guests live and in history only. The summary comes from the database:
  the player is not on the relay at sign-in and may be on another. A player can already read their own
  `log.events` rows through row-level security (`005_log_relay.sql`), which is reusable; it needs new
  `log.kinds` (`viewed`, `controlled`, `released`, `lost`) and a "since" marker per account (not existing).
  `log.prune` drops rows after 90 days, so the audit copy lives in `audit.events`.
- A CONTROL hook lets the player's own scripts react.
- A player's own scripts and packages can imitate a notice on a plain terminal and can write the status line.
  Whether a game-delivered GMCP+ package can write the status line is not verified. The status line shows
  the controller and the GUI shows a badge, which a script cannot fake (it is drawn by the client, not
  by the game's text).

### 8.1 Who took control (client kind and the player's own name for the client)

So that a displaced client can tell the player it was their own other session, the "another client
application" notice may say which client took control. Two optional fields ride on the control record
(and on `lock.changed`): `client_kind`, the class of application that acted (`desktop`, `web`, `terminal`
for wpmu, `mobile`, `relay`), and `client_name`, the name the player typed for that client. They are set
only when a client (actor `client`) made the change; a relay or admin act carries neither.

    % WaypointMU Desktop has taken control of this session. Type /control take to take it back.
    % WaypointMU Desktop (Home Mac) has taken control of this session. Type /control take to take it back.
    % Another client application (Home Mac) has taken control of this session. ...     (name, no known kind)
    % Another client application has taken control of this session. ...                  (neither: today's wording)

- The kind comes from what the client already says about itself, the application name in `hello.client`
  (`WaypointMU Client` is `desktop`, `wpmu` is `terminal`, `WaypointMU Web`/`Mobile` are `web`/`mobile`); on
  the hosted relay the web client sends `kind=` in the head's address. An unknown application has no kind. No
  second notion of client class is introduced.
- The name is the player's: a per-client setting, empty by default, sent as `hello.label` (SWP) or `label=`
  (hosted relay head). Nothing fills it in automatically; a host name or address never appears in a notice.
  The receiving relay cleans it (control characters and line breaks to spaces, 40 characters at most) and a
  client shows it as text, never as markup or a command.
- Wording is `head/control` `TextMovedBy` (and `TextRelayHoldsBy` for the relay-holds notice when the client
  that let go is named); `TextFor` renders them with a `Client{Kind, Name}`. A record without the fields (an
  older relay) or with an unknown kind and no name renders the generic wording above, so old and new peers
  interoperate; an old client ignores fields it does not know.
- `assumed` and `released` are made by the relay or an admin, which the client already has a label for
  (`{relay}`), so they name no client.

## 9. Control records, in the protocol

- ext.head gains a feature (`control`) announced in welcome. Frames: `head.assume`, `head.release`,
  `control.notice`. A client sends new frames only after the feature is agreed. On the multi-user bridge, the
  relay announces support in its auth reply; before that, no new text frame is sent, or a signed-in
  connection closes with 4401 (document 36, section 4).
- Record fields: session id, holder id, actor kind (`client`, `relay`, `admin`), from level, to level, time,
  and optional `reason` code (`stopped_answering`, `released`, `assumed`, `moved`). No device name, no
  account name unless decision 17 says so. Optional `client_kind` and `client_name` say which client made a
  change (section 8.1).
- `control.state` for plain peers is unchanged.

## 10. Edge cases the tests must cover

- Two `/assume`s racing: player's device against an admin; two admins; last explicit request wins except as
  decision 15 says.
- `/assume` while the session is held; on a guest session; on a session whose game uses MCCP (works as any other).
- Control on a pipe with observers' browsers attached: only the controller's telnet replies pass; a control
  change does not renegotiate TTYPE, NAWS or CHARSET.
- Two typing clients on a pipe: no interleaved bytes within a line.
- Admin drops while in control: control returns after the grace period; a restart during the grace does not
  create a false notice.
- Notices to a player with no attached device on a pipe session: stored as control records, shown at next
  attach and in the summary.
- A trigger on player text cannot run `/assume` or `/release` (PlayerTyped).
- A game that sends the text of a notice is not shown as one.

## 10b. What the game is told follows the controller (owner rule, 2026-12-21)

Several heads can be attached to one session, but only one render client is in control at a time, and the render
client in control decides how things work. That includes what the game is told about the display:

- TTYPE and MTTS (including the screen-reader bit 64), NAWS, CHARSET, colour depth and GMCP `Core.Supports` come from the
  head in control. Observers never contribute: an observer with a reader or a different terminal does not change what the
  game is told.
- The game is told at connect, from the head that opened the connection (the holder's configured ceiling still applies,
  `squatter_caps`). A control change does not renegotiate by itself (see 36 section 4 and edge case in section 10). When the
  game asks again (a TTYPE SEND, a GMCP `Core.Supports` request, a NAWS window change) it gets the CURRENT controller's answer.
- Everything a head can do for itself, it does itself, per head: speech filtering, stripping art and box-drawing characters,
  collapsing repeated lines, reader-friendly rewriting and colour down-conversion happen in each head, on the same stream.
  So an observer or a new controller in reader mode is served without the game's help, and a game that does tailor its
  output for MTTS 64 tailors it for the controller only.
- A head that takes control with different capabilities from the previous controller is told in its own notice line which
  display the game still believes in ("The game was told your predecessor's display; /reconnect-caps asks it again" is the
  wording to settle) and can ask the holder to send the new capabilities at the next opportunity (a setting such as
  `control_caps=connect|ask|follow`: connect = as at connect, ask = answer the game's next request with the controller's
  values (default), follow = also announce through GMCP `Core.Supports` / MSDP when control changes, for games that listen).
- Single-user relay and multi-user relay follow the same rule; in multi-user mode the controller is always one of the
  player's own devices (an admin who takes control does not change what the game is told: the player's capabilities stay).

Owner decision (2026-12-21): what the game is told is decided ONCE, at the initial connect, from the render client that
opens the connection; a player who needs reader support will normally have it on in the client they connect with. Changing
it mid-session is a best effort for games that support it (mechanisms 2 to 4 below), never required. Which games and servers
do support it is being checked in CobraMUSH and the local reference servers (report to follow in docs/design/DECISIONS-OPEN.md).

### Do games accept a changed display mid-session?

Mostly not, and the design does not depend on it. MTTS (TTYPE, and the MTTS variable of NEW-ENVIRON) is a connect-time
handshake: a client announces it when the server asks, and a client does not send it unsolicited. TinTin++, written by
the MTTS author, builds the value at the moment it answers and sends it only in reply to the server's TTYPE SEND or its
NEW-ENVIRON request; it does not push a change when its screen-reader setting changes (read in its source,
`telopt_client.c`, `get_mtts_val`). Whether a game ever asks again after login is the game's choice (not verified for
any particular game; most are understood to read it once). NEW-ENVIRON allows an unsolicited INFO update when a value
changes; whether any server acts on one is not verified. So, in order of reliability:

1. Each head adapts the stream for itself (speech filtering, stripping art, collapsing repeats): always works.
2. A per-world pair of settings that send the game's own setting command when this client gains or loses control as a
   reader (for example a CobraMUSH `@set me=SCREENREADER` / `@set me=!SCREENREADER`), driven by the CONTROL hook:
   `control_reader_on` and `control_reader_off`, empty by default (names to settle).
3. Answer the game's next TTYPE or NEW-ENVIRON request with the controller's current values (`control_caps=ask`, the default).
4. Optionally send an unsolicited NEW-ENVIRON INFO (`control_caps=follow`): harmless when ignored.

## 11. Open points this document does not close

- Whether `/assume` in a desktop relay tab acts on the relay's control or the desktop's (proposed above).
- Which of doc 05's rights survive for devices that are not admin (proposed: operator may take control of a
  session it may type in).
- Whether an admin's `/assume` needs the catalog flag even for a single-user relay (it does not apply there).

## 12. What this supersedes, when accepted

- Doc 05: "Focus for scripts", the "Takeover: an exclusive lock, not a mode" section and its rights table's
  "Exclusive lock" row; and the paragraph "Attached worlds' scripts run on the display" where it assigns
  automatic sends to the primary head.
- Doc 25 section 5.3: the bullet "Several displays" (automatic sends only from the primary head or lock
  holder), and "Relay packages are managed on the relay" stays.
- `docs/SQUATTER-CONTROL.md`: the whole document (modes, commands, `SQUAT_CONTROL`, wire additions).
- `docs/SWP-GTF.md`: section 9 (`control.*` for extension peers) and section 10's "Exactly-once rule" as it
  concerns who executes.
- tf-squatterd `control.set` and `squat_takeover=ask`, for clients and relays we build.
