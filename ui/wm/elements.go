// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/ui"
)

// The native window model (docs/design/16-standard-library.md section 4, 2.14, 2.15): named
// elements of the kinds in kinds.go, in one namespace per world, owned by Go. Languages hold
// wrappers that read and write through here; layout (constraints, hbox/vbox stretch), drawing
// state, events and bookkeeping are all Go, so Lua, JS and TF stay thin.
//
// Elements are shown through the WM: each window element (window, adjustable, dialog) is a WM
// window of its own, and an owner's elements on the main area share one layer window over the
// world's output ("el:main:<owner>"), as Mudlet's main-window labels do. The trees are rebuilt
// after every change (once per batch) and only what changed is patched.

// ErrNoElement is returned for a name nothing in the world holds.
var ErrNoElement = errors.New("wm: no such element")

// Element is one element of the window model. Read it only on the loop; change it through
// Elements.
type Element struct {
	Name   string
	Kind   string
	Owner  ui.Owner
	Parent string   // "" the main area (or a window element's own top)
	Kids   []string // in layout order
	Props  map[string]ui.Value
	Z      int // stacking among siblings
	spec   *KindSpec
	seq    int
	fields map[string]FieldInfo // shared custom fields (fields.go)
	// Provider is the model that holds it when that is not the window model ("mudlet": a
	// window of Mudlet's registry, provided.go); its props come from there.
	Provider string
	// binds are the props bound to data sources (Elements.Bind); the bound values are the
	// tree node's (the render sends the bind), and last holds each one's last value seen.
	binds  map[string]string
	last   map[string]ui.Value
	states map[string]bool // the element states that hold (elstate.go)
	// anims are the element's running animations, and drawn holds the values they draw over its
	// data (anim.go): the animatable properties by drawn name, and "effect" for an effect.
	anims  []*Anim
	drawn  map[string]ui.Value
	effect *Anim // the effect drawn on the element (one at a time)
	// tree is set for a node of a script's own tree that an effect plays on: it is not in the
	// registry, only in Elements.nodes, and its drawn values are patched into the tree (anim.go).
	tree  string
	moved bool
}

// ElementEvent is what subscribers hear: an element's own event (click, submit, select, menu
// with the picked id...), "change" after properties or shared fields changed (Props, Fields; By
// the owner whose call changed them, "" the user at a head), and "delete".
type ElementEvent struct {
	Name    string   `json:"name"`
	Element string   `json:"element"`
	Kind    string   `json:"kind"`
	Value   ui.Value `json:"value,omitempty"`
	Props   []string `json:"props,omitempty"`
	Fields  []string `json:"fields,omitempty"`
	By      ui.Owner `json:"by,omitempty"`
	Head    string   `json:"head,omitempty"`
}

type elSub struct {
	id              int
	owner           ui.Owner
	by, name, event string
	fn              func(ElementEvent)
}

// Elements is a world's element registry. Get it with WM.Elements.
type Elements struct {
	w         *WM
	els       map[string]*Element
	roots     []string
	seq, z    int
	counts    map[string]int // auto names per kind
	subs      map[int]*elSub
	subN      int
	depth     int
	pending   []ElementEvent
	dirty     bool
	rs        renderState
	saveFor   map[ui.Owner]bool // owners whose autoSave elements changed since the last render
	providers map[string]Provider
	shown     map[string]bool // last visibility seen per element, for show and hide events
	// animation (anim.go): the live animations by handle id, the handle counter, the engine's
	// clock and whether a frame is armed
	anims          map[int]*Anim
	nodes          map[string]*Element // plain nodes with an effect, by tree and node id
	animSeq        int
	animClock      AnimClock
	animFrameArmed bool
	reserved       map[ui.Owner][4]int // room round the game text an owner keeps (Reserve)
}

// Elements returns the world's element registry, made on first use.
func (w *WM) Elements() *Elements {
	if w.els == nil {
		w.els = &Elements{w: w, els: map[string]*Element{}, counts: map[string]int{}, subs: map[int]*elSub{},
			rs: renderState{trees: map[string]string{}, last: map[string]map[string]string{}, order: map[string][]string{}}}
		w.o.Trees.Handle("el:", w.els.uiEvent)
		w.o.Trees.Subscribe(w.els.treeUpdate)
	}
	return w.els
}

