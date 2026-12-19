# MXP and Pueblo conformance checklist

Companion to `10-mxp-pueblo.md`. Compares what the protocols and real games require with what `line/decode.go` and `line/pueblo.go` do today, lists gaps with exact recommended behaviour, test vectors and security rules. Written 2026-12-18 against the worktree `waypointmu-pueblo`.

## 0. Sources and how far to trust them

| Source | Use | Reliability |
|---|---|---|
| Zuggsoft MXP spec, https://www.zuggsoft.com/zmud/mxp.htm | the spec | **Could not be fetched** (HTTP 403 to the fetch tool; a direct download was refused by the sandbox). Everything marked `[spec-recalled]` below is from memory of the spec plus the clients below, and is not quoted. Re-check those rows against the page in a browser before relying on a detail. |
| MUSHclient source, `~/mush/clients/mushclient/mxp/*.cpp`, `doc.cpp` | the reference client the spec was written beside; attribute lists, open/secure flags, newline rules | primary-ish (code, not spec) |
| Mudlet source, `~/mush/clients/mudlet-upstream/src/TMxp*.cpp`, `TBuffer.cpp` | the behaviour we mirror | primary for behaviour |
| Server sources, `~/mush/reference-servers/{pennmush,tinymux,evennia,CoffeeMud,discworld,age-of-elements,sharpmush}` and `~/mush/CobraMUSH-Fspace/src/custring/encoder/{mxp,pueblo}.c`, `src/connd/net_telnet.c` | what games really send | primary |
| gammon.com.au/forum/threads/281.html, mushclient.com docs, wxmud status page | Pueblo feature lists as implemented by MUSHclient; secondary | secondary |
| Pueblo 1.10 developer docs (Chaco, `chaco.com/pueblo/doc`) | the Pueblo spec | **Not found** by search (original site gone; no archive copy fetched). All Pueblo rows are derived from what PennMUSH, TinyMUX, CobraMUSH, MUSHclient send or accept. Marked `[derived]`. |

Decoder references are `file:line` in `line/`. They describe the decoder as it was when this review was made, before the fixes that followed it. "Probed" means I ran the case through the decoder in a scratch copy (nothing in the worktree was changed).

## 1. MXP

### 1.1 Negotiation, line modes, security model

| Feature | Spec / reference clients | Real games | Our decoder | Gap | Recommended behaviour |
|---|---|---|---|---|---|
| Telnet option 91 | Server `IAC WILL MXP`, client `IAC DO MXP`, then server `IAC SB MXP IAC SE` starts MXP; some servers instead send `IAC DO MXP` and expect `WILL`. Mudlet accepts both. `[spec-recalled]` | CobraMUSH: asks (net_telnet.c:428, 722), then sends the empty SB (net_telnet.c:265-268). Evennia/Penn-family: offer WILL. | Outside the decoder (`net`); `EnableMXP(true)` decode.go:144 | verify in `net` | Answer WILL with DO; also accept DO with WILL; start parsing on the empty SB or, if none arrives, on the first `ESC[nz` (Mudlet `setMode` sets `mMXP=true`, TMxpProcessor.cpp). Do not parse before one of these unless `mxp=on`. |
| Line mode 0 open / 1 secure / 2 locked | open = only open tags; secure = all tags; locked = no parsing. Mode reverts to the default at each newline. | CobraMUSH prefixes every line with `ESC[1z` (encoder/mxp.c:`line_begin`); Evennia uses `ESC[4z` around each tag and `ESC[7z` lock; Discworld/Age of Elements use `ESC[1z`/`ESC[4z` through simul_efun. | setMode decode.go:387-411; endLine reverts decode.go:426-428 | none | as is. |
| 3 reset | closes all open tags, sets mode open, resets text properties | rare | decode.go:395-397 | none | as is. Also reset on disconnect (done, decode.go:181). |
| 4 temp secure | "secure mode for the next tag only"; the server must send it again before the closing tag | Evennia, Discworld (`MXP<tag MXP>`) | tempSecure consumed by next tag, decode.go:676-678 | none | as is. Also clear it at line end (done decode.go:429). Probed: `ESC[4z<SEND>cmd` then `ESC[4z</SEND>` works only when both are in one raw line; see 1.1b. |
| 5/6/7 lock open/secure/locked | change the default mode until changed | Starmourn-style servers send `ESC[6z` once | decode.go:402-407 | none | as is. Mudlet keeps secure default if the user forced secure; ours ignores 5 and 7 under `forced`? Only 1 and 6 are blocked (decode.go:392, 404). Block 7 (lock locked) too when forced, as Mudlet does (TMxpProcessor.cpp "LOCK_LOCKED"). |
| 10-19 room modes, 20-99 user modes | line is a room name / description / exits / prompt etc.; 20-99 map to elements defined with `TAG=nn` `[spec-recalled]` | CoffeeMud (`FLAG=RoomName`, `RoomDesc`, `RoomExit`) | event only, decode.go:408-409 | partial | Keep `ModeEvent`; additionally, for the lines that follow in that mode until the next mode change or newline, carry the mode in `Line.Mode` (new field) so scripts and a mapper can read name/desc/exits without parsing. No display change. |
| Tag in wrong mode | secure tags on open lines are not executed | all | shown as text, decode.go:691-693 | none | as is (matches Mudlet: shown raw). |
| Open tags closed at newline | "any unclosed OPEN tags are automatically closed when a newline is received", secure-opened tags stay open (MUSHclient `MXP_CloseOpenTags`, mxpClose.cpp:363-387 stops at the first secure tag; Mudlet `resetToDefaultMode`) | CobraMUSH relies on this: its links continue across newlines (mxp.c header: "a link goes on across a newline") | decode.go:416-425 closes the tags opened **on secure lines**, and leaves open-mode tags open. Probed: `<b>bold` then `next` leaves `next` bold; `ESC[1z<b>sec` is closed at line end. | **WRONG, inverted** | Close entries with `secure == false` at newline when the line's mode is open; leave `secure == true` entries open across newlines (they close with their own end tag, `<RESET>`, `ESC[3z` or disconnect). A `<SEND>` therefore spans lines, as CobraMUSH's encoder expects. |
| Tags may not span lines | partial tag at newline is shown as text | | tagEnd returns -1 on `\n`, decode.go:537; `run` emits `<` as text (decode.go:264) | none | as is. |
| Unknown tag on secure line | MUSHclient: error, dropped; Mudlet: shown as raw text | | silently dropped, decode.go:694-696 | differs from Mudlet | Show as text (Mudlet), so a game bug is visible, and raise `WarningEvent` once per tag name. |
| `<!-- comment -->` | consumed | | decode.go:630 | none | |
| Forced MXP (no negotiation) | n/a | some servers assume | open tags only, decode.go:250 | none | keep (safe). |

