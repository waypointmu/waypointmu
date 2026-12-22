// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"slices"
	"time"

	"github.com/waypointmu/waypointmu/pkg/itemtree"
)

// wpmu.items: the world's persistent item tree (pkg/itemtree), the same tree both languages and
// Mudlet's permanent items use. A script's items belong to it (a package's to the package, anyone
// else's to the player's profile); a package changes or removes only its own, the player's scripts
// change any. get answers every field an item can have (a timer's interval in seconds, a key's code
// and modifiers, a trigger's patterns). find takes {exact, caseSensitive} or the two booleans.

var (
	errNoItemTree = errors.New("no item tree in this world")
	errOthersItem = errors.New("a package may change only its own items")
)

// ItemInfo is what wpmu.items.get answers.
type ItemInfo struct {
	ID       int              `json:"id"`
	Kind     string           `json:"kind"`
	Name     string           `json:"name"`
	Owner    string           `json:"owner"`
	Active   bool             `json:"active"`
	Folder   bool             `json:"folder"`
	Parent   int              `json:"parent,omitempty"`
	Script   string           `json:"script"`
	Command  string           `json:"command"`
	Patterns []map[string]any `json:"patterns,omitempty"`
	Regex    string           `json:"regex,omitempty"`
	Interval float64          `json:"interval,omitempty"`
	Offset   bool             `json:"offset,omitempty"`
	Key      int              `json:"key,omitempty"`
	Mods     int              `json:"mods,omitempty"`
	Children []int            `json:"children"`
}

var patternTypes = map[string]int{"substring": itemtree.PatSubstring, "regex": itemtree.PatRegex, "begin": itemtree.PatBegin,
	"exact": itemtree.PatExact, "lua": itemtree.PatLua, "spacer": itemtree.PatLineSpacer, "colour": itemtree.PatColor,
	"color": itemtree.PatColor, "prompt": itemtree.PatPrompt}

func itemInfo(it *itemtree.Item) ItemInfo {
	in := ItemInfo{ID: it.ID, Kind: it.Kind, Name: it.Name, Owner: it.Owner, Active: it.Active, Folder: it.Folder,
		Script: it.Script, Command: it.Command, Regex: it.Regex, Interval: it.Interval.Seconds(), Offset: it.Offset,
		Key: it.KeyCode, Mods: it.KeyMods, Children: []int{}}
	if it.Parent != nil {
		in.Parent = it.Parent.ID
	}
	for _, p := range it.Patterns {
		name := "substring"
		for k, v := range patternTypes {
			if v == p.Type && k != "color" {
				name = k
			}
		}
		in.Patterns = append(in.Patterns, map[string]any{"type": name, "text": p.Text})
	}
	for _, c := range it.Children {
		in.Children = append(in.Children, c.ID)
	}
	return in
}

func itemTree(c Ctx) (*itemtree.Tree, error) {
	f := c.Hosts().Items
	if f == nil {
		return nil, errNoItemTree
	}
	t := f(c.World())
	if t == nil {
		return nil, errNoItemTree
	}
	return t, nil
}

func itemKind(k string) (string, error) {
	if slices.Contains(itemtree.Kinds, k) {
		return k, nil
	}
	return "", errors.New(`kind must be "trigger", "timer", "alias", "button", "script" or "key"`)
}

// mayChange: a package changes only its own items; the player's own scripts (owner "profile") change any.
func mayChange(owner string, it *itemtree.Item) bool {
	return owner == itemtree.OwnerProfile || it.Owner == owner
}

func itemArgs(c Ctx, a Args) (*itemtree.Tree, *itemtree.Item, error) {
	t, err := itemTree(c)
	if err != nil {
		return nil, nil, err
	}
	kind, err := itemKind(a.Str(0))
	if err != nil {
		return nil, nil, err
	}
	it := t.Get(kind, int(a.Num(1)))
	if it == nil {
		return nil, nil, errors.New("no such item")
	}
	return t, it, nil
}