// --- lookup and permissions ---

func validName(name string) error {
	if name == "" || len(name) > 128 {
		return errors.New("wm: an element name is 1 to 128 characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("wm: an element name has no control characters")
		}
	}
	return nil
}

// el returns an element owner may see (its own, or any with the engine kind or ui:all).
func (e *Elements) el(owner ui.Owner, name string) (*Element, error) {
	el, ok := e.els[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrNoElement, name)
	}
	if !e.w.mayTouch(owner, el.Owner) {
		return nil, ErrNotYours
	}
	return el, nil
}

// Get returns an element owner may see.
func (e *Elements) Get(owner ui.Owner, name string) (*Element, error) { return e.el(owner, name) }

// Exists reports whether a name is taken in the world, and by which kind (any owner).
func (e *Elements) Exists(name string) (kind string, ok bool) {
	if el, ok := e.els[name]; ok {
		return el.Kind, true
	}
	return "", false
}

// --- create, set, delete ---

// Create makes an element. name "" picks one ("label1"); parent "" puts it on the main area, else
// in that container (a window element's parent is always ""). props are checked against the kind.
func (e *Elements) Create(owner ui.Owner, kind, name, parent string, props map[string]ui.Value) (*Element, error) {
	k, ok := KindOfElement(kind)
	if !ok {
		return nil, fmt.Errorf("wm: unknown element kind %q", kind)
	}
	if name == "" {
		for {
			e.counts[k.Name]++
			name = fmt.Sprintf("%s%d", k.Name, e.counts[k.Name])
			if _, taken := e.els[name]; !taken {
				break
			}
		}
	}
	if err := validName(name); err != nil {
		return nil, err
	}
	if old, taken := e.els[name]; taken {
		return nil, fmt.Errorf("wm: the name %q is taken by a %s (names are unique per world)", name, old.Kind)
	}
	if parent != "" {
		if k.Window {
			return nil, fmt.Errorf("wm: a %s is a window of its own and has no parent", k.Name)
		}
		p, err := e.native(owner, parent)
		if err != nil {
			return nil, err
		}
		if !p.spec.Container {
			return nil, fmt.Errorf("wm: a %s holds no elements", p.Kind)
		}
	}
	if KindOf(owner) != Engine && e.count(owner) >= e.w.o.Limits.Nodes {
		return nil, fmt.Errorf("%w: %d elements", ErrLimit, e.w.o.Limits.Nodes)
	}
	checked := map[string]ui.Value{}
	for pn, v := range props {
		nv, err := k.check(pn, v)
		if err != nil {
			return nil, err
		}
		if nv != nil {
			checked[pn] = nv
		}
	}
	e.seq++
	e.z++
	el := &Element{Name: name, Kind: k.Name, Owner: owner, Parent: parent, Props: checked, Z: e.z, spec: k, seq: e.seq}
	e.els[name] = el
	if parent == "" {
		e.roots = append(e.roots, name)
	} else {
		p := e.els[parent]
		p.Kids = append(p.Kids, name)
	}
	e.changed()
	return el, nil
}

func (e *Elements) count(owner ui.Owner) int {
	n := 0
	for _, el := range e.els {
		if el.Owner == owner && el.Provider == "" {
			n++
		}
	}
	return n
}