#### 1.1b Probed oddities worth fixing
- `ESC[4z<SEND>cmd<LF>ESC[4z</SEND>`: the `</SEND>` on the next raw line finds no open SEND because endLine already closed it (same inversion as above); fixed by the newline rule.

### 1.2 Open tags (allowed on open lines)

Open set per MUSHclient `TAG_OPEN` (mxpinit.cpp:26-47) and Mudlet `openModeTags` (TMxpProcessor.cpp): B BOLD STRONG, I ITALIC EM, U UNDERLINE, S STRIKEOUT (STRIKE), C COLOR (FORE, BACK), H HIGH, FONT (FACE, SIZE, COLOR, BACK; MUSHclient also fgcolor/bgcolor), plus line tags NOBR P BR SBR, plus Mudlet-only open HTML extras H1-H6 HR SMALL TT.

| Tag/attribute | Spec | Real games | Ours | Gap | Recommended |
|---|---|---|---|---|---|
| B/I/U/S/H/EM/STRONG | styles | all MXP games | decode.go:699-706 | none | |
| COLOR/C FORE=,BACK= (names, `#RRGGBB`, 140 HTML names) | open | Starmourn, MUD2 etc. | applyColors (sgr.go) | verify | Confirm the 140 HTML names (MUSHclient mxpinit.cpp:129+) plus `#rgb`? Spec says `#RRGGBB` only; accept `#RGB` leniently. Unknown name: leave colour unchanged. |
| FONT COLOR= BACK= FACE= SIZE= | open | | face/size dropped by design (decode.go:712) | none | per design, keep. |
| NOBR | next newline is not a break | Cobra? no; some Diku MXP maps | decode.go:726-727, 430-435 | none | as is; test vector T14. |
| BR | hard line break | CobraMUSH Pueblo path uses `<BR>`; MXP path uses CRLF | decode.go:730 | none | |
| SBR | soft break: a space, may wrap | rare | decode.go:732 | none | |
| P ... /P | paragraph; newlines inside are not breaks; two newlines or `</P>` break `[spec-recalled]` | rare | pushes a para entry; breaks at `</P>` (decode.go:735, 843) | partial | Newlines inside `<P>` should be spaces (MUSHclient `m_bInParagraph`, doc.cpp:2236-2240). Implement: while a P entry is on the stack a bare newline from the game appends a space, a second consecutive newline breaks. |
| H1-H6, HR | **Mudlet: open. MUSHclient: secure.** Spec lists them under "optional HTML tags" `[spec-recalled, ambiguous]` | CobraMUSH encoder never sends them; Pueblo-style games do | treated as secure (decode.go:665-666): on an open line they are text (probed: `<h1>head</h1> <hr>` is printed literally) | differs from Mudlet | Follow Mudlet: allow H1-H6 and HR on open lines (harmless: styling only). |
| SMALL, TT | open | rare | tag recorded only (decode.go:707) | none | |
| `&lt; &gt; &amp; &quot; &nbsp;` | built-in entities | all | decode.go:1051 | none | |
| `&#nnn;` `&#xHH;` | numeric | all | decode.go:1060-1071 | none | Reject 0, surrogates (0xD800-DFFF) and C1 controls; map to U+FFFD. Currently surrogates become invalid. |
| Named Latin-1 entities (`&eacute; &copy; &pound;` ...) | spec: the HTML entity names for ISO 8859-1 `[spec-recalled]`; MUSHclient has the table (mxpinit.cpp:285) | CoffeeMud/Diku MXP text, MUX/Penn Pueblo HTML | not handled (probed: `&eacute;` shown literally) | **missing** | Add the HTML 3.2/4 Latin-1 table (96 names, U+00A0-U+00FF) and `&apos;`, plus `&hellip; &mdash; &ndash; &lsquo; &rsquo; &ldquo; &rdquo; &bull; &euro; &trade;` which games use in Pueblo. Applies in MXP (all modes except locked) and in Pueblo html/purehtml. |
| Entities inside **attribute values** (`&quot;`, `&amp;`, `&name;`) | expanded before the tag is interpreted | CoffeeMud's `<!ELEMENT ... HREF="GET &quot;&text;&quot; from ...">`, Cobra encoder writes `&quot;`/`&amp;` in args (mxp.c `mxp_arg`) | **not expanded**: parseArgs decode.go:569 never decodes. Probed: `<SEND "get &amp; go">` gives command `get &amp; go`; `HREF="GET &quot;&text;&quot;"` gives `GET &quot;sword&quot;` | **WRONG / missing, high impact** | After tokenising a tag, expand entities in every attribute value and positional word: the five standard ones, numeric, Latin-1 names, then the session table (case-insensitive). Do not expand `&text;` here (SEND/element handle it later), and do not re-expand the result. Result is a literal command string, still never split on `%;`. |

### 1.3 Secure tags

