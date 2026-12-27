// SPDX-License-Identifier: GPL-3.0-or-later

package js

// Screens (docs/adr/0006): a package's own web page, shown by a front end that can sandbox one,
// with a message channel between the page and the package's script. The engine never gives the page
// anything: it carries JSON to and from the realm that offered it, for that realm's world only.
//
//	wpmu.screen.available()                          may this package offer one here
//	wpmu.screen.register({id, title, page, command,  offer it; page is an HTML file of the package
//	    families, menu, open(arg), message(data)})
//	      menu: {path: "Tools", label, accelerator}   a client-level screen's own menu item (shown while it is offered)
//	wpmu.screen.show(id)        -> Promise           bring it to the front (asks ui:screen once)
//	wpmu.screen.post(id, data)                       send JSON to the page
//	wpmu.screen.unregister(id)
//
// A client-level extension (one realm for the whole client, world "") offers a screen that
// belongs to no world: the page addresses worlds explicitly. Its callbacks get the world as a
// second argument, open(arg, world) and message(data, world), and show(id, world) and
// post(id, data, world) name the world they are for (none: the client). A world's package
// never names a world: its own is implied.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// Limits of a screen.
const (
	MaxScreensPerPk  = 4
	MaxScreenPage    = wm.MaxPackageRead
	MaxScreenMessage = 8 << 20
	maxScreenTitle   = 60
)

// Screen is a screen as a package offers it to the front end.
type Screen struct {
	// World is the world the screen belongs to; "" is a client-level screen, offered by a
	// client-level extension, that every world of its Families may use.
	World, Package string
	ID, Title      string
	// Command is the slash command the player may open it with ("" none), without the slash.
	Command string
	// Families are the game families it is for (session.GameType.Family); none: every game.
	Families []string
	// Menu is the menu item the screen asks for, so that the package, not the client, puts its entry in
	// the menu bar (a client-level screen only). Nil: none.
	Menu *ScreenMenu
	// Dialog asks the front end to show the page as one of its dialogs, over the game, instead of in
	// place of it (register's present: "dialog").
	Dialog bool
	// Page is the HTML document, read from the package's files. The front end must treat it as
	// untrusted: a sandbox without the window's origin, and no network.
	Page string
	// Open is the player asking for it (the command, a menu item, a key), with what was typed after.
	Open func(arg string)
	// OpenIn is Open for a client-level screen: in which world the player asked.
	OpenIn func(world, arg string)
	// Message is JSON from the page. It reaches the script only where the player allows ui:screen
	// (asked on the first one, so one page can serve several worlds).
	Message func(data string)
	// MessageFrom is Message for a client-level screen: the world whose tab the page was in
	// when it spoke. The front end names it from the frame, never from the message.
	MessageFrom func(world, data string)
}

// ScreenMenu is the menu item a screen asks for: an app-wide item that opens it, shown while the screen
// is offered and withdrawn when it is not (the package removed, switched off or unloaded).
type ScreenMenu struct {
	// Path is the menu it goes in: "Tools" (the only one a package may add to this way; "" is Tools).
	Path string
	// Label is the item's text (the screen's title when empty).
	Label string
	// Accelerator is an optional key sequence ("Ctrl+Shift+O"); one that is taken is left off.
	Accelerator string
}

// ScreenHost is a front end that can show a package's page (Options.Screens). All calls are on the
// loop.
type ScreenHost interface {
	// OfferScreen adds the screen; withdraw takes it away again.
	OfferScreen(s Screen) (withdraw func(), err error)
	ShowScreen(world, pkg, id string) error
	PostScreen(world, pkg, id, data string) error
}

type realmScreen struct {
	withdraw func()
	// allowed: the player allows ui:screen here, so messages and posts pass
	allowed bool
	waiting []heldScreenMessage // messages held while the player is asked
}

type heldScreenMessage struct{ world, data string }

// maxScreenWaiting bounds the messages held while the player is asked.
const maxScreenWaiting = 32

var (
	screenID      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	screenCommand = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

	errNoScreens = errors.New("this client cannot show a package's screen")
	// errScreenTrust is the refusal for anything but our own signed packages and a developer's
	// folder: a screen is a whole web page inside the app.
	errScreenTrust = fmt.Errorf("%w: only packages signed as c/waypointmu/* or a folder linked in developer mode may show a screen", errPermission)
)

var screenAPI = []APIEntry{
	{"screen.available", Sync, nil},
	{"screen.register", Sync, []string{"spec"}},
	{"screen.show", Async, []string{"id", "world"}},
	{"screen.post", Sync, []string{"id", "data", "world"}},
	{"screen.unregister", Sync, []string{"id"}},
}

// screenHost is the front end's host, once the realm is known to be allowed a screen at all.
func (r *Realm) screenHost() (ScreenHost, error) {
	if r.rt.rs.o.Screens == nil {
		return nil, errNoScreens
	}
	if r.std == nil || !r.std.Screens {
		return nil, errScreenTrust
	}
	if r.rt.world == "" && !r.clientLevel() {
		return nil, errors.New("a screen belongs to a world")
	}
	return r.rt.rs.o.Screens, nil
}