// Set changes properties. A nil value goes back to the kind's default. A name that is no
// property of the kind is a shared custom field (fields.go), as a wrapper's write of an unknown
// field is (16 2.15).
func (e *Elements) Set(owner ui.Owner, name string, props map[string]ui.Value) error {
	el, err := e.el(owner, name)
	if err != nil {
		return err
	}
	checked := map[string]ui.Value{}
	fields := map[string]ui.Value{}
	for pn, v := range props {
		if pn == "states" && !el.ownsState() && v != nil {
			ov, err := stateOverrides(el, v)
			if err != nil {
				return err
			}
			checked[pn] = ov
			continue
		}
		if _, ok := el.spec.Prop(pn); ok && el.Provider != "" {
			return fmt.Errorf("%w (%q is a %s)", ErrProvided, name, el.Kind)
		} else if !ok {
			if err := checkFieldName(el, pn); err != nil {
				return err
			}
			fields[pn] = v
			continue
		}
		nv, err := el.spec.check(pn, v)
		if err != nil {
			return err
		}
		checked[pn] = nv
	}
	if len(fields) == 0 {
		e.apply(el, checked, owner)
		return nil
	}
	return e.Batch(func() error {
		e.apply(el, checked, owner)
		for _, f := range sortedKeys(fields) {
			if err := e.SetField(owner, name, f, nil, fields[f], ""); err != nil {
				return err
			}
		}
		return nil
	})
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// apply writes checked props and raises one change event for those that changed.
func (e *Elements) apply(el *Element, props map[string]ui.Value, by ui.Owner) {
	for pn := range props {
		e.dataWins(el, pn) // a data write gives way to any drawn animation of the property at once
	}
	var changed []string
	for pn, v := range props {
		old, had := el.Props[pn]
		if v == nil {
			if had {
				delete(el.Props, pn)
				changed = append(changed, pn)
			}
			continue
		}
		if had && equalValue(old, v) {
			continue
		}
		el.Props[pn] = v
		changed = append(changed, pn)
	}
	if len(changed) == 0 {
		return
	}
	sort.Strings(changed)
	if el.Kind == "adjustable" && e.value(el, "autoSave") == true && slices.ContainsFunc(changed, func(p string) bool { return slices.Contains(layoutProps, p) }) {
		if e.saveFor == nil {
			e.saveFor = map[ui.Owner]bool{}
		}
		e.saveFor[el.Owner] = true
	}
	e.changed()
	e.emit(ElementEvent{Name: "change", Element: el.Name, Kind: el.Kind, Props: changed, By: by})
}

// Prop reads one property: its value, else the kind's default (computed ones included).
func (e *Elements) Prop(owner ui.Owner, name, prop string) (ui.Value, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return nil, err
	}
	if _, ok := el.spec.Prop(prop); !ok {
		return nil, fmt.Errorf("wm: a %s has no property %q", el.Kind, prop)
	}
	return e.value(el, prop), nil
}

func (e *Elements) value(el *Element, prop string) ui.Value {
	if el.Provider != "" {
		return e.providedProps(el)[prop]
	}
	if c, ok := computed[el.Kind]; ok {
		if v, ok := c(el, prop); ok {
			return v
		}
	}
	if v, ok := el.Props[prop]; ok {
		return v
	}
	p, _ := el.spec.Prop(prop)
	return p.Default
}

// Props returns every property with its effective value (set, default or computed).
func (e *Elements) Props(owner ui.Owner, name string) (map[string]ui.Value, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return nil, err
	}
	return e.allProps(el), nil
}

func (e *Elements) allProps(el *Element) map[string]ui.Value {
	if el.Provider != "" {
		return cloneProps(e.providedProps(el))
	}
	out := map[string]ui.Value{}
	for _, p := range commonElementProps {
		if v := e.value(el, p.Name); v != nil {
			out[p.Name] = v
		}
	}
	for _, p := range el.spec.Props {
		if v := e.value(el, p.Name); v != nil {
			out[p.Name] = v
		}
	}
	return out
}

// computed props per kind (a gauge's frac): kind -> (element, prop) -> value.
var computed = map[string]func(el *Element, prop string) (ui.Value, bool){}

// Delete removes an element and everything in it. Subscribers hear "delete" first, children
// before their parents.
func (e *Elements) Delete(owner ui.Owner, name string) error {
	el, err := e.native(owner, name)
	if err != nil {
		return err
	}
	e.remove(el)
	return nil
}

