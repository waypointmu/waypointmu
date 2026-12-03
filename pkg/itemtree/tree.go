// SPDX-License-Identifier: GPL-3.0-or-later

// Package itemtree is a world's persistent script items: the triggers, aliases, timers, keys,
// buttons and scripts the player made (the profile's own tree) and the ones each package brought,
// in trees of groups (folders), as Mudlet keeps them. It is the Client API capability under
// Mudlet's permanent items (permAlias, permSubstringTrigger, findItems, ancestors, ...), the
// native wpmu.items API and the package manager's documents (pkg/mpkg parses them into Items).
//
// A Tree is the model only: structure, ids, names, the player's switches and what each item does.
// Running the items (matching lines, arming timers) is the language layer's: it keeps its own
// state per item in Item.Runtime and hears every change through Watch. A Tree is not safe for
// concurrent use: it belongs to its world's loop.
package itemtree

import (
	"sort"
	"strings"
	"time"
)

// Item kinds (Mudlet's units).
const (
	KindTrigger = "trigger"
	KindTimer   = "timer"
	KindAlias   = "alias"
	KindAction  = "button"
	KindScript  = "script"
	KindKey     = "key"
)

// Kinds lists the kinds in Mudlet's order (the order of a profile document's packages).
var Kinds = []string{KindTrigger, KindTimer, KindAlias, KindAction, KindScript, KindKey}

// Trigger pattern types (Mudlet's TTrigger REGEX_* values, the regexCodePropertyList entries).
const (
	PatSubstring  = 0
	PatRegex      = 1
	PatBegin      = 2
	PatExact      = 3
	PatLua        = 4
	PatLineSpacer = 5
	PatColor      = 6
	PatPrompt     = 7
)

// OwnerProfile owns the player's own items (the profile's tree, saved with the profile). A
// package's items are owned by "pkg:<name>".
const OwnerProfile = "profile"

// Pattern is one entry of a trigger's pattern list.
type Pattern struct {
	Type int
	Text string
}

// Item is one trigger, timer, alias, button, script or key, or a group (folder) of them, with its
// children in order. The fields from Kind to Columns are what a Mudlet document says about it;
// ID, Parent, Owner and Runtime are given when it joins a Tree.
type Item struct {
	Kind   string
	Name   string
	Script string
	// Command is sent to the game when the item fires (mCommand / command); for a button it is
	// commandButtonUp.
	Command string
	// Active is the player's switch (Mudlet's isActive attribute, mUserActiveState).
	Active bool
	Folder bool
	// PackageName is Mudlet's packageName element: the package a profile document's item came
	// with ("" for the player's own).
	PackageName string

	// triggers
	Patterns   []Pattern
	Multiline  bool // an AND trigger: every pattern within Delta lines
	Delta      int  // conditonLineDelta
	StayOpen   int  // mStayOpen: lines a chain stays open after its head fires
	Filter     bool // isFilterTrigger: children see only the match
	PerlG      bool // isPerlSlashGOption: every match on the line
	Colorizer  bool // isColorizerTrigger: highlight the match with Fg/Bg
	Fg, Bg     string
	Sound      bool
	SoundFile  string
	ColorFg    string // colorTriggerFgColor (only for the colour flags; patterns carry the codes)
	ColorBg    string
	ColorFlags bool // isColorTrigger

	// aliases
	Regex string

	// timers
	Interval time.Duration // time hh:mm:ss.zzz
	Offset   bool          // isOffsetTimer: fires Interval after its parent fires
	Temp     bool          // isTempTimer / isTempTrigger

	// scripts
	Handlers []string // eventHandlerList

	// keys (Qt key code and modifier flags)
	KeyCode int
	KeyMods int

	// buttons (ActionPackage)
	ButtonDown  string // commandButtonDown
	CSS         string
	Icon        string
	Push        bool // isPushButton: a toggle
	Flat        bool
	State       bool // mButtonState: pushed down
	Orientation int  // 0 horizontal, 1 vertical (toolbars)
	Location    int  // Mudlet: 0 top, 2 left, 3 right, 4 floating
	Columns     int

	Children []*Item

	// ID is the item's number, unique among the items of its kind (and the host's temporary
	// items of that kind, when the host takes their ids from Tree.NextID).
	ID int
	// Parent is the group the item is in (nil at the top of its tree).
	Parent *Item
	// Owner is who the item belongs to: OwnerProfile, or "pkg:<name>".
	Owner string
	// Runtime is the running layer's own state for the item (compiled code, timers); nil until
	// it builds it.
	Runtime any
}

