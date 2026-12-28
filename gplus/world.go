// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// World is the presentation state of one connection.
type World struct {
	e             *Engine
	session, name string
	origin        string // the host:port connected to
	packs         []*pack
	places        []gnext.Place
	screenShown   bool // the window said the player sees the screen or widgets
	everShown     bool
	hiddenAs      string // the presentation the window said is hidden; "": none
	uses          map[any]*usage
	sent          map[string]sentDoc // by package \x00 name (publish)
	data          map[string]any
	ui            map[string]map[string]any // per package
	published     map[string]map[string]any // package -> name -> document
	shows         map[string]shown          // region -> what show put there, until the next place change
	subs          map[string]bool           // what the engine asked the game for
	choices       *Choices
	editKind      bool
	dismissed     map[string]bool
	reported      map[string]bool
	pending       map[string][]Report
	local         *local // the session's listeners (engine.go)
	targets       map[string]*target
	values        map[string]any // last values of nodes with on-change
	rev           uint64
	dirty         bool
	busy          bool      // a model is being built or listeners run: publishes wait
	queue         []publish // those that wait
	drawPlace     gnext.Place
	loadErr       error
	raised        bool // a script raised the textport
	// linked packages (link.go)
	selected  string // the look package whose code was asked to run
	selecting bool
	offline   bool // disconnected: no look's code runs
	finishes  map[string]finish
	// what the game does not serve now (avail.go)
	refused   map[string]string // data package -> why
	confirmed map[string]bool   // data packages GNext.Subscribed listed
	blocked   map[string]string // verb -> why
}

type shown struct {
	pkg  *pack
	view string
}

type listener struct {
	id int
	fn func(doc any)
}

type publish struct {
	pkg, name string
	doc       any
}

// Session and Name identify the world.
func (w *World) Session() string { return w.session }
func (w *World) Name() string    { return w.name }

// ChoicesError says why the choices file could not be read as it was ("" it could). A damaged
// file has been kept aside and a fresh one started.
func (w *World) ChoicesError() error { return w.loadErr }

func (w *World) pack(id string) *pack {
	for _, p := range w.packs {
		if p.id == id {
			return p
		}
	}
	return nil
}

// Packages lists the ids of the packages being presented.
func (w *World) Packages() []string {
	var out []string
	for _, p := range w.packs {
		out = append(out, p.id)
	}
	return out
}

// AddPackage presents an installed package, replacing an earlier version of it. A package
// whose GMCP+ file cannot be read is refused; any other bad or missing file loses only what
// needs it, and is reported.
func (w *World) AddPackage(spec PackageSpec) error {
	return w.AddPackages([]PackageSpec{spec})[0]
}

// AddPackages presents several installed packages at once: each as AddPackage does, but the look is worked out
// once, after the last one is in. A look named by a place is then found whatever the order the packages come in
// (a world package listed before its look is not reported as missing). The errors are index-aligned with specs.
func (w *World) AddPackages(specs []PackageSpec) []error {
	errs := make([]error, len(specs))
	var added []*pack
	var problems [][]gmcpplus.Problem
	for i, spec := range specs {
		p, probs, err := loadPack(spec)
		if err != nil {
			errs[i] = fmt.Errorf("%s: %w", spec.ID, err)
			continue
		}
		w.remove(spec.ID)
		w.packs = append(w.packs, p)
		if w.selected == spec.ID {
			w.selected = "" // asked for again, for the new release
		}
		added = append(added, p)
		problems = append(problems, probs)
	}
	if len(added) == 0 {
		return errs
	}
	w.relink()
	for i, p := range added {
		for _, pr := range problems[i] {
			reason := "not_implemented"
			if pr.Missing {
				reason = "missing_dependency"
			}
			w.report(p.id, "package", pr.File, reason)
		}
		p.unchecked = true
	}
	w.recheck()
	w.changed()
	w.flush()
	w.listensChanged()
	return errs
}

// RemovePackage stops presenting a package. The player's choices are kept.
func (w *World) RemovePackage(id string) {
	if w.remove(id) {
		delete(w.ui, id)
		delete(w.published, id)
		w.relink()
		w.changed()
		w.listensChanged()
	}
}

// listensChanged tells a host that follows it that the packages here changed.
func (w *World) listensChanged() {
	if h, ok := w.e.host.(interface{ listensChanged(session string) }); ok {
		h.listensChanged(w.session)
	}
}

func (w *World) remove(id string) bool {
	n := len(w.packs)
	w.packs = slices.DeleteFunc(w.packs, func(p *pack) bool { return p.id == id })
	for r, s := range w.shows {
		if s.pkg.id == id {
			delete(w.shows, r)
		}
	}
	for k := range w.reported {
		if strings.HasPrefix(k, id+"\x00") {
			delete(w.reported, k)
		}
	}
	return n != len(w.packs)
}