func (e *Elements) remove(el *Element) {
	for _, k := range slices.Clone(el.Kids) {
		if c := e.els[k]; c != nil {
			e.remove(c)
		}
	}
	for _, a := range slices.Clone(el.anims) {
		e.retire(a) // an element's animations end with it
	}
	e.emit(ElementEvent{Name: "delete", Element: el.Name, Kind: el.Kind})
	delete(e.els, el.Name)
	if el.Parent == "" {
		e.roots = slices.DeleteFunc(e.roots, func(s string) bool { return s == el.Name })
	} else if p := e.els[el.Parent]; p != nil {
		p.Kids = slices.DeleteFunc(p.Kids, func(s string) bool { return s == el.Name })
	}
	for id, s := range e.subs {
		if s.name == el.Name {
			delete(e.subs, id)
		}
	}
	e.changed()
}

// Reserve keeps px (top, right, bottom, left) of the main area free of game text for owner's
// main-area layer. Heads take the largest of all owners' and never more than 30% of a side.
func (e *Elements) Reserve(owner ui.Owner, px [4]int) {
	if _, ok := e.reserved[owner]; !ok && px == [4]int{} {
		return
	}
	if e.reserved == nil {
		e.reserved = map[ui.Owner][4]int{}
	}
	e.reserved[owner] = px
	e.changed()
}

// DeleteOwner removes every element owner made (its package unloaded) and its subscriptions.
func (e *Elements) DeleteOwner(owner ui.Owner) {
	var names []string
	for n, el := range e.els {
		if el.Owner == owner && el.Provider == "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if el := e.els[n]; el != nil {
			e.remove(el)
		}
	}
	for id, s := range e.subs {
		if s.owner == owner {
			delete(e.subs, id)
		}
	}
	if _, ok := e.reserved[owner]; ok {
		delete(e.reserved, owner)
		e.changed()
	}
}

// Move puts an element in another container (parent "" the main area) at index (-1 the end), or
// reorders it within its own.
func (e *Elements) Move(owner ui.Owner, name, parent string, index int) error {
	el, err := e.native(owner, name)
	if err != nil {
		return err
	}
	if parent != "" {
		if el.spec.Window {
			return fmt.Errorf("wm: a %s is a window of its own and has no parent", el.Kind)
		}
		p, err := e.native(owner, parent)
		if err != nil {
			return err
		}
		if !p.spec.Container {
			return fmt.Errorf("wm: a %s holds no elements", p.Kind)
		}
		for a := p; a != nil; a = e.els[a.Parent] {
			if a == el {
				return errors.New("wm: an element cannot go inside itself")
			}
			if a.Parent == "" {
				break
			}
		}
	}
	list := func(p string) *[]string {
		if p == "" {
			return &e.roots
		}
		return &e.els[p].Kids
	}
	from := list(el.Parent)
	*from = slices.DeleteFunc(*from, func(s string) bool { return s == name })
	to := list(parent)
	if index < 0 || index > len(*to) {
		index = len(*to)
	}
	*to = slices.Insert(*to, index, name)
	el.Parent = parent
	e.changed()
	e.emit(ElementEvent{Name: "change", Element: name, Kind: el.Kind, Props: []string{"parent"}, By: owner})
	return nil
}

// Raise puts an element on top of its siblings; Lower below them.
func (e *Elements) Raise(owner ui.Owner, name string) error { return e.restack(owner, name, true) }

// Lower puts an element below its siblings.
func (e *Elements) Lower(owner ui.Owner, name string) error { return e.restack(owner, name, false) }

func (e *Elements) restack(owner ui.Owner, name string, up bool) error {
	el, err := e.native(owner, name)
	if err != nil {
		return err
	}
	if up {
		e.z++
		el.Z = e.z
	} else {
		lo := el.Z
		for _, s := range e.siblings(el) {
			lo = min(lo, s.Z)
		}
		el.Z = lo - 1
	}
	if el.spec.Window {
		if win, ok := e.w.windows[elWinID(el.Name)]; ok {
			if up {
				e.w.raise(win)
			} else {
				lo := win.Z
				for _, o := range e.w.windows {
					lo = min(lo, o.Z)
				}
				win.Z = lo - 1
			}
		}
	}
	e.changed()
	return nil
}

