# 40. Migration

Status: proposed 2026-12-21, awaiting the owner decisions listed in DECISIONS-OPEN.md (this document
depends on 1, 3, 9, 20). Nothing here is built. It orders the changes that documents 35 to 39 need, so that
nothing is re-keyed before the ids it will use are written down.

The rule behind every step: ids first, then aliases, then re-keying, then retire. Each step ships alone and
leaves old data readable. No step moves published tags.

## 1. Ids into the world file first

This is phase 0, before any re-keying.

- Every world in `worlds.tf` gets an id written into the file. The spelling is decision 9: the `-i` switch of
  `/addworld`, which the web world file already uses and reads (`webworlds.go`, and the older /worldset form
  it still reads), or a /worldset line. Either way stock TinyFugue ignores what it does not know; not
  verified for the `-i` switch against stock TF.
- Existing ids are kept, not replaced. A desktop world's id in `client.json` (`app/config/store.go:133`) is
  written into the file as it is, so `w-<id>` command history files, keychain entries and per-world client
  fields stay valid. Worlds that only wpmu has get new ids. Web worlds whose id is the derived `w-<name>`
  (`webworlds.go:310`, never written back, `:363`) get real ids, and the browser-only keys that carry the old
  id (`scrollback:<worldId>` in `store.json`, `scrollback.ts:15`) are re-keyed in the same step.
- The desktop loader is fixed first. `reloadWorlds` (`store.go:203`) reads each world's name from the file and
  mints a new id for any name it does not find in `client.json`; it then drops the old entry. After the fix
  it matches by persisted id, so a rename by wpmu in the shared `~/.wpmu`, or by hand, keeps the id and the
  data keyed by it. This is a live bug today, not only a migration step. A world line with an id the book
  already has under another name is a rename; one with an unknown id is a new world.
- The importer re-mints an id that collides with one already in the book. A world file shared with stock TF,
  or an exported file (`SaveWorldToWorldFile`, `SaveWorldLine`) imported back, can duplicate ids.
- wpmu's `/renameworld` and `/addworld` write the id. gtfparser carries it on `World` (document 35, section 12);
  until it does, wpmu keeps ids in a sidecar the loader also reads. Whichever is chosen, there is one
  writer per file.
- Verified by test: rename in wpmu with the GUI closed, rename with the GUI open, hand edit, deleted and
  recreated name, a file restored from backup.

## 2. Gate the shared folders

The GUI and an interactive wpmu share `~/.wpmu`: `worlds.tf`, `panel-layouts/<world>.json` (one file with
`gui` and `tui` lists, `app/engine/panels.go`), `ui-layouts/<world>/`, `db/<world>/`, `mudlet/<world>/` and the
`packages/` folders. They pin different versions of the engine today (the GUI and wpmu both at v0.4.4 by `go.mod`,
the engine checkout at v0.4.5-beta.1). If one re-keys a folder to ids, an older copy of the other keeps writing
name-keyed folders beside it.

- A marker file in the data folder (proposed name `layout-version`) records the layout generation and the
  lowest program version allowed to run migrations. A program migrates only when it is new enough and the
  marker allows it; an older program that finds a newer marker warns once and does not write per-world
  folders (it still reads them).
- Copy, never move, for one release. The id-keyed folder is created and filled from the name-keyed one; the
  name-keyed one stays, and both programs read both. When both exist and differ, the newer modification
  time wins and the choice is logged. Phase 7 removes the old keys.
- Aliases work in both directions for one release: a name resolves to its id, an id to its old name keys.
- "GUI and wpmu pinned to different module versions on one shared `~/.wpmu`" is a test in the cross-mode
  matrix.

## 3. Aliases

- Name to id, for typed commands and for TF scripts: `-w<name>` macros and triggers keep naming the old world
  (as in tf), the registry resolves the name; `${world_name}` is unchanged.
- Package key `host:port @relay` to the new key (holder id, world id or ordinal). It is not reversible by rule:
  it carries the relay's display name, which is not unique and changes when the relay is paired again (doc 27
  "Deviation"); the host is lower-cased but the relay name is not (`relayworld.go:20`); `ParseRelayWorld`
  rejects names that contain " @"; two local worlds at one address (two characters) cannot both inherit it.
  So the migration builds a table from `client.json` (relay name to its `sq...` id, `squatters`), asks on
  ambiguity, and lists every unmatched `@<relay>+<host>+<port>` folder instead of dropping it.
- The old `host:port @relay` TF world name stays an alias of the new runtime key for one release
  (document 35, section 8).
- `squatters[].Dismissed` (`types.go:139`) holds relay session ids. If session ids change shape, the old ones
  no longer match and closed ended tabs would come back once. Carry the old ids as aliases for one release,
  then let them expire.
- Relay ids: the desktop's `sq...` ids stay as local aliases of the announced holder id (document 35,
  section 5); a forgotten and re-paired relay relinks by announced id or fingerprint.

## 4. Link conversions, lazily

Done at the next attach to each relay, never as a one-shot job, because a relay that is offline during the
migration leaves shortcuts unconverted otherwise.

