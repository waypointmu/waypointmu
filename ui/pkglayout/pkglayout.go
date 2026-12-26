// SPDX-License-Identifier: GPL-3.0-or-later

// Package pkglayout is a package's starting widget layout for a world (wpmu.ui.arrangement.set
// with {default: true}), for every client. It is only a default: a player who has arranged the
// widgets keeps their arrangement, the one before it comes back when the package is removed or
// disabled, and the player can take the package's layout later. What a package sent is checked
// and rebuilt here: the game text stays, with room, and the input bar is never floated over it.
package pkglayout

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MaxLayout bounds what a package may send and a client keeps.
const MaxLayout = 256 << 10

// minTextShare is the least part of the window's width and height a package's layout leaves the text.
const minTextShare = 0.3

// Record is what is kept about a world's package layout.
type Record struct {
	Owner    string          `json:"owner"`
	Layout   json.RawMessage `json:"layout"`             // what the package asks for
	Previous json.RawMessage `json:"previous,omitempty"` // what the world had before it
	Written  json.RawMessage `json:"written,omitempty"`  // what was last applied
	Player   bool            `json:"player,omitempty"`   // the player's own arrangement is kept
	Told     bool            `json:"told,omitempty"`     // the player was told theirs was kept
	Hid      []string        `json:"hid,omitempty"`      // the client's windows its screen closed
}

// Host is the client's side: where the arrangement and the record are, and who may lay out.
type Host struct {
	// RecordPath is the file of the world's record.
	RecordPath func(world string) string
	// Widgets is the world's arrangement as kept ("" never arranged).
	Widgets func(world string) string
	// Write keeps an arrangement and shows it.
	Write func(world string, raw json.RawMessage) error
	// Owns says whether owner may lay the world out: the player's own scripts, and packages made
	// for that world.
	Owns func(world, owner string) bool
	// Enabled says whether the package is still installed and enabled in the world.
	Enabled func(world, id string) bool
	// Takeover fits the layout to the client's own panels and says which it closed. nil: none.
	Takeover func(world, owner string, layout json.RawMessage) (json.RawMessage, []string)
	// TabsFree: choosing which tab of a region is in front is not arranging.
	TabsFree bool
	// Kept tells the player, once per layout, that theirs was kept.
	Kept func(world, id string)
}

// Load is the world's record, nil when no package has a layout there.
func (h Host) Load(world string) *Record {
	b, err := os.ReadFile(h.RecordPath(world))
	if err != nil {
		return nil
	}
	var r Record
	if json.Unmarshal(b, &r) != nil || r.Owner == "" {
		return nil
	}
	return &r
}

