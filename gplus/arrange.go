// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// The widget catalogue and the player's arrangement (sections 3.2.15 and 3.2.23). The player
// decides how widgets are shown; a package says what they show and may suggest where they
// start. Nothing here is called by a package.

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
)

var zones = []string{ZoneLeft, ZoneRight, ZoneTop, ZoneBottom, ZoneFloat}

// Errors of the arrangement calls.
var (
	ErrNoWidget = errors.New("gplus: no such widget here")
	ErrLocked   = errors.New("gplus: the widget is locked")
	ErrBadValue = errors.New("gplus: not a value for this")
)

type catWidget struct {
	id  string // qualified when two packages use the name
	pkg *pack
	w   gmcpplus.CatalogWidget
}

// catalogue is every widget of the presented packages.
func (w *World) catalogue() []catWidget {
	var out []catWidget
	count := map[string]int{}
	for _, p := range w.packs {
		if p.set.Catalogue == nil || !w.active(p) {
			continue
		}
		seen := map[string]bool{}
		for _, cw := range p.set.Catalogue.Widgets {
			if cw.ID == "" || seen[cw.ID] || len(cw.Styles) == 0 {
				continue
			}
			seen[cw.ID] = true
			count[cw.ID]++
			out = append(out, catWidget{id: cw.ID, pkg: p, w: cw})
		}
	}
	for i := range out {
		if count[out[i].id] > 1 {
			out[i].id = out[i].pkg.id + "#" + out[i].id
		}
	}
	return out
}

// find resolves an id of the file or the API, plain or "<package>#<widget>".
func find(all []catWidget, id string) (catWidget, bool) {
	for _, c := range all {
		if c.id == id || c.pkg.id+"#"+c.w.ID == id {
			return c, true
		}
	}
	return catWidget{}, false
}

func (w *World) belongs(cw gmcpplus.CatalogWidget) bool {
	if len(cw.Places) == 0 {
		return true
	}
	for _, at := range cw.Places {
		kind, id, exact := strings.Cut(at, ":")
		for _, p := range w.places {
			if p.Kind == kind && (!exact || p.ID == id) {
				return true
			}
		}
	}
	return false
}

// offered are the widgets that belong where the player is.
func (w *World) offered() []catWidget {
	return slices.DeleteFunc(w.catalogue(), func(c catWidget) bool { return !w.belongs(c.w) })
}

