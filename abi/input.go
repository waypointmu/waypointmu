// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/world"
)

// wpmu.input (the world's input line, head.InputLine) and wpmu.settings (the world's settings,
// world.ScriptSettings). A refused call is an error.

var (
	errNoInput    = errors.New("no input line in this client")
	errNoSettings = errors.New("settings are not available in this client")
)

func withInput(f func(c Ctx, il head.InputLine, a Args) (any, error)) func(Ctx, Args) (any, error) {
	return func(c Ctx, a Args) (any, error) {
		il := c.Hosts().Input
		if il == nil {
			return nil, errNoInput
		}
		if c.World() == "" {
			return nil, errors.New("no current world")
		}
		return f(c, il, a)
	}
}

func inputWord(l head.CompletionList, add bool) func(Ctx, Args) (any, error) {
	return withInput(func(c Ctx, il head.InputLine, a Args) (any, error) {
		if add {
			il.Completions(c.World()).Add(l, a.Str(0))
		} else {
			il.Completions(c.World()).Remove(l, a.Str(0))
		}
		return true, nil
	})
}

func withSettings(f func(c Ctx, sh world.ScriptSettings, a Args) (any, error)) func(Ctx, Args) (any, error) {
	return func(c Ctx, a Args) (any, error) {
		sh := c.Hosts().Settings
		if sh == nil {
			return nil, errNoSettings
		}
		if c.World() == "" {
			return nil, errors.New("no current world")
		}
		return f(c, sh, a)
	}
}

func init() {
	Register(
		&Entry{Path: "input.get", Kind: Sync, Params: []Param{}, Result: "string", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Returns the text of the input line.",
			Handler: withInput(func(c Ctx, il head.InputLine, _ Args) (any, error) { return il.InputText(c.World()), nil })},
		&Entry{Path: "input.set", Kind: Sync, Params: []Param{{Name: "text", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Replaces the text of the input line.",
			Handler: withInput(func(c Ctx, il head.InputLine, a Args) (any, error) {
				il.SetInputText(c.World(), a.Str(0))
				return true, nil
			})},
		&Entry{Path: "input.append", Kind: Sync, Params: []Param{{Name: "text", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Appends text to the player's input line.",
			Handler: withInput(func(c Ctx, il head.InputLine, a Args) (any, error) {
				il.AppendInputText(c.World(), a.Str(0))
				return true, nil
			})},
		&Entry{Path: "input.clear", Kind: Sync, Params: []Param{}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Empties the input line.",
			Handler: withInput(func(c Ctx, il head.InputLine, _ Args) (any, error) { il.SetInputText(c.World(), ""); return true, nil })},
		&Entry{Path: "input.select", Kind: Sync, Params: []Param{}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Selects the input line's text.",
			Handler: withInput(func(c Ctx, il head.InputLine, _ Args) (any, error) { il.SelectInputText(c.World()); return true, nil })},
		&Entry{Path: "input.suggest", Kind: Sync, Params: []Param{{Name: "word", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Suggests a word for input completion.",
			Handler: inputWord(head.Suggest, true)},
		&Entry{Path: "input.unsuggest", Kind: Sync, Params: []Param{{Name: "word", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Removes a suggested completion word.",
			Handler: inputWord(head.Suggest, false)},
		&Entry{Path: "input.clearSuggestions", Kind: Sync, Params: []Param{}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Clears this package's suggested completion words.",
			Handler: withInput(func(c Ctx, il head.InputLine, _ Args) (any, error) {
				il.Completions(c.World()).Clear(head.Suggest)
				return true, nil
			})},
		&Entry{Path: "input.block", Kind: Sync, Params: []Param{{Name: "word", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Blocks a word from input completion.",
			Handler: inputWord(head.Block, true)},
		&Entry{Path: "input.unblock", Kind: Sync, Params: []Param{{Name: "word", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Lifts a block on a completion word.",
			Handler: inputWord(head.Block, false)},
		&Entry{Path: "input.clearBlocks", Kind: Sync, Params: []Param{}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Clears this package's blocked completion words.",
			Handler: withInput(func(c Ctx, il head.InputLine, _ Args) (any, error) {
				il.Completions(c.World()).Clear(head.Block)
				return true, nil
			})},
		&Entry{Path: "input.completions", Kind: Sync, Params: []Param{}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "input (standard packages)",
			Doc:     "Returns the suggested and blocked completion words.",
			Handler: withInput(func(c Ctx, il head.InputLine, _ Args) (any, error) {
				cl := il.Completions(c.World())
				return map[string][]string{"suggest": cl.List(head.Suggest), "block": cl.List(head.Block)}, nil
			})},
		&Entry{Path: "settings.get", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}}, Result: "string", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Reads a script-visible client setting of this world.",
			Handler: withSettings(func(c Ctx, sh world.ScriptSettings, a Args) (any, error) {
				if v, ok := sh.Setting(c.World(), a.Str(0)); ok {
					return v, nil
				}
				return nil, nil
			})},
		&Entry{Path: "settings.set", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}, {Name: "value", Type: "any"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "none (value checked by world.CheckScriptWrite)",
			Doc:     "Writes a script-visible setting.",
			Handler: withSettings(func(c Ctx, sh world.ScriptSettings, a Args) (any, error) {
				name := a.Str(0)
				var value string
				switch v := a.at(1).(type) {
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
				return true, sh.SetSetting(c.World(), name, value)
			})},
		&Entry{Path: "settings.unset", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Clears a script-visible setting back to its default.",
			Handler: withSettings(func(c Ctx, sh world.ScriptSettings, a Args) (any, error) {
				if err := world.CheckScriptWrite(a.Str(0), ""); err != nil {
					return nil, err
				}
				return true, sh.UnsetSetting(c.World(), a.Str(0))
			})},
		&Entry{Path: "settings.list", Kind: Sync, Params: []Param{}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Lists the script-visible settings.",
			Handler: withSettings(func(c Ctx, sh world.ScriptSettings, _ Args) (any, error) {
				names := sh.SettingNames(c.World())
				sort.Strings(names)
				out := map[string]string{}
				for _, n := range names {
					if v, ok := sh.Setting(c.World(), n); ok {
						out[n] = v
					}
				}
				return out, nil
			})},
	)
}
