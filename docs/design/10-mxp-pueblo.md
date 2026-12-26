# MXP and Pueblo in WaypointMU

Status: approved 2026-12-02

## Build MXP and Pueblo into the engine from the start

Packages rarely call MXP themselves, but the games behind them send it and expect it drawn: Starmourn's package turns the game's MXP on, Duris relies on Mudlet's own MXP help links, and our own CobraMUSH sends MXP or Pueblo to every client that agrees. Both are inline markup, so they belong in the engine's line pipeline once, and every head draws the result.

| Figure | Meaning |
|---|---|
| 48 of 74 | MUDs with a known MSSP answer report MXP (MUDVerse) |
| 4 of 4 | MUSH servers here speak Pueblo (Penn, MUX, Rhost, Cobra) |
| 0 | direct MXP API calls in the 4 sample packages |
| 2 of 4 | sample packages depend on the game's MXP being drawn |

```
Game bytes            waypointmu/net              waypointmu/line                 Spans + side effects
(telnet, text,   -->  (option 91, Pueblo     -->  (tokenizer: SGR + MXP modes; -->  (links, menus, colours; entities,
 ESC[#z)               banner, PUEBLOCLIENT)       markup parser: MXP, Pueblo)      events; media cues, frame/dest)
                                                                                          | one model, forwarded
                      WaypointMU Client       wpmu terminal          Screen reader        wpmu --headless
                      (clickable, images,     (keys first, mouse,    (numbered links,     (model kept,
                       sound)                  OSC 8)                 text only)           nothing drawn)
```

Scripts see the same result: `wpmu.mxp` events and entity table, and Mudlet's `mxp` global and `mxp.<tag>` events. Parsing happens once, on the engine loop. A head never sees MXP or Pueblo source text, only spans with link and style attributes.

## Games send it; packages assume it is drawn

### Sample Mudlet packages

No sample package calls an MXP function or handles an `mxp.*` event. Two depend on the game's MXP being drawn by the client:

- **starmourn-mudlet** sends `config mxp on` to the game at login (`src/triggers/ui/settings.lua:5`), so it expects Starmourn's MXP links in the main window.
- **duris-client** notes that "native MXP help links in the main console remain owned by Mudlet's existing protocol" (`docs/ongoing-projects/gmcp-interface-adoption.md:60`).
- icesus-mudlet-package and starmourn-sm-stellar: no MXP or Pueblo references.

Pueblo appears in none of them: Mudlet does not support Pueblo at all.

### Mudlet's MXP (behaviour only, GPL)

About 4,500 lines (`src/TMxp*.cpp`), on by default (`Host.h` `mEnableMXP = true`), switched on by option 91 or auto-detected. It handles version, support, var, entity, stat and gauge, br, hr, sbr, nobr, send, a, expire, color, font, sound, music, image, frame, dest, the formatting tags (b, i, u, s, em, strong, h, h1 to h6) and custom elements. Scripts see a global `mxp` table and an event named `mxp.<tag>` for each SEND and each custom element (`TLuaInterpreter::signalMXPEvent`). Entities and `<var>` are not passed to Lua (`publishEntity` and `setVariable` are empty in `TMxpMudlet.h`). There are no `sysMxp*` events.

### Servers here

| Server | MXP | Pueblo |
|---|---|---|
| CobraMUSH (our game) | Yes: offers option 91, asks `<SUPPORT>` for 12 elements, renders MXP first | Yes: banner, `PUEBLOCLIENT`, `xch_cmd` links, used when MXP is off |
| PennMUSH | No | Yes (banner in `hdrs/conf.h`, 53 files) |
| TinyMUX | Capability handling | Yes (17 files) |
| RhostMUSH | No | Yes |
| SharpMUSH | Yes (107 files) | Yes (138 files) |
| Evennia | SEND links only (`portal/mxp.py`) | No |
| CoffeeMud, Discworld, Duris, Luminari, RealmsCode, Age of Elements | Yes (14 to 65 files each) | Rare (0 to 8) |
| GoMud, AmbonMUD | No | No |

Counts are files mentioning the protocol in the local copies under `~/mush/reference-servers`; CobraMUSH from `CobraMUSH-gmcp/src` (`connd/net_telnet.c`, `cumstring/render.c`, `markgate.c`).

