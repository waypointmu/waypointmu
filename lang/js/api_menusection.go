// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.menu.section: a section of the desktop's brand menu (the WaypointMU dropdown) that an
// official client-level extension owns and replaces as a whole whenever its content changes (the
// recent layouts, say). Needs ui:client. The extension is the section's only writer.
//
//	wpmu.ui.menu.section.set({id, title, order?, group?, icon?, items: [{id, label, checked?, hint?, icon?, run}], footer: [...]})
//	wpmu.ui.menu.section.remove(id)
//
// items come first (a checkmark marks the one in effect), then a separator, then the footer's fixed
// actions. run is called with the name of the world in front when the player clicked ("" when there
// is none). A section with neither is not shown. A host draws Runtimes.MenuSections and answers a
// click with RunMenuSection; Options.OnMenuSections says when the list changed. The same entries
// are offered in the Quick palette by the desktop.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
)

// Limits of a section.
const (
	MaxSectionItems  = 24
	MaxSectionFooter = 8
	MaxMenuSections  = 4 // per package
)

// arrangeOrder is the first order a package may use without ui:chrome.arrange: the built-in blocks
// (RECENT 10, the update strip 15) sort below it.
const arrangeOrder = 100

// mayArrange reports whether the package may place items among the built-in ones: a first-party
// package (signed for c/waypointmu/* by the registry root, Principal.Official; the package never says so
// itself) always, others when ui:chrome.arrange is granted. It is only asked when a call needs it.
func (r *Realm) mayArrange() bool {
	return r.owner.Official || r.check(perm.UIChromeArrange) == nil
}

var iconRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

var sectionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// MenuSectionItem is one entry of a section as a host draws it.
type MenuSectionItem struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Checked bool   `json:"checked,omitempty"`
	Hint    string `json:"hint,omitempty"`
	// Icon is a token the host maps to a glyph ("layout", "star"...); unknown tokens draw none.
	Icon string `json:"icon,omitempty"`
	// Command is set on an entry a manifest declares (launcher): "/name args" is sent as a line
	// to the world in front, anything else is an app action id. Entries a script sets have run instead.
	Command string `json:"command,omitempty"`
}