func init() {
	Register(
		&Entry{Path: "items.add", Kind: Sync, Params: []Param{{Name: "kind", Type: "string"}, {Name: "spec", Type: "object"}}, Result: "number", Needs: nil, Effects: false,
			PermDoc: "send + lines + input (standard packages)",
			Doc:     "Adds an item (trigger, alias, timer, ...) to the package's item tree.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := itemTree(c)
				if err != nil {
					return nil, err
				}
				kind, err := itemKind(a.Str(0))
				if err != nil {
					return nil, err
				}
				s, _ := a.at(1).(map[string]any)
				str := func(k string) string { v, _ := s[k].(string); return v }
				num := func(k string) float64 { v, _ := s[k].(float64); return v }
				owner := c.ItemOwner()
				it := &itemtree.Item{Kind: kind, Name: str("name"), Script: str("script"), Command: str("command"), Active: s["active"] != false,
					Folder: s["folder"] == true, Regex: str("regex"), Interval: time.Duration(num("interval") * float64(time.Second)),
					KeyCode: int(num("key")), KeyMods: int(num("mods")), Owner: owner}
				if ps, ok := s["patterns"].([]any); ok {
					for _, raw := range ps {
						switch p := raw.(type) {
						case string:
							it.Patterns = append(it.Patterns, itemtree.Pattern{Type: itemtree.PatSubstring, Text: p})
						case map[string]any:
							typ, _ := p["type"].(string)
							text, _ := p["text"].(string)
							it.Patterns = append(it.Patterns, itemtree.Pattern{Type: patternTypes[typ], Text: text})
						default:
							return nil, errors.New("patterns: strings or {type, text} expected")
						}
					}
				}
				var parent *itemtree.Item
				if p := int(num("parent")); p != 0 {
					if parent = t.Get(kind, p); parent == nil {
						return nil, errors.New("no such parent")
					}
					if !mayChange(owner, parent) {
						return nil, errOthersItem
					}
				}
				t.Add(parent, it)
				return it.ID, nil
			}},
		&Entry{Path: "items.get", Kind: Sync, Params: []Param{{Name: "kind", Type: "string"}, {Name: "id", Type: "number"}}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "send + lines + input (standard packages)",
			Doc:     "Returns one item by kind and id.",
			Handler: func(c Ctx, a Args) (any, error) {
				_, it, err := itemArgs(c, a)
				if err != nil {
					return nil, err
				}
				return itemInfo(it), nil
			}},
		&Entry{Path: "items.find", Kind: Sync, Params: []Param{{Name: "kind", Type: "string"}, {Name: "name", Type: "string"}, {Name: "opts", Type: "object", Optional: true}}, Result: "array", Needs: nil, Effects: false,
			PermDoc: "send + lines + input (standard packages)",
			Doc:     "Finds items by kind and name.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := itemTree(c)
				if err != nil {
					return nil, err
				}
				kind, err := itemKind(a.Str(0))
				if err != nil {
					return nil, err
				}
				exact, caseSensitive := true, true
				switch o := a.at(2).(type) {
				case map[string]any:
					if v, ok := o["exact"].(bool); ok {
						exact = v
					}
					if v, ok := o["caseSensitive"].(bool); ok {
						caseSensitive = v
					}
				case bool: // Lua's positional form: find(kind, name, exact, caseSensitive)
					exact = o
					if v, ok := a.at(3).(bool); ok {
						caseSensitive = v
					}
				}
				ids := t.Find(kind, a.Str(1), exact, caseSensitive)
				if ids == nil {
					ids = []int{}
				}
				return ids, nil
			}},
		&Entry{Path: "items.ancestors", Kind: Sync, Params: []Param{{Name: "kind", Type: "string"}, {Name: "id", Type: "number"}}, Result: "array", Needs: nil, Effects: false,
			PermDoc: "send + lines + input (standard packages)",
			Doc:     "Returns the ancestor chain of an item.",
			Handler: func(c Ctx, a Args) (any, error) {
				_, it, err := itemArgs(c, a)
				if err != nil {
					return nil, err
				}
				out := []ItemInfo{}
				for _, p := range it.Ancestors() {
					out = append(out, itemInfo(p))
				}
				return out, nil
			}},
		&Entry{Path: "items.enable", Kind: Sync, Params: []Param{{Name: "kind", Type: "string"}, {Name: "id", Type: "number"}, {Name: "on", Type: "boolean", Optional: true}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "send + lines + input (standard packages)",
			Doc:     "Enables or disables an item.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, it, err := itemArgs(c, a)
				if err != nil {
					return nil, err
				}
				if !mayChange(c.ItemOwner(), it) {
					return nil, errOthersItem
				}
				on, ok := a.Bool(2)
				it.Active = !ok || on
				t.Changed(it)
				return true, nil
			}},
		&Entry{Path: "items.remove", Kind: Sync, Params: []Param{{Name: "kind", Type: "string"}, {Name: "id", Type: "number"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "send + lines + input (standard packages)",
			Doc:     "Deletes an item.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, it, err := itemArgs(c, a)
				if err != nil {
					return nil, err
				}
				if !mayChange(c.ItemOwner(), it) {
					return nil, errOthersItem
				}
				t.Remove(it)
				return true, nil
			}},
	)
}
