// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// screens.go: the screens packages bring (wpmu.screen; waypointmu docs/adr/0006). A world's package
// offers an HTML page with a slash command; the window shows the page in a sandboxed frame and
// carries JSON between the frame and the realm that offered it. The engine decides who may offer
// one (waypointmu); here are the offers, the commands and the window's calls. Everything is on the
// loop but the exported methods.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// The object editor is a package (waypointmu/object-editor-client). The client knows only its command and
// screen names, so that Cmd-E, the menu and /objedit can say what to do while it is not there.
const (
	objeditCommand = "objedit"
	objeditScreen  = "object-editor"
	// The Offline Code Editor is a package of its own (waypointmu/offline-editor-client) since it was parted
	// out of the object editor; /objedit --offline still reaches it, as it did before the split.
	offlineScreen = "offline-code-editor"
	offlineFlag   = "--offline"
)

// ScreenInfo is a screen a world offers, as the window lists it (frontend contract: ScreenInfo).
type ScreenInfo struct {
	Session  string   `json:"session"`
	Package  string   `json:"package"`
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Command  string   `json:"command"`
	Families []string `json:"families"`
	// Menu is the item the package put in the menu bar for it ("" none); the menu itself is built from the
	// offers (screenMenuAdd), so the client names no package here.
	Menu string `json:"menu,omitempty"`
	// Dialog: the window shows it as a dialog over the game
	Dialog bool `json:"dialog,omitempty"`
}

type screenKey struct{ world, pkg, id string }

type screenState struct {
	offers   map[screenKey]*js.Screen
	commands map[string]bool // the slash commands registered for screens
}

// jsScreens is the engine as js.ScreenHost.
type jsScreens struct{ e *Engine }

var _ js.ScreenHost = jsScreens{}

var errScreenIsolation = errors.New("this system cannot yet keep a package's screen away from the client, so it is not shown")

func (j jsScreens) OfferScreen(s js.Screen) (func(), error) {
	e := j.e
	if !e.o.Screens {
		return nil, errScreenIsolation
	}
	if s.Command != "" {
		if err := e.screenCommand(s.Command); err != nil {
			return nil, err
		}
	}
	if e.screens.offers == nil {
		e.screens.offers = map[screenKey]*js.Screen{}
	}
	k := screenKey{s.World, s.Package, s.ID}
	e.screens.offers[k] = &s
	unmenu := e.screenMenuAdd(&s)
	e.emitScreens()
	return func() {
		if e.screens.offers[k] == &s {
			delete(e.screens.offers, k)
			unmenu()
			e.emitScreens()
		}
	}, nil
}

// screenMenuAdd puts the menu item a client-level screen asked for in the app menu (Tools) and returns
// what takes it away again. It is an ordinary app-wide command, so the native menu and the menu bar both
// show it, and it goes with the screen when the package is removed, switched off or unloaded. Clicking it
// opens the screen for the world in front, or for the client when no world is open.
func (e *Engine) screenMenuAdd(s *js.Screen) func() {
	if s.Menu == nil || s.World != "" {
		return func() {}
	}
	owner := ui.Owner("screen:" + s.Package + "/" + s.ID)
	pkg, id := s.Package, s.ID
	set := e.menuReg().App()
	cid, _, err := set.Append(wm.Command{
		Owner: owner, Package: pkg, Name: s.Menu.Label, Shortcut: s.Menu.Accelerator, Menu: true,
		Tooltip: "package " + pkg,
		OnRun: func(session string) {
			// no world is fine: a client-level screen opens for the client ("") when none is in front
			w := e.attKey(session)
			if o := e.offerFor(w, pkg, id); o != nil {
				openScreenFor(o, w, "")
			}
		},
	})
	if err != nil {
		e.echo("% The menu item " + s.Menu.Label + " of " + pkg + " was not added: " + err.Error())
		return func() {}
	}
	return func() { set.Remove(owner, cid) }
}

func (j jsScreens) ShowScreen(world, pkg, id string) error {
	return j.e.screenEvent("screen-show", world, pkg, id, nil)
}

func (j jsScreens) PostScreen(world, pkg, id, data string) error {
	return j.e.screenEvent("screen-message", world, pkg, id, json.RawMessage(data))
}

// screenEvent tells the window about one screen of world (a client-level screen is offered under
// world "" and shown for the world named: "" the client). A Reply: never dropped or coalesced.
func (e *Engine) screenEvent(name, world, pkg, id string, data json.RawMessage) error {
	if e.screens.offers[screenKey{world, pkg, id}] == nil && e.screens.offers[screenKey{"", pkg, id}] == nil {
		return errors.New("no such screen")
	}
	payload := map[string]any{"session": e.attWin(world), "package": pkg, "id": id}
	if data != nil {
		payload["data"] = data
	}
	e.hub.Post(head.Message{Class: head.Reply, Payload: gui.Event{Name: name, Data: payload}})
	return nil
}

