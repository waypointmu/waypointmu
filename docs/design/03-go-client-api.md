# WaypointMU Go Client API

Status: approved 2026-12-02

## One Go API that TF, Lua, JS and every front end share

Module `github.com/waypointmu/waypointmu`, the engine of the WaypointMU platform. The root package assembles an `Engine` from small packages that each own one thing. Everything runs on the engine loop from the concurrency model (02); languages and front ends plug in from above and never reach into each other. Imports only point down the map.

```
Apps and front ends     WaypointMU Client, wpmu, front/gui, front/tui (each implements head.Head)
Engine and languages    waypointmu (Engine, Language), lang/tf, lang/lua, lang/js
Services, loop-owned    session, trigger, pkg, head, world, line, gmcp, vfs, store, fetch, timer, media, perm
Base                    core (Loop, Clock, Async, Budget), event, ui, display
Leaves                  net, swp (no engine imports)
```

Arrows of import only point downward. `lang/*` never import each other; nothing below the root imports the root, a language or a front end.

- **Loop-owned:** call on the loop, or via `Engine.Do`.
- **One world model:** worlds.json and TF world files.
- **Fixed dispatch:** engine, then TF, Lua, JS.
- **Mudlet events:** sys* names raised by the engine.

## Conventions every package follows

- Every method on a loop-owned type must be called on the engine loop. From another goroutine use `Engine.Do` or `Engine.Post`.
- Every script-originated object carries an owner (`perm.Principal`): the user, a world package, an extension. Removing a package removes everything it registered.
- Errors are values with a sentinel per kind (`ErrNotFound`, `ErrDenied`, `ErrClosed`, `ErrUnsupported`); a GUI-only feature called on a TUI returns `ErrUnsupported`, never panics.
- Time comes from `core.Clock`; nothing loop-owned calls `time.Now`.
- Names exposed to scripts are listed in each section; the Lua and JS bindings use them as `wpmu.*`.
- Complex and bulky operations live in the Go Client API; the Lua and JS libraries (cairn) stay thin. The objects scripts see are rich: full read access to state, queries that return whole result sets, iteration, event subscription, and a batch form for many changes at once (16-standard-library.md, 2.14).
- The real objects live in Go; Lua and JS hold wrappers (one per object per VM, no cached state, an "object no longer exists" error after deletion), objects cross languages as IDs, and fields scripts add are shared through the Go object unless their name starts with `_` (16-standard-library.md, 2.15).

## Decisions in this document

- The root package `waypointmu` is the assembly; `core` holds only the loop primitives.
- gtfparser's world database is the one world store; worlds.json and TF world files are two serialisations of it.
- Each language matches its own triggers with its own semantics; the engine fixes the order across languages.
- File and store calls are synchronous in Lua (run on a worker while the Lua coroutine yields) and asynchronous (promises) in JS; network is always async.
- The widget tree's Go types live in `ui`; the widget catalogue is 04.

## waypointmu: the Engine

```go
package waypointmu

// Options configures an Engine. Zero values are usable defaults.
type Options struct {
	DataDir  string        // per-user data: worlds, packages, stores, scrollback
	Client   ClientInfo    // name and version reported to games and scripts ("WaypointMU", "wpmu")
	Clock    core.Clock    // nil: real clock
	Workers  int           // worker pools per kind (see 02); 0 = defaults
	Budgets  core.Budgets  // per-call script deadlines (see 02)
	Secrets  SecretStore   // passwords; nil = kept in memory only
	Logger   *slog.Logger
}

type ClientInfo struct{ Name, Version string }

// SecretStore keeps passwords out of world files (WaypointMU Client: OS keychain; wpmu: the TF world file, as TF does).
type SecretStore interface {
	Get(worldID string) (string, error)
	Put(worldID, password string) error
	Delete(worldID string) error
}

// Engine is the client core. Create with New, start with Run, stop with Close.
type Engine struct{ /* loop-owned */ }

func New(opts Options) (*Engine, error)

// Run starts the loop on the calling goroutine and returns when ctx ends or Close is called.
func (e *Engine) Run(ctx context.Context) error
func (e *Engine) Close() error

// Do and Post are the only Engine methods safe from any goroutine.
func (e *Engine) Do(ctx context.Context, fn func(*Engine)) error
func (e *Engine) Post(fn func(*Engine))

// Register adds a language binding. Call before Run. Names are unique ("tf", "lua", "js").
func (e *Engine) Register(l Language) error
func (e *Engine) Language(name string) (Language, bool)

// Services. All loop-owned.
func (e *Engine) Loop() *core.Loop
func (e *Engine) Worlds() *world.Book
func (e *Engine) Sessions() *session.Manager
func (e *Engine) Triggers() *trigger.Registry
func (e *Engine) GMCP() *gmcp.State
func (e *Engine) Events() *event.Bus
func (e *Engine) Timers() *timer.Timers
func (e *Engine) Media() *media.Player
func (e *Engine) Display() *display.Registry
func (e *Engine) Perm() *perm.Manager
func (e *Engine) Packages() *pkg.Manager
func (e *Engine) Heads() *head.Hub
func (e *Engine) UI() *ui.Trees
func (e *Engine) Commands() *Commands

// Files and Store are per owner: the owner's private folder and database, plus whatever perm grants.
// Owner kind mudlet resolves to the world's shared /profile (read-write) plus the package's own resources (read-only).
func (e *Engine) Files(owner perm.Principal) vfs.FS
func (e *Engine) Store(owner perm.Principal) (store.DB, error)
func (e *Engine) KV(owner perm.Principal) store.KV
// Fetch is the owner's https client: permission-checked, size-capped, cached by sha256.
func (e *Engine) Fetch(owner perm.Principal) fetch.Client
```

### Client commands

Packages and extensions add user-facing commands. In wpmu a command is a TF command; in the WaypointMU Client it is also a Tools-menu entry. Names must not shadow TinyFugue commands (registration fails with `ErrDenied`).

```go
// Commands is loop-owned.
type Commands struct{ /* ... */ }

type Command struct {
	Name    string         // "objedit": typed as /objedit in wpmu and the GUI input line
	Owner   perm.Principal
	Usage   string
	Help    string
	Menu    string         // Tools-menu label in the GUI; "" = not in the menu
	Handler func(session string, args string) error
}

func (c *Commands) Add(cmd Command) error         // ErrDenied when it would shadow a TF command or another owner's command
func (c *Commands) Remove(name string) bool
func (c *Commands) RemoveOwner(p perm.Principal) int
func (c *Commands) List() []Command

// LinkMenu adds an entry to the context menu shown on links of a kind ("dbref", "url", "mxp").
func (c *Commands) LinkMenu(owner perm.Principal, linkKind, label string, fn func(session string, target string)) (remove func())
```

Script names: `wpmu.commands.add(name, fn, {usage, help, menu})`, `wpmu.commands.remove`, `wpmu.menu.add(linkKind, label, fn)`.

## How a language binding registers

A binding adapts one runtime to the engine. It owns its runtimes (one TF interpreter per engine; one gopher-lua state per world with a proxy environment per package, where Mudlet packages share the world environment and native packages get private environments; one QuickJS runtime per world with one realm per package and a memory cap per runtime; each client extension gets its own Lua state or QuickJS runtime), compiles its own trigger patterns, and exposes the services as `wpmu.*` (Lua, JS) or TF commands and functions. lang/js compiles package source itself; its bytecode cache is zstd-compressed and keyed by source sha256 under a folder per fingerprint (QuickJS version, bytecode format, Client API version, build options); each cached file carries a header checked on load, mismatches recompile, writes are atomic, folders unused for 30 days are removed, and built-in extensions are libraries on disk compiled into the cache on first run (R6; 09, Compile and cache). With modernc.org/quickjs each realm is its own QuickJS runtime (one context per runtime), so realms are fully isolated and the memory limit is exact per realm (lang/js/README.md).

```go
package waypointmu

// Language is implemented by lang/tf, lang/lua and lang/js.
type Language interface {
	// Name is "tf", "lua" or "js".
	Name() string
	// Attach is called once, on the loop, before Run processes input.
	Attach(e *Engine) error
	// Matcher compiles this language's trigger patterns (its own dialects and semantics).
	Matcher() trigger.Matcher
	// Load runs a script or package for owner and keeps its runtime alive.
	Load(owner perm.Principal, src Source) (Instance, error)
	// Eval runs one line typed by the user in this language (/lua, /js, or a TF line).
	Eval(owner perm.Principal, code string) (string, error)
	// Interrupt stops the running call; safe from any goroutine (the watchdog calls it).
	Interrupt(owner perm.Principal)
	Close() error
}

// Source is code to load: a file in the owner's folder, a package entry, or inline text.
type Source struct {
	Name string // for messages and source maps
	Path string // vfs path, or "" when Text is set
	Text string
}

// Instance is one loaded script or package runtime.
type Instance interface {
	Owner() perm.Principal
	Unload() error // removes every trigger, timer, handler, widget, workspace, command and grant request it made
}
```

```go
// Wiring in an app (wpmu with TF and Lua; the WaypointMU Client adds JS):
e, _ := waypointmu.New(opts)
e.Register(tf.New(tf.Options{RC: "~/.tfrc"}))
e.Register(lua.New(lua.Options{Mudlet: true}))
e.Register(js.New(js.Options{}))
e.Heads().Attach(tui.New(term))
go e.Run(ctx)
```

### lang/tf host hooks

lang/tf is built from gtf's `internal/client` (ruling R1). Besides gtfparser's existing host interfaces it implements one hook for workspaces:

```go
package tf

// KeySuspender is implemented by lang/tf. While a workspace has focus in wpmu,
// the TUI front end calls Suspend: TF key bindings (/bind, /dokey) stop firing and
// keys go to the workspace. Resume restores them when the workspace closes or loses focus.
type KeySuspender interface {
	SuspendKeys(reason string)
	ResumeKeys(reason string)
}
```

## world: one model, two file formats

gtfparser's world database is the store (it already has revisions and change events since v0.0.11). `world.Book` mirrors it and adds the fields TF has no slot for. gtfparser does not export the database: the Book drives it through `PutWorld`, `DeleteWorld` and `RenameWorld` and follows its world notifications, so no gtfparser API change is needed.

```go
package world

type World struct {
	ID        string // stable id (worlds.json); generated for TF-born worlds
	Name      string
	Type      string // TF world type, e.g. "tiny.mush"
	Host      string
	Port      int
	TLS       bool   // TF flag 'x'
	TLSVerify string // "strict" (verify) | "pin" (trust on first use) | "insecure"; pins in tls-pins.json (net/certpin)
	SrcHost   string // TF -s
	NoProxy   bool   // TF flag 'p'
	Echo      bool   // TF flag 'e'
	Charset   string
	Character string
	HasSecret bool   // a password is in the SecretStore (never in worlds.json)
	MacroFile string
	Temp      bool   // made by /connect host port

	// Fields TF has no slot for.
	Group, Notes string
	Via          string // "direct" or a squatter id
	Login        *Login
	AutoConnect  bool
	Layout       string
	GameType     string
	Settings     map[string]string // per-world overrides: localEcho, soundMuted, cmcp, devHTTP, pushPolicy...

	Rev    uint64 // from gtfparser; changes on every change
	Origin Origin // where it was last loaded from
}

type Origin struct {
	Format Format // FormatJSON | FormatTF
	Path   string
}

// Book is loop-owned.
type Book struct{ /* mirrors gtfparser's world DB via PutWorld/DeleteWorld/RenameWorld and its notifications */ }

func (b *Book) List() []World
func (b *Book) Get(name string) (World, bool)
func (b *Book) Put(w World) (World, error)        // add or replace; ErrInvalid
func (b *Book) Delete(name string) error           // ErrInUse when connected
func (b *Book) Rename(old, newName string) (World, error)

// Files. Both formats carry every field.
func (b *Book) LoadJSON(path string) error
func (b *Book) SaveJSON(path string) error
func (b *Book) LoadTF(path string) error  // what /loadworld does
func (b *Book) SaveTF(path string) error  // what /saveworld does
// Import merges another file's worlds; same name = replaced.
func (b *Book) Import(path string, f Format) (added, replaced int, err error)
```

- **worlds.json** holds every field; passwords live only in the SecretStore.
- **TF world files** stay stock (`/test addworld(...)` lines), so real TinyFugue loads them unchanged. Extra fields go in `/worldset` lines in `~/.wpmu/worldsets.tf`, loaded through TF's own loader: `/worldset Nexus via=home-wpmu layout=lcars gameType=cobramush`. Passwords stay in the addworld line, as TF does.
- `/addworld`, `/unworld`, `/renameworld` and the GUI editor all change the same Book; events `world.added`, `world.changed`, `world.removed` follow.
- The WaypointMU Client loads worlds.json at start; wpmu loads whatever its `.tfrc` or `.wpmurc` runs (`/loadworld`). Either can import the other.

