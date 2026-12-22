# 35. Worlds and sessions: one identity model for every mode

Status: proposed 2026-12-21, awaiting the owner decisions listed in DECISIONS-OPEN.md (this document
depends on 1, 2, 3, 4, 9, 10 and 20). Nothing here is built unless a sentence says built. It is the
first of six contract documents, 35 to 40; the plan they come from is "One world and session model
across every mode" (revised after code review).

Code references are to these checkouts: wpmu b629f5b, waypointmu 8901489, waypointmu-client 7d2d984,
gtfparser 6bd5ab5, waypointmu-web 5f1565c, waypointmu-account (one commit). A path with a name only
(`app/engine/session.go:80`) is in waypointmu.

## 1. The problem, from the code

One game has many names, and names are the keys of almost everything:

- The engine's session id is the TF world name: `func (s *session) id() string { return s.world.Name }`
  (`app/engine/session.go:80`). Scrollback, scripts, pins, grants, layouts and packages follow the name.
- A relay invents a name for every ad hoc connect. `adhocWorldName` (wpmu `internal/client/squatter.go:549`)
  sanitises the name the client sent and, while a world of that name exists, tries `name-2`, `name-3`.
  It checks only the name; it never looks the address up and never reuses an earlier temp. That is
  "trek-2".
- A relayed game has three more names: the package key `host:port @relayName` (`pkg/mpkg/relayworld.go:20`),
  the tab id `@<relayId>/<relaySessionId>` (waypointmu-client `internal/attach/ids.go`) and the relay's
  own world name. Relay session ids change on every reconnect.
- The desktop's world id exists only in `client.json`, keyed by TF name. `reloadWorlds`
  (`app/config/store.go:203`) mints a new id for any name in `worlds.tf` it does not find in
  `client.json`, so a rename made by wpmu in the shared `~/.wpmu`, or by hand, silently gives the world
  a new id.
- gtfparser has no world id at all (`worlds.go`); `Rev` is a change counter. Temp worlds send no
  "world" notification when added or dropped (`worlds.go:290`, `:308`).
- The web client already has ids: the `-i` switch of /addworld (waypointmu-web `internal/webworlds/webworlds.go`),
  but a world without a stored id gets `"w-" + name` (`webworlds.go:310`), which is never written back
  (`:363`).
- The lists disagree. /listsockets reads one client's session order; /listworlds hides temp worlds;
  the relay book, the relay's peer list, widgets, remote control, history and the Package Manager each
  read something else.

## 2. Words

- Holder: whatever keeps the game connection and its history. A direct client, a single-user relay
  (wpmu with the squatter on), or the multi-user relay's bridge.
- Rendering client: the window or terminal that draws the game.
- Book: a saved list of worlds, owned by one person or one relay.

## 3. The world record

A world record has:

- `id`: opaque, immutable, never reused, never derived from the name. Proposed form `w_` plus 12 random
  characters. It is the key of every per-world store (document 39).
- `name`: a label. Unique in its book, compared with one case-folding function, free to change. A rename
  changes this field and moves no data. TF's name stays as an alias for typed commands.
- `address`: host, port, TLS. The lookup key for "same game"; never identity.
- `login`: character name and (never in a list) a secret, see document 36 for logging in through a holder.
- `kind`: saved or temp.
- `book`: the owner, either this computer's book or a holder id.
- `link`: optional, see section 5.
- `catalog`: optional global catalog id.

Who mints ids:

- The client's book mints the ids of its own worlds. The relay never mints ids for another person's
  world. A relay's own book mints the ids of its own records.
- Ids are written into the shared world file first, before anything is re-keyed (document 40). The
  desktop's loader must match by persisted id and never re-mint for a renamed world (decision 9 chooses
  the spelling: the /addworld `-i` switch the web file already has, or a /worldset line).
- Web worlds whose id is the derived `w-<name>` get real ids in the same migration.
- On import, an id that collides with one already in the book is re-minted (a WORLDFILE shared with
  stock TF can carry duplicates).

Temp records:

- A temp record lives while any session of it exists. Saving it keeps its id and its history; the
  engine today clears `Temp` on rename (`gtfparser worlds.go:424`), which is the same act.
- Temp worlds must announce add, drop and promotion to the registry (an engine change, phase 2).
- Decision 2 says whether a temp relay world is saved automatically after a login or on the player's choice.

## 4. The session record

- `id`: minted by the holder, opaque, immutable, never a name. On the multi-user bridge this is today's
  `sid`. A bridge session has three values now: `key` (`sub:<sub>|<device>|host:port:tls`, changed by
  `adopt`, wpmu `internal/relay/held.go:224`), `id` (the first key, never updated, `bridge.go:442`) and
  `sid` (random, used by players, events and moderation). `Sessions()` reports `id` (`bridge.go:1092`)
  and `KickID` looks it up in the map by key (`bridge.go:1164`), so `/relayadmin kick` finds nothing
  once another device has adopted the session. That is an existing bug the registry fixes by making
  `sid` the one id; `key` and `device` become attributes.
