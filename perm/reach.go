// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/core"
)

// Reach is how far a capability takes a package (docs/design/25-package-scope-activation.md, 3.1
// and 3.2): its own world, the whole client, or beyond the client.
type Reach int

const (
	// ReachWorld is the package's own world: its session, triggers, GMCP, panels, scrollback,
	// store and files. Implicit for a world package in its own world unless it asks (25 3.3).
	ReachWorld Reach = iota
	// ReachClient is other worlds, the world list, app-wide UI, client settings, the package
	// manager, other packages and the TF interpreter. A world package never has it: not
	// implicit, not askable, not grantable; a global package declares it in its manifest.
	ReachClient
	// ReachOutside is beyond the client: network hosts, files outside its area, the clipboard,
	// notifications, processes, speech, reflection, events to other worlds, other packages'
	// exports. Asked at first use (world packages) or declared (global packages).
	ReachOutside
	// ReachNever is what no package ever gets (the debug protocol, credentials, security
	// settings). No capability string names it today; it is here so the classification is total.
	ReachNever
)

func (r Reach) String() string { return [...]string{"world", "client", "outside", "never"}[r] }

// Capabilities added by docs/design/25 3.2.
const (
	// UIMenu lets a world package append items under Tools > <world> or its world's own top-level
	// menu, shown only while its world is in front (25 3.6). Decided by the commands_* policy
	// with UICommands: one answer covers both.
	UIMenu Capability = "ui:menu"
	// PackagesInstall: a script installs a package into the library, active in its world (Mudlet
	// installPackage, installModule).
	PackagesInstall Capability = "packages:install"
	// WorldsRead: the world list, each world's status and focus.
	WorldsRead Capability = "worlds:read"
	// WorldsConnect: connect, disconnect, add and open other worlds.
	WorldsConnect Capability = "worlds:connect"
	// UIWindow: app-level OS windows.
	UIWindow Capability = "ui:window"
	// KeysGlobal: key bindings active in every world.
	KeysGlobal Capability = "keys:global"
	// SettingsClient: read and write client settings other than security settings.
	SettingsClient Capability = "settings:client"
	// PackagesManage: the package manager API (list the library, install, activate, deactivate).
	PackagesManage Capability = "packages:manage"
	// UIAll: find and change other packages' UI elements (13).
	UIAll Capability = "ui:all"
	// TFEval: run TF from a script (wpmu.tf.eval). Implies process (TF has /sh).
	TFEval Capability = "tf:eval"
	// ClipboardWrite and ClipboardRead: the system clipboard (06; Mudlet setClipboardText,
	// getClipboardText).
	ClipboardWrite Capability = "clipboard:write"
	ClipboardRead  Capability = "clipboard:read"
	// SpeechSpeak: text to speech. Allowed for user-installed packages by the setting
	// speech_packages (default allow, D7); game-delivered packages ask.
	SpeechSpeak Capability = "speech:speak"
	// EventsGlobal: send events to scripts in the user's other worlds (Mudlet raiseGlobalEvent).
	// Classed Outside in 25 3.2, but it reaches other worlds, so a world package never has it
	// (CrossWorld): its raiseGlobalEvent stays in its own world.
	EventsGlobal Capability = "events:global"
	// WorldsSession lets a client-level extension address any one of the user's worlds by name:
	// read through it quietly (wpmu.sessions.capture) and send to it (wpmu.sessions.send). It
	// is narrower than WorldsAll (no input line, no other worlds' events) and only the client's
	// own extensions may have it (OfficialOnly). The extension also needs session:capture
	// (send and lines) as ever.
	WorldsSession Capability = "worlds:session"
	// SessionReconnect lets a client-level extension close a world's connection and connect it
	// again, logging in with credentials it names (wpmu.sessions.reconnect). Official only.
	SessionReconnect Capability = "session:reconnect"
	// DialogFiles lets a client-level extension show the system's open, save and folder panels and
	// read and write the files the player chose in them (wpmu.dialog). The player's own click in
	// the native panel is the consent, so nothing more is asked. Official only.
	DialogFiles Capability = "dialog:files"
	// UIWorlds lets a client-level extension list the user's worlds, read and write the fields it
	// declared on them (wpmu.worlds), hear world.opened/world.connected, and name a world in
	// wpmu.ui.arrangement and wpmu.world.gplus. Official only.
	UIWorlds Capability = "ui:worlds"
	// StateRead lets a client-level extension read the app-state tree (wpmu.state): the worlds, their
	// windows, widgets, packages, settings and variables, secrets removed. The blank form covers
	// every path; "state:read:worlds" only the paths below worlds (a target is the leading path
	// segments, as ui:slot:<slot> names a slot). Official only; the inspector realms hold it.
	StateRead Capability = "state:read"
	// LuaReflect: Lua's debug reflection functions in the world's shared state, when
	// lua_debug_reflection is "ask" (ReflectDecision).
	LuaReflect Capability = "lua:reflect"
)