**Across the field.** MUDVerse's MSSP crawler: 146 fresh reports, 48 say MXP yes, 26 no, 72 unknown (64.9% of known). No crawler counts Pueblo; MUDVerse calls it uncommon today, but it is the native markup of the MUSH family, which is our main audience.

## Priority: in the engine's first release, in two waves

**Decision.** MXP and Pueblo ship with the first engine release that the WaypointMU Client and wpmu use, not later. Reasons: our own game sends them; about two thirds of MUDs that answer MSSP speak MXP; Starmourn and Duris players expect the game's links to work; and both are one parser in the line pipeline that every head inherits, so building it once early costs less than retrofitting spans later.

| Wave | Contents | Why first or second |
|---|---|---|
| 1 (first release) | Option 91 and line modes, open/secure/locked rules, colour, font colour, B/I/U/S, headings, br/hr/sbr/nobr, `<send>` and `<a>` links with menus and prompts, `<expire>`, `<!ELEMENT>` custom elements, `<!ENTITY>` and `<var>`, `<version>`, `<support>`; Pueblo handshake, `xch_cmd` links, text-styling HTML subset; script events and Mudlet's `mxp` table; MSLP advertised | What games actually send: styled text and command links |
| 2 (soon after) | `<image>`, `<sound>`/`<music>` through the media layer, `<frame>`/`<dest>` through the widget standard, `<gauge>`/`<stat>`, Pueblo `img`, `xch_page`, `xch_pane` | Need the media layer, the widget standard and the security rules for URLs in place |

## Where it lives

| Package | Job |
|---|---|
| `waypointmu/net` | Telnet option 91: answer DO MXP with WILL when the world allows it; MXP starts on the server's empty subnegotiation or on DO. Pueblo: watch the first lines for `This world is Pueblo 1.10 Enhanced` (also 1.0 and 2.50; case-insensitive), then send `PUEBLOCLIENT 1.10`. Never both at once: MXP wins if both are on, as CobraMUSH also chooses. |
| `waypointmu/line` | The tokenizer already splits SGR; it also takes MXP line-mode sequences `ESC[#z`. The markup parser turns tags into span attributes (style, link, menu, hint, expire name), keeps the element and entity tables per session, and emits side effects. Pueblo mode uses the same parser with the HTML subset table. |
| `c/waypointmu/event` | `mxp.entity`, `mxp.element`, `mxp.link`, `pueblo.start`; and Mudlet's `mxp.<tag>` events. |
| `waypointmu/media` | `<sound>`, `<music>`, Pueblo sound, under the media rules (same as MSP and Client.Media). |
| `waypointmu/ui` | `<frame>` becomes a named text-console widget; `<dest>` routes spans to it. Follows the widget standard's degradation table. |

Span attributes added: `Link{Kind: send|url|prompt, Hrefs []string, Hints []string, Expire string}`. Expiring a name strips the link attribute from earlier spans in scrollback; the text stays.

### Line modes (MXP)

| Mode | Meaning | Our rule |
|---|---|---|
| 0 open | Only open tags (style) | Default after negotiation, as the spec says |
| 1 secure | All tags, this line | Links, entities, elements, media only here |
| 2 locked | No parsing | Text shown raw |
| 3 reset | Close all tags | Also on disconnect |
| 4 temp secure | Next tag secure | One tag only |
| 5, 6, 7 | Lock open, secure, locked | Until changed |
| 10 to 99 | Room/user modes | Parsed, ignored (passed to scripts as an event) |

A tag that is not allowed in the current mode is shown as text, never acted on.

### Answering the game

`<version>` replies `<VERSION MXP=1.0 CLIENT=WaypointMU VERSION=x.y STYLE=...>` (wpmu sends `CLIENT=wpmu`). `<support>` replies with +/- per element based on the asking head set: an element is supported if the engine handles it, even when one head degrades it (for example images on a 16-colour terminal become alt text). Both replies are sent on a secure line, the only mode servers read them in.

## MXP tags, per head

