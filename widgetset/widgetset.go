// SPDX-License-Identifier: GPL-3.0-or-later

// Package widgetset is the player's own list of widgets: what each one loads (an installed
// package, or a script file of theirs) and the worlds it is switched on for.
//
// Definitions and switches are in a file per front end, <data>/widgets.gui.json (the desktop
// client), widgets.tui.json (wpmu) and widgets.web.json (the web client); the old shared
// widgets.json is read as the starting content of a front end that has no file yet. A widget is in one of three states in a world: available (on
// disk, nothing of it runs), enabled (switched on for the world) and loaded (its code runs). One
// that is off is not loaded at all.
//
// Only the player defines a widget or names a script file. What a game sends can do no more than
// make Suggested name a widget that is already defined or available.
package widgetset

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// AllWorlds is the key of the switches that hold in every world.
const AllWorlds = "*"

// Def is one widget definition. Exactly one of Package and Script is set.
type Def struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Package string `json:"package,omitempty"` // an available package's id
	Script  string `json:"script,omitempty"`  // an absolute path, .js or .lua
	Region  string `json:"region,omitempty"`  // left, right, top, bottom
	// When and Never are the expression trees that decide when the widget is suggested: "suggest
	// when" and "never suggest when" (rules.go). The old flat fields below are read, converted and
	// no longer written; Suggest is still written, as the oob names of When, for older clients.
	When  *Node `json:"when,omitempty"`
	Never *Node `json:"never,omitempty"`
	// Old, read only: GMCP names, flat rules, a hold-back list and an allow-only family list.
	Suggest  []string `json:"suggest,omitempty"`
	Rules    []Rule   `json:"rules,omitempty"`
	NotIn    []string `json:"notIn,omitempty"`
	Families []string `json:"families,omitempty"`
	// Layered says the widget has an author (author.go): the fields not in Mine follow the author's
	// defaults, those in Mine (name, icon, region, rules, notIn) are the player's own.
	Layered bool     `json:"layered,omitempty"`
	Mine    []string `json:"mine,omitempty"`
	// Overridden marks a first-party widget whose definition the player changed.
	Overridden bool `json:"overridden,omitempty"`
	// BuiltIn says the widget is the one an installed package declares (attributes.widget); it is
	// never written to the file. Declared marks a saved definition (the player's changes to such a
	// widget) as the package's: it is listed only while the package is installed.
	BuiltIn  bool `json:"builtIn,omitempty"`
	Declared bool `json:"declared,omitempty"`
}

// Title is the name shown.
func (d Def) Title() string {
	if d.Name != "" {
		return d.Name
	}
	return d.ID
}

// Widgets come from two places only: the player's own definitions (a package or a script they
// pointed a New widget at) and the installed packages that declare themselves a widget with
// attributes.widget in their manifest (descriptor.go). Nothing is listed for a package that is not
// installed. A package's descriptor is the widget's default definition; the player edits it as a
// saved override on top (author.go).

// legacyKnown are the ids and packages of the widgets the client once listed itself, installed or
// not. A saved definition of one of them (an override the player made) is the package's widget:
// it hides with the package and returns with it, keeping its choices (legacyDeclared).
var legacyKnown = map[string]string{
	"map":    "c/waypointmu/waypoint-mapper",
	"vitals": "c/waypointmu/waypoint-vitals",
	"chat":   "c/waypointmu/waypoint-chat",
	"room":   "c/waypointmu/waypoint-room",
}

// oldPackages are the package ids the first-party widgets were once defined with; they never matched
// an installed package. A definition that still names one means the package that replaced it.
var oldPackages = map[string]string{
	"c/waypointmu/object-editor": "c/waypointmu/object-editor-client",
	"c/waypointmu/map":           "c/waypointmu/waypoint-mapper",
	"c/waypointmu/vitals":        "c/waypointmu/waypoint-vitals",
	"c/waypointmu/chat":          "c/waypointmu/waypoint-chat",
}

type file struct {
	Schema  int   `json:"schema"`
	Widgets []Def `json:"widgets"`
	// Authors are the snapshots of what each layered widget's author supplied (author.go).
	Authors map[string]Author `json:"authors,omitempty"`
	// On lists the widgets switched on, by world key or AllWorlds; Off the worlds that switched
	// one off that is on in all worlds.
	On  map[string][]string `json:"on,omitempty"`
	Off map[string][]string `json:"off,omitempty"`
	// Immersive lists, by world key, the widgets also shown beside a game's immersive screen, and
	// how: ImmersiveDock or ImmersiveFloat.
	Immersive map[string]map[string]string `json:"immersive,omitempty"`
}

// How a widget shows in Immersive View: docked (the game's screen makes room) or floating over it.
const (
	ImmersiveDock  = "dock"
	ImmersiveFloat = "float"
)

// SetImmersive says whether a widget also shows in world's Immersive View: "" no, else how.
func (s *Set) SetImmersive(world, id, mode string) error {
	d, ok := s.Get(id)
	if !ok {
		return fmt.Errorf("no widget %q", id)
	}
	if world == "" || mode != "" && mode != ImmersiveDock && mode != ImmersiveFloat {
		return errors.New("bad Immersive View choice")
	}
	return s.mutate(func(f *file) error {
		k := key(world)
		if mode == "" {
			delete(f.Immersive[k], d.ID)
			return nil
		}
		if f.Immersive == nil {
			f.Immersive = map[string]map[string]string{}
		}
		if f.Immersive[k] == nil {
			f.Immersive[k] = map[string]string{}
		}
		f.Immersive[k][d.ID] = mode
		return nil
	})
}

