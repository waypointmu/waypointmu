// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"

	"github.com/waypointmu/waypointmu/ui/wm"
)

// The window-manager facing entries: pointer, sizes, panel focus, the clipboard and the
// arrangement of a world's panels and widgets.

func cellSize(c Ctx, size func(m *wm.WM) (wm.CellSize, bool)) (any, error) {
	m := c.WMFor(c.World())
	if m == nil {
		return nil, nil
	}
	s, ok := size(m)
	if !ok {
		return nil, nil
	}
	return map[string]any{"w": s.W, "h": s.H}, nil
}

var errNoClipboard = errors.New("the clipboard is not available in this client")

// optsWorld reads {world?} from argument i.
func optsWorld(a Args, i int, what string) (string, error) {
	if !a.Has(i) {
		return "", nil
	}
	o, ok := a[i].(map[string]any)
	if !ok {
		return "", errors.New(what + ": options {world?} expected")
	}
	w, set := o["world"]
	if !set || w == nil {
		return "", nil
	}
	s, ok := w.(string)
	if !ok {
		return "", errors.New(what + ": options {world?} expected")
	}
	return s, nil
}

func optsMap(a Args, i int) (map[string]any, bool) {
	if !a.Has(i) {
		return nil, false
	}
	o, ok := a[i].(map[string]any)
	return o, ok
}

// arrangementTarget is the world a call is for, checked as for slots and widgets.
func arrangementTarget(c Ctx, a Args, optsAt int) (string, error) {
	if c.Hosts().ArrangementPath == nil {
		return "", errors.New("arrangements are not available in this client")
	}
	named, err := optsWorld(a, optsAt, "arrangement")
	if err != nil {
		return "", err
	}
	return ResolveWorldHint(c, named, "arrangement", ": {world}")
}

func arrangementWM(c Ctx, world string) (*wm.WM, string) {
	m := c.WMFor(world)
	if m == nil {
		return nil, ""
	}
	head := ""
	if hs := m.Heads(); len(hs) > 0 {
		head = hs[0].ID
	}
	return m, head
}

func arrFront(c Ctx) string {
	if f := c.Front(); f != "" {
		return f
	}
	return "gui"
}