| Tag | GUI (WaypointMU Client) | TUI 24-bit | TUI 256 / 16 | Screen reader | Headless |
|---|---|---|---|---|---|
| b, i, u, s, em, strong, h | Styles | SGR bold, italic, underline, strike | Same; italic falls back to underline if unsupported | Ignored | Kept in spans |
| h1 to h6 | Larger bold text | Bold, h1/h2 underlined | Same | Announced as heading | Kept |
| color, font color/back | Exact RGB, names, #hex | Exact RGB | Nearest by OKLab, contrast guard | Ignored | Kept |
| font face/size | The user's font is always kept; size and weight only | Dropped | Dropped | Ignored | Kept |
| br, hr, sbr, nobr | Line break, rule, soft break | Break, line of ─ | Break, line of - | Break, "separator" | Kept |
| send (secure) | Link; menu if several hrefs; hint as tooltip; prompt fills input | Link: underline + link colour, keyboard focus, mouse if available | Same | Numbered link "[3] text" | Kept, never clicked |
| a href (secure) | URL link, opens browser after confirmation | OSC 8 hyperlink if supported, else shown URL | Same | "text (link: host)" | Kept |
| expire | Removes link attributes with that name | Same | Same | Links lose their numbers | Same |
| !ELEMENT (custom) | Expanded; FLAG sets entity; event raised | Same | Same | Same | Same |
| !ENTITY, var, &name; | Table per session; PUBLISH fires an event; may feed the status line | Same; status row | Same | Value read on request | Same |
| gauge, stat (wave 2) | Gauge widget bound to an entity | Eighth-block bar | Bar of # characters | "Hp 40 of 100" | Model only |
| image (wave 2) | Inline image | Kitty, iTerm2, sixel, half-blocks, alt | Half-blocks or alt text | Alt text | Not fetched |
| sound, music (wave 2) | Media layer | Media layer | Media layer | Plays, plus a short text cue if set | Not played |
| frame, dest (wave 2) | Named console widget (dock or float per widget standard) | Named region | Named region | Prefix "[frame name]" | Model only |
| relocate | Not supported (answered "-"): moving a session to another host is the user's choice, not the game's | | | | |
| user, password | Sends the world's stored login only on a secure line and only if the world's "MXP login" setting is on (off by default); otherwise answered "-" | | | | |

## Pueblo: the MUSH family's markup

Pueblo mode starts when the client sends `PUEBLOCLIENT` after the banner. From then on the server sends a small HTML subset; text outside tags is plain. The parser shares MXP's span model, so a Pueblo link and an MXP link are the same thing to a head.

| Pueblo item | Handling |
|---|---|
| b, i, u, em, strong, tt, pre | Styles; pre keeps spacing |
| font color / size | Colour as MXP; size dropped in TUI (Pueblo is 16-colour on the server side) |
| a xch_cmd="..." xch_hint="..." | Send link, like MXP `<send>` |
| a href="http..." | URL link, like MXP `<a>` |
| br, p, hr, ul/ol/li, h1 to h6, center | Line structure; lists as "• " and "1. " |
| img src | Wave 2, as MXP image |
| xch_page clear=text | Clears the session's text view (wave 2) |
| xch_pane, xch_sound, bgsound | Pane as a named region; sound through media (wave 2) |
| xch_mudtext, xch_mode | Switch between HTML and plain text sections |
| Anything else | Tag removed, text kept |

### Handshake

```
Game:   This world is Pueblo 1.10 Enhanced.
Client: PUEBLOCLIENT 1.10
Game:   <img xch_mode=html>   (or </xch_mudtext>)
        ... HTML subset from here ...
```

