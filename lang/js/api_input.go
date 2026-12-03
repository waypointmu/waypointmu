// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/world"
)

// wpmu.input (the world's input line, head.InputLine) and wpmu.settings (the world's settings,
// world.ScriptSettings): the same Go capabilities as the Lua binding's wpmu.input and
// wpmu.settings (docs/design/03-go-client-api.md). A refused call throws.
var inputAPI = []APIEntry{
	{"input.get", Sync, nil},
	{"input.set", Sync, []string{"text"}},
	{"input.append", Sync, []string{"text"}},
	{"input.clear", Sync, nil},
	{"input.select", Sync, nil},
	{"input.suggest", Sync, []string{"word"}},
	{"input.unsuggest", Sync, []string{"word"}},
	{"input.clearSuggestions", Sync, nil},
	{"input.block", Sync, []string{"word"}},
	{"input.unblock", Sync, []string{"word"}},
	{"input.clearBlocks", Sync, nil},
	{"input.completions", Sync, nil},
	{"settings.get", Sync, []string{"name"}},
	{"settings.set", Sync, []string{"name", "value"}},
	{"settings.unset", Sync, []string{"name"}},
	{"settings.list", Sync, nil},
}

var (
	errNoInput    = errors.New("no input line in this client")
	errNoSettings = errors.New("settings are not available in this client")
)

func init() {
	API = append(API, inputAPI...)
	in := func(f func(r *Realm, il head.InputLine, a args) (any, error)) syncFn {
		return func(r *Realm, a args) (any, error) {
			il := r.rt.rs.o.Input
			if il == nil {
				return nil, errNoInput
			}
			return f(r, il, a)
		}
	}
	word := func(l head.CompletionList, add bool) syncFn {
		return in(func(r *Realm, il head.InputLine, a args) (any, error) {
			if add {
				il.Completions(r.rt.world).Add(l, a.str(0))
			} else {
				il.Completions(r.rt.world).Remove(l, a.str(0))
			}
			return true, nil
		})
	}
	set := func(f func(r *Realm, sh world.ScriptSettings, a args) (any, error)) syncFn {
		return func(r *Realm, a args) (any, error) {
			sh := r.rt.rs.o.Settings
			if sh == nil {
				return nil, errNoSettings
			}
			return f(r, sh, a)
		}
	}
	fns := map[string]syncFn{
		"input.get": in(func(r *Realm, il head.InputLine, _ args) (any, error) { return il.InputText(r.rt.world), nil }),
		"input.set": in(func(r *Realm, il head.InputLine, a args) (any, error) {
			il.SetInputText(r.rt.world, a.str(0))
			return true, nil
		}),
		"input.append": in(func(r *Realm, il head.InputLine, a args) (any, error) {
			il.AppendInputText(r.rt.world, a.str(0))
			return true, nil
		}),
		"input.clear": in(func(r *Realm, il head.InputLine, _ args) (any, error) {
			il.SetInputText(r.rt.world, "")
			return true, nil
		}),
		"input.select": in(func(r *Realm, il head.InputLine, _ args) (any, error) {
			il.SelectInputText(r.rt.world)
			return true, nil
		}),
		"input.suggest":   word(head.Suggest, true),
		"input.unsuggest": word(head.Suggest, false),
		"input.block":     word(head.Block, true),
		"input.unblock":   word(head.Block, false),
		"input.clearSuggestions": in(func(r *Realm, il head.InputLine, _ args) (any, error) {
			il.Completions(r.rt.world).Clear(head.Suggest)
			return true, nil
		}),
		"input.clearBlocks": in(func(r *Realm, il head.InputLine, _ args) (any, error) {
			il.Completions(r.rt.world).Clear(head.Block)
			return true, nil
		}),
		"input.completions": in(func(r *Realm, il head.InputLine, _ args) (any, error) {
			c := il.Completions(r.rt.world)
			return map[string][]string{"suggest": c.List(head.Suggest), "block": c.List(head.Block)}, nil
		}),
		"settings.get": set(func(r *Realm, sh world.ScriptSettings, a args) (any, error) {
			if v, ok := sh.Setting(r.rt.world, a.str(0)); ok {
				return v, nil
			}
			return nil, nil
		}),
		"settings.set": set(func(r *Realm, sh world.ScriptSettings, a args) (any, error) {
			name := a.str(0)
			var value string
			switch v := a.any(1).(type) {
			case string:
				value = v
			case bool:
				value = map[bool]string{true: "on", false: "off"}[v]
			case float64:
				value = strconv.FormatFloat(v, 'g', -1, 64)
			default:
				return nil, fmt.Errorf("value must be a string, number or boolean")
			}
			if err := world.CheckScriptWrite(name, value); err != nil {
				return nil, err
			}
			return true, sh.SetSetting(r.rt.world, name, value)
		}),
		"settings.unset": set(func(r *Realm, sh world.ScriptSettings, a args) (any, error) {
			if err := world.CheckScriptWrite(a.str(0), ""); err != nil {
				return nil, err
			}
			return true, sh.UnsetSetting(r.rt.world, a.str(0))
		}),
		"settings.list": set(func(r *Realm, sh world.ScriptSettings, _ args) (any, error) {
			names := sh.SettingNames(r.rt.world)
			sort.Strings(names)
			out := map[string]string{}
			for _, n := range names {
				if v, ok := sh.Setting(r.rt.world, n); ok {
					out[n] = v
				}
			}
			return out, nil
		}),
	}
	for k, f := range fns {
		syncFns[k] = f
	}
}