### Script settings

What a script may read and change of its world's settings (`world/scriptsettings.go`): Lua and JS
`wpmu.settings`, and Mudlet's `getConfig` / `setConfig` on top of it.

```go
package world

// ScriptSettings are a client's settings as scripts reach them: the world's /worldset values, then
// the client's preferences in ScriptPrefs (TF variables). Loop-owned.
type ScriptSettings interface {
	Setting(world, name string) (value string, ok bool)
	SetSetting(world, name, value string) error // must refuse what CheckScriptWrite refuses
	UnsetSetting(world, name string) error
	SettingNames(world string) []string
}

const ScriptSettingPrefix = "scriptvar_" // the names scripts own
var ScriptPrefs = map[string]bool{"kecho": true} // the preferences scripts may read and change
var ErrScriptDenied error

func ScriptCanWrite(name string) bool
func CheckScriptWrite(name, value string) error // name allowed and value safe
func CheckScriptValue(value string) error       // <= 4096 bytes, printable, no % $ \
```

- **Read the world's settings, write little.** A script reads every `/worldset` value of its
  world and the preferences in `ScriptPrefs`, never another TF variable (one may hold anything, a
  password included). It changes only
  its own names (`scriptvar_...`, never a script limit even if one is named so later), kept as
  `/worldset` values of the world and saved in worldsets.tf (wpmu) or the client's own file (the
  WaypointMU Client), and the preferences in `ScriptPrefs` (`kecho`: whether typed lines are
  shown, which the player could change by typing `/set kecho` anyway). Script limits, permission
  decisions, routes, `lua_mode`, `mudlet_push`, TLS and the rest are the player's.
- **Values are checked** because worldsets.tf is read back through TF's loader: printable text
  without `%`, `$` or `\`, no line breaks, at most 4096 bytes.
- **Bindings**: Lua `wpmu.settings.get(name)`, `set(name, value)` (true, or nil and why),
  `unset(name)`, `list()`; JS the same names (a refusal throws; `abi/testdata/wpmu-abi.d.ts`); the Lua
  host implements `lua.SettingsHost` (which is `ScriptSettings`), the JS binding takes
  `js.Options.Settings`. TF needs no new surface: `/worldset` and `/set` are the same settings
  (`/worldset <world> scriptvar_x=1` is what `wpmu.settings.set("scriptvar_x", 1)` writes).
- **Mudlet's profile keys** (`getConfig` / `setConfig`) are `scriptvar_mudlet_<key>` (an
  experiment's dots and dashes as underscores), except `showSentText`, which is `kecho`
  (14-mudlet-functions.md, "Profile settings").

## session: connections, sending, input and capture

```go
package session

type ID string

type State int
const (
	Connecting State = iota
	Connected
	Closing
	Closed
)

// Manager is loop-owned.
type Manager struct{ /* ... */ }

// Connect starts a connection and returns at once; events session.connecting / connected / failed follow.
func (m *Manager) Connect(worldName string, o ConnectOptions) (*Session, error)
func (m *Manager) Get(id ID) (*Session, bool)
func (m *Manager) ByWorld(name string) (*Session, bool)
func (m *Manager) List() []*Session
func (m *Manager) Foreground() *Session
func (m *Manager) SetForeground(id ID) error

type ConnectOptions struct {
	Via      string // override the world's route ("direct" or a squatter id)
	NoLogin  bool   // skip the login template
	Reattach bool   // resume a squatter-held session
}

type Session struct{ /* ... */ }

func (s *Session) ID() ID
func (s *Session) World() world.World
func (s *Session) State() State

// Input is a line the user typed (from any head). It enters gtfparser exactly as in gtf today:
// /commands run in TF; plain text goes through TF's SEND hooks; then, at the send boundary,
// Lua aliases and then JS aliases see it (one may consume it); what is left goes to the world.
// Echoed to the output when %kecho is on.
func (s *Session) Input(text string, from head.ID) error

// Send sends text to the game as-is, bypassing aliases (TF /send, Mudlet send).
func (s *Session) Send(text string, o SendOptions) error
func (s *Session) SendRaw(b []byte) error

type SendOptions struct {
	Echo   EchoMode // EchoDefault (follows %kecho) | EchoOn | EchoOff
	Origin perm.Principal
}

// Print adds a local line to this session's output (TF /echo -w, Mudlet echo).
func (s *Session) Print(l line.Line)

// RequestEcho is /localecho: local=true sends IAC DONT ECHO, false sends IAC DO ECHO.
// On a squatter-held session the request is forwarded over SWP (telnet.echo, see 05).
func (s *Session) RequestEcho(local bool) error
func (s *Session) RemoteEcho() bool // the server is echoing (password entry)

func (s *Session) Size() (cols, rows int) // NAWS as reported
func (s *Session) Scrollback() *line.Buffer
func (s *Session) Disconnect(reason string) error
```

### Charset, offline feed, latency

A session's charset is any of Mudlet's server encodings (`net.Charsets`: ASCII, UTF-8, EUC-KR,
SHIFT_JIS, EUC-JP, GBK, GB18030, BIG5, BIG5-HKSCS, ISO-8859-1 and the single byte code pages:
ISO-8859-2..16, CP437, CP667, CP737, CP850, CP866, CP869, CP1162, KOI8-R/U, MACINTOSH,
WINDOWS-1250..1258, MEDIEVIA). Decoding is TBuffer's: an undecodable byte is U+FFFD, a sequence cut
short by a byte that cannot continue it costs one U+FFFD and the byte is read in its own right, a
character split between reads is held over, a charset change or a GA/EOR prompt ends a held
character, SGR between the bytes of a double byte character moves after it. A world whose charset
nobody chose keeps reading invalid UTF-8 bytes as Latin-1 (`EnvInfo.StrictCharset` false); one set
at run time is strict. TELNET CHARSET keeps the charset in use when the game offers it, else takes
the first offered one we know (Mudlet's rule).

```go
// net
func Charsets() []string                          // canonical names, Mudlet's order, "ASCII" first
func LookupCharset(name string) (*Charset, error) // any case, Mudlet's spellings ("ISO 8859-1"), aliases; ErrUnknownCharset
func (c *Charset) Encode(s string) ([]byte, error) // ErrUnencodable for a character it has no byte for
func (c *Charset) EncodeLossy(s string) []byte     // '?' instead
func (c *Charset) NewDecoder() *TextDecoder        // Decode(b), Flush(), Pending()
func (c *Conn) Charset() string
func (c *Conn) SetCharset(name string) error       // now; strict
func (c *Conn) Latency() time.Duration             // last write -> next read; 0 before any
func SetEnvCharset(env *telnet.Env, name string) error
// Loopback parses bytes as if the game sent them, with no connection: the same telnet machine and
// charset decoder, events handed to emit as parsed (one Text per line), replies discarded. A Feed
// from inside emit nests (ErrFeedLoop past MaxFeedDepth = 5).
func NewLoopback(o Options) *Loopback
func (l *Loopback) Feed(data []byte, emit func(Event)) error
func telnet.ParseCodes(in []byte) []byte           // "<T_IAC><T_SB><O_GMCP>..." to bytes (Mudlet's table, version 1)
func line.OpenSequence(s string) int               // where an unfinished escape sequence starts (a partial line shown early keeps it back)

// session
func (s *Session) Charset() string
func (s *Session) SetCharset(name string) error    // also kept for the next connection
func (s *Session) Feed(data []byte) error          // offline only: ErrConnected; through the session's normal event path
func (s *Session) Latency() time.Duration
func Charsets() []string
func (m *Manager) Offline(world string) *Session   // the world's session, a Closed one if it has none
```

Script names: Lua `wpmu.session.charset()`, `set_charset(name)`, `charsets()`, `disconnect()`,
`feed(data [, codes])`, `character()`, `latency()` (seconds); JS `wpmu.session.charset()`,
`setCharset(name)`, `charsets()`, `disconnect()`, `feed(data, {codes})` (a string's UTF-8 bytes or
an array of byte values), `character()`, `latency()` (`abi/testdata/wpmu-abi.d.ts`; APIVersion 8). The
bindings reach the client through `lua.SessionHost` / `js.SessionHost` (Charset, SetCharset,
Disconnect, Feed, CharacterName, Latency), which wpmu and the WaypointMU Client implement over
their sessions. Feeding needs no permission: it works only while the world is not connected.

TF (proposed, not built): `/charset [name]` shows or sets the foreground world's charset (as
`set_charset`), `/feed [-c] text` feeds an offline world (`-c` parses codes), and the functions
`charset()` and `latency()`. `/dc` already disconnects and the world's charset setting already
applies at connect; TF behaviour is unchanged.

### Replays

A recorded session in Mudlet's `.dat` replay format (QDataStream, big-endian records: the delay in
milliseconds, 4 bytes or the 8-byte shape Mudlet wrote for a while, then a 4-byte length and the
bytes the game sent) is checked and read record by record; a player feeds each record through the
session's normal path (`Session.Feed`: telnet, charset, lines, triggers) after its delay.

```go
// session
const ReplayMaxChunk = 100000
type ReplayChunk struct{ Delay time.Duration; Data []byte; Next int }
func CheckReplay(data []byte) (ok, wide bool)                      // every record reads whole; a zeroed file is none
func ReadReplayChunk(data []byte, off int, wide bool) (ReplayChunk, bool) // bad header: true
```

Used by the Mudlet layer's `loadReplay`/`loadRawFile` (records fed through `lua.SessionHost.Feed`
on `lua.World.Schedule`). Not yet exposed to native Lua, JS or TF (proposed: `wpmu.session.replay(path)`
reading through the script's vfs, and TF `/replay file`).

### Events between worlds

```go
// lang/lua
type GlobalEventHost interface{ RaiseGlobalEvent(from string, ev GlobalEvent) } // optional on lua.Host
type GlobalEvent struct{ From, Name string; Args []any }                         // args: string, float64, bool, nil
const GlobalEventName = "global"
func (r *Runtime) GlobalEvents() GlobalEventHost
```

The client delivers a `GlobalEvent` to every other world's runtime with
`FireEventFor(world, GlobalEventName, ev, true)`; the sender does not receive it. The Mudlet
layer's `raiseGlobalEvent` raises it and turns a received one into the Mudlet event (its arguments,
then the sending profile's name). Not yet implemented by wpmu or the WaypointMU Client (until then
a global event reaches no other world), nor exposed to native Lua or JS (proposed:
`wpmu.raise_global(name, ...)` and `wpmu.on("global", fn)`; JS likewise). Which worlds may receive
another world's events is an owner decision (see doc 14, raiseGlobalEvent).

### Lua 5.1 compatibility helpers (lang/lua)

```go
func InstallLua51Patterns(L *glua.LState, st *glua.LTable) // string.find/match/gmatch/gsub: Lua 5.1's matcher over bytes
func InstallUTF8Patterns(L *glua.LState, t *glua.LTable)   // the same over characters (lua-utf8: positions count characters, Unicode classes)
func SyntaxError51(src, chunk string, err error) string    // a Load error in Lua 5.1's form: [string "chunk"]:1: ... near '...'
func ChunkID51(source string) string                       // luaO_chunkid
```

`Load` also evaluates a multiple assignment fully before assigning (gopher-lua assigns a local as
soon as its value is computed) and reads a decimal literal beyond the largest double as infinity.

### Capture: quiet reads

Capture sends commands to the game and diverts their answer from display, triggers and history. It generalises squatClientDaemon's `engine/capture.go`: the commands are bracketed by `think SQUATCAP-<token>-BEGIN` / `-END` marker lines, captures queue FIFO per session, and a timeout ends one that never sees its END. The engine stays game-neutral: what the commands are (examine, `&ATTR`, `@set`) is up to the caller (for example the object editor extension, see 11).

```go
package session

// Capturer is one session's capture machinery (session/capture.go), safe from any goroutine.
func NewCapturer(o CapturerOptions) *Capturer // o.Send: one line, no echo/scripts/history; o.After: timeouts on the loop
func (c *Capturer) Capture(cmds []string, o CaptureOptions, done func([]line.Line, error))
func (c *Capturer) Offer(l line.Line) bool // the line pipeline, before triggers: true = diverted
func (c *Capturer) SetMarker(template string) error
func (c *Capturer) End()   // the session ended: running and queued captures fail
func (c *Capturer) Reset() // a new connection

