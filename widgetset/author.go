// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

// author.go: the two layers of a widget. The author's defaults are what the widget itself supplies
// (a built-in's shipped definition, a "@widget {json}" header of its script, a package manifest's
// widget hint, later a probe of its main script); the player's overrides are the fields they
// changed. A saved definition lists the overridden fields in Mine; every other field follows the
// author, so a newer author default reaches a player who never touched that field. When an author's
// defaults change under a field the player overrode, the snapshot in the file says so (Notice) and
// the manager offers the author's value or keeping theirs.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// The fields of a widget the layers cover.
var layerFields = []string{"name", "icon", "region", "when", "never"}

// Author is a snapshot of what a widget's author supplies.
type Author struct {
	Source string `json:"source"` // builtin, header, manifest or probe
	Hash   string `json:"hash"`   // of the fields below: a change means the author changed them
	Name   string `json:"name,omitempty"`
	Icon   string `json:"icon,omitempty"`
	Region string `json:"region,omitempty"`
	When   *Node  `json:"when,omitempty"`
	Never  *Node  `json:"never,omitempty"`
	// Notice lists the overridden fields whose author value changed since the snapshot before.
	Notice []string `json:"notice,omitempty"`
}

// AuthorHost is what a Host adds to read a package's widget hint (its manifest's attributes.widget).
type AuthorHost interface {
	PackageAuthor(pkg string) (json.RawMessage, bool)
}

func (a *Author) seal() {
	b, _ := json.Marshal([]any{a.Name, a.Icon, a.Region, a.When, a.Never})
	h := sha256.Sum256(b)
	a.Hash = hex.EncodeToString(h[:8])
}

func knownDef(id string) (Def, bool) {
	for _, k := range Known {
		if k.ID == id {
			return k, true
		}
	}
	return Def{}, false
}

func authorFromDef(d Def, source string) Author {
	d = normalized(d)
	a := Author{Source: source, Name: d.Name, Icon: d.Icon, Region: d.Region, When: d.When, Never: d.Never}
	a.seal()
	return a
}

// hint is the JSON of a "@widget" header or a manifest's widget hint.
type hint struct {
	Name    string   `json:"name"`
	Icon    string   `json:"icon"`
	Region  string   `json:"region"`
	Suggest []string `json:"suggest"`
	Rules   []Rule   `json:"rules"`
	NotIn   []string `json:"notIn"`
	When    *Node    `json:"when"`
	Never   *Node    `json:"never"`
}

func authorFromHint(raw []byte, source string) (Author, bool) {
	var h hint
	if json.Unmarshal(raw, &h) != nil {
		return Author{}, false
	}
	d := normalized(Def{Name: strings.TrimSpace(h.Name), Icon: strings.TrimSpace(h.Icon), Region: h.Region, Suggest: h.Suggest, Rules: h.Rules, NotIn: h.NotIn, When: h.When, Never: h.Never})
	var err error
	if d.When, err = CleanTree(d.When); err != nil {
		return Author{}, false
	}
	if d.Never, err = CleanTree(d.Never); err != nil {
		return Author{}, false
	}
	switch d.Region {
	case "", "left", "right", "top", "bottom":
	default:
		return Author{}, false
	}
	if len(d.Name) > 100 || len(d.Icon) > 16 {
		return Author{}, false
	}
	return authorFromDef(d, source), true
}

// headerAuthor reads a "// @widget {json}" or "-- @widget {json}" line from the top of a script.
func headerAuthor(path string) (Author, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Author{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), 16384)
	for i := 0; i < 40 && sc.Scan(); i++ {
		l := strings.TrimSpace(sc.Text())
		for _, p := range []string{"// @widget ", "-- @widget "} {
			if rest, ok := strings.CutPrefix(l, p); ok {
				return authorFromHint([]byte(rest), "header")
			}
		}
	}
	return Author{}, false
}

// authorNow is what d's author supplies now, if it supplies anything.
func (s *Set) authorNow(f file, d Def) (Author, bool) {
	if k, ok := knownDef(d.ID); ok {
		return authorFromDef(k, "builtin"), true
	}
	if d.Script != "" {
		if a, ok := headerAuthor(d.Script); ok {
			return a, true
		}
	}
	if h, ok := s.host.(AuthorHost); ok && d.Package != "" {
		if raw, ok := h.PackageAuthor(d.Package); ok {
			if a, ok := authorFromHint(raw, "manifest"); ok {
				return a, true
			}
		}
	}
	if a, ok := f.Authors[d.ID]; ok && a.Source == "probe" {
		return a, true
	}
	return Author{}, false
}

