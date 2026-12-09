// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// Linked packages (SPEC.3 3.2.25): a package may use the data, widgets and code of a package it
// is linked to. Whether two are linked is never decided here: the host says it (Linking), from
// gmcpkg's test of namespace, publisher and declared requirement. A host without Linking shares
// nothing. What a link gives, and no more:
//
//   - published data and definitions, one way (dependent uses dependency), and one UI;
//   - calls into the dependency's running entry, which keep the dependency's rights;
//   - tokens, and for a look package show and Nav.
//
// A look package is a skin, or a linked world package with a <look>: chosen by the place's theme
// or the player's look, and a world one has its code running only while chosen.

import (
	"errors"
	"slices"

	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Linking is what a Host also does when it can link packages.
type Linking interface {
	// Links lists the packages pkg is linked to now, in the order its manifest requires them.
	Links(session, pkg string) []string
	// CallLinked calls a function the running entry of dependency exports, for a layout of pkg.
	// It runs in the dependency's sandbox with its rights. ErrNoFunction when there is none.
	CallLinked(session, pkg, dependency, fn string, args ...any) (any, error)
	// Select says a look package with code of its own became the one in use, or stopped being
	// it: its entry starts afresh, or stops. Its storage stays.
	Select(session, pkg string, on bool)
}

// ReadLinking is what a Host also does when it can say a package reads another publisher's
// package that allows it (gmcpkg Manifest.Buildable, ADR 0001 of the package standard).
type ReadLinking interface {
	// ReadLinks lists the packages pkg may only read now: their published data, widget
	// definitions, tokens and palettes. Never their code, their UI, nor their rights.
	ReadLinks(session, pkg string) []string
}

// startFunction is never called across a link, nor by a layout of a dependent.
const startFunction = "start"

// deps are the presented packages p is linked to, in the order p requires them.
func (w *World) deps(p *pack) []*pack {
	var out []*pack
	for _, id := range p.links {
		if d := w.pack(id); d != nil && d != p && !d.Skin {
			out = append(out, d)
		}
	}
	return out
}

// themed reports a look package: its views and routes apply only while its look is in use.
func (w *World) themed(p *pack) bool {
	return p.Skin || p.set.GMCP.Look != nil && len(w.deps(p)) > 0
}

// yields reports a world package that declares a look and is not linked: an ordinary package
// whose routes never take a region that another package routes.
func (w *World) yields(p *pack) bool {
	return !p.Skin && p.set.GMCP.Look != nil && len(w.deps(p)) == 0
}

// active reports whether a package's views, widgets, panels and subscriptions apply now.
func (w *World) active(p *pack) bool { return !w.themed(p) || w.look() == p }

// linkedLook reports a look package that is linked, whose show and Nav reach its dependency's
// views after its own.
func (w *World) linkedLook(p *pack) bool {
	return p.set.GMCP.Look != nil && len(w.deps(p)) > 0
}

// viewOwner is whose view a show of name means in a screen of p. In a linked look package it
// is the first of the package and its dependencies whose own routes give the view here.
func (w *World) viewOwner(p, nav *pack, name string) *pack {
	if w.linkedLook(p) {
		for _, o := range append([]*pack{p}, w.deps(p)...) {
			if _, ok := o.view(name); ok && w.atPlaces(o)[name] {
				return o
			}
		}
		return p
	}
	if p.Skin && nav != nil {
		return nav
	}
	return p
}

// relink asks the host again what is linked. It reports whether anything changed.
func (w *World) relink() bool {
	l, ok := w.e.host.(Linking)
	if !ok {
		return false
	}
	changed := false
	for _, p := range w.packs {
		now := l.Links(w.session, p.id)
		var reads []string
		if rl, ok := w.e.host.(ReadLinking); ok {
			reads = rl.ReadLinks(w.session, p.id)
		}
		if !slices.Equal(reads, p.reads) {
			p.reads, changed = reads, true
		}
		now = append(slices.Clone(now), reads...)
		if !slices.Equal(now, p.links) {
			// a world look package that lost its link is an ordinary package: its code runs
			if len(now) == 0 && !p.Skin && p.set.GMCP.Look != nil && len(p.links) > 0 {
				p.unlinked = true
			}
			p.links, changed = now, true
		}
	}
	return changed
}

// Relink follows a change to what is installed, trusted or switched on, or to developer mode.
func (w *World) Relink() {
	if w.relink() {
		w.recheck()
		w.changed()
		w.notifyLocal("", NavPackage)
		w.flush()
	}
}

// recheck runs the install-time check of the packages whose dependencies are now all here.
func (w *World) recheck() {
	for _, p := range w.packs {
		if p.unchecked && !slices.ContainsFunc(p.links, func(id string) bool { return w.pack(id) == nil }) {
			p.unchecked = false
			w.check(p)
		}
	}
}

// reselect starts the code of the look package now in use and stops that of the one before.
func (w *World) reselect() {
	l, ok := w.e.host.(Linking)
	if !ok || w.selecting {
		return
	}
	w.selecting = true
	defer func() { w.selecting = false }()
	for _, p := range w.packs {
		if p.unlinked {
			p.unlinked = false
			if w.selected == p.id {
				w.selected = "" // it goes on running
			}
			l.Select(w.session, p.id, true)
		}
	}
	for range 4 { // a start may itself change the look
		want := ""
		if !w.offline {
			if p := w.look(); p != nil && !p.Skin {
				want = p.id
			}
		}
		if want == w.selected {
			return
		}
		old := w.selected
		w.selected = want
		if old != "" {
			w.stopped(old)
			l.Select(w.session, old, false)
		}
		if want != "" {
			l.Select(w.session, want, true)
		}
	}
}

// stopped forgets what a look package's code had in the session: its published data.
func (w *World) stopped(id string) {
	delete(w.published, id)
	w.queue = slices.DeleteFunc(w.queue, func(p publish) bool { return p.pkg == id })
}

// deselect stops the code of the look package in use (the connection ends).
func (w *World) deselect() {
	if l, ok := w.e.host.(Linking); ok && w.selected != "" {
		id := w.selected
		w.selected = ""
		w.stopped(id)
		l.Select(w.session, id, false)
	}
}

// ---------------------------------------------------------------- data

// uiOwner is whose UI document a package uses: its dependency's when it is linked to exactly
// one, which is linked to none itself (a dependency of a dependency is not linked through it).
func (w *World) uiOwner(id string) string {
	if p := w.pack(id); p != nil {
		d := slices.DeleteFunc(w.deps(p), func(x *pack) bool { return slices.Contains(p.reads, x.id) }) // no UI is shared across publishers
		if len(d) == 1 && len(w.deps(d[0])) == 0 {
			return d[0].id
		}
	}
	return id
}

// publishedFor is a published document as a package reads it: its own, else a dependency's.
func (w *World) publishedFor(id, name string) (any, bool) {
	if d, ok := w.published[id][name]; ok {
		return d, true
	}
	if p := w.pack(id); p != nil {
		for _, dep := range w.deps(p) {
			if d, ok := w.published[dep.id][name]; ok {
				return d, true
			}
		}
	}
	return nil, false
}

// sees reports whether a change of the local package name of owner changes what id reads.
func (w *World) sees(id, owner, name string) bool {
	switch {
	case owner == "":
		return true
	case name == UIPackage:
		return w.uiOwner(id) == owner
	case id == owner:
		return true
	case name == NavPackage || name == PlacePackage:
		return false
	}
	if _, own := w.published[id][name]; own {
		return false
	}
	p := w.pack(id)
	return p != nil && slices.ContainsFunc(w.deps(p), func(d *pack) bool { return d.id == owner })
}

// ---------------------------------------------------------------- definitions and functions

// def finds a widget definition for a package: its own, else a dependency's. owner is whose
// files and functions it uses.
func (w *World) def(p *pack, id string) (d *gmcpplus.Def, owner *pack) {
	if d := p.defs[id]; d != nil {
		return d, p
	}
	for _, dep := range w.deps(p) {
		if d := dep.defs[id]; d != nil {
			return d, dep
		}
	}
	return nil, nil
}

// invoke calls a function a layout or definition of p names: p's own export, else a
// dependency's. The name always comes from a packaged file, never from data.
func (w *World) invoke(p *pack, name string, args []any) (any, error) {
	deps := w.deps(p)
	if name == startFunction && len(deps) > 0 {
		return nil, ErrNoFunction
	}
	last := error(ErrNoFunction)
	if !p.Skin {
		v, err := w.e.host.Call(w.session, p.id, name, args...)
		if err == nil || len(deps) == 0 || !errors.Is(err, ErrNoFunction) && !errors.Is(err, mpkg.ErrNotRunning) {
			return v, err
		}
		last = err // its own code may still be starting
	}
	l, ok := w.e.host.(Linking)
	if !ok {
		return nil, ErrNoFunction
	}
	for _, d := range deps {
		if slices.Contains(p.reads, d.id) {
			continue // a read-only link shares no code
		}
		v, err := l.CallLinked(w.session, p.id, d.id, name, args...)
		if err == nil || !errors.Is(err, ErrNoFunction) && !errors.Is(err, mpkg.ErrNotRunning) {
			return v, err
		}
		if errors.Is(err, mpkg.ErrNotRunning) {
			last = err // still starting: not missing
		}
	}
	return nil, last
}

// ---------------------------------------------------------------- tokens

// layer is the tokens one layout declares now, and those it marks edge="true".
type layer struct {
	tokens map[string]string
	edge   []string
}

// carried is what a screen of pkg takes from other layouts: under what its own layout declares,
// and over it (SPEC.3 3.2.25, tokens and palettes). frame is the package whose slot the screen
// is drawn in, nil when it is not in one.
func (w *World) carried(regions map[string]routed, p, frame *pack) (under, over []layer) {
	var dependent *pack
	switch {
	case len(w.deps(p)) > 0:
		dependent = p
	case frame != nil && slices.Contains(w.deps(frame), p):
		dependent = frame
	default:
		return nil, nil
	}
	deps := w.deps(dependent)
	for _, d := range slices.Backward(deps) { // the first required wins
		if l, ok := w.chromeOf(d); ok {
			under = append(under, l)
		}
	}
	if r, ok := regions[RegionChrome]; ok && r.pkg == dependent {
		if l, ok := w.layerOf(dependent, r.view, r.place); ok {
			if p == dependent {
				under = append(under, l)
			} else {
				over = append(over, l)
			}
		}
	}
	return under, over
}

// chromeOf is the layer of the view a package's own routes give chrome here, shown or not.
func (w *World) chromeOf(p *pack) (layer, bool) {
	into := map[string]routed{}
	w.match(p, into, map[string][2]int{})
	r, ok := into[RegionChrome]
	if !ok {
		return layer{}, false
	}
	return w.layerOf(p, r.view, r.place)
}

func (w *World) layerOf(p *pack, view string, place placeOf) (layer, bool) {
	v, ok := p.view(view)
	if !ok {
		return layer{}, false
	}
	a, ok := w.e.caps.choose(v, "layout")
	if !ok {
		return layer{}, false
	}
	l := p.layout(a)
	if l == nil {
		return layer{}, false
	}
	was := w.drawPlace
	w.drawPlace = place
	defer func() { w.drawPlace = was }()
	sc := scope{w: w, pkg: p, reads: v.Reads}
	t, edge := tokens(l, &sc)
	return layer{t, edge}, true
}

// stack puts a layout's own tokens between what it takes from under and from over.
func stack(under []layer, own layer, over []layer) (map[string]string, []string) {
	if len(under)+len(over) == 0 {
		return own.tokens, own.edge
	}
	out, marked := map[string]string{}, map[string]bool{}
	for _, l := range slices.Concat(under, []layer{own}, over) {
		for k, v := range l.tokens {
			out[k], marked[k] = v, slices.Contains(l.edge, k)
		}
	}
	var edge []string
	for k, m := range marked {
		if m {
			edge = append(edge, k)
		}
	}
	slices.Sort(edge)
	return out, edge
}

// chromeData are the data packages that choose the palettes carried from dependencies' chrome
// layouts, which count whether those are shown or not.
func (w *World) chromeData(p *pack) []string {
	var out []string
	for _, d := range w.deps(p) {
		into := map[string]routed{}
		w.match(d, into, map[string][2]int{})
		r, ok := into[RegionChrome]
		if !ok {
			continue
		}
		v, ok := d.view(r.view)
		if !ok {
			continue
		}
		a, ok := w.e.caps.choose(v, "layout")
		if !ok {
			continue
		}
		if l := d.layout(a); l != nil && l.Palettes != nil && l.Palettes.By != nil && slices.Contains(v.Reads, l.Palettes.By.Pkg) {
			out = append(out, l.Palettes.By.Pkg)
		}
	}
	return out
}

// ---------------------------------------------------------------- on-finish

type finish struct {
	pkg string
	fn  string
}

// Finished runs the on-finish function of a transition of a screen in the last Model: region is
// the screen's, ref the transition's. A front end that animates calls it when the transition
// ends. It reports whether there was such a function.
func (w *World) Finished(region, ref string) bool {
	f, ok := w.finishes[region+"\x00"+ref]
	if !ok {
		return false
	}
	p := w.pack(f.pkg)
	if p == nil {
		return false
	}
	s := &scope{w: w, pkg: p}
	s.call(f.fn, ref)
	w.flush()
	return true
}