// Session.Capture is the same on an engine session.Session; Captures() is its Capturer, for the
// pipeline's Offer. The caller checks perm "session:capture" for any principal other than the user.
func (s *Session) Capture(cmds []string, o CaptureOptions, done func([]line.Line, error))
func (s *Session) Captures() *Capturer
func (s *Session) SetCaptureMarker(template string) error

type CaptureOptions struct {
	Timeout time.Duration // default 10 s, at most 5 min; ErrCaptureTimeout, lines so far are dropped
	Accept  string        // optional regular expression (Go syntax) over the plain text: only matching lines are kept, others display
	Visible bool          // also show the captured lines (debugging); default false
	Marker  string        // marker command template, %s = token; default the Capturer's, else "think %s"
	Token   string        // tests only
}
// errors: ErrCaptureTimeout, ErrCaptureEnded, ErrCaptureInput (a newline or control character, a bad pattern)
```

- On a session held by `wpmu --headless`, the capture runs in the holding engine: the attached client calls `remote.Link.Capture`, which sends `capture.run` over SWP (05) and returns the lines from `capture.result`.
- Script name: `wpmu.session.capture(cmds, {timeout, accept, visible, marker})` (`cmds` one string or an array; `timeout` in ms) returns a promise of line texts in JS, behind the optional `CaptureHost` of `js.SessionHost`; in Lua it suspends the script and returns the lines, or nil and an error (`lua.CaptureHost`, which checks the owner's `session:capture`). `wpmu.session.current()` returns the session the script's view belongs to (not built yet).
- Each client wires it (11, object editor step 2): its line pipeline calls `Offer` for every complete game line before triggers, display, logging and history, and implements `CaptureHost` over the world's Capturer or, for a relay world, `Link.Capture`.
- gtf's `gtflib/gtf/squatcap.tf` stays in wpmu's TF library: it gags marker blocks produced by a different client on the same character.

## line: spans, the pipeline and the cursor

```go
package line

// Color keeps full intent: RGB when known; the renderer quantises.
type Color struct {
	Kind  ColorKind // Default | Indexed | RGB
	Index uint8     // 0-255 when Indexed
	RGB   uint32    // 0xRRGGBB when RGB
}

type Attr uint16 // Bold, Dim, Italic, Underline, Blink, Reverse, Strike, Overline...

type Span struct {
	Text  string
	Fg    Color
	Bg    Color
	Attr  Attr
	Link  *Link    // OSC 8, MXP/Pueblo, or a script link
	Tags  []string // e.g. "tf:hilite", "mudlet:selected"
}

type Link struct {
	URL    string // or
	Action string // a command run as if typed
	Hint   string
}

type Line struct {
	Seq     uint64
	Session string // session id (line sits below session; session.ID converts)
	Spans   []Span
	Prompt  bool
	Time    time.Time
	Gagged  bool   // set by a gag in any language; every language still sees the line, gags act on display only
	Origin  Origin // Game | Local | Script
}

func (l Line) Text() string

// Cursor edits one line during dispatch: Mudlet's
// selectString/replace and TF's hilite/gag both land here.
type Cursor struct{ /* ... */ }

func (c *Cursor) Line() *Line
func (c *Cursor) Text() string
func (c *Cursor) SelectString(s string, nth int) (int, bool)
func (c *Cursor) SelectRange(start, end int) bool
func (c *Cursor) SelectAll()
func (c *Cursor) Deselect()
func (c *Cursor) Replace(text string)
func (c *Cursor) Insert(text string)
func (c *Cursor) SetFg(Color)
func (c *Cursor) SetBg(Color)
func (c *Cursor) SetAttr(a Attr, on bool)
func (c *Cursor) SetLink(l Link)
func (c *Cursor) Gag()        // TF -ag, Mudlet deleteLine
func (c *Cursor) Tag(t string)

// Buffer is a session's scrollback (index on the loop, bodies on disk; archives are .ndjson.zst).
type Buffer struct{ /* ... */ }
func (b *Buffer) Since(seq uint64, max int) []Line
func (b *Buffer) Search(q string, max int) []Line
```

### Pipeline stages for a game line

| Stage | Runs | Where |
|---|---|---|
| 1. Decode | telnet, MCCP, charset, ANSI, MXP and Pueblo -> spans; prompts by GA/EOR | reader goroutine (`net`) |
| 2. Engine | internal handlers: capture markers, game-type probe | loop |
| 3. Triggers | TF, then Lua, then JS (next section); edits through the Cursor | loop |
| 4. Display | gag and highlight results merged; /limit filter | loop |
| 5. Record | scrollback append, /log | loop (index), writer (disk) |
| 6. Forward | forwarding hooks, then batches to every head | loop -> head writers |

## trigger: per-language matchers, one dispatch order

```go
package trigger

type Kind int
const (
	Line   Kind = iota // game output
	Prompt             // prompt lines only
	Alias              // typed input
	Key                // key bindings
	Hook               // TF hooks (CONNECT, SEND...) and similar
)

// Pattern is opaque to the engine: Lang's Matcher compiles it.
type Pattern struct {
	Lang   string // "tf" | "lua" | "js"
	Style  string // tf: glob regexp simple substr; lua: substring regex begin exact lua colour spacer prompt; js: regex substr exact
	Source string
	Flags  Flags  // case, multiline...
}

type Def struct {
	Owner    perm.Principal
	Kind     Kind
	Pattern  Pattern
	World    string // "" = every world
	Name     string
	Group    string
	Priority int    // TF's -p; Lua and JS use their own order inside their stage
	Fall     bool   // TF -F; Mudlet fall-through
	Shots    int    // 0 = unlimited
	Enabled  bool
	Multi    *Multi // Mudlet AND/multi-line, nil for TF
	Handler  Handler
}

type Handler func(c *Context) // on the loop, under a call budget

type Context struct {
	Session string
	Cursor  *line.Cursor
	Match   Match
	Input   *string // for aliases: the line, editable; set to "" to consume it
}

type Match struct {
	Groups []string          // whole match first
	Named  map[string]string
	Spans  [][2]int          // byte offsets of each group
	Multi  [][]string        // Mudlet multimatches
}

type Matcher interface {
	Lang() string
	Compile(p Pattern) (Compiled, error)
	// Dispatch runs this language's matching rules over its own defs for one line,
	// with its own semantics (TF priorities and fall-through; Mudlet's tree order).
	Dispatch(defs []*Def, c *Context) (stop bool)
}

type Compiled interface{}

type ID uint64

// Registry is loop-owned.
type Registry struct{ /* ... */ }

func (r *Registry) Add(d Def) (ID, error)
func (r *Registry) Remove(id ID) bool
func (r *Registry) RemoveOwner(p perm.Principal) int
func (r *Registry) Enable(id ID, on bool) error
func (r *Registry) EnableGroup(owner perm.Principal, group string, on bool) int
func (r *Registry) Find(owner perm.Principal, name string) []ID
```

### The fixed dispatch order

1. **Engine handlers** (stage 2).
2. **TF**: gtfparser decides, exactly as today: priority order, non-fall-through stops later TF matches, hilites and gags as TF does them. Nothing outside changes TF's results.
3. **Lua**: Mudlet's rules among Lua triggers (tree order, chains, filters, AND/multi-line, fire length).
4. **JS**: priority order among JS triggers.

Each language's "stop" applies only inside that language: every language sees every line, carrying a `gagged` flag when a gag hid it. Gags act on display only; highlights apply in stage order, so later stages paint over earlier ones.

**TF registers nothing in this Registry.** TF macros, triggers and hooks stay in gtfparser's macro table; lang/tf's Matcher ignores trigger defs, dispatch calls gtfparser first in the fixed order, and listings read `in.Macros()`.

### Typed lines

Every typed line, from any head, enters gtfparser exactly as in gtf today: `/` commands run in TF; plain text goes through TF's SEND hooks; then, at the send boundary (`Host.Send`), Lua aliases and then JS aliases see the line. A matching alias consumes it unless it sends; otherwise it goes to the world. Mudlet aliases whose pattern starts with `/` do not fire (a documented difference from Mudlet). TF's path is byte-identical to gtf's, so the compatibility gate cannot move.

```
Head input -> gtfparser (/cmd runs in TF) -> TF SEND hooks (plain text) -> Send boundary (Host.Send)
           -> Lua aliases (may consume) -> JS aliases (may consume) -> World (what is left)
```

Only the last three steps are new; everything before the send boundary is gtf's path today. With only TF loaded (wpmu's default) the order collapses to TF alone, which is what the 99% compatibility gate measures. While a workspace has focus in wpmu, keys go to the workspace and TF key bindings are suspended (see `KeySuspender`).

### Colour conditions, multi-condition triggers, stats (implemented)

Language-neutral matching code in `trigger` that every matcher uses; each language keeps its own
dispatch rules around it.

```go
// color.go: a condition on the colours of the line's characters (Mudlet's colour triggers)
type ColorMode uint8 // ColorIgnore, ColorDefault, ColorExact
type ColorSel struct{ Mode ColorMode; Color line.Color }
type ColorCond struct{ Fg, Bg ColorSel }       // not both ignored (ErrColorIgnored)
func ColorSelANSI(n int) (ColorSel, error)      // Mudlet's numbers: -1 ignore, -2 default, 0-255
func ParseColorCond(s string) (ColorCond, error) // "fg:2,bg:default"; ColorCond.String writes it
type CellColor struct{ Fg, Bg line.Color }
type ColorCursor interface{ Cursor; Colors() []CellColor } // optional: a cursor's colours
type Palette func(c line.Color, bg bool) uint32 // compare by appearance (nil: by identity)
func (c ColorCond) Runs(cells []CellColor, pal Palette) [][2]int // [begin, end) runs of matching cells

// and.go: AND / multi-line triggers and fire length (TTrigger::match's mIsMultiline, TMatchState)
type Captures struct{ Groups []string; Named [][2]string }
type And struct{ Conditions, Delta int; Spacer func(i int) (int, bool) } // bounded to MaxAndPartials
func (a *And) Line(test func(i int) (Captures, bool)) [][]Captures // the matches this line completed
type FireLength struct{ Lines int }             // Matched(), Next() bool, SetOpen(n)

// stats.go: the stats capability (Mudlet's getProfileStats)
type Stats struct{ Total, Temp, Active, Patterns, ActivePatterns int }
type ProfileStats struct{ Triggers, Aliases, Timers, Keys, Scripts Stats }
func (r *Registry) Stats(world, lang string) ProfileStats
```

`Pattern.Style` "color" carries a `ColorCond` in its text form; `Def.Multi` (the other conditions,
`Delta`, fire length `Lines`) is interpreted by the matcher with `And` and `FireLength`;
`Match.Multi` carries an AND match's captures per condition and `Match.Open` marks a fire-length
fire.

- **JS** (`wpmu.triggers.add`, `abi/testdata/wpmu-abi.d.ts`): `color: {fg, bg}` instead of `pattern`;
  `and: [{pattern, style, nocase} | {color}]`, `delta`, `fireLength`; the handler's event has
  `all` (each condition's groups) and `open`. Colours come from a `ColorCursor`, or from the
  clients' span cursors (`Spans()`), and compare by identity. `wpmu.stats()` counts the world's JS
  definitions and timers (`Registry.Stats(world, "js")`). API version 8.
- **Native Lua** (`wpmu.trigger`): `color = {fg = 2, bg = "default"}` (or `"fg:2,bg:default"`)
  instead of `match`; `all = {pattern | {match, regex, icase} | {color}}`, `delta`, `lines`; the
  match table has `m.all` (each condition's match table) and `m.open`. `wpmu.stats()` counts the
  world's rules and timers (`Runtime.Stats`).
- **Mudlet layer**: `tempColorTrigger`, `tempAnsiColorTrigger`, `tempComplexRegexTrigger` and the
  colour and AND patterns of package triggers run on `ColorCond` (with the main console's palette,
  against the colours the characters had when the trigger pass began) and `And`;
  `getProfileStats` fills `ProfileStats` from the layer's items.
- **TF (proposal, not built)**: TF compatibility stays untouched; an extension option on `/def`
  could add colour conditions (`-Cfg:2,bg:default`, a `ColorCond` in text form, matched before
  `-t`) and an AND list (`-A'pattern2'`... with `-D<delta>`, `-L<lines>`), and `/stats` would print
  `ProfileStats` for the world. Both only apply when given, so no existing TF script changes.
- **Lua error handling**: a caught error closes only the upvalues of the frames it unwinds, at the
  time of the error (Lua 5.1's behaviour); fixed in the gopher-lua fork, v1.1.4 (before it a pcall
  inside a running function cut its closures off from its locals, and under xpcall a failed
  call's stored closures read cleared registers). lang/lua's upvalues_test.go guards it.
- **`lua.Runtime.CallDepth()`** tells an extension which call a Go function was called from (the
  Mudlet layer uses it to tell an alias script's own `expandAlias` from one a script it set off
  makes).

## gmcp: merged state, events, send

```go
package gmcp