// Ancestors lists the groups above it, nearest first (Mudlet's getAncestorList).
func (it *Item) Ancestors() []*Item {
	var out []*Item
	for p := it.Parent; p != nil; p = p.Parent {
		out = append(out, p)
	}
	return out
}

// AncestorsActive reports whether every group above it is switched on (Tree::ancestorsActive on
// the player's switches; a layer that also knows which items failed to compile asks its own).
func (it *Item) AncestorsActive() bool {
	for p := it.Parent; p != nil; p = p.Parent {
		if !p.Active {
			return false
		}
	}
	return true
}

// Walk calls f for it and every item below it, in tree order.
func (it *Item) Walk(f func(*Item)) {
	f(it)
	for _, c := range it.Children {
		c.Walk(f)
	}
}

// Op says what changed.
type Op int

const (
	// Added: the item and everything below it joined the tree.
	Added Op = iota
	// Removed: the item and everything below it left the tree.
	Removed
	// Changed: something about the item changed (its switch, its script, ...).
	Changed
)

// Change is one change to a tree, as Watch reports it.
type Change struct {
	Op   Op
	Item *Item
}

// Tree is a world's item trees, one per kind.
type Tree struct {
	roots   map[string][]*Item
	byID    map[string]map[int]*Item
	next    map[string]int
	watches map[int]func(Change)
	nextW   int

	// Alloc, when set, hands out ids instead of the tree's own counters, so that a host's
	// temporary items (which Mudlet numbers in the same series) never share an id with an item
	// of the tree.
	Alloc func(kind string) int
}

// New makes an empty tree.
func New() *Tree {
	return &Tree{roots: map[string][]*Item{}, byID: map[string]map[int]*Item{}, next: map[string]int{}, watches: map[int]func(Change){}}
}

// NextID hands out the next id of a kind.
func (t *Tree) NextID(kind string) int {
	if t.Alloc != nil {
		return t.Alloc(kind)
	}
	t.next[kind]++
	return t.next[kind]
}

// Watch calls f after every change; cancel stops it.
func (t *Tree) Watch(f func(Change)) (cancel func()) {
	t.nextW++
	id := t.nextW
	t.watches[id] = f
	return func() { delete(t.watches, id) }
}

func (t *Tree) tell(op Op, it *Item) {
	if len(t.watches) == 0 {
		return
	}
	ids := make([]int, 0, len(t.watches))
	for id := range t.watches {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if f := t.watches[id]; f != nil {
			f(Change{Op: op, Item: it})
		}
	}
}

// Changed tells the watchers that something about it changed (a caller that edits an item's
// fields calls it).
func (t *Tree) Changed(it *Item) { t.tell(Changed, it) }

// Add puts it (with its children) at the end of parent's children, or at the top of its kind's
// tree when parent is nil. Every item that has no id gets one; an empty Owner is the parent's
// (OwnerProfile at the top).
func (t *Tree) Add(parent, it *Item) {
	if parent != nil {
		it.Kind = parent.Kind
	}
	t.attach(it, parent)
	if parent == nil {
		t.roots[it.Kind] = append(t.roots[it.Kind], it)
	} else {
		parent.Children = append(parent.Children, it)
	}
	t.tell(Added, it)
}

func (t *Tree) attach(it, parent *Item) {
	it.Parent = parent
	if parent != nil {
		it.Kind = parent.Kind
		if it.Owner == "" {
			it.Owner = parent.Owner
		}
	}
	if it.Owner == "" {
		it.Owner = OwnerProfile
	}
	if it.ID <= 0 || t.byID[it.Kind][it.ID] != nil {
		it.ID = t.NextID(it.Kind)
	}
	if t.byID[it.Kind] == nil {
		t.byID[it.Kind] = map[int]*Item{}
	}
	t.byID[it.Kind][it.ID] = it
	for _, c := range it.Children {
		t.attach(c, it)
	}
}

