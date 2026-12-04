// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"bytes"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// The item tree: the world's permanent items live in an itemtree.Tree (pkg/itemtree, the Client
// API), the player's own (owner itemtree.OwnerProfile, saved with the profile) and each package's
// (owner pkg:<name>, under a folder named after the package, as Mudlet's XMLimport puts them).
// The layer keeps its running state for each item in a pitem (Item.Runtime) and a mirror of the
// tree's shape in pitems, brought up to date by the tree's Watch: whoever changes the tree (a
// perm* function, a package load, the native wpmu.items API), the layer builds, links, arms and
// drops the running items.

// ProfileDir is where the profile is saved, under /profile (Mudlet's <profile>/current).
const ProfileDir = "current"

// Items is the world's item tree (the host's when it gave one in Options.Items).
func (m *Layer) Items() *itemtree.Tree { return m.items.tree }

// setupTree (re)starts the tree at Install, before the library loads: a tree the host gave keeps
// the player's items (their running state is built again by loadTree) and loses the packages'
// (the package manager loads them again); the layer's own starts empty.
func (m *Layer) setupTree() {
	if m.items.cancel != nil {
		m.items.cancel()
	}
	t := m.opts.Items
	if t == nil {
		t = itemtree.New()
	}
	m.items = items{tree: t}
	t.Alloc = nil
	for _, k := range itemtree.Kinds {
		for _, it := range append([]*itemtree.Item(nil), t.Roots(k)...) {
			if it.Owner != itemtree.OwnerProfile {
				t.Remove(it)
				continue
			}
			it.Walk(func(c *itemtree.Item) {
				c.Runtime = nil
				m.items.bumpID(c.Kind, c.ID)
			})
		}
	}
	t.Alloc = m.allocID
}

// loadTree builds the player's items once the library has loaded (read from the newest saved
// profile when the tree has none), runs their scripts and starts their timers, as Mudlet does when
// a profile loads.
func (m *Layer) loadTree() {
	t := m.items.tree
	m.syncIDs()
	m.items.cancel = t.Watch(m.treeChanged)
	n := 0
	for _, k := range itemtree.Kinds {
		for _, it := range t.Roots(k) {
			n++
			m.treeChanged(itemtree.Change{Op: itemtree.Added, Item: it})
		}
	}
	if n == 0 {
		m.loadProfileItems()
	}
	m.items.dirty = false
	if errs := m.runScripts(m.items.scripts, m.opts.World); len(errs) > 0 {
		m.r.Logf(lua.LogError, "mudlet", "profile scripts: %s", strings.Join(errs, "; "))
	}
	m.armTimers(m.items.timers)
}

// allocID is the tree's id series: the same counters the temporary items take theirs from, as
// one Mudlet unit numbers its temporary and permanent items in one series.
func (m *Layer) allocID(kind string) int {
	switch kind {
	case itemtree.KindTrigger:
		m.nextTrig++
		return m.nextTrig
	case itemtree.KindAlias:
		m.nextAlias++
		return m.nextAlias
	case itemtree.KindTimer:
		m.nextTimer++
		return m.nextTimer
	case itemtree.KindKey:
		m.nextKey++
		return m.nextKey
	}
	if m.items.next == nil {
		m.items.next = map[string]int{}
	}
	m.items.next[kind]++
	return m.items.next[kind]
}

// bumpID keeps the id series past an id a host tree already holds.
func (it *items) bumpID(kind string, id int) {
	if it.seen == nil {
		it.seen = map[string]int{}
	}
	it.seen[kind] = max(it.seen[kind], id)
}

func (m *Layer) syncIDs() {
	for k, id := range m.items.seen {
		switch k {
		case itemtree.KindTrigger:
			m.nextTrig = max(m.nextTrig, id)
		case itemtree.KindAlias:
			m.nextAlias = max(m.nextAlias, id)
		case itemtree.KindTimer:
			m.nextTimer = max(m.nextTimer, id)
		case itemtree.KindKey:
			m.nextKey = max(m.nextKey, id)
		default:
			if m.items.next == nil {
				m.items.next = map[string]int{}
			}
			m.items.next[k] = max(m.items.next[k], id)
		}
	}
	m.items.seen = nil
}

