// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Names another model holds (16 2.3, 4.4): the Mudlet layer keeps its own window registry (the
// abi's model of Mudlet's TWindowRegistry), but its names live in the world's one namespace with
// the window model's, so a label made by createLabel and a cairn.ui element can never share a
// name, and wpmu.ui's queries (find, tree, layout, elementsAt) see Mudlet's windows too, with
// their kind, owner, parent, props and geometry. Their properties change only through the model
// that holds them (Mudlet's functions); shared custom fields work on them as on any element.

// Provider answers for the elements another model holds.
type Provider interface {
	// ProvidedProps are an element's current props in the window model's names (x, y, width,
	// height, hidden, text, title...).
	ProvidedProps(name string) map[string]ui.Value
	// ProvidedNode is the WM window and the node an element is drawn as (node "" for a window
	// element: the whole window).
	ProvidedNode(name string) (window string, node ui.NodeID)
}

// ErrProvided is a change through wpmu.ui to an element another model holds.
var ErrProvided = fmt.Errorf("wm: that element belongs to Mudlet's window registry: change it with Mudlet's functions")

// SetProvider registers (p nil: removes) the model behind a provider id ("mudlet").
func (e *Elements) SetProvider(id string, p Provider) {
	if e.providers == nil {
		e.providers = map[string]Provider{}
	}
	if p == nil {
		delete(e.providers, id)
		return
	}
	e.providers[id] = p
}

// Claim records a name the provider holds, with its kind (a window-model kind or Mudlet's
// windowType name), parent (another of its names, or "") and owner. A name the window model or
// another provider holds is refused.
func (e *Elements) Claim(provider, name, kind, parent string, owner ui.Owner) error {
	k, ok := KindOfElement(kind)
	if !ok {
		return fmt.Errorf("wm: unknown element kind %q", kind)
	}
	if err := validName(name); err != nil {
		return err
	}
	if old, taken := e.els[name]; taken {
		if old.Provider != provider {
			return fmt.Errorf("wm: the name %q is taken by a %s (names are unique per world)", name, old.Kind)
		}
		old.Kind, old.spec, old.Owner = k.Name, k, owner
		return nil
	}
	if p := e.els[parent]; parent != "" && (p == nil || p.Provider != provider) {
		parent = ""
	}
	e.seq++
	e.z++
	el := &Element{Name: name, Kind: k.Name, Owner: owner, Parent: parent, Props: map[string]ui.Value{}, Z: e.z, spec: k,
		seq: e.seq, Provider: provider}
	e.els[name] = el
	if parent == "" {
		e.roots = append(e.roots, name)
	} else {
		e.els[parent].Kids = append(e.els[parent].Kids, name)
	}
	return nil
}

// Release forgets a name the provider held (and its children's). Subscribers hear "delete".
func (e *Elements) Release(provider, name string) {
	if el := e.els[name]; el != nil && el.Provider == provider {
		e.remove(el)
	}
}

// ReleaseAll forgets every name a provider holds (it closed).
func (e *Elements) ReleaseAll(provider string) {
	for _, n := range sortedKeys(e.els) {
		if el := e.els[n]; el != nil && el.Provider == provider {
			e.remove(el)
		}
	}
}

// Provided reports which provider holds a name ("" the window model itself, or nobody).
func (e *Elements) Provided(name string) string {
	if el := e.els[name]; el != nil {
		return el.Provider
	}
	return ""
}

// native is el for a change: elements another model holds are refused.
func (e *Elements) native(owner ui.Owner, name string) (*Element, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return nil, err
	}
	if el.Provider != "" {
		return nil, fmt.Errorf("%w (%q is a %s)", ErrProvided, name, el.Kind)
	}
	return el, nil
}

func (e *Elements) providedProps(el *Element) map[string]ui.Value {
	if p := e.providers[el.Provider]; p != nil {
		if m := p.ProvidedProps(el.Name); m != nil {
			return m
		}
	}
	return map[string]ui.Value{}
}

// providedGeometry is a provided element's place on a head, from the provider's window and node.
func (e *Elements) providedGeometry(el *Element, h *HeadInfo) Geometry {
	g := Geometry{Head: h.ID}
	p := e.providers[el.Provider]
	if p == nil {
		return g
	}
	win, node := p.ProvidedNode(el.Name)
	g.Window = win
	box, ok := e.w.windowBox(h, win)
	if !ok {
		return g
	}
	m := headMetrics(h)
	hidden, _ := e.providedProps(el)["hidden"].(bool)
	if node == "" {
		return fillGeometry(g, box, ui.Box{W: box.W, H: box.H, PW: box.W * m.CellW, PH: box.H * m.CellH}, m, !hidden)
	}
	ww := e.w.windows[win]
	if ww == nil {
		return g
	}
	tree, ok := e.w.o.Trees.Tree(ww.Tree)
	if !ok {
		return g
	}
	res, err := ui.Solve(tree.Root, box.W, box.H, m, h.Front)
	if err != nil {
		return g
	}
	b, ok := res[node]
	if !ok {
		return g
	}
	return fillGeometry(g, box, b, m, !hidden)
}

// windowElement names the window element a WM window is, if any.
func (e *Elements) windowElement(window string) (string, bool) {
	if name, ok := strings.CutPrefix(window, "el:"); ok && e.els[name] != nil {
		return name, true
	}
	for n, el := range e.els {
		if el.Provider == "" || !el.spec.Window {
			continue
		}
		if p := e.providers[el.Provider]; p != nil {
			if w, nd := p.ProvidedNode(n); w == window && nd == "" {
				return n, true
			}
		}
	}
	return "", false
}

// nodeElement names the element a node of a window is: the window model's own ("e:<name>"), or
// one a provider draws there.
func (e *Elements) nodeElement(window string, node ui.NodeID) (string, bool) {
	if name, ok := strings.CutPrefix(string(node), "e:"); ok {
		if el := e.els[name]; el != nil && el.Provider == "" {
			return name, true
		}
	}
	for n, el := range e.els {
		if el.Provider == "" {
			continue
		}
		if p := e.providers[el.Provider]; p != nil {
			if w, nd := p.ProvidedNode(n); w == window && nd == node && nd != "" {
				return n, true
			}
		}
	}
	return "", false
}
