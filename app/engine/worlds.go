// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// worlds.go: what the client's own extensions see of the player's worlds (waypointmu lang/js
// api_worlds.go, wpmu.worlds): the saved worlds with the per-world values they keep, the fields
// they contribute to the world dialog, and the world.opened / world.connected events they hear.

import (
	"errors"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/lang/js"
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
		e.emitEvent("", "menu-sections", "menu-sections", e.sc.rs.MenuSections())
	}
}

// MenuSections are the sections client-level extensions put in the brand menu.
func (e *Engine) MenuSections() []js.MenuSection {
	out := []js.MenuSection{}
	_ = e.Do(func() {
		if e.sc != nil && e.sc.rs != nil {
			out = e.sc.rs.MenuSections()
		}
	})
	return out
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