// rootsOf is the mirror of a kind's top items.
func (m *Layer) rootsOf(kind string) *[]*pitem {
	switch kind {
	case itemtree.KindTrigger:
		return &m.items.trigs
	case itemtree.KindAlias:
		return &m.items.aliases
	case itemtree.KindTimer:
		return &m.items.timers
	case itemtree.KindKey, "keybind":
		return &m.items.keys
	case itemtree.KindAction:
		return &m.items.buttons
	case itemtree.KindScript:
		return &m.items.scripts
	}
	return nil
}

// rt is an item's running state (nil for an item that is not in the tree).
func rt(it *itemtree.Item) *pitem {
	if it == nil {
		return nil
	}
	p, _ := it.Runtime.(*pitem)
	return p
}

// treeChanged keeps the running items in step with the tree.
func (m *Layer) treeChanged(c itemtree.Change) {
	it := c.Item
	switch c.Op {
	case itemtree.Added:
		if rt(it) != nil {
			return
		}
		parent := rt(it.Parent)
		p := m.build(it, parent, m.items.errs)
		if parent != nil {
			parent.children = append(parent.children, p)
		} else if l := m.rootsOf(it.Kind); l != nil {
			*l = append(*l, p)
		}
		if it.Kind == itemtree.KindAction {
			m.markDirty()
		}
		m.items.dirty = m.items.dirty || it.Owner == itemtree.OwnerProfile
	case itemtree.Removed:
		p := rt(it)
		if p == nil {
			return
		}
		p.walk(func(c *pitem) {
			c.removed = true
			c.stop()
			c.it.Runtime = nil
		})
		if p.parent != nil {
			p.parent.children = withoutP(p.parent.children, p)
		} else if l := m.rootsOf(it.Kind); l != nil {
			*l = withoutP(*l, p)
		}
		if it.Kind == itemtree.KindAction {
			m.markDirty()
		}
		m.items.dirty = m.items.dirty || it.Owner == itemtree.OwnerProfile
	case itemtree.Changed:
		if p := rt(it); p != nil {
			var errs []string
			m.compileItem(p, &errs)
			if it.Kind == itemtree.KindTimer {
				m.timerSet(p, it.Active)
			}
			if it.Kind == itemtree.KindAction {
				m.markDirty()
			}
		}
		m.items.dirty = m.items.dirty || it.Owner == itemtree.OwnerProfile
	}
	if m.items.dirty && !m.items.saveQueued {
		m.queueProfileSave()
	}
	if it.Owner != itemtree.OwnerProfile {
		m.moduleTouched(it.Owner)
	}
}

func withoutP(l []*pitem, p *pitem) []*pitem {
	out := l[:0]
	for _, x := range l {
		if x != p {
			out = append(out, x)
		}
	}
	for i := len(out); i < len(l); i++ {
		l[i] = nil
	}
	return out
}

// addItem puts it into the tree under parent (nil: at the top) and answers its running state;
// compile errors are added to errs.
func (m *Layer) addItem(parent *pitem, it *itemtree.Item, errs *[]string) *pitem {
	prev := m.items.errs
	m.items.errs = errs
	defer func() { m.items.errs = prev }()
	var pi *itemtree.Item
	if parent != nil {
		pi = parent.it
	}
	m.items.tree.Add(pi, it)
	return rt(it)
}

// ---------------------------------------------------------------- the profile

// profileItems is the player's own items by kind, for saving.
func (m *Layer) profileItems() map[string][]*itemtree.Item {
	out := map[string][]*itemtree.Item{}
	for _, k := range itemtree.Kinds {
		for _, it := range m.items.tree.Roots(k) {
			if it.Owner == itemtree.OwnerProfile && !it.Temp {
				out[k] = append(out[k], it)
			}
		}
	}
	return out
}

// saveProfileTo writes the player's own items as a Mudlet profile document to a /profile path.
func (m *Layer) saveProfileTo(p string) error {
	f, rel, err := m.resolveW(p)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	keep := func(it *itemtree.Item) bool { return it.Owner == itemtree.OwnerProfile && !it.Temp }
	if err := itemtree.WriteXML(&b, m.profileItems(), keep); err != nil {
		return err
	}
	if dir := path.Dir(rel); dir != "." && dir != "" {
		mkdirAll(f, dir)
	}
	return f.WriteFile(rel, b.Bytes())
}