// State is loop-owned. One tree per session.
type State struct{ /* ... */ }

// Get returns the value at a dotted path ("Char.Vitals.hp").
func (s *State) Get(session, path string) (json.RawMessage, bool)
// Tree returns the session's merged tree for script bindings.
func (s *State) Tree(session string) map[string]any
// Send sends "Package.Name" data to the game.
func (s *State) Send(session, pkg string, data any) error
// Supports manages Core.Supports for the session.
func (s *State) AddSupports(session string, entries ...string) error
func (s *State) RemoveSupports(session string, entries ...string) error
func (s *State) Supports(session string) []string

// Typed decodes a path into T.
func Typed[T any](s *State, session, path string) (T, error)

type Message struct {
	Session string
	Package string          // "Char.Vitals"
	Data    json.RawMessage // as received
}
```

- **Merge rule:** a message for `A.B` replaces the table at `gmcp.A.B`, as Mudlet does; packages Mudlet merges (its `__needMerge` cases) are merged the same way. CMCP's live data keeps its own RFC 7386 merge patches, applied by the built-in `cmcp-0.2` extension, not by Go.
- **Cobra.\* routing:** there is no CMCP code in Go. The built-in `cmcp-0.2` extension subscribes to `gmcp.Cobra` and to the data packages it holds through these same events (`wpmu.gmcp.on`), sends with `wpmu.gmcp.send`, and, while it is enabled for a world, calls `AddSupports(session, "Cobra 2")` (`wpmu.gmcp.supports.add`) so the game sees the gate.
- **Events** (after the merge, so handlers read the new state): `gmcp.<Package>` for the full name and each parent (`gmcp.Char.Vitals`, `gmcp.Char`), exactly Mudlet's names.
- **Advertised list:** the engine builds `Core.Supports.Set` from what packages, CMCP and media settings add; `Client.Media 2` only when media is on.
- **Permissions:** a package or extension reads and sends a GMCP package only with `gmcp:<package>` (prefix match, so `gmcp:Cobra` covers `Cobra.*`); adding to Core.Supports needs `gmcp:supports`. A world package always may use GMCP on its own world.
- Client.GUI, Client.Media and Client.Map are handled by `pkg` and `media`, and still land in the tree.

## event: the bus and the catalogue

```go
package event

type Event struct {
	Name    string
	Session string // "" for global events
	Args    []any
	Time    time.Time
}

// Bus is loop-owned. Handlers run synchronously, in registration order, each under a call budget.
type Bus struct{ /* ... */ }

func (b *Bus) On(name string, owner perm.Principal, fn func(Event)) Handle
func (b *Bus) Off(h Handle) bool
func (b *Bus) OffOwner(p perm.Principal) int
func (b *Bus) Raise(ev Event)                    // engine and scripts (Mudlet raiseEvent)
func (b *Bus) RaiseTo(owner perm.Principal, ev Event)
```

Engine names are dotted. The Lua binding also raises the Mudlet name with Mudlet's argument order, so unmodified packages see what they expect.

| Engine event | Args | Mudlet name raised by lang/lua |
|---|---|---|
| engine.loaded | - | sysLoadEvent |
| engine.exiting | - | sysExitEvent |
| session.connected | session | sysConnectionEvent |
| session.disconnected | session, reason | sysDisconnectionEvent |
| session.send | text (before it goes; may be edited by aliases) | sysDataSendRequest |
| telnet.option | option, state | sysTelnetEvent |
| gmcp.enabled / gmcp.disabled | - | sysProtocolEnabled / sysProtocolDisabled ("GMCP") |
| gmcp.\<Package\> | package | gmcp.\<Package\> (same name) |
| pkg.download.done | path, size | sysDownloadDone |
| pkg.download.error | error | sysDownloadError |
| pkg.download.progress | done, total | sysDownloadFileProgress |
| pkg.installed | name, kind | sysInstall, sysInstallPackage (or sysInstallModule) |
| pkg.uninstalled | name, kind | sysUninstall, sysUninstallPackage (or sysUninstallModule) |
| pkg.serverui | name or none (baseui:false) | sysServerGuiInstalled |
| pkg.unzip.done / error | path | sysUnzipDone / sysUnzipError |
| pkg.updates | count | - |
| http.done / http.error | method, url, body | sysGetHttpDone, sysPostHttpDone, sysPutHttpDone, sysDeleteHttpDone, sysCustomHttpDone (and \*Error) |
| display.changed | caps, changed fields | sysWindowResizeEvent (when size changed) |
| ui.window.resized | window, w, h | sysUserWindowResizeEvent |
| ui.console.resized | console, cols, rows | sysConsoleSizeChanged |
| ui.label.deleted | name | sysLabelDeleted |
| ui.mouse.press / release | window, button, x, y | sysWindowMousePressEvent / sysWindowMouseReleaseEvent |
| ui.drop | path or url | sysDropEvent / sysDropUrlEvent |
| workspace.command / key / change / activity / closed | workspace, args | - |
| media.started / finished / paused | cue | sysMediaStarted / sysMediaFinished / sysMediaPaused |
| setting.changed | name, value | sysSettingChanged |
| focus.changed | session | sysProfileFocusChangeEvent |
| buffer.shrunk | session, lines | sysBufferShrinkEvent |
| world.added / changed / removed | world | - |
| head.attached / detached | head info | - |
| package.disabled | name, reason (overruns) | - |
| perm.granted / denied | principal, capability | - |

Mudlet's MMCP chat, speech-to-text, UI tour, speedwalk and mapper events (`sysMMCP*`, `sysSTT*`, `sysSpeedwalk*`, `sysMapAreaChanged`...) are raised only once those features exist; until then they are never fired, which is what a Mudlet without them does.

## vfs: permission-checked files

```go
package vfs

// FS is rooted at the owner's private folder
// (DataDir/packages/<id>/files); granted paths appear under "/granted/<name>".
type FS interface {
	Open(name string) (fs.File, error)
	ReadFile(name string) ([]byte, error)   // capped at 16 MiB
	WriteFile(name string, b []byte) error
	Append(name string, b []byte) error
	Remove(name string) error
	Rename(old, newName string) error
	Mkdir(name string) error
	ReadDir(name string) ([]fs.DirEntry, error)
	Stat(name string) (fs.FileInfo, error)
	// Real maps a vfs name to a host path for the user's eyes only (never given to scripts).
	Real(name string) (string, error)
}

var ErrEscape = errors.New("vfs: path leaves the folder") // "..", absolute, symlink out
```

Lua's `io`, `os.remove`, `os.rename`, `lfs` and `table.save/load` (synchronous: they run on a worker while the Lua coroutine yields), JS's `wpmu.fs` (asynchronous, promises), and TF's file commands for packages all go through an FS. The user's own scripts (the `user` principal) get their home folder. Mudlet packages share the world's writable `/profile` plus read-only resources of their own; native packages and extensions get private folders.

A Mudlet package's own folder, `/profile/<name>/`, is a `vfs.Overlay` (25 1.4): a copy-on-write view
of its read-only library copy (`<data>/packages/library/<id>/<version>/`) whose writes go to the
world's data folder (`<data>/packages/<world>/data/<id>/`). Reads fall through to the library copy;
a file of the library copy is copied up when appended to; a deletion of a library file is a
whiteout (`.wh.<name>`, and `.wh..wh..opq` for a folder removed and made again, as OCI layers
record them; names starting with `.wh.` are refused to scripts). Removing the world's data folder
("reset this world's data", `mpkg.Manager.ResetData`) gives the package its own files back.
`RealWrite` hands a database driver a writable host path (the file copied up first).

## store: SQLite only

```go
package store

// DB is one database file per owner, in its folder.
type DB interface {
	Exec(query string, args ...any) (Result, error)
	Query(query string, args ...any) (*Rows, error)
	Close() error
}

// KV is a small key/value table in the same file.
type KV interface {
	Get(key string) ([]byte, bool, error)
	Set(key string, v []byte) error
	Delete(key string) error
	Keys(prefix string) ([]string, error)
}

func Open(path string) (DB, error)

// QueryAll reads every row: column names, and values (int64, float64, string, []byte or nil).
func QueryAll(db DB, query string, args ...any) (cols []string, rows [][]any, err error)
// Async.Query is QueryAll on a store worker (with Get, Set, Delete, Keys, Exec).

// Conn is one connection to one database file, for scripts that drive SQL themselves
// (Mudlet's luasql.sqlite3, the native wpmu.db): statements run in order on the one connection,
// a transaction spans calls (BEGIN/COMMIT are SQL), several cursors may be open at once, and it
// reports SQLite's own row counts, row ids and messages.
type Conn struct{ /* ... */ }

type ConnOptions struct {
	ReadOnly     bool          // mode=ro; the file must exist
	BusyTimeout  time.Duration // wait for another connection's lock (0: "database is locked" at once)
	ResetCursors bool          // a new cursor holds no lock until its first Next (LuaSQL's driver)
}

const Memory = ":memory:" // OpenConn's private in-memory database

func OpenConn(path string, o ConnOptions) (*Conn, error) // rollback journal, not WAL
func (c *Conn) Run(query string, args ...any) (*Cursor, error) // first statement only; nil Cursor for a statement without columns
func (c *Conn) Exec(script string) error                      // every statement (sqlite3_exec): "COMMIT;BEGIN"
func (c *Conn) Changes() (int64, error)                       // sqlite3_changes
func (c *Conn) LastInsertID() (int64, error)                  // sqlite3_last_insert_rowid
func (c *Conn) Close() error                                  // closes its cursors; rolls back an open transaction

type Cursor struct{ /* ... */ }
func (k *Cursor) Columns() []string
func (k *Cursor) DeclTypes() ([]string, error) // sqlite3_column_decltype ("" for an expression)
func (k *Cursor) Next() (bool, error)          // false at the end: the cursor is then finished
func (k *Cursor) Row() []any                   // int64, float64, string, []byte or nil
func (k *Cursor) Close() error

// Error is SQLite's own message (sqlite3_errmsg, "no such table: x") and extended result code;
// Conn and DB return it for a failed statement.
type Error struct{ Code int; Msg string }

func FirstStatement(query string) string // up to the end of the first complete statement
const Version = "3.x.y"                 // the SQLite library's version

// Build tags (SQLite is the only backend; there is no DuckDB):
//   (none)        modernc.org/sqlite, pure Go
//   wpmu_nodb     Open and OpenConn return ErrNoDB; KV falls back to a JSON file
```

Store and database calls never run on the loop: Lua's `db:` and `wpmu.store` are synchronous to the script (a worker runs them while the Lua coroutine yields); JS's `wpmu.store` and `wpmu.db` return promises. A package's own store needs no grant for a world package; an extension declares `store` in its manifest. **Phase 1 exception:** the Mudlet layer's `luasql.sqlite3` and native Lua's `wpmu.db` call `Conn` on the loop, as the layer's file calls do (14, "Phase 1 behaviour"), so a busy timeout there is capped (1 s).

**Safety (every store connection, `Open` and `OpenConn`).** Scripts write the SQL, so the store confines it to its own file on a driver of its own (`store/safe.go`; a connection hook, so it holds for every physical connection `database/sql` opens):

- SQLite's authorizer refuses `ATTACH` of any file (only `ATTACH ''` and `':memory:'`, a temporary or in-memory database, stay; plain `VACUUM` attaches one itself), which also refuses `VACUUM INTO 'file'` (SQLite attaches its target to write it); the functions `load_extension` and `fts3_tokenizer`; and the pragmas `temp_store_directory`, `data_store_directory` and `writable_schema`;
- SQLite's defensive mode is on;
- the file name reaches SQLite as a `file:` URI path with `%`, `?` and `#` escaped, so a name cannot add URI parameters (`?mode=`, `vfs=`, `immutable=`);
- modernc.org/sqlite is built without extension loading; the authorizer refuses it again in case.