// check is the install-time check: what this client cannot do in the layouts it would use is
// reported once, with no function called.
func (w *World) check(p *pack) {
	b := w.builder()
	b.static = true
	run := func(l *gmcpplus.Layout, a gmcpplus.Alternative, widgets bool) {
		if l.ID == "" {
			w.code(p.id, "LAYOUT_NO_ID", "layout")
		}
		if len(l.Screens) == 0 {
			w.code(p.id, "LAYOUT_NO_SCREEN", l.ID)
		}
		for _, s := range l.Screens {
			ctx := &layoutCtx{sc: scope{w: w, pkg: p, noFn: true}, layout: l.ID, prefix: "check/" + s.ID + "/", region: RegionMain}
			ctx.requires(a)
			b.ids = map[string]bool{}
			b.count = 0
			b.screen(l, s, ctx)
		}
	}
	for _, v := range p.set.GMCP.Views {
		for _, kind := range []string{"layout", "widgets"} {
			a, ok := w.e.caps.choose(v, kind)
			if !ok {
				continue
			}
			if l := p.layout(a); l != nil {
				run(l, a, kind == "widgets")
			}
		}
		if _, ok := w.e.caps.choose(v, "layout"); !ok {
			if _, ok := w.e.caps.choose(v, "widgets"); !ok && len(p.set.GMCP.Panels) == 0 {
				w.report(p.id, "feature", "view "+v.Name, "missing_feature")
			}
		}
	}
	if c := p.set.Catalogue; c != nil {
		for _, cw := range c.Widgets {
			if s, ok := w.style(cw, ""); ok {
				b.ids, b.count = map[string]bool{}, 0
				b.nodes(s.Root, &layoutCtx{sc: scope{w: w, pkg: p, noFn: true}, layout: cw.ID, prefix: "check/"}, 0)
			}
		}
	}
}

// SetPlaces takes the places of Player.Place. A change drops what show put in place.
func (w *World) SetPlaces(places []gnext.Place) {
	places = clonePlaces(places)
	if slices.Equal(places, w.places) {
		return
	}
	w.places = places
	w.offline = false
	clear(w.shows)
	clear(w.dismissed)
	w.retry()
	w.changed()
	w.notifyLocal("", PlacePackage)
	w.notifyLocal("", NavPackage)
	w.flush()
}

// SetData takes the document of a game data package (nil: gone). doc is not changed later.
func (w *World) SetData(name string, doc any) {
	if name == gnext.PlacePkg || !validData(name) {
		return
	}
	if doc == nil {
		delete(w.data, name)
	} else {
		w.data[name] = doc
		w.accept(name)
	}
	w.touch()
}

// Disconnected ends a connection: places, data and session state go; packages and choices stay.
func (w *World) Disconnected() {
	w.offline = true
	w.deselect()
	w.places = nil
	clear(w.data)
	clear(w.ui)
	clear(w.published)
	clear(w.shows)
	clear(w.subs)
	clear(w.reported)
	clear(w.dismissed)
	w.forget()
	w.raised = false
	w.touch()
}

func (w *World) forget() {
	clear(w.refused)
	clear(w.confirmed)
	clear(w.blocked)
}

// Resubscribe asks again for what is shown (a new session starts with no subscriptions).
func (w *World) Resubscribe() {
	w.offline = false
	w.forget()
	clear(w.subs)
	w.reselect()
	w.sync()
}

// Subscribed reports whether the engine has asked the game for a data package.
func (w *World) Subscribed(name string) bool { return w.subs[name] }

// File reads a file of a presented package: a drawing, a font, a picture or a sound.
func (w *World) File(pkg, name string) ([]byte, error) {
	p := w.pack(pkg)
	if p == nil {
		return nil, fmt.Errorf("gplus: %s is not presented here", pkg)
	}
	return p.file(name)
}

func (w *World) touch() {
	w.rev++
	if !w.dirty && w.e.host != nil {
		w.dirty = true
		w.e.host.Changed(w.session)
	}
}

// changed is a change that may move subscriptions, or the look in use, too.
func (w *World) changed() {
	w.reselect()
	w.sync()
	w.touch()
}

// report notes something left out; each is sent once.
func (w *World) report(pkg, kind, name, reason string) {
	k := pkg + "\x00" + kind + "\x00" + name + "\x00" + reason
	if name == "" || w.reported[k] || len(w.reported) >= 2000 {
		return
	}
	w.reported[k] = true
	if w.pending == nil {
		w.pending = map[string][]Report{}
	}
	w.pending[pkg] = append(w.pending[pkg], Report{Kind: kind, Name: name, Reason: reason})
}

// LeftOut reports, once, something of a package the front end could not do, with a code of
// section 3.2.5 ("EFFECT_DROPPED", "bar.pulse").
func (w *World) LeftOut(pkg, code, subject string) {
	w.code(pkg, code, subject)
	w.flush()
}

// code is a report code of section 3.2.5.
func (w *World) code(pkg, code, subject string) {
	if len(subject) > 200 {
		subject = subject[:200]
	}
	w.report(pkg, "feature", code+" "+subject, "not_implemented")
}

func (w *World) flush() {
	p := w.pending
	w.pending = nil
	for _, pkg := range slices.Sorted(maps.Keys(p)) {
		if w.e.host != nil {
			w.e.host.Report(w.session, pkg, p[pkg])
		}
	}
}

// ---------------------------------------------------------------- routes

type placeOf = gnext.Place

type routed struct {
	pkg   *pack
	view  string
	place gnext.Place
}