| Tag | Attributes (source) | Real games | Ours | Gap | Recommended behaviour |
|---|---|---|---|---|---|
| `<SEND>` | `HREF=` (default = first positional, else the element text, `&text;`), `HINT=`, `PROMPT`, `EXPIRE=` (MUSHclient also `xch_cmd`, `xch_hint`); `HREF` with `|` is a menu; HINT = tooltip then one label per item; `SEND` with no args uses the text as command | Cobra, Evennia, CoffeeMud (menus with `&text;`), Discworld, Duris | decode.go:848-885; probed OK for `<SEND>look</SEND>` | partial | (a) expand entities in HREF/HINT first (see 1.2). (b) If HINT empty and several hrefs, labels = hrefs (Mudlet TMxpSendTagHandler.cpp). (c) Accept `xch_cmd`/`xch_hint` attributes as aliases (MUSHclient; Penn/Pueblo-minded servers send them). (d) `PROMPT` is a keyword: also accept `PROMPT=...` form; kind LinkPrompt. (e) Strip control characters and CR/LF from commands (design 10: literal single line). (f) Emit `TagEvent` as now. |
| `<A HREF= HINT= EXPIRE=>` | | Cobra, Evennia, MUD2 | decode.go:748-750 | partial | URL scheme allow-list in the decoder: `http`, `https`, `mailto`, `telnet`; everything else (`javascript:`, `file:`, `data:`) loses the link (text kept) and raises `WarningEvent`. Probed: Pueblo `href="javascript:x"` currently makes a link. Hint = tooltip. |
| `<EXPIRE name>` | `<EXPIRE>` with no name expires **all named links** `[spec-recalled]`; Mudlet returns "not handled" for an empty name | Cobra, Discworld (`<EXPIRE category>`) | expire(), decode.go:887-900 | **WRONG for empty name**, partial | `strip` compares `Link.Expire == name`, so `<EXPIRE>` strips every *unnamed* link in the current result and emits `ExpireEvent{""}`. Fix: empty name = strip all links that have a non-empty Expire; non-empty name = exact (case-insensitive) match. Scrollback application is the engine's job via `ExpireEvent` (README "not done"); the event must carry `Session` so the buffer can strip older lines. |
| `<VERSION [styleid]>` | reply `<VERSION MXP=1.0 STYLE=n CLIENT=x VERSION=y REGISTERED=yes/no>`; with an argument it **sets** the style id and sends no reply (Mudlet TMxpVersionTagHandler) | all | decode.go:767-768 | partial | If an argument is present: store it as `STYLE` and do not reply (a server uses it to tell clients its stylesheet version). Add `REGISTERED=no`? MUSHclient replies `REGISTERED=yes`; omit unless known. Reply on a secure line, one line (done). |
| `<SUPPORT [tag.attr ...]>` | reply `<SUPPORTS +a +send.href -image.t ...>`; no arguments = list everything with attributes; `tag.*` = whole tag | CoffeeMud asks `destination dest frame iframe`; Cobra asks 12 element names | decode.go:769-770, 1090-1114 | partial | (a) no-arg reply should list `+send +send.href +send.hint ...` (Mudlet `reportEntireElement`); (b) a request `send.nonsense` currently answers `+send.nonsense` (decode.go:1106 strips the attribute): answer `-` for unknown attributes; (c) the "supported" list must match what is actually drawn: `image` is listed `+` though no head fetches yet (decode.go:1091); keep it `+` only when the engine reports the media layer present, via `Options.Supports map[string]bool` instead of the hard-coded slice; (d) names `!attlist/!element/!entity` are listed with `!`; the spec's names are `ELEMENT`, `ENTITY`, `ATTLIST` without `!` `[spec-recalled]`; send both forms. |
| `<!ELEMENT name definition ATT= TAG= FLAG= OPEN EMPTY DELETE>` | positional: name, definition; `ATT="a b=default"`; `TAG=20..99` (line mode); `FLAG=...`; keywords OPEN, EMPTY, DELETE | CoffeeMud (many, with `&text;` and `|` menus), Age of Elements | decode.go:955-980 | partial; **bug** | **WRONG**: `a.get("definition", 1)` takes the positional word at index 1, so `<!ELEMENT RDesc EMPTY FLAG='RoomDesc'>` gets definition `"EMPTY"`; probed: using `<RDesc>` prints the text `EMPTY` and sets entity `roomdesc="EMPTY"`. Fix like Mudlet: if the second positional is one of OPEN/EMPTY/DELETE (case-insensitive) it is a keyword, not a definition. Also parse `TAG=` (store, 20-99 only, MUSHclient mxpDefs.cpp:307-313), reject names that are built-in (done) and names with invalid characters. |
| custom element use | attribute by name or position, default from `ATT`; `&att;` replaced in the definition; `&text;` in the definition = content of the element; extra attributes of the use that the first definition tag lacks are merged into it (Mudlet `resolveElementDefinition`) | CoffeeMud uses `&text;` inside SEND HREF in nearly every element | expandElement decode.go:1015-1049; probed `&text;` OK through finishSend | partial | OK except (a) entity expansion in attributes (1.2); (b) merge extra attributes of the use into the first tag (rare); (c) element secure/open: an element is secure unless OPEN (done, decode.go:673); (d) depth cap 16 vs Mudlet 32 plus recursion guard: add a "currently expanding" set so an element can never expand itself (Mudlet `mayExpand`). |
| FLAG= | `FLAG=RoomName|RoomDesc|RoomExit|RoomNum|Prompt|Set name|<any>`: the element's text is stored in the client variable of that name; MUSHclient stores any flag in a variable named after it (mxpDefs.cpp:316-353) | CoffeeMud: RoomName, RoomDesc, RoomExit, Fight, Learn | finish() sets entity (decode.go:834-837) | partial | Keep. Also raise `FlagEvent{Name, Attrs, Text}` (new; Mudlet `setFlag`) so a mapper can read the room without a game-specific script. The entity name is lower-case; `Set x` strips `Set `. |
| `<!ATTLIST name atts>` | add attributes to an element | rare | decode.go:761-764 | none | |
| `<!ENTITY name value [DESC=] [PRIVATE] [PUBLISH] [DELETE] [ADD] [REMOVE]>` | | Cobra (via `<VAR>`/`<!EN>`), MUD2 | decode.go:933-953 | partial | `DESC=` ignored (fine); with PUBLISH the event must carry `Value` after ADD/REMOVE edit (it does). Cap values at 4 KiB (done). |
| `<VAR name [DESC= PRIVATE PUBLISH DELETE ADD REMOVE]>value</VAR>` and `<V>` | same as ENTITY, value is the element content | Cobra (`<VAR hp>..`), Aardwolf-style status | decode.go:753-756, 841-842 | partial | DELETE/ADD/REMOVE are not honoured for `<VAR>` (decode.go:842 always sets); implement them as for `!ENTITY`. `<VAR name/>` self-closing: no content, sets empty (Mudlet skips it). |
| `<!TAG n ...>` | tag-number definition (obsolete, MUSHclient) | none seen | ignored decode.go:765 | none | keep ignoring |
| `<RESET>` | | rare | decode.go:744 | none | |
| `<STAT name ...>` / `<GAUGE entity [max] [caption] [color]>` | STAT: `<STAT entity [MAX=entity] [CAPTION=text]>`; GAUGE: `<GAUGE entity [MAX=entity] [CAPTION=text] [COLOR=color]>` `[spec-recalled]` | Cobra sends both from `<VAR>` when asked (mxp.c `CUS_N_VAR`, `<STAT p MAX= CAPTION=>`); CoffeeMud sends Health elements | IgnoredEvent, decode.go:772-775 | missing | See 3. Output: `StatusEvent{Kind: stat|gauge, Entity, MaxEntity, Caption, Color}`; the widget reads the entity table (`Entity()`), which already updates; no text on the main stream. |
| `<FRAME name [ACTION=Open|Close|Redirect] [TITLE=] [INTERNAL] [ALIGN=left|right|bottom|top] [LEFT= TOP= WIDTH= HEIGHT=] [SCROLLING=yes|no|auto] [FLOATING]>` | `[spec-recalled]`; Mudlet attribute list (TMxpFrameTagHandler.cpp) matches | Cobra (`<FRAME name TITLE=..>` then `<DEST name>`), CoffeeMud (`SUPPORT destination dest frame iframe`) | IgnoredEvent | missing | `FrameEvent{Name, Action, Title, Internal, Align, Left, Top, Width, Height, Scrolling, Floating}`; frames named `_top`, `_previous`, `_previous` special `[spec-recalled]`. Engine creates/closes a console widget. Unknown frame in DEST: text stays in main. |
| `<DEST name [EOL] [EOF] [X=] [Y=]>text</DEST>` | route the enclosed text to the frame; EOL = erase to end of line first, EOF = erase to end of frame | Cobra | IgnoredEvent | missing | Add `Span.Dest string` (or `Line.Dest`) set for text inside the element; a line whose text lies wholly in DEST is routed by the engine. Mudlet: `setMxpDestination`/`clearMxpDestination` on `</DEST>`. Newline inside DEST stays in the frame (the destination is not reset by a newline, Mudlet). |
| `<IMAGE fname [url=] [t=type] [h= w= hspace= vspace=] [align=left|right|top|middle|bottom] [ismap]>` | URL + FName; if only FName, relative to the default image folder from `<FILTER>`/`<SUPPORT>` negotiation `[spec-recalled]` | Cobra (`<IMAGE file URL=dir W= H= ALIGN=>`, with `Nc` cell units for W/H, mxp.c), Evennia none, CoffeeMud (mxp_images.ini) | mxpImage pueblo.go:236-256; positions 3/4/7 for h/w/align | partial | Positional indexes are wrong or arbitrary: spec order is `FName URL T H W HSpace VSpace Align Ismap` (indices 0..8), ours reads h at 3, w at 4, align at 7 (matches), fine. Add: `t=` (type, e.g. gif/png), `hspace`, `vspace`, `ismap`; accept width/height in cells (`10c`) as `WidthCells`; require absolute http(s) source from `URL` or the world's configured image base; refuse `..`. See security 5. |
| `<SOUND fname [v=0-100] [l=repeats, -1 loop] [p=priority] [t=type] [u=url]>` / `<MUSIC fname [v l c=continue t u]>`; `<SOUND Off>`, `<MUSIC Off>` | MSP-compatible; positional order fname v l p t u (SOUND) and fname v l c t u (MUSIC) (Mudlet handlers) | Cobra | IgnoredEvent | missing | `MediaEvent{Kind: sound|music, Name, URL, Volume, Loops, Priority, Continue, Type, Off}` for the media layer (06). Default volume 100, loops 1. |
| `<RELOCATE host port>` | client connects elsewhere (and `QUIET`) | Cobra can send, rare | IgnoredEvent | by design none | Answer SUPPORT with `-relocate` (done). Raise a `WarningEvent` only; never reconnect. |
| `<USER>` `<PASSWORD>` | client sends stored name/password on a secure line | Cobra can send | IgnoredEvent | by design none | Per design 10: off by default, only when world "MXP login" is on, and only for the first 2 minutes after connect and once per connection; reply is a line of the stored value, never logged. |
| `<FILTER>` | zMUD plugin filters | none | IgnoredEvent | none | ignore. |
| `<SCRIPT>` | client script | none | not recognised | none | ignore: never run game scripts. |
| `<MXP OFF>`, `<OPTION>`, `<AFK>`, `<RECOMMEND_OPTION>` | MUSHclient extras (mxpinit.cpp:98-102) | rare | not recognised | none | ignore (displayed as text on open, dropped secure). |
| `<A>`/`<SEND>` hints on mouse-over | | | | | UI concern. |