// clientLevel reports whether the realm is a client-level extension's: the one realm of a package
// that runs once for the whole client (world ""), not one of a world.
func (r *Realm) clientLevel() bool {
	return r.rt.world == "" && r.owner.Kind == perm.Extension && r.std != nil && r.std.ClientWide
}

// maxWorldName bounds a world named by a client-level extension.
const maxWorldName = 256

// screenWorld is the world a call of a screen is for: a world's package always its own; a
// client-level extension the one named in a[i] (none: "", the client).
func (r *Realm) screenWorld(a args, i int) (string, error) {
	if !r.clientLevel() {
		return r.rt.world, nil
	}
	w := ""
	if len(a) > i && string(a[i]) != "null" {
		if json.Unmarshal(a[i], &w) != nil {
			return "", errors.New("world: a world name")
		}
	}
	if len(w) > maxWorldName || strings.ContainsFunc(w, unicode.IsControl) {
		return "", errors.New("world: not a world name")
	}
	return w, nil
}

func (r *Realm) screenDecision() perm.Decision {
	pm := r.rt.rs.o.Perm
	if pm == nil {
		return perm.Allow
	}
	return pm.Check(r.screenPrincipal(), perm.UIScreen)
}

func (r *Realm) screenPrincipal() perm.Principal {
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	return p
}

func (r *Realm) screenRegister(a args) (any, error) {
	h, err := r.screenHost()
	if err != nil {
		return nil, err
	}
	var spec struct {
		ID       string   `json:"id"`
		Title    string   `json:"title"`
		Page     string   `json:"page"`
		Command  string   `json:"command"`
		Present  string   `json:"present"`
		Families []string `json:"families"`
		Menu     *struct {
			Path        string `json:"path"`
			Label       string `json:"label"`
			Accelerator string `json:"accelerator"`
		} `json:"menu"`
		Open struct {
			CB int `json:"$cb"`
		} `json:"open"`
		Message struct {
			CB int `json:"$cb"`
		} `json:"message"`
	}
	if len(a) == 0 || json.Unmarshal(a[0], &spec) != nil {
		return nil, errors.New("register({id, title, page, command, families, menu, open, message})")
	}
	if r.screenDecision() == perm.Deny {
		return nil, fmt.Errorf("%w: %s", errPermission, perm.UIScreen)
	}
	title := strings.TrimSpace(spec.Title)
	switch {
	case !screenID.MatchString(spec.ID):
		return nil, errors.New("id: a short lower-case word")
	case title == "" || len([]rune(title)) > maxScreenTitle || strings.ContainsFunc(title, unicode.IsControl):
		return nil, fmt.Errorf("title: 1 to %d characters", maxScreenTitle)
	case spec.Present != "" && spec.Present != "dialog":
		return nil, errors.New(`present: "dialog", or leave it out`)
	case spec.Command != "" && !screenCommand.MatchString(spec.Command):
		return nil, errors.New("command: a short lower-case word, without the slash")
	case spec.Message.CB == 0 || spec.Open.CB == 0:
		return nil, errors.New("open and message must be functions")
	case r.screens[spec.ID] != nil:
		return nil, fmt.Errorf("the screen %s is registered already", spec.ID)
	case len(r.screens) >= MaxScreensPerPk:
		return nil, errors.New("too many screens")
	}
	var menu *ScreenMenu
	if spec.Menu != nil {
		label := strings.TrimSpace(spec.Menu.Label)
		if label == "" {
			label = title
		}
		switch {
		case !r.clientLevel():
			return nil, errors.New("menu: only a client-level extension's screen may ask for a menu item")
		case spec.Menu.Path != "" && !strings.EqualFold(strings.TrimSpace(spec.Menu.Path), "Tools"):
			return nil, errors.New(`menu.path: "Tools" is the only menu a screen may add to`)
		case len([]rune(label)) > maxScreenTitle || strings.ContainsFunc(label, unicode.IsControl):
			return nil, fmt.Errorf("menu.label: 1 to %d characters", maxScreenTitle)
		case len(spec.Menu.Accelerator) > 40 || strings.ContainsFunc(spec.Menu.Accelerator, unicode.IsControl):
			return nil, errors.New("menu.accelerator: a key sequence such as Ctrl+Shift+O")
		}
		menu = &ScreenMenu{Path: "Tools", Label: label, Accelerator: strings.TrimSpace(spec.Menu.Accelerator)}
	}
	page, err := wm.ReadPackageFile(r.std.Dir, spec.Page, MaxScreenPage)
	if err != nil {
		return nil, fmt.Errorf("page: %w", err)
	}
	st := &realmScreen{}
	id, openCB, msgCB := spec.ID, spec.Open.CB, spec.Message.CB
	openIn := func(world, arg string) {
		if r.screens[id] == st {
			_, _ = r.fire(callHandler, "screen open", openCB, arg, world)
		}
	}
	st.withdraw, err = h.OfferScreen(Screen{
		World: r.rt.world, Package: r.id, ID: id, Title: title, Command: spec.Command,
		Families: slices.Clone(spec.Families), Menu: menu, Dialog: spec.Present == "dialog", Page: string(page),
		Open:        func(arg string) { openIn(r.rt.world, arg) },
		OpenIn:      openIn,
		Message:     func(data string) { r.screenMessage(st, id, msgCB, r.rt.world, data) },
		MessageFrom: func(world, data string) { r.screenMessage(st, id, msgCB, world, data) },
	})
	if err != nil {
		return nil, err
	}
	if r.screens == nil {
		r.screens = map[string]*realmScreen{}
	}
	r.screens[id] = st
	return nil, nil
}

