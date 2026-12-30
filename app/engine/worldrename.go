// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// worldrename.go: a world renamed while it is open (/renameworld, the World manager, the tab's
// Rename...). The TF record is renamed by the interpreter, which notifies "renameworld"; everything
// the engine keeps by the world's name (a session's id is its TF name) follows here, on the loop,
// in one piece of work, and the window is told to move the tab with "session-renamed" before the
// session is published under its new id. The connection stays open.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/tfe"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// WorldEvent implements tf.Sessions: a world record changed. A rename moves the world's state.
func (e *Engine) WorldEvent(ev tfe.Event) {
	if ev.Kind == "renameworld" && len(ev.Args) >= 2 {
		e.worldRenamed(ev.Args[0], ev.Args[1])
	}
}

// RenameWorld's answers, for the window.
var (
	ErrRenameExists  = errors.New("a world with that name exists already")
	ErrRenameInvalid = errors.New("that is not a world name (no spaces; not DEFAULT; not starting with \"(\")")
)

// RenameWorld renames world old to newName, also while it is connected: the session keeps its
// connection and everything kept by the world's name follows (worldRenamed). A world the
// interpreter does not know (a saved world never opened) has only its data moved. Errors:
// ErrRenameExists, ErrRenameInvalid.
func (e *Engine) RenameWorld(old, newName string) error {
	var err error
	derr := e.Do(func() {
		if old == newName {
			return
		}
		if _, ok := e.in.World(old); !ok {
			if _, taken := e.in.World(newName); taken {
				err = ErrRenameExists
				return
			}
			e.worldRenamed(old, newName)
			return
		}
		_, rerr := e.in.RenameWorld(old, newName)
		switch {
		case errors.Is(rerr, tfe.ErrWorldExists):
			err = ErrRenameExists
		case errors.Is(rerr, tfe.ErrWorldInvalid):
			err = ErrRenameInvalid
		default:
			err = rerr
		}
	})
	if derr != nil {
		return derr
	}
	return err
}

// wmName is a window manager's world, renamed with it.
type wmName struct{ s string }

// liveLayouts is a window manager's saved element layouts at its world's folder now.
type liveLayouts struct {
	e    *Engine
	name *wmName
}

func (l liveLayouts) LoadLayout(owner ui.Owner, name string) ([]byte, bool, error) {
	return l.e.layoutStore(l.name.s).LoadLayout(owner, name)
}

func (l liveLayouts) SaveLayout(owner ui.Owner, name string, data []byte) error {
	return l.e.layoutStore(l.name.s).SaveLayout(owner, name, data)
}

