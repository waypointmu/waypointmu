// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// worlds.go: what the client's own extensions see of the player's worlds (waypointmu lang/js
// api_worlds.go, wpmu.worlds): the saved worlds with the per-world values they keep, the fields
// they contribute to the world dialog, and the world.opened / world.connected events they hear.

import (
	"errors"
	"sort"

	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

var errNoWorldRecords = errors.New("the saved worlds are not available")

// WorldRecords is the app's saved worlds as the engine needs them. Names are the engine's own
// world names (config.TFWorldName). The methods are called on the engine loop and must not call
// into it.
type WorldRecords interface {
	// WorldRefs lists the saved worlds (Connected is the engine's to fill).
	WorldRefs() []js.WorldRef
	// WorldExt is the value of an extension key ("<package>.<field>") of a saved world.
	WorldExt(world, key string) (any, error)
	// SetWorldExt stores (nil removes) it with the world record.
	SetWorldExt(world, key string, value any) error
}

// worldGameTypes is what WorldRecords may also implement: the game type the player saved for the
// world at an address ("" none), for a connection a relay holds that did not tell one.
type worldGameTypes interface {
	WorldGameType(host string, port int) string
}

// SetWorldRecords tells the engine where the saved worlds are.
func (e *Engine) SetWorldRecords(r WorldRecords) { _ = e.Do(func() { e.worldRecs = r }) }

// jsWorlds is js.Options.Worlds.
type jsWorlds struct{ e *Engine }

func (j jsWorlds) Worlds() []js.WorldRef {
	e := j.e
	views := e.worlds()
	var recs []js.WorldRef
	if e.worldRecs != nil {
		recs = e.worldRecs.WorldRefs()
	}
	held := map[string]bool{} // saved worlds a relay holds: the attached entry is theirs
	direct := map[string]WorldView{}
	for _, v := range views {
		if v.att != nil {
			held[v.WorldID] = true
		} else if _, ok := direct[v.WorldID]; !ok {
			direct[v.WorldID] = v
		}
	}
	var out []js.WorldRef
	for _, r := range recs {
		v, open := direct[r.ID]
		if !open && held[r.ID] {
			continue
		}
		r.Label, r.Kind = r.Name, "direct"
		if open {
			r.Connected, r.Transport = v.Connected, v.Transport
			r.GameType = v.GameType
		}
		out = append(out, r)
	}
	for _, v := range views { // quick connects and the worlds a relay holds
		if v.direct != nil && direct[v.WorldID].direct == v.direct && hasRec(recs, v.WorldID) {
			continue // its saved row above
		}
		out = append(out, v.ref())
	}
	return out
}

func hasRec(recs []js.WorldRef, id string) bool {
	for _, r := range recs {
		if r.ID == id {
			return true
		}
	}
	return false
}

// ref is the view as wpmu.worlds lists it: ID the canonical id, Name the world's own name, Label
// "Relay/Name", Transport the session id or tab (kept so a consumer that compared the old name,
// the tab, finds it), Group "@relay".
func (v WorldView) ref() js.WorldRef {
	r := js.WorldRef{Name: v.Name, ID: v.WorldID, Label: v.Label, Relay: v.Relay, Transport: v.Transport, Kind: v.Kind,
		Connected: v.Connected, Host: v.Host, Port: v.Port, Game: v.Game, GameType: v.GameType}
	if v.Relay != "" {
		r.Group = "@" + v.Relay
	}
	return r
}

func (j jsWorlds) WorldField(world, key string) (any, error) {
	if j.e.worldRecs == nil {
		return nil, errNoWorldRecords
	}
	return j.e.worldRecs.WorldExt(world, key)
}

func (j jsWorlds) SetWorldField(world, key string, v any) error {
	if j.e.worldRecs == nil {
		return errNoWorldRecords
	}
	return j.e.worldRecs.SetWorldExt(world, key, v)
}

// WorldFields lists the fields the loaded extensions contribute to the world dialog, options
// resolved now.
func (e *Engine) WorldFields() []js.WorldField { return e.WorldFieldsFor("") }

// WorldFieldsFor is WorldFields for the world the dialog is editing, which an options function gets.
func (e *Engine) WorldFieldsFor(world string) []js.WorldField {
	out := []js.WorldField{}
	_ = e.Do(func() {
		if e.sc != nil && e.sc.rs != nil {
			out = append(out, e.sc.rs.WorldFieldsFor(world)...)
		}
	})
	return out
}

// worldFieldsChanged tells a window to ask for the worlds' extension fields again.
func (e *Engine) worldFieldsChanged() { e.emitOnce("", "world-fields", map[string]any{}) }

// worldEvent raises world.opened or world.connected for the extensions (session "" is the client's).
func (e *Engine) worldEvent(name, world string) {
	if e.sc != nil && e.sc.bus != nil {
		e.sc.bus.Raise("", name, map[string]any{"name": world})
	}
}

// worldIsOpen is js.Options.WorldOpen.
func (e *Engine) worldIsOpen(world string) bool { return e.sessions[world] != nil }

// menuSectionsChanged sends the window the brand-menu sections extensions own (wpmu.ui.menu.section);
// it runs on the loop.
func (e *Engine) menuSectionsChanged() {
	if e.sc != nil && e.sc.rs != nil {
		all := append(e.sc.rs.MenuSections(), e.manifestLauncher()...)
		sort.SliceStable(all, func(i, j int) bool { return all[i].Order < all[j].Order })
		e.emitEvent("", "menu-sections", "menu-sections", all)
	}
}

// MenuSections are the sections client-level extensions put in the brand menu.
func (e *Engine) MenuSections() []js.MenuSection {
	out := []js.MenuSection{}
	_ = e.Do(func() {
		if e.sc != nil && e.sc.rs != nil {
			out = e.sc.rs.MenuSections()
		}
		out = append(out, e.manifestLauncher()...)
		sort.SliceStable(out, func(i, j int) bool { return out[i].Order < out[j].Order })
	})
	return out
}

// manifestLauncher turns the launcher items enabled packages declare in their manifests
// (mpkg.ReadLauncher) into one section per package (id "manifest"). On the loop.
func (e *Engine) manifestLauncher() []js.MenuSection {
	var out []js.MenuSection
	for _, v := range e.extensionViews("") {
		if !v.Enabled || v.Refused != "" || v.Dir == "" {
			continue
		}
		decls := mpkg.ReadLauncher(v.Dir)
		if len(decls) == 0 {
			continue
		}
		s := js.MenuSection{Package: v.ID, ID: "manifest", Title: v.ID, Order: 100, Items: []js.MenuSectionItem{}, Footer: []js.MenuSectionItem{}}
		if m, ok := readExtManifest(v.Dir); ok && m.Title != "" {
			s.Title = m.Title
		}
		for _, d := range decls {
			if d.Order != nil && len(s.Items) == 0 {
				s.Order = *d.Order
			}
			if d.Group != "" && s.Group == "" {
				s.Group = d.Group
			}
			s.Items = append(s.Items, js.MenuSectionItem{ID: d.ID, Label: d.Label, Icon: d.Icon, Command: d.Command})
		}
		out = append(out, s)
	}
	return out
}

// menuCommandsChanged sends the window the command sets extensions own (wpmu.ui.commands).
func (e *Engine) menuCommandsChanged() {
	if e.sc != nil && e.sc.rs != nil {
		e.emitEvent("", "chrome-commands", "chrome-commands", e.sc.rs.ChromeCommands())
	}
}

// ChromeCommands are the command sets client-level extensions registered.
func (e *Engine) ChromeCommands() []js.ChromeCommandSet {
	out := []js.ChromeCommandSet{}
	_ = e.Do(func() {
		if e.sc != nil && e.sc.rs != nil {
			out = e.sc.rs.ChromeCommands()
		}
	})
	return out
}

// RunChromeCommand runs a contributed command, as the player's click.
func (e *Engine) RunChromeCommand(pkg, set, item string) error {
	err := errors.New("no such command")
	_ = e.Do(func() {
		if e.sc != nil && e.sc.rs != nil {
			front := ""
			if e.fg != nil {
				front = e.fg.id()
			}
			err = e.sc.rs.RunChromeCommand(pkg, set, item, front)
		}
	})
	return err
}

// SetChromeInfo is the window telling the engine how its chrome looks (platform, title bar, menu
// style, width class); wpmu.ui.chrome.info answers with it.
func (e *Engine) SetChromeInfo(i js.ChromeInfo) {
	e.chromeMu.Lock()
	was := e.chrome
	e.chrome = i
	e.chromeMu.Unlock()
	if was == i || !e.running.Load() {
		return
	}
	e.post(func() {
		if e.sc == nil || e.sc.rs == nil {
			return
		}
		ids := make([]string, 0, len(e.sessions))
		for id := range e.sessions {
			ids = append(ids, id)
		}
		e.sc.rs.ChromeChanged(i, ids)
	})
}

func (e *Engine) chromeInfo() js.ChromeInfo {
	e.chromeMu.Lock()
	defer e.chromeMu.Unlock()
	return e.chrome
}

// RunMenuSection runs an entry of a contributed section, as the player's click.
func (e *Engine) RunMenuSection(pkg, section, item string) error {
	err := errors.New("no such menu item")
	_ = e.Do(func() {
		if e.sc != nil && e.sc.rs != nil {
			front := ""
			if e.fg != nil {
				front = e.fg.id()
			}
			err = e.sc.rs.RunMenuSectionIn(pkg, section, item, front)
		}
	})
	return err
}