// screenMessage carries one message of the page to the script as message(data, world). Until the
// player allows ui:screen the messages wait, and are all delivered on a yes.
func (r *Realm) screenMessage(st *realmScreen, id string, msgCB int, world, data string) {
	if r.screens[id] != st || r.closed || len(data) > MaxScreenMessage || !json.Valid([]byte(data)) {
		return
	}
	deliver := func(m heldScreenMessage) {
		_, _ = r.fire(callHandler, "screen message", msgCB, json.RawMessage(m.data), m.world)
	}
	m := heldScreenMessage{world, data}
	if st.allowed {
		deliver(m)
		return
	}
	if len(st.waiting) >= maxScreenWaiting {
		return
	}
	st.waiting = append(st.waiting, m)
	if len(st.waiting) > 1 {
		return // asked already
	}
	r.screenAllow(st, id, func(err error) {
		held := st.waiting
		st.waiting = nil
		if err != nil {
			return
		}
		for _, m := range held {
			deliver(m)
		}
	})
}

// screenAllow puts ui:screen to the player when it is not answered yet and marks the screen
// allowed on a yes. done runs once.
func (r *Realm) screenAllow(st *realmScreen, id string, done func(error)) {
	yes := func() {
		if r.closed || r.screens[id] != st {
			done(ErrClosed)
			return
		}
		st.allowed = true
		done(nil)
	}
	switch r.screenDecision() {
	case perm.Allow:
		yes()
	case perm.Ask:
		r.rt.rs.o.Perm.Request(r.screenPrincipal(), perm.UIScreen, "", func(ok bool) {
			if !ok {
				done(fmt.Errorf("%w: %s was declined", errPermission, perm.UIScreen))
				return
			}
			yes()
		})
	default:
		done(fmt.Errorf("%w: %s", errPermission, perm.UIScreen))
	}
}

func (r *Realm) screenShow(a args, done func(any, error)) {
	h, err := r.screenHost()
	if err != nil {
		done(nil, err)
		return
	}
	id := a.str(0)
	st := r.screens[id]
	if st == nil {
		done(nil, fmt.Errorf("no screen %q", id))
		return
	}
	r.screenAllow(st, id, func(err error) {
		if err != nil {
			done(nil, err)
			return
		}
		w, err := r.screenWorld(a, 1)
		if err != nil {
			done(nil, err)
			return
		}
		done(nil, h.ShowScreen(w, r.id, id))
	})
}

func (r *Realm) screenPost(a args) (any, error) {
	h, err := r.screenHost()
	if err != nil {
		return nil, err
	}
	id := a.str(0)
	st := r.screens[id]
	if st == nil || !st.allowed {
		return nil, fmt.Errorf("the screen %q is not shown", id)
	}
	if r.screenDecision() != perm.Allow {
		return nil, fmt.Errorf("%w: %s", errPermission, perm.UIScreen)
	}
	data := "null"
	if len(a) > 1 {
		data = string(a[1])
	}
	if len(data) > MaxScreenMessage {
		return nil, errors.New("the message is too large")
	}
	w, err := r.screenWorld(a, 2)
	if err != nil {
		return nil, err
	}
	return nil, h.PostScreen(w, r.id, id, data)
}

func (r *Realm) screenDrop(id string) {
	if st := r.screens[id]; st != nil {
		delete(r.screens, id)
		if st.withdraw != nil {
			st.withdraw()
		}
	}
}

func (r *Realm) screenTeardown() {
	for id := range r.screens {
		r.screenDrop(id)
	}
}

func init() {
	API = append(API, screenAPI...)
	syncFns["screen.available"] = func(r *Realm, _ args) (any, error) {
		_, err := r.screenHost()
		return err == nil && r.screenDecision() != perm.Deny, nil
	}
	syncFns["screen.register"] = (*Realm).screenRegister
	syncFns["screen.post"] = (*Realm).screenPost
	syncFns["screen.unregister"] = func(r *Realm, a args) (any, error) { r.screenDrop(a.str(0)); return nil, nil }
	asyncFns["screen.show"] = (*Realm).screenShow
}