### 1.4 MXP characters, text and edge cases

| Item | Real world | Ours | Gap | Recommended |
|---|---|---|---|---|
| Mixed ANSI + MXP | CobraMUSH keeps colour as SGR and MXP only for links (mxp.c header) | tokenizer handles both | none | |
| `\r\n`, `\r` alone | | `\r` ignored, decode.go:259 | none | |
| Prompt lines (GA/EOR) | | `DecodePrompt` | none | |
| Link text in secure line containing `<`/`&` | Cobra escapes as entities | handled | none | |
| Very long tags / attribute values | | element def capped to 4 KiB; tag length unbounded except by line | partial | Cap a single tag at 4 KiB (else text), as Mudlet's 4096 cap on CSI. |
| `ESC[#z` for non-MXP sessions | | ignored if `!mxpOn`, decode.go:362 | none | |
| UTF-8 vs Latin-1 inside tags | Mudlet re-decodes tag bytes with the session encoding | decoder gets UTF-8 text already | none | decode charset before the decoder (`net`); the decoder must never see raw 8-bit. |

## 2. Pueblo

Mode model `[derived from Penn conf.h:73-74, MUSHclient mxpOpenAtomic.cpp:722-740, Cobra pueblo.c]`:

1. Server sends `This world is Pueblo 1.10 Enhanced.` (Penn `PUEBLO_HELLO`, hdrs/conf.h:75; MUX `pueblo_msg` is a config string; other servers use `1.0`/`2.50`).
2. Client answers `PUEBLOCLIENT 1.10` (Penn parses `PUEBLOCLIENT [md5="..."]`, bsd.c:4279; MUX replies with `pueblo_msg`, net.cpp:2648-2654).
3. Server sends `</xch_mudtext><img xch_mode=purehtml><xch_page clear=text>` + `\n` (Penn `PUEBLO_SEND`), or the short form without `xch_page` when re-sent. From then every line the game writes ends `<BR>\n` (notify.c:1394, 2017); a bare `\n` (flag `NA_NOPENTER`) means "no break".
4. `<img xch_mode=text|html|purehtml>` and `<xch_mudtext>` switch modes.