func (e *Engine) screenList() []ScreenInfo {
	out := []ScreenInfo{}
	for k, s := range e.screens.offers {
		f := append([]string{}, s.Families...)
		info := ScreenInfo{Session: e.attWin(k.world), Package: k.pkg, ID: k.id, Title: s.Title, Command: s.Command, Families: f, Dialog: s.Dialog}
		if s.Menu != nil {
			info.Menu = s.Menu.Label
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return strings.Compare(a.Session+"\x00"+a.Package+"\x00"+a.ID, b.Session+"\x00"+b.Package+"\x00"+b.ID) < 0
	})
	return out
}

func (e *Engine) emitScreens() { e.emitEvent("", "screens", "screens", e.screenList()) }

// screenCommand registers /name for screens, once. A package never takes a command that is there
// already.
func (e *Engine) screenCommand(name string) error {
	if e.screens.commands[name] {
		return nil
	}
	if _, taken := e.in.Command(name); taken {
		return fmt.Errorf("/%s is a command already", name)
	}
	e.registerScreenCommand(name)
	return nil
}

// objectRef is what /edit takes to the object editor: a dbref (#123), me or here, with an attribute after a slash.
var objectRef = regexp.MustCompile(`(?i)^(#-?[0-9]+|me|here)(/\S+)?$`)

// wrapEditCommand makes /edit #123 and /edit #123/ATTRIBUTE open the object editor, as they did in
// squatClient. TinyFugue's /edit (macros) keeps everything else, and also what only looks like an
// object: a macro that has that very name (a macro called "here"), a line typed by a script or a
// peer (an origin: the editor is the player's), and what is typed where the editor would not be
// offered (not a MUSH, or no editor installed) unless it is plainly a dbref, which says how to get it.
func (e *Engine) wrapEditCommand() {
	prev, had := e.in.Command("edit")
	tf := func(in *gtfparser.Interp, args string) gtfparser.Value {
		if had {
			return prev(in, args)
		}
		return gtfparser.Int(0)
	}
	e.in.RegisterCommand("edit", func(in *gtfparser.Interp, args string) gtfparser.Value {
		a := strings.TrimSpace(args)
		if !objectRef.MatchString(a) || in.FindMacro(a) != nil || in.CurrentOrigin() != "" {
			return tf(in, args)
		}
		w := e.scriptWorld()
		if s := e.screenByCommand(w, objeditCommand); s != nil {
			openScreenFor(s, w, a)
			return gtfparser.Int(1)
		}
		if !e.objectEditorExpected(w) || !strings.HasPrefix(a, "#") {
			return tf(in, args) // me and here may be anything of TinyFugue's where there is no editor to open
		}
		e.noScreen(w, objeditCommand)
		return gtfparser.Int(0)
	})
}

// objectEditorExpected reports whether the object editor is something this world could have: a MUSH
// (by what the game said it is), or a relay's world.
func (e *Engine) objectEditorExpected(world string) bool {
	family := ""
	if s := e.sessions[world]; s != nil && s.gt != nil {
		family = s.gt.Result().Family
	}
	return family == "mush" || e.attached(world) != nil
}

// openScreenFor is the player asking for s in world: a client-level screen is told which world.
func openScreenFor(s *js.Screen, world, arg string) {
	if s.World == "" && s.OpenIn != nil {
		s.OpenIn(world, arg)
		return
	}
	s.Open(arg)
}

func (e *Engine) registerScreenCommand(name string) {
	if e.screens.commands == nil {
		e.screens.commands = map[string]bool{}
	}
	e.screens.commands[name] = true
	e.in.RegisterCommand(name, func(_ *gtfparser.Interp, args string) gtfparser.Value {
		w := e.scriptWorld()
		if name == objeditCommand {
			if rest, ok := offlineArg(args); ok {
				return e.openOffline(w, rest)
			}
		}
		if s := e.screenByCommand(w, name); s != nil {
			openScreenFor(s, w, strings.TrimSpace(args))
			return gtfparser.Int(1)
		}
		e.noScreen(w, name)
		return gtfparser.Int(0)
	})
}

// offlineArg says whether /objedit's arguments ask for the Offline Code Editor (--offline first), and gives
// what follows the flag.
func offlineArg(args string) (rest string, ok bool) {
	a := strings.TrimSpace(args)
	if a == offlineFlag {
		return "", true
	}
	if strings.HasPrefix(a, offlineFlag) && (a[len(offlineFlag)] == ' ' || a[len(offlineFlag)] == '\t') {
		return strings.TrimSpace(a[len(offlineFlag):]), true
	}
	return "", false
}