// SessionConnect is connecting the package's own world to another address (Mudlet
// connectToServer with a different host): asked every time, never remembered.
func SessionConnect(host string) Capability {
	return Capability("session:connect:" + strings.ToLower(host))
}

// Call is calling another package's export (16 5.4).
func Call(pkg, name string) Capability { return Capability("call:" + pkg + "/" + name) }

// clientReach are the Client capabilities by name.
var clientReach = map[Capability]bool{
	WorldsAll: true, WorldsSession: true, UIWorlds: true, SessionReconnect: true, DialogFiles: true, WorldsRead: true, WorldsConnect: true, UIClient: true, UIChromeArrange: true, UIWindow: true,
	KeysGlobal: true, SettingsClient: true, PackagesManage: true, UIAll: true, TFEval: true, StateRead: true,
}

// outsideReach are the Outside capabilities without a parameter.
var outsideReach = map[Capability]bool{
	ClipboardWrite: true, ClipboardRead: true, Notify: true, SpeechListen: true, SpeechSpeak: true,
	EventsGlobal: true, LuaReflect: true, Process: true,
}

// Reach classifies a capability (25 3.2 is the source of truth). A capability string this
// package does not know is Outside: it asks a world package and needs declaring or asking for
// a global one, as before.
func (c Capability) Reach() Reach {
	s := string(c)
	switch {
	case clientReach[c], IsStateRead(c):
		return ReachClient
	case outsideReach[c],
		strings.HasPrefix(s, "net:"), strings.HasPrefix(s, "fs:read:"), strings.HasPrefix(s, "fs:write:"), strings.HasPrefix(s, "exec:"),
		strings.HasPrefix(s, "call:"):
		return ReachOutside
	case strings.HasPrefix(s, "session:"), strings.HasPrefix(s, "gmcp:"), strings.HasPrefix(s, "ui:"),
		c == Store, c == Media, c == FetchGamePacks, c == PackagesInstall:
		return ReachWorld
	}
	return ReachOutside
}

// ReachOf is c.Reach().
func ReachOf(c Capability) Reach { return c.Reach() }

// Known lists every capability without a parameter, for wording checks and UIs; parameterised
// ones (fs:, net:, gmcp:, call:, session:connect:) are covered by Wording's prefixes.
var Known = []Capability{
	UIWorld, SessionSend, SessionCapture, SessionLines, PlayerInput, GMCPSupports, Store, Media, FetchGamePacks, UICommands, UIMenu,
	UIFocus, UIWorkspace, UIScreen, PackagesInstall, UIArrangement, UITheme, InputModes, UIBar, UISlot, UIOverlay, UIOverlayCover, UIOverlayOther,
	WorldsRead, WorldsAll, WorldsSession, UIWorlds, SessionReconnect, DialogFiles, WorldsConnect, UIClient, UIChromeArrange, UIWindow, KeysGlobal, SettingsClient, PackagesManage, UIAll, TFEval, StateRead,
	ClipboardWrite, ClipboardRead, Notify, SpeechListen, SpeechSpeak, EventsGlobal, LuaReflect, Process,
}