// worldRenamed moves everything keyed by world old to newName. On the loop.
func (e *Engine) worldRenamed(old, newName string) {
	if old == "" || newName == "" || old == newName {
		return
	}
	e.renameKept(old, newName)
	var errs []error
	note := func(what string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
	}

	// what was held of its replays was under the old name; it is written again under the new one
	e.forgetHistory(old)
	if e.o.ResumeDir != "" {
		_ = os.Remove(e.keptFile(old))
	}

	s := e.sessions[old]
	if s != nil {
		delete(e.sessions, old)
		s.world.Name = newName
		e.sessions[newName] = s
	}
	if e.xworld == old {
		e.xworld = newName
	}
	moveKey(e.pending, old, newName)
	moveKey(e.devHTTP, old, newName)
	moveKey(e.inputs, old, newName)
	moveKey(e.items, old, newName)
	moveKey(e.mud.offered, old, newName)
	moveKey(e.mud.worldModes, old, newName)
	moveKey(e.mud.keysSent, old, newName)

	note("GMCP+ screens", e.gplusRename(old, newName))
	if e.gm != nil {
		e.gm.Rename(old, newName)
	}
	if e.dt != nil {
		e.dt.Rename(old, newName)
	}
	note("TLS pin", e.pins().Rename(old, newName))
	set := scriptSettings{e}
	set.book().Renamed(old, newName)
	set.save()
	if e.menu.reg != nil {
		e.menu.reg.RenameWorld(old, newName)
	}

	// scripts: the trigger dispatch, Lua, JS, widget trees and window managers
	mudletMode := false
	if sc := e.sc; sc != nil {
		sc.reg.RenameWorld(old, newName)
		moveKey(sc.off, old, newName)
		if h := e.mud.homes[old]; h != nil {
			// a Mudlet layer has its world's folders and names in many places: it starts again
			// under the new name (as on a profile switch) once its folders moved
			mudletMode = true
			if sc.lua != nil {
				sc.lua.Close(old)
			}
			_ = h.Close()
			delete(e.mud.homes, old)
		} else if sc.lua != nil && !sc.lua.Rename(old, newName) {
			note("Lua", errors.New(newName+" has a Lua state of its own"))
		}
		if sc.rs != nil && !sc.rs.RenameWorld(old, newName) {
			note("JavaScript", errors.New(newName+" has a JavaScript runtime of its own"))
		}
		note("JavaScript storage", sc.stores.RenameWorld(old, newName))
		if sc.trees != nil {
			sc.trees.RenameSession(old, newName)
		}
		if m := sc.wms[old]; m != nil {
			delete(sc.wms, old)
			m.RenameSession(newName)
			sc.wms[newName] = m
		}
		if n := sc.wmNames[old]; n != nil {
			delete(sc.wmNames, old)
			n.s = newName
			sc.wmNames[newName] = n
		}
		moveKey(sc.console, old, newName)
		moveKey(sc.pending, old, newName)
		moveKey(sc.files, old, newName)
		moveKey(sc.noted, old, newName)
		if sc.pm != nil {
			sc.pm.RenameWorld(old, newName)
			e.saveGrants()
		}
	}

	// on disk: packages (folders, data, settings, grants, activations, hints), the scripts'
	// databases, saved element layouts, the panel layouts file
	note("packages", e.pkgManager().RenameWorld(old, newName))
	note("script databases", renameDir(filepath.Join(e.data, "db", mpkg.SafeWorld(old)), filepath.Join(e.data, "db", mpkg.SafeWorld(newName))))
	note("saved element layouts", renameDir(filepath.Join(e.data, "ui-layouts", mpkg.SafeWorld(old)), filepath.Join(e.data, "ui-layouts", mpkg.SafeWorld(newName))))
	note("panel layouts", wm.RenameLayouts(e.data, old, newName))
	if e.led != nil {
		if v, ok := e.led.Get(ledger.GUI, "worlds", old); ok {
			_ = e.led.Set(ledger.GUI, []string{"worlds", newName}, v)
			_ = e.led.Set(ledger.GUI, []string{"worlds", old}, nil)
		}
	}

	if s != nil {
		// the window moves the tab (buffer, layouts, status) before it hears of the new id
		e.emitOnce(old, "session-renamed", map[string]any{"from": old, "to": newName})
		if e.fg == s {
			e.emitEvent("", "foreground", "foreground", map[string]any{"session": newName})
		}
	}
	if mudletMode && s != nil && !s.dead() {
		e.luaRuntime(newName)
		e.worldNote(newName, "% "+newName+" runs Mudlet mode: its Lua started again under the new name.")
	}
	if s != nil {
		e.publish(s)
	}
	e.emitEvent("", "worlds", "worlds", map[string]any{"reason": "rename", "from": old, "to": newName})
	for _, err := range errs {
		e.worldNote(newName, "% Renaming "+old+" to "+newName+": "+err.Error())
	}
	e.statusDirty = true
}

// moveKey moves m[old] to m[nw] when it is there.
func moveKey[V any](m map[string]V, old, nw string) {
	if v, ok := m[old]; ok {
		delete(m, old)
		m[nw] = v
	}
}

// renameDir renames a folder; a missing one is nothing to move, and one in the way (a deleted
// world's) is kept aside as <dir>.replaced-<n>.
func renameDir(from, to string) error {
	if from == to {
		return nil
	}
	if _, err := os.Stat(from); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if _, err := os.Stat(to); err == nil {
		for n := 1; ; n++ {
			aside := fmt.Sprintf("%s.replaced-%d", to, n)
			if _, err := os.Stat(aside); os.IsNotExist(err) {
				if err := os.Rename(to, aside); err != nil {
					return err
				}
				break
			}
		}
	}
	return os.Rename(from, to)
}

// SetWorldType gives a world the interpreter knows its TF type (the World manager's Type), so
// tf-lib's login and prompt hooks follow it from the next connection; the rest of the record stays.
func (e *Engine) SetWorldType(world, typ string) {
	_ = e.Do(func() {
		if w, ok := e.in.World(world); ok && w.Type != typ {
			w.Type = typ
			_, _ = e.in.PutWorld(w)
		}
	})
}