// look is the look package in use: a skin, or a linked world package with the look.
func (w *World) look() *pack {
	look := w.e.o.Look
	if look == "" || look == "auto" {
		look = ""
		for _, p := range w.places {
			if p.Theme != "" {
				look = p.Theme
				break
			}
		}
	}
	if look == "" {
		return nil
	}
	for _, p := range w.packs {
		if l := p.set.GMCP.Look; l != nil && l.ID == look && w.themed(p) {
			return p
		}
	}
	if len(w.packs) > 0 {
		w.report("", "package", look, "missing_theme")
	}
	return nil
}

// match is the best route of one package for each region (section 3.2.18).
func (w *World) match(p *pack, into map[string]routed, rank map[string][2]int) {
	for _, r := range p.set.GMCP.Routes {
		if _, ok := p.view(r.View); !ok && !p.Skin {
			w.report(p.id, "package", "view "+r.View, "missing_dependency")
			continue
		}
		region := r.Region
		if region == "" {
			region = RegionMain
		}
		for _, pl := range w.places {
			if r.Kind != pl.Kind || r.ID != "" && r.ID != pl.ID {
				continue
			}
			score := [2]int{0, r.Priority}
			if r.ID != "" {
				score[0] = 1
			}
			if old, had := rank[region]; !had || score[0] > old[0] || score[0] == old[0] && score[1] > old[1] {
				into[region], rank[region] = routed{p, r.View, pl}, score
			}
		}
	}
}

// regions is what each region shows.
func (w *World) regions() map[string]routed {
	out, rank := map[string]routed{}, map[string][2]int{}
	for _, p := range w.packs {
		if !w.themed(p) && !w.yields(p) {
			w.match(p, out, rank)
		}
	}
	for _, p := range w.packs {
		if !w.yields(p) {
			continue
		}
		spare, r := map[string]routed{}, map[string][2]int{}
		w.match(p, spare, r)
		for region, v := range spare {
			if _, taken := out[region]; !taken {
				out[region] = v
			}
		}
	}
	if s := w.look(); s != nil {
		over, r := map[string]routed{}, map[string][2]int{}
		w.match(s, over, r)
		maps.Copy(out, over) // the look package's route wins for a region both route
	}
	for region, s := range w.shows {
		if !w.active(s.pkg) {
			continue
		}
		r := out[region]
		out[region] = routed{s.pkg, s.view, r.place}
	}
	return out
}

// place is the place the player's choices are for: the one that chose the main view, else the
// last of the list.
func (w *World) place(regions map[string]routed) PlaceRef {
	var p gnext.Place
	if r, ok := regions[RegionMain]; ok && r.place.Kind != "" {
		p = r.place
	} else if len(w.places) > 0 {
		p = w.places[len(w.places)-1]
	}
	return PlaceRef{Kind: p.Kind, ID: p.ID, Label: p.Label}
}

func (w *World) placeDoc() any {
	p := w.drawPlace
	if p.Kind == "" {
		ref := w.place(w.regions())
		return map[string]any{"kind": ref.Kind, "id": ref.ID}
	}
	return map[string]any{"kind": p.Kind, "id": p.ID}
}

// navViews lists a package's views the player may switch to from where they are, in route order; a linked look
// package's, then those of its dependencies under other names.
func (w *World) navViews(p *pack, regions map[string]routed) []NavItem {
	from := []*pack{p}
	if w.linkedLook(p) {
		from = append(from, w.deps(p)...)
	}
	var out []NavItem
	seen := map[string]bool{}
	active := regions[RegionMain]
	for _, p := range from {
		here := w.atPlaces(p)
		chrome := map[string]bool{}
		var order []string
		for _, r := range p.set.GMCP.Routes {
			if r.Region == RegionChrome {
				chrome[r.View] = true
			} else {
				order = append(order, r.View)
			}
		}
		for _, v := range p.set.GMCP.Views {
			order = append(order, v.Name)
		}
		for _, name := range order {
			v, ok := p.view(name)
			if !ok || seen[name] || chrome[name] || !here[name] {
				continue
			}
			seen[name] = true
			title := name
			if a, ok := w.e.caps.choose(v, "layout"); ok {
				if l := p.layout(a); l != nil {
					if s, ok := pickScreen(l, name); ok && s.Title != "" {
						title = s.Title
					}
				}
			}
			out = append(out, NavItem{Package: p.id, Name: name, Title: title, Active: active.pkg == p && active.view == name})
		}
		for name := range chrome {
			seen[name] = true // a name the package has is not looked for in its dependencies
		}
	}
	return out
}

func (w *World) navDoc(p *pack) any {
	rows := []any{}
	active := map[string]any{}
	for _, n := range w.navViews(p, w.regions()) {
		rows = append(rows, map[string]any{"name": n.Name, "title": n.Title, "active": n.Active})
		if n.Active {
			active = map[string]any{"name": n.Name, "title": n.Title}
		}
	}
	return map[string]any{"views": rows, "active": active}
}

// pickScreen is the screen named like the view, else the first.
func pickScreen(l *gmcpplus.Layout, view string) (gmcpplus.Screen, bool) {
	for _, s := range l.Screens {
		if s.ID == view {
			return s, true
		}
	}
	if len(l.Screens) == 0 {
		return gmcpplus.Screen{}, false
	}
	return l.Screens[0], true
}