// wording is the prompt text per capability: plain words first; prompts add the string after
// (25 7.2). A capability cannot appear in a prompt without a sentence here.
var wording = map[Capability]string{
	UIWorld:          "show panels and windows in this world",
	SessionSend:      "send commands to this world",
	SessionCapture:   "send commands to this world quietly and read the game's replies to them",
	SessionLines:     "read the text the game sends",
	PlayerInput:      "see everything you type, passwords included, and change it, drop it or send something else in its place",
	GMCPSupports:     "change what data the game sends (GMCP Core.Supports)",
	Store:            "keep its own data",
	Media:            "play sounds and music",
	FetchGamePacks:   "download the game's packs",
	UICommands:       "add commands and menu items",
	UIMenu:           "add commands and menu items",
	UIFocus:          "take the keyboard focus for its panels",
	UIArrangement:    "read and change how this world's windows and widgets are arranged",
	UITheme:          "add colour themes and ask you to use them",
	InputModes:       "add modes (like SAY) to your input line, which put words in front of what you send",
	UIBar:            "show a row of buttons above the input line",
	UISlot:           "show buttons in the input area, the status bar or a corner of the game",
	UIOverlay:        "put items on its own windows (and those of packages from the same author)",
	UIOverlayCover:   "draw over your game text",
	UIOverlayOther:   "put items on another package's windows",
	UIWorlds:         "list your worlds, add its own fields to them, and rearrange their windows",
	StateRead:        "read the state of this client: your worlds, windows, widgets, packages, settings and variables (secrets removed)",
	UIWorkspace:      "take over the whole window with a workspace",
	UIScreen:         "show its own screen (a web page without network access) inside the app",
	PackagesInstall:  "install other packages",
	WorldsRead:       "see your list of worlds and which are connected",
	WorldsAll:        "see and act in EVERY world you play, including what you type there",
	SessionReconnect: "disconnect a world and log in to it again as an account it names",
	DialogFiles:      "show open and save panels and read and write the files you pick in them",
	WorldsSession:    "send commands to any of your worlds and read the game's replies, naming the world",
	WorldsConnect:    "connect, disconnect and add worlds",
	UIClient:         "add menus and toolbar buttons to the whole window",
	UIChromeArrange:  "rearrange the window's menus and toolbar: put its items between the built-in ones and hide built-in buttons",
	UIWindow:         "open its own windows outside the client",
	KeysGlobal:       "add key bindings that work in every world",
	SettingsClient:   "read and change client settings",
	PackagesManage:   "install, turn on and turn off packages",
	UIAll:            "find and change other packages' panels and menus",
	TFEval:           "run TF commands, and through them programs on this computer",
	ClipboardWrite:   "put text on the clipboard",
	ClipboardRead:    "read the clipboard",
	Notify:           "show system notifications",
	SpeechListen:     "use the microphone for speech to text",
	SpeechSpeak:      "speak text aloud",
	EventsGlobal:     "send events to scripts in your other worlds",
	LuaReflect:       "read and change other scripts' variables in this world's shared Lua state",
	Process:          "run programs on this computer",
}

// Wording is the plain sentence a prompt shows for c (without the capability string). An
// unknown capability gets a generic sentence naming it.
func Wording(c Capability) string {
	if w, ok := wording[c]; ok {
		return w
	}
	s := string(c)
	switch {
	case strings.HasPrefix(s, "net:"):
		return "connect to " + strings.TrimPrefix(s, "net:")
	case strings.HasPrefix(s, "fs:read:"):
		return "read files in " + strings.TrimPrefix(s, "fs:read:")
	case strings.HasPrefix(s, "fs:write:"):
		return "read and change files in " + strings.TrimPrefix(s, "fs:write:")
	case strings.HasPrefix(s, "exec:"):
		return "run the program " + strings.TrimPrefix(s, "exec:")
	case strings.HasPrefix(s, "session:connect:"):
		return "move this world's connection to " + strings.TrimPrefix(s, "session:connect:")
	case strings.HasPrefix(s, GMCPSendPrefix):
		return "send the game's " + strings.TrimPrefix(s, GMCPSendPrefix) + " message"
	case strings.HasPrefix(s, "gmcp:"):
		return "use the game's " + strings.TrimPrefix(s, "gmcp:") + " data"
	case strings.HasPrefix(s, "ui:slot:"):
		return "put things in the " + strings.TrimPrefix(s, "ui:slot:") + " place on your screen"
	case strings.HasPrefix(s, "ui:bar:"):
		return "show a row of buttons above the input line"
	case strings.HasPrefix(s, "ui:overlay.other:"):
		return "draw over the window " + strings.TrimPrefix(s, "ui:overlay.other:") + " of another package"
	case strings.HasPrefix(s, "state:read:"):
		return "read the part of the client's state below " + strings.TrimPrefix(s, "state:read:")
	case strings.HasPrefix(s, "command:"):
		return "answer the command /" + strings.TrimPrefix(s, "command:") + " when you type it"
	case strings.HasPrefix(s, "call:"):
		return "call " + strings.TrimPrefix(s, "call:") + " in another package"
	}
	return "use " + s
}