func init() {
	Register(
		&Entry{Path: "ui.pointer", Kind: Sync, Params: []Param{}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "none (any window of the caller)",
			Doc:     "Returns {x, y, inside} in cells for the last pointer position a head reported (wm.SetPointer(head, x, y, inside), ui/wm/pointer.go); null before any head has reported. Fractions allowed. A head reports on every move, and with inside false when the pointer leaves its surface.",
			Handler: func(c Ctx, _ Args) (any, error) {
				p := wm.Pointer()
				if p == nil {
					return nil, nil
				}
				return map[string]any{"x": p.X, "y": p.Y, "inside": p.Inside}, nil
			}},
		&Entry{Path: "ui.windowSize", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns a window's size in character cells, or null when there is no such window the caller may see or no display is attached.",
			Handler: func(c Ctx, a Args) (any, error) {
				return cellSize(c, func(m *wm.WM) (wm.CellSize, bool) { return m.WindowSize(c.UIOwner(), a.Str(0)) })
			}},
		&Entry{Path: "ui.mainSize", Kind: Sync, Params: []Param{}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns the main window's size in character cells, or null when no display is attached.",
			Handler: func(c Ctx, _ Args) (any, error) {
				return cellSize(c, func(m *wm.WM) (wm.CellSize, bool) { return m.MainSize(c.UIOwner()) })
			}},
		&Entry{Path: "ui.focus", Kind: Sync, Params: []Param{{Name: "op", Type: "string"}, {Name: "arg", Type: "string", Optional: true}}, Result: "any", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Runs a panel focus operation (the client's /winnav).",
			Handler: func(c Ctx, a Args) (any, error) {
				f := c.Hosts().Focus
				if f == nil {
					return nil, errors.New("panel focus is not available in this client")
				}
				return f(c.World(), a.Str(0), a.Str(1))
			}},
		&Entry{Path: "clipboard.set", Kind: Sync, Params: []Param{{Name: "text", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "denied to world/game packages",
			Doc:     "Writes text to the system clipboard (player scripts and extensions only; api_ui.go).",
			Handler: func(c Ctx, a Args) (any, error) {
				if c.GamePackage() {
					return nil, WrapPermission("a game's package may not write to the clipboard without your consent")
				}
				f := c.Hosts().ClipboardSet
				if f == nil {
					return nil, errNoClipboard
				}
				return true, f(c.World(), a.Str(0))
			}},
		&Entry{Path: "clipboard.get", Kind: Sync, Params: []Param{}, Result: "string", Needs: nil, Effects: false,
			PermDoc: "denied to world/game packages; the head asks the player for perm clipboard:read",
			Doc:     "Returns the system clipboard's text (player scripts and extensions only). The head's reader is Options.ClipboardRead (JS) or SetClipboardRead (Lua); nil means \"not available in this client\". Lua: returns nil and a message when refused.",
			Handler: func(c Ctx, _ Args) (any, error) {
				if c.GamePackage() {
					return nil, WrapPermission("a game's package may not read the clipboard")
				}
				f := c.Hosts().ClipboardGet
				if f == nil {
					return nil, errNoClipboard
				}
				return f(c.World())
			}},
		&Entry{Path: "ui.arrangement.get", Kind: Sync, Params: []Param{{Name: "opts", Type: "object", Optional: true}}, Result: "object", Needs: []string{"ui:arrangement"}, Effects: false,
			PermDoc: "ui:arrangement (client-level: also ui:worlds)",
			Doc:     "The world's current arrangement of panels and widgets (snap regions, placement, sizes, tabs, floating boxes, folds) for this client, as a JSON-able object; {} when never arranged. Options {world}: a world package acts on its own world only; an official client-level extension must name the world and also needs ui:worlds.",
			Handler: func(c Ctx, a Args) (any, error) {
				w, err := arrangementTarget(c, a, 0)
				if err != nil {
					return nil, err
				}
				m, head := arrangementWM(c, w)
				return wm.ReadArrangement(m, c.Hosts().ArrangementPath(w), head, arrFront(c))
			}},
		&Entry{Path: "ui.arrangement.set", Kind: Sync, Params: []Param{{Name: "a", Type: "object"}, {Name: "opts", Type: "object", Optional: true}}, Result: "any", Needs: []string{"ui:arrangement"}, Effects: true,
			PermDoc: "ui:arrangement (client-level: also ui:worlds)",
			Doc:     "Replaces the world's arrangement with an object as get returns it (up to 1 MiB): open windows and widgets move at once, and windows opened later and the next session find it. {} is the empty arrangement. Options {world, default}. Raises arrangement.changed {world}. With {default: true} it is a package's starting layout for its own world, not a replacement: only a.widgets (the widget container: root tree of splits, regions with tabs, and input) is used; it applies only where the player has not arranged the widgets themselves, the previous one comes back when the package is removed or disabled, and the player can take it later from the Layout menu. Returns true (with {default: true}, false when the player's own arrangement was kept). A region whose id starts with \"below\" is a strip under the input line, under the game text's column only.",
			Handler: func(c Ctx, a Args) (any, error) {
				w, err := arrangementTarget(c, a, 1)
				if err != nil {
					return nil, err
				}
				if len(a) < 1 {
					return nil, errors.New("arrangement: an arrangement expected")
				}
				raw, err := json.Marshal(a[0])
				if err != nil {
					return nil, err
				}
				if o, _ := optsMap(a, 1); o["default"] == true {
					set := c.Hosts().ArrangementDefault
					if set == nil {
						return nil, errors.New("arrangement: a package's starting layout is not available in this client")
					}
					if w != c.World() {
						return nil, WrapPermission("a starting layout is for the script's own world")
					}
					return set(w, string(c.UIOwner()), raw)
				}
				m, head := arrangementWM(c, w)
				if err := wm.SetArrangement(m, c.Hosts().ArrangementPath(w), w, head, arrFront(c), raw, c.Now()); err != nil {
					return nil, err
				}
				c.ArrangementChanged(w)
				return true, nil
			}},
		&Entry{Path: "ui.arrangement.legacy", ClientOnly: true, Kind: Sync, Params: []Param{{Name: "opts", Type: "object", Optional: true}}, Result: "object", Needs: []string{"ui:arrangement"}, Effects: false,
			PermDoc: "ui:arrangement and ui:worlds",
			Doc:     "Arrangements that builds before API 41 left under other names in the world's file, as {name: {front: arrangement}}. Read-only, for a one-time import. Official client-level extensions only. Options {world}.",
			Handler: func(c Ctx, a Args) (any, error) {
				if !c.ClientLevel() || !c.Official() {
					return nil, WrapPermission("only the client's own extensions import old files")
				}
				w, err := arrangementTarget(c, a, 0)
				if err != nil {
					return nil, err
				}
				f, err := wm.ReadLayouts(c.Hosts().ArrangementPath(w))
				if err != nil {
					return nil, err
				}
				delete(f.Profiles, wm.DefaultProfile)
				return f.Profiles, nil
			}},
		&Entry{Path: "ui.arrangement.capabilities", Kind: Sync, Params: []Param{}, Result: "object", Needs: []string{"ui:arrangement"}, Effects: false,
			PermDoc: "ui:arrangement",
			Doc:     "What this front end can do with an arrangement: {inputBarModes}, the input bar modes it supports.",
			Handler: func(c Ctx, _ Args) (any, error) {
				return map[string]any{"inputBarModes": wm.CapsOf(arrFront(c)).InputBarModes}, nil
			}},
	)
}