// ShowView shows a view of a package in a region until the next place change, as a Nav tab
// does. It sends nothing.
func (w *World) ShowView(pkg, region, view string) error {
	p := w.pack(pkg)
	if p == nil {
		return fmt.Errorf("gplus: %s is not presented here", pkg)
	}
	if _, ok := p.view(view); !ok || !w.active(p) {
		return fmt.Errorf("gplus: %s has no view %q to show", pkg, view)
	}
	if !w.atPlaces(p)[view] {
		return fmt.Errorf("gplus: %q is not a view of where you are", view)
	}
	if region == "" {
		region = RegionMain
	}
	w.shows[region] = shown{p, view}
	w.changed()
	w.notifyLocal("", NavPackage)
	return nil
}

// ---------------------------------------------------------------- presentation

type presentation struct {
	regions   map[string]routed
	place     PlaceRef
	chosen    string
	is        string
	available []string
}

func (w *World) presentation() presentation {
	pr := presentation{regions: w.regions()}
	pr.place = w.place(pr.regions)
	immersive, widgets := false, false
	for _, r := range pr.regions {
		v, ok := r.pkg.view(r.view)
		if !ok {
			continue
		}
		if a, ok := w.e.caps.choose(v, "layout"); ok && r.pkg.layout(a) != nil {
			immersive = true
		}
		if a, ok := w.e.caps.choose(v, "widgets"); ok && r.pkg.layout(a) != nil {
			widgets = true
		}
	}
	// before the game has said where the player is (not logged in yet) there is only text, also
	// for widgets that belong everywhere
	widgets = widgets || len(w.places) > 0 && len(w.offered()) > 0
	if immersive {
		pr.available = append(pr.available, Immersive)
	}
	if widgets {
		pr.available = append(pr.available, Widgets)
	}
	pr.available = append(pr.available, TextOnly)
	pr.chosen = w.choices.view(placeKeys(pr.place))
	if pr.chosen != Immersive && pr.chosen != Widgets && pr.chosen != TextOnly {
		pr.chosen = w.e.o.LayoutMode
	}
	switch {
	case slices.Contains(pr.available, pr.chosen):
		pr.is = pr.chosen
	case pr.chosen == Widgets && immersive:
		pr.is = Immersive
	default:
		pr.is = TextOnly // widgets are shown only to a player who is in the widgets view
	}
	if w.e.caps.Compact && widgets {
		// there is no room for a whole screen: it is not offered, and a place that would show one
		// shows its widgets. pr.chosen stays, for when there is room again.
		pr.available = slices.DeleteFunc(pr.available, func(v string) bool { return v == Immersive })
		if pr.is == Immersive {
			pr.is = Widgets
		}
	}
	return pr
}

// panels are the panel lists the text presentation shows: none while no route matches, when only
// the textport is shown (section 3.2.18 rule 6).
func (w *World) panels(pr presentation) (out []PanelView) {
	if pr.is != TextOnly || len(pr.regions) == 0 {
		return nil
	}
	for _, p := range w.packs {
		if !w.active(p) {
			continue
		}
		for _, panel := range p.set.GMCP.Panels {
			out = append(out, PanelView{Package: p.id, ID: panel.ID, Title: panel.Title, Bind: panel.Bind})
		}
	}
	return out
}

// wanted is what should be subscribed: what each package needs while it runs, and what is
// shown reads.
func (w *World) wanted() map[string]bool {
	out := map[string]bool{}
	add := func(p *pack, names ...string) {
		for _, n := range names {
			if validData(n) && n != gnext.PlacePkg {
				if _, local := w.publishedFor(p.id, n); !local {
					out[n] = true
				}
			}
		}
	}
	for _, p := range w.packs {
		if w.active(p) {
			add(p, p.set.GMCP.Subscribe...)
		}
	}
	pr := w.presentation()
	switch pr.is {
	case TextOnly:
		for _, panel := range w.panels(pr) {
			add(w.pack(panel.Package), panel.Bind)
		}
	default:
		for _, r := range pr.regions {
			if v, ok := r.pkg.view(r.view); ok {
				add(r.pkg, v.Reads...)
				// palettes carried from a dependency's chrome, which may be hidden
				add(r.pkg, w.chromeData(r.pkg)...)
			}
		}
	}
	if pr.is != TextOnly {
		for _, a := range w.arranged(pr) {
			add(a.w.pkg, a.reads()...)
		}
	}
	return out
}

func (w *World) sync() {
	if w.e.host == nil {
		return
	}
	want := w.wanted()
	var add, drop []string
	for n := range want {
		if !w.subs[n] {
			add = append(add, n)
		}
	}
	for n := range w.subs {
		if !want[n] {
			drop = append(drop, n)
			delete(w.data, n)
			delete(w.refused, n)
			delete(w.confirmed, n)
		}
	}
	w.subs = want
	slices.Sort(add)
	slices.Sort(drop)
	if len(drop) > 0 {
		w.e.host.Unsubscribe(w.session, drop)
	}
	if len(add) > 0 {
		w.e.host.Subscribe(w.session, add)
	}
}

