// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"strings"
)

// wpmu.widgets: the player's widgets as a script sees them (needs ui:widgets).
//
//	widgets.list(opts?)            [{id, name, package, builtIn, installed, on, onAll, rules}]
//	widgets.set(world, id, on)     switch a widget on or off in a world
//	widgets.rules.get(id)          {when: node|null, never: node|null}
//	widgets.rules.set(id, rules)   replace them (client-level only); rules is {when, never}
//
// opts is {world?: string}. A world package acts on its own world only; a client-level extension
// names the world and also needs ui:worlds. Changing rules is the client-level extensions' alone:
// it changes the widget for every world.

var errNoWidgets = errors.New("widgets are not available in this client")

func widgetsHost(c Ctx) (WidgetsHost, error) {
	h := c.Hosts().Widgets
	if h == nil {
		return nil, errNoWidgets
	}
	return h, nil
}

func widgetID(a Args, i int) (string, error) {
	if !a.IsStr(i) || a.Str(i) == "" || len(a.Str(i)) > 64 {
		return "", errors.New("widgets: a widget id expected")
	}
	return strings.ToLower(a.Str(i)), nil
}

func init() {
	Register(
		&Entry{Path: "widgets.list", Kind: Sync, Params: []Param{{Name: "opts", Type: "object", Optional: true}}, Result: "array", Needs: []string{"ui:widgets"}, Effects: false,
			PermDoc: "ui:widgets (client-level: also ui:worlds)",
			Doc:     "Lists the player's widgets in a world: [{id, name, package, builtIn, installed, on, onAll, rules}], rules being one plain sentence on when the widget is suggested. Options {world}: a world package acts on its own world only; a client-level extension names the world and also needs ui:worlds. Includes first-party widgets whose package is not installed (installed: false).",
			Handler: func(c Ctx, a Args) (any, error) {
				h, err := widgetsHost(c)
				if err != nil {
					return nil, err
				}
				named := ""
				if a.Has(0) {
					o, ok := a[0].(map[string]any)
					if !ok {
						return nil, errors.New("widgets.list: options {world?} expected")
					}
					if w, ok := o["world"]; ok && w != nil {
						if named, ok = w.(string); !ok {
							return nil, errors.New("widgets.list: options {world?} expected")
						}
					}
				}
				w, err := ResolveWorld(c, named, "widgets")
				if err != nil {
					return nil, err
				}
				l, err := h.WidgetList(w)
				if l == nil {
					l = []WidgetInfo{}
				}
				return l, err
			}},
		&Entry{Path: "widgets.set", Kind: Sync, Params: []Param{{Name: "world", Type: "string"}, {Name: "id", Type: "string"}, {Name: "on", Type: "boolean"}}, Result: "", Needs: []string{"ui:widgets"}, Effects: true,
			PermDoc: "ui:widgets (client-level: also ui:worlds)",
			Doc:     "Switches a widget on or off in a world (the widget's package must be installed; nothing is installed for you). A world package acts on its own world only; a client-level extension also needs ui:worlds.",
			Handler: func(c Ctx, a Args) (any, error) {
				h, err := widgetsHost(c)
				if err != nil {
					return nil, err
				}
				on, isBool := a.Bool(2)
				if len(a) < 3 || (a.Has(0) && !a.IsStr(0)) || !isBool {
					return nil, errors.New("widgets.set(world, id, on) expected")
				}
				id, err := widgetID(a, 1)
				if err != nil {
					return nil, err
				}
				w, err := ResolveWorld(c, a.Str(0), "widgets")
				if err != nil {
					return nil, err
				}
				return nil, h.WidgetSwitch(w, id, on)
			}},
		&Entry{Path: "widgets.rules.get", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}}, Result: "object", Needs: []string{"ui:widgets"}, Effects: false,
			PermDoc: "ui:widgets",
			Doc:     "The widget's two suggestion trees, {when, never} (each a node or null). A node is a group {op: \"all\"|\"any\", not?, items: [node]} (AND / OR, up to 6 levels and 64 parts) or a condition {kind, values: [any-of], not?, regex?} where kind is oob (GMCP or MSDP message names, as prefixes), game (game kinds, families or TinyFugue world types), world (world ids) or text (text on ordinary lines; regex: true for patterns). The widget is suggested when when holds and never does not; a positive exact-world condition in when wins over never.",
			Handler: func(c Ctx, a Args) (any, error) {
				h, err := widgetsHost(c)
				if err != nil {
					return nil, err
				}
				id, err := widgetID(a, 0)
				if err != nil {
					return nil, err
				}
				raw, err := h.WidgetRules(id)
				if err != nil {
					return nil, err
				}
				var out any
				if err := json.Unmarshal(raw, &out); err != nil {
					return nil, err
				}
				return out, nil
			}},
		&Entry{Path: "widgets.rules.set", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}, {Name: "rules", Type: "object"}}, Result: "", Needs: []string{"ui:widgets"}, Effects: true,
			PermDoc: "ui:widgets (client-level extensions only)",
			Doc:     "Replaces the widget's suggestion trees with {when, never} (checked: kinds, values, depth, size, patterns). It changes the widget for every world and only suggests: nothing is switched on or installed. Client-level extensions only.",
			Handler: func(c Ctx, a Args) (any, error) {
				h, err := widgetsHost(c)
				if err != nil {
					return nil, err
				}
				if !c.ClientLevel() {
					return nil, WrapPermission("only client-level extensions change a widget's rules")
				}
				id, err := widgetID(a, 0)
				if err != nil {
					return nil, err
				}
				var raw []byte
				if len(a) >= 2 {
					raw, err = json.Marshal(a[1])
				}
				if len(a) < 2 || err != nil || len(raw) > 64<<10 {
					return nil, errors.New("widgets.rules.set(id, rules): {when, never} expected")
				}
				return nil, h.WidgetSetRules(id, json.RawMessage(raw))
			}},
	)
}
