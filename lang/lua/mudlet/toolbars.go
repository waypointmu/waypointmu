// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"math"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
)

// Button toolbars made from Lua and the button functions, as Mudlet 5.1.2's ActionUnit and
// TLuaInterpreterMudletObjects.cpp answer them. Buttons and toolbars are items of the world's
// item tree (pkg/itemtree, kind "button"), the same the player's and packages' buttons are,
// shown as docked toolbars (packages.go, syncToolbars); a toolbar Lua makes belongs to the
// script or package that made it.

// floatingLocation is TAction::mLocation's floating toolbar, which showToolBar and hideToolBar
// leave alone.
const floatingLocation = 4

// findAction is ActionUnit::findAction: the button or toolbar of that name with the lowest id.
func (m *Layer) findAction(name string) *pitem {
	var hit *pitem
	walkAll(m.items.buttons, func(p *pitem) {
		if !p.removed && p.it.Name == name && (hit == nil || p.id < hit.id) {
			hit = p
		}
	})
	return hit
}

// easyButtonBar is ActionUnit::findEasyButtonBarAction: a toolbar in the profile's window by
// name (a package's toolbars are its folder's children).
func (m *Layer) easyButtonBar(name string) *pitem {
	for _, r := range m.items.buttons {
		if r.removed || r.it.Location == floatingLocation {
			continue
		}
		if r.it.PackageName != "" {
			for _, c := range r.children {
				if !c.removed && c.it.Location != floatingLocation && c.it.Name == name {
					return c
				}
			}
			continue
		}
		if r.it.Name == name {
			return r
		}
	}
	return nil
}

// floatingBarNamed is ActionUnit::namesAFloatingToolBar.
func (m *Layer) floatingBarNamed(name string) bool {
	for _, r := range m.items.buttons {
		if r.removed {
			continue
		}
		if r.it.Location == floatingLocation && r.it.Name == name {
			return true
		}
		if r.it.PackageName == "" {
			continue
		}
		for _, c := range r.children {
			if !c.removed && c.it.Location == floatingLocation && c.it.Name == name {
				return true
			}
		}
	}
	return false
}

// setToolBarActive is ActionUnit::setToolBarActive (showToolBar, hideToolBar).
func (m *Layer) setToolBarActive(name string, on bool) (bool, string) {
	found := false
	set := func(p *pitem) {
		p.it.Active = on
		m.touched(p)
		found = true
	}
	if p := m.easyButtonBar(name); p != nil {
		set(p)
	} else {
		// a package's name covers every toolbar that came in it
		for _, r := range m.items.buttons {
			if r.removed || r.it.Location == floatingLocation || r.it.PackageName == "" || r.it.Name != name {
				continue
			}
			for _, c := range r.children {
				if !c.removed && c.it.Location != floatingLocation {
					set(c)
				}
			}
		}
	}
	if found {
		m.ws.toolbars[name] = on
		m.markDirty()
		return true, ""
	}
	if m.floatingBarNamed(name) {
		return false, fmt.Sprintf("toolbar '%s' is set to float, which showToolBar() and hideToolBar() do not move", name)
	}
	return false, fmt.Sprintf("toolbar '%s' not found", name)
}

// pushButtonArg is getTActionFromIdOrName: a push-down button by id or name.
func (m *Layer) pushButtonArg(L *glua.LState, fn string, n int) (*pitem, int) {
	switch v := L.Get(n).(type) {
	case glua.LNumber:
		id := int(math.Round(float64(v)))
		if id < 0 {
			return nil, warn(L, false, "item ID (%d) invalid, it must be equal or greater than zero", id)
		}
		p := m.permItem(itemtree.KindAction, id)
		if p == nil || p.removed {
			return nil, warn(L, false, "no button item with ID %d found", id)
		}
		if !p.it.Push {
			return nil, warn(L, false, "item ID with %d is not a push-down button", id)
		}
		return p, 0
	case glua.LString:
		name := string(v)
		if name == "" {
			return nil, warn(L, false, "item name must not be an empty string")
		}
		p := m.findAction(name)
		if p == nil {
			return nil, warn(L, false, "no button item with name '%s' found", name)
		}
		if !p.it.Push {
			return nil, warn(L, false, "item with name '%s' is not a push-down button", name)
		}
		return p, 0
	}
	argError(L, "%s: bad argument #%d type (ID as number or name as string expected, got %s!)", fn, n, L.Get(n).Type().String())
	return nil, 0
}