func (e *Elements) siblings(el *Element) []*Element {
	names := e.roots
	if el.Parent != "" {
		names = e.els[el.Parent].Kids
	}
	var out []*Element
	for _, n := range names {
		if s := e.els[n]; s != nil && s != el {
			out = append(out, s)
		}
	}
	return out
}

// Shown reports whether an element and all its ancestors are visible.
func (e *Elements) Shown(name string) bool {
	for el := e.els[name]; el != nil; el = e.els[el.Parent] {
		if b, _ := el.Props["hidden"].(bool); b {
			return false
		}
		if el.Parent == "" {
			return true
		}
	}
	return false
}

// Children lists an element's children in layout order ("" the main area's roots).
func (e *Elements) Children(owner ui.Owner, name string) ([]string, error) {
	if name == "" {
		var out []string
		for _, n := range e.roots {
			if e.w.mayTouch(owner, e.els[n].Owner) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	el, err := e.el(owner, name)
	if err != nil {
		return nil, err
	}
	return slices.Clone(el.Kids), nil
}

// Ancestors lists an element's parents, nearest first.
func (e *Elements) Ancestors(owner ui.Owner, name string) ([]string, error) {
	el, err := e.el(owner, name)
	if err != nil {
		return nil, err
	}
	var out []string
	for p := el.Parent; p != ""; p = e.els[p].Parent {
		out = append(out, p)
	}
	return out, nil
}

// --- events ---

// On subscribes fn to an element's event ("*" every event; name "" every element owner may
// see). by groups subscriptions for OffBy (a script, a realm). It returns the subscription's id.
func (e *Elements) On(owner ui.Owner, by, name, event string, fn func(ElementEvent)) (int, error) {
	if name != "" {
		el, err := e.el(owner, name)
		if err != nil {
			return 0, err
		}
		if event != "*" && !el.spec.AcceptsEvent(event) {
			return 0, fmt.Errorf("wm: a %s has no event %q", el.Kind, event)
		}
	}
	e.subN++
	e.subs[e.subN] = &elSub{id: e.subN, owner: owner, by: by, name: name, event: event, fn: fn}
	e.changed() // a label shows it is clickable once something listens
	return e.subN, nil
}

// Off removes a subscription.
func (e *Elements) Off(id int) {
	if _, ok := e.subs[id]; ok {
		delete(e.subs, id)
		e.changed()
	}
}

// OffBy removes every subscription made by by.
func (e *Elements) OffBy(by string) {
	for id, s := range e.subs {
		if s.by == by {
			delete(e.subs, id)
		}
	}
	e.changed()
}

// OffPrefix removes every subscription whose group starts with prefix (a runtime closing).
func (e *Elements) OffPrefix(prefix string) {
	for id, s := range e.subs {
		if strings.HasPrefix(s.by, prefix) {
			delete(e.subs, id)
		}
	}
	e.changed()
}

func (e *Elements) listened(name, event string) bool {
	for _, s := range e.subs {
		if (s.name == name || s.name == "") && (s.event == event || s.event == "*") {
			return true
		}
	}
	return false
}

func (e *Elements) emit(ev ElementEvent) {
	if e.depth > 0 {
		if ev.Name == "change" {
			for i := range e.pending {
				p := &e.pending[i]
				if p.Name == "change" && p.Element == ev.Element && p.By == ev.By {
					p.Props = mergeSorted(p.Props, ev.Props)
					p.Fields = mergeSorted(p.Fields, ev.Fields)
					return
				}
			}
		}
		e.pending = append(e.pending, ev)
		return
	}
	e.deliver(ev)
}

func mergeSorted(a, b []string) []string {
	for _, s := range b {
		if !slices.Contains(a, s) {
			a = append(a, s)
		}
	}
	sort.Strings(a)
	return a
}

func (e *Elements) deliver(ev ElementEvent) {
	ids := make([]int, 0, len(e.subs))
	for id := range e.subs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	owner := ui.Owner("")
	if el := e.els[ev.Element]; el != nil {
		owner = el.Owner
	}
	for _, id := range ids {
		s := e.subs[id]
		if s == nil || (s.name != "" && s.name != ev.Element) || (s.event != ev.Name && s.event != "*") {
			continue
		}
		if s.name == "" && owner != "" && !e.w.mayTouch(s.owner, owner) {
			continue
		}
		s.fn(ev)
	}
}

// Batch runs fn with rendering and change events held back: every change inside it becomes one
// patch per window and one change event per element, after fn returns (also when it fails).
func (e *Elements) Batch(fn func() error) error {
	e.depth++
	defer func() {
		e.depth--
		if e.depth == 0 {
			e.flush()
		}
	}()
	return fn()
}

// Begin and End bracket a batch for a binding that cannot pass a function in (JS's prelude runs
// wpmu.ui.el.batch's function between them). End must follow every Begin.
func (e *Elements) Begin() { e.depth++ }

// End closes a Begin: at the outermost one the windows are patched and the events delivered.
func (e *Elements) End() {
	if e.depth == 0 {
		return
	}
	e.depth--
	if e.depth == 0 {
		e.flush()
	}
}

// flush patches the windows and delivers the events a batch held back.
func (e *Elements) flush() {
	if e.dirty {
		e.render()
	}
	pend := e.pending
	e.pending = nil
	for _, ev := range pend {
		e.deliver(ev)
	}
}

// changed asks for the windows to be brought up to date (now, or at the end of the batch).
func (e *Elements) changed() {
	e.drawNodes() // anim.go
	e.dirty = true
	if e.depth == 0 {
		e.render()
	}
}

// uiEvent is a head's event on one of the elements' nodes ("el:<name>:<event>").
func (e *Elements) uiEvent(_ ui.Owner, ev ui.Event) {
	rest := strings.TrimPrefix(ev.Callback, "el:")
	i := strings.LastIndexByte(rest, ':')
	if i < 0 {
		return
	}
	name, event := rest[:i], rest[i+1:]
	el := e.els[name]
	if el == nil {
		return
	}
	e.HeadEvent(name, event, ev.Value, "")
}

// HeadEvent delivers an event from a head (a click, a submitted line, an editor's change) as the
// user's: value-carrying events update the element first.
func (e *Elements) HeadEvent(name, event string, value ui.Value, head string) {
	el := e.els[name]
	if el == nil {
		return
	}
	if h, ok := headHooks[el.Kind]; ok && h(e, el, event, value) {
		return
	}
	if id, ok := value.(string); ok && event == "menu" && el.spec.Window && strings.HasPrefix(id, "win:") {
		e.windowMenuPick(el, id)
		return
	}
	switch {
	case event == "change" && el.spec.AcceptsEvent("change"):
		if _, ok := el.spec.Prop("value"); ok {
			if nv, err := ui.Norm(value); err == nil {
				if !equalValue(el.Props["value"], nv) {
					el.Props["value"] = nv
					e.emit(ElementEvent{Name: "change", Element: name, Kind: el.Kind, Props: []string{"value"}, Value: nv, Head: head})
				}
				return
			}
		}
	}
	e.emit(ElementEvent{Name: event, Element: name, Kind: el.Kind, Value: value, Head: head})
}

// headHooks handle a kind's head events first (a toggle button flips its state); true when done.
var headHooks = map[string]func(e *Elements, el *Element, event string, value ui.Value) bool{}

func equalValue(a, b ui.Value) bool {
	switch x := a.(type) {
	case map[string]ui.Value:
		y, ok := b.(map[string]ui.Value)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !equalValue(v, w) {
				return false
			}
		}
		return true
	case []ui.Value:
		y, ok := b.([]ui.Value)
		return ok && slices.EqualFunc(x, y, equalValue)
	}
	return a == b
}

// clone of a props map for snapshots
func cloneProps(m map[string]ui.Value) map[string]ui.Value {
	out := make(map[string]ui.Value, len(m))
	maps.Copy(out, m)
	return out
}
