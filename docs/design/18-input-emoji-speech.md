# Input: emoji shortcodes and speech to text

Status: design 2026-12-03, implemented in phase 1 as described in "Phases". The owner revises afterwards.

Two features for the input bar, both owned by the person typing, never by the text a script or macro
sends:

- **A. Emoji.** Discord-style `:shortcode:` typing and an emoji picker, only where the world's text
  really is UTF-8.
- **B. Speech to text.** A microphone that turns speech into a command or into text in the input
  bar, an engine API (`wpmu.speech`) for scripts in TF, Lua and JS, and Mudlet 5.x's `stt` table as
  wrappers over it.

It builds on 03-go-client-api.md (display, perm, events), 06-preferences-security.md (settings,
capabilities), 15-web.md (build profiles) and 16-standard-library.md (the `stt` table, Appendix A).

## A. Emoji

### A1. When a world is "UTF-8"

The engine already tracks the connection's charset in the telnet `Env` (`net/telnet.EnvInfo.UTF8`,
`Charset`): it starts as UTF-8 and the TELNET CHARSET option (RFC 2066, `net/proto/charset`) switches it
to ISO-8859-1 when the game picks that. Text sent to a non-UTF-8 game is encoded by `net.encode`, which
turns every character above U+00FF into `?`: an emoji sent there arrives as `?`.

The **effective charset** of a session is decided in this order:

1. **CHARSET negotiation**, when the game used it: its choice wins.
2. Otherwise the **world's encoding setting** (`worlds.json` `encoding`, TF's world charset): `utf-8`,
   `utf8` or empty mean UTF-8; any other name (`latin1`, `iso-8859-1`, `ascii`, `cp437`...) does not.
3. Otherwise UTF-8 (the engine's default).

Until now the world's encoding setting never reached the connection (both clients dialled with a
default UTF-8 `Env`). Phase 1 applies it when the connection is made (`net.ApplyCharset(env, name)`),
so a latin1 world is really encoded as latin1, and the CHARSET handler emits a
`telnet.Message{Proto: "charset", Name: <charset>}` so a client can update what it shows when a game
negotiates after the connection opened. `net.CharsetIsUTF8(name)` and `(*net.Conn).UTF8()` answer the
question for a client.

A tab with no game (the Home/Console tab, wpmu with no world) is UTF-8: what you type there goes to
the client, not to a game.

### A2. The shortcode data

