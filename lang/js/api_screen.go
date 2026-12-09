// SPDX-License-Identifier: GPL-3.0-or-later

package js

// Screens (docs/adr/0006): a package's own web page, shown by a front end that can sandbox one,
// with a message channel between the page and the package's script. The engine never gives the page
// anything: it carries JSON to and from the realm that offered it, for that realm's world only.
//
//	wpmu.screen.available()                          may this package offer one here
//	wpmu.screen.register({id, title, page, command,  offer it; page is an HTML file of the package
//	    families, open(arg), message(data)})
//	wpmu.screen.show(id)        -> Promise           bring it to the front (asks ui:screen once)
//	wpmu.screen.post(id, data)                       send JSON to the page
//	wpmu.screen.unregister(id)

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
	World, Package string
	ID, Title      string
	// Command is the slash command the player may open it with ("" none), without the slash.
	Command string
	// Families are the game families it is for (session.GameType.Family); none: every game.
	Families []string
	// Page is the HTML document, read from the package's files. The front end must treat it as
	// untrusted: a sandbox without the window's origin, and no network.
	Page string
	// Open is the player asking for it (the command, a menu item, a key), with what was typed after.
	Open func(arg string)
	// Message is JSON from the page. It reaches the script only where the player allows ui:screen
	// (asked on the first one, so one page can serve several worlds).
	Message func(data string)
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
	waiting []string // messages held while the player is asked
}

// maxScreenWaiting bounds the messages held while the player is asked.
const maxScreenWaiting = 32

var (
	screenID      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	screenCommand = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

	errNoScreens = errors.New("this client cannot show a package's screen")
	// errScreenTrust is the refusal for anything but our own signed packages and a developer's
	// folder: a screen is a whole web page inside the app.
	errScreenTrust = fmt.Errorf("%w: only packages signed as waypointmu/* or a folder linked in developer mode may show a screen", errPermission)
)

var screenAPI = []APIEntry{
	{"screen.available", Sync, nil},
	{"screen.register", Sync, []string{"spec"}},
	{"screen.show", Async, []string{"id"}},
	{"screen.post", Sync, []string{"id", "data"}},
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
	if r.rt.world == "" {
		return nil, errors.New("a screen belongs to a world")
	}
	return r.rt.rs.o.Screens, nil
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
		Families []string `json:"families"`
		Open     struct {
			CB int `json:"$cb"`
		} `json:"open"`
		Message struct {
			CB int `json:"$cb"`
		} `json:"message"`
	}
	if len(a) == 0 || json.Unmarshal(a[0], &spec) != nil {
		return nil, errors.New("register({id, title, page, command, families, open, message})")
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
	case spec.Command != "" && !screenCommand.MatchString(spec.Command):
		return nil, errors.New("command: a short lower-case word, without the slash")
	case spec.Message.CB == 0 || spec.Open.CB == 0:
		return nil, errors.New("open and message must be functions")
	case r.screens[spec.ID] != nil:
		return nil, fmt.Errorf("the screen %s is registered already", spec.ID)
	case len(r.screens) >= MaxScreensPerPk:
		return nil, errors.New("too many screens")
	}
	page, err := wm.ReadPackageFile(r.std.Dir, spec.Page, MaxScreenPage)
	if err != nil {
		return nil, fmt.Errorf("page: %w", err)
	}
	st := &realmScreen{}
	id, openCB, msgCB := spec.ID, spec.Open.CB, spec.Message.CB
	st.withdraw, err = h.OfferScreen(Screen{
		World: r.rt.world, Package: r.id, ID: id, Title: title, Command: spec.Command,
		Families: slices.Clone(spec.Families), Page: string(page),
		Open: func(arg string) {
			if r.screens[id] == st {
				_, _ = r.fire(callHandler, "screen open", openCB, arg)
			}
		},
		Message: func(data string) {
			if r.screens[id] != st || r.closed || len(data) > MaxScreenMessage || !json.Valid([]byte(data)) {
				return
			}
			deliver := func(d string) { _, _ = r.fire(callHandler, "screen message", msgCB, json.RawMessage(d)) }
			if st.allowed {
				deliver(data)
				return
			}
			if len(st.waiting) >= maxScreenWaiting {
				return
			}
			st.waiting = append(st.waiting, data)
			if len(st.waiting) > 1 {
				return // asked already
			}
			r.screenAllow(st, id, func(err error) {
				held := st.waiting
				st.waiting = nil
				if err != nil {
					return
				}
				for _, d := range held {
					deliver(d)
				}
			})
		},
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
		done(nil, h.ShowScreen(r.rt.world, r.id, id))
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
	return nil, h.PostScreen(r.rt.world, r.id, id, data)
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
