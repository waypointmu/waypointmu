// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
)

// wpmu.items: the world's persistent item tree (pkg/itemtree), the same tree the Lua API and
// Mudlet's permanent items use (types/wpmu-items.d.ts). A realm is a world package: the items it
// makes are the package's ("pkg:<id>"), go when the package goes, and a realm changes or removes
// only its own.

var (
	errNoItemTree = errors.New("no item tree in this world")
	errOthersItem = errors.New("a package may change only its own items")
)

func (r *Realm) itemOwner() string { return "pkg:" + r.id }

// ItemSpec is what wpmu.items.add takes.
type ItemSpec struct {
	Name     string            `json:"name"`
	Parent   int               `json:"parent"`
	Script   string            `json:"script"`
	Command  string            `json:"command"`
	Active   *bool             `json:"active"`
	Folder   bool              `json:"folder"`
	Patterns []json.RawMessage `json:"patterns"`
	Regex    string            `json:"regex"`
	Interval float64           `json:"interval"`
	Key      int               `json:"key"`
	Mods     int               `json:"mods"`
}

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
	Key      int              `json:"key,omitempty"`
	Mods     int              `json:"mods,omitempty"`
	Children []int            `json:"children"`
}

var patternTypes = map[string]int{"substring": itemtree.PatSubstring, "regex": itemtree.PatRegex, "begin": itemtree.PatBegin,
	"exact": itemtree.PatExact, "lua": itemtree.PatLua, "spacer": itemtree.PatLineSpacer, "colour": itemtree.PatColor,
	"color": itemtree.PatColor, "prompt": itemtree.PatPrompt}

func itemInfo(it *itemtree.Item) ItemInfo {
	in := ItemInfo{ID: it.ID, Kind: it.Kind, Name: it.Name, Owner: it.Owner, Active: it.Active, Folder: it.Folder,
		Script: it.Script, Command: it.Command, Regex: it.Regex, Interval: it.Interval.Seconds(), Key: it.KeyCode,
		Mods: it.KeyMods, Children: []int{}}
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

func (r *Realm) itemTree() (*itemtree.Tree, error) {
	if r.rt.rs.o.Items == nil {
		return nil, errNoItemTree
	}
	t := r.rt.rs.o.Items(r.rt.world)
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

func (r *Realm) itemArgs(a args) (*itemtree.Tree, *itemtree.Item, error) {
	t, err := r.itemTree()
	if err != nil {
		return nil, nil, err
	}
	kind, err := itemKind(a.str(0))
	if err != nil {
		return nil, nil, err
	}
	it := t.Get(kind, int(a.num(1)))
	if it == nil {
		return nil, nil, errors.New("no such item")
	}
	return t, it, nil
}

func init() {
	syncFns["items.add"] = func(r *Realm, a args) (any, error) {
		t, err := r.itemTree()
		if err != nil {
			return nil, err
		}
		kind, err := itemKind(a.str(0))
		if err != nil {
			return nil, err
		}
		var s ItemSpec
		if len(a) > 1 {
			if err := json.Unmarshal(a[1], &s); err != nil {
				return nil, err
			}
		}
		it := &itemtree.Item{Kind: kind, Name: s.Name, Script: s.Script, Command: s.Command, Active: s.Active == nil || *s.Active,
			Folder: s.Folder, Regex: s.Regex, Interval: time.Duration(s.Interval * float64(time.Second)), KeyCode: s.Key, KeyMods: s.Mods,
			Owner: r.itemOwner()}
		for _, raw := range s.Patterns {
			var text string
			if json.Unmarshal(raw, &text) == nil {
				it.Patterns = append(it.Patterns, itemtree.Pattern{Type: itemtree.PatSubstring, Text: text})
				continue
			}
			var p struct{ Type, Text string }
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
			it.Patterns = append(it.Patterns, itemtree.Pattern{Type: patternTypes[p.Type], Text: p.Text})
		}
		var parent *itemtree.Item
		if s.Parent != 0 {
			if parent = t.Get(kind, s.Parent); parent == nil {
				return nil, errors.New("no such parent")
			}
			if parent.Owner != r.itemOwner() {
				return nil, errOthersItem
			}
		}
		t.Add(parent, it)
		return it.ID, nil
	}
	syncFns["items.get"] = func(r *Realm, a args) (any, error) {
		_, it, err := r.itemArgs(a)
		if err != nil {
			return nil, err
		}
		return itemInfo(it), nil
	}
	syncFns["items.find"] = func(r *Realm, a args) (any, error) {
		t, err := r.itemTree()
		if err != nil {
			return nil, err
		}
		kind, err := itemKind(a.str(0))
		if err != nil {
			return nil, err
		}
		o := struct {
			Exact         *bool `json:"exact"`
			CaseSensitive *bool `json:"caseSensitive"`
		}{}
		if len(a) > 2 {
			_ = json.Unmarshal(a[2], &o)
		}
		ids := t.Find(kind, a.str(1), o.Exact == nil || *o.Exact, o.CaseSensitive == nil || *o.CaseSensitive)
		if ids == nil {
			ids = []int{}
		}
		return ids, nil
	}
	syncFns["items.ancestors"] = func(r *Realm, a args) (any, error) {
		_, it, err := r.itemArgs(a)
		if err != nil {
			return nil, err
		}
		out := []ItemInfo{}
		for _, p := range it.Ancestors() {
			out = append(out, itemInfo(p))
		}
		return out, nil
	}
	syncFns["items.enable"] = func(r *Realm, a args) (any, error) {
		t, it, err := r.itemArgs(a)
		if err != nil {
			return nil, err
		}
		if it.Owner != r.itemOwner() {
			return nil, errOthersItem
		}
		it.Active = len(a) < 3 || a.bool(2)
		t.Changed(it)
		return true, nil
	}
	syncFns["items.remove"] = func(r *Realm, a args) (any, error) {
		t, it, err := r.itemArgs(a)
		if err != nil {
			return nil, err
		}
		if it.Owner != r.itemOwner() {
			return nil, errOthersItem
		}
		t.Remove(it)
		return true, nil
	}
}