- `world`: the holder's own world record id, or explicitly none plus an address (a quick connect).
- `owner`, `holder`, `state`, `label`, attached heads, `since`.
- `kind`: engine, pipe or mirror (document 36).
- On the wire a session carries the holder's own record id in a new optional field, with a feature flag,
  additive to SWP v1 (`SessionInfo` has no world id today, `swp/proto/proto.go:262`; the relay's world
  book carries only the name, `swp/wire/msgs_worlds.go:48`). Old relays and clients use the name path.
- Each client maps the holder's record id to its own record through its links. It stores the result in
  a second field (`localWorldId`), not in `worldId`: 22 files of the shared UI read `session.worldId` and
  assume it is a local world id (theme, echo, extensions, Edit world, TLS prompt, SessionSettings,
  rename, and reconnect). Relay sessions have no `WorldID` today (waypointmu-client `internal/attach/conn.go:647`)
  and `SetSessionWorld` refuses them (`internal/app/app_worlds.go:36`). Setting `worldId` on a relay tab
  would change reconnect (from `engine.reconnect(session.id)` to a world connect) at the same moment as
  theme and login. The consumer audit starts with reconnect.

## 5. Holder id and links

Holder id:

- A stable id the relay announces in its hello. New, additive.
- Fallback: the pinned TLS fingerprint (`app/config/types.go:137`).
- There is no such id today. The desktop mints `"sq" + NewID()` for each pairing (waypointmu-client
  `internal/attach/attach.go:318`); "pair again" keeps it, "forget" then "pair" mints a new one. That
  id stays as a local alias.
- Forget then pair again, and pairing the same relay twice, relink by announced id or fingerprint.
- Device keys belong to the client (ed25519), not the relay.

Links:

- One way: from a local world to a relay record, as holder id plus record id. The relay is not told the
  client's ids.
- Unlink clears the link and moves no data. Forgetting a relay marks its links broken and deletes
  nothing. A relay world deleted on the relay leaves the local world and its data, with the link
  marked broken and an offer to unlink or relink.
- Link rule while the relay is offline: a link is made or converted at the next attach, never by a
  one-shot job that needs the relay online (document 40).
- Several local worlds pointing at one relay record: decision 3. Today World manager Duplicate copies
  `via` and `relayWorld`, so it happens now.
- The three existing local-to-relay relations convert by their own rule, lazily:
  - a shortcut (`Via` plus `RelayWorld`, a name): look the name up at the next attach, store the record id;
  - a plain via-relay world (`Via` only, which sends host, port and name and so makes trek-N): on the next
    open, find or create the relay record as in section 7 and store the link from the reply;
  - a relay-group world with no local record: no conversion; per-world client data sits under the holder's
    record id until the player saves a local world and links it.
  This reverses doc 27's "keyed by the address, not the name" (decision 20).
- A world id never authorises anything. Admission and limits key on the catalog's host:port and id.

Catalog id:

- The catalog id and the relay's offered-world id are one value with the platform recipe: `api.relay_world`
  returns `core.catalog_worlds.id::text` as the worlds map `id` (waypointmu-account
  `db/migrations/005_log_relay.sql`, `api.relay_world`). On a standalone relay it is whatever the
  operator's JSON says.
- It is a separate optional field. It is never a key. A local record and a relay record may carry the
  same catalog id, which only means "same game" for display and search.
- The resolver looks it up by address through `api.relay_world`, not by downloading the catalog (the web client
  pages through up to 20 pages of the catalog today, `webui/src/platform/games.ts:112`; not changed here).

## 6. The join tag, and what it is not

- The `&as=` tag stays an opaque tag, character first, so two characters at one address never join.
  Today it is the first 16 bytes of an unsalted SHA-256 of `character:<char>`, else `world:<name>`,
  hex encoded (waypointmu-web `internal/webtf/webtf.go:61`). The relay reads it only to decide whether two
  dials may share a game (wpmu `held.go:196`).
- Two defects the contract fixes: a tag over 128 bytes becomes empty (`held.go:179`) and an empty tag
  matches any game (`held.go:201`). A longer tag is refused. A missing tag from an old client joining a
  game opened for another character is a known compatibility limit; the contract says so rather than
  hide it.
- The world id travels in a separate optional field the relay stores and returns in the `?sessions=1`
  list. That list carries only id, host, port, tls and since today (`held.go:48`).
- Optional hardening, suggested by the web review and not part of the plan: salt the tag with a
  per-account secret from the synced home area, so the relay cannot link sessions across days or
  reverse a character name by dictionary. Needs an owner yes if wanted.

## 7. The resolver

One resolver, at the edge. Names are aliases resolved once. Today four places each derive identity:
`engine.resolveWorld` (`app/engine/world_resolve.go:21`), history (`history.go:411`), packages and library
code (`SafeWorld`), and the relay's `Local.key`. Each must call the resolver.

Opening a world, in order:

1. the world's link;
2. exact id;
3. catalog id;
4. address plus login. Only this step is a guess. It is offered, not applied, unless exactly one record
   matches (decision 1).

On a relay the same order applies to its connect request, which today decides by name only:

- by record id, else by exact address and TLS among non-temp records, else a still-live temp of the same
  address, else a new temp with a minted id;
