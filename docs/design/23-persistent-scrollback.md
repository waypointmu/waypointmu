# Persistent scrollback

Every world's output as objects on disk, so history survives `/restart`, a display that detaches
and comes back, a crash, and (when wanted) a normal quit and start: in full colour, with working
links, with what was gagged and hilited as it was shown, and with each display's unread position.

Status: built (engine `bufstore`, `front/remote` carry and span extension; wpmu wiring). Open
decisions for the owner are at the end.

## What was losing history (investigation, December 2026)

Reproduced with wpmu's real-exec `/restart` harness (`internal/client` proc tests: a fake game, the
squatter on, a paired SWP client and an `ext.head` link as the WaypointMU Client uses) and checked
against the Evennia test game.

| Path | Before this change |
|---|---|
| wpmu's own screen across `/restart` | Text and colours survive (the `ui` restart section carries every world's screen as text + attribute runs). **Links die:** a cell keeps only its MXP link id, the id table (`mx.links`) is not carried, and the new process numbers links from 1 again, so an old link can even activate a *new, different* link. |
| SWP text to a display across `/restart` | Survives: the squatter's ring is in the restart state and carried clients keep their socket; a client that reconnects attaches with its last seq. |
| **An `ext.head` display (the GUI) across `/restart`** | **Lost.** The connection is adopted as plain SWP: `remote.Server.Welcome` runs only at handshake, so the new hub has no head for it. Its text keeps arriving but its widget trees, window layouts, status rows and notices stop, `model.get` is unanswered and its keys/acts/commands are refused. The CMCP screens, where a CMCP world's text pane lives, freeze or are rebuilt empty when the person reconnects. This is the owner's "loses the chat history on the forward link". |
| Colour and links on the forward link | 24-bit and palette colours and the SGR attributes travel; **links never did** (`cellsToSpans` dropped the cell's link, and `proto.Span.Link` can only carry a URL or one command, not MXP menus, hints, prompt links or `<expire>`); overline and concealed were not representable. |
| A display that detaches and re-attaches | Survives while the engine runs: replay from the squatter ring (20000 entries), `since` = last seq. The GUI itself keeps only 5000 lines per session in memory. |
| Normal quit and start | **Nothing is kept** but the input history of the GUI's own engine. wpmu's squatter ring is memory-only (squatClientDaemon had a per-session `log.ndjson`; wpmu dropped it), wpmu's screens start empty, `/recall` history is gone. |
| Squatter switched on mid-session | Seeds at most 2000 lines from each screen, all as "game", without links. |

## The store

Package `bufstore` (engine, shared by wpmu and a GUI-held session). One SQLite file per kind of
program in `<data>/buffer/` (the data folder is `$WPMU_HOME`, else `%APPDATA%\WaypointMU` on
Windows, else `~/.wpmu`): `wpmu.sqlite` for an interactive wpmu, `headless.sqlite` for
`wpmu --headless` (the WaypointMU Client would use `gui.sqlite`). It is opened with the store
package's driver and safety rules (WAL, defensive mode, `synchronous=FULL`), made 0600, and held
exclusively (`Options.Exclusive`, SQLite's exclusive locking mode): a second process of the same
kind is told at once that the buffer is in use and runs without one, instead of numbering lines
over the first's. The lock goes with the process, so a crash or `/restart`'s exec frees it.

```
buf_worlds (id, name)
buf_lines  (world, seq, ts, kind, z, size, data)     -- PRIMARY KEY (world, seq), index on ts
buf_input  (world, n, ts, text)                      -- the input history, per world
buf_marks  (world, name, seq)                        -- "unread:<head>", "bookmark:<name>"
buf_meta   (k, v)                                    -- schema version
```

**A line is an object** (`bufstore.Record`): world, seq (per world, gapless, never reused, also
after a clear), time (µs), kind (`game`, `prompt`, `echo`, `script`, `system`), `Spans` as
displayed (after hilites and substitutions: the engine's `line.Span` exactly: palette and 24-bit
colours, every attribute including overline and concealed, the whole link with kind, every href,
hints, tooltip, `<expire>` name and source, and tags such as `tf:hilite`), `Raw` spans as the game
sent them when a trigger changed them, `Gagged` (received, kept, never drawn), the author of an
echoed line and the session id. It is stored as short-named JSON, zstd-compressed when over 160
bytes. A round trip is exact (`reflect.DeepEqual` on the span model; tested).

**Writes are incremental and never block.** `Append` takes a mutex, numbers the line and queues
it. A background writer commits the queue every 250 ms or every 512 operations in one
transaction. `Flush` commits synchronously (used by `/restart`, quit and every read). A killed
process loses at most the uncommitted batch; the file always reopens, passes `PRAGMA
integrity_check` and holds a gapless prefix (tested by SIGKILLing a writer mid-stream).

**Bounds.** Per world the newest `MaxLines` (default 20000, wpmu's scrollback) are kept; the whole
file keeps at most `MaxBytes` of records (default 256 MiB, `%scrollback_store_mb`), dropping the
oldest lines of any world first; the input history keeps 1000 lines per world.

**Privacy.** A line typed while the game has echo off (a password) is never stored, neither as
output nor in the input history (`Record.Private`, `AddInput(..., secret)`); the existing rule
that keeps it out of `/recall` is unchanged. What is shown only to whoever ran a command (pairing
codes, `privateLine`) and what a remote `tf.exec` captures are never recorded. The file is 0600
inside a 0700 folder. **Encryption at rest** is not built: the cheap form (XChaCha20-Poly1305
per record, key in the OS keychain: macOS Keychain, Windows DPAPI, Secret Service) costs one
dependency-free AEAD call per record and a keychain shim per platform; a key file beside the
database would add nothing. Left as an owner decision.

**Supersedes** Q-FWD1/R2c's per-session `.ndjson.zst` disk logs for scrollback: the owner's rule is
SQLite for storage and zstd for compression, and a per-world table pages and prunes without
rewriting files. `/scrollback export ... ndjson` still writes the NDJSON form.

## Reload

**`/restart`.** The squatter state and the screens were already carried; what changes:

1. Saving the restart state first writes the buffer (`bufSave`: the keyboard history lines not
   stored yet, each world's unread mark, then `Flush`), so the new process finds every line on
   disk.
2. The new process opens the buffer in `New`, before the restore takes over any connection, and
   continues each world's numbering. The rehearsal child never opens it.
3. Screens carry each cell's link (`ui.LineState.K`, runs of link ids) and the `ui` section
   carries the MXP/Pueblo/Mudlet link table (world, link) and the id counter: links on the restored
   screen work, and an old id can never name a link made after the restart.
4. Every carried SWP peer that had agreed `ext.head` is adopted as a head again
   (`remote.Server.Export` in the old process, `Adopt` in the new one, through the squatter's peer
   state): same features, display record and view re-applied, resync armed, attached to the hub,
   which queues the new process's whole model snapshot. The GUI redraws its CMCP screens at once;
   its text never stopped.

**Remote heads.** Text keeps coming from the squatter ring by seq (`attach` with `since`, backlog
in chunks, `gap` when the ring lost it), now with the whole span: `proto.Span` gained optional
`lk` (the whole link), `ov`, `hid` and `tags`; the classic `link` string is still set, so plain
SWP peers see what they saw before. `front/remote.LineOf` uses `lk` when present, so the GUI shows
restored and live history in full colour with working send, prompt and URL links. The ring holds
`squatter_scrollback` entries (20000); `bufstore` has the paging calls (`Before`, `After`) to serve
older history, but SWP `attach` does not reach past the ring yet (follow-up: a `backlog` that
continues from the store, numbered by the buffer's seq).

**Normal start.** `%scrollback_restore` decides whether a world's screen is filled from the store
when the world's screen is first made (default **on** for `--headless`, **off** for an interactive
wpmu until the owner decides). The restored lines are drawn as the screen showed them (gagged
lines, echoes and prompts are not screen lines; the client's own notices such as `% Connected`
are), followed by a dim `--- restored N lines from <time> ---` line, and are not recorded again.
When the squatter opens a session for that world, the restored lines are seeded into its ring
(game or system, with their links), so a display that attaches sees them. The keyboard history is
restored into `/recall`'s input history (the history behind the recall keys lives inside
gtfparser and has no setter yet: a gtfparser addition). Restored palette colours 0-15 come back
as ANSI colours (a game's `38;5;3` and `33` look alike in the stored form); 24-bit and 16-255 are
exact.

**Unread positions.** Across `/restart` they are carried exactly (screen `Unseen`, squatter
per-device acks). On quit and `/restart` the terminal's position is written as the mark
`unread:local` (the first line not seen), and a screen restored at start begins with that many
unseen lines. Per-device marks across a normal start are a follow-up (they need the squatter's seq
↔ buffer seq map persisted).

**GUI-held sessions.** The WaypointMU Client shows an attached host's restored history through the
span extension (dependency bump only). Its own engine's sessions (a world the GUI connects to
itself) do not record into a buffer yet: the same calls (`Append` from `Engine.show`, `Tail` when a
session's ring is made) are the follow-up.

## Controls

`/scrollback status` (per world: lines, size, input lines, oldest and newest time; total and cap;
last write error), `/scrollback clear [world]` (the foreground world; `-all` for every world),
`/scrollback export <world> <file> [text|ansi|ndjson]` (help: "Kept scrollback"). Settings: `%scrollback_store` (on/off,
default on), `%scrollback_restore`, `%scrollback_store_mb`. `wpmu --no-buffer` neither opens nor
writes the file (the compatibility gate passes it; tests that do not ask for the buffer never open
it).

## Tests

* `bufstore`: exact round trip (24-bit, every attribute, whole links, tags, gag, raw, author,
  marks, inputs, private lines absent from the file), paging and export, line/input/byte caps,
  crash safety (SIGKILL mid-write, three rounds).
* `front/remote`: an adopted head on a new hub gets the new model, display record and features;
  `ProtoSpans` → `SpansOf` is exact.
* wpmu (real exec, `internal/client`): `TestBufferSurvivesRestart` (24-bit colour, an MXP send
  link, a gagged and a hilited line: the stored form is byte-for-byte the same after `/restart`,
  numbering continues, the restored screen's link still sends its command, a display attaching
  after the restart gets the link whole, the unread mark is written at quit);
  `TestBufferRestoresAtStart` (quit and start with `%scrollback_restore`: the screen comes back
  without the gagged line and with a working link; an `ext.head` display sees the restored link
  line, and after suspend/resume is replayed what it missed, 24-bit colour intact, with no gap or
  duplicate); `TestExtHeadCarriedAcrossRestart` (a carried GUI head gets the new model and
  `model.get` answered). `make compat` passes `--no-buffer` and stays 78/2/0.

## Decisions for the owner

1. `%scrollback_restore` default for an interactive wpmu (on would differ from TinyFugue, which
   starts clean; it is on for headless).
2. Encryption at rest (keychain-held key, per-record AEAD) now or later.
3. Whether gagged lines should be stored at all (they are, flagged, never drawn; a privacy-minded
   default could drop them).
4. The JS extensions' own state (cmcp-0.2's consoles built from GMCP, a Mudlet package's
   miniconsoles) is still rebuilt from the game after `/restart`; persisting a widget tree's text
   would be its own design.
