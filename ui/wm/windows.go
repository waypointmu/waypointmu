// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Window elements (window, adjustable, dialog): docking, floating, tab groups, minimising, an
// adjustable's lock styles and its own right-click menu (16 4.1, 4.5; 19 4.5). What the owner
// sets is its proposal; what the user does at a head (drags, window mode) is the head's profile
// and wins (19 5.1). The element hears both: "move" and "resize" when its window's place changes
// for the user, "close" when the user closes it.

func init() {
	windowHooks["adjustable"] = func(e *Elements, el *Element, spec *WindowSpec) {
		locked, _ := el.Props["locked"].(bool)
		movable, resizable := e.value(el, "movable") != false, e.value(el, "resizable") != false
		if locked {
			movable, resizable = false, false
			switch e.value(el, "lockStyle") {
			case "border":
				spec.Chrome = "border"
			case "light":
				spec.Chrome = "title"
			default: // standard, full
				spec.Chrome = "none"
			}
		}
		spec.Movable, spec.Resizable = ptrTo(movable), ptrTo(resizable)
	}
	windowHooks["window"] = func(e *Elements, el *Element, spec *WindowSpec) {
		if title, _ := el.Props["title"].(string); title == "" {
			spec.Title = el.Name // Mudlet titles a user window with its name
		}
	}
}

// AdjustableMenu is the menu an unlocked or locked adjustable offers on its title or (locked,
// but not in the full style) anywhere: lock or unlock, minimise or restore, attach to a border
// or float, the lock style. Its ids are the Window operations they run.
func (e *Elements) AdjustableMenu(el *Element) []ui.Value {
	if el.Kind != "adjustable" {
		return nil
	}
	locked, _ := el.Props["locked"].(bool)
	if locked && e.value(el, "lockStyle") == "full" {
		return nil
	}
	item := func(label, id string) ui.Value { return map[string]ui.Value{"label": label, "id": "win:" + id} }
	var items []ui.Value
	if locked {
		items = append(items, item("Unlock", "unlock"))
	} else {
		items = append(items, item("Lock", "lock"))
	}
	if mini, _ := el.Props["minimised"].(bool); mini {
		items = append(items, item("Restore", "restore"))
	} else {
		items = append(items, item("Minimise", "minimise"))
	}
	var attach []ui.Value
	for _, edge := range []string{"left", "right", "top", "bottom"} {
		attach = append(attach, item(strings.ToUpper(edge[:1])+edge[1:], "dock:"+edge))
	}
	attach = append(attach, item("Float", "float"))
	items = append(items, map[string]ui.Value{"label": "Attach to", "id": "win:attach", "items": attach})
	var styles []ui.Value
	cur := e.value(el, "lockStyle")
	for _, st := range []string{"standard", "border", "full", "light"} {
		styles = append(styles, map[string]ui.Value{"label": strings.ToUpper(st[:1]) + st[1:], "id": "win:lockStyle:" + st, "checked": cur == st})
	}
	items = append(items, map[string]ui.Value{"label": "Lock style", "id": "win:styles", "items": styles})
	return items
}

// Window applies a window operation to a window element, as its owner's proposal: dock (arg the
// edge; an adjustable "attaches"), float (arg optional {x, y}), tab (arg another window element:
// join its tab group), untab, minimise, restore, lock, unlock, lockStyle (arg the style), raise,
// lower, close (hides it; the user's close does the same).
func (e *Elements) Window(owner ui.Owner, name, op string, arg ui.Value) error {
	el, err := e.native(owner, name)
	if err != nil {
		return err
	}
	if !el.spec.Window {
		return fmt.Errorf("wm: %s is a %s, not a window", name, el.Kind)
	}
	return e.windowOp(el, op, arg, owner)
}