type mkdirer interface{ Mkdir(string) error }

func mkdirAll(f mkdirer, dir string) {
	parts := strings.Split(dir, "/")
	for i := range parts {
		_ = f.Mkdir(strings.Join(parts[:i+1], "/"))
	}
}

// profileSaveName is the file a save without a name gets, as Mudlet names them
// (yyyy-MM-dd#HH-mm-ss.xml).
func (m *Layer) profileSaveName() string {
	return m.r.Clock().Now().Format("2006-01-02#15-04-05") + ".xml"
}

// queueProfileSave saves the player's items shortly after a change (the profile's autosave): one
// file per session, written again on each later change.
func (m *Layer) queueProfileSave() {
	if m.opts.Home == nil || m.r == nil {
		return
	}
	m.items.saveQueued = true
	gen := m.gen
	m.r.Host().Schedule(autosaveDelay, func() {
		if m.gen != gen {
			return
		}
		m.items.saveQueued = false
		if !m.items.dirty {
			return
		}
		m.items.dirty = false
		if m.items.autosave == "" {
			m.items.autosave = HomeDir + "/" + ProfileDir + "/" + m.profileSaveName()
		}
		if err := m.saveProfileTo(m.items.autosave); err != nil {
			m.r.Logf(lua.LogError, "mudlet", "saving the profile's items: %v", err)
		}
	})
}

// loadProfileItems reads the player's own items from the newest document in /profile/current
// (a Mudlet profile's too). Items a package brought (packageName set) are left to the package
// manager, which loads the packages from their own documents.
func (m *Layer) loadProfileItems() {
	if m.opts.Home == nil {
		return
	}
	ents, err := m.opts.Home.ReadDir(ProfileDir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".xml") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return
	}
	sort.Strings(names)
	name := names[len(names)-1]
	b, err := m.opts.Home.ReadFile(ProfileDir + "/" + name)
	if err != nil {
		return
	}
	d, err := mpkg.Parse(bytes.NewReader(b))
	if err != nil {
		m.r.Logf(lua.LogError, "mudlet", "reading the profile's items from %s: %v", name, err)
		return
	}
	var errs []string
	for _, l := range [][]*itemtree.Item{d.Triggers, d.Timers, d.Aliases, d.Buttons, d.Scripts, d.Keys} {
		for _, it := range l {
			if it.PackageName != "" {
				continue
			}
			m.addItem(nil, it, &errs)
		}
	}
	m.items.dirty = false
	if len(errs) > 0 {
		m.r.Logf(lua.LogError, "mudlet", "profile items that did not compile: %s", strings.Join(errs, "; "))
	}
	m.items.autosave = HomeDir + "/" + ProfileDir + "/" + name
}

// packageFolders wraps a package's items of each kind in a folder named after the package, as
// Mudlet's XMLimport does (kinds the package has none of get none).
func packageFolders(name, owner string, docs []*mpkg.Doc) []*itemtree.Item {
	var out []*itemtree.Item
	for _, k := range itemtree.Kinds {
		var kids []*itemtree.Item
		for _, d := range docs {
			switch k {
			case itemtree.KindTrigger:
				kids = append(kids, d.Triggers...)
			case itemtree.KindTimer:
				kids = append(kids, d.Timers...)
			case itemtree.KindAlias:
				kids = append(kids, d.Aliases...)
			case itemtree.KindAction:
				kids = append(kids, d.Buttons...)
			case itemtree.KindScript:
				kids = append(kids, d.Scripts...)
			case itemtree.KindKey:
				kids = append(kids, d.Keys...)
			}
		}
		if len(kids) == 0 {
			continue
		}
		out = append(out, &itemtree.Item{Kind: k, Name: name, PackageName: name, Folder: true, Active: true, Owner: owner,
			Children: kids})
	}
	return out
}

// isPackageFolder: a package's own folder at the top of a tree.
func isPackageFolder(it *itemtree.Item) bool {
	return it.Parent == nil && it.Folder && it.PackageName != "" && it.PackageName == it.Name
}

var _ = fmt.Sprint