func (w *World) styles(cw gmcpplus.CatalogWidget) []gmcpplus.Style {
	var out []gmcpplus.Style
	for _, s := range cw.Styles {
		if w.e.caps.meetsAll(s.Requires) && len(s.Root) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// style is the chosen one if the client meets it, else the first it meets, else the first
// written (its node's fallbacks then apply).
func (w *World) style(cw gmcpplus.CatalogWidget, chosen string) (gmcpplus.Style, bool) {
	meets := w.styles(cw)
	for _, s := range meets {
		if s.ID == chosen {
			return s, true
		}
	}
	if len(meets) > 0 {
		return meets[0], true
	}
	if len(cw.Styles) > 0 {
		return cw.Styles[0], true
	}
	return gmcpplus.Style{}, false
}

type arrangedWidget struct {
	w      catWidget
	e      entry
	style  gmcpplus.Style
	pinned bool
	saved  bool
}

// reads are the data packages the widget's nodes bind.
func (a arrangedWidget) reads() []string {
	var out []string
	var walk func(list []gmcpplus.Node, depth int)
	walk = func(list []gmcpplus.Node, depth int) {
		for _, n := range list {
			for _, v := range n.Props {
				out = bindings(out, v)
			}
			if depth < gmcpplus.MaxDepth {
				walk(n.Children, depth+1)
			}
		}
	}
	walk(a.style.Root, 0)
	return out
}

func defaultEntry(c catWidget) map[string]any {
	zone := c.w.Zone
	// only the player floats a widget over the text: a suggested "float" starts at the side
	if !slices.Contains(zones, zone) || zone == ZoneFloat {
		zone = ZoneRight
	}
	return map[string]any{"id": c.id, "zone": zone}
}

// list is the arrangement in force at a place: the player's for it, else for its kind, else
// the package's defaults; pinned widgets are added where they are missing.
func (w *World) list(pr presentation) (list []any, arranged bool) {
	surface := w.e.caps.Surface
	list, arranged = w.choices.arrangement(placeKeys(pr.place), surface)
	list = slices.Clone(list)
	offered := w.offered()
	if !arranged {
		for _, c := range offered {
			if c.w.Default {
				list = append(list, defaultEntry(c))
			}
		}
	}
	all := w.catalogue()
	for _, id := range stringsOf(w.choices.doc["pinned"]) {
		c, ok := find(all, id)
		if !ok || slices.ContainsFunc(list, func(v any) bool {
			m, _ := v.(map[string]any)
			x, ok := find(all, entry{m}.str("id"))
			return ok && x.id == c.id
		}) {
			continue
		}
		if m, ok := w.choices.find(id, surface); ok {
			list = append(list, maps.Clone(m))
		} else {
			list = append(list, defaultEntry(c))
		}
	}
	return list, arranged
}

// arranged are the widgets shown now. In the immersive view only the pinned ones are.
func (w *World) arranged(pr presentation) []arrangedWidget {
	if pr.is == TextOnly {
		return nil
	}
	all := w.catalogue()
	list, mine := w.list(pr)
	var out []arrangedWidget
	seen := map[string]bool{}
	for _, v := range list {
		m, _ := v.(map[string]any)
		e := entry{m}
		c, ok := find(all, e.str("id"))
		if !ok || seen[c.id] || len(out) >= 64 {
			continue // kept in the file, not applied
		}
		seen[c.id] = true
		pinned := w.choices.listed("pinned", c.id) || w.choices.listed("pinned", e.str("id"))
		if pr.is != Widgets && !pinned {
			continue
		}
		style, ok := w.style(c.w, e.str("style"))
		if !ok {
			continue
		}
		saved := mine
		if !saved && pinned {
			_, saved = w.choices.find(c.id, w.e.caps.Surface)
		}
		out = append(out, arrangedWidget{w: c, e: e, style: style, pinned: pinned, saved: saved})
	}
	return out
}

// placed resolves the shown widgets for the model.
func (w *World) placed(b *builder, pr presentation) []*PlacedWidget {
	var out []*PlacedWidget
	for _, a := range w.arranged(pr) {
		e := a.e
		zone := e.str("zone")
		if !slices.Contains(zones, zone) {
			zone = ZoneRight
		}
		p := &PlacedWidget{ID: a.w.id, Package: a.w.pkg.id, Name: a.w.w.Name, Zone: zone, X: e.num("x"), Y: e.num("y"),
			W: e.num("w"), H: e.num("h"), Style: a.style.ID, Pinned: a.pinned, Collapsed: e.is("collapsed"), TitleBar: true,
			TextSize: e.num("text_size"), Opacity: min(e.num("opacity"), 1), Locked: e.is("locked"), Tab: e.str("tab"),
			Window: e.is("window"), Saved: a.saved}
		if t, ok := e.raw["titlebar"].(bool); ok {
			p.TitleBar = t
		}
		for _, s := range w.styles(a.w.w) {
			p.Styles = append(p.Styles, StyleChoice{ID: s.ID, Name: nz(s.Name, s.ID)})
		}
		sc := scope{w: w, pkg: a.w.pkg, reads: a.reads()}
		sc.tokens = w.widgetTokens(pr, a.w.pkg)
		p.Tokens = sc.tokens
		ctx := &layoutCtx{sc: sc, layout: a.w.w.ID, prefix: "w:" + a.w.id + "/", region: RegionMain, show: RegionMain}
		if nodes := b.nodes(a.style.Root, ctx, 0); len(nodes) > 0 {
			p.Content = nodes[0]
		}
		p.Unavailable = w.whyAll(a.w.pkg, sc.reads)
		out = append(out, p)
	}
	return out
}

// widgetTokens is the palette of a catalogue widget of pkg here, so that it looks like the
// place it is in: what the package declares for the views shown (its chrome, then the main
// view's widget set or layout), under the chrome of the look in use when that is linked to it.
func (w *World) widgetTokens(pr presentation, p *pack) map[string]string {
	var under []layer
	if l, ok := w.chromeOf(p); ok {
		under = append(under, l)
	}
	for _, region := range []string{RegionChrome, RegionMain} {
		r, ok := pr.regions[region]
		if !ok {
			continue
		}
		// the package's own view, or the dependency's view of the same name behind a look's
		from := r.pkg
		if from != p && (!slices.Contains(w.deps(from), p) || region != RegionMain) {
			continue
		}
		v, ok := p.view(r.view)
		if !ok {
			continue
		}
		for _, kind := range []string{"layout", "widgets"} {
			if a, ok := w.e.caps.choose(v, kind); ok {
				if l := p.layout(a); l != nil {
					was := w.drawPlace
					w.drawPlace = r.place
					t, edge := tokens(l, &scope{w: w, pkg: p, reads: v.Reads})
					w.drawPlace = was
					under = append(under, layer{t, edge})
				}
			}
		}
	}
	var over []layer
	if look := w.look(); look != nil && look != p && slices.Contains(w.deps(look), p) {
		if l, ok := w.chromeOf(look); ok {
			over = append(over, l)
		}
	}
	t, _ := stack(under, layer{}, over)
	return t
}

func nz(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

// notices offer the widgets made for this place, where the player has arranged nothing.
func (w *World) notices(pr presentation, shown []*PlacedWidget) []Notice {
	if _, arranged := w.choices.arrangement(placeKeys(pr.place), w.e.caps.Surface); arranged {
		return nil
	}
	var out []Notice
	for _, c := range w.offered() {
		if len(c.w.Places) == 0 || w.dismissed[c.id] || w.choices.listed("never_offer", c.id) ||
			slices.ContainsFunc(shown, func(p *PlacedWidget) bool { return p.ID == c.id }) {
			continue
		}
		out = append(out, Notice{ID: c.id, Name: c.w.Name, Package: c.pkg.id})
	}
	return out
}

// ---------------------------------------------------------------- the player's calls

// WidgetInfo is a widget the player may choose here.
type WidgetInfo struct {
	ID         string        `json:"id"`
	Package    string        `json:"package"`
	Name       string        `json:"name"`
	Group      string        `json:"group,omitempty"`
	Default    bool          `json:"default,omitempty"`
	Zone       string        `json:"zone"` // where it is, or is suggested to start
	Styles     []StyleChoice `json:"styles"`
	Style      string        `json:"style"`
	Chosen     bool          `json:"chosen"` // in the arrangement in force here
	Pinned     bool          `json:"pinned,omitempty"`
	NeverOffer bool          `json:"neverOffer,omitempty"`
}

// Catalogue lists what is offered here, in the packages' order, for the choice list.
func (w *World) Catalogue() []WidgetInfo {
	pr := w.presentation()
	list, _ := w.list(pr)
	all := w.catalogue()
	var out []WidgetInfo
	for _, c := range w.offered() {
		info := WidgetInfo{ID: c.id, Package: c.pkg.id, Name: c.w.Name, Group: c.w.Group, Default: c.w.Default,
			Zone: nz(c.w.Zone, ZoneRight), Pinned: w.choices.listed("pinned", c.id),
			NeverOffer: w.choices.listed("never_offer", c.id)}
		chosen := ""
		for _, v := range list {
			m, _ := v.(map[string]any)
			if x, ok := find(all, entry{m}.str("id")); ok && x.id == c.id {
				info.Chosen = true
				info.Zone = nz(entry{m}.str("zone"), info.Zone)
				chosen = entry{m}.str("style")
				break
			}
		}
		if s, ok := w.style(c.w, chosen); ok {
			info.Style = s.ID
		}
		for _, s := range w.styles(c.w) {
			info.Styles = append(info.Styles, StyleChoice{ID: s.ID, Name: nz(s.Name, s.ID)})
		}
		out = append(out, info)
	}
	return out
}

// EditKind makes the arrangement calls change the entry for the place's kind (every console)
// instead of the exact place.
func (w *World) EditKind(on bool) { w.editKind = on }

func (w *World) editKey(p PlaceRef) string {
	keys := placeKeys(p)
	if w.editKind {
		return keys[len(keys)-1]
	}
	return keys[0]
}

// edit changes the arrangement in force here and saves it for this place. fn gets the list and
// the index of the widget (-1 not in it).
func (w *World) edit(id string, fn func(list []any, i int, c catWidget) ([]any, error)) error {
	all := w.catalogue()
	c, ok := find(all, id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoWidget, id)
	}
	pr := w.presentation()
	list, _ := w.list(pr)
	for i, v := range list {
		if m, ok := v.(map[string]any); ok {
			list[i] = maps.Clone(m)
		}
	}
	i := slices.IndexFunc(list, func(v any) bool {
		m, _ := v.(map[string]any)
		x, ok := find(all, entry{m}.str("id"))
		return ok && x.id == c.id
	})
	list, err := fn(list, i, c)
	if err != nil {
		return err
	}
	w.choices.setArrangement(w.editKey(pr.place), w.e.caps.Surface, list)
	return w.save()
}

func (w *World) save() error {
	err := w.choices.Save()
	for _, other := range w.e.worlds {
		if other.choices == w.choices {
			other.changed()
		}
	}
	return err
}

// Choose adds a widget here.
func (w *World) Choose(id string) error {
	return w.edit(id, func(list []any, i int, c catWidget) ([]any, error) {
		if !w.belongs(c.w) {
			return nil, fmt.Errorf("%w: %s", ErrNoWidget, id)
		}
		if i < 0 {
			list = append(list, defaultEntry(c))
		}
		return list, nil
	})
}

// Remove takes a widget away here; it also stops being pinned. It does not come back by
// itself.
func (w *World) Remove(id string) error {
	return w.edit(id, func(list []any, i int, c catWidget) ([]any, error) {
		w.choices.list("pinned", c.id, false)
		if i >= 0 {
			list = slices.Delete(list, i, i+1)
		}
		return list, nil
	})
}

func (w *World) change(id string, moving bool, fn func(e entry, c catWidget) error) error {
	return w.edit(id, func(list []any, i int, c catWidget) ([]any, error) {
		if i < 0 {
			list = append(list, defaultEntry(c))
			i = len(list) - 1
		}
		e := entry{list[i].(map[string]any)}
		if moving && e.is("locked") {
			return nil, ErrLocked
		}
		return list, fn(e, c)
	})
}

func (w *World) snap(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	g := w.e.o.Grid
	return math.Round(min(v, 1e5)/g) * g
}

// Move puts a widget in a zone. x and y are used when floating; index is its position among
// the widgets of the zone (-1 the end).
func (w *World) Move(id, zone string, x, y float64, index int) error {
	if !slices.Contains(zones, zone) {
		return fmt.Errorf("%w: zone %q", ErrBadValue, zone)
	}
	return w.edit(id, func(list []any, i int, c catWidget) ([]any, error) {
		m := defaultEntry(c)
		if i >= 0 {
			m = list[i].(map[string]any)
			if (entry{m}).is("locked") {
				return nil, ErrLocked
			}
			list = slices.Delete(list, i, i+1)
		}
		e := entry{m}
		m["zone"] = zone
		delete(m, "x")
		delete(m, "y")
		if zone == ZoneFloat {
			e.put("x", w.snap(x))
			e.put("y", w.snap(y))
		}
		at := len(list)
		if index >= 0 {
			n := 0
			for j, v := range list {
				if o, ok := v.(map[string]any); ok && o["zone"] == zone {
					if n == index {
						at = j
						break
					}
					n++
				}
			}
		}
		return slices.Insert(list, at, any(m)), nil
	})
}

// Resize sets a widget's size (0: the client chooses). A size is never below one grid step.
func (w *World) Resize(id string, width, height float64) error {
	return w.change(id, true, func(e entry, _ catWidget) error {
		for k, v := range map[string]float64{"w": width, "h": height} {
			s := w.snap(v)
			if v > 0 {
				s = max(s, w.e.o.Grid)
			}
			e.put(k, s)
		}
		return nil
	})
}

// SetStyle picks one of the widget's styles.
func (w *World) SetStyle(id, style string) error {
	return w.change(id, false, func(e entry, c catWidget) error {
		if !slices.ContainsFunc(w.styles(c.w), func(s gmcpplus.Style) bool { return s.ID == style }) {
			return fmt.Errorf("%w: style %q", ErrBadValue, style)
		}
		e.put("style", style)
		return nil
	})
}

// WidgetOptions are the other things the player may set. A nil member is left as it is.
type WidgetOptions struct {
	Collapsed *bool
	TitleBar  *bool
	Locked    *bool
	Window    *bool
	TextSize  *float64
	Opacity   *float64 // 0: opaque
	Tab       *string  // a tab group's name ("": none)
}

// SetOptions changes them.
func (w *World) SetOptions(id string, o WidgetOptions) error {
	return w.change(id, false, func(e entry, _ catWidget) error {
		for k, v := range map[string]*bool{"collapsed": o.Collapsed, "titlebar": o.TitleBar, "locked": o.Locked, "window": o.Window} {
			if v != nil {
				e.put(k, *v)
			}
		}
		if o.TextSize != nil {
			e.put("text_size", max(0, min(*o.TextSize, 200)))
		}
		if o.Opacity != nil {
			e.put("opacity", max(0, min(*o.Opacity, 1)))
		}
		if o.Tab != nil {
			e.put("tab", *o.Tab)
		}
		return nil
	})
}

// Pin keeps a widget shown at every place, or stops doing so.
func (w *World) Pin(id string, on bool) error {
	c, ok := find(w.catalogue(), id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoWidget, id)
	}
	if on {
		// its looks here go with it
		if err := w.change(c.id, false, func(entry, catWidget) error { return nil }); err != nil {
			return err
		}
	}
	w.choices.list("pinned", c.id, on)
	return w.save()
}

// SetView chooses the presentation here: Immersive, Widgets or TextOnly.
func (w *World) SetView(view string) error {
	if view != Immersive && view != Widgets && view != TextOnly {
		return fmt.Errorf("%w: view %q", ErrBadValue, view)
	}
	pr := w.presentation()
	w.choices.setView(w.editKey(pr.place), view)
	return w.save()
}

// Reset goes back to the package's default arrangement and view for this place.
func (w *World) Reset() error {
	pr := w.presentation()
	w.choices.reset(placeKeys(pr.place), w.e.caps.Surface)
	return w.save()
}

// ResetAll does so everywhere, and forgets pins and what was not to be offered.
func (w *World) ResetAll() error {
	w.choices.reset(nil, w.e.caps.Surface)
	return w.save()
}

// NeverOffer stops (or resumes) offering a widget.
func (w *World) NeverOffer(id string, never bool) error {
	c, ok := find(w.catalogue(), id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoWidget, id)
	}
	w.choices.list("never_offer", c.id, never)
	return w.save()
}

// Dismiss drops a notice until the player's place changes.
func (w *World) Dismiss(id string) {
	w.dismissed[id] = true
	w.touch()
}