- the reply returns the record (id, name, temp) in `session.created`; the client writes the link from it
  unless the player opted out;
- if the preferred name is taken the temp is labelled "name (2)"; its id does not change across
  reconnects of that record.

A second open of a live world attaches to it. A new connection is made only when the player asks for
another. When the world is live on relay A and the player opens it direct or via relay B, the resolver
attaches to A and says where it is; opening it elsewhere needs an explicit "open here instead".
(Proposed; the plan leaves this case open.)

Start-up autoconnect and the accessible shell's auto-reconnect go through the same rule, so two desktops
that autoconnect one relay world do not make two connections (today `OpenWorld` always asks the relay for
a new one, `internal/attach/attach.go`, and the web client's `held.ts:178` takes over an unseen game on page
load; control is document 38).

## 8. Tab identity and script context

- Tab identity is holder plus world id plus ordinal. It is an extra stable field for layouts, tab order
  and persistence, not a replacement for the session id in the API. UI calls stay keyed by session id; the
  UI already moves a tab on reconnect.
- Ordinal rule (proposed): the holder numbers the live and ended sessions of one world from 1 in the
  order they were opened; a reconnect of ordinal n keeps n; closing tab 1 does not renumber tab 2.
- Script runtime context is keyed by holder plus session (or ordinal), not by world id plus holder. Today
  one `attWorld` exists per `host:port @relay` key (`app/engine/attached.go:64`) and a second session "moves"
  the window to whichever reported last, so two characters at one address on one relay share one
  interpreter world.
- The relay world key `host:port @relay` stays as an alias for one release. Scripts that scope by
  `-w"host:port @Relay"` or read `${world_name}` see the alias.

## 9. /listsockets, /listworlds and the rest of the lists

- /listsockets lists every connection its holder has. /listworlds lists the books the viewer owns.
- Today /listsockets reads one engine's session order (wpmu `hosts.go:168`). Which engine the shell is on
  decides the answer: a plain `wpmu` terminal is a doorway to its own background engine, and a headless or
  second instance is a separate engine. Not verified as the cause of the empty list seen in the field.
  The "doctor" command of phase 0 lists engines, holders and sockets so the cause can be read off.
- In a desktop relay tab /listsockets is not a client-level command and goes to the relay
  (its local list is `front/remote/route.go:37` and does not include it); in the console it reads the desktop's own engine. The routing table for
  both is in document 38.
- Pipe sessions are not sockets that scripts can /fg, `/send -w` or /dc. They appear only with a flag
  and only to a caller whose role allows it.
- Every list surface returns the same set for the same viewer. Surfaces to cover in the conformance
  test: /listsockets, /listworlds, the relay book, the relay's peer list, widgets, remote control
  (`internal/client/remotectl.go`), notify-click, `gmpp.session.list` (which drops relay sessions,
  waypointmu-client `internal/app/app_gmpp.go:47`), SessionSettings' record lookup and the Package
  Manager's world list.

## 10. Compatibility rules

- The default output of /listworlds and /listsockets does not change. Temp entries, kind, owner and
  world-id columns come behind new flags (decision 10). The flag letters are not chosen here.
- The compatibility gate's baseline is gtf at `dc4b40a` (wpmu `testdata/compat/README.md`). The goldens
  `saveworld.tf` (which runs `/listsockets` and `/listsockets -s`, `cases/saveworld.tf:41`) and the
  `listworlds()` count in `worlds.tf` would break if columns were added. New cases for the new flags are
  recorded against the baseline as `client_*` cases, so no deviation line is needed.
- Old clients and relays that send only host, port and name keep working through the name path. A new
  client sends the new fields only after the relay announces support (document 36, protocol versioning).
- `/control` is a TinyFugue builtin (gtfparser `tfnames.go:12`) and is not used for anything here.

## 11. Guards

- An architecture test: nothing outside the registry reads the old maps (document 36).
- `/registry verify`: every session has a valid world id or is explicitly bare; every per-world store key
  exists; no two names fold to one. gtfparser gets `Verify()` for sockets whose world is not in its
  database and state keyed by names that match no world.
- One registration point for per-world stores. `worldRenamed` (wpmu `internal/client/worldrename.go`) is
  today the only census of what is keyed by world; every new keyed map is a missed line in it.
- A property test of random open, rename, delete, reconnect, restart, assume and release sequences.

## 12. Engine work this depends on (phase 2)

All in the shared core, per the one-shared-core rule:

- A persisted world id on gtfparser's `World`, returned by `Worlds()`, `World()` and `Sockets()`.
- State keyed by id or migrated on rename and delete: world-restricted macros, triggers, hooks and procs,
  `more`, `prompts`, `echoOff`. Today rename migrates only `echoOff` and `more` (`worlds.go:430`) and
  macros keep the old name.
- Events for temp worlds and for socket add, remove and state change.
- One owner of "current world" (today `db.cur`, the host's foreground, and `WorldInfoHost`).
- A name-allocation call so peer-opened sessions are born in the database.
- One case-folding function for every per-world map.
- A no-send socket flag (document 38).