The folder a script's database lives in is the caller's choice and must already be confined (vfs `Real` of a checked path, or a folder of the owner's own); `OpenConn` itself opens the path it is given.

**Scripts' databases.** Three surfaces over the same capability:

| Surface | What a script names | Where the file is |
|---|---|---|
| Native Lua `wpmu.db.open(name)` → `db:query(sql, ...)` (rows keyed by column, and the column names), `db:exec(sql, ...)` (rows changed, last rowid), `db:rows(sql, ...)` (iterator), `db:script(sql)` (every statement), `db:close()` | a name: letters, digits, `_ - .`, not starting with `.` (`lua.ValidDBName`), or `:memory:` | the host's choice through the optional `lua.DBHost.OpenDB(world, owner, name) (*store.Conn, error)`: one folder per world and owner; without a DBHost, `wpmu.db.open` answers `nil, "databases are not available in this client"` |
| JS `wpmu.store.db.query(sql, ...args)` → `Promise<rows>` (objects keyed by column), `wpmu.store.db.exec(sql, ...args)` → `Promise<{changes, lastId}>` (`types/wpmu-cmcp.d.ts`, `StoreDB`) | nothing: the package's own `store.sqlite` (with its KV table) | `<storage root>/<world>/<kind>-<id>/store.sqlite` (lang/js `Stores`) |
| Mudlet `luasql.sqlite3`: `env:connect(path)` (14, "luasql.sqlite3") | a path in the Mudlet file area, as `io.open` takes | the player's own scripts: that path in `/profile` (Mudlet's `Database_<name>.db`); a package's `/profile/Database_<name>.db`: `<world's Mudlet area>/.databases/<package>/` |
| TF (proposed, not built) | `/db open <name>`, `/db exec <name> <sql>`, `/db query <name> <sql>` printing rows; `db(name, sql)` returning the first column of the first row | as native Lua's, owner `user` |

**One file per database, not one per world** (chosen 2026-12-03 with luasql, as the owner asked, with the reasons below; answers doc 16's open question 12 unless the owner overrides it; 16, 3.3): each name or connect path is its own SQLite file in the owner's namespace. Mudlet's `db:` and LuaSQL need it: a database is a file a script can test with `io.exists` and delete with `os.remove` (Mudlet's own DB_spec does both), two databases may both have a sheet called `people` (one shared file would have to rewrite table names inside arbitrary script SQL, which cannot be done reliably and would be a way round the rules), each connection has its own transaction and locks, and `VACUUM`, `sqlite_master` and `PRAGMA table_info` see one database. Packages are separated by folder instead of by table prefix, and nothing needs `ATTACH`, which therefore stays refused.

## fetch: https with a sha256 cache

```go
package fetch

// Client fetches https resources for one owner. Runs on a worker; the result
// is posted back to the loop. Checked against perm ("net:<host>"); a world
// package may always fetch from its own game's announced pack URLs ("fetch:game-packs").
type Client interface {
	Get(ctx context.Context, url string, o Options) (Result, error)
}

type Options struct {
	SHA256  string // expected hash; a mismatch is ErrHash and nothing is cached
	MaxSize int64  // 0 = the owner's default cap
}

type Result struct {
	Body      []byte
	SHA256    string
	FromCache bool // served from DataDir/cache/<sha256>, zstd-compressed
}
```

Scripts see it as `wpmu.fetch(url, {sha256, maxSize})`: a promise in JS, synchronous to the script in Lua (the coroutine yields). http only where the world allows it. The `cmcp-0.2` extension fetches 0.2 packs through it.

Any request (scripts' web requests, Mudlet's getHTTP family):

```go
// Do sends any method with headers and a body. An HTTP error status is a Response, not an
// error; errors are the scheme (ErrHTTP, ErrScheme), ErrMethod, redirects, transport, ErrTooLarge.
func (cl *Client) Do(ctx context.Context, req Request, progress func(Progress)) (Response, error)

type Request struct {
	Method  string            // "" = GET; any HTTP token
	URL     string
	Header  map[string]string // User-Agent replaces the client's
	Body    []byte
	MaxSize int64             // 0 = the client's cap
}
type Response struct {
	URL     string            // final, after redirects
	Status  int               // 0: no response arrived
	Reason  string
	Headers []Header          // {Name, Value}
	Cookies map[string]string // the client's jar for URL (Config.Jar), else what the response set
	Body    []byte
}
type Progress struct{ Got, Total int64 } // Total -1 while unknown; the last call has Total == Got

// Gate runs scripts' requests for one engine (loop-owned): the URL checked by the owner's client,
// net:<host> decided by perm (the user's scripts allowed; a package asks once per host, and
// concurrent requests to that host share the question), then Do on a network worker. progress
// and done run on the loop, always after Do returns; done exactly once. ErrDenied, ErrUnavailable.
type Gate struct {
	Loop   *core.Loop
	Src    core.Source
	Perm   *perm.Manager                    // nil allows every host
	Client func(p perm.Principal) *Client   // the owner's client: world http rule, jar, cap
}
func (g *Gate) Do(p perm.Principal, req Request, why string, progress func(Progress), done func(Response, error))
```

Scripts see it as `wpmu.http.request(url, {method, headers, body, maxSize})`: a promise in JS
resolving to `{status, reason, url, ok, headers, cookies, text}` (rejecting when no response
arrived); in Lua `wpmu.http.request(url, opts, function(resp, err) ... end)` with `resp` =
`{status, reason, url, headers, cookies, body}`. Lua reaches it through the optional
`lua.HTTPHost` (`HTTP(world, owner, req, progress, done)`), which the clients implement over a
`fetch.Gate` with their perm manager; Go extensions call `lua.Runtime.HTTP` (a host without
`HTTPHost` fails every request with `ErrUnavailable`, still asynchronously). TF (proposal, not
built): `/http [-m<method>] [-h<name>=<value>] [-b<body>] <url> <macro>`, the macro called with
the status and body. Mudlet's `getHTTP`, `postHTTP`, `putHTTP`, `deleteHTTP`, `customHTTP` and
`downloadFile` are thin wrappers over `lua.Runtime.HTTP` (14, "HTTP").

## timer

```go
package timer

type ID uint64

// Timers is loop-owned and uses the loop's clock.
type Timers struct{ /* ... */ }

func (t *Timers) After(d time.Duration, owner perm.Principal, fn func()) ID  // Mudlet tempTimer
func (t *Timers) Every(d time.Duration, owner perm.Principal, fn func()) ID
func (t *Timers) Stop(id ID) bool
func (t *Timers) StopOwner(p perm.Principal) int
func (t *Timers) Remaining(id ID) (time.Duration, bool)
```

TF's `/repeat` and `/at` keep gtfparser's own scheduler semantics, driven by the loop's clock (`NextDue`/`RunDue` as today).

### Suspending a script

The same suspension serves a Lua breakpoint in phase P1 of 24-execution-contexts.md (the
debugger hook yields the script's coroutine at an instruction boundary), and replies between
execution contexts.

The engine loop never sleeps for a script (02-concurrency.md). A script call that has to wait for
something (a delay, an event, a worker's result, later a message from another world lane, 24)
suspends instead, and the loop resumes it when that completes. This is one engine primitive, not a
per-function special case; `wait` is only its first user.

```go
package lua // lang/lua coro.go

// Every engine call into Lua (triggers, aliases, keys, timers, event handlers, package load code,
// the console) runs as the body of a coroutine (a small pool of finished ones is reused).
func (r *Runtime) Suspend(L *glua.LState, spec SuspendSpec) (*Suspension, int) // return the int
type SuspendSpec struct {
	Fn            string         // the Lua function, for its errors
	Timeout       time.Duration  // resume on its own after this; NoTimeout: never
	TimeoutValues []glua.LValue  // what the call returns then
	OnEnd         func()         // once: resumed, timed out or cancelled (drop the work started)
}
func (s *Suspension) Resume(vals ...glua.LValue) // on the loop (a worker posts first); a later turn
func (r *Runtime) CallWith(o CallOpts, fn *glua.LFunction, args ...glua.LValue) (glua.LValue, error)
type CallOpts struct {
	Kind         CallKind
	Owner, World string
	Alive        func() bool // asked before a resume: false drops the run
	NoSuspend    string      // the call needs its answer at once: suspending is an error naming this
}
type WaitHook interface{ SuspendScript() (before, after func()) } // an extension's per-run state
```

- **Awaitables.** A Go function starts the work, calls `Suspend` and returns its result; whatever
  completes the work calls `Resume` with the values the suspended call returns. A timer (`wait`,
  `wpmu.sleep`), an event (`waitForEvent` outside test mode), a worker result (`wpmu.http.fetch`
  over `Runtime.HTTP`); the same shape serves cross-lane messages later.
- **Where it may not yield**: under `pcall`, a metamethod, a generic-for iterator, a sort
  comparator or gsub's function (gopher-lua fork: `LState.CanYield`, as Lua 5.1 refuses the same),
  in a call nested inside another script's call, in a coroutine the script made, in a `NoSuspend`
  call (a Lua trigger condition). There the call raises `<fn>() can't be used here: ...`. The
  script's own coroutine is invisible to it: `coroutine.running()` is nil at its top level and
  `coroutine.yield` fails there, as on Lua's main thread.
- **Cancellation**: a suspended run is never resumed (its `OnEnd` runs, the coroutine is collected)
  when its owner is unloaded or reloaded (a package disabled or uninstalled), the runtime reloads or
  closes (the world goes), `Alive` says no (Mudlet: the world's scripts turned off after breaches;
  a permanent item deleted).
- **Limits** (`core.ScriptLimits`): `script_max_waits` suspended runs per world,
  `script_max_waits_package` per owner, `script_max_wait_time` suspended in all by one run. Each
  resumption runs under a fresh instruction and heap budget and the watchdog, like a call.