// ImmersivePackage reports whether the package pkg backs a widget that shows in world's
// Immersive View.
func (s *Set) ImmersivePackage(world, pkg string) bool {
	f, err := s.read()
	if err != nil || pkg == "" {
		return false
	}
	m := f.Immersive[key(world)]
	if len(m) == 0 {
		return false
	}
	for _, d := range s.defs(f) {
		if m[d.ID] != "" && strings.EqualFold(d.Package, pkg) {
			return true
		}
	}
	return false
}

// Host is what a client does for the set. Every method runs where the client's scripts run.
type Host interface {
	// LoadScript runs the player's script file in world, as /loadjs or /loadlua does.
	LoadScript(world, path string) error
	// UnloadScript removes what LoadScript ran, and everything it made.
	UnloadScript(world, path string)
	// ScriptLoaded reports whether path runs (or is starting) in world.
	ScriptLoaded(world, path string) bool
	// Packages is the client's package manager.
	Packages() *mpkg.Manager
	// Worlds are the worlds that are open now.
	Worlds() []string
}

// FamilyHost is what a Host adds to hold suggestions back by game family. known is false until the
// world's game type is settled (detected or chosen); family is "" for the type "other".
type FamilyHost interface {
	GameFamily(world string) (family string, known bool)
}

// Set is a front end's view of its widgets file (widgets.<front>.json).
type Set struct {
	dir   string
	front string // gui, tui or web: the front end whose file this is
	host  Host
	now   func() time.Time

	mu      sync.Mutex
	seen    map[string]map[string]bool // world -> GMCP message names seen, lower case
	hinted  map[string]map[string]bool // world -> widget ids already suggested in passing
	textHit map[string]map[string]bool // world -> widget ids whose text rule matched
	autoRun map[string]map[string]bool // world -> widget ids Reconcile started because a rule matched
	rates   map[string]*rate
	text    *textState

	regions   map[string]string // script owner -> the region chosen for it (RegionFor)
	regionsAt time.Time
}

// The front ends, each with a file of its own in the data folder.
const (
	FrontGUI = "gui" // the desktop client
	FrontTUI = "tui" // wpmu, the terminal client
	FrontWeb = "web" // the web client
)

// New is the set of a front end ("gui", "tui" or "web") in a data folder (~/.wpmu). It reads and
// writes only that front end's file, widgets.<front>.json. While that file does not exist, the old
// shared widgets.json is read as its starting content (it is never changed or deleted: older
// clients still use it); the first save writes the front end's own file.
func New(dataDir, front string, h Host) *Set {
	switch front {
	case FrontGUI, FrontTUI, FrontWeb:
	default:
		front = FrontGUI
	}
	return &Set{dir: dataDir, front: front, host: h, now: time.Now,
		seen: map[string]map[string]bool{}, hinted: map[string]map[string]bool{}, textHit: map[string]map[string]bool{}, rates: map[string]*rate{}}
}

// Front is the front end the set is for.
func (s *Set) Front() string { return s.front }

// Path is where the front end's file is.
func (s *Set) Path() string { return filepath.Join(s.dir, "widgets."+s.front+".json") }

// LegacyPath is the shared file older clients wrote, read until the front end has its own.
func (s *Set) LegacyPath() string { return filepath.Join(s.dir, "widgets.json") }

func (s *Set) read() (file, error) {
	f := file{Schema: 1}
	path := s.Path()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		path = s.LegacyPath()
		b, err = os.ReadFile(path)
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return f, err
	default:
		if err := json.Unmarshal(b, &f); err != nil {
			return f, fmt.Errorf("%s cannot be read: %w", path, err)
		}
	}
	for i := range f.Widgets {
		if legacyDeclared(f.Widgets[i]) {
			f.Widgets[i].Declared = true
		}
	}
	if f.On == nil {
		f.On = map[string][]string{}
	}
	if f.Off == nil {
		f.Off = map[string][]string{}
	}
	return f, nil
}

func (s *Set) mutate(fn func(f *file) error) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	unlock, err := ledger.LockFile(s.Path())
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	if err := fn(&f); err != nil {
		return err
	}
	s.mu.Lock()
	s.text = nil // the text rules are read again
	s.mu.Unlock()
	f.Schema = 1
	if f.Widgets == nil {
		f.Widgets = []Def{}
	}
	for _, m := range []map[string][]string{f.On, f.Off} {
		for k, l := range m {
			if len(l) == 0 {
				delete(m, k)
			}
		}
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path())
}

func key(world string) string {
	if world == AllWorlds {
		return AllWorlds
	}
	return mpkg.SafeWorld(world)
}

func add(l []string, id string) []string {
	if slices.Contains(l, id) {
		return l
	}
	return append(l, id)
}

func drop(l []string, id string) []string {
	return slices.DeleteFunc(slices.Clone(l), func(x string) bool { return x == id })
}

// defs are the file's definitions and the widgets of the installed packages that declare one, each as
// it reads now: layered fields follow the author, old Suggest and Families are rules and NotIn. A
// package that is not installed contributes nothing; a saved override of its widget is kept in the
// file (with the player's switches) and listed again when the package is.
func (s *Set) defs(f file) []Def {
	decl := s.declared()
	out := make([]Def, 0, len(f.Widgets)+len(decl))
	have := map[string]bool{}
	for _, d := range f.Widgets {
		d.Package = s.installedID(d.Package)
		if d.Declared && !s.available(d.Package) {
			continue // the package is gone: so is its widget
		}
		if d.Layered {
			if a, ok := s.authorNow(f, d); ok {
				d = applyAuthor(normalized(d), a)
			}
		}
		if k, ok := declaredBy(decl, d.ID); ok && k.Package == d.Package && d.Script == "" {
			d.BuiltIn, d.Overridden = true, true
		}
		out = append(out, normalized(d))
		have[d.ID] = true
	}
	for _, d := range decl {
		if !have[d.ID] {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title()) < strings.ToLower(out[j].Title()) })
	return out
}