func (e *Elements) windowOp(el *Element, op string, arg ui.Value, by ui.Owner) error {
	set := func(props map[string]ui.Value, event string, value ui.Value) error {
		checked := map[string]ui.Value{}
		for k, v := range props {
			nv, err := el.spec.check(k, v)
			if err != nil {
				return err
			}
			checked[k] = nv
		}
		e.apply(el, checked, by)
		if event != "" {
			e.emit(ElementEvent{Name: event, Element: el.Name, Kind: el.Kind, Value: value, By: by})
		}
		return nil
	}
	adjustable := el.Kind == "adjustable"
	ev := func(name string) string {
		if adjustable {
			return name
		}
		return ""
	}
	switch op {
	case "dock":
		edge, _ := arg.(string)
		return set(map[string]ui.Value{"surface": "dock", "dock": edge}, ev("attach"), edge)
	case "float":
		props := map[string]ui.Value{"surface": "float"}
		if m, ok := arg.(map[string]ui.Value); ok {
			for _, k := range []string{"x", "y", "width", "height"} {
				if v, ok := m[k]; ok {
					props[k] = v
				}
			}
		}
		was := e.value(el, "surface")
		event := ""
		if was == "dock" || was == "tab" {
			event = ev("detach")
		}
		return set(props, event, nil)
	case "tab":
		other, _ := arg.(string)
		o, err := e.el(el.Owner, other)
		if err != nil {
			return err
		}
		if !o.spec.Window {
			return fmt.Errorf("wm: %s is not a window", other)
		}
		g, _ := o.Props["tabGroup"].(string)
		if g == "" {
			g = "el:" + o.Name
			e.apply(o, map[string]ui.Value{"tabGroup": g}, by)
		}
		props := map[string]ui.Value{"tabGroup": g, "surface": e.value(o, "surface")}
		if d := e.value(o, "dock"); d != nil {
			props["dock"] = d
		}
		return set(props, "", nil)
	case "untab":
		return set(map[string]ui.Value{"tabGroup": nil}, "", nil)
	case "minimise", "restore":
		return set(map[string]ui.Value{"minimised": op == "minimise"}, ev(op), nil)
	case "lock", "unlock":
		if !adjustable {
			return fmt.Errorf("wm: only an adjustable locks")
		}
		return set(map[string]ui.Value{"locked": op == "lock"}, op, nil)
	case "lockStyle":
		if !adjustable {
			return fmt.Errorf("wm: only an adjustable has lock styles")
		}
		return set(map[string]ui.Value{"lockStyle": arg}, "", nil)
	case "raise":
		return e.restack(by, el.Name, true)
	case "lower":
		return e.restack(by, el.Name, false)
	case "close":
		return set(map[string]ui.Value{"hidden": true}, "close", nil)
	}
	return fmt.Errorf("wm: unknown window operation %q", op)
}

// windowMenuPick runs an adjustable's own menu item ("win:<op>[:<arg>]"), as the user.
func (e *Elements) windowMenuPick(el *Element, id string) {
	op, arg, _ := strings.Cut(strings.TrimPrefix(id, "win:"), ":")
	var a ui.Value
	if arg != "" {
		a = arg
	}
	_ = e.windowOp(el, op, a, "")
}

// wmEvent follows the WM: a window element's window closed by someone else than the model
// (the user) hides the element; a user's move or resize of it is told to the element.
func (e *Elements) wmEvent(ev Event) {
	name, ok := strings.CutPrefix(ev.Window, "el:")
	if !ok {
		return
	}
	el := e.els[name]
	if el == nil {
		return
	}
	switch {
	case ev.Kind == "window" && ev.Detail == "close" && !e.rs.own:
		delete(e.rs.trees, ev.Window) // shown again, it is opened again
		if b, _ := el.Props["hidden"].(bool); !b {
			el.Props["hidden"] = true
			e.emit(ElementEvent{Name: "change", Element: name, Kind: el.Kind, Props: []string{"hidden"}, Head: ev.Head})
		}
		e.emit(ElementEvent{Name: "close", Element: name, Kind: el.Kind, Head: ev.Head})
	case ev.Kind == "panel" && ev.ByUser && (ev.Detail == "move" || ev.Detail == "resize"):
		var g ui.Value
		if h, err := e.w.pickHead(ev.Head); err == nil {
			gg := e.geometry(el, h)
			g = map[string]ui.Value{"x": gg.X, "y": gg.Y, "width": gg.W, "height": gg.H}
		}
		e.emit(ElementEvent{Name: ev.Detail, Element: name, Kind: el.Kind, Value: g, Head: ev.Head})
	}
}
