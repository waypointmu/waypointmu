# line

Spans and the line decoder. Design: `docs/design/03-go-client-api.md` (line) and `docs/design/10-mxp-pueblo.md`.

## What is here

- `Line`, `Span`, `Link`, `Color`, `Attr`: the span model every head renders.
- `Decoder` (one per session, loop-owned): turns a raw game line into spans. It handles ANSI SGR
  (16, 256 and 24-bit colour, attributes), MXP (wave 1) and Pueblo (wave 1), and returns events
  for the bus and replies to send to the world.

### MXP

Line modes `ESC[nz` (0 open, 1 secure, 2 locked, 3 reset, 4 temp secure, 5-7 locked defaults,
10-99 passed on as `ModeEvent`). Open tags (b, i, u, s, em, strong, h/high, c/color, font colour,
br, sbr, p, nobr, small, tt, and the headings and rule h1-h6, hr, as Mudlet has them) work on any
line; secure tags (send with href/hint/prompt/expire and menus, a, var, expire, reset, !entity with
publish/private/delete/add/remove, !element with att/flag/open/empty/delete, !attlist, version,
support, image) only on secure lines, and anywhere else are shown as text. A tag the decoder does not
know is shown as text too, and said once as a `WarningEvent`.

- **Newlines.** On a line in open mode the tags opened in open mode close at its end; tags opened on
  a secure line stay open until the game closes them, so a `<SEND>` goes on across newlines (Mudlet
  `resetToDefaultMode`). `<NOBR>` drops the next newline: the next line joins this one (see
  `Pending`).
- **Entities** in attribute values are expanded before a tag is acted on (`<SEND "get &quot;x&quot;">`),
  except `&text;` and inside definitions. In text: the standard five, `&nbsp;`, numeric, the session's
  own, and the HTML names (`&eacute; &copy; &hellip;`). A surrogate or C1 numeric reference is U+FFFD.
- **Elements.** Custom elements expand with `&att;` substitution and FLAG entities; `EMPTY`, `OPEN` and
  `DELETE` are keywords, never the definition.
- **Replies.** `<VERSION>` answers `ESC[1z<VERSION MXP=1.0 CLIENT=.. VERSION=.. [STYLE=n]>`; with an
  argument it only records the game's style id. `<SUPPORT>` answers per attribute (`+send.href
  -send.nonsense`).
- **Links.** `<A>` accepts http, https, mailto and telnet addresses only; any other scheme loses the
  link and keeps the text (a `WarningEvent`, once). `<EXPIRE>` with no name expires every named link.
- **Pictures.** `<IMAGE FName URL T H W ALIGN>` makes an image span (`Span.Image`, source `mxp`); the
  engine fetches it under its own rules (docs/design/10-mxp-pueblo.md, Security).

Forced MXP (`mxp=on` without negotiation) parses open tags only. `mxp=off` never parses and the
connection refuses option 91.

Not done: sound and music, frames and `<DEST>`, gauges and `<STAT>`, `<RELOCATE>`, `<USER>`,
`<PASSWORD>` (these stay answered "-" by SUPPORT and raise `IgnoredEvent`); `<P>` paragraph mode
(newlines inside a paragraph are not turned into spaces); FLAG events and the room-mode text
(`ModeEvent` only).

### Pueblo

The banner (`This world is Pueblo N[.N] Enhanced`, any case, first 50 lines, never while MXP is on,
not with `pueblo=off`) is answered with `PUEBLOCLIENT 1.10` and a `PuebloStartEvent`. The game then
chooses a text mode (`pmode`, pueblo.go):

| mode | what the game sent | tags | a newline from the game |
|---|---|---|---|
| text | the start, and `<xch_mudtext>` | shown as text, only the switches below are read | ends the line |
| html | `</xch_mudtext>`, `<img xch_mode=html>` | interpreted | ends the line, but not after a break the tags already made, and not for a line of nothing but tags |
| purehtml | `<img xch_mode=purehtml>` | interpreted | white space: the line goes on, and only `<br>`, `<p>`, `<hr>` and the block tags end it (inside `<pre>` it ends the line unless a tag just did) |

PennMUSH switches to purehtml and ends every line with `<BR>\n`; a decoder that took the newline as a
second break showed every line twice. `</xch_mudtext>` returns to the HTML mode the game last chose.

Supported: b, strong, i, em, u, s, strike, del, tt, code, pre, center, font colour, h1-h6, `a xch_cmd`
(a send link, control characters dropped) and `a href` (address links, see above), br, p, hr,
ul/ol/li, dl/dt/dd, blockquote, div, table/tr/td/th (cells side by side, two spaces apart), `img src`
(a picture span with alt, width, height, align) and `xch_page clear=...` (one `ClearEvent` per word;
the engine makes `text`/`all` a page boundary and `links` strips command links). Unknown tags are
removed and their text kept; unknown attributes are ignored. In purehtml a joined line never starts
with a space; runs of spaces inside a line are kept (a deliberate difference from a browser).
`xch_pane`, `xch_sound` and `bgsound` raise `IgnoredEvent`.

### Carrying a line over

`Decode` returns the lines a raw line completed. In purehtml and after `<NOBR>` the text goes on
into the next raw line, so `Pending` says whether something is held and `Flush` ends it. A caller
shows a held line when nothing more arrives for a moment, at a prompt (`DecodePrompt` for text the
game did not end with a newline: it ends the line whatever the mode), at a disconnect, and before a
restart. `PuebloMode`/`SetPuebloMode` carry the mode across a restart.

### Security

A link never runs code. `LinkSend` commands are handed, as one literal line (no splitting on
`%;` or anything else), to the send boundary where typed text enters after TF (C14).
`LinkPrompt` only fills the input line. Secure tags on open lines are text. Tables are capped
(`DefaultLimits`: 1,000 entities of 4 KiB, 500 elements, nesting 16, 256 open tags) with a
`WarningEvent` when a game exceeds them.

## Not done here yet (later steps)

- `Line.ANSI` renders spans as ANSI SGR plus OSC 8 link markers for ANSI-stream clients. The terminal
  client (wpmu) does not support MXP or Pueblo: it refuses option 91 and never answers a Pueblo
  banner, so it never runs the decoder's markup. The desktop client is the one that does.
- Still to wire in waypointmu itself: `session.Manager` creating a `Decoder` per connection and
  publishing its events on the bus (`mxp.entity`, `mxp.element`, `mxp.link`, `pueblo.start`; the
  Lua layer maps `TagEvent` to Mudlet's `mxp` table), for clients built on the engine's sessions.
- The `mxp.link` hook (scripts can cancel or rewrite a link before it is sent) and the send-boundary
  path for link commands, including "a href starting with / goes to the game, not TF".
- The Cursor and Buffer types from 03 (selection, replace, scrollback).
- Settings `mxp`, `pueblo`, `mxp_login`, `url_confirm` in wpmu and the client; the Alt-; hint key.
- Wave 2 (still to do): sounds and music (they need a fetch-and-play path like the pictures have), frames and
  `<DEST>`, gauges and `<STAT>`, Pueblo panes. Pictures are done (engine fetch: media/picture).