// Model builds what to draw now.
func (w *World) Model() *Model {
	if !w.busy && len(w.local.watchers) > 0 {
		// scripts bring their data up to date for what is about to be drawn
		w.dirty = true // the model being built is the news of it
		w.tellVisible()
	}
	w.dirty = false
	w.busy = true
	pr := w.presentation()
	if w.e.o.Viewed != nil {
		shows := pr.is
		if r, ok := pr.regions[RegionMain]; ok {
			shows += " " + r.pkg.id + " " + r.view
		}
		w.e.o.Viewed(w.session, shows)
	}
	b := w.builder()
	m := &Model{Rev: w.rev, Places: clonePlaces(w.places), Place: pr.place, Presentation: pr.is, Chosen: pr.chosen,
		Available: pr.available}
	w.drawPlace = gnext.Place{}
	var nav *pack
	if r, ok := pr.regions[RegionMain]; ok {
		w.drawPlace, nav = r.place, r.pkg
	} else {
		for _, p := range w.packs {
			if !w.themed(p) && len(p.set.GMCP.Views) > 0 {
				nav = p
				break
			}
		}
	}
	if nav != nil {
		of := nav
		// the player's tabs are the linked look's, also while its dependency's view is shown
		if l := w.look(); l != nil && w.linkedLook(l) && slices.Contains(w.deps(l), nav) {
			of = l
		}
		m.Nav = w.navViews(of, pr.regions)
	}
	if pr.is == Immersive {
		w.compose(b, m, pr, nav)
	}
	if pr.is != TextOnly {
		m.Widgets = w.placed(b, pr)
	}
	for _, panel := range w.panels(pr) {
		panel.Data, panel.Unavailable = w.data[panel.Bind], w.why(panel.Bind)
		m.Panels = append(m.Panels, panel)
	}
	// the one textport
	m.Textport = Textport{Supplied: true}
	for i, t := range b.textports {
		if i == 0 {
			side, _ := t.Props["side"].(string)
			m.Textport = Textport{Node: t.ID, Anchor: t.Anchor, Side: side}
			continue
		}
		t.Widget, t.Props, t.Anchor = "vbox", nil, ""
	}
	m.Textport.Expanded = w.raised && pr.is == Immersive
	m.Textport.Expand, m.Textport.Shrink = b.expand, b.shrink
	m.Notices = w.notices(pr, m.Widgets)
	w.targets, w.values, w.finishes = b.targets, b.values, b.finishes
	for _, c := range b.changes {
		if p := w.pack(c.pkg); p != nil {
			s := &scope{w: w, pkg: p}
			s.call(c.fn, c.node, map[string]any{"from": c.from, "to": c.to})
		}
	}
	w.busy = false
	w.drain()
	w.flush()
	return m
}

// compose draws the routed views, putting each region where a slot asks for it.
func (w *World) compose(b *builder, m *Model, pr presentation, nav *pack) {
	order := slices.SortedFunc(maps.Keys(pr.regions), func(a, c string) int {
		rank := func(r string) int {
			switch r {
			case RegionChrome:
				return 0
			case RegionMain:
				return 1
			}
			return 2
		}
		if rank(a) != rank(c) {
			return rank(a) - rank(c)
		}
		return strings.Compare(a, c)
	})
	done := map[string]bool{}
	var build func(region string, frame *pack) *Screen
	build = func(region string, frame *pack) *Screen {
		inSlot := frame != nil
		r, ok := pr.regions[region]
		if !ok || done[region] {
			return nil
		}
		v, ok := r.pkg.view(r.view)
		if !ok {
			return nil
		}
		a, ok := w.e.caps.choose(v, "layout")
		if !ok {
			return nil
		}
		l := r.pkg.layout(a)
		if l == nil {
			return nil
		}
		screen, ok := pickScreen(l, r.view)
		if !ok {
			return nil
		}
		done[region] = true
		was := w.drawPlace
		w.drawPlace = r.place
		defer func() { w.drawPlace = was }()
		sc := scope{w: w, pkg: r.pkg, reads: v.Reads}
		if r.pkg.Skin && !w.linkedLook(r.pkg) && nav != nil {
			sc.nav = nav
		}
		// the frame of what this screen slots: itself, or for a dependency's screen inside a
		// dependent's frame, that dependent
		inner := r.pkg
		if frame != nil && slices.Contains(w.deps(frame), r.pkg) {
			inner = frame
		}
		ctx := &layoutCtx{sc: sc, layout: l.ID, prefix: region + "/", region: region, show: region,
			slots: func(other string) *Screen { return build(other, inner) }}
		ctx.requires(a)
		ctx.under, ctx.over = w.carried(pr.regions, r.pkg, frame)
		if !inSlot && screen.Textport == "none" && region == RegionMain {
			w.code(r.pkg.id, "TEXTPORT_NONE", l.ID)
		}
		out := b.screen(l, screen, ctx)
		out.View = r.view
		out.Unavailable = w.whyAll(r.pkg, v.Reads)
		return out
	}
	// regions a slot draws are not drawn on their own: build those with slots first
	for _, region := range order {
		if s := build(region, nil); s != nil {
			m.Screens = append(m.Screens, s)
		}
	}
}

// ---------------------------------------------------------------- actions

// ErrNoTarget means an Event names nothing in the last Model.
var ErrNoTarget = errors.New("gplus: nothing there to activate")

