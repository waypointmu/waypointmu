// Package config persists the WaypointMU Client's user data as JSON files in the OS
// user-config directory (WaypointMU/; squatClient's SquatClient/ folder is imported once, see
// ImportLegacy): worlds, settings, squatters and window
// state. Writes are atomic (temp file + fsync + rename) and every file carries
// a version field for migrations. Game passwords are NOT stored here (see
// internal/secrets); only a HasPassword flag is.
package config

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/core"
)

// Login mirrors the UI contract's WorldConfig.login.
type Login struct {
	Template    string `json:"template"`
	CharName    string `json:"charName,omitempty"`
	HasPassword bool   `json:"hasPassword"`
	DelayMs     int    `json:"delayMs,omitempty"`
}

// Endpoint is one address of a world (kind tls | wss | plain | ws). Host and Port default to the world's; URL is
// a ws or wss endpoint's address.
type Endpoint struct {
	Kind string `json:"kind"`
	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
	URL  string `json:"url,omitempty"`
}

// World mirrors docs/UI-CONTRACT.md WorldConfig.
type World struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
	// Order is the player's place for the world within its group, from 1; 0 is not placed, and such worlds
	// follow the placed ones by name.
	Order int    `json:"order,omitempty"`
	Host  string `json:"host"`
	// Type is the TF world type (/addworld -T: tiny, tiny.mush, lp, diku, telnet...; "" none): tf-lib's
	// login and prompt hooks follow it. Kept in worlds.tf.
	Type      string `json:"type,omitempty"`
	Port      int    `json:"port"`
	TLS       bool   `json:"tls"`
	TLSVerify string `json:"tlsVerify"` // strict (verify) | pin (trust on first use) | insecure
	// Endpoints are the world's addresses when it has more than Host, Port and TLS (which stay the main one, for
	// what reads only them). Saving a world without the field (nil) keeps them; an empty list removes them.
	Endpoints []Endpoint `json:"endpoints,omitempty"`
	// Connect is how to connect: "auto" detects (the default for a world being added), tls, wss, plain or ws use
	// that only. "" (worlds saved before this) connects as TLS says. Saving "" keeps what was there.
	Connect string `json:"connect,omitempty"`
	// LastEndpoint is the kind that connected last, EncryptedSeen that an encrypted one has (the client keeps both).
	LastEndpoint  string `json:"lastEndpoint,omitempty"`
	EncryptedSeen bool   `json:"encryptedSeen,omitempty"`
	Encoding      string `json:"encoding"` // auto (the default: negotiated, else detected) | an override: latin1, utf-8, cp437, any charset name
	Via           string `json:"via"`      // direct | squatter id
	// RelayWorld makes the world a shortcut to a world defined on the relay Via names (the World
	// manager's relay groups, waypointmu docs/design/27): connecting opens that world there.
	RelayWorld  string `json:"relayWorld,omitempty"`
	Notes       string `json:"notes,omitempty"`
	Login       *Login `json:"login,omitempty"`
	AutoConnect bool   `json:"autoConnect,omitempty"`
	MacrosFile  string `json:"macrosFile,omitempty"`
	// Layout is the layout this world uses (a built-in or user layout id); empty = the default.
	// Theme is the theme this world is shown in (a built-in or themes-folder id); empty = the All worlds theme.
	Theme string `json:"theme,omitempty"`
	// OutputColours is how this world's game colours are painted: "" follows Settings.OutputColours, else one of OutputColourModes.
	OutputColours string `json:"outputColours,omitempty"`
	// GameType overrides detection of the kind of game (see engine.GameKinds: pennmush, cobramush,
	// circlemud, evennia, lambdamoo...; "other" = something else). Empty means detect.
	GameType string `json:"gameType,omitempty"`
	// SoundMuted mutes this world's sound (the speaker button, the tab menu); the global soundMuted setting mutes every world.
	SoundMuted bool `json:"soundMuted,omitempty"`
	// LocalEcho overrides the global local-echo setting for this world: "" = follow the setting, "on" or "off".
	LocalEcho string `json:"localEcho,omitempty"`
	// DevHTTP marks a local development game: its packages may download over plain http from its own loopback origin (the host must be
	// loopback; every other check stays). For testing a game on this machine without an https certificate.
	DevHTTP bool `json:"devHttp,omitempty"`
	// ScriptLimits overrides the global script limits for this world (a zero field inherits).
	ScriptLimits *core.ScriptLimits `json:"scriptLimits,omitempty"`
	// Mxp and Pueblo override the global protocol settings for this world: "" follows them; auto, on or off.
	Mxp    string `json:"mxp,omitempty"`
	Pueblo string `json:"pueblo,omitempty"`
	// Images is whether pictures a game names are fetched: auto (https, plus plain http from the
	// game's own host), https or off. In World "" follows the setting.
	Images string `json:"images,omitempty"`
	// Lua and JS override the global language switches for this world (Preferences > Scripting >
	// Languages): "" follows them, "on" or "off". TF cannot be switched off.
	Lua string `json:"lua,omitempty"`
	JS  string `json:"js,omitempty"`
	// LuaMode is the world's Lua dialect (wpmu's world setting lua_mode): "native" is the
	// WaypointMU Lua API, "mudlet" runs Mudlet's Lua API in the world's Lua state, "" is automatic:
	// Mudlet once a Mudlet package is installed in the world (else %lua_mode, else native).
	LuaMode string `json:"luaMode,omitempty"`
	// LuaForceMudlet is the world's lua_force_mudlet (waypointmu 16 2.7): library modules, comma
	// separated, or "all", that resolve to Mudlet's own module whatever the compatibility table
	// says. "" follows %lua_force_mudlet.
	LuaForceMudlet string `json:"luaForceMudlet,omitempty"`
	// MudletPush is what a package the game offers (Client.GUI) does: "" follows the global
	// setting, never, ask or automatic.
	MudletPush string `json:"mudletPush,omitempty"`
	// GameSignedInstall is whether packages this game signed install without asking: "" follows the
	// global setting, "on" or "off".
	GameSignedInstall string `json:"gameSignedInstall,omitempty"`
	// AddonCommands overrides who may add addon commands in this world, by scope (user,
	// installed, world): allow, ask or deny; a scope left out follows the global setting.
	AddonCommands map[string]string `json:"addonCommands,omitempty"`
	// UIPlace is what a game's new panel does in this world (wpmu's world setting ui_place;
	// waypointmu docs/design/19 §5.3): "" follows the global setting, allow, ask or deny.
	UIPlace string `json:"uiPlace,omitempty"`
	// UIPlaceAllow lists the packages (panel owners, "pkg:<name>") whose panels are always placed
	// in this world, whatever UIPlace says: the pending notice's "Always for this package".
	UIPlaceAllow []string `json:"uiPlaceAllow,omitempty"`
	// Emoji and EmojiType override the global emoji settings for this world: "" follows them, "on"
	// or "off" (waypointmu docs/design/18, A6).
	Emoji     string `json:"emoji,omitempty"`
	EmojiType string `json:"emojiType,omitempty"`
	// Ext holds the values of the fields client-level extensions add to the world dialog
	// (wpmu.worlds.fields), keyed "<package id>.<field id>": a string or a boolean. They travel with
	// the world record (saved, exported and imported with it).
	Ext map[string]any `json:"ext,omitempty"`
	// Catalog is the World Catalog entry the world came from (waypointmu-ui-common catalog/data.ts
	// writes it); CatalogSubmission the entry a world was sent to the catalog as.
	Catalog           *CatalogLink `json:"catalog,omitempty"`
	CatalogSubmission string       `json:"catalogSubmission,omitempty"`
	// Favourite is the player's mark in the world list.
	Favourite bool `json:"favourite,omitempty"`
}

