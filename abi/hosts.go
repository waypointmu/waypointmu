// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/abi/slotspec"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/gfx"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/keys"
	"github.com/waypointmu/waypointmu/pkg/itemtree"
	"github.com/waypointmu/waypointmu/store/api"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/vfs"
	"github.com/waypointmu/waypointmu/world"
)

// Hosts are the client services entries use; a nil member means "not available in this client".
type Hosts struct {
	// Send sends one line to a world's game (send).
	Send func(world, text string) error

	Widgets WidgetsHost
	// KV, DB and Files are the caller's own storage (a key/value store, an SQL database, its folder or a shared one); nil: not available.
	KV    func() (api.KV, error)
	DB    func() (api.DB, error)
	Files func(path string, write bool) (vfs.FS, string, error)
	// Slots is the registry of on-screen entries every script puts items in (the front end reads it); ScreenItems says whether the player allows a package's on-screen items. nil: not available / allowed.
	Slots       *slotspec.Registry
	ScreenItems func(world, pkg string) bool
	// Trees are the client's element trees (ui._raw.mount and the rest); nil: not available.
	Trees *ui.Trees
	// MenuTarget is where the caller's menu items go (an error says why not); Panels lists the world's panels. nil: not available.
	MenuTarget func() (wm.MenuTarget, error)
	Panels     func() (any, error)
	// OwnFS is the caller's own files folder (not a shared one); Prompt asks the player for a line of text. nil: not available.
	OwnFS  func() (vfs.FS, error)
	Prompt core.Prompter
	// LocalStorageQuota is the package's localStorage quota in bytes (nil or 0: the default).
	LocalStorageQuota func() int
	// State is the app-state tree (wpmu.state); nil: not available.
	State StateHost
	// Surfaces is the runtime's store of drawing surfaces (gfx.sketch).
	Surfaces *gfx.Store
	// Items is the world's persistent item tree; nil: none.
	Items func(world string) *itemtree.Tree
	// Keys holds the client's key bindings and KeyCommand runs a bound command string; nil: not available.
	Keys       *keys.Registry
	KeyCommand func(world, owner, text string) error
	// Hints is the client's hints service; nil: none.
	Hints HintsFunc
	// Session reaches the world's game session; nil: no session.
	Session SessionHost
	// GMCP is the client's GMCP and MSDP state; nil: not available.
	GMCP *gmcp.State
	// Focus moves the panel focus (the client's /winnav); ClipboardSet and ClipboardGet reach the system clipboard; ArrangementPath is the file that keeps a world's arrangement. nil: not available.
	Focus           func(world, op, arg string) (any, error)
	ClipboardSet    func(world, text string) error
	ClipboardGet    func(world string) (string, error)
	ArrangementPath func(world string) string
	// ArrangementDefault takes a package's starting widget layout for a world
	// (wpmu.ui.arrangement.set with {default: true}); true: it was applied.
	ArrangementDefault func(world, owner string, arrangement []byte) (bool, error)
	// Input is the front end's input line, Settings the world settings; nil: not available.
	Input    head.InputLine
	Settings world.ScriptSettings
	// GPlus is what GMCP+ presents in a world; Control says who controls its session. nil: not available.
	GPlus, Control func(world string) any
	// GPlusFor, when set, answers GPlus for one caller (its Owner).
	GPlusFor func(world, owner string) any
	// Worlds lists the player's worlds (wpmu.worlds); nil: not available.
	Worlds func() []WorldRef
	// Echo shows text (a string or a list of styled spans) in world's output; Use switches a widget or package on for the caller's world; Stats counts the caller's language's rules; Line is the line a handler runs on (nil: none); Events is the event bus; Triggers the caller's own rule table. nil: not available.
	Echo     func(world string, text any) error
	Use      func(id string) error
	Stats    func() trigger.ProfileStats
	Line     func() LineHost
	Events   EventBus
	Triggers TriggerHost
	// PkgSettings are the calling package's own settings (an error says why not: no package, no library); nil: not available.
	PkgSettings func() (PkgSettings, error)
	// PkgID is the caller's own package id ("" for a script that is no package).
	PkgID func() string
	// Channel is the calling package's private event channel (wpmu.pkg.on and raise); an error
	// for a script that is no package.
	Channel func() (*Channel, error)
	// OpenPkgManager asks the window to open the Package Manager on package id's page; PkgSettingsOf are another package's settings (wpmu.pkg.settings.open of a package that is not the caller's). nil: not available.
	OpenPkgManager func(id string) error
	PkgSettingsOf  func(id string) (PkgSettings, error)
	// Form shows form dialogs (wpmu.dialog.form); nil: not available.
	Form FormHost
	// Theme is the window's themes (wpmu.theme); nil: not available.
	Theme ThemeHost
	// HTTP runs a request for the caller (the engine checks the owner's net permission in its gate); Fetch is the client's cached fetch (nil: plain GET through HTTP).
	HTTP  HTTPFunc
	Fetch FetchFunc
	// Media plays sounds; Capture does quiet reads on the world's session; PermRequest asks the player for a capability; TF runs a line of TinyFugue. nil: not available.
	Media       MediaHost
	Capture     CaptureFunc
	PermRequest func(capability, why string, answer func(bool))
	TF          func(world, code string) error
	// Display are the head's capabilities for the caller's world; nil: none known.
	Display func(world string) display.Caps
}

// MaxWorldName bounds a world named by a script.
const MaxWorldName = 256

// ResolveWorld is the world a call acts on: the caller's own, or, for a client-level extension,
// the one it names (which also needs ui:worlds). what prefixes the messages ("widgets").
func ResolveWorld(c Ctx, named, what string) (string, error) {
	return ResolveWorldHint(c, named, what, "")
}

// ResolveWorldHint is ResolveWorld with a hint added to the "names the world" message.
func ResolveWorldHint(c Ctx, named, what, hint string) (string, error) {
	world := c.World()
	if named != "" && named != world {
		if !c.ClientLevel() {
			return "", WrapPermission("a world package acts on its own world only")
		}
		if err := c.Check("ui:worlds"); err != nil {
			return "", err
		}
		world = named
	} else if c.ClientLevel() {
		return "", errors.New(what + ": a client-level extension names the world" + hint)
	}
	if world == "" || len(world) > MaxWorldName || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New(what + ": a world name expected")
	}
	if world != c.World() && c.ScriptsOff(world) {
		return "", WrapPermission("scripts are off in %s", world)
	}
	return world, nil
}

// WidgetInfo is a widget as wpmu.widgets.list shows it.
type WidgetInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Package   string `json:"package,omitempty"`
	BuiltIn   bool   `json:"builtIn"`
	Installed bool   `json:"installed"`
	On        bool   `json:"on"`
	OnAll     bool   `json:"onAll"`
	Rules     string `json:"rules"` // when it is suggested, in one plain sentence
}

// WidgetsHost is the client's widget set. Calls come on the engine loop. Rules are the JSON
// {when, never} of two expression trees.
type WidgetsHost interface {
	WidgetList(world string) ([]WidgetInfo, error)
	WidgetSwitch(world, id string, on bool) error
	WidgetRules(id string) (json.RawMessage, error)
	WidgetSetRules(id string, rules json.RawMessage) error
}

// Storage is a package's private storage: its vfs folder, key/value store and SQLite database.
// Any field may be nil (that part is unavailable).
type Storage struct {
	FS vfs.FS
	KV api.KV
	DB api.DB
}