// MenuSection is a contributed section of the brand menu (the launcher).
type MenuSection struct {
	Package string `json:"package"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	// Order sorts sections (lower first, default 100; below 100 needs ui:chrome.arrange). Group keeps
	// sections together in one block; a block is set off by a divider and has no heading unless the
	// package sets Heading.
	Order   int               `json:"order"`
	Group   string            `json:"group,omitempty"`
	Heading string            `json:"heading,omitempty"`
	Icon    string            `json:"icon,omitempty"`
	Items   []MenuSectionItem `json:"items"`
	Footer  []MenuSectionItem `json:"footer"`
}

type menuSection struct {
	view MenuSection
	cbs  map[string]int // item or footer id -> callback
}

var menuSectionAPI = []APIEntry{
	{"ui.menu.section.set", Sync, []string{"spec"}},
	{"ui.menu.section.remove", Sync, []string{"id"}},
}

func (r *Realm) sectionsChanged() {
	if f := r.rt.rs.o.OnMenuSections; f != nil {
		f()
	}
}

// MenuSections lists every loaded extension's sections, by package then id. Loop only.
func (rs *Runtimes) MenuSections() []MenuSection {
	rt := rs.worlds[""]
	out := []MenuSection{}
	if rt == nil {
		return out
	}
	ids := make([]string, 0, len(rt.realms))
	for id := range rt.realms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := rt.realms[id]
		if r.closed || r.off {
			continue
		}
		sids := make([]string, 0, len(r.sections))
		for s := range r.sections {
			sids = append(sids, s)
		}
		sort.Strings(sids)
		for _, s := range sids {
			out = append(out, r.sections[s].view)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Order < out[j].Order })
	return out
}

// RunMenuSection runs the callback of an item of a section. Loop only.
func (rs *Runtimes) RunMenuSection(pkg, section, item string) error {
	return rs.RunMenuSectionIn(pkg, section, item, "")
}

// RunMenuSectionIn is RunMenuSection with the world in front, which the callback gets. Loop only.
func (rs *Runtimes) RunMenuSectionIn(pkg, section, item, world string) error {
	rt := rs.worlds[""]
	if rt == nil {
		return errors.New("no such menu item")
	}
	r := rt.realms[pkg]
	if r == nil || r.closed || r.off || r.sections[section] == nil {
		return errors.New("no such menu item")
	}
	cb, ok := r.sections[section].cbs[item]
	if !ok {
		return errors.New("no such menu item")
	}
	_, err := r.fire(callHandler, "menu "+section+"/"+item, cb, world)
	return err
}

func parseSectionItems(raw []json.RawMessage, max int, cbs map[string]int, seen map[string]bool) ([]MenuSectionItem, error) {
	if len(raw) > max {
		return nil, fmt.Errorf("a section holds up to %d entries here", max)
	}
	out := make([]MenuSectionItem, 0, len(raw))
	for _, b := range raw {
		var it struct {
			ID      string          `json:"id"`
			Label   string          `json:"label"`
			Checked bool            `json:"checked"`
			Hint    string          `json:"hint"`
			Icon    string          `json:"icon"`
			Run     json.RawMessage `json:"run"`
		}
		var cb struct {
			CB int `json:"$cb"`
		}
		if json.Unmarshal(b, &it) != nil || json.Unmarshal(it.Run, &cb) != nil || cb.CB == 0 {
			return nil, errors.New("an entry is {id, label, run: function}")
		}
		if !sectionIDRe.MatchString(it.ID) || seen[it.ID] {
			return nil, fmt.Errorf("entry id %q: letters, digits . _ -, up to 64, and distinct", it.ID)
		}
		if strings.TrimSpace(it.Label) == "" || len(it.Label) > 120 || len(it.Hint) > 80 || strings.ContainsFunc(it.Label+it.Hint, unicode.IsControl) {
			return nil, errors.New("entry label: 1 to 120 printable characters, hint up to 80")
		}
		seen[it.ID] = true
		cbs[it.ID] = cb.CB
		if !iconRe.MatchString(it.Icon) && it.Icon != "" {
			return nil, errors.New("entry icon: a short lowercase token such as layout or star")
		}
		out = append(out, MenuSectionItem{ID: it.ID, Label: it.Label, Checked: it.Checked, Hint: it.Hint, Icon: it.Icon})
	}
	return out, nil
}

func (r *Realm) needSections() error {
	if !r.clientLevel() {
		return fmt.Errorf("%w: menu sections are for client-level extensions", errPermission)
	}
	return r.check(perm.UIClient)
}

func init() {
	API = append(API, menuSectionAPI...)
	syncFns["ui.menu.section.set"] = func(r *Realm, a args) (any, error) {
		if err := r.needSections(); err != nil {
			return nil, err
		}
		var in struct {
			ID, Title string
			Order     *int              `json:"order"`
			Group     string            `json:"group"`
			Heading   string            `json:"heading"`
			Icon      string            `json:"icon"`
			Items     []json.RawMessage `json:"items"`
			Footer    []json.RawMessage `json:"footer"`
		}
		if len(a) < 1 || json.Unmarshal(a[0], &in) != nil || !sectionIDRe.MatchString(in.ID) {
			return nil, errors.New("section.set: {id, title, items, footer} expected")
		}
		if strings.TrimSpace(in.Title) == "" || len(in.Title) > 60 || strings.ContainsFunc(in.Title, unicode.IsControl) {
			return nil, errors.New("section.set: a title of 1 to 60 printable characters")
		}
		if len(in.Group) > 40 || len(in.Heading) > 40 || strings.ContainsFunc(in.Heading, unicode.IsControl) || strings.ContainsFunc(in.Group, unicode.IsControl) || (in.Icon != "" && !iconRe.MatchString(in.Icon)) {
			return nil, errors.New("section.set: group up to 40 printable characters, icon a short lowercase token")
		}
		order := 100
		if in.Order != nil {
			order = *in.Order
		}
		if order < -1000 || order > 1000 {
			return nil, errors.New("section.set: order between -1000 and 1000")
		}
		// below 100 is among the built-in blocks: that is ui:chrome.arrange (c/waypointmu/* needs no prompt);
		// without it the block sorts after them
		if order < arrangeOrder && !r.mayArrange() {
			order = arrangeOrder
		}
		if _, replace := r.sections[in.ID]; !replace && len(r.sections) >= MaxMenuSections {
			return nil, fmt.Errorf("section.set: a package may own %d sections", MaxMenuSections)
		}
		s := &menuSection{cbs: map[string]int{}}
		seen := map[string]bool{}
		items, err := parseSectionItems(in.Items, MaxSectionItems, s.cbs, seen)
		if err != nil {
			return nil, fmt.Errorf("section.set: %w", err)
		}
		footer, err := parseSectionItems(in.Footer, MaxSectionFooter, s.cbs, seen)
		if err != nil {
			return nil, fmt.Errorf("section.set: footer: %w", err)
		}
		s.view = MenuSection{Package: r.id, ID: in.ID, Title: in.Title, Order: order, Group: in.Group, Heading: in.Heading, Icon: in.Icon, Items: items, Footer: footer}
		if r.sections == nil {
			r.sections = map[string]*menuSection{}
		}
		r.sections[in.ID] = s
		r.sectionsChanged()
		return nil, nil
	}
	syncFns["ui.menu.section.remove"] = func(r *Realm, a args) (any, error) {
		if err := r.needSections(); err != nil {
			return nil, err
		}
		if _, ok := r.sections[a.str(0)]; !ok {
			return false, nil
		}
		delete(r.sections, a.str(0))
		r.sectionsChanged()
		return true, nil
	}
}