// CatalogLink is a world's tie to a catalog entry. Following takes the catalog's later changes.
type CatalogLink struct {
	ID        string `json:"id"`
	Version   int64  `json:"version"`
	Following bool   `json:"following"`
}

// Limits of World.Ext: the number of values and the length of a key or a text.
const (
	MaxWorldExt     = 128
	maxWorldExtKey  = 160
	maxWorldExtText = 4096
)

// ValidWorldExt checks the values of a world's Ext: strings and booleans only, bounded.
func ValidWorldExt(m map[string]any) error {
	if len(m) > MaxWorldExt {
		return fmt.Errorf("a world keeps up to %d extension values", MaxWorldExt)
	}
	for k, v := range m {
		if k == "" || len(k) > maxWorldExtKey || strings.ContainsFunc(k, unicode.IsControl) {
			return fmt.Errorf("bad extension value name %q", k)
		}
		switch x := v.(type) {
		case bool:
		case string:
			if len(x) > maxWorldExtText {
				return fmt.Errorf("extension value %q is longer than %d characters", k, maxWorldExtText)
			}
		default:
			return fmt.Errorf("extension value %q: a string or a boolean expected", k)
		}
	}
	return nil
}

// Squatter is an engine this client attaches to as a head (app/attach): a wpmu with
// squatter=on, usually `wpmu --headless`.
type Squatter struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
	Port int    `json:"port"`
	// Path is the endpoint when it is not the engine's usual one (a relay behind a proxy).
	Path string `json:"path,omitempty"`
	// Fingerprint pins the relay's certificate; "" verifies it like any web server's.
	Fingerprint string `json:"fingerprint,omitempty"`
	Paired      bool   `json:"paired"`
	// Dismissed are the ids of ended sessions the player closed that the relay has not forgotten
	// yet (it was unreachable, or refused this device): they stay closed here.
	Dismissed []string `json:"dismissed,omitempty"`
	// Kind is "wpmu" (a wpmu engine, what the WaypointMU Client pairs with), "squatterd" (the
	// default for records from before kinds existed) or "tf-squatterd" (squatClient's TinyFugue
	// bridge).
	Kind string `json:"kind,omitempty"`
	// Automation (tf-squatterd only): "tf" (default: TinyFugue runs the triggers, this client
	// only displays) or "client" (this client runs them while it is connected).
	Automation string `json:"automation,omitempty"`
	// Flavor refines Kind: "gtf" marks a tf-squatterd that is GoTinyFugue's built-in squatter
	// (docs/GTF-INTEGRATION.md). It speaks the same protocol, but its worlds and scripts are
	// managed in gtf itself and it always runs its own triggers, so the app does not mirror
	// worlds into it, upload scripts or offer takeover controls. Empty for everything else.
	Flavor string `json:"flavor,omitempty"`
}