// Prompt is the line a prompt shows for c: the wording, then the capability string.
func Prompt(c Capability) string { return Wording(c) + " (" + string(c) + ")" }

// OfficialOnly reports whether c may be held only by the client's own extensions (Principal.Official):
// addressing worlds by name. Everyone else is denied it, whatever the manifest declares and
// whatever the user answers: it is not asked, not granted and not remembered.
func OfficialOnly(c Capability) bool {
	return c == WorldsSession || c == UIWorlds || c == SessionReconnect || c == DialogFiles || IsStateRead(c)
}

// IsStateRead reports whether c is state:read or one of its targets (state:read:<path>).
func IsStateRead(c Capability) bool {
	return c == StateRead || strings.HasPrefix(string(c), string(StateRead)+":")
}

// StateReadCap is the permission for the part of the state tree below path: state:read:worlds,
// state:read:worlds/trek. An empty path is the blank permission.
func StateReadCap(path string) Capability {
	path = strings.Trim(path, "/")
	if path == "" {
		return StateRead
	}
	return Capability(string(StateRead) + ":" + path)
}

// ErrWorldClientReach is the install refusal for a world package declaring a Client capability.
var ErrWorldClientReach = fmt.Errorf("a world package cannot reach the whole client; ask its author for an extension")

// CheckManifest reports whether a package of kind k may declare caps: a world package (and the
// game) may not declare any cross-world capability (CrossWorld) nor process (25 7.1, first row; 06). The error
// names the first offending capability. Extensions may declare anything; their Client
// capabilities go to the client-level prompt (25 7.2).
func CheckManifest(k Kind, caps []Capability) error {
	if k != WorldPkg && k != Game {
		return nil
	}
	for _, c := range caps {
		if CrossWorld(c) {
			return fmt.Errorf("perm: %s: %w", c, ErrWorldClientReach)
		}
		if c == Process {
			return fmt.Errorf("perm: process is never granted to a world package")
		}
	}
	return nil
}

// ReflectDecision is lua_debug_reflection for p (25 3.5): off denies every script, on allows
// every script of the world, ask makes it the per-package grant lua:reflect, remembered per
// world (the user's own scripts are allowed). The kill switch denies packages.
func (m *Manager) ReflectDecision(p Principal, mode core.Reflection) Decision {
	switch {
	case p.Kind != User && m.ScriptsOff(p.World):
		return Deny
	case mode.On():
		return Allow
	case !mode.Ask():
		return Deny
	case p.Kind == User:
		return Allow
	case p.Kind == Game:
		return Deny
	}
	return m.Check(p, LuaReflect)
}

// RequestReflect decides as ReflectDecision does, asking through the Asker on Ask (done runs on
// the loop).
func (m *Manager) RequestReflect(p Principal, mode core.Reflection, why string, done func(granted bool)) {
	switch m.ReflectDecision(p, mode) {
	case Allow:
		done(true)
	case Deny:
		done(false)
	default:
		m.Request(p, LuaReflect, why, done)
	}
}

// CrossWorld reports whether c reaches beyond the package's own world into the user's other
// worlds or the client: every Client capability, and events:global (events to scripts in other
// worlds). A world-scoped package, Mudlet ones included, is strictly confined to its world: it
// never has these and cannot ask for them (owner, 2026-12-04; 25 1.6). Only a package the user
// ran client-wide and approved in the client-level prompt reaches other worlds.
func CrossWorld(c Capability) bool { return c.Reach() == ReachClient || c == EventsGlobal }

// ClientCaps lists the Client capabilities among caps, for the client-level prompt (25 7.2).
func ClientCaps(caps []Capability) []Capability {
	var out []Capability
	for _, c := range caps {
		if c.Reach() == ReachClient {
			out = append(out, c)
		}
	}
	return out
}
