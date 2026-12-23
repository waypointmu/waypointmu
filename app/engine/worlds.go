// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// worlds.go: what the client's own extensions see of the player's worlds (waypointmu lang/js
// api_worlds.go, wpmu.worlds): the saved worlds with the per-world values they keep, the fields
// they contribute to the world dialog, and the world.opened / world.connected events they hear.

import (
	"errors"
	"sort"

	"github.com/waypointmu/gtfparser"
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

// SetWorldRecords tells the engine where the saved worlds are.
func (e *Engine) SetWorldRecords(r WorldRecords) { _ = e.Do(func() { e.worldRecs = r }) }

// jsWorlds is js.Options.Worlds.
type jsWorlds struct{ e *Engine }

func (j jsWorlds) Worlds() []js.WorldRef {
	var out []js.WorldRef
	if j.e.worldRecs != nil {
		out = j.e.worldRecs.WorldRefs()
	}
	for i := range out {
		if s := j.e.sessions[out[i].Name]; s != nil && s.state == gtfparser.SockConnected {
			out[i].Connected = true
		}
		if gt, ok := j.e.GameType(out[i].Name); ok {
			out[i].GameType = gt.Type
		}
	}
	return append(out, j.e.attachedWorldRefs()...)
}

// attachedWorldRefs lists the worlds a relay holds that this client shows, as wpmu.worlds knows them:
// Name is the tab ("@<relay>/<session>", new with every reconnect), ID the canonical key
// ("host:port @relay", mpkg.RelayWorld), Group "@<relay>", Host and Port from the key. An extension
// that keeps something per world keeps it under ID, so it survives a reconnect.
func (e *Engine) attachedWorldRefs() []js.WorldRef {
	keys := make([]string, 0, len(e.att.worlds))
	for k := range e.att.worlds {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []js.WorldRef
	for _, k := range keys {
		aw := e.att.worlds[k]
		host, port, relay, ok := mpkg.ParseRelayWorld(aw.key)
		if !ok || aw.window == "" {
			continue
		}
		out = append(out, js.WorldRef{Name: aw.window, ID: aw.key, Group: "@" + relay, Connected: aw.open, Host: host, Port: port})
	}
	return out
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
	e.chrome = i
	e.chromeMu.Unlock()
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
