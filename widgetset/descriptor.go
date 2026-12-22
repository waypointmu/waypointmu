// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

// descriptor.go: the widgets installed packages declare. A package's manifest says it is a widget with
// attributes.widget (read in pkg/mpkg, handed here as raw JSON by package id):
//
//	{"id": "map", "name": "Map", "icon": "◈", "region": "right",
//	 "when":  <rule tree>,   "suggest the widget when" (the Widget Manager's expression tree)
//	 "never": <rule tree>,   "never suggest it when" (a held-back family is a game rule here)
//	 "options": [...]}       reserved for the widget's settings; read and not used yet
//
// id is the widget's id (the package's short name when absent); name, icon, region, when and never are
// the widget's default definition. The old flat fields suggest (GMCP names), rules and notIn (families)
// are read too. A descriptor that is not valid (a bad id, region or tree) makes no widget. Only
// packages that are installed are asked: nothing is known of any other.

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
)

// DescriptorHost is what a Host adds to say which installed packages declare a widget: the raw
// attributes.widget of each, by package id.
type DescriptorHost interface {
	WidgetDescriptors() map[string]json.RawMessage
}

// Descriptor is the checked content of an attributes.widget.
type Descriptor struct {
	ID      string
	Package string
	Author  Author
}

func (s *Set) descriptors() map[string]json.RawMessage {
	if h, ok := s.host.(DescriptorHost); ok {
		return h.WidgetDescriptors()
	}
	return nil
}

// ParseDescriptor checks one attributes.widget of package pkg.
func ParseDescriptor(pkg string, raw []byte) (Descriptor, bool) {
	a, ok := authorFromHint(raw, "manifest")
	if !ok {
		return Descriptor{}, false
	}
	var h struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &h)
	id := strings.ToLower(strings.TrimSpace(h.ID))
	if id == "" {
		id = strings.ToLower(pkg)
		if i := strings.LastIndex(id, "/"); i >= 0 {
			id = id[i+1:]
		}
	}
	if !idPattern.MatchString(id) || slices.Contains(reserved, id) {
		return Descriptor{}, false
	}
	return Descriptor{ID: id, Package: pkg, Author: a}, true
}

// declared are the widgets of the installed packages that declare one, in package order. Where two
// packages declare the same id the first one keeps it.
func (s *Set) declared() []Def {
	raws := s.descriptors()
	ids := make([]string, 0, len(raws))
	for id := range raws {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []Def
	seen := map[string]bool{}
	for _, pk := range ids {
		d, ok := ParseDescriptor(pk, raws[pk])
		if !ok || seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		out = append(out, normalized(Def{ID: d.ID, Name: d.Author.Name, Icon: d.Author.Icon, Package: pk, Region: d.Author.Region,
			When: d.Author.When, Never: d.Author.Never, BuiltIn: true}))
	}
	return out
}

// declaredDef is the widget id of an installed package, if one declares it.
func (s *Set) declaredDef(id string) (Def, bool) {
	for _, d := range s.declared() {
		if d.ID == id {
			return d, true
		}
	}
	return Def{}, false
}

// packageAuthor is what an installed package's descriptor supplies as the defaults of a widget
// that loads it.
func (s *Set) packageAuthor(pkg string) (Author, bool) {
	raws := s.descriptors()
	for id, raw := range raws {
		if strings.EqualFold(id, pkg) {
			if d, ok := ParseDescriptor(id, raw); ok {
				return d.Author, true
			}
		}
	}
	return Author{}, false
}

// legacyDeclared says a saved definition is the override of a widget the client once listed itself.
func legacyDeclared(d Def) bool {
	pk, ok := legacyKnown[d.ID]
	if !ok || d.Script != "" {
		return false
	}
	return strings.EqualFold(d.Package, pk) || strings.EqualFold(d.Package, oldPackageOf(pk))
}

func oldPackageOf(pk string) string {
	for old, now := range oldPackages {
		if now == pk {
			return old
		}
	}
	return ""
}