func declaredBy(l []Def, id string) (Def, bool) {
	for _, d := range l {
		if d.ID == id {
			return d, true
		}
	}
	return Def{}, false
}

func (s *Set) available(id string) bool {
	_, ok := s.find(id)
	return ok
}

// installedID is the id of the installed package a widget naming id loads: id itself, or the one
// that replaced an old first-party id; id when neither is installed.
func (s *Set) installedID(id string) string {
	if got, ok := s.find(id); ok {
		return got
	}
	return id
}

func (s *Set) find(id string) (string, bool) {
	m := s.host.Packages()
	if m == nil || id == "" {
		return "", false
	}
	want := id
	if n, ok := oldPackages[strings.ToLower(id)]; ok {
		want = n
	}
	var alias string
	for _, it := range m.LibraryItems() {
		switch {
		case strings.EqualFold(it.ID, id):
			return it.ID, true
		case strings.EqualFold(it.ID, want):
			alias = it.ID
		}
	}
	return alias, alias != ""
}

// Get is the definition of id (or of the one widget with that name).
func (s *Set) Get(id string) (Def, bool) {
	f, err := s.read()
	if err != nil {
		return Def{}, false
	}
	l := s.defs(f)
	for _, d := range l {
		if strings.EqualFold(d.ID, id) {
			return d, true
		}
	}
	for _, d := range l {
		if strings.EqualFold(d.Title(), id) {
			return d, true
		}
	}
	return Def{}, false
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

var reserved = []string{"new", "on", "off", "delete", "list", "help", "all"}

// Target fills in Package or Script from what the player wrote: a path to a .js or .lua file
// (relative names are in <data>/js and <data>/lua, as for /loadjs and /loadlua), else a
// package id.
func (s *Set) Target(d *Def, what string) {
	d.Package, d.Script = "", ""
	switch strings.ToLower(filepath.Ext(what)) {
	case ".js", ".lua":
		d.Script = s.resolve(what)
	default:
		d.Package = what
	}
}

func (s *Set) resolve(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, rest)
		}
	}
	if !filepath.IsAbs(p) {
		dir := "js"
		if strings.EqualFold(filepath.Ext(p), ".lua") {
			dir = "lua"
		}
		p = filepath.Join(s.dir, dir, filepath.FromSlash(p))
	}
	return filepath.Clean(p)
}

