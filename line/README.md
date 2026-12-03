# line

Spans and the line decoder. Design: `docs/design/03-go-client-api.md` (line) and `docs/design/10-mxp-pueblo.md`.

## What is here

- `Line`, `Span`, `Link`, `Color`, `Attr`: the span model every head renders.
- `Decoder` (one per session, loop-owned): turns a raw game line into spans. It handles ANSI SGR
  (16, 256 and 24-bit colour, attributes), MXP (wave 1) and Pueblo (wave 1), and returns events
  for the bus and replies to send to the world.

### MXP wave 1

Line modes `ESC[nz` (0 open, 1 secure, 2 locked, 3 reset, 4 temp secure, 5-7 locked defaults,
10-99 passed on as `ModeEvent`); open tags (b, i, u, s, em, strong, h/high, c/color, font colour,
br, sbr, p, small, tt) on any line; secure tags (send with href/hint/prompt/expire and menus, a,
h1-h6, hr, var, expire, reset, !entity with publish/private/delete/add/remove, !element with
att/flag/open/empty/delete, !attlist, version, support) only on secure lines: anywhere else they
are shown as text. Custom elements expand with `&att;` substitution and FLAG entities. VERSION and
SUPPORT answers are returned as replies prefixed with `ESC[1z`. Entities: the standard five plus
`&nbsp;`, numeric `&#NN;`/`&#xHH;`, and the session's table.

Forced MXP (`mxp=on` without negotiation) parses open tags only. `mxp=off` never parses.

Wave-2 tags (image, sound, music, frame, dest, gauge, stat, relocate, user, password, filter) are
recognised and returned as `IgnoredEvent` (debug), answered "-" by SUPPORT.

### Pueblo wave 1

The banner (`This world is Pueblo N[.N] Enhanced`, any case, first 50 lines, never while MXP is
on, not with `pueblo=off`) is answered with `PUEBLOCLIENT 1.10` and a `PuebloStartEvent`. HTML
sections start with `</xch_mudtext>` or `<img xch_mode=html>`. Supported: b, strong, i, em, u, tt,
pre, center, font colour, h1-h6, `a xch_cmd` (send link) and `a href` (URL), br, p, hr, ul/ol/li,
xch_mudtext and xch_mode switches. Unknown tags are removed and their text kept; img/xch_page/
xch_pane/xch_sound/bgsound are wave 2 (`IgnoredEvent`).

### Security

A link never runs code. `LinkSend` commands are handed, as one literal line (no splitting on
`%;` or anything else), to the send boundary where typed text enters after TF (C14).
`LinkPrompt` only fills the input line. Secure tags on open lines are text. Tables are capped
(`DefaultLimits`: 1,000 entities of 4 KiB, 500 elements, nesting 16, 256 open tags) with a
`WarningEvent` when a game exceeds them.

## Not done here yet (later steps)

- `Line.ANSI` renders spans as ANSI SGR plus OSC 8 link markers for ANSI-stream clients (wpmu
  wires the decoder this way: see wpmu internal/client/mxp.go). `net/conn.go` imports
  `net/proto/mxp`, so option 91 is accepted by default; `net.Options.Without` refuses it.
- Still to wire in waypointmu itself: `session.Manager` creating a `Decoder` per connection and
  publishing its events on the bus (`mxp.entity`, `mxp.element`, `mxp.link`, `pueblo.start`; the
  Lua layer maps `TagEvent` to Mudlet's `mxp` table), for clients built on the engine's sessions.
- The `mxp.link` hook (scripts can cancel or rewrite a link before it is sent) and the send-boundary
  path for link commands, including "a href starting with / goes to the game, not TF".
- `<expire>` across scrollback (the decoder strips links in the current result and emits
  `ExpireEvent`; the scrollback must apply it to older lines).
- NOBR (joining the next line) needs the line splitter.
- The Cursor and Buffer types from 03 (selection, replace, scrollback).
- Settings `mxp`, `pueblo`, `mxp_login`, `url_confirm` in wpmu and the client; the Alt-; hint key.
- Wave 2: images, sounds, frames, gauges, Pueblo images and panes.
