// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Layout save and restore for the window model (16 4.7; 19 Appendix D): an owner saves where its
// elements are as it proposed them (constraints, surfaces, docks, tab groups, lock state,
// minimised and hidden, box stretch) under a name, and restores them later; an adjustable with
// autoSave keeps its owner's "default" layout up to date by itself. These are the owner's
// proposals only: where the user put a window at a head is the head's profile, which the owner
// never writes (a game can never overwrite the user's layout).

// LayoutStore keeps owners' saved layouts. A host gives the package's own store; without one the
// WM keeps them in memory for the session.
type LayoutStore interface {
	LoadLayout(owner ui.Owner, name string) (data []byte, ok bool, err error)
	SaveLayout(owner ui.Owner, name string, data []byte) error
}

type memLayouts map[string][]byte

func (m memLayouts) LoadLayout(owner ui.Owner, name string) ([]byte, bool, error) {
	b, ok := m[string(owner)+"\x00"+name]
	return b, ok, nil
}

func (m memLayouts) SaveLayout(owner ui.Owner, name string, data []byte) error {
	m[string(owner)+"\x00"+name] = data
	return nil
}

// SavedLayout is a saved layout: each element's kind, parent and placement props.
type SavedLayout struct {
	Version  int                     `json:"version"`
	Elements map[string]SavedElement `json:"elements"`
}

// SavedElement is one element in a SavedLayout.
type SavedElement struct {
	Kind   string              `json:"kind"`
	Parent string              `json:"parent,omitempty"`
	Index  int                 `json:"index"`
	Props  map[string]ui.Value `json:"props"`
}

// layoutProps are what a layout keeps of an element.
var layoutProps = []string{"x", "y", "width", "height", "hidden", "stretch", "vstretch", "hPolicy", "vPolicy",
	"surface", "dock", "tabGroup", "minimised", "locked", "lockStyle", "movable", "resizable"}

func (w *WM) layouts() LayoutStore {
	if w.o.Layouts != nil {
		return w.o.Layouts
	}
	if w.memLayouts == nil {
		w.memLayouts = memLayouts{}
	}
	return w.memLayouts
}

// Snapshot is owner's elements' layout now (names nil: every element owner made).
func (e *Elements) Snapshot(owner ui.Owner, names []string) (SavedLayout, error) {
	out := SavedLayout{Version: 1, Elements: map[string]SavedElement{}}
	if names == nil {
		for n, el := range e.els {
			if el.Owner == owner && el.Provider == "" {
				names = append(names, n)
			}
		}
	}
	for _, n := range names {
		el, err := e.native(owner, n)
		if err != nil {
			return SavedLayout{}, err
		}
		se := SavedElement{Kind: el.Kind, Parent: el.Parent, Props: map[string]ui.Value{}}
		sib := e.roots
		if el.Parent != "" {
			sib = e.els[el.Parent].Kids
		}
		se.Index = slices.Index(sib, n)
		for _, p := range layoutProps {
			if v, ok := el.Props[p]; ok {
				se.Props[p] = v
			}
		}
		out.Elements[n] = se
	}
	return out, nil
}

// Restore applies a layout to owner's elements as one batch: their props, then their parents and
// order. With create, elements the layout names that do not exist are made (with their kind and
// parent); otherwise they are skipped. It returns the names applied.
func (e *Elements) Restore(owner ui.Owner, l SavedLayout, create bool) ([]string, error) {
	if l.Version > 1 {
		return nil, fmt.Errorf("wm: layout version %d is newer than this client's", l.Version)
	}
	names := make([]string, 0, len(l.Elements))
	for n := range l.Elements {
		names = append(names, n)
	}
	// parents before children, then by their saved index
	depth := func(n string) int {
		d := 0
		for p := l.Elements[n].Parent; p != "" && d < 64; p = l.Elements[p].Parent {
			d++
		}
		return d
	}
	sort.Slice(names, func(i, j int) bool {
		di, dj := depth(names[i]), depth(names[j])
		if di != dj {
			return di < dj
		}
		if l.Elements[names[i]].Index != l.Elements[names[j]].Index {
			return l.Elements[names[i]].Index < l.Elements[names[j]].Index
		}
		return names[i] < names[j]
	})
	var applied []string
	err := e.Batch(func() error {
		for _, n := range names {
			se := l.Elements[n]
			el, ok := e.els[n]
			if !ok {
				if !create {
					continue
				}
				var err error
				if el, err = e.Create(owner, se.Kind, n, se.Parent, nil); err != nil {
					return err
				}
			}
			if !e.w.mayTouch(owner, el.Owner) {
				return ErrNotYours
			}
			if el.Provider != "" {
				continue
			}
			props := map[string]ui.Value{}
			for _, p := range layoutProps {
				if _, known := el.spec.Prop(p); known {
					props[p] = se.Props[p] // absent: back to the default
				}
			}
			if err := e.Set(owner, n, props); err != nil {
				return err
			}
			if se.Parent == "" || e.els[se.Parent] != nil {
				sib := e.roots
				if el.Parent != "" {
					sib = e.els[el.Parent].Kids
				}
				if el.Parent != se.Parent || slices.Index(sib, n) != se.Index {
					if err := e.Move(owner, n, se.Parent, se.Index); err != nil {
						return err
					}
				}
			}
			applied = append(applied, n)
		}
		return nil
	})
	return applied, err
}

// SaveLayout saves owner's elements' layout under a name ("" is "default").
func (e *Elements) SaveLayout(owner ui.Owner, name string, names []string) error {
	if name == "" {
		name = "default"
	}
	l, err := e.Snapshot(owner, names)
	if err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return e.w.layouts().SaveLayout(owner, name, b)
}

// LoadLayout restores a layout owner saved; false when there is none by that name.
func (e *Elements) LoadLayout(owner ui.Owner, name string, create bool) ([]string, bool, error) {
	if name == "" {
		name = "default"
	}
	b, ok, err := e.w.layouts().LoadLayout(owner, name)
	if err != nil || !ok {
		return nil, ok, err
	}
	var l SavedLayout
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, true, errors.New("wm: the saved layout is damaged: " + err.Error())
	}
	applied, err := e.Restore(owner, l, create)
	return applied, true, err
}

// autoSave saves the "default" layout of the owners whose autoSave elements changed.
func (e *Elements) autoSave() {
	if len(e.saveFor) == 0 {
		return
	}
	owners := e.saveFor
	e.saveFor = nil
	for o := range owners {
		var names []string
		for n, el := range e.els {
			if el.Owner == o && el.Kind == "adjustable" && e.value(el, "autoSave") == true {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			continue
		}
		// keep the other elements of an earlier save
		l := SavedLayout{Version: 1, Elements: map[string]SavedElement{}}
		if b, ok, _ := e.w.layouts().LoadLayout(o, "default"); ok {
			_ = json.Unmarshal(b, &l)
			if l.Elements == nil {
				l.Elements = map[string]SavedElement{}
			}
		}
		now, err := e.Snapshot(o, names)
		if err != nil {
			continue
		}
		for n, se := range now.Elements {
			l.Elements[n] = se
		}
		if b, err := json.Marshal(l); err == nil {
			_ = e.w.layouts().SaveLayout(o, "default", b)
		}
	}
}