| Item | What servers send | Ours | Gap | Recommended |
|---|---|---|---|---|
| Banner detection | Penn, MUX `This world is Pueblo 1.10 Enhanced.`; some `Pueblo 2.50` | regex, first 50 lines, decode.go:191, 207-213 | none | Also match when the banner is wrapped in `\r`. Reply once. Do not reply when `pueblo=off`. Do not reply when MXP is on (done). |
| `xch_mode=text` | tags literal, newline breaks | pmText: only the switch tags recognised, decode: pueblo.go:74-85 | none | |
| `xch_mode=html` | HTML interpreted, newline in game text ends the line | pmHTML; a newline directly after a break the tags made is not a second break (decode.go:441-444) | none (matches the real-world Penn `<BR>\n` habit) | T9. |
| `xch_mode=purehtml` | newline is whitespace; `<BR>`/block tags break | pmPure, decode.go:436-440; whitespace collapsing pueblo.go/decode.go:508 | none | T10. A prompt (no newline) ends the line (`DecodePrompt`). |
| `</xch_mudtext>` | "end of MUD text, now HTML" (switches to the HTML kind last used) | pueblo.go:76-78, 96-97 | none | |
| `<xch_mudtext>` | starts a raw-text region | pueblo.go:183-184 | none | |
| `<xch_page clear=text>` | clears the page | ClearEvent, pueblo.go:195-201 | partial | Do not wipe user scrollback: treat it as a **page boundary** (engine keeps scrollback and may hide the previous page with a setting). MUSHclient ignores `xch_page` entirely, Mudlet has no Pueblo. Games send it on connect and Penn sends `<XCH_PAGE CLEAR="LINKS PLUGINS">` before **every `look`** (look.c:473), so "clear text" semantics would erase the screen constantly if misapplied. The `What` string is `"links plugins"`: split on whitespace into a set; `links` = strip link attributes from scrollback (like `ExpireEvent` for everything), `plugins` = no-op, `text` = page boundary, `all` = text + links. Currently an event with `What:"links plugins"` would match neither "text" nor "links" in a naive switch. |
| `<img xch_graph=load|hide href=...>` | Penn look.c:478-482 (VRML URL of the room) | IgnoredEvent | none | Keep ignoring. Never fetch VRML. |
| `<img src= alt= width= height= align=>` | Cobra, Penn (softcode `tag()`), MUX | pueblo.go:185-194, 217-231 | partial | Add `hspace`, `vspace`, `border` ignored; `src` relative: resolve against the world's configured base only (see 5), else show alt. `alt` required for screen reader; if absent use file name (done). `usemap`/`ismap` ignored. |
| `<img xch_sound=play|loop|stop href= xch_volume= xch_device=wave|midi>` | Cobra encoder (pueblo.c:`enc_pueblo_sound`) | IgnoredEvent (pueblo.go:185-194 sees no src) | **missing** | `MediaEvent{Kind: sound|music(for midi), Name: href, Loops: loop?-1:1, Volume, Off for stop}`. `xch_sound=stop` with optional `xch_device`. |
| `<bgsound src= loop=>` | HTML 3.2 background sound | IgnoredEvent | missing | `MediaEvent{Kind: music, Continue: false, Loops: loop or 1}`. |
| `<a xch_cmd="..." xch_hint="...">` | Penn mail/channel/look, Cobra | pueblo.go:140-147; kind `LinkSend` | none | Also honour a `xch_cmd` value ending in a bare `\` or with `\n`: strip control characters. |
| `<a href="http://...">` | | LinkURL | partial | scheme allow-list (as MXP). Probed: `javascript:` currently linked. |
| `<a xch_cmd=... > ... </a>` when the command starts with `@mail/` etc. | | | none | |
| `<a name=...>` anchors | | pushes an anchor with nil link, pueblo.go:140-147 | none | |
| Link `sendto`/`xch_sendto` | Pueblo docs mention `SENDTO` (send to world or input line) `[recalled, unverified]` | not handled | unknown | Not seen in Penn/MUX/Cobra sources; skip. |
| `<font color= size= bgcolor=>` | Penn `color()` softcode in html mode? Penn uses SGR; Cobra says "Pueblo clients read ANSI" (pueblo.c header) | colours only, pueblo.go:130-132 | none | |
| `<b> <i> <u> <tt> <pre> <strong> <em> <samp> <code>` | | pueblo.go:116-129 | none | `<pre>`: keep all whitespace and line breaks as written (newline inside `<pre>` breaks in purehtml too). Our decode.go:508 treats pre; verify newline inside `<pre>` in purehtml breaks: `endLine` (decode.go:436-440) turns every newline into a space even inside `<pre>`. **Likely WRONG** for purehtml `<pre>` blocks: in the original client a newline in `<pre>` is a line break. Fix: in pmPure with inPre(), a newline flushes the line. Not probed. |
| `<br> <p> <hr> <center> <ul> <ol> <li> <dl> <dt> <dd> <h1..h6> <blockquote> <div> <table> <tr> <td> <th>` | Penn softcode `html()` and `tag()`, TinyMUX `tag()`, tables from games | pueblo.go:62-205 | partial | Tables: spec/original client rendered a real table; ours prints cells separated by two spaces, no alignment, no `colspan`, no borders. Acceptable fallback; GUI head can get `Span.Tags` cell markers later (S/M). `<hr>` Penn emits after `XCH_PAGE` in every look. |
| `<img xch_mode=...>` inside links, nested pre | | | none | |
| `<xch_pane [name] [title] [ACTION=open|close|...] ...>` | Pueblo panes (separate windows) | IgnoredEvent | missing | Treat like MXP FRAME (`FrameEvent`), and `<xch_pane>` text routing = `Dest`. Games using it: rare (not seen in Penn/MUX/Cobra sources). Low priority. |
| `<xch_page>` other attributes (e.g. `title=`) | | IgnoredEvent | none | |
| `<form>`, `<input>`, `<select>`, `<textarea>` | Pueblo supports forms; no server in the reference tree uses them | removed, text kept | none (by design) | Do not implement; text kept. If ever done: only `xch_cmd`-style submit to the send boundary, never JS. |
| `<map>`, `<area>`, `usemap` | | removed | none | |
| `<base href=>`, `<head>`, `<title>`, `<body bgcolor= text= link=>` | MUSHclient ignores | removed | none | Honour `<body bgcolor/text/link>`: no (the user's theme wins). |
| Unknown tags | | removed, text kept | none | Unknown **attributes** on known tags ignored. |
| Entities in html mode | Penn escapes `<>&` only; softcode may send `&nbsp;` | decode.go:272 | partial | add Latin-1 names (1.2). |
| `\r\n` handling in html mode | | `\r` skipped | none | |
| Charset | Penn sends charset by `LANG`; Pueblo is Latin-1 originally | n/a here | n/a | decode charset before. |

## 3. Behaviours that differ between the spec and the real world

1. **`<BR>` plus newline in html mode.** Penn sends `...<BR>\n` for every game line (notify.c:1394, 2017) and a bare `\n` for "no end of line" (`NA_NOPENTER`). A client that breaks on both doubles every line. Ours treats a newline right after a tag-made break as no second break (decode.go:441-444) and, in purehtml, as whitespace. Keep. Note it also swallows a genuine blank line sent as `<BR>\n<BR>\n` only when each break is a tag, which is correct.
2. **`xch_mode=purehtml` is the default after `PUEBLOCLIENT` on Penn**, not `html`; MUX's text is configured per game. Do not assume a mode, parse the switch.
3. **`xch_page clear=text` on connect and `clear="LINKS PLUGINS"` on every look** (Penn): see section 2. Wiping scrollback would be user-hostile; use page boundaries.
4. **Servers that never send secure mode correctly.** Evennia sends `ESC[4z` before both the open and close tag (`mxp.py`), Discworld wraps each tag with `MXP<` ... `MXP>` (simul_efun/mxp.c, converted to `ESC[4z`), some Diku MUDs only send `ESC[1z` for the first tag of a line and then the rest inline; some never negotiate and assume MXP is on after `WILL` (Mudlet comment in `setMode`: "some servers don't negotiate, they assume"). We follow Mudlet: parse `ESC[nz` whenever MXP is on, and `mxp=on` forces open-only parsing.
5. **Links across newlines.** CobraMUSH keeps a `<SEND>` open across lines; the spec's "newline closes open tags" applies only to open-mode tags. We currently do the opposite (bug in 1.1).
6. **Open tags closed at newline.** MUSHclient and Mudlet reset text styles at each newline in open mode. Many Diku MXP games rely on it (`<B>` never closed). We leave bold on (bug).
7. **`H1-H6`/`HR`.** MUSHclient treats them as secure; Mudlet as open. We copy neither (secure, so shown as text on open lines). Follow Mudlet.
8. **Unknown tags on secure lines.** Mudlet shows them raw, MUSHclient swallows with a warning. Pick Mudlet (visible bugs).
9. **`<VERSION>` with an argument** sets the stylesheet id and sends no reply (Mudlet).
10. **`<EXPIRE>` without a name** expires all named links; Mudlet declines it (`MXP_TAG_NOT_HANDLED`); take the spec reading.
11. **Entities in attribute values.** The spec requires expansion; some servers pre-escape (`&quot;`), others do not and rely on `'`/`"` quoting. Expanding is safe in both cases.
12. **Images relative to nothing.** MUSHclient shows `[url+fname]` as a link; Mudlet drops IMAGE silently. Ours shows alt/`[name]` text (keep) and records the image for the media layer.
13. **MUSHclient sets variables for every `FLAG=`** and TAG= must be 20-99; Mudlet raises a flag callback. We set the entity (MUSHclient) and should also raise an event.
14. **CoffeeMud asks `<SUPPORT destination dest frame iframe>`.** Answer `-iframe`, `-destination`, `+dest`, `+frame` as appropriate; unknown names always `-`.
15. **Spec vs reality of `&text;`.** Used in CoffeeMud for nearly every link element; must work inside element definitions *and* be expanded after entity expansion of the attribute (order: attributes entity-expanded first, `&text;` substituted when the element closes).

## 4. Prioritised gaps

Size: S = a few lines in the decoder; M = decoder plus event plumbing; L = needs a widget or service. "Outside" = what the engine/UI must supply.

| # | Gap | Dependence by real games | Size | Outside the decoder |
|---|---|---|---|---|
| 1 | **Entity expansion in tag attributes** (`&quot; &amp; &name;`, numeric, Latin-1 names) | every CoffeeMud/Diku element link; Cobra's own escaping | S | none |
| 2 | **Open tags close at newline, secure-opened tags persist across newlines** (inverted today) | all MXP games using `<B>` without `</B>`; Cobra links across lines | S | none |
| 3 | **`<!ELEMENT name EMPTY ...>` / `OPEN` keyword taken as definition** | CoffeeMud (RDesc, RExits, FIGHT, Health), every `EMPTY FLAG=` | S | none |
| 4 | **Named Latin-1/common HTML entities** | Pueblo and MXP text with accents, punctuation | S | none |
| 5 | **Images** (`<IMAGE>`, `<img src>`): fetch, size caps, relative base, inline draw | Penn/MUX/Cobra, MUD2; one of the most visible | L | media layer fetch+cache (06), GUI draws, TUI protocols |
| 6 | **Sounds/music** (`<SOUND>`, `<MUSIC>`, `<img xch_sound>`, `<bgsound>`) | Cobra, CoffeeMud, MUD2 | M | media layer, audio device, per-world toggle |
| 7 | **FRAME/DEST** (and `xch_pane`) | Cobra (panes via custring), CoffeeMud (`SUPPORT destination dest frame`) | L | widget standard: named console widgets, `Span.Dest` routing |
| 8 | **STAT/GAUGE and entity-bound status** | Cobra, Aardwolf-style MUDs | M | gauge widget bound to entities; the entity table already updates |
| 9 | **SEND/A polish**: `xch_cmd` aliases, hint default = hrefs, `PROMPT=` forms, URL scheme allow-list, control-char stripping | all link games; security | S | none |
| 10 | **`<EXPIRE>` with no name; scrollback application of `ExpireEvent`** | Cobra, Discworld | S (decoder) / M (scrollback) | buffer must strip older lines |
| 11 | **`xch_page clear=`** as page boundary plus the `links plugins` set | every Penn game on every `look` | S | engine page marker, setting |
| 12 | **MXP room modes 10-19 and `TAG=20..99`**: carry mode on `Line`, parse `TAG=`; `FlagEvent` for FLAG | CoffeeMud, mappers | M | script event, optional mapper |
| 13 | **`<VAR>`/`<!EN>` DELETE/ADD/REMOVE, `<VAR name/>`** | rare | S | none |
| 14 | **Newline inside `<pre>` in purehtml** | Penn/MUX formatted tables/boards | S | none |
| 15 | **Open HTML extras (H1-H6, HR open)** | Pueblo-style MXP | S | none |
| 16 | **`<P>` newline folding** | rare | S | none |
| 17 | **SUPPORT: attribute lists, `-` for unknown attrs, dynamic list from engine capabilities** | CoffeeMud asks; Cobra relies on the answer to decide frames/images | S | `Options.Supports` from engine |
| 18 | **Unknown-tag display on secure lines**; warnings | debugging | S | none |
| 19 | **Pueblo tables** with columns/alignment | MU* with `table()` softcode | M | GUI head only |
| 20 | **Pueblo forms**, `<map>`, `<body>` colours | none seen | skip | |
| 21 | **RELOCATE / USER / PASSWORD / FILTER / SCRIPT** | stay off | none | per design 10 |

## 5. Security notes per feature (consistent with design 10)

- **General.** A link is player input. No attribute value is ever evaluated, split on `%;`, `;`, newline or `|` except the one documented `|` menu split. Strip all control characters (including `\r`, `\n`, `\x1b`) from every command and URL. Entity expansion happens before the command is built and the result is not re-expanded, so `&amp;lt;` cannot become `<`.
- **Images.** Only on secure lines (MXP) or in Pueblo html/purehtml. `https` only unless the world allows `http`; refuse `file:`, `data:`, `ftp:`, userinfo (`user:pw@host`), `localhost` and private ranges unless the world allows them (the game must not be able to probe the user's LAN). Size cap 2 MiB, pixel cap (e.g. 4096 x 4096 decode limit, already `maxImageSide`), at most N images per line and per minute. Relative sources resolve only against the world's configured image base; the MXP `URL=` attribute counts as that base only if it is `https` and same host as the connection or in the user's allow-list. Reject `..`, absolute paths, backslashes. Cache by hash under the world's media folder. MXP `W=10c` cell units are layout only. No redirects to other hosts.
- **Sound/music.** Same URL rules as images, 2 MiB cap, volume clamped to the user's maximum, loop count clamped (e.g. 100; `-1` allowed only for music and stoppable), at most one music stream. `<SOUND Off>`, `<MUSIC Off>` and `xch_sound=stop` always allowed. Per-world toggle (`mxp_sounds`).
- **`<A HREF>` and Pueblo `href`.** Scheme allow-list: `http`, `https`, `mailto`, `telnet`. Never auto-open; confirmation shows the full URL; punycode hosts shown in ASCII form. `javascript:` and others lose the link, text kept.
- **`<SEND>`/`xch_cmd`.** `LinkSend` goes to the send boundary as one literal line; `LinkPrompt` only fills the input line; hints are tooltip text only (strip markup). Menus: each item is an independent literal command. A command starting with `/` is sent to the game, not interpreted by TF (design 10). Rate-limit programmatic activation; a link never activates itself or on render.
- **`<RELOCATE>`.** Never acts. Answer SUPPORT `-relocate`; if received, one warning line, no reconnect, no host/port echo into any command.
- **`<USER>`/`<PASSWORD>`.** Never by default (`mxp_login` off). If on: only on a secure line, only within the first minutes of the connection, only once each per connection, only when the world has stored credentials, never echoed to scrollback or logs, never in response to a tag that arrived through an element expansion or a custom entity.
- **`<!ELEMENT>`/`<!ENTITY>`.** Caps already in `DefaultLimits`; additionally forbid an element named like a built-in tag (done) and element self-recursion; an element definition may not contain `<!ELEMENT>`/`<!ENTITY>` (Mudlet "definition holds only opening tags").
- **`<FRAME>`.** `FLOATING` windows capped (max 8 frames, size within the main window), never take focus, titles stripped of control characters.
- **`<VERSION>`.** Reveals client name/version: honour the world's "reveal client" setting; reply is on one line.
- **Pueblo `xch_page`.** Must not destroy scrollback or logs; links clearing only affects links.
- **ESC sequences inside tags and text.** Already consumed by the tokenizer (decode.go:299-328); OSC strings from the game are dropped, so a game cannot set the terminal title or hyperlinks directly.

## 6. Test vectors

Form for Go table tests: `in []string` fed to successive `Decode` calls (`ESC` written as `\x1b`), `want []string` = `Result.Lines[i].Text()` concatenated across calls, plus notes. Setup `s=mxp` means `NewDecoder(Options{}); EnableMXP(true)`; `s=pueblo` means a fresh decoder that has seen the banner.

| # | Setup | `in` | `want` lines | Notes (attributes/events) |
|---|---|---|---|---|
| T1 | mxp | `"\x1b[1z<SEND>look</SEND> now"` | `["look now"]` | span "look" has `Link{Kind:LinkSend, Hrefs:["look"]}`; TagEvent send text "look". Passing today. |
| T2 | mxp | `"\x1b[1z<SEND href=\"get &quot;sword&quot;\">x</SEND>"` | `["x"]` | link command is `get "sword"` (today `get &quot;sword&quot;`). **Fails today.** |
| T3 | mxp | `"\x1b[1z<!ELEMENT RDesc EMPTY FLAG='RoomDesc'>"`, `"\x1b[1z<RDesc>"` | `[""]`,`[""]` after use no text "EMPTY" | element has `empty=true`; no entity text "EMPTY". **Fails today** (prints `EMPTY`). |
| T4 | mxp | `"\x1b[1z<!ELEMENT EX '<SEND HREF=\"&text;|look &text;\" hint=\"Right-Click|&text;|look &text;\">'>"`, `"\x1b[1z<EX>north</EX>"` | `["", "north"]` | Hrefs `["north","look north"]`, Hint "Right-Click", Hints `["north","look north"]`. Passing today (verify hints). |
| T5 | mxp | `"<b>bold"`, `"next"` | `["bold","next"]` | second line NOT bold (open tags close at newline). **Fails today.** |
| T6 | mxp | `"\x1b[1z<SEND>go"`, `"on</SEND>"` | `["go","on"]` | both spans have the same link; SEND closes on line 2; one TagEvent text "goon" or "go\non" (define: concatenate with no separator). **Fails today** (link closed at end of line 1). |
| T7 | mxp | `"\x1b[4z<SEND>cmd"`, `"\x1b[4z</SEND> tail"` | `["cmd"," tail"]` | link only on "cmd". Evennia pattern; related to T6. |
| T8 | mxp | `"\x1b[0z<SEND>x</SEND>"` | `["<SEND>x</SEND>"]` | secure tags on open lines are text; no event. Passing. |
| T9 | pueblo | banner line; `"</xch_mudtext><img xch_mode=purehtml><xch_page clear=text>"`, `"Hello<BR>"`, `"World<BR>"` | `[banner, "Hello", "World"]` | replies `PUEBLOCLIENT 1.10` once; `ClearEvent{What:"text"}`; no blank lines between. Passing. |
| T10 | pueblo (purehtml) | `"first part"`, `"  and the rest<BR>"` | `["first part and the rest"]` | passing (pueblo_test). |
| T11 | pueblo | `"<XCH_PAGE CLEAR=\"LINKS PLUGINS\">"`, `"<HR>"` | `[""]` (one hr span) | event `ClearEvent{What:"links plugins"}`; engine treats as links clear only, scrollback kept. Passing for the event. |
| T12 | pueblo | `"<A XCH_CMD=\"@mail/read 1:1\" XCH_HINT=\"Read message 1\">1</A>"` | `["1"]` | `Link{LinkSend, Action:"@mail/read 1:1", Hint:"Read message 1"}`. Passing. |
| T13 | pueblo | `"<a href=\"javascript:alert(1)\">x</a>"` | `["x"]` | **no link** (scheme not allowed) + WarningEvent. **Fails today** (link kept). |
| T14 | mxp | `"\x1b[0z<NOBR>one"`, `"two"` | `["onetwo"]` | passing. |
| T15 | mxp | `"\x1b[1z<!EN hp 40 PUBLISH>HP=&hp;"` | `["HP=40"]` | EntityEvent{hp,40,Publish}. Passing. |
| T16 | mxp | `"\x1b[1z<!ENTITY who 'a|b'>"`, `"\x1b[1z<!ENTITY who c ADD>&who;"` | `["", "a|b|c"]` | passing. |
| T17 | mxp | `"\x1b[1z<SEND href=a EXPIRE=x>one</SEND>"`, `"\x1b[1z<EXPIRE>"` | `["one", ""]` | ExpireEvent{Name:""} must strip link `one` in scrollback (all named); an unnamed link is untouched. **Fails today** (matches unnamed links only). |
| T18 | mxp | `"\x1b[1z<VERSION 3>"` | `[""]` | sets STYLE=3, no reply. **Fails today** (no reply expected; today also none but style not stored; verify). |
| T19 | mxp | `"\x1b[1z<SUPPORT frame dest destination image.nonsense send.href>"` | `[""]` | reply `ESC[1z<SUPPORTS -frame +dest -destination -image.nonsense +send.href>` (frame depends on the engine). Today `+image.nonsense`. |
| T20 | mxp | `"caf&eacute; &copy; &#233; &#xe9; &lt;b&gt;"` (mode open) | `["café © é é <b>"]` | **Fails today** for the two named entities. |
| T21 | pueblo (purehtml) | `"<pre>"`, `"a  b"`, `"c<BR>"`, `"</pre>"` | `["a  b","c"]` | newline inside `<pre>` breaks. **Likely fails today** (collapsed to `a  b c`). |
| T22 | mxp | `"\x1b[1z<IMAGE flag.gif URL=\"https://x.example/i/\" W=32 H=16 ALIGN=left>after"` | `["[flag.gif]after"]` | first span `Image{Src:"https://x.example/i/flag.gif", Width:32, Height:16, Align:"left", Source:"mxp"}`. Passing. |
| T23 | mxp | `"\x1b[1z<SOUND bell.wav V=50 L=-1 P=10>x"` | `["x"]` | MediaEvent{sound, bell.wav, 50, -1, 10}. Missing event today (IgnoredEvent). |
| T24 | mxp | `"\x1b[1z<FRAME Chat TITLE=\"Chat\" INTERNAL ALIGN=bottom>"`, `"\x1b[1z<DEST Chat>hi</DEST>"`, `"after"` | `["", "after"]` main; `"hi"` routed to Chat | FrameEvent + Span.Dest. Missing today. |
| T25 | mxp | `"\x1b[1z<STAT hp MAX=maxhp CAPTION=\"HP\">x"` | `["x"]` | StatusEvent{stat,hp,maxhp,"HP"}. Missing today. |
| T26 | mxp | `"\x1b[1z<h1>Title</h1>"` and `"\x1b[0z<h1>Title</h1>"` | `["Title"]` both | open line: allowed (Mudlet). Open case fails today. |
| T27 | mxp | `"\x1b[2z<b>raw</b>"` | `["<b>raw</b>"]` | locked. Passing. |
| T28 | mxp | `"\x1b[1z<FOO>x</FOO>"` | `["<FOO>x</FOO>"]` | unknown secure tag shown as text + WarningEvent (Mudlet). Today dropped. |

(T-numbers marked "fails today" are deliberately written for the fixed behaviour; the "passing" ones are already covered or probed.)

## 7. Not done in this review (known holes)

- The primary Zuggsoft spec text, Pueblo developer docs and any Pueblo `<xch_pane>` attribute list could not be retrieved; those rows are marked recalled/derived. Verify the `[spec-recalled]` rows against the spec page before implementing frames, gauges, `TAG=`, FLAG names and mode numbers 10-19.
- No server in the local tree sends Pueblo `<form>`, `xch_pane` or `sendto`; TinyMUX's Pueblo message text is runtime config (`pueblo_msg`), default not found locally; RhostMUSH has no Pueblo source locally.
- Telnet side (option 91 direction, WILL/DO handling) is in `net` and was not reviewed here.