| | |
|---|---|
| Source | GitHub's gemoji, `db/emoji.json` at commit `fadaeaf1f1a9be82b321316a6c5502e43138b2f6` |
| Licence | MIT, Copyright (c) 2019 GitHub, Inc. (the emoji images gemoji once shipped are not used; we take only the table) |
| Where | `waypointmu/emoji/data.tsv` (embedded), the licence beside it in `waypointmu/emoji/LICENSE-gemoji` |
| Size | 1,870 emoji, about 90 KB as a tab-separated table (27 KB compressed); no images |
| Fields kept | the emoji, its category, its shortcodes (gemoji's `aliases`), its tags, whether it takes a skin tone, its description |
| Regenerate | `go run ./emoji/gen -in emoji.json` (writes `data.tsv`; the generator is in the repository) |

This is data, not a script library, so ruling R6 (libraries outside the binary) does not apply, and
90 KB is small next to the binaries. It lives once, in the engine: wpmu reads it directly and the
WaypointMU Client's window asks the engine for it once (`EmojiData()`), so the two clients can never
disagree about a shortcode. If it ever grows past a few hundred KB (images, more locales) it moves to
the shared data directory and is fetched like the libraries.

The `emoji` package answers `Lookup(code)`, `Complete(prefix, max)` (shortcodes starting with the
prefix, exact matches first, then by gemoji's order, which puts common emoji first), `Search(query, max)`
(shortcodes, tags and description words), `Categories()` and `WithSkinTone(e, tone)`.

### A3. Typing shortcodes in the WaypointMU Client

In the input bar of a world tab and of the Home tab:

- **Popup.** After a `:` that starts a word (it is at the start of a word: preceded by a space,
  a tab, `(` or a quote) and two more shortcode characters (`a`-`z`, `0`-`9`, `_`, `+`, `-`), a popup
  lists up to eight matching emoji with their shortcodes. Up/Down move, Tab or Enter insert the
  selected emoji in place of `:abc`, Escape closes it, and typing anything that is not a shortcode
  character closes it.
- **The pose exception.** A `:` that is the first character of the input never opens the popup: in
  MUSH, MUCK and MOO `:waves` is the pose command, and Enter must send it. (`:smile:` there still
  converts when you type the closing colon, below.)
- **Closing colon.** Typing the closing `:` of an exact shortcode (`:tada:`) replaces it with the emoji
  at once, as Discord does. Undo (Ctrl/Cmd+Z) gives the text back.
- **Picker.** A smiley button at the end of the input bar opens a picker: a search field (shortcodes,
  tags and names), category tabs, a "Recent" row (the last 24 picked, kept in the window's local
  storage), and a skin-tone choice (the five Fitzpatrick modifiers, applied to the 305 emoji gemoji
  marks as taking one; remembered). Clicking an emoji inserts it at the cursor and keeps the picker
  open with Shift, closes it otherwise.
- **Only the input bar.** Nothing is converted when a line is sent: a line that reaches the engine
  from a script, a macro, `/send`, history recall, a paste of several lines or the editor's block
  sender is sent exactly as it is. A `:smile:` you typed and did not convert is sent as `:smile:`.

**A non-UTF-8 world.** The picker button stays visible but disabled, with the tooltip "This world's
text is not UTF-8 (latin1): emoji would arrive as ?", the popup never opens and shortcodes stay
literal text. When the game negotiates UTF-8 later, the button turns on.

### A4. wpmu

- **Tab completion.** When the word before the cursor is `:` plus at least two shortcode characters,
  Tab completes it: a single match (or an exact `:name` / `:name:`) is replaced by the emoji; several
  matches extend the word to their longest common prefix, and when that adds nothing, the matches are
  listed on one line (`😄 :smile:  😃 :smiley:  ...`, up to ten). Any other Tab goes to TinyFugue's
  key handling as before, and a `/bind ^I` of yours still wins when the word is not a shortcode.
- **`/emoji <search>`** lists matching emoji with their shortcodes and names; `/emoji` alone lists the
  categories; `/emoji -c <category>` lists one category. It is local output and works in any world, but
  says so when the current world is not UTF-8.
- **The picker (owner addition).** `^X e` opens a small panel over the bottom of the output: a search
  line, a category row ("Recent" and gemoji's nine categories, Tab and Shift+Tab), a grid of emoji
  (arrows move), the selection's shortcode and name, and a key line. Enter inserts the emoji at the
  input cursor, Escape closes it; it never sends. It has the keyboard while open and is drawn with the
  accent border of a focused panel (13-ui-api's panel standard, which the DevTools work defines; until
  that lands it uses bright cyan box drawing). It is also `/emoji pick`, so it can be bound to any key;
  `^X e` itself is free in TinyFugue (tf-lib's optional kb-emacs.tf binds only `^X^B`, `^X^D`, `^X1`,
  `^X2` and `^Xk`; kbbind.tf binds `^X^R`, `^X^V`, `^X^?` and `^X[ ] { }`). wpmu reads `^X e` before
  TinyFugue does unless a TinyFugue binding claims exactly `^X e`, and hands a lone `^X` followed by
  anything else to TinyFugue unchanged, so the library's `^X` bindings keep working. The grid draws an
  emoji's first character (a terminal cell holds one); Enter inserts the whole sequence. Recent picks
  are kept for the session. In a non-UTF-8 world the panel opens with the reason and inserts nothing.
- The terminal shows the emoji if it can (`wpmu.supports("text.emoji")`); the conversion does not
  depend on that, only on the world's charset.

**Picker, second version (owner feedback).** The panel is a modal box centred over the output:
about 60% of the width and 50% of the height, at least 48 x 14 and at most 100 x 30, the full width
under 50 columns, and never taller than the output area. Inside: the title with emojitype's state, a
search field, the category row (Recent, Auto, the nine categories; scrolled to keep the current one
in view), a note row, the grid of fixed three-column cells (two for the glyph, one blank), a preview
line (emoji, `:shortcode:`, name, page n/m on the rule above) and the keys in the bottom border.
PgUp/PgDn page. Every cell of the box is painted and every row is clipped to its inside; the screen
is repainted in full when the box changes or closes, so a glyph a terminal drew wider than measured
leaves nothing behind. Widths come from one function, `emoji.Width`/`emoji.RuneWidth` (wpmu's
`ui.RuneWidth` is now that function): emoji presentation, VS16, ZWJ, skin-tone, keycap and flag
sequences are two columns; text-default emoji (☺, ⚠ without VS16) one. The grid shows only
`emoji.GridSafe` emoji: one character with emoji presentation, no newer than `emoji_max_version`
(default 13.0, which common terminal fonts cover); `emoji_picker_all=on` shows everything. The data
gained a seventh column, the Unicode version.

**Live suggestions in wpmu (owner addition).** With emojitype on in a UTF-8 world, `:` plus two
shortcode characters as a word of its own (not at the line's start, not in a /command) opens a list
of up to eight matches just above the input line, anchored at the word: emoji, `:shortcode:`, name,
ranked by `emoji.Suggest` (exact shortcode, then recent emoji, then the table's order), which is the
ranking the WaypointMU Client's popup follows. Up/Down choose, Tab or Enter insert (Enter does not
send), Escape closes and keeps the text (the list stays closed for that word), typing filters, a
blank closes. It never takes the cursor or a key while closed; its last row is the hint
"↑↓ choose · Tab insert · Esc keep text".

### A5. Typed emoticons (owner addition)

With `emojitype` on (off by default), a typed emoticon becomes an emoji when you type the space
after it: `:)` 🙂, `:-)` 🙂, `:(` 🙁, `:D` 😄, `;)` 😉, `:P` 😛, `:O` 😮, `:|` 😐, `:/` 😕, `:'(` 😢,
`:*` 😘, `<3` ❤️, `</3` 💔 (the table is `emoji.Emoticons`). Safety rules:

- only when the emoticon stands alone: whitespace or the line's edge on both sides;
- never in a line that starts with the command character (`/`);
- never at the very start of the line (`:` starts a pose and `;` a semipose on MUSH-likes);
- Backspace right after a conversion restores what you typed (as Slack does);
- a complete `:shortcode:` converts the same way when its closing colon is typed (`emoji.ShortcodeAt`;
  the WaypointMU Client converts it whenever emoji are on, A3);
- only keystrokes in the input bar: a paste, a script, a macro, history and the send path never
  convert. The conversion happens on the space you type, never on Enter, so a line is never changed
  as it is sent and every conversion can be undone.

wpmu: `/set emojitype=on`, `/worldset <world> emojitype=on`. The WaypointMU Client: the preference
"Turn typed emoticons into emoji" (`emojiType`, off) and the world override `emojiType`.

### A6. Settings

| Setting | WaypointMU Client | wpmu | Default |
|---|---|---|---|
| Emoji shortcodes and picker (global) | Preferences > Input & editor > Command line: "Emoji shortcodes and picker" (`emoji`) | `/set emoji=on` | on |
| Per world | world editor and the per-world overrides (`overrides.emoji`: on, off, "" follows the global) | `/worldset <world> emoji=off` | follows global |
| Typed emoticons (A5) | "Turn typed emoticons into emoji" (`emojiType`), world override `emojiType` | `/set emojitype=on`, `/worldset <world> emojitype=on` | off |

The effective value is the world override, else the global setting; then the charset rule of A1
applies on top (a world set to "on" that is latin1 still gets no emoji).

## B. Speech to text

### B1. What Mudlet 5.x gives packages (the contract we match)

Mudlet 5.1's `stt` table has 19 functions: `init`, `start`, `stop`, `cancel`, `toggle`, `close`,
`available`, `initialized`, `listening`, `setSilenceTimeout`, `setSensitivity`, `setVocabulary`,
`getInfo` (core) and `getModelPath`, `getLibraryPath`, `listModels`, `getPlatformKey`, `reloadLibrary`,
`unloadLibrary` (platform tier), plus events `sysSTTPartialResult`, `sysSTTResult`, `sysSTTWords`
(JSON), `sysSTTStateChanged`, `sysSTTError`, `sysSTTHandover`, `sysSTTCapabilitiesChanged` (JSON).
The engine has six states: `uninitialized`, `ready`, `starting`, `listening`, `processing`, `error`.
Its rules that matter to us: inert until called; one recognizer per client, owned by the profile
that started it (a second profile's `start` takes it and the first gets `sysSTTHandover`); `stop`
finalises (the pending phrase arrives as `sysSTTResult`), `cancel` discards; `getInfo().capabilities`
(`biasing`, `grammar`, `words`, `sensitivityTuning`, `onDevice`) must be honest, and `onDevice` is a
privacy promise; `setVocabulary`'s boolean is a capability answer; nothing recognised is sent anywhere.
The platform-tier functions may be honest stubs (`getPlatformKey` nil, `listModels` `{}`,
`reloadLibrary`/`unloadLibrary` false with a message). We read Mudlet's `docs/stt-api.md` and
`TLuaInterpreterSpeechToText.cpp` for these semantics; no code is copied.

### B2. The engine: package `speech`

One recognizer per engine (per process), owned by the session that started it, loop-owned like the
other services.

```go
package speech

type State string // "uninitialized", "ready", "starting", "listening", "processing", "error"

type Capabilities struct{ Biasing, Grammar, Words, SensitivityTuning, OnDevice bool }

type Word struct {
	Word             string
	Conf, Start, End float64 // 0..1; seconds, relative within one result
}

// Backend is one recognizer (Apple Speech, Windows.Media, a downloaded whisper.cpp or Vosk model).
// Its methods run on the loop; it reports through the Sink from any goroutine.
type Backend interface {
	Name() string
	Caps() Capabilities
	Version() string
	Language() string
	Init(modelPath string, sink Sink) error // load; "" = the default model (or none needed)
	Start(o Request) error                  // begin capture; State(listening) or Error follow
	Stop() error                            // finalise: the pending phrase arrives as Final
	Cancel() error                          // discard
	Close() error                           // release native resources
	SetVocabulary(words []string) (bool, error)
}

type Sink interface {
	Partial(text string)
	Final(text string, words []Word)
	State(s State)
	Error(msg string)
	Level(v float64) // microphone level 0..1
}

type Route string // where a transcript goes: "input" (the input bar), "send" (sent as a command),
                  // "scripts" (only the speech events)

type Manager struct{ /* loop-owned */ }

func New(o Options) *Manager // Options: Backend (nil = unavailable, with Why), Post, Emit, Allow, Consent

func (m *Manager) Availability() Availability // Compiled (the wpmu_speech tag), Backend, OnDevice, Why
func (m *Manager) Info(session string) Info   // Mudlet's getInfo fields
func (m *Manager) Init(session, model string) error
func (m *Manager) Start(p perm.Principal, session string, r Route, mode Mode, done func(error))
func (m *Manager) Stop(session string) error
func (m *Manager) Cancel(session string) error
func (m *Manager) Toggle(p perm.Principal, session string, r Route, done func(listening bool, err error))
func (m *Manager) Close(session string) error
func (m *Manager) Listening(session string) bool
func (m *Manager) SetSilenceTimeout(d time.Duration) error
func (m *Manager) SetSensitivity(s Sensitivity) error // "short", "default", "long"
func (m *Manager) SetVocabulary(words []string) (bool, error)
```

**Modes.** `PushToTalk`: capture until `Stop` (the key or button is released), one result.
`Continuous`: capture until stopped; each utterance ends when no new partial result has arrived for
the sensitivity's quiet time (short 0.8 s, default 1.5 s, long 3 s), is delivered as a result, and
capture continues with a fresh request. The silence timeout (`SetSilenceTimeout`, 0 = none) ends
continuous capture after that much silence, finalising as `Stop` does. Because the Manager does the
endpointing itself, `sensitivityTuning` is true for every backend that reports partial results.

**Events** (`speech.Event`, delivered on the loop to the client, which fans them out):

| Kind | Payload | Mudlet event |
|---|---|---|
| `partial` | text so far | `sysSTTPartialResult` |
| `result` | final text, route | `sysSTTResult` |
| `words` | per-word detail of the last result | `sysSTTWords` (JSON array `{word, conf, start, end}`) |
| `state` | the new state | `sysSTTStateChanged` |
| `error` | message | `sysSTTError` |
| `handover` | the session that took the microphone | `sysSTTHandover` |
| `capabilities` | the capability record | `sysSTTCapabilitiesChanged` (JSON), to every session |

Events go to the session holding the microphone (or to the caller for a refusal), as Mudlet's do.

**Who may listen.** Every start goes through `Options.Allow(principal, session, done)` and
`Options.Consent`:

1. **Our consent**, once per installation: before the microphone is opened for the first time, the
   client asks "WaypointMU will listen to your microphone and turn what you say into text on this
   computer. Nothing you say is sent anywhere." (Allow, Not now). The answer is the global setting
   `speechConsent`; Preferences can withdraw it.
2. **The OS permission**: macOS asks for the microphone and for speech recognition the first time
   (the app bundle carries `NSMicrophoneUsageDescription` and `NSSpeechRecognitionUsageDescription`).
   A refusal reports `error` with how to change it in System Settings, never a hang.
3. **The capability `speech:listen`** for scripts and packages (perm, 06 "Permissions"): the user's own
   typing, mic button, hotkey and own scripts are `User` and need nothing more. A world package
   (`WorldPkg`) asks at first use (Allow once, Always allow in this world, Deny) like `notify`; an
   extension declares it in its manifest. **A package the game delivered (Client.GUI, origin `game`)
   is denied and never asked** (`perm.Principal.Pushed`), whatever its world's push policy is.
   Revoking it in Security stops a running capture at once.

The microphone is off by default and nothing listens until one of those starts it.

**Visible indicator.** While a capture is open (`starting`, `listening`, `processing`): in the
WaypointMU Client the mic button is red and pulsing with "Listening" beside it in every input bar, the
tab of the session holding the microphone shows a mic mark, and the window title gets " (listening)" so
a minimised window still says so. In wpmu the status line shows `[MIC]` (and the terminal title gets
"(listening)" where wpmu sets titles). A script cannot hide these.

**Audio never leaves the machine** with the backends below; each reports `onDevice` truthfully. A
cloud backend would report `onDevice = false`, need its own consent naming the service, and is not
built.

### B3. Backends

| Platform | Backend | Where capture runs | Status |
|---|---|---|---|
| macOS 13+ | Apple Speech: `SFSpeechRecognizer` with `requiresOnDeviceRecognition = YES`, audio from `AVAudioEngine`, vocabulary as `contextualStrings` | in-process (cgo + Objective-C, `speech/apple`), in the WaypointMU Client | **phase 1** |
| Windows 10+ | `Windows.Media.SpeechRecognition` (on-device dictation; continuous recognition session), through a small WinRT shim | in-process, WaypointMU Client | designed, stub ("not available on this platform yet") |
| Linux | a downloadable model: whisper.cpp (MIT) or Vosk (Apache-2.0) as a shared library plus a model, fetched like our libraries (R6: never compiled in; a signed download from waypointmu-libs, after the user agrees to the download and its size) | in-process via `dlopen`, or a helper process | designed, stub |
| wpmu (terminal) | none: **speech to text is not supported in wpmu** (owner ruling, 2026-12-03). It links no backend and no `speech/native`; `wpmu.speech` reports unavailable and Mudlet's `stt` gives the not-available answers | | never |
| Web (15-web.md) | none: the web build leaves speech out | | never in that build |

**Why not the WebView's Web Speech API.** WKWebView exposes `webkitSpeechRecognition` only on recent
macOS versions and only when the host app enables it; its recognizer is Apple's server recognizer
unless the system decides otherwise, and a page cannot require on-device recognition. It also cannot
offer push-to-talk outside the focused page or hand results to the engine without a round trip. The
native API lets us require on-device recognition and fail honestly when the language has no
on-device model, so the GUI uses the native backend.

**macOS and the responsible process.** macOS attributes the microphone and speech permissions to the
responsible process: the app bundle when you open WaypointMU.app, but the terminal when you run a
binary from a shell. Capture therefore lives in the WaypointMU Client (a bundle); the Apple backend
refuses, with an explanation, in a process whose Info.plist lacks the usage descriptions.

### B4. The build tag `wpmu_speech` (owner ruling)

Speech to text is an **opt-in compile-time option**, so that the web build (15-web.md) and plain
`go build` stay slim:

- **Without** `-tags wpmu_speech` (the default): no backend code, no cgo or Objective-C, no model
  fetching is compiled. The `speech` package itself (states, the Manager, the API types) is still
  there, so every language binding compiles unchanged: `Availability()` reports
  `Compiled=false, Why="speech to text is not available in this build"`, the display record says
  `Speech` empty, `wpmu.supports("input.speech")` is false, every start fails with that message,
  Mudlet's `stt.available()` is false and its calls return the not-supported answers. Both clients
  hide the mic button and the hotkey.
- **With** the tag: `speech/native` registers the platform's backend (Apple on darwin with cgo; the
  others report "not available on this platform yet" until their phase).
- **Who opts in**: the WaypointMU Client's `make build`, `make dev` and the installers pass
  `-tags wpmu_speech`. wpmu does not (speech is GUI-only). `go build ./...`, `go test ./...` and the
  web profile leave it out.
- A test builds the engine without the tag and with `wpmu_nolua`, and checks the degradation
  (`speech/build_test.go`, `internal/archtest`).

### B5. The script API

Lua and JS get `wpmu.speech`, TF gets `/speech` and a hook macro. The names are ours; Mudlet's `stt`
maps onto them.

| `wpmu.speech` (Lua, JS) | TF | Does |
|---|---|---|
| `available()` | `/speech` (status line) | backend present and usable in this build |
| `info()` | `/speech` | state, backend, onDevice, capabilities, sensitivity, silenceTimeout, listening |
| `start{route=, mode=}` | `/speech start [-s] [-c]` | ask for the microphone (permission, consent); route "scripts" by default for scripts, "input" for `/speech`; `-s` sends results as commands, `-c` continuous |
| `stop()`, `cancel()`, `toggle{}` | `/speech stop`, `/speech cancel`, `/speech toggle` | as in B2 |
| `vocabulary(list)` | `/speech vocab word ...` | hint words (exits, verbs, names) |
| `sensitivity(s)`, `silence(ms)` | `/speech set sensitivity=short`, `/speech set silence=3000` | |
| events `speech.partial`, `speech.result`, `speech.words`, `speech.state`, `speech.error`, `speech.handover` (Lua `wpmu.on`, JS `wpmu.on`) | the macro `speech_result` (if you define one) runs with the text as its arguments | |

In Lua and JS a start from a package waits for the permission answer (JS: a promise; Lua: the
callback `done(ok, err)`).

### B6. Mudlet's `stt`

Mudlet's 19 functions are wrappers in the Mudlet layer (`lang/lua/mudlet/stt.go`, a new file; the
`mudlet-compat/abi` split of 16 will move it with the rest):

| `stt.*` | Ours |
|---|---|
| `available()`, `initialized()`, `listening()` | `Availability().Backend != ""`, state not `uninitialized`/`error`, `Listening(session)` |
| `init([path])` | `Init`; a path given to Apple Speech is refused (it loads no models) |
| `start()`, `stop()`, `cancel()`, `toggle()`, `close()` | the Manager's, route "scripts", continuous mode; principal from the calling package (B2) |
| `setSilenceTimeout(ms)`, `setSensitivity(mode)`, `setVocabulary(list)` | the Manager's |
| `getInfo()` | `Info(session)`, keys as Mudlet's (`backend`, `available`, `initialized`, `listening`, `state`, `modelPath`, `silenceTimeout`, `audioLevel`, `sensitivity`, `capabilities`, `version`, `language`, `searchPaths`) |
| `getPlatformKey()` | `"macos"`, `"windows-x64"`, `"linux-x86_64"`...; nil without a published build |
| `getModelPath()`, `getLibraryPath()` | the model and library folders under `~/.wpmu/speech` (phase 3); `""` before |
| `listModels()` | `{}` until models can be downloaded |
| `reloadLibrary()`, `unloadLibrary()` | `false, "no speech library is loaded by WaypointMU"` (the honest stubs Mudlet's contract allows) |

Events are raised as `sysSTT*` on the world holding the microphone. A capture the player started with
the mic button belongs to the client, not to the Mudlet scripts: those see `sysSTTStateChanged` but not
its results, so a Mudlet package and the input bar never both act on one phrase.

### B7. The WaypointMU Client

- **Mic button** in the input bar (world tabs and Home), left of the emoji button: click toggles
  continuous capture; press and hold is push-to-talk. Hidden when `Availability().Backend` is empty;
  disabled with the reason as tooltip when consent or the OS permission was refused.
- **Hotkey**: hold **F8** to talk, release to finish (a tap under 300 ms toggles continuous capture).
  Configurable (Preferences > Input & editor > Speech: `speechKey`); TF and Mudlet bindings of the same
  key are not taken over (the hotkey is skipped when a TF `/bind` or a Mudlet key binding claims it).
- **Where the words go** (`speechRoute`): "Into the input bar" (default; you read and press Enter) or
  "Send as a command". While you speak the partial text is shown greyed in the input bar.
- **Indicator** as in B2. **Language**: the system's, or `speechLanguage` (an on-device model must
  exist for it; System Settings > Keyboard > Dictation downloads them).
- Settings: `speechConsent` (asked once), `speechRoute`, `speechKey`, `speechLanguage`.

### B8. wpmu

Speech to text is **not supported in wpmu** (owner ruling). `/speech` says "Speech to text is not
available in wpmu; it works in the WaypointMU Client"; `wpmu.speech.available()` is false with that
reason; Mudlet's `stt` table answers as a client without an engine does (`available()` false, `start()`
nil and the reason, `sysSTTError` raised); `wpmu.supports("input.speech")` is false.

## Phases

| Phase | Emoji | Speech |
|---|---|---|
| **1 (this change)** | data and `emoji` package; the GUI popup, closing-colon conversion and picker (search, categories, recents, skin tones); typed emoticons (both clients, off by default); wpmu Tab completion, `/emoji` and the `^X e` picker; settings; help | `speech` package, build tag, `speech:listen` capability; Apple backend; GUI mic button, hotkey, indicator, consent, routes; `wpmu.speech` in Lua; Mudlet `stt` wrappers; `/speech` in both clients (wpmu: not supported); help |
| 2 | | `wpmu.speech` in JS and TF's `speech_result` macro; Windows backend |
| 3 | | downloadable whisper.cpp or Vosk models (consent, signed, waypointmu-libs), Linux; `stt.listModels`/`getModelPath` real |

## Decisions for the owner

1. The pose exception (A3): a `:` at the start of the input never opens the popup.
2. Typing the closing colon converts at once (Discord does); Enter on a bare `:smile:` sends it
   literally.
3. The world's encoding setting is now applied to the connection (A1); CHARSET negotiation still wins
   over it.
4. A mic-button capture is the client's: Mudlet packages do not get its results (B6).
5. Game-delivered packages can never listen, even with push policy Automatic (B2).
6. Default hotkey F8, hold to talk.
7. The engine does utterance endpointing itself, so `sensitivityTuning` is true on Apple (Mudlet's
   Apple backend says false).
8. Typed emoticons convert on the space after them, never on Enter (A5), so every conversion can be
   undone with Backspace and no line changes as it is sent.