- **A suspended call answers nil** to its caller at once (a trigger's return value is not used).
- **Which calls may suspend**: in Lua, `wait`, `waitForEvent` (outside test mode), `wpmu.sleep`,
  `wpmu.http.fetch`. Everything else that completes later stays **async only** (a callback or an
  event): `wpmu.http.request`, Mudlet's `getHTTP` family and `sysGetHttpDone`, `wpmu.call_async`,
  the store calls. In JS every async call is a promise (`await` it): `wpmu.sleep`, `store.*`,
  `http.request`, `cmcp.cmd`. TF has no suspension: `/repeat`, `/at` and timers run later.

## media

```go
package media

// Cue is Client.Media's fields (MCMP), also used by scripts, MXP sound tags and CMCP sound packs.
type Cue struct {
	Name, URL, Key, Tag string
	Type                string  // sound | music | video
	Volume              int     // 1-100
	Pan                 float64 // -1..1
	Loops, Priority     int
	Continue            bool
	Start, Finish       time.Duration
	FadeIn, FadeOut     time.Duration
	Close               bool
}

type Player struct{ /* ... */ }

func (p *Player) Play(session string, c Cue) error
func (p *Player) Stop(session string, match Cue) int
func (p *Player) Pause(session string, match Cue) int
func (p *Player) Load(session string, c Cue) error   // cache only
func (p *Player) Mute(session string, on bool)
```

The engine decides and caches (in the world's media folder, names checked); the head plays. A head without sound ignores cues.

## display: what the screen can do

```go
package display

type Frontend string // "gui" | "tui" | "headless"

type Caps struct {
	Frontend Frontend
	Client   struct{ Name, Version string }
	Depth    int // 16, 256 or 16777216; 0 headless
	Cols, Rows       int
	CellW, CellH     int // px, 0 when unknown
	Width, Height    int // px, GUI
	UTF8, Wide, Emoji, Braille bool
	Blocks   string // "eighths" | "halves" | "none"
	Images   string // "native" | "kitty" | "iterm" | "sixel" | "none"
	Mouse    struct{ Buttons, Motion, Wheel, Drag bool }
	Links    string // "native" | "osc8" | "none"
	Fonts    bool   // proportional fonts available
	Sound    struct{ Play, Positional, TTS bool }
	FPS      int
	Reader   bool   // a screen reader is active
	Workspace string // "window" (GUI: window, tab or dock) | "altscreen" (TUI) | "none" (headless)
	AltScreen bool   // the terminal supports the alternate screen
}

type Level int // Absent, Degraded, Full

// Registry is loop-owned.
type Registry struct{ /* ... */ }

func (r *Registry) For(session string) Caps        // the session's focused head
func (r *Registry) Head(id string) (Caps, bool)
func (r *Registry) Supports(session, feature string) Level // "gauge.gradient", "ui.workspace"...
```

- Scripts see this as `wpmu.display()` and `wpmu.supports(feature)` (true/false plus a degraded flag) and the `display.changed` event.
- A session's caps are its **focused head's**; a headless session reports `headless`, depth 0, until a head attaches.
- The feature names come from the widget standard (04); each widget declares its level per front end.
- wpmu (gtf today) detects depth and features with the terminal detection in 04 and stops forcing 256 colours.
- Mudlet compatibility: on our client `getMudletVersion()` returns the Mudlet version we emulate; `wpmu` existing is how a package detects us; `getClientInfo().name` is "WaypointMU".

## perm: principals, capabilities and the push policy

```go
package perm

type Kind int
const (
	User      Kind = iota // the person's own scripts and typed commands
	WorldPkg              // a package for one world (Mudlet or CMCP JS)
	Extension             // a client extension
	Game                  // the game itself (GMCP requests)
)

type Principal struct {
	Kind  Kind
	ID    string // package or extension id
	World string // for WorldPkg and Game
	Hash  string // sha256; grants key on the signer key, or on this hash when unsigned
}

// Capability strings, as shown in prompts and manifests.
type Capability string

type Decision int
const (Allow Decision = iota; Deny; Ask)

type PushPolicy int
const (PushNever PushPolicy = iota; PushAsk; PushAutomatic)

// Manager is loop-owned; remembered grants persist as 06 gives: wpmu's ~/.wpmu/grants.tf
// (/grant lines) and the WaypointMU Client's permissions.json (perm.WriteTF/WriteJSON).
type Manager struct{ /* ... */ }

func (m *Manager) Check(p Principal, c Capability) Decision
// Request asks the user through the focused head (async); done runs on the loop.
func (m *Manager) Request(p Principal, c Capability, why string, done func(granted bool))
func (m *Manager) Grant(p Principal, c Capability, remember bool) error
func (m *Manager) Revoke(p Principal, c Capability) error
func (m *Manager) Grants(p Principal) []Grant

// Mudlet Client.GUI pushes: global default PushNever, per-world override.
func (m *Manager) MudletPush(world string) PushPolicy
func (m *Manager) SetMudletPush(world string, p PushPolicy) error

type Grant struct {
	Principal Principal
	Cap       Capability
	Since     time.Time
	Remember  bool
}
```

### Capability strings

The base set (C8) plus the capabilities extensions need to act on sessions and the UI:

| Capability | Grants |
|---|---|
| `fs:read:<path>`, `fs:write:<path>` | files outside the owner's own folder |
| `net:<host>` | https to a host |
| `fetch:game-packs` | the game's announced pack URLs (world packages have it implicitly) |
| `worlds:all` | act on every world, not only the one it was opened on |
| `ui:client` | client UI outside the world's own area (menus, toolbars) |
| `ui:world` | widgets in the world's own area (world packages have it implicitly) |
| `ui:workspace` | open its own workspaces (11) |
| `session:capture` | quiet reads with `Session.Capture` on the session it was opened on |
| `session:send` | send commands to the session it was opened on, only after a user action in its own UI |
| `gmcp:<package>` | read and send that GMCP package (prefix match) |
| `gmcp:supports` | add entries to Core.Supports |
| `store` | its own store and KV (implicit for world packages) |
| `process` | run programs (never granted to a pushed package) |
| `notify` | desktop notifications |
| `media` | play sound |

Session-scoped capabilities (`session:*`, `gmcp:*`) are granted per world: opening an extension on another world asks once for that world.

| Principal | Gets without asking | Asks for |
|---|---|---|
| User | everything, incl. process | - |
| CMCP 0.3 JS package (world) | its own folder and store, its world's session, GMCP, widgets in its world's area, sound | other hosts, notifications, files outside, client UI |
| Mudlet package (world) | the same sandbox; installing it follows MudletPush (Automatic, Ask, Never) | the same as JS; `process` is never granted to a pushed package |
| Extension | what its manifest lists, once approved at install | anything not in the manifest |
| Game | GMCP traffic only | - |

Grants are keyed by the package's signer key, or by its hash when it is unsigned: a signed upgrade keeps its grants unless it asks for new permissions; an unsigned upgrade (a new hash) asks again.

## pkg: install, upgrade, rollback, hash pinning, registry sources

```go
package pkg

type Kind string // "world-package" | "extension" ("cmcp-js" is only an internal name; "mpackage" for registry-listed Mudlet packages)

type Language string // "lua" | "js" | "tf"

type Manifest struct {
	ID, Name, Version string
	Kind        Kind
	Language    Language
	Entry       string             // main file
	World       string             // "" for extensions
	Permissions []perm.Capability  // extensions and JS packages
	Needs       Needs
	Deps        map[string]string  // registry id -> semver range (caret); flat resolution
	SHA256      string
	Sig         *Signature         // optional, ed25519 (CMCP pack form)
}

type Needs struct {
	Engine   string   // semver range, e.g. "^0.1.0"
	Features []string // wpmu.supports names the front end must have ("widget.gauge", "ui.workspace")
	API      int      // JS/Lua API version (CMCP 0.3 packages: "api")
	Edition  string   // CMCP edition for game packages, e.g. "0.3"
}

type Installed struct {
	Manifest
	Dir       string    // DataDir/packages/<id>/<sha256>
	Installed time.Time
	Previous  string    // sha256 kept for rollback
	Enabled   bool
	Pinned    string    // version the user pinned, "" = follow updates
	Builtin   bool      // embedded in this build
}

// Offer is a game's push (Client.GUI or a CMCP pack announcement).
type Offer struct {
	Session string
	Kind    Kind
	Name    string
	Version string
	URL     string
	SHA256  string // CMCP gives it; Client.GUI does not
	BaseUI  *bool  // Client.GUI baseui
}

type Manager struct{ /* ... */ }

// HandleOffer applies the policy: CMCP JS = install and run;
// Mudlet = MudletPush (Never drops it with one notice per world,
// Ask asks with URL, size, sha256, version; Automatic installs).
func (m *Manager) HandleOffer(o Offer)

func (m *Manager) Install(src Source, world string) (*Installed, error) // async fetch inside
func (m *Manager) Uninstall(id, world string) error
func (m *Manager) Rollback(id, world string) error
func (m *Manager) Enable(id, world string, on bool) error
func (m *Manager) Pin(id, world, version string) error // "" unpins
func (m *Manager) List(world string) []Installed
func (m *Manager) Pinned(id, world string) (sha256 string, ok bool)

type Source struct {
	URL      string // https only unless the world allows http
	Path     string // a local .wpk (tar+zstd), .mpackage (zip), .xml or folder
	Registry string // a registry id ("object-editor"); resolved through Sources
}
```

### Item trees (pkg/itemtree)

A world's persistent script items: the player's own triggers, aliases, timers, keys, buttons and
scripts (owner `profile`) and the ones each package brought (owner `pkg:<name>`), in trees of
groups, as Mudlet keeps them. The tree is the model only (structure, ids, names, the player's
switches, what each item does); running the items is the language layer's, which keeps its own
state in `Item.Runtime` and hears every change through `Watch`. Loop-owned, not safe for
concurrent use. `pkg/mpkg` parses Mudlet documents straight into these items (`mpkg.Item` is
`itemtree.Item`).

```go
package itemtree

type Item struct {
	Kind, Name, Script, Command string
	Active, Folder              bool   // Active: the player's switch
	PackageName                 string // Mudlet's packageName element
	Patterns []Pattern; Regex string; Interval time.Duration; KeyCode, KeyMods int; ... // per kind
	Children []*Item
	ID     int    // unique per kind (shared with the host's temporary items through Alloc)
	Parent *Item
	Owner  string // OwnerProfile or "pkg:<name>"
	Runtime any   // the running layer's state
}
func (it *Item) Ancestors() []*Item      // nearest first
func (it *Item) AncestorsActive() bool
func (it *Item) Walk(f func(*Item))

type Tree struct{ Alloc func(kind string) int /* ... */ }
func New() *Tree
func (t *Tree) Add(parent, it *Item)          // ids, parent links, owner inherited (profile at the top)
func (t *Tree) Remove(it *Item)
func (t *Tree) RemoveOwner(owner string)      // a package's items, wherever they hang
func (t *Tree) Get(kind string, id int) *Item
func (t *Tree) Named(kind, name string) []*Item
func (t *Tree) Newest(kind, name string) *Item
func (t *Tree) Find(kind, name string, exact, caseSensitive bool) []int // id order
func (t *Tree) Owned(kind, owner string) []*Item
func (t *Tree) Roots(kind string) []*Item
func (t *Tree) Walk(kind string, f func(*Item))
func (t *Tree) Count(kind string) (total, active int)
func (t *Tree) NextID(kind string) int
func (t *Tree) Changed(it *Item)              // an edit to an item's fields
func (t *Tree) Watch(f func(Change)) (cancel func()) // Added, Removed, Changed
func WriteXML(w io.Writer, byKind map[string][]*Item, keep func(*Item) bool) error // a MudletPackage document
```

Persistence: the player's items are saved as a Mudlet profile document in the world's Mudlet file
area, `/profile/current/<yyyy-MM-dd#HH-mm-ss>.xml` (Mudlet's place and name), two seconds after a
change (one file per session) and by `saveProfile`; the newest file there is read when the world's
Mudlet layer starts (items a Mudlet profile carries for its packages, `packageName` set, are left to
the package manager). A package's items come from its own documents each time it loads and are
never written into the profile.

Bindings: Lua `wpmu.items.add/get/find/ancestors/enable/remove` (host interface
`lua.ItemTreeHost`), JS the same names (`js.Options.Items`, `abi/testdata/wpmu-abi.d.ts`), Mudlet's
`perm*`, `findItems`, `ancestors`, `isAncestorsActive`, `exists`, `isActive`, `getScript`,
`setScript`, `getKeyCode`, `getProfileStats`, `saveProfile` (the Mudlet layer over
`mudlet.Options.Items`). A package's code makes items owned by the package and may change only its
own. TF (proposed, not built): `/item add <kind> <name> [-p<parent>] [-r<regex>] [-t<secs>] =
<body>`, `/item list <kind> [<name>]`, `/item on|off <kind> <id|name>`, `/item rm <kind> <id>`,
with the same owner rule; TF's own `/def` triggers stay TF's.

### Stopwatches (core.StopWatches)

```go
package core
const MaxStopWatchMillis int64 = 1e15 // 1e12 seconds either way
type StopWatches struct{ /* ... */ }  // loop-owned, numbered from 1 (lowest free), optionally named
func NewStopWatches(now func() time.Time) *StopWatches
func (s *StopWatches) Create(name string) (id, taken int)
func (s *StopWatches) Get(id int) *StopWatch
func (s *StopWatches) Find(name string) int // "" the first unnamed one
func (s *StopWatches) IDs() []int
func (s *StopWatches) Delete(id int) bool
func (s *StopWatches) Start(w *StopWatch) bool
func (s *StopWatches) Stop(w *StopWatch) bool
func (s *StopWatches) Reset(w *StopWatch) bool
func (s *StopWatches) Adjust(w *StopWatch, ms int64)
func (s *StopWatches) Elapsed(w *StopWatch) int64
```

Mudlet's stopwatch functions are hooks over it. Not yet bound in Lua/JS `wpmu.*` (proposed:
`wpmu.stopwatch.create/start/stop/reset/adjust/elapsed/list`); persistent stopwatches are kept for
the session only.

### Registry sources

The registry design is 11. The client side:

```go
// RegistrySource is one package index: the WaypointMU registry (signed manifest.json)
// or Mudlet's repository (read-only, unsigned).
type RegistrySource struct {
	Name    string // "wpmu" | "mudlet" | a developer folder
	URL     string
	Signed  bool
	Enabled bool
}

type Listing struct {
	ID, Title, Summary, Kind, Lang string
	Tags      []string
	Games     []string // host patterns for "recommended for this game"
	Status    string   // active | deprecated | pulled
	Builtin   bool
	Source    string   // RegistrySource name
}

func (m *Manager) Sources() []RegistrySource
func (m *Manager) SetSource(name string, enabled bool) error
// Refresh fetches indexes (ETag, at most daily unless forced); done runs on the loop.
func (m *Manager) Refresh(force bool, done func(error))
func (m *Manager) Search(q string, forWorld string) []Listing
func (m *Manager) Updates() []Update // installed packages with a newer compatible version

type Update struct {
	ID, World, From, To string
	NewPermissions []perm.Capability // non-empty: the update asks again
}
```

- The registry index and owner manifests are verified (registry key, then the owner key pinned in the registry, then each file's sha256) before anything is cached. Delivery is a `.wpk` release or `files` (raw files at a pinned commit, each with its sha256).
- **Built-in packages** (embedded in the build, e.g. `cmcp-0.2`, and in the WaypointMU Client `object-editor`): the active copy is the user's pin if set; otherwise the newest signed version, embedded or from the registry, whose `Needs` match this engine and front end; the embedded copy is the fallback whenever a registry version fails a check or stops matching.
- Files are stored under their hash, never a name from the URL; size caps: Mudlet packages 20 MB download, `.wpk` packages 4 MiB compressed and 16 MiB unpacked.
- Upgrade: install the new one, then remove the old; on failure restore the old one.
- Install reads `.wpk` (tar+zstd, our format), `.mpackage` (zip) and Mudlet `.xml`.
- A CMCP JS package whose hash changes without a version change is refused; pins are per (game origin host:port, package id, version), grants per world.
- Events: `pkg.download.*`, `pkg.installed`, `pkg.uninstalled`, `pkg.updates`, with Mudlet's `sysDownload*`, `sysInstall*`, `sysServerGuiInstalled`.

## head: attached displays and forwarding hooks

A head is anything that shows the engine to a person: wpmu's terminal, the WaypointMU Client's window, or a remote client over SWP. The wire format is in 05; this is the Go side.

```go
package head

type ID string
type Kind string // "gui" | "tui" | "remote"

// Head is implemented by front/gui, front/tui and swp peers.
type Head interface {
	ID() ID
	Kind() Kind
	// Deliver writes one batch to the display. It runs on the head's writer goroutine,
	// which the Hub owns together with the head's bounded outbox (six classes, resync on
	// overflow, never blocks the engine); every head's drop rules live in one place.
	// Capabilities are reported to the Hub with SetDisplay, not read from the head.
	Deliver(batch []Message) error
	Close(reason string)
}

// Message is one forwarded item; its class (entry, model, state, cue,
// ephemeral, reply) decides retention and the drop rule.
type Message struct {
	Class   Class
	Session string
	Seq     uint64 // entries only
	Rev     uint64 // model and state
	Payload any    // line.Line, *ModelPatch (incl. workspaces), status rows, media.Cue...
}

// Input is what heads post back.
type Input struct {
	Head    ID
	Session string
	Kind    InputKind // Line | Key | Click | Resize | Caps | Focus | WorkspaceCmd
	Text    string
	Key     string
	Click   *ui.Action
	Caps    *display.Caps
}

// Hub is the forwarding layer the engine posts to. Loop-owned.
type Hub struct{ /* ... */ }

func (h *Hub) Attach(hd Head) error   // queues snapshot, model and state for the head
func (h *Hub) Detach(id ID)
func (h *Hub) Post(m Message)         // non-blocking; never fails
func (h *Hub) Echo(headID string, spans []line.Span) // head-only text: not retained, not replayed
func (h *Hub) SetModelVariant(headID, session string, p *ModelPatch)
func (h *Hub) List() []Info
func (h *Hub) Primary(session string) (ID, bool) // the head whose size the game is told
// Input is how a head's goroutine hands input to the loop.
func (h *Hub) Input(in Input)
func (h *Hub) AddHooks(owner string, hk Hooks) (remove func())

// Verdict is what a filter decides for one head.
type Verdict int

const (
	Keep    Verdict = iota // forward unchanged (the default)
	Replace                // forward the hook's modified copy
	Skip                   // not shown to this head; seq stays contiguous
)

// Hooks are registered by language bindings. Every method runs on the
// engine loop with a 2 ms budget per call; an overrun, error or panic
// switches the hook off for that head and forwarding continues.
type Hooks interface {
	Attached(h Info)
	Detached(h Info, reason string)
	DisplayChanged(h Info)
	FilterEntry(h Info, e *Entry) Verdict
	FilterModel(h Info, p *ModelPatch) Verdict
	Input(h Info, in *Input) Verdict
}

type Info struct {
	ID      string
	Device  string // device id for remote heads
	Name    string
	Role    Role   // Viewer, Operator, Admin, Local
	Remote  bool
	View    string // the session the head is looking at
	Display display.Caps
}
```

Script names, as in 05's hook section: `wpmu.head.on("attach"|"detach"|"display", fn)`, `wpmu.head.filter`, `wpmu.head.filterModel`, `wpmu.head.onInput`, `wpmu.head.echo`, `wpmu.head.variant` and `wpmu.head.list` in Lua and JS; TF hooks `HEAD_ATTACH`, `HEAD_DETACH`, `HEAD_DISPLAY`. A head that is gone is dropped silently.

Workspaces are part of the forwarded model: a remote head draws a workspace exactly as a local one, and its menu commands, key presses and dialog answers come back as `Input` of kind `WorkspaceCmd`.

### The input line

The world's input line in the front end, as scripts reach it (`head/input.go`): Lua and JS
`wpmu.input`, and Mudlet's command-line functions on top of it.

```go
package head

// InputLine is implemented by each front end over its own input line (wpmu: the terminal input
// line; the WaypointMU Client: its input box). Loop-owned.
type InputLine interface {
	InputText(world string) string      // "" while the game asks for hidden input
	SetInputText(world, text string)    // "" clears
	AppendInputText(world, text string)
	SelectInputText(world string)
	Completions(world string) *Completions // owned by the front end; its Tab completion reads it
}

// Completions: extra Tab-completion words and words never offered. Zero value ready.
type Completions struct{ /* ... */ }
type CompletionList int // Suggest | Block
func (c *Completions) Add(l CompletionList, word string)
func (c *Completions) Remove(l CompletionList, word string)
func (c *Completions) Clear(l CompletionList)
func (c *Completions) List(l CompletionList) []string
func (c *Completions) Complete(prefix string, from []string) []string // suggestions, then from; no blocked words
```

- **Hidden input is never readable.** While the game has asked for a password (telnet ECHO taken),
  `InputText` answers "" and text set goes into what the player types unseen.
- **Bindings**: Lua and JS `wpmu.input.get()`, `set(text)`, `append(text)`, `clear()`, `select()`,
  `suggest(word)` / `unsuggest` / `clearSuggestions()`, `block(word)` / `unblock` /
  `clearBlocks()`, `completions()` (`{suggest, block}`). The Lua host implements `lua.InputHost`
  (`InputLine() head.InputLine`), the JS binding takes `js.Options.Input`. TF: none yet; proposed
  `/input [text]` (get/set, as TF's `/input` already inserts text) and `/complete -a|-r|-b word`.
- **Mudlet's** `printCmdLine`, `getCmdLine`, `appendCmdLine`, `clearCmdLine`, `selectCmdLineText`
  and the suggestion and blacklist functions reach it for the command line "main"; named command
  lines are the layer's `cmdline` nodes (14-mudlet-functions.md, "Command lines").

## ui: the Go types the widget tree hangs on

The widget catalogue (which widgets, their properties, how each degrades) is the widget standard (04). These are the containers it fills.

**Current behaviour of waypointmu/ui (v0.0.15), where it differs from the types below:**
- A tree's owner is a plain string until `perm.Principal` exists; the type changes when `perm` lands.
- `Trees.Snapshot` returns a `Snapshot` (each tree with its surface, owner, session and a per-tree `seq`) rather than `[]*Node`: a follower needs the seq to detect a missed patch.
- Bindings are data paths only (`@root.a.b`, CMCP's `@root.Pkg.Name:field`). CMCP's expression language can be added behind the same `Bind` call when cmcp-0.2 needs it.

```go
package ui

type NodeID string

type Value = any // string, float64, bool, []any, map[string]any (JSON-shaped)

type Node struct {
	ID       NodeID
	Widget   string            // catalogue name: "label", "gauge", "console", "editor", "menubar"...
	Props    map[string]Value
	Bind     map[string]string // prop -> data path ("@gmcp.Char.Vitals.hp")
	On       map[string]Action // event -> action
	Layout   Layout
	Children []*Node
}

type Layout struct {
	Dir             string // "row" | "col" | "stack" | "grid" | "abs"
	X, Y, W, H      string // x, y, w, h placement with dir "abs": "50%", "20px", "12c", "100%-2c"
	MinW, MinH      string
	Gap, Pad        string
	Weight          float64
	Only            []string // front ends that show this node ("gui", "tui"); empty = all
	GUI, TUI        *Layout  // per-front-end overrides: layout.gui / layout.tui
}

// Action is what a click or change does: a command run as if typed (CMCP's rule),
// or a script callback by id, for any package running in the engine. A remote head
// triggers it only by sending head.act, which the engine routes to the callback.
type Action struct {
	Command  string
	Callback string
	Args     map[string]Value
}

type Surface struct {
	Kind  string // "screen" | "panel" | "dock" | "float" | "overlay" | "workspace"
	Dock  string // "left" | "right" | "top" | "bottom"
	Title string
}

type Patch struct {
	Op    PatchOp // Mount | Unmount | Replace | SetProp | SetLayout | Insert | Remove
	Tree  string
	Node  NodeID
	Prop  string
	Value Value
	Sub   *Node
	Index int
}

// Trees is loop-owned: one tree per owner and surface.
type Trees struct{ /* ... */ }

func (t *Trees) Mount(owner perm.Principal, session string, s Surface, root *Node) (tree string, err error)
func (t *Trees) Apply(tree string, p []Patch) error
func (t *Trees) Unmount(tree string) error
func (t *Trees) Snapshot(session string) []*Node
func (t *Trees) Emit(tree string, node NodeID, ev string, v Value) // from heads, on the loop

// Bind binds a prop to a data path ("@gmcp.Char.Vitals.hp", "@cmcp.Space.Damage.Stat:hull.cur").
// The host re-evaluates bound props when the data changes, without calling into the script.
func (t *Trees) Bind(tree string, node NodeID, prop, path string) error
// SetData publishes a script-owned data tree ("cmcp") that bindings can read.
func (t *Trees) SetData(owner perm.Principal, session, root string, v Value) error
```

The `console` widget (04's catalogue, `ui/catalogue.go`) is a buffer the owner fills: `lines`
(logical lines as runs; a front end wraps them at its own width, never the engine), `max` (the most
lines it keeps), `stamps` (draw each line's arrival time in a gutter before it) and `times`
(`times[i]` is line i's arrival time in ms since the epoch, 0 for none). wpmu draws the gutter as
"hh:mm:ss.zzz ", blank on the rows a wrapped line continues on. The Mudlet layer fills these from
its console model (setConsoleBufferSize, enableTimeStamps); Lua and JS set them through
`wpmu.ui.mount`/`apply` like any prop (`ConsoleProps` in `types/wpmu-ui.d.ts`).

Script names: `wpmu.ui.mount`, `wpmu.ui.apply`, `wpmu.ui.unmount`, `wpmu.ui.bind` and `wpmu.ui.setData`. The built-in `cmcp-0.2` extension, the client's first QuickJS module, turns 0.2 layout packs into nodes with these calls and keeps its merge-patched data in a `cmcp` data tree, so live values update widgets without a JS call per value.

### Images and style sheets (ui/img, ui/qss)

`ui/img` describes an image from its bytes without decoding its pixels, for anything that has to
lay out around an image before a front end draws it. It never opens a file: callers pass bytes they
were allowed to read (a script's files, a package's, the Mudlet layer's file area).

```go
package img

type Info struct {
	Format        string // "png", "jpeg", "gif", "svg"
	Width, Height int    // px; an SVG's document size (width/height in px, pt, in, cm, mm; else its viewBox)
	Frames        int    // a GIF's frame count; 1 for a still image
}

func Read(data []byte) (Info, error)  // ErrUnknown for bytes that are no PNG, JPEG, GIF or SVG
func Movie(data []byte) (Info, error) // a GIF only (what a label can play)
func (Info) Animated() bool
```

Script names: `wpmu.ui.imageInfo(data)` in Lua (the image's bytes; answers `{format, width,
height, frames}` or nil and a message) and `wpmu.ui.imageInfo(path)` in JS (a path in the
script's own files, `wpmu.fs`; a promise of `ImageInfo`, `types/wpmu-ui.d.ts`; APIVersion 10). TF has no images.

`ui/qss` edits Qt style sheets and label rich text as text, so a sheet stays what its author wrote
except for the declaration changed: `WithBackgroundColor(sheet, c)` writes or replaces
`background-color` (never `selection-background-color`), `WithoutBackgroundImage(sheet)` takes the
`background-image` declarations outside any rule out (case-insensitively, past comments, quotes and
parentheses), and a `LinkStyler` writes a link colour, a visited colour and underlining into every
`<a href>` of the text a label shows, remembering what it wrote so text read back and shown again,
or a reset, gives the author's anchors back. `qss.Style` also reads `min-width`/`min-height` (`MinW`,
`MinH`). The Mudlet layer's label functions are thin hooks over these (16, section 3.3); they are
Go-only for now (the GUI's own labels take CSS directly).

The Mudlet layer reads Mudlet's built-in resources (`":/icons/mudlet.png"` and the like) from
`mudlet.Options.Resources`, a read-only `vfs.FS` the client points at the resources folder the
mudlet-lua library package ships (`waypointmu-libs`); without it such paths name nothing.

### Workspaces

A workspace is a full-screen tool environment a script opens beside the game: menu bar, panes, status bar, dialogs, its own key map. It is described once and each front end draws it its own way (04 has the rendering rules; 11 the API walk-through and the object editor).

```go
// WorkspaceSpec describes a workspace. Panes hold ordinary widget-standard nodes.
type WorkspaceSpec struct {
	ID        string        // unique per owner, e.g. "object-editor"
	Title     string
	Session   string        // whose output drives the activity indicator
	Menus     []Menu
	Panes     PaneLayout
	StatusBar []StatusSegment
	KeyMap    map[string]string // key -> command, e.g. "Ctrl+S" -> "save"
}

type Menu struct {
	Label string     // "&File": & marks the mnemonic
	Items []MenuItem
}

type MenuItem struct {
	Label   string
	Cmd     string
	Key     string // shortcut shown and bound, e.g. "F2"
	Enabled *bool
	Sep     bool
}

type PaneLayout struct {
	ID       string       // pane id when this is a leaf
	Node     *Node        // leaf content
	Dir      string       // "row" | "col" for a split
	Sizes    []string     // "26c", "1fr", "30%"
	Children []PaneLayout
}

type StatusSegment struct {
	ID, Text string
	Align    string // "left" | "right"
	Tone     string // theme tone, e.g. "warn"
}

type DialogSpec struct {
	Title   string
	Body    *Node    // a form of input, select, toggle, list widgets
	Buttons []string // first is default, last is cancel
}

// Workspace is loop-owned; methods are called on the loop.
type Workspace struct{ /* ... */ }

func (t *Trees) OpenWorkspace(owner perm.Principal, session string, spec WorkspaceSpec) (*Workspace, error) // needs ui:workspace for non-user owners; ErrUnsupported with no head

func (w *Workspace) SetPane(id string, n *Node) error
func (w *Workspace) Patch(id string, p []Patch) error
func (w *Workspace) SetMenus(m []Menu) error
func (w *Workspace) Enable(cmd string, on bool)
func (w *Workspace) SetStatus(id, text string)
func (w *Workspace) Dialog(spec DialogSpec, done func(button string, values map[string]Value))
func (w *Workspace) Prompt(label, def string, done func(value string, ok bool))
func (w *Workspace) Confirm(text string, done func(ok bool))
func (w *Workspace) Pick(title string, items []string, done func(index int, ok bool))
func (w *Workspace) Focus(pane string)
func (w *Workspace) SetTitle(text string)
func (w *Workspace) Close() error
```

- Events: `workspace.command`, `workspace.key`, `workspace.change` (from pane widgets), `workspace.activity` (game lines arrived), `workspace.closed`, `workspace.resize`.
- Script names: `wpmu.ui.workspace(spec)` returns a handle with `setPane`, `patch`, `setMenus`, `enable`, `setStatus`, `dialog`, `prompt`, `confirm`, `pick`, `focus`, `title`, `close` and `on(event, fn)`. In JS the dialog calls return promises; in Lua they yield.
- A workspace belongs to its owner and closes when the owner unloads. While it has focus in wpmu, lang/tf's `KeySuspender` suspends TF key bindings; reserved keys (peek, menu, quit) always work.

## net

```go
package net // from gtf internal/net, plus sCD's MNES and UTF-8 sniff

type Config struct {
	Host string; Port int
	TLS bool; TLSVerify string
	Charset string
	Options []Handler // telnet options spoken: naws, ttype/MTTS, charset, eor, sga+echo, mccp2, gmcp, msdp, mssp, newenv, mxp
	SrcHost string
}

type Conn struct{ /* reader and writer goroutines */ }

func Dial(ctx context.Context, cfg Config) (*Conn, error)
func (c *Conn) Events() <-chan Event // lines, prompts, GMCP, option changes, closed
func (c *Conn) Write(b []byte) error   // bounded queue; ErrClosed after end
func (c *Conn) RequestEcho(local bool) error
func (c *Conn) SetSize(cols, rows int)
func (c *Conn) Close() error
```

## swp

```go
package swp // wire, auth, proto, scrollback, tlsutil merged from gtf's newer copies

type Server struct{ /* listener, pairing, devices */ }
func NewServer(cfg ServerConfig, eng Backend) *Server
func (s *Server) Serve(ctx context.Context) error

// Backend is what wpmu --headless provides: sessions to attach to,
// with each attached device becoming a head.Head.
type Backend interface {
	Sessions() []SessionInfo
	Attach(device Device, session string, since uint64) (head.Head, error)
	// Capture runs a quiet read on a held session for an attached client (capture.run, see 05).
	Capture(device Device, session string, cmds []string, o CaptureOptions, done func([]string, error))
}

type Client struct{ /* for the WaypointMU Client attaching to a wpmu */ }
func Dial(ctx context.Context, cfg ClientConfig) (*Client, error)
// Capture asks the holding engine to run a quiet read on a held session.
func (c *Client) Capture(ctx context.Context, session string, cmds []string, o CaptureOptions) ([]string, error)
```

swp imports head and display for these interfaces; it never imports the root or a language.

## Import rules

| Package | May import |
|---|---|
| core, event, display | stdlib only (event: core, perm types) |
| ui | core, perm |
| perm, vfs, store, timer, line, gmcp, media, world | base packages, gtfparser (world only) |
| trigger | line, perm, core |
| session | net, swp, line, gmcp, world, trigger, event, perm |
| head | line, ui, display, event, media, perm |
| pkg | vfs, store, perm, event, core, fetch |
| fetch | core, perm, net/http, crypto/sha256, klauspost/compress (zstd) |
| waypointmu (root) | all of the above |
| lang/tf, lang/lua, lang/js | root and below; gtfparser, gopher-lua, quickjs respectively |
| front/gui, front/tui | root and below, never lang/* (front/tui reaches lang/tf's KeySuspender through an interface the root exposes) |
| net, swp | stdlib, x/crypto; swp also head, display |

### The archtest

`waypointmu/internal/archtest` loads every package with `go/packages` and fails when:

- an import is not allowed by the table;
- a `lang/*` package imports another `lang/*`;
- `trigger`, `line`, `gmcp`, `event`, `ui`, `timer` or `lang/*` import `net`, `net/http` or `os/exec`, or call `time.Now`;
- any loop-owned package declares a `sync.Mutex` or `sync.RWMutex` field.

It replaces gtf's `internal/archtest` for the code that moves, in the same style.

## Where today's code goes

| Today | Goes to | Note |
|---|---|---|
| sCD pkg/engine engine.go, session.go, input.go, pipeline.go, console.go | waypointmu, session, line | locks removed (02) |
| sCD pkg/engine bus.go | head | subscriber queues become head writer queues |
| sCD pkg/engine capture.go | session (`Session.Capture`, public) | generalised; marker template per game type |
| sCD pkg/engine mushobj*.go | the object-editor extension (TypeScript) | MUSH-specific; Go code stays the reference until the port passes the same live-game tests (11) |
| sCD pkg/engine gametype.go, fetch.go | session, fetch | - |
| sCD pkg/engine cmcp*.go | not ported | replaced by the built-in cmcp-0.2 extension (ext/cmcp-0.2, TypeScript in QuickJS); no CMCP client logic is written or merged in Go |
| sCD pkg/engine squatter*.go, remote.go | swp, head | tfsquatter.go deleted |
| sCD pkg/engine host_tf.go, pkg/tfengine/\* | retired; listed features ported | tfengine.Host deleted; only what gtf lacks is ported to lang/tf: the multi-session event bus for GUI heads, /log in the logs directory, /version wording |
| sCD pkg/engine host_lua.go, layoutlua.go, pkg/lua/\* | lang/lua | mutex and ExecInCallback removed; budgets kept; triggers move to go-pcre |
| sCD pkg/telnet, conn, msdp, ansi, tlsmigrate | net | gtf internal/net is the base |
| sCD pkg/wire, proto, auth, scrollback, tlsutil | swp | gtf copies are newer: merge into them |
| sCD cmd/squatterd, cmd/tf-squatterd, internal/tfbridge | deleted | wpmu --headless replaces them |
| gtf internal/client (client.go, session.go, hosts.go, glue.go, keys.go, attrs.go, restart\*) | lang/tf and front/tui (with waypointmu, session) | the reference for the TF host adapter (R1); gtfparser's input editor stays the input line; /restart state carry kept |
| gtf internal/client cmcp\*.go | kept until the built-in cmcp-0.2 JS extension reaches parity, then deleted | wpmu links lang/js by default; a wpmu_nojs build speaks no CMCP |
| gtf internal/net | net | as is, plus MNES and sniff |
| gtf internal/squatter | swp, head | already the more complete copy |
| gtf internal/ui, cmcpui, layout | front/tui | cell renderer of the widget tree |
| squatClient internal/app service.go, api.go, props.go, files.go | front/gui | Wails bindings call the engine via Do/Post |
| squatClient internal/app edit.go, edit2.go | the object-editor extension | the editor UI is rebuilt on the workspace API (11) |
| squatClient internal/app sound\*.go | media, front/gui | decisions in engine, playback in web view |
| squatClient internal/app layouts.go, dirsig.go | front/gui, ui | TSX layouts compile to the widget tree |
| squatClient internal/app history.go | session | loop-owned input history |
| squatClient internal/app tf\*.go | lang/tf (tfmirror deleted) | - |
| squatClient internal/config | front/gui (settings), world (worlds.json) | worlds.json read by world.Book |

### Engine features the WaypointMU Client needs from squatClient (parity list for retiring squatClientDaemon and squatClient)

| Feature | Today | New home |
|---|---|---|
| Object capture (SQUATCAP markers, multi-line capture) | sCD engine/capture.go | `Session.Capture` + engine stage 2 |
| MUSH object editor: attributes, flags, powers, locks, props | sCD engine/mushobj\*.go, app/props.go, edit\*.go, frontend editor | the object-editor extension on the workspace API |
| Game type detection and probes | sCD engine/gametype.go, app/gametype.go | session |
| Graphics scenes (/gfx, canvas, sprites) | squatClient internal/gfx, app/gfxbridge.go | ui (widget tree) + front/gui |
| CMCP 0.2 screens, packs, themes, pulse, shake, panes | sCD engine/cmcp\*.go, app/cmcp\*.go | the built-in cmcp-0.2 extension on wpmu.gmcp, wpmu.ui, wpmu.ui.bind, wpmu.fetch, wpmu.media |
| Input history and search | app/history.go | session |
| Local echo settings and %kecho | sCD engine.go, config | session + TF kecho |
| Login templates and secrets | sCD engine, app, keychain | world + SecretStore |
| Console (no-world output) | sCD engine/console.go | session |
| Status bar fields (TF status_\*) | sCD tfengine/status.go | lang/tf + head state |
| Sound and mute (global and per world) | app/sound\*.go | media |
| Layouts (TSX with \<lua\> block) | app/layouts.go, engine/layoutlua.go | ui + lang/lua |
| Squatter connections and auto-reconnect | sCD engine/squatter\*.go, app/squatters.go | swp |
| Diagnostics log | app/diaglog.go, internal/dlog | front/gui (stays app-side); zstd segments, .tar.zst export |
| Suspend and fetch helpers | sCD engine/suspend.go, fetch.go | session |

## Decisions applied

Every open question and conflict for this document is settled in 01-decisions.md: no world database export (C16), every language sees every line with a `gagged` flag (Q-API2), the typed-line order (C14), `/worldset` instead of comment lines (C17), async files and store in JS (C22), runtimes per world (C4, C5), `/profile` for Mudlet packages (C6), hook names and `head.Hub` (C1, C2), permission strings, manifest kind and grants (C8 to C10), widget layout fields and callbacks (C12, C13), the gtf-based TF adapter (R1), `.wpk` and zstd (R2), SQLite only (R3), CMCP 0.2 via the extension (R4) and wpmu with JavaScript (C19). The capture, workspace, client command, key suspension, registry and remote capture sections were added from 11.