// FlavorGTF is Squatter.Flavor of a gtf squatter.
const FlavorGTF = "gtf"

// Squatter kinds.
const (
	KindSquatterd   = "squatterd"
	KindTFSquatterd = "tf-squatterd"
	KindWPMU        = "wpmu"
)

// KindOrDefault is the record's kind, defaulting old records to squatterd.
func (q Squatter) KindOrDefault() string {
	if q.Kind == KindTFSquatterd || q.Kind == KindWPMU {
		return q.Kind
	}
	return KindSquatterd
}

// IsGTF reports whether the squatter is the built-in squatter of GoTinyFugue.
func (q Squatter) IsGTF() bool { return q.IsTF() && q.Flavor == FlavorGTF }

// IsTF reports whether the squatter is a TinyFugue bridge.
func (q Squatter) IsTF() bool { return q.KindOrDefault() == KindTFSquatterd }

// Settings mirrors docs/UI-CONTRACT.md Settings.
type Settings struct {
	Theme string `json:"theme"`
	// BrandTheme records that the one-time switch to the WaypointMU theme has run (see migrate).
	BrandTheme      bool    `json:"brandTheme,omitempty"`
	FontFamily      string  `json:"fontFamily"`
	FontSize        float64 `json:"fontSize"`
	ScrollbackLines int     `json:"scrollbackLines"`
	Timestamps      bool    `json:"timestamps"`
	BoldAsBright    bool    `json:"boldAsBright"`
	// OutputColours is how the game's own ANSI colours are painted: "game" (the standard palette, the default; a theme never
	// recolours game output), "theme" (the theme's own 16 colours) or "game-readable" (standard, with a foreground under 3:1
	// against its background nudged in lightness only). A world may override it (WorldConfig.OutputColours).
	OutputColours string `json:"outputColours,omitempty"`
	// NoThemeEffects turns off themes' see-through, blur and glow effects.
	NoThemeEffects bool `json:"noThemeEffects,omitempty"`
	// OutputColoursDefaulted records that MinContrast's old default (3, which blended game colours toward white) was cleared once.
	OutputColoursDefaulted bool    `json:"outputColoursDefaulted,omitempty"`
	MinContrast            float64 `json:"minContrast"`
	Linkify                bool    `json:"linkify"`
	Notifications          bool    `json:"notifications"`
	IconBadge              bool    `json:"iconBadge"`     // show the unread count on the taskbar button / Dock icon
	PromptInInput          bool    `json:"promptInInput"` // the game's prompt (GA/EOR or a partial line) sits in the input line, not in the output
	TaskbarFlash           bool    `json:"taskbarFlash"`  // light the taskbar button (Dock icon on a Mac) when there is new activity while the window is in the background
	ScreenReader           bool    `json:"screenReader"`  // Accessibility mode is on (the client mirrors it here; it replaced Screen-reader mode)
	// TellScreenReader: tell games (MTTS) the player uses a screen reader: "auto" follows ScreenReader (the default), "always", "never".
	TellScreenReader string `json:"tellScreenReader"`
	PauseOnScroll    bool   `json:"pauseOnScroll"`
	DefaultEncoding  string `json:"defaultEncoding"`
	Truecolor        bool   `json:"truecolor"`

	// Command window / editor / history (see docs/APP.md "Command window").
	InputHeight  int `json:"inputHeight"`  // px of the single-line input area; 0 = automatic (1 line, grows to 8)
	EditorHeight int `json:"editorHeight"` // px of the editor-mode area
	// InputHeights is each world's input line and editor height (px; the window's keys).
	InputHeights map[string]int `json:"inputHeights,omitempty"`
	// QuickModes is each world's say and pose prefixes and quick commands (label -> prefix; the phone input).
	QuickModes      map[string]map[string]string `json:"quickModes,omitempty"`
	SoftcodeJoin    bool                         `json:"softcodeJoin"`    // editor mode: indented lines continue the previous line
	StripBlankLines bool                         `json:"stripBlankLines"` // editor mode: drop blank and @@-comment-only lines
	SendLineDelayMs int                          `json:"sendLineDelayMs"` // editor mode: pause between lines of a block (0 = none)
	HistoryMax      int                          `json:"historyMax"`      // entries kept per world

	// Where TinyFugue scripts live (docs/LIB.md "Where files go"). Both take effect at the next start.
	ThemesDir      string   `json:"themesDir,omitempty"`  // the folder user themes live in; "" = <app-data>/themes
	ScriptsDir     string   `json:"scriptsDir,omitempty"` // the user's scripts folder; "" = the app-data folder. A relative /load looks here first
	LibDirs        []string `json:"libDirs,omitempty"`    // extra library folders searched before the shipped library (they override it)
	WarnUnbalanced bool     `json:"warnUnbalanced"`       // editor mode: ask before sending a buffer with bracket problems

	// ReconnectOnReturn reconnects the phone app's ended sessions when the player comes back to it.
	ReconnectOnReturn bool `json:"reconnectOnReturn"`
	// VerboseStartup makes the phone app show what its next start loads, file by file.
	VerboseStartup bool `json:"verboseStartup,omitempty"`
	// AutoReconnectSquatters brings a lost link to a squatter back by itself (laptop sleep, network drop).
	AutoReconnectSquatters bool `json:"autoReconnectSquatters"`

	// RelayCompression offers wire feature "zlink" to the relays this client attaches to: frames of
	// 256 bytes or more travel DEFLATE-compressed when the relay agrees (swp/wire/zlink.go). Off by
	// default; a relay that does not announce it is unaffected.
	RelayCompression bool `json:"relayCompression"`
	// ClientLabel is the name the player gives THIS device ("Home Mac"), shown to their other
	// sessions when this one takes control from them ("WaypointMU Desktop (Home Mac) has taken
	// control of this session"). Empty by default and only ever what the player typed: never a
	// host name. Sent to relays as hello.label (and as &label= by the web client).
	ClientLabel string `json:"clientLabel"`
	// ShowGagged shows lines TinyFugue gagged (tf-squatterd sessions) instead of hiding them.
	ShowGagged bool `json:"showGagged"`
	// LocalEcho shows what you type in the output (off by default). A world can override it (World.LocalEcho); TinyFugue's %kecho (/kecho,
	// /set kecho) changes it for every session, and wins over the settings once set. With a squatter the echo comes back from it.
	LocalEcho bool `json:"localEcho"`
	// WrapSize is the column at which the output wraps long lines: 0 wraps at the window's
	// width. It is TinyFugue's %wrapsize, set from here at start and when the settings are saved; /wrap N
	// and /set wrapsize change it for the session (a window-visible TF variable, engine/tfvars.go).
	WrapSize int `json:"wrapSize"`

	// Emoji: `:shortcode:` typing and the picker in UTF-8 worlds (on); EmojiType turns typed
	// emoticons such as :) into emoji (off). A world can override both (waypointmu doc 18, A).
	Emoji     bool `json:"emoji"`
	EmojiType bool `json:"emojiType"`
	// EmojiTypeDefaulted records that EmojiType was switched on once, when that became the default.
	EmojiTypeDefaulted bool `json:"emojiTypeDefaulted,omitempty"`
	// Speech to text (doc 18, B7): where a spoken phrase goes ("input" or "send"), the talk key, the
	// language ("" = the system's) and the player's own consent to use the microphone (asked once).
	SpeechRoute    string `json:"speechRoute"`
	SpeechKey      string `json:"speechKey"`
	SpeechLanguage string `json:"speechLanguage"`
	SpeechConsent  bool   `json:"speechConsent"`
	// TFHideQueries sends TinyFugue (admin devices, squat_scripts on) a small script that keeps SquatClient's own
	// queries (Object Editor, game type detection) off TinyFugue's screen. On by default.
	TFHideQueries bool `json:"tfHideQueries"`

	SoundVolume    int                   `json:"soundVolume"` // 0..100 master
	SoundMuted     bool                  `json:"soundMuted"`
	TitleBar       string                `json:"titleBar,omitempty"`             // system | themed | integrated; "" = the platform's default (integrated on macOS and Windows, system on Linux); applies at the next start
	DialogSizes    map[string]DialogSize `json:"dialogSizes,omitempty"`          // the size the player dragged a resizable dialog to, by title
	SoundCategoryV map[string]int        `json:"soundCategoryVolumes,omitempty"` // 0..100 per category (alert, weapons, hits, ui, comms, ...)

	// ScriptLimits are the global limits that stop a runaway Lua or JavaScript package (a zero
	// field is the default; Preferences > Advanced > Script limits).
	ScriptLimits core.ScriptLimits `json:"scriptLimits"`
	// Mxp and Pueblo: auto (default: the game turns it on), on or off.
	Mxp    string `json:"mxp,omitempty"`
	Pueblo string `json:"pueblo,omitempty"`
	// Images is whether pictures a game names are fetched: auto (https, plus plain http from the
	// game's own host), https or off. In World "" follows the setting.
	Images string `json:"images,omitempty"`
	// LuaOff and JSOff switch Lua and JavaScript off in every world (a world may switch them back
	// on); TinyFugue is always on (Preferences > Scripting > Languages).
	LuaOff bool `json:"luaOff,omitempty"`
	JSOff  bool `json:"jsOff,omitempty"`
	// ScriptErrors is where Lua and JavaScript errors show: "output" (default: the world's output),
	// "log" (the Script log window) or "both". ScriptStackTraces keeps their stack traces.
	ScriptErrors      string `json:"scriptErrors,omitempty"`
	ScriptStackTraces bool   `json:"scriptStackTraces"`
	// PanelPackageName is "Package name on panel titles": "" unverified packages only (default),
	// "always" or "never".
	PanelPackageName string `json:"panelPackageName,omitempty"`
	// MudletPush is what a package a game offers does: never (default), ask or automatic.
	MudletPush string `json:"mudletPush,omitempty"`
	// GameSignedInstall is "Install this game's signed packages automatically": "" or "on" (default), "off".
	GameSignedInstall string `json:"gameSignedInstall,omitempty"`
	// AddonCommands is who may add addon commands to the toolbar and menu, by scope: user (your
	// scripts, default allow), installed (packages you installed, default ask), world (packages a
	// game delivered, default ask); allow, ask or deny (waypointmu 06 "Addon commands").
	AddonCommands map[string]string `json:"addonCommands,omitempty"`
	// UIPlace is what a game's new panel does (waypointmu docs/design/19 §5.3): allow (default:
	// placed as the game proposes, within the game budget), ask (pending until you show it) or
	// deny (created hidden).
	UIPlace string `json:"uiPlace,omitempty"`
	// LibsDeclined: the player said no to the first-run library download (asked again from Help).
	LibsDeclined bool `json:"libsDeclined,omitempty"`

	// GMCP+ screens (Tools > Layout Settings; gmcp-plus SPEC.3 3.2.13). GplusView is the view of a
	// place the player has not chosen for: immersive (default) or widgets. The rest is where and how
	// big the game text is beside a screen, and the keys that expand it and switch the screen off.
	GplusView     string `json:"gplusView,omitempty"`
	GplusNoOffers bool   `json:"gplusNoOffers,omitempty"` // no notices of new widgets
	GplusTextSize string `json:"gplusTextSize,omitempty"` // compact | balanced (default) | large
	GplusTextSide string `json:"gplusTextSide,omitempty"` // auto (default) | left | right | stacked
	GplusTextCols int    `json:"gplusTextCols,omitempty"` // beside a screen, at most this many columns (60..120; 0 = 80)
	GplusOffKey   string `json:"gplusOffKey,omitempty"`   // hide or show the screen or widgets; "" = F4
}

