// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.widgets: the player's widgets as an extension sees them (needs ui:widgets).
//
//	wpmu.widgets.list(opts?)            [{id, name, package, builtIn, installed, on, onAll, rules}]
//	wpmu.widgets.set(world, id, on)     switch a widget on or off in a world
//	wpmu.widgets.rules.get(id)          {rules: [{kind, value, label?, regex?}], notIn: [string]}
//	wpmu.widgets.rules.set(id, rules)   replace the widget's suggestion rules (client-level only)
//
// A rule is {kind: "oob"|"game"|"world"|"text", value}: an OOB message name, a game kind, family
// or TinyFugue world type, a world id, or text on ordinary lines (regex: true for a pattern).
// opts is {world?: string}. A world package acts on its own world only; a client-level extension
// names the world and also needs ui:worlds. Changing rules is the client-level extensions' alone:
// it changes the widget for every world.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
)

// WidgetInfo is a widget as wpmu.widgets.list shows it.
type WidgetInfo struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Package   string   `json:"package,omitempty"`
	BuiltIn   bool     `json:"builtIn"`
	Installed bool     `json:"installed"`
	On        bool     `json:"on"`
	OnAll     bool     `json:"onAll"`
	Rules     []string `json:"rules"` // one plain line per rule
}

// WidgetRule is one suggestion rule.
type WidgetRule struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Regex bool   `json:"regex,omitempty"`
}

// WidgetsHost is the client's widget set (Options.Widgets). Calls come on the engine loop.
type WidgetsHost interface {
	WidgetList(world string) ([]WidgetInfo, error)
	WidgetSwitch(world, id string, on bool) error
	WidgetRules(id string) (rules []WidgetRule, notIn []string, err error)
	WidgetSetRules(id string, rules []WidgetRule) error
}

var widgetsAPI = []APIEntry{
	{"widgets.list", Sync, []string{"opts"}},
	{"widgets.set", Sync, []string{"world", "id", "on"}},
	{"widgets.rules.get", Sync, []string{"id"}},
	{"widgets.rules.set", Sync, []string{"id", "rules"}},
}

func (r *Realm) widgetsHost() (WidgetsHost, error) {
	if err := r.check(perm.UIWidgets); err != nil {
		return nil, err
	}
	h := r.rt.rs.o.Widgets
	if h == nil {
		return nil, errors.New("widgets are not available in this client")
	}
	return h, nil
}

// widgetsWorld is the world a call acts on: the package's own, or (client-level) one it names.
func (r *Realm) widgetsWorld(named string) (string, error) {
	world := r.rt.world
	if named != "" && named != world {
		if !r.clientLevel() {
			return "", fmt.Errorf("%w: a world package acts on its own world only", errPermission)
		}
		if err := r.check(perm.UIWorlds); err != nil {
			return "", err
		}
		world = named
	} else if r.clientLevel() {
		return "", errors.New("widgets: a client-level extension names the world")
	}
	if world == "" || len(world) > maxWorldName || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New("widgets: a world name expected")
	}
	if pm := r.rt.rs.o.Perm; pm != nil && world != r.rt.world && pm.ScriptsOff(world) {
		return "", fmt.Errorf("%w: scripts are off in %s", errPermission, world)
	}
	return world, nil
}

func widgetID(a args, i int) (string, error) {
	var id string
	if len(a) <= i || json.Unmarshal(a[i], &id) != nil || id == "" || len(id) > 64 {
		return "", errors.New("widgets: a widget id expected")
	}
	return strings.ToLower(id), nil
}

func init() {
	API = append(API, widgetsAPI...)
	syncFns["widgets.list"] = func(r *Realm, a args) (any, error) {
		h, err := r.widgetsHost()
		if err != nil {
			return nil, err
		}
		var o struct {
			World string `json:"world"`
		}
		if len(a) > 0 && len(a[0]) > 0 && string(a[0]) != "null" {
			if err := json.Unmarshal(a[0], &o); err != nil {
				return nil, errors.New("widgets.list: options {world?} expected")
			}
		}
		w, err := r.widgetsWorld(o.World)
		if err != nil {
			return nil, err
		}
		l, err := h.WidgetList(w)
		if l == nil {
			l = []WidgetInfo{}
		}
		return l, err
	}
	syncFns["widgets.set"] = func(r *Realm, a args) (any, error) {
		h, err := r.widgetsHost()
		if err != nil {
			return nil, err
		}
		var world string
		var on bool
		if len(a) < 3 || json.Unmarshal(a[0], &world) != nil || json.Unmarshal(a[2], &on) != nil {
			return nil, errors.New("widgets.set(world, id, on) expected")
		}
		id, err := widgetID(a, 1)
		if err != nil {
			return nil, err
		}
		w, err := r.widgetsWorld(world)
		if err != nil {
			return nil, err
		}
		return nil, h.WidgetSwitch(w, id, on)
	}
	syncFns["widgets.rules.get"] = func(r *Realm, a args) (any, error) {
		h, err := r.widgetsHost()
		if err != nil {
			return nil, err
		}
		id, err := widgetID(a, 0)
		if err != nil {
			return nil, err
		}
		rules, notIn, err := h.WidgetRules(id)
		if err != nil {
			return nil, err
		}
		if rules == nil {
			rules = []WidgetRule{}
		}
		if notIn == nil {
			notIn = []string{}
		}
		return map[string]any{"rules": rules, "notIn": notIn}, nil
	}
	syncFns["widgets.rules.set"] = func(r *Realm, a args) (any, error) {
		h, err := r.widgetsHost()
		if err != nil {
			return nil, err
		}
		if !r.clientLevel() {
			return nil, fmt.Errorf("%w: only client-level extensions change a widget's rules", errPermission)
		}
		id, err := widgetID(a, 0)
		if err != nil {
			return nil, err
		}
		var rules []WidgetRule
		if len(a) < 2 || len(a[1]) > 64<<10 || json.Unmarshal(a[1], &rules) != nil {
			return nil, errors.New("widgets.rules.set(id, rules): a list of {kind, value} expected")
		}
		return nil, h.WidgetSetRules(id, rules)
	}
}