func fieldSame(d Def, a Author, f string) bool {
	switch f {
	case "name":
		return d.Name == a.Name
	case "icon":
		return d.Icon == a.Icon
	case "region":
		return d.Region == a.Region
	case "when":
		return treesEqual(d.When, a.When)
	case "never":
		return treesEqual(d.Never, a.Never)
	}
	return true
}

func takeField(d *Def, a Author, f string) {
	switch f {
	case "name":
		d.Name = a.Name
	case "icon":
		d.Icon = a.Icon
	case "region":
		d.Region = a.Region
	case "when":
		d.When = cloneTree(a.When)
	case "never":
		d.Never = cloneTree(a.Never)
	}
}

// applyAuthor gives a layered definition the author's value in every field the player did not override.
func applyAuthor(d Def, a Author) Def {
	if !d.Layered {
		return d
	}
	for _, f := range layerFields {
		if !slices.Contains(d.Mine, f) {
			takeField(&d, a, f)
		}
	}
	return d
}

// authorChanges brings the snapshots in f up to date with the authors; it reports a change.
func (s *Set) authorChanges(f *file) bool {
	changed := false
	for i, d := range f.Widgets {
		if !d.Layered {
			continue
		}
		a, ok := s.authorNow(*f, d)
		if !ok {
			continue
		}
		if f.Authors == nil {
			f.Authors = map[string]Author{}
		}
		old, had := f.Authors[d.ID]
		if had && old.Hash == a.Hash {
			continue
		}
		changed = true
		if had {
			a.Notice = slices.Clone(old.Notice)
			for _, fl := range d.Mine {
				if !fieldSame(Def{Name: old.Name, Icon: old.Icon, Region: old.Region, When: old.When, Never: old.Never}, a, fl) && !fieldSame(d, a, fl) && !slices.Contains(a.Notice, fl) {
					a.Notice = append(a.Notice, fl)
				}
			}
		}
		f.Authors[d.ID] = a
		f.Widgets[i] = applyAuthor(d, a)
	}
	return changed
}

// RefreshAuthors takes the snapshots again where a script or package changed its defaults, keeping
// the player's overrides. Cheap when nothing changed (it writes nothing).
func (s *Set) RefreshAuthors() error {
	f, err := s.read()
	if err != nil {
		return err
	}
	if !s.authorChanges(&f) {
		return nil
	}
	return s.mutate(func(f *file) error { s.authorChanges(f); return nil })
}

// ApplyDefaults drops every override of a widget: it is the author's again (for a built-in, the
// shipped definition; for a script or package, the snapshot, still loading what it loaded).
func (s *Set) ApplyDefaults(id string) error {
	d, ok := s.Get(id)
	if !ok {
		return noWidget(id)
	}
	err := s.mutate(func(f *file) error {
		i := slices.IndexFunc(f.Widgets, func(x Def) bool { return x.ID == d.ID })
		if i < 0 {
			return nil // the shipped definition already
		}
		cur := f.Widgets[i]
		a, ok := s.authorNow(*f, cur)
		if !ok {
			return errNoAuthor
		}
		if k, isKnown := knownDef(cur.ID); isKnown && cur.Package == k.Package && cur.Script == "" {
			f.Widgets = slices.Delete(f.Widgets, i, i+1)
			delete(f.Authors, cur.ID)
			return nil
		}
		cur.Layered, cur.Mine = true, nil
		f.Widgets[i] = applyAuthor(cur, a)
		if f.Authors == nil {
			f.Authors = map[string]Author{}
		}
		f.Authors[cur.ID] = a
		return nil
	})
	if err != nil {
		return err
	}
	for _, w := range s.host.Worlds() {
		s.Sync(w)
	}
	return nil
}

// KeepMine dismisses "the author's defaults changed": the player's values stay.
func (s *Set) KeepMine(id string) error {
	return s.mutate(func(f *file) error {
		id = strings.ToLower(id)
		if a, ok := f.Authors[id]; ok {
			a.Notice = nil
			f.Authors[id] = a
		}
		return nil
	})
}

var errNoAuthor = errors.New("this widget has no author defaults")

func noWidget(id string) error { return fmt.Errorf("no widget %q; /widget list shows them", id) }

func cloneTree(n *Node) *Node {
	if n == nil {
		return nil
	}
	b, _ := json.Marshal(n)
	var c Node
	_ = json.Unmarshal(b, &c)
	return &c
}