// Save keeps the record; nil forgets it.
func (h Host) Save(world string, r *Record) error {
	path := h.RecordPath(world)
	if r == nil {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// Same compares two arrangements as data. "migrated" is the window's own bookkeeping.
func Same(a, b []byte) bool {
	norm := func(x []byte) []byte {
		var m map[string]any
		if len(x) == 0 || json.Unmarshal(x, &m) != nil {
			return nil
		}
		delete(m, "migrated")
		out, _ := json.Marshal(m)
		return out
	}
	return bytes.Equal(norm(a), norm(b))
}

// unchanged says whether the player left the arrangement as it was written.
func (h Host) unchanged(now, written []byte) bool {
	if h.TabsFree {
		now, written = withoutFront(without(now, written)), withoutFront(written)
	}
	return Same(now, written)
}

// without is an arrangement less the tabs the written one never mentions: windows the client placed
// by itself are not the player arranging.
func without(now, written []byte) []byte {
	var m, w map[string]any
	if json.Unmarshal(now, &m) != nil || json.Unmarshal(written, &w) != nil {
		return now
	}
	var walk func(v any, visit func(n map[string]any))
	walk = func(v any, visit func(n map[string]any)) {
		if n, ok := v.(map[string]any); ok {
			visit(n)
			kids, _ := n["kids"].([]any)
			for _, k := range kids {
				walk(k, visit)
			}
		}
	}
	known := map[any]bool{}
	walk(w["root"], func(n map[string]any) {
		tabs, _ := n["tabs"].([]any)
		for _, t := range tabs {
			known[t] = true
		}
	})
	walk(m["root"], func(n map[string]any) {
		if tabs, ok := n["tabs"].([]any); ok {
			n["tabs"] = slices.DeleteFunc(tabs, func(t any) bool { return !known[t] })
		}
	})
	out, err := json.Marshal(m)
	if err != nil {
		return now
	}
	return out
}

// withoutFront is an arrangement without which tab each region shows.
func withoutFront(x []byte) []byte {
	var m map[string]any
	if json.Unmarshal(x, &m) != nil {
		return x
	}
	var walk func(v any)
	walk = func(v any) {
		if n, ok := v.(map[string]any); ok {
			delete(n, "active")
			kids, _ := n["kids"].([]any)
			for _, k := range kids {
				walk(k)
			}
		}
	}
	walk(m["root"])
	out, err := json.Marshal(m)
	if err != nil {
		return x
	}
	return out
}

// Default takes a package's starting layout (abi.Hosts.ArrangementDefault). It reports whether
// the package's layout is the one in use.
func (h Host) Default(world, owner string, arrangement []byte) (bool, error) {
	layout, err := Clean(arrangement)
	if err != nil {
		return false, err
	}
	if owner == "" {
		owner = "user"
	}
	if !h.Owns(world, owner) {
		return false, nil // a package that is not the world's own only adds its panels
	}
	h.Check(world)
	current := json.RawMessage(h.Widgets(world))
	r := h.Load(world)
	if r != nil && r.Owner != owner {
		return false, nil // the world has another package's layout: the first keeps it
	}
	if r == nil {
		r = &Record{Owner: owner, Previous: current, Player: len(current) > 0 && !Same(current, layout)}
	} else if r.Player && r.Written != nil && h.unchanged(current, r.Written) {
		r.Player = false // it is what a package wrote after all: the newer default may replace it
	} else if !r.Player && r.Written != nil && !h.unchanged(current, r.Written) {
		r.Player = true
	}
	if h.Takeover != nil {
		var hid []string
		if layout, hid = h.Takeover(world, owner, layout); hid != nil {
			r.Hid = hid
		}
	}
	r.Layout = layout
	if r.Player {
		// never silently: say that theirs was kept, with the way to take the package's
		tell := !r.Told && !Same(current, layout)
		r.Told = r.Told || tell
		if err := h.Save(world, r); err != nil {
			return false, err
		}
		if tell && h.Kept != nil {
			h.Kept(world, strings.TrimPrefix(owner, "pkg:"))
		}
		return false, nil
	}
	r.Written = layout
	if err := h.Save(world, r); err != nil {
		return false, err
	}
	if Same(current, layout) {
		return true, nil
	}
	return true, h.Write(world, layout)
}

// Check undoes the layout of a package that was removed or disabled.
func (h Host) Check(world string) {
	r := h.Load(world)
	// the player's own scripts ("pkg:user~...") are not packages: there is nothing to be removed
	if r == nil || !strings.HasPrefix(r.Owner, "pkg:") || strings.Contains(r.Owner, "~") {
		return
	}
	if h.Enabled(world, strings.TrimPrefix(r.Owner, "pkg:")) {
		return
	}
	current := []byte(h.Widgets(world))
	mine := r.Player || !h.unchanged(current, r.Written)
	// forgotten first: writing tells the window, which asks again
	if err := h.Save(world, nil); err != nil {
		return
	}
	if !mine {
		_ = h.Write(world, r.Previous)
	} else if back, ok := Reopen(current, r.Hid); ok {
		_ = h.Write(world, back)
	}
}

// Use takes the package's layout on the player's word, over their own.
func (h Host) Use(world string) error {
	r := h.Load(world)
	if r == nil {
		return errors.New("no package has a layout for this world")
	}
	// what they have now is what comes back when the package goes
	if current := []byte(h.Widgets(world)); !Same(current, r.Layout) {
		r.Previous = current
	}
	r.Player, r.Written = false, r.Layout
	if err := h.Save(world, r); err != nil {
		return err
	}
	return h.Write(world, r.Layout)
}

// cleanPackageLayout checks what a package sent and rebuilds it with only what a layout may say.
func Clean(data []byte) (json.RawMessage, error) {
	bad := func(s string, a ...any) error { return fmt.Errorf("arrangement: "+s, a...) }
	if len(data) > MaxLayout {
		return nil, bad("larger than %d bytes", MaxLayout)
	}
	var in struct {
		Widgets map[string]any `json:"widgets"`
	}
	if err := json.Unmarshal(data, &in); err != nil || in.Widgets == nil {
		return nil, bad("{widgets: {root, input}} expected")
	}
	ids, texts, regions := map[string]bool{}, 0, 0
	wide, high := 0.0, 0.0
	var walk func(v any, depth int, w, h float64) (map[string]any, error)
	walk = func(v any, depth int, w, h float64) (map[string]any, error) {
		n, ok := v.(map[string]any)
		if !ok || depth > 8 {
			return nil, bad("bad tree")
		}
		switch n["kind"] {
		case "text":
			texts++
			wide, high = w, h
			return map[string]any{"kind": "text"}, nil
		case "region":
			id, _ := n["id"].(string)
			if id == "" || id == "text" || len(id) > 64 || ids[id] {
				return nil, bad("every region has its own id")
			}
			if regions++; regions > 24 {
				return nil, bad("more than 24 regions")
			}
			ids[id] = true
			name, _ := n["name"].(string)
			if name == "" || len(name) > 40 {
				name = id
			}
			tabs := []string{}
			list, isList := n["tabs"].([]any)
			// an empty Lua table arrives as an empty object
			if o, isObj := n["tabs"].(map[string]any); n["tabs"] != nil && !isList && (!isObj || len(o) > 0) {
				return nil, bad("region %s: tabs is a list of widget ids", id)
			}
			for _, t := range list {
				s, ok := t.(string)
				if !ok || s == "" || len(s) > 200 || len(tabs) >= 32 {
					return nil, bad("region %s: tabs is a list of widget ids", id)
				}
				tabs = append(tabs, s)
			}
			out := map[string]any{"kind": "region", "id": id, "name": name, "tabs": tabs}
			if a, _ := n["active"].(string); a != "" {
				out["active"] = a
			}
			return out, nil
		case "split":
			dir, _ := n["dir"].(string)
			kids, _ := n["kids"].([]any)
			sizes, _ := n["sizes"].([]any)
			if (dir != "row" && dir != "col") || len(kids) == 0 || len(kids) > 12 || len(kids) != len(sizes) {
				return nil, bad("a split has dir row or col, and one size for each kid")
			}
			share := make([]float64, len(sizes))
			total := 0.0
			for i, s := range sizes {
				f, ok := number(s)
				if !ok || f <= 0 || f > 1e6 || math.IsNaN(f) {
					return nil, bad("sizes are positive numbers")
				}
				share[i], total = f, total+f
			}
			out := make([]any, len(kids))
			for i, k := range kids {
				share[i] /= total
				cw, ch := w, h
				if dir == "row" {
					cw *= share[i]
				} else {
					ch *= share[i]
				}
				c, err := walk(k, depth+1, cw, ch)
				if err != nil {
					return nil, err
				}
				out[i] = c
			}
			return map[string]any{"kind": "split", "dir": dir, "kids": out, "sizes": share}, nil
		}
		return nil, bad("a node is a split, a region or the text")
	}
	root, err := walk(in.Widgets["root"], 0, 1, 1)
	if err != nil {
		return nil, err
	}
	if texts != 1 {
		return nil, bad("the tree has the game text exactly once")
	}
	if wide < minTextShare-1e-9 || high < minTextShare-1e-9 {
		return nil, bad("the game text keeps at least %d%% of the width and height", int(minTextShare*100))
	}
	input := "full"
	switch in.Widgets["input"] {
	case nil, "full":
	case "text":
		input = "text"
	default:
		return nil, bad(`input is "text" or "full" in a package's layout`)
	}
	return json.Marshal(map[string]any{"v": 1, "mode": "snap", "locked": false, "root": root,
		"floats": map[string]any{}, "closed": []string{}, "collapsed": []string{}, "input": input})
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// Reopen takes the windows out of an arrangement's closed list.
func Reopen(layout []byte, ids []string) (json.RawMessage, bool) {
	var l map[string]any
	if len(ids) == 0 || json.Unmarshal(layout, &l) != nil {
		return nil, false
	}
	list, _ := l["closed"].([]any)
	kept := []any{}
	for _, c := range list {
		if s, _ := c.(string); !slices.Contains(ids, s) {
			kept = append(kept, c)
		}
	}
	if len(kept) == len(list) {
		return nil, false
	}
	l["closed"] = kept
	out, err := json.Marshal(l)
	return out, err == nil
}
