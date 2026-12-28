// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// visible.go: what the player has in view, for the scripts that build the data screens and widgets
// draw (gnext.visible and gnext.on("visible")). A package publishes one document for all of its
// views; with this it builds only the parts that something in view reads.
//
// The answer errs towards more: every binding of a presented layout or widget counts, shown or not
// by its conditions, and collapsed and tabbed widgets count, since a front end may draw them.

import (
	"encoding/json"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

type watcher struct {
	last *gnext.Visibility // what fn was last told
	fn   func(gnext.Visibility)
}

// OnVisible calls fn when what is in view on a session changes, in this World or a later one.
func (e *Engine) OnVisible(session string, fn func(gnext.Visibility)) (cancel func()) {
	l := e.localFor(session)
	x := &watcher{fn: fn}
	l.watchers = append(l.watchers, x)
	return func() {
		l.watchers = slices.DeleteFunc(l.watchers, func(y *watcher) bool { return y == x })
	}
}

// tellVisible calls the watchers that have not heard what is in view now; whether there was one.
func (w *World) tellVisible() bool {
	if len(w.local.watchers) == 0 {
		return false
	}
	v, told := w.Visible(), false
	for _, x := range slices.Clone(w.local.watchers) {
		if x.last != nil && reflect.DeepEqual(*x.last, v) {
			continue
		}
		last := v
		x.last, told = &last, true
		x.fn(v)
	}
	return told
}

// Loaded identifies the files of a presented package: another value once it is loaded again, nil
// when it is not presented. A front end keeps what it made of the files for as long as it is the same.
func (w *World) Loaded(pkg string) any {
	if p := w.pack(pkg); p != nil {
		return p
	}
	return nil
}

// Visible is what the player has in view now.
func (w *World) Visible() gnext.Visibility {
	pr := w.presentation()
	// the text view has nothing to hide: what a window said of the screens is not about it
	hidden := w.hiddenAs == pr.is && pr.is != TextOnly
	v := gnext.Visibility{Shown: !hidden, Reads: map[string][]string{}}
	reads := map[string]map[string]bool{}
	add := func(b gmcpplus.Binding) {
		if reads[b.Pkg] == nil {
			reads[b.Pkg] = map[string]bool{}
		}
		reads[b.Pkg][b.Path] = true
	}
	var use func(u *usage, seen map[string]bool)
	use = func(u *usage, seen map[string]bool) {
		for _, b := range u.binds {
			add(b)
		}
		// a node that names a widget definition reads what the definition reads
		for _, name := range u.widgets {
			if seen[name] {
				continue
			}
			seen[name] = true
			for _, p := range w.packs {
				if d := p.defs[name]; d != nil {
					use(w.usageOf(d, d), seen)
				}
			}
		}
	}
	seen := map[string]bool{}
	if pr.is == Immersive && !hidden {
		for _, r := range pr.regions {
			view, ok := r.pkg.view(r.view)
			if !ok {
				continue
			}
			a, ok := w.e.caps.choose(view, "layout")
			if !ok {
				continue
			}
			if l := r.pkg.layout(a); l != nil {
				v.Screens = append(v.Screens, r.view)
				use(w.usageOf(l, l), seen)
			}
		}
	}
	// a widget in a window of its own stays in view when the screen is hidden
	for _, a := range w.arranged(pr) {
		if hidden && !a.e.is("window") {
			continue
		}
		v.Widgets = append(v.Widgets, a.w.id)
		use(w.usageOf(a.w.pkg.id+"\x00"+a.w.id+"\x00"+a.style.ID, a.style.Root), seen)
	}
	if pr.is == TextOnly {
		for _, panel := range w.panels(pr) {
			add(gmcpplus.Binding{Pkg: panel.Bind})
		}
	} else if !hidden {
		// palettes chosen by a value colour screens and widgets alike
		for _, p := range w.packs {
			for _, l := range p.set.Layouts {
				if l.Palettes != nil && l.Palettes.By != nil {
					add(*l.Palettes.By)
				}
			}
		}
	}
	slices.Sort(v.Screens)
	slices.Sort(v.Widgets)
	for pkg, paths := range reads {
		v.Reads[pkg] = slices.Sorted(maps.Keys(paths))
	}
	return v
}

// usage is what a compiled layout, widget style or definition reads, and the widgets it names.
type usage struct {
	of      any // what it was made from, so that a reloaded package is read again
	binds   []gmcpplus.Binding
	widgets []string
}

var reInBinding = regexp.MustCompile(`\{@([^:{}|]+):([^}|]*)`)

func (w *World) usageOf(key, of any) *usage {
	first := of
	if nodes, ok := of.([]gmcpplus.Node); ok {
		first = nil
		if len(nodes) > 0 {
			first = &nodes[0]
		}
	}
	if u := w.uses[key]; u != nil && u.of == first {
		return u
	}
	u := &usage{of: first}
	bind := func(pkg, path string) {
		// a path made of a value reads the whole of what comes before that
		if i := strings.IndexAny(path, "{$"); i >= 0 {
			path = strings.TrimRight(path[:i], ".")
		}
		u.binds = append(u.binds, gmcpplus.Binding{Pkg: pkg, Path: path})
	}
	var walk func(x any)
	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			if b, ok := x["bind"].(map[string]any); ok {
				if pkg, ok := b["pkg"].(string); ok {
					path, _ := b["path"].(string)
					bind(pkg, path)
				}
			}
			if name, ok := x["w"].(string); ok {
				u.widgets = append(u.widgets, name)
			}
			for _, y := range x {
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		case string:
			for _, m := range reInBinding.FindAllStringSubmatch(x, -1) {
				bind(m[1], m[2])
			}
		}
	}
	var doc any
	if b, err := json.Marshal(of); err == nil && json.Unmarshal(b, &doc) == nil {
		walk(doc)
	} else {
		u.binds = append(u.binds, gmcpplus.Binding{Pkg: "View"}) // unreadable: assume it all
	}
	if w.uses == nil || len(w.uses) > 4096 {
		w.uses = map[any]*usage{}
	}
	w.uses[key] = u
	return u
}