The banner line is still shown (it is part of the game's text). The reply is sent once per connection, only if Pueblo is enabled for the world. When MXP is already on, the banner is ignored.

**Risk:** some servers send "Pueblo 2.50 Enhanced" or vary the wording. Detection matches `This world is Pueblo \d+(\.\d+)? Enhanced` case-insensitively on the first 50 lines after connect, and nothing later.

## Security: a link is player input, nothing more

- A send link only puts a command into the input line (prompt links) or sends it to the world. A sent link command enters at the send boundary, the same step typed text reaches after TF has handled it (C14): TF's SEND hooks, then Lua aliases, then JS aliases, then the world. It is never parsed as a TF command and never runs Lua, JS or TF code directly. A prompt link only fills the input line; what the player then presses Enter on is ordinary typed input.
- Commands from links are single lines: a link whose href contains a newline or a TF command separator (`%;`) is sent as literal text to the game, never split or executed locally. A href starting with `/` is sent to the game, not to TF, unless the world allows local commands from links (off).
- Links, entities, elements, images, sounds and frames are honoured only on secure lines; on open lines they are shown as text.
- URL links open the system browser only after a confirmation that shows the full URL (can be remembered per host).
- Sound URLs follow 06: https by default (http per world), size cap 2 MiB, cached under the world's media folder by hash, `..` and absolute names refused.
- Picture URLs (Pueblo `<img src>`, MXP `<IMAGE>`) are never loaded by the window: it asks the engine (`FetchImage(world, src)`), which fetches under these rules (`media/picture`) and returns a `data:` URI with the pixel size. The mode is the world's `images` setting, else the global one: `auto` (default), `https` or `off`. `off` never fetches. `https` takes https only. `auto` takes https, plus plain http only when the picture's host is the game's own host or a subdomain of it (label-boundary aware: `mush.pennmush.org` matches a game on `pennmush.org`, `evilpennmush.org` does not); a game on `pennmush.org:4201` can therefore show `http://mush.pennmush.org/mush.jpg`. Absolute http/https URLs only, no userinfo, no ports other than 80 and 443 unless the host is exactly the game's host (a game on 4201 may serve pictures on 8080). At most 3 redirects, each hop re-checked. Loopback, private, link-local, multicast and unspecified addresses are refused, checked on the address actually dialled (so DNS rebinding cannot slip past), unless the game's own host is itself loopback or private and the picture comes from that host (a game on this machine or the LAN). Cap 2 MiB, 8 seconds, PNG, JPEG, GIF or WebP by the first bytes (never the Content-Type, never SVG), no cookies or credentials, at most 4 fetches in flight and 64 distinct pictures a minute per world. Pictures are cached on disk (`cache/images`, keyed by the SHA-256 of the address, 64 MiB, oldest evicted); a cache hit is checked against the current mode first, so switching a world to `off` stops showing cached pictures too. Errors are short: "pictures are off for this world", "not an https address", "blocked address", "not a picture", "too large", "timed out".
- Entity tables are capped (1,000 entities, 4 KiB each) and element definitions (500, nesting depth 16); a game exceeding them gets a warning line and the oldest entries dropped.
- `<user>`/`<password>` as above: off by default.

## Keyboard first in wpmu

- Every link and menu is reachable without a mouse. The hint key **Alt-;** (the widget standard's hint key, rebindable with `/bind`) tags every visible target with a letter, MXP and Pueblo links in the visible scrollback included; type the letter to activate, Esc leaves. In focus mode, Tab and Shift-Tab move between targets and Enter activates. `Ctrl-L` is left alone: it is TinyFugue's redraw key.
- Menus (send with several hrefs) open a small boxed list; arrows and Enter.
- Mouse clicks work when mouse mode is on and the terminal reports clicks; Shift-drag keeps normal selection in most terminals.
- URL links use OSC 8 when the terminal supports it (detected by the terminal probe, 04 section 10), so the terminal's own click opens them.
- Screen reader mode prefixes links with their number and never hides text.

## Script API

Native, the same in Lua and JS:

```lua
wpmu.mxp.enabled(session)            -- true when MXP is on
wpmu.mxp.entity(session, "hp")       -- current value or nil
wpmu.mxp.entities(session)           -- table of all
wpmu.mxp.send(session, "<version>")  -- secure-line query to the game

wpmu.on("mxp.entity",  function(e) end) -- {session,name,value,publish}
wpmu.on("mxp.element", function(e) end) -- {session,name,attrs,text}
wpmu.on("mxp.link",    function(e) end) -- {session,kind,href,text} before sending;
                                         -- return false to cancel
wpmu.on("pueblo.start", function(e) end)
```

The `mxp.link` hook runs on the engine loop under the normal per-call deadline (C7); it can cancel or rewrite the command but not run it elsewhere.

### Mudlet compatibility

Matches Mudlet's behaviour so its packages work unchanged:
- A global `mxp` table: for each SEND and each custom element, `mxp.<tag>` holds the tag's attributes (lowercase keys, plus the element's declared attribute names), `actions` (the link hrefs) and `text`.
- An event named `mxp.<tag>` raised after the line is processed, with that name as its only argument. SEND events are raised when the closing tag arrives, so `text` is filled.
- Like Mudlet, entities and `<var>` are not put in the `mxp` table; packages that want them use `wpmu.mxp.entity` when they detect the `wpmu` global.
- No `sysMxp*` events exist in Mudlet, so none are added under that name.
- Pueblo has no Mudlet API; Mudlet packages on a Pueblo game simply see working links.

## Settings

| Setting | wpmu (`/set`, also per world via `/worldset`) | WaypointMU Client | Default |
|---|---|---|---|
| MXP | `mxp=auto\|on\|off` | Preferences -> Connection -> Protocols (per-world override) | auto (negotiate) |
| Pueblo | `pueblo=auto\|on\|off` | Preferences -> Connection -> Protocols (per-world override) | auto (on banner) |
| Pictures | `images=auto\|https\|off` | Preferences -> Security -> Code the game sends (per-world override in the world editor) | auto (Pueblo and MXP pictures) |
| MXP sounds | `mxp_sounds=on\|off` | Preferences -> Security -> Code the game sends | on (wave 2) |
| MXP login tags | `mxp_login=on\|off` | World editor -> Login (connection details stay in the world editor) | off |
| Hint key | `/bind` to rebind Alt-; | n/a (mouse and Tab) | Alt-; |
| Confirm URLs | `url_confirm=on\|off` | Preferences -> Security -> Links | on |
| Log raw markup | `/log -r` option | Preferences -> Advanced | off (rendered text) |

"auto" means: answer the game's offer and detect the banner. "off" refuses option 91 (WONT) and never sends PUEBLOCLIENT; "on" also forces MXP parsing for games that send MXP without negotiating, in open mode only. The Protocols and Links sections are listed in 06's settings inventory.

## Tests

- **Fixtures from real games:** captured sessions from CobraMUSH (MXP and Pueblo modes), PennMUSH and TinyMUX (Pueblo), and an MXP MUD such as CoffeeMud or Discworld, replayed through the engine; expected spans stored as golden files.
- **Head rendering:** the same fixtures rendered by the GUI model, wpmu at 24/256/16 colours and screen-reader mode; screen goldens for wpmu.
- **Mudlet behaviour:** a sample package's `mxp.<tag>` handler fires with the same table Mudlet would build for the same input (expected tables written from Mudlet's documented behaviour).
- **Security:** open-line tags never act; newline and `%;` in hrefs are not split; oversized entities and elements are capped.
- **Fuzzing:** Go native fuzzing of the tokenizer and parser on random tag soup, mode switches mid-tag and invalid UTF-8; the property is no panic, bounded memory and every byte either shown or consumed by a known construct.
- **Negotiation:** option 91 on DO, on empty SB, with WONT when off; Pueblo banner variants and the never-both rule.

## Decisions

This document follows 01-decisions.md: link commands enter at the send boundary and are never TF commands (C14); the hint key Alt-; covers MXP and Pueblo links (Q-WID7); link hooks run under the normal Lua and JS deadlines (C7); settings sit in the Preferences tabs and per-world values use `/worldset` (C17). Its own questions are decided on technical grounds:

- **MSLP:** yes, wpmu and the WaypointMU Client advertise MSLP in their MTTS answer in wave 1, so CobraMUSH can send command links and OSC 8 without MXP; it uses the same span model.
- **Font faces:** the user's font is always kept; a game may change size and weight only.
- **Logs:** `/log` writes rendered text by default; raw markup is a log option (`/log -r`).

Evidence: sample packages under `~/mush/clients`; Mudlet source `~/mush/clients/mudlet/src` (read for behaviour only, nothing copied); server sources under `~/mush/reference-servers` and `~/mush/CobraMUSH-gmcp`. Web: MUDVerse statistics and protocols pages, Mudlet's supported protocols wiki page, MUSHclient Pueblo support and banner variant threads, zMUD's Pueblo emulation page, the PennMUSH MXP request issue.