// Define writes a definition. replacing is the id it had before when it is an edit, "" for a new
// one. Only the player's own action may call it.
func (s *Set) Define(d Def, replacing string) error {
	d.ID = strings.ToLower(strings.TrimSpace(d.ID))
	d.Name = strings.TrimSpace(d.Name)
	d.Icon = strings.TrimSpace(d.Icon)
	d.BuiltIn = false
	if !idPattern.MatchString(d.ID) || slices.Contains(reserved, d.ID) {
		return fmt.Errorf("%q cannot be a widget's id: use letters, digits, - . _", d.ID)
	}
	d.Package = strings.TrimSpace(d.Package)
	d.Declared = false
	if d.Script != "" {
		d.Script = s.resolve(strings.TrimSpace(d.Script))
		if e := strings.ToLower(filepath.Ext(d.Script)); e != ".js" && e != ".lua" {
			return errors.New("a widget's script is a .js or .lua file")
		}
		if st, err := os.Stat(d.Script); err != nil || st.IsDir() {
			return fmt.Errorf("there is no file %s", d.Script)
		}
	}
	if (d.Script == "") == (d.Package == "") {
		return errors.New("a widget loads one thing: a package or a script file")
	}
	if d.Package != "" && !s.available(d.Package) {
		return fmt.Errorf("there is no package %q here (/package list), and it does not end in .js or .lua", d.Package)
	}
	if d.Package != "" {
		d.Package = s.installedID(d.Package)
		if k, ok := s.declaredDef(d.ID); ok && k.Package == d.Package {
			d.Declared = true
		}
	}
	switch d.Region {
	case "", "left", "right", "top", "bottom":
	default:
		return errors.New("a widget's region is left, right, top or bottom")
	}
	d = normalized(d)
	var err error
	if d.When, err = CleanTree(d.When); err != nil {
		return err
	}
	if d.Never, err = CleanTree(d.Never); err != nil {
		return err
	}
	replacing = strings.ToLower(replacing)
	var old Def
	had := false
	if replacing != "" {
		if old, had = s.Get(replacing); had && (old.Script != d.Script || old.Package != d.Package || old.ID != d.ID) && !old.BuiltIn {
			s.unloadEverywhere(old)
		}
	}
	err = s.mutate(func(f *file) error {
		for _, x := range f.Widgets {
			if x.ID == d.ID && x.ID != replacing {
				return fmt.Errorf("there is a widget %q already", d.ID)
			}
		}
		if replacing != "" && replacing != d.ID {
			for _, m := range []map[string][]string{f.On, f.Off} {
				for k, l := range m {
					if slices.Contains(l, replacing) {
						m[k] = add(drop(l, replacing), d.ID)
					}
				}
			}
		}
		f.Widgets = slices.DeleteFunc(f.Widgets, func(x Def) bool { return x.ID == d.ID || x.ID == replacing })
		// the author's layer: what differs from it is the player's (Mine), the rest follows it
		d.Layered, d.Mine = false, nil
		if a, ok := s.authorNow(*f, d); ok {
			d.Layered = true
			for _, fl := range layerFields {
				if !fieldSame(d, a, fl) {
					d.Mine = append(d.Mine, fl)
				}
			}
			if f.Authors == nil {
				f.Authors = map[string]Author{}
			}
			f.Authors[d.ID] = a
			if k, isKnown := s.declaredDef(d.ID); isKnown && len(d.Mine) == 0 && d.Package == k.Package && d.Script == "" {
				return nil // nothing of the shipped definition changed: no override
			}
		}
		// old clients read Suggest: keep the oob rules there too
		d.Suggest = nil
		oobNames(d.When, false, &d.Suggest)
		f.Widgets = append(f.Widgets, d)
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

// Delete removes a definition of the player's and unloads its script. A package stays installed
// and as it is.
func (s *Set) Delete(id string) error {
	d, ok := s.Get(id)
	if !ok {
		return fmt.Errorf("no widget %q; /widget list shows them", id)
	}
	if d.BuiltIn {
		return fmt.Errorf("%s comes from its package; /widget off %s switches it off, and removing the package (Package Manager) takes it away (Apply defaults in the Widget Manager undoes your changes)", d.Title(), d.ID)
	}
	s.unloadEverywhere(d)
	return s.mutate(func(f *file) error {
		f.Widgets = slices.DeleteFunc(f.Widgets, func(x Def) bool { return x.ID == d.ID })
		delete(f.Authors, d.ID)
		for _, m := range []map[string][]string{f.On, f.Off} {
			for k, l := range m {
				m[k] = drop(l, d.ID)
			}
		}
		return nil
	})
}

func (s *Set) unloadEverywhere(d Def) {
	if d.Script == "" {
		return
	}
	for _, w := range s.host.Worlds() {
		if s.host.ScriptLoaded(w, d.Script) {
			s.host.UnloadScript(w, d.Script)
		}
	}
}

// Status is a widget as one world sees it.
type Status struct {
	Def
	Enabled   bool   `json:"enabled"`           // switched on for the world
	Loaded    bool   `json:"loaded"`            // its code runs
	All       bool   `json:"all"`               // switched on for all worlds
	Suggested bool   `json:"suggested"`         // the game sent what it waits for, and it is off
	Missing   string `json:"missing,omitempty"` // why it cannot load
	// Held says why the game is not offering this widget: it suits other kinds of game.
	Held string `json:"held,omitempty"`
	// Why says what makes it suggested (a rule that matched), in plain words.
	Why string `json:"why,omitempty"`
	// Defaults are the author's values (the layer under the player's overrides); AuthorChanged lists
	// the overridden fields whose author value has changed since the player last looked.
	Defaults *Author `json:"defaults,omitempty"`
	// Activation is a package widget's real switches (default, the world's choice, removal).
	Activation *mpkg.Activation `json:"activation,omitempty"`
	// Resolved is the state the layers (built-in, the manifest's defaults, the game type's rules,
	// the player's settings) settled on, with the reason: what the Package Manager shows.
	Resolved *mpkg.Resolved `json:"resolved,omitempty"`
	// Source says why the widget is on or off in the world: "rule" (a suggestion rule matched and
	// the player made no choice: it shows by itself), "you" (the player turned it on), "default"
	// (it is on by default), "off" (the player turned it off or took it out of the world), or ""
	// (nothing has switched it). Label is that in the words the Manager shows.
	Source string `json:"source,omitempty"`
	Label  string `json:"label,omitempty"`
	// Immersive is how it also shows in the world's Immersive View ("" it does not).
	Immersive string `json:"immersive,omitempty"`
	// Auto: it is on only because a rule matched (Enabled is true, nothing was saved).
	Auto          bool     `json:"auto,omitempty"`
	AuthorChanged []string `json:"authorChanged,omitempty"`
}

// List is every widget as world sees it ("" is no world: only what is on for all).
func (s *Set) List(world string) ([]Status, error) {
	f, err := s.read()
	if err != nil {
		return nil, err
	}
	var out []Status
	for _, d := range s.defs(f) {
		out = append(out, s.status(f, world, d))
	}
	return out, nil
}

func (s *Set) status(f file, world string, d Def) Status {
	st := Status{Def: d, All: slices.Contains(f.On[AllWorlds], d.ID)}
	k := key(world)
	st.Immersive = f.Immersive[k][d.ID]
	if d.Script != "" {
		st.Enabled = slices.Contains(f.On[k], d.ID) || st.All && !slices.Contains(f.Off[k], d.ID)
		switch {
		case slices.Contains(f.On[k], d.ID):
			st.Source = "you"
		case st.Enabled:
			st.Source = "default"
		case slices.Contains(f.Off[k], d.ID):
			st.Source = "off"
		}
		if _, err := os.Stat(d.Script); err != nil {
			st.Missing = "the file " + d.Script + " is gone"
		}
		st.Loaded = world != "" && s.host.ScriptLoaded(world, d.Script)
	} else if !s.available(d.Package) {
		st.Missing = "the package " + d.Package + " is not installed"
	} else if mpkg.IsStdID(d.Package) {
		// one source of truth: the package's own switches (its default, the world's choice, an
		// off override), the same record the Package Manager shows
		m := s.host.Packages()
		a := m.PackageActivation(world, d.Package)
		st.Activation = &a
		st.Enabled, st.All = a.Active, a.ByDefault && !a.Suspended
		switch {
		case a.Active && a.Choice == "on":
			st.Source = "you"
		case a.Active:
			st.Source = "default"
			// on only because it is on by default (the player chose nothing): a game its "never"
			// rule excludes holds it back, visibly. An explicit "on" or "off" never gets here.
			if a.Choice == "" && !a.ClientWide {
				if why, held := s.neverHolds(world, d); held {
					st.Enabled, st.Source, st.Held = false, "held", "it suits other kinds of game ("+why+")"
				} else if why, held := s.scopeHolds(world, d); held {
					st.Enabled, st.Source, st.Held = false, "held", why
				}
			}
		case a.Choice == "off" || a.Removed || a.Suspended:
			st.Source = "off"
		}
		if world != "" {
			act, _ := m.ActivationState(world, d.Package)
			st.Loaded = act == mpkg.ActRunning || m.PackageRunning(world, d.Package)
		}
	} else if world != "" {
		// a package's switch is its activation in the world, however it was made
		act, _ := s.host.Packages().ActivationState(world, d.Package)
		switch act {
		case "", mpkg.ActInactive, mpkg.ActExcluded:
			st.Enabled = st.All && !slices.Contains(f.Off[k], d.ID)
		default:
			st.Enabled = true
			st.Source = "you"
			st.Loaded = act == mpkg.ActRunning
		}
	} else {
		st.Enabled = st.All
	}
	if a, ok := s.authorNow(f, d); ok {
		st.Defaults = &a
		if sn, had := f.Authors[d.ID]; had {
			st.AuthorChanged = sn.Notice
		}
	}
	if !st.Enabled && st.Missing == "" {
		if v := s.evaluate(world, d); v.matched {
			st.Why = v.why
			if v.held != "" {
				st.Held = v.held
			}
			st.Suggested = v.held == ""
			switch {
			case st.Source == "off":
				// the player's own choice wins: no nagging, no automatic switch
				st.Suggested = false
			case st.Suggested && st.Missing == "" && world != "" && s.autoCapable(d):
				// a rule matched and the player decided nothing: the widget shows by itself
				st.Enabled, st.Auto, st.Suggested, st.Source = true, true, false, "rule"
				st.Loaded = s.running(world, d)
			}
		}
	}
	st.Resolved = s.resolved(world, d, st)
	st.Label = s.label(st, d)
	return st
}

// scopeHolds says whether the game type holds back a default the package's manifest declares for
// the widget (defaults.scope): the default stays what it was until the type is settled and allows it.
func (s *Set) scopeHolds(world string, d Def) (string, bool) {
	if world == "" {
		return "", false
	}
	decl, ok := s.manifestDecl(d)
	if !ok || !decl.ActiveByDefault {
		return "", false
	}
	g, have := s.game(world)
	if ok, why := decl.Scope(g.Type, have && g.Known); !ok {
		return why, true
	}
	return "", false
}

// manifestDecl is the default the widget's package declares for it.
func (s *Set) manifestDecl(d Def) (mpkg.DefaultDecl, bool) {
	m := s.host.Packages()
	if m == nil || d.Script != "" || !mpkg.IsStdID(d.Package) {
		return mpkg.DefaultDecl{}, false
	}
	decls, ok := m.DeclaredDefaults(d.Package)
	if !ok || !decls.Any() {
		return mpkg.DefaultDecl{}, false
	}
	return decls.For(d.ID), true
}

// resolved records the state of a package widget and why (nil for a script or a package that is not
// of the standard): the manifest's defaults under the game type's rules under the player's settings.
func (s *Set) resolved(world string, d Def, st Status) *mpkg.Resolved {
	m := s.host.Packages()
	if m == nil || d.Script != "" || !mpkg.IsStdID(d.Package) || st.Missing != "" {
		return nil
	}
	g, have := s.game(world)
	held := st.Held
	if st.Source == "off" {
		held = ""
	}
	r := m.ResolveFor(world, d.Package, d.ID, g.Type, have && g.Known, st.Source == "rule", st.Why, held)
	return &r
}

// neverHolds says whether d's "never" rule matches the world's settled game (and why, in plain
// words). An unknown game type does not hold anything: a default stays what it was.
func (s *Set) neverHolds(world string, d Def) (string, bool) {
	if d.Never == nil || world == "" {
		return "", false
	}
	c := s.ctx(world, d, "")
	if !c.haveGame {
		return "", false
	}
	if n := c.node(*d.Never); n.t == triYes {
		return n.why, true
	}
	return "", false
}

// autoCapable says whether a matched rule may switch d on by itself: a package of the standard
// (whose running is separate from its switches, so nothing is saved). The player's own scripts and
// other packages stay suggestions: they run code the rule did not vouch for.
func (s *Set) autoCapable(d Def) bool {
	return d.Script == "" && mpkg.IsStdID(d.Package)
}

// running says whether the widget's code runs in world.
func (s *Set) running(world string, d Def) bool {
	if d.Script != "" {
		return s.host.ScriptLoaded(world, d.Script)
	}
	m := s.host.Packages()
	return m != nil && m.PackageRunning(world, d.Package)
}

// label is the Manager's one line on why the widget is on or off here.
func (s *Set) label(st Status, d Def) string {
	switch st.Source {
	case "rule":
		return "On: matched rule " + RuleSummary(d, nil) + " (" + st.Why + ")"
	case "you":
		return "On: you turned it on"
	case "default":
		return "On: on by default"
	case "held":
		return "Off: held back, " + st.Held + "; turn it on here if you want it"
	case "off":
		if st.Activation != nil && st.Activation.Removed {
			return "Off: removed from this world"
		}
		return "Off: you turned it off"
	}
	if st.Enabled {
		return "On"
	}
	if st.Held != "" {
		return "Off: " + st.Held
	}
	if st.Suggested {
		return "Off: suggested (" + st.Why + ")"
	}
	return "Off"
}

// Reconcile starts the widgets whose rules match world and that the player has made no choice
// about, and stops those it started that no longer match (a game type that settled, a rule that
// was edited). It returns the widgets it started. A script or package the player switched on or
// off is never touched. Call it whenever what the rules look at may have changed.
func (s *Set) Reconcile(world string) []Def {
	if world == "" {
		return nil
	}
	f, err := s.read()
	if err != nil {
		return nil
	}
	var started []Def
	for _, d := range s.defs(f) {
		st := s.status(f, world, d)
		s.mu.Lock()
		mine := s.autoRun[world][d.ID]
		s.mu.Unlock()
		switch {
		case st.Source == "held" && d.Script == "":
			// on only by default, and the game holds it back: stop it if the default started it
			if m := s.host.Packages(); m != nil && m.PackageRunning(world, d.Package) {
				_ = m.Stop(world, d.Package)
			}
			if mine {
				s.setAuto(world, d.ID, false)
			}
		case st.Auto && !st.Loaded:
			if d.Script != "" {
				err = s.host.LoadScript(world, d.Script)
			} else {
				err = s.host.Packages().RunPackage(world, d.Package)
			}
			if err == nil {
				s.setAuto(world, d.ID, true)
				started = append(started, d)
			}
		case st.Auto:
			s.setAuto(world, d.ID, true)
		case mine:
			s.setAuto(world, d.ID, false)
			if st.Enabled { // the player has switched it on since: it stays
				continue
			}
			if d.Script != "" {
				s.host.UnloadScript(world, d.Script)
			} else if m := s.host.Packages(); m != nil {
				_ = m.Stop(world, d.Package)
			}
		}
	}
	return started
}

func (s *Set) setAuto(world, id string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoRun == nil {
		s.autoRun = map[string]map[string]bool{}
	}
	if s.autoRun[world] == nil {
		s.autoRun[world] = map[string]bool{}
	}
	if on {
		s.autoRun[world][id] = true
	} else {
		delete(s.autoRun[world], id)
	}
}

// ReconcileAll is Reconcile in every open world.
func (s *Set) ReconcileAll() []Def {
	var out []Def
	for _, w := range s.host.Worlds() {
		out = append(out, s.Reconcile(w)...)
	}
	return out
}

// On switches a widget on in world, or in all worlds, and loads it in the worlds that are open.
// It returns what to tell the player.
func (s *Set) On(world, id string, all bool) (string, error) {
	d, ok := s.Get(id)
	if !ok {
		return "", fmt.Errorf("no widget %q; /widget list shows them, /widget new makes one", id)
	}
	if world == "" && !all {
		return "", errors.New("which world? open one first, or: /widget on " + d.ID + " all")
	}
	if d.Package != "" && !s.available(d.Package) {
		return "", fmt.Errorf("%s is not installed: install %s from the Widget Manager or the Package Manager first", d.Title(), d.Package)
	}
	if mpkg.IsStdID(d.Package) {
		return s.onPackage(world, d, all)
	}
	err := s.mutate(func(f *file) error {
		if all {
			f.On[AllWorlds] = add(f.On[AllWorlds], d.ID)
			for k, l := range f.Off {
				f.Off[k] = drop(l, d.ID)
			}
			return nil
		}
		k := key(world)
		f.Off[k] = drop(f.Off[k], d.ID)
		if d.Script != "" {
			f.On[k] = add(f.On[k], d.ID)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	worlds := []string{world}
	where := " in " + world
	if all {
		worlds, where = s.host.Worlds(), " in all worlds"
	}
	for _, w := range worlds {
		if err := s.load(w, d); err != nil {
			return "", err
		}
	}
	return d.Title() + " is on" + where + ".", nil
}

// onPackage switches a package widget on by writing the package's real activation: in one world
// (that world's own choice), or everywhere (the package's default, with no world holding an
// "off" choice against it).
func (s *Set) onPackage(world string, d Def, all bool) (string, error) {
	m := s.host.Packages()
	if m == nil {
		return "", errors.New("packages are not available here")
	}
	if !all {
		if err := s.load(world, d); err != nil {
			return "", err
		}
		return d.Title() + " is on in " + world + ".", nil
	}
	if err := m.SetPackageDefault(d.Package, true); err != nil {
		return "", err
	}
	if err := m.ClearPackageChoices(d.Package, "off"); err != nil {
		return "", err
	}
	var errs []error
	for _, w := range s.host.Worlds() {
		if err := m.StartPackage(w, d.Package); err != nil {
			errs = append(errs, err)
		}
	}
	return d.Title() + " is on in all worlds.", errors.Join(errs...)
}

// offPackage switches a package widget off: in one world (an "off" choice there, the package
// stays on where it is on by default), or everywhere (no default, no world's "on" choice).
func (s *Set) offPackage(world string, d Def, all bool) (string, error) {
	m := s.host.Packages()
	if m == nil {
		return "", errors.New("packages are not available here")
	}
	if !all {
		// an explicit choice: it also keeps a matching rule from showing the widget again here
		if err := m.SwitchOffIn(world, d.Package); err != nil {
			return "", err
		}
		s.setAuto(world, d.ID, false)
		return d.Title() + " is off in " + world + ".", nil
	}
	for _, w := range s.host.Worlds() {
		if m.PackageActivation(w, d.Package).Active || m.PackageRunning(w, d.Package) {
			if err := m.SwitchOffIn(w, d.Package); err != nil {
				return "", err
			}
			s.setAuto(w, d.ID, false)
		}
	}
	if err := m.SetPackageDefault(d.Package, false); err != nil {
		return "", err
	}
	for _, which := range []string{"on", "off"} {
		if err := m.ClearPackageChoices(d.Package, which); err != nil {
			return "", err
		}
	}
	return d.Title() + " is off in all worlds.", nil
}

// SetDefault switches a widget on or off in every world that made no choice of its own ("all other
// worlds"), and touches no world's own choice, this one's included. Applying the state a widget
// already has is fine: it starts or stops what follows the default again.
func (s *Set) SetDefault(id string, on bool) (string, error) {
	d, ok := s.Get(id)
	if !ok {
		return "", fmt.Errorf("no widget %q; /widget list shows them", id)
	}
	where := " in all other worlds"
	if d.Package != "" && !s.available(d.Package) {
		return "", fmt.Errorf("%s is not installed", d.Title())
	}
	if mpkg.IsStdID(d.Package) {
		m := s.host.Packages()
		if m == nil {
			return "", errors.New("packages are not available here")
		}
		if err := m.SetPackageDefault(d.Package, on); err != nil {
			return "", err
		}
		var errs []error
		for _, w := range s.host.Worlds() {
			a := m.PackageActivation(w, d.Package)
			if a.Choice != "" {
				continue // the world decided for itself
			}
			if on {
				errs = append(errs, m.StartPackage(w, d.Package))
			} else {
				_ = m.Stop(w, d.Package)
			}
		}
		return d.Title() + map[bool]string{true: " is on", false: " is off"}[on] + where + ".", errors.Join(errs...)
	}
	err := s.mutate(func(f *file) error {
		if on {
			f.On[AllWorlds] = add(f.On[AllWorlds], d.ID)
		} else {
			f.On[AllWorlds] = drop(f.On[AllWorlds], d.ID)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	f, _ := s.read()
	for _, w := range s.host.Worlds() {
		k := key(w)
		if slices.Contains(f.Off[k], d.ID) || slices.Contains(f.On[k], d.ID) {
			continue
		}
		switch {
		case on:
			if err := s.load(w, d); err != nil {
				return "", err
			}
		case d.Script != "" && s.host.ScriptLoaded(w, d.Script):
			s.host.UnloadScript(w, d.Script)
		}
	}
	return d.Title() + map[bool]string{true: " is on", false: " is off"}[on] + where + ".", nil
}

func (s *Set) load(world string, d Def) error {
	if d.Script != "" {
		if s.host.ScriptLoaded(world, d.Script) {
			return nil
		}
		return s.host.LoadScript(world, d.Script)
	}
	m := s.host.Packages()
	if m == nil {
		return errors.New("packages are not available here")
	}
	if act, _ := m.ActivationState(world, d.Package); act == mpkg.ActRunning {
		return nil
	}
	var out error
	m.Activate(world, d.Package, mpkg.ActivateOptions{}, func(_ string, err error) { out = err })
	return out
}

// Off switches a widget off in world, or in all worlds, and unloads it.
func (s *Set) Off(world, id string, all bool) (string, error) {
	d, ok := s.Get(id)
	if !ok {
		return "", fmt.Errorf("no widget %q; /widget list shows them", id)
	}
	if world == "" && !all {
		return "", errors.New("which world? open one first, or: /widget off " + d.ID + " all")
	}
	if mpkg.IsStdID(d.Package) {
		return s.offPackage(world, d, all)
	}
	var was []string // the worlds it was on for all of
	err := s.mutate(func(f *file) error {
		if all {
			if slices.Contains(f.On[AllWorlds], d.ID) {
				was = s.host.Worlds()
			}
			for k, l := range f.On {
				f.On[k] = drop(l, d.ID)
			}
			for k, l := range f.Off {
				f.Off[k] = drop(l, d.ID)
			}
			return nil
		}
		k := key(world)
		f.On[k] = drop(f.On[k], d.ID)
		f.Off[k] = add(f.Off[k], d.ID) // an explicit off: a matching rule does not show it here
		return nil
	})
	if err != nil {
		return "", err
	}
	worlds := []string{world}
	where := " in " + world
	if all {
		where = " in all worlds"
		worlds = was
		if d.Script != "" {
			worlds = s.host.Worlds()
		} else if m := s.host.Packages(); m != nil {
			for _, w := range s.host.Worlds() {
				if !slices.Contains(worlds, w) {
					worlds = append(worlds, w)
				}
			}
		}
	}
	for _, w := range worlds {
		if d.Script != "" {
			if s.host.ScriptLoaded(w, d.Script) {
				s.host.UnloadScript(w, d.Script)
			}
			continue
		}
		m := s.host.Packages()
		if m == nil {
			break
		}
		switch act, _ := m.ActivationState(w, d.Package); act {
		case "", mpkg.ActInactive, mpkg.ActExcluded:
		default:
			if _, err := m.Disable(w, d.Package); err != nil {
				return "", err
			}
		}
	}
	return d.Title() + " is off" + where + ".", nil
}

// Sync loads what is switched on for a world and does not run yet. A client calls it when it
// starts a world's scripts and packages, before the world connects. It returns what went wrong.
func (s *Set) Sync(world string) []error {
	if world == "" {
		return nil
	}
	f, err := s.read()
	if err != nil {
		return []error{err}
	}
	k := key(world)
	var errs []error
	for _, d := range s.defs(f) {
		all := slices.Contains(f.On[AllWorlds], d.ID)
		if slices.Contains(f.Off[k], d.ID) {
			continue
		}
		switch {
		case d.Script != "" && (all || slices.Contains(f.On[k], d.ID)):
		case d.Package != "" && all && s.available(d.Package) && !mpkg.IsStdID(d.Package):
			// a package of the standard is started by the package manager from its own switches
		default:
			continue
		}
		if err := s.load(world, d); err != nil {
			errs = append(errs, fmt.Errorf("widget %s: %w", d.ID, err))
		}
	}
	s.Reconcile(world) // what the rules already say (a game type, what was seen before a reconnect)
	return errs
}

// Use is wpmu.use(id): it switches on, for world, the widget id or else the available package id
// (which brings what it depends on). player says the calling code is the player's own; other code
// is refused, as it is for switching a package on.
func (s *Set) Use(world, id string, player bool) error {
	if !player {
		return fmt.Errorf("wpmu.use(%q): only the player switches widgets and packages on (/widget on %s)", id, id)
	}
	if world == "" {
		return errors.New("wpmu.use: no current world")
	}
	if d, ok := s.Get(id); ok {
		f, err := s.read()
		if err != nil {
			return err
		}
		if st := s.status(f, world, d); st.Enabled && st.Loaded {
			return nil
		}
		_, err = s.On(world, d.ID, false)
		return err
	}
	if !s.available(id) {
		return fmt.Errorf("wpmu.use(%q): no widget or installed package of that name", id)
	}
	return s.load(world, Def{ID: id, Package: s.installedID(id)})
}

// Saw notes a GMCP message name a world's game sent, and returns the widgets it newly suggests
// (each once per world). Nothing is loaded.
func (s *Set) Saw(world, name string) []Def {
	if world == "" || name == "" {
		return nil
	}
	n := strings.ToLower(name)
	s.mu.Lock()
	seen := s.seen[world]
	if seen == nil {
		seen = map[string]bool{}
		s.seen[world] = seen
	}
	if seen[n] || len(seen) >= 4096 {
		s.mu.Unlock()
		return nil
	}
	seen[n] = true
	s.mu.Unlock()
	if !s.anyWaitsFor(n) { // most messages: nothing to look up
		return nil
	}
	return append(s.Reconcile(world), s.newlySuggested(world)...)
}

// newlySuggested are the widgets now suggested in world that were not before (each once).
func (s *Set) newlySuggested(world string) []Def {
	l, err := s.List(world)
	if err != nil {
		return nil
	}
	var out []Def
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.hinted[world]
	if h == nil {
		h = map[string]bool{}
		s.hinted[world] = h
	}
	for _, st := range l {
		if st.Suggested && !h[st.ID] {
			h[st.ID] = true
			out = append(out, st.Def)
		}
	}
	return out
}

// anyWaitsFor reports whether some definition is suggested by the message name n (lower case).
func (s *Set) anyWaitsFor(n string) bool {
	f, err := s.read()
	if err != nil {
		return false
	}
	for _, d := range s.defs(f) {
		var names []string
		oobNames(d.When, false, &names)
		for _, want := range names {
			if nameMatches(n, want) {
				return true
			}
		}
	}
	return false
}

// Hint is the one line a terminal shows for a suggestion.
func Hint(d Def) string {
	return fmt.Sprintf("%% This game supports %s: /widget on %s", d.Title(), d.ID)
}

// NewScript writes a starter script for a new widget, in <data>/js or <data>/lua, and returns its
// path. A file that is there already is kept.
func NewScript(dataDir, id, lang string) (string, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("%q cannot be a widget's id: use letters, digits, - . _", id)
	}
	ext, body := "js", "// "+id+": a widget. It runs while it is switched on for a world.\nexport function start() {\n  wpmu.echo(\""+id+" is running\");\n}\n"
	if lang == "lua" {
		ext, body = "lua", "-- "+id+": a widget. It runs while it is switched on for a world.\nwpmu.after(0.1, function() wpmu.echo(\""+id+" is running\") end)\n"
	}
	p := filepath.Join(dataDir, ext, id+"."+ext)
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, []byte(body), 0o644)
}

// RegionFor is the region the player chose for what a script of theirs opens, "" when owner is
// not a widget's script or no region was chosen. owner is a window's owner: "pkg:loadjs:<file>"
// for JavaScript, "pkg:user~lua:<path>" for Lua. Cheap enough to ask while drawing.
func (s *Set) RegionFor(owner string) string {
	st, err := os.Stat(s.Path())
	if err != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.regions == nil || !st.ModTime().Equal(s.regionsAt) {
		f, err := s.read()
		if err != nil {
			return ""
		}
		s.regions, s.regionsAt = map[string]string{}, st.ModTime()
		for _, d := range f.Widgets {
			if d.Script != "" && d.Region != "" {
				s.regions["pkg:user~lua:"+d.Script] = d.Region
				s.regions["pkg:loadjs:"+filepath.Base(d.Script)] = d.Region
			}
		}
	}
	return s.regions[owner]
}