// Remove takes it (with everything below it) out of the tree.
func (t *Tree) Remove(it *Item) {
	if it == nil || t.byID[it.Kind][it.ID] != it {
		return
	}
	if p := it.Parent; p != nil {
		p.Children = without(p.Children, it)
	} else {
		t.roots[it.Kind] = without(t.roots[it.Kind], it)
	}
	it.Walk(func(c *Item) { delete(t.byID[c.Kind], c.ID) })
	t.tell(Removed, it)
}

func without(l []*Item, it *Item) []*Item {
	out := l[:0]
	for _, x := range l {
		if x != it {
			out = append(out, x)
		}
	}
	for i := len(out); i < len(l); i++ {
		l[i] = nil
	}
	return out
}

// RemoveOwner takes every item owner has out of the tree (a package uninstalled or disabled).
// Items of other owners inside its groups go with them, as they go with a Mudlet package's
// folders.
func (t *Tree) RemoveOwner(owner string) {
	for _, k := range Kinds {
		var gone []*Item
		for _, it := range t.roots[k] {
			it.Walk(func(c *Item) {
				if c.Owner == owner && (c.Parent == nil || c.Parent.Owner != owner) {
					gone = append(gone, c)
				}
			})
		}
		for _, it := range gone {
			t.Remove(it)
		}
	}
}

// Roots is the top of a kind's tree (the slice is the tree's own: do not change it).
func (t *Tree) Roots(kind string) []*Item { return t.roots[kind] }

// Get finds an item by kind and id.
func (t *Tree) Get(kind string, id int) *Item { return t.byID[kind][id] }

// Walk calls f for every item of a kind in tree order.
func (t *Tree) Walk(kind string, f func(*Item)) {
	for _, it := range append([]*Item(nil), t.roots[kind]...) {
		it.Walk(f)
	}
}

// Named lists the items of a kind called name, in tree order.
func (t *Tree) Named(kind, name string) []*Item {
	var out []*Item
	t.Walk(kind, func(it *Item) {
		if it.Name == name {
			out = append(out, it)
		}
	})
	return out
}

// Newest is the item of a kind called name made last (the one Mudlet's name lookup table
// answers first: the parent perm* functions put a new item in), nil when there is none.
func (t *Tree) Newest(kind, name string) *Item {
	var best *Item
	for _, it := range t.byID[kind] {
		if it.Name == name && (best == nil || it.ID > best.ID) {
			best = it
		}
	}
	return best
}

// Find lists the ids of the items of a kind whose name is name (exact) or holds it, optionally
// ignoring case, in id order (Mudlet's findItems).
func (t *Tree) Find(kind, name string, exact, caseSensitive bool) []int {
	match := func(s string) bool {
		if !caseSensitive {
			s, name := strings.ToLower(s), strings.ToLower(name)
			if exact {
				return s == name
			}
			return strings.Contains(s, name)
		}
		if exact {
			return s == name
		}
		return strings.Contains(s, name)
	}
	var out []int
	for id, it := range t.byID[kind] {
		if match(it.Name) {
			out = append(out, id)
		}
	}
	sort.Ints(out)
	return out
}

// Owned lists the top items of a kind that owner has (an item of owner's inside another owner's
// group is listed too), in tree order.
func (t *Tree) Owned(kind, owner string) []*Item {
	var out []*Item
	t.Walk(kind, func(it *Item) {
		if it.Owner == owner && (it.Parent == nil || it.Parent.Owner != owner) {
			out = append(out, it)
		}
	})
	return out
}

// Count is how many items of a kind there are and how many are switched on, with the groups above
// them.
func (t *Tree) Count(kind string) (total, active int) {
	t.Walk(kind, func(it *Item) {
		total++
		if it.Active && it.AncestorsActive() {
			active++
		}
	})
	return total, active
}