// openOffline opens the Offline Code Editor screen for /objedit --offline. It is found by its screen id
// (it registers no command of its own), so nothing here names its package.
func (e *Engine) openOffline(world, arg string) gtfparser.Value {
	if s := e.screenFind(world, func(s *js.Screen) bool { return s.ID == offlineScreen }); s != nil {
		openScreenFor(s, world, arg)
		return gtfparser.Int(1)
	}
	if !e.o.Screens {
		e.echo("% The Offline Code Editor cannot be shown here: " + errScreenIsolation.Error() + ".")
	} else {
		e.echo("% The Offline Code Editor is not installed or not switched on: /package install waypointmu/offline-editor-client, or /package -e waypointmu/offline-editor-client.")
	}
	return gtfparser.Int(0)
}

// noScreen answers a screen command in a world where no package offers it.
func (e *Engine) noScreen(world, name string) {
	if name == objeditCommand && e.objectEditorExpected(world) {
		switch {
		case !e.o.Screens:
			e.echo("% The object editor cannot be shown here: " + errScreenIsolation.Error() + ".")
		default:
			e.echo("% The object editor is not installed or not switched on in this world: /package install waypointmu/object-editor-client, or /package -e waypointmu/object-editor-client.")
		}
		return
	}
	e.echo("% " + name + ": no such command")
}

func (e *Engine) screenByCommand(world, name string) *js.Screen {
	return e.screenFind(world, func(s *js.Screen) bool { return s.Command == name })
}

// screenForGame reports whether a screen is offered for the kind of game world is: nothing before
// the kind is known. A relay's world is judged by the window, which has its kind from the relay.
func (e *Engine) screenForGame(world string, s *js.Screen) bool {
	if len(s.Families) == 0 || e.attached(world) != nil {
		return true
	}
	x := e.sessions[world]
	return x != nil && x.gt != nil && slices.Contains(s.Families, x.gt.Result().Family)
}

// screenFind is world's matching screen; ours before anyone's.
func (e *Engine) screenFind(world string, match func(*js.Screen) bool) *js.Screen {
	var keys []screenKey
	for k, s := range e.screens.offers {
		// a client-level screen (world "") is every world's, where its game families fit
		if (k.world == world || k.world == "") && match(s) && e.screenForGame(world, s) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	rank := func(k screenKey) string {
		if strings.HasPrefix(k.pkg, "waypointmu/") {
			return "0" + k.pkg + "/" + k.id
		}
		return "1" + k.pkg + "/" + k.id
	}
	slices.SortFunc(keys, func(a, b screenKey) int { return strings.Compare(rank(a), rank(b)) })
	return e.screens.offers[keys[0]]
}

// ---- the window's calls

// Screens lists the screens the worlds offer.
func (e *Engine) Screens() []ScreenInfo {
	out := []ScreenInfo{}
	_ = e.Do(func() { out = e.screenList() })
	return out
}

// ScreenPage is the HTML of a screen session offers. The window frames it without its own origin.
func (e *Engine) ScreenPage(session, pkg, id string) (string, error) {
	page, err := "", error(nil)
	_ = e.Do(func() {
		s := e.offerFor(e.attKey(session), pkg, id)
		if s == nil {
			err = errors.New("that screen is not offered here any more")
			return
		}
		page = s.Page
	})
	return page, err
}

// OpenScreen is the player asking for screen id in session (the menu, Cmd-E): false when no
// package offers it there.
func (e *Engine) OpenScreen(session, id, arg string) (bool, error) {
	found := false
	err := e.Do(func() {
		w := e.attKey(session)
		if s := e.screenFind(w, func(s *js.Screen) bool { return s.ID == id }); s != nil {
			found = true
			openScreenFor(s, w, arg)
		}
	})
	return found, err
}

// ScreenMessage is JSON from a screen's frame to the realm that offered it for session. The window
// names the package and screen from the frame the message came from, never from the message.
func (e *Engine) ScreenMessage(session, pkg, id, data string) error {
	if len(data) > js.MaxScreenMessage {
		return errors.New("the message is too large")
	}
	// posted, not waited for: the answer comes back as a screen-message event
	e.post(func() {
		w := e.attKey(session)
		if s := e.screens.offers[screenKey{w, pkg, id}]; s != nil {
			s.Message(data)
			return
		}
		// a client-level screen: the frame's world must be one that exists
		if s := e.screens.offers[screenKey{"", pkg, id}]; s != nil && s.MessageFrom != nil && (e.sessions[w] != nil || e.attached(w) != nil) {
			s.MessageFrom(w, data)
		}
	})
	return nil
}

// offerFor is the screen pkg/id offered for world, or the client-level one.
func (e *Engine) offerFor(world, pkg, id string) *js.Screen {
	if s := e.screens.offers[screenKey{world, pkg, id}]; s != nil {
		return s
	}
	return e.screens.offers[screenKey{"", pkg, id}]
}