// Activate runs what the player did.
func (w *World) Activate(ev Event) error {
	if w.targets == nil {
		w.Model()
	}
	tg := w.targets[ev.Target]
	if tg == nil {
		return ErrNoTarget
	}
	sc := scope{w: w, pkg: tg.pkg, nav: tg.nav, reads: tg.reads, tokens: tg.tokens}
	if ev.Event == "" {
		ev.Event = "click"
	}
	e := &Event{Target: tg.local, Event: ev.Event, Key: ev.Key, Value: ev.Value, X: ev.X, Y: ev.Y}
	defer func() {
		w.changed()
		w.flush()
	}()
	if ev.Ref != "" && (tg.hits != nil || tg.def != nil) {
		return w.hit(tg, sc, ev, e)
	}
	if e.Value == nil {
		e.Value = tg.value
	}
	why, disabled := w.blockedBy(tg.on, ev.Event)
	if disabled {
		return unavailable(why)
	}
	found := false
	for _, a := range tg.on {
		if a.Event == ev.Event {
			found = true
			w.run(tg, sc, a, e)
		}
	}
	if !found {
		return ErrNoTarget
	}
	if why != "" {
		return unavailable(why)
	}
	return nil
}

// jsonNumber is a number as JSON writes it: "007" and "+1" stay text.
var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})(\.[0-9]{1,15})?([eE][+-]?[0-9]{1,2})?$`)

// hit is a click on a part of a drawing: a row of a repeat, or a declared hit.
func (w *World) hit(tg *target, sc scope, ev Event, e *Event) error {
	if tg.def != nil {
		sc.props = tg.props
		for _, r := range tg.def.Repeats {
			row := tg.rows[r.Ref][Text(ev.Key)]
			if r.Ref != ev.Ref || row == nil {
				continue
			}
			sc.row = row
			e.Target, e.Key, e.Value = tg.local, row.key, row.value
			sc.code = tg.owner
			for _, a := range r.On {
				if a.Event == ev.Event {
					w.run(tg, sc, a, e)
				}
			}
			return nil
		}
	}
	for _, h := range tg.hits {
		if h.Ref != ev.Ref {
			continue
		}
		value := h.Value
		if value == "" {
			value = h.Ref
		}
		e.Key = value
		if e.Value == nil {
			e.Value = value
		}
		// a drawn control's value is written as text: a number arrives as one, as a verb wants it
		if s, ok := e.Value.(string); ok && s == value && jsonNumber.MatchString(s) {
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				e.Value = f
			}
		}
		if tg.def == nil {
			e.Target = h.Ref
		}
		why, disabled := w.blockedBy(h.On, ev.Event)
		if disabled {
			return unavailable(why)
		}
		if tg.def != nil {
			sc.code = tg.owner
		}
		for _, a := range h.On {
			if a.Event == ev.Event {
				w.run(tg, sc, a, e)
			}
		}
		if why != "" {
			return unavailable(why)
		}
		return nil
	}
	return ErrNoTarget
}

func (w *World) run(tg *target, sc scope, a gmcpplus.Action, e *Event) {
	sc.event = e
	// a widget definition's emit raises an event on the node that uses it
	if a.Emit != "" && tg.def != nil {
		outer := scope{w: w, pkg: tg.pkg, nav: tg.nav, reads: tg.reads, tokens: tg.tokens}
		up := *e
		up.Event = a.Emit
		outer.event = &up
		for _, x := range tg.on {
			if x.Event == a.Emit && x.Emit == "" {
				w.run(&target{pkg: tg.pkg, nav: tg.nav, region: tg.region}, outer, x, &up)
			}
		}
	}
	if a.Cmd != "" {
		var args any
		var failed bool
		if gmcpplus.IsValueForm(a.Args) {
			args = sc.eval(gmcpplus.FromAny(a.Args))
		} else if m, ok := a.Args.(map[string]any); ok && m["error"] != nil && m["raw"] != nil {
			failed = true // args that were not JSON send nothing
		} else if a.Args != nil {
			args = sc.evalArgs(a.Args, 0)
		}
		m, ok := args.(map[string]any)
		if l, isList := args.([]any); !ok && args != nil && !(isList && len(l) == 0) {
			failed = true
		}
		if failed {
			w.code(tg.pkg.id, "VALUE_DROPPED", "on.args")
		} else if w.e.host != nil && w.blocked[a.Cmd] == "" {
			w.e.host.Command(w.session, tg.pkg.id, a.Cmd, m)
		}
	}
	if a.Send != "" && a.Event != "" && w.e.host != nil {
		// literal text, one line; only on an event the player caused, which is what runs actions
		if gmcpplus.BadSend(a.Send) != "" {
			w.code(tg.pkg.id, "LIMIT_EXCEEDED", "on.send")
		} else if ls, ok := w.e.host.(LineSender); ok {
			ls.SendLine(w.session, tg.pkg.id, a.Send)
		}
	}
	if a.Set != "" {
		name, key, has := strings.Cut(a.Set, ":")
		if !has {
			name, key = UIPackage, a.Set
		}
		if name != UIPackage || key == "" {
			w.code(tg.pkg.id, "VALUE_DROPPED", "on.set")
		} else {
			var to any = ""
			if a.To != nil {
				to = sc.eval(*a.To)
			}
			w.set(w.uiOwner(tg.pkg.id), key, to)
		}
	}
	if a.Show != nil {
		view := Text(sc.eval(*a.Show))
		of := w.viewOwner(tg.pkg, tg.nav, view)
		if _, ok := of.view(view); !ok || !w.atPlaces(of)[view] {
			w.code(tg.pkg.id, "VALUE_DROPPED", "on.show")
		} else {
			region := tg.region
			if region == "" {
				region = RegionMain
			}
			w.shows[region] = shown{of, view}
			w.notifyLocal("", NavPackage)
		}
	}
	if a.Sound != "" && w.e.host != nil {
		from := tg.pkg
		if sc.code != nil {
			from = sc.code // a definition's sounds are its package's
		}
		w.e.host.Sound(w.session, from.sound(a.Sound))
	}
}

// Key operates the control whose keyboard letter this is (section 3.2.7).
func (w *World) Key(letter string) bool {
	if w.targets == nil {
		w.Model()
	}
	for _, id := range slices.Sorted(maps.Keys(w.targets)) {
		tg := w.targets[id]
		for _, h := range tg.hits {
			if strings.EqualFold(h.Key, letter) && letter != "" {
				return w.Activate(Event{Target: id, Event: "click", Ref: h.Ref}) == nil
			}
		}
		if letter == "" || !strings.EqualFold(tg.key, letter) || len(tg.on) == 0 {
			continue
		}
		ev := Event{Target: id, Event: tg.on[0].Event}
		if on, ok := tg.value.(bool); ok && ev.Event == "change" {
			ev.Value = !on
		}
		return w.Activate(ev) == nil
	}
	return false
}

// ---------------------------------------------------------------- the textport

// Raised reports whether a screen's script raised the textport.
func (w *World) Raised() bool { return w.raised }

// RaiseTextport raises or lowers the textport for a screen (Model.Textport.Expanded, immersive
// only). It is kept for the session.
func (w *World) RaiseTextport(on bool) {
	if w.raised != on {
		w.raised = on
		w.touch()
	}
}

// SetScreenShown is the window saying whether the player sees the screen or widgets.
func (w *World) SetScreenShown(shown bool) {
	w.screenShown = shown
	was := w.hiddenAs
	switch {
	case shown:
		w.everShown, w.hiddenAs = true, ""
	case w.everShown:
		// a window that has not drawn yet also says "not seen": that hides nothing
		w.hiddenAs = w.presentation().is
	}
	if was == w.hiddenAs || !w.tellVisible() || !shown {
		return
	}
	// what was just published has to reach the window, whether or not it took the last change
	w.rev++
	w.dirty = true
	if w.e.host != nil {
		w.e.host.Changed(w.session)
	}
}

// ScreenShown is what the window last said; false until it says.
func (w *World) ScreenShown() bool { return w.screenShown }

// Textport implements the script call gnext.textport: "expand", "shrink", "toggle", or "" only to
// ask. It returns whether the textport is raised. For a package that is not presented (yet), as in
// its start, it does nothing and returns false.
func (w *World) Textport(pkg, action string) (bool, error) {
	if !textportAction(action) {
		return false, fmt.Errorf("gplus: textport takes expand, shrink or toggle, not %q", action)
	}
	if w.pack(pkg) == nil {
		return false, nil
	}
	switch action {
	case "":
	case "expand":
		w.RaiseTextport(true)
	case "shrink":
		w.RaiseTextport(false)
	case "toggle":
		w.RaiseTextport(!w.raised)
	}
	return w.raised, nil
}

func textportAction(a string) bool {
	return a == "" || a == "expand" || a == "shrink" || a == "toggle"
}

// ---------------------------------------------------------------- local data

func (w *World) set(pkg, path string, v any) {
	doc := w.ui[pkg]
	if doc == nil {
		doc = map[string]any{}
	}
	doc = maps.Clone(doc)
	at := doc
	parts := strings.Split(path, ".")
	if len(parts) > 8 || len(doc) >= 1000 || len(Text(v)) >= maxText {
		return
	}
	for _, p := range parts[:len(parts)-1] {
		next, _ := at[p].(map[string]any)
		if next = maps.Clone(next); next == nil {
			next = map[string]any{}
		}
		at[p], at = next, next
	}
	at[parts[len(parts)-1]] = v
	w.ui[pkg] = doc
	w.notifyLocal(pkg, UIPackage)
}

// Local is a package's local data: UI, Nav, Place, or one it published.
func (w *World) Local(pkg, name string) (any, bool) {
	switch name {
	case UIPackage:
		d, ok := w.ui[w.uiOwner(pkg)]
		return d, ok
	case NavPackage:
		p := w.pack(pkg)
		if p == nil {
			return nil, false
		}
		return w.navDoc(p), true
	case PlacePackage:
		return w.placeDoc(), true
	}
	return w.publishedFor(pkg, name)
}

// OnLocal calls fn after a local data package of pkg changes.
func (w *World) OnLocal(pkg, name string, fn func(doc any)) (cancel func()) {
	return w.e.OnLocal(w.session, pkg, name, fn)
}

// notifyLocal tells the listeners that read a local package of pkg; "" means every package's.
func (w *World) notifyLocal(pkg, name string) {
	for _, k := range slices.Sorted(maps.Keys(w.local.listeners)) {
		owner, n, _ := strings.Cut(k, "\x00")
		if n != name || len(w.local.listeners[k]) == 0 || !w.sees(owner, pkg, name) {
			continue
		}
		doc, ok := w.Local(owner, name)
		if !ok {
			continue
		}
		for _, l := range slices.Clone(w.local.listeners[k]) {
			l.fn(doc)
		}
	}
}

// Limits on published data.
const (
	maxPublished  = 64
	maxPublishDoc = 256 << 10
	publishPasses = 3
)

// ErrNotPublishable refuses a name a package may not publish.
var ErrNotPublishable = errors.New("gplus: not a name this package may publish")

// publishable checks a name a script wants to publish and copies its document.
func publishable(name string, doc any) (any, error) {
	b, err := publishJSON(name, doc)
	if err != nil {
		return nil, err
	}
	return published(b)
}

// publishJSON checks a name and document and returns the document as JSON.
func publishJSON(name string, doc any) ([]byte, error) {
	if name == "" || len(name) > 64 || name == UIPackage || name == NavPackage || name == PlacePackage || name == gnext.PlacePkg {
		return nil, fmt.Errorf("%w: %q", ErrNotPublishable, name)
	}
	b, err := json.Marshal(doc)
	if err != nil || len(b) > maxPublishDoc {
		return nil, fmt.Errorf("%w: %q is too large or not JSON", ErrNotPublishable, name)
	}
	return b, nil
}

// published is the copy a publish keeps.
func published(b []byte) (any, error) {
	var copied any
	if err := json.Unmarshal(b, &copied); err != nil {
		return nil, err
	}
	return copied, nil
}

// sentDoc is the JSON of a document a publish made, so that the same one again costs no more than that.
type sentDoc struct {
	of   uintptr // the copy it became (mapID), and doc keeps that alive
	doc  any
	json []byte
}

// mapID identifies an object document; 0 for any other.
func mapID(doc any) uintptr {
	if m, ok := doc.(map[string]any); ok {
		return reflect.ValueOf(m).Pointer()
	}
	return 0
}

// Publish replaces a local data package of pkg (gnext.publish, section 3.3.12).
func (w *World) Publish(pkg, name string, doc any) error {
	if p := w.pack(pkg); p != nil && slices.Contains(p.set.GMCP.Subscribe, name) {
		return fmt.Errorf("%w: %s subscribes to %q", ErrNotPublishable, pkg, name)
	}
	if _, held := w.data[name]; held {
		return fmt.Errorf("%w: %q is a data package of the game", ErrNotPublishable, name)
	}
	b, err := publishJSON(name, doc)
	if err != nil {
		return err
	}
	// the same document again, as a script sends after a change that did not reach it
	key := pkg + "\x00" + name
	if was, ok := w.sent[key]; ok && !w.busy && len(w.queue) == 0 && was.of == mapID(w.published[pkg][name]) && bytes.Equal(was.json, b) {
		return nil
	}
	copied, err := published(b)
	if err != nil {
		return err
	}
	if id := mapID(copied); id != 0 {
		if w.sent == nil {
			w.sent = map[string]sentDoc{}
		}
		w.sent[key] = sentDoc{of: id, doc: copied, json: b}
	}
	if w.published[pkg] == nil {
		w.published[pkg] = map[string]any{}
	}
	if _, had := w.published[pkg][name]; !had && len(w.published[pkg]) >= maxPublished {
		return fmt.Errorf("%w: too many published packages", ErrNotPublishable)
	}
	if w.busy {
		if len(w.queue) < maxPublished {
			w.queue = append(w.queue, publish{pkg, name, copied})
		}
		return nil
	}
	w.queue = append(w.queue, publish{pkg, name, copied})
	w.drain()
	return nil
}

// drain applies waiting publishes; a chain of them is stopped after three passes.
func (w *World) drain() {
	if w.busy || len(w.queue) == 0 {
		return
	}
	w.busy = true
	changed, local := false, false
	for pass := 1; len(w.queue) > 0; pass++ {
		batch := w.queue
		w.queue = nil
		if pass > publishPasses {
			w.report(batch[0].pkg, "feature", batch[0].name, "publish_loop")
			break
		}
		for _, p := range batch {
			if w.published[p.pkg] == nil {
				w.published[p.pkg] = map[string]any{}
			}
			// the whole of both: Text stops at maxText, and a document may be longer
			if was := w.published[p.pkg][p.name]; was != nil && reflect.DeepEqual(was, p.doc) {
				continue
			}
			if _, had := w.published[p.pkg][p.name]; !had {
				// a name read before its script published it was asked of the game: what the
				// game said about it does not hold for the package's own document
				local = true
				delete(w.refused, p.name)
				delete(w.confirmed, p.name)
			}
			w.published[p.pkg][p.name] = p.doc
			changed = true
			w.notifyLocal(p.pkg, p.name)
		}
	}
	w.busy = false
	if local {
		w.sync() // stop asking the game for it
	}
	if changed {
		w.touch()
	}
	w.flush()
}