func (m *Layer) installToolbars() {
	// tempButtonToolbar(name, location, orientation): a toolbar (a button folder) at the top of
	// the tree; location 0 top, 1 left, 2 right, 3 floating
	m.fn("tempButtonToolbar", func(L *glua.LState) int {
		const fn = "tempButtonToolbar"
		name := stringArg(L, fn, 1, "name", false)
		loc := intArg(L, fn, 2, "location")
		orient := intArg(L, fn, 3, "orientation")
		if loc > 0 && loc < math.MaxInt32 {
			loc++
		}
		if m.findAction(name) != nil {
			return warn(L, false, "a button or toolbar named '%s' already exists", name)
		}
		p, msg := m.newItem(itemtree.KindAction, "", &itemtree.Item{Name: name, Folder: true, Active: true,
			Location: loc, Orientation: orient})
		if p == nil {
			return warn(L, false, "%s", msg)
		}
		m.markDirty()
		L.Push(glua.LNumber(p.id))
		return 1
	})
	// tempButton(toolbar, name, orientation): a button on a toolbar or menu
	m.fn("tempButton", func(L *glua.LState) int {
		const fn = "tempButton"
		bar := stringArg(L, fn, 1, "toolbar name", false)
		name := stringArg(L, fn, 2, "button text", false)
		orient := intArg(L, fn, 3, "orientation")
		pp := m.findAction(bar)
		if pp == nil {
			return warn(L, false, "toolbar '%s' not found", bar)
		}
		if !pp.it.Folder {
			return warn(L, false, "'%s' is a button, not a toolbar or menu", bar)
		}
		if m.findAction(name) != nil {
			return warn(L, false, "a button or toolbar named '%s' already exists", name)
		}
		it := &itemtree.Item{Kind: itemtree.KindAction, Name: name, Active: true, Location: pp.it.Location,
			Orientation: orient, Owner: m.creator()}
		p := m.addItem(pp, it, nil)
		m.markDirty()
		L.Push(glua.LNumber(p.id))
		return 1
	})
	m.fn("getButtonState", func(L *glua.LState) int {
		if L.GetTop() == 0 {
			// TConsoleModel::mButtonState: 2 while the push-down button whose script runs is
			// down, else 1 (only a click writes it)
			L.Push(glua.LNumber(m.ws.buttonState + 1))
			return 1
		}
		p, n := m.pushButtonArg(L, "getButtonState", 1)
		if p == nil {
			return n
		}
		L.Push(glua.LBool(p.push))
		return 1
	})
	m.fn("setButtonState", func(L *glua.LState) int {
		p, n := m.pushButtonArg(L, "setButtonState", 1)
		if p == nil {
			return n
		}
		on := boolArg(L, "setButtonState", 2, "checked")
		if p.push == on {
			L.Push(glua.LFalse)
			return 1
		}
		p.push = on
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("setButtonStyleSheet", func(L *glua.LState) int {
		const fn = "setButtonStyleSheet"
		name := stringArg(L, fn, 1, "name", false)
		css := stringArg(L, fn, 2, "css", false)
		found := false
		walkAll(m.items.buttons, func(p *pitem) {
			if !p.removed && p.it.Name == name {
				p.it.CSS = css
				m.touched(p)
				found = true
			}
		})
		if !found {
			return warn(L, false, "no button named '%s' found", name)
		}
		m.markDirty()
		return pushTrue(L)
	})
	toolbar := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := winName(L, fn, 1)
			if ok, msg := m.setToolBarActive(name, on); !ok {
				return warn(L, false, "%s", msg)
			}
			return pushTrue(L)
		})
	}
	toolbar("showToolBar", true)
	toolbar("hideToolBar", false)
}