- A shortcut (`Via` plus `RelayWorld` as a name): look the name up in the relay's book at attach, store the
  record id as the link, then drop the name. A relay that no longer has the world leaves the shortcut as a
  broken link, not a deleted world.
- A plain via-relay world (`Via` only): on the next open the relay matches by exact address among its
  non-temp records, else a live temp, else makes a record; the reply's record id becomes the link unless the
  player opted out (decision 1 decides whether it is offered or applied). This ends trek-N.
- A relay-group world with no local record: nothing converts. Its client data sits under the holder's record
  id.
- Several local worlds that point at one relay record: converted as decision 3 says (forbidden, or Duplicate
  drops the link).
- The rename-follow code (`relayWorldRenamed`, `app_relayworlds.go`) is removed once links are by record id.
- This reverses doc 27's "keyed by the address, not the name" (decision 20).

## 5. bufstore schema change

bufstore is keyed by world name (`buf_worlds (id, name UNIQUE)`, `bufstore/store.go:147`; `Rename` at `:356`),
so history keyed by world id needs a schema migration. It is listed with phase 2 or 3, before any client
writes id-keyed history.

- `SchemaVersion` 1 becomes 2. Version 2 adds a `key` column to `buf_worlds` (the world id, or the legacy
  name for a world that has no id), and per-line `session` and `session_seq` columns (nullable, for the
  squatter's resume sequence, document 37).
- Migration at open: for each `buf_worlds` name, look the name up in the world file; if it has an id, set
  `key` to the id; else keep the name and mark the row legacy. Names that no longer exist stay legacy until
  the player clears them. Lines are not rewritten.
- A copy of the file is made first (`<file>.pre-schema2`). The file refuses to open under an older program
  (the existing check already refuses a newer schema, `store.go:180`), so the step is one way; this is
  said in the release notes. Each kind of wpmu has its own file (`wpmu.sqlite`, `headless.sqlite`), and the
  desktop has none, so there is no shared-file skew.
- `Rename` stays for legacy rows; for id-keyed rows a rename of the world changes nothing in bufstore.
- The squatter's sequence numbers are written into new records; old records have none and replay by world
  sequence as today.
- Command input history (`client-history/`, `w-<id>` or `h-host:port`) is not bufstore. It stays keyed by
  world id alone, shared by direct and relay use, which is the plan's "per-world data keys on world id".
  Scrollback is keyed by the holder's world id plus the session. The storage map names both. The one-time
  legacy merge from `h-host:port` into `w-<id>` stays limited to addresses that only one saved world has
  (`addrUnique`, `history.go:358`); two characters at one address stay split by name.

## 6. Pin order

Engine and shared module changes are tagged and pinned in this order. Published tags are never moved.

1. gtfparser (now v0.1.1): world id on `World`, per-world state keyed by id or migrated, events for temp worlds
   and sockets, one current-world owner, name allocation, the no-send socket flag, one fold function,
   `Verify()`, the CONTROL hook event. Tag.
2. waypointmu (engine and shared module; checkout at v0.4.5-beta.1): persisted ids, the loader fix, additive
   wire fields behind a feature flag and a versioned browser protocol, holder id in hello, session world id, one
   resolver, `head.lock`. Pins the new gtfparser. Tag.
3. wpmu: registry, bridge under the contract with fan-out, spill, mirrors, restart carrier, admin identity and
   audit, read-only compatibility flags. Pins waypointmu and gtfparser (now v0.4.4 and v0.1.1).
4. waypointmu-client (pins waypointmu v0.4.4 and gtfparser v0.1.1 today) and waypointmu-ui-common: the source
   interface, links, `localWorldId`, command routing, the desktop spool, notices, the UI consumer audit.
5. waypointmu-web (pins waypointmu v0.4.2 and gtfparser v0.1.0 today, two releases behind): a re-pin, the
   versioned protocol, notices, its own id minting. Engine-side changes reach it only after this re-pin, so the web
   client is named in the pin order rather than left to catch up. Not before step 2 is tagged.
6. waypointmu-account: history tables and functions, sealing keys, expiry prune, account deletion, the `lost`
   kind; migrations by name through `ops.migrations`.
7. Phase 7: retire the old keys (name keys, `host:port @relay`, the doc 27 rename-follow code).

The product tag and the engine tag are different lines (engine v0.4.x, product v0.4.1-beta.N). Realigning
them is a separate task and is not done here.

## 7. Order of phases, and what each leaves working

- Phase 0 (stabilise): ids in the file, loader fix, doctor command, relay matches saved worlds by address and
  reuses temps, connect reply fixed, one restart path with a relay carrier, "Save as world" and relay-tab rename
  fixed. Nothing is re-keyed.
- Phase 1: these documents. Review, then each code owner.
- Phases 2 to 6: engine, shared module, wpmu, clients, platform, each as in section 6.
- Phase 7: retire.

Each phase is shippable alone: a client that sends nothing new is served by the name path, and a relay that
announces nothing new is spoken to with the old frames.