// Limits of the command-window settings (SaveSettings clamps into them).
const (
	MaxInputHeight     = 4000
	DefaultEditorH     = 240
	MaxSendLineDelayMs = 10000
	MaxWrapSize        = 1000
	// DefaultWrapSize is where output wraps unless the player says otherwise (TinyFugue's own habit: 80 columns).
	DefaultWrapSize   = 80
	MinHistoryMax     = 100
	MaxHistoryMax     = 1000000
	DefaultHistoryMax = 20000
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DefaultTheme is the theme of a new settings file: "waypointmu", the brand's navy with glass chrome.
const DefaultTheme = "waypointmu"

// migrate brings a settings file written by an older build up to date.
//
// The "system" theme followed the operating system's colour scheme and contrast preference. It is gone: on a machine set
// to light (or to a high-contrast scheme) it gave people a blinding white window they never asked for. A saved "system"
// becomes the default theme (WaypointMU), which anyone can change in Settings.
//
// The WaypointMU brand theme replaced "dark" as the default. Once, a saved "dark" switches to it too (BrandTheme
// records that this ran), so everyone sees the new look; after that a "dark" the user picks stays dark.
func (s *Settings) migrate() {
	if s.Theme == "system" || s.Theme == "" {
		s.Theme = DefaultTheme
	}
	if !s.BrandTheme {
		if s.Theme == "dark" {
			s.Theme = DefaultTheme
		}
		s.BrandTheme = true
	}
	switch s.TellScreenReader {
	case "auto", "always", "never":
	default:
		s.TellScreenReader = "auto"
	}
	if !ValidOutputColours(s.OutputColours) {
		s.OutputColours = OutputColourGame
	}
	if !s.OutputColoursDefaulted { // once: 3 was the default, and it blended game colours toward white (pastel reds, lilac blues)
		if s.MinContrast == 3 {
			s.MinContrast = 0
		}
		s.OutputColoursDefaulted = true
	}
	if !s.EmojiTypeDefaulted { // once: it was off by default before
		s.EmojiType, s.EmojiTypeDefaulted = true, true
	}
}

// ToldScreenReader is what games are told (MTTS "screen reader" bit): "always" and "never" are as they say,
// "auto" (and anything else) follows Accessibility mode, which the client mirrors into ScreenReader.
func (s Settings) ToldScreenReader() bool {
	switch s.TellScreenReader {
	case "always":
		return true
	case "never":
		return false
	}
	return s.ScreenReader
}

// DialogSize is a dialog's size in CSS pixels.
type DialogSize struct {
	W int `json:"w"`
	H int `json:"h"`
}

// clampDialogSizes drops sizes that cannot be right (the window clamps the rest when it shows them).
func (s *Settings) clampDialogSizes() {
	for k, v := range s.DialogSizes {
		if k == "" || len(k) > 100 || v.W < 200 || v.H < 150 || v.W > 20000 || v.H > 20000 {
			delete(s.DialogSizes, k)
		}
	}
	if len(s.DialogSizes) == 0 {
		s.DialogSizes = nil
	}
}

// clampCommandWindow forces the command-window settings into their ranges.
func (s *Settings) clampCommandWindow() {
	s.InputHeight = clampInt(s.InputHeight, 0, MaxInputHeight)
	s.EditorHeight = clampInt(s.EditorHeight, 0, MaxInputHeight)
	for k, v := range s.InputHeights {
		if v < 0 || v > MaxInputHeight || len(k) > 300 {
			delete(s.InputHeights, k)
		}
	}
	s.WrapSize = clampInt(s.WrapSize, 0, MaxWrapSize)
	s.SendLineDelayMs = clampInt(s.SendLineDelayMs, 0, MaxSendLineDelayMs)
	s.HistoryMax = clampInt(s.HistoryMax, MinHistoryMax, MaxHistoryMax) // 0 is not allowed: it clamps to the minimum
	s.SoundVolume = clampInt(s.SoundVolume, 0, 100)
	for k, v := range s.SoundCategoryV {
		s.SoundCategoryV[k] = clampInt(v, 0, 100)
	}
}

// DefaultSettings matches DEFAULT_SETTINGS in the front end.
func DefaultSettings() Settings {
	return Settings{
		Theme: DefaultTheme, FontFamily: "DejaVu Sans Mono, Menlo, Consolas, monospace", FontSize: 14,
		ScrollbackLines: 20000, PromptInInput: true, TaskbarFlash: true, IconBadge: true, Linkify: true, PauseOnScroll: true,
		DefaultEncoding: "auto", Truecolor: true, WrapSize: DefaultWrapSize,
		// bold text in bright colours; game colours are the standard palette and are not blended (no minimum contrast)
		BoldAsBright: true, OutputColours: OutputColourGame,
		EditorHeight: DefaultEditorH, SoftcodeJoin: true, StripBlankLines: true, HistoryMax: DefaultHistoryMax, WarnUnbalanced: true, AutoReconnectSquatters: true, ReconnectOnReturn: true, TFHideQueries: true, LocalEcho: false,
		TellScreenReader: "auto",
		SoundVolume:      70,
		ScriptErrors:     "output", ScriptStackTraces: true,
		Emoji: true, EmojiType: true, SpeechRoute: "input", SpeechKey: "F8",
	}
}

// Window is the remembered main-window geometry.
type Window struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitempty"`
	Valid     bool `json:"valid"` // false until a geometry has been saved
}

// SquatterBacklog is how many missed entries are requested when re-attaching
// to a squatter session (bounded by the daemon at 20000): the scrollback size.
func (s Settings) SquatterBacklog() int {
	switch {
	case s.ScrollbackLines <= 0:
		return 0 // engine default
	case s.ScrollbackLines > 20000:
		return 20000
	}
	return s.ScrollbackLines
}

// Output colours: how a game's own ANSI colours are painted (the client's Appearance > Output colours).
const (
	OutputColourGame     = "game"          // the standard palette; a theme never recolours game output
	OutputColourTheme    = "theme"         // the theme's own 16 colours
	OutputColourReadable = "game-readable" // the standard palette, an unreadable foreground nudged in lightness only
)

// OutputColourModes are the values of Settings.OutputColours (and, with "" meaning "follow", of a world's).
var OutputColourModes = []string{OutputColourGame, OutputColourTheme, OutputColourReadable}

// ValidOutputColours reports whether m is one of OutputColourModes.
func ValidOutputColours(m string) bool {
	for _, v := range OutputColourModes {
		if m == v {
			return true
		}
	}
	return false
}
