// SPDX-License-Identifier: GPL-3.0-or-later

// Package widgetset is the player's own list of widgets: what each one loads (an installed
// package, or a script file of theirs) and the worlds it is switched on for.
//
// Definitions and switches are in one file, <data>/widgets.json, which the desktop client, wpmu
// and later the web client share. A widget is in one of three states in a world: available (on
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
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Icon    string   `json:"icon,omitempty"`
	Package string   `json:"package,omitempty"` // an available package's id
	Script  string   `json:"script,omitempty"`  // an absolute path, .js or .lua
	Region  string   `json:"region,omitempty"`  // left, right, top, bottom
	Suggest []string `json:"suggest,omitempty"` // GMCP message names, e.g. Room.Info
	// Families limits the suggestion to games of these families (session.GameKind.Family: mush,
	// diku, lp, moo, evennia, muck, cold, coffeemud, ironrealms, custom). Empty: any game. It only
	// holds a suggestion back; the player can still switch the widget on in any world.
	Families []string `json:"families,omitempty"`
	BuiltIn bool     `json:"builtIn,omitempty"` // a first-party package's; never written to the file
}

// Title is the name shown.
func (d Def) Title() string {
	if d.Name != "" {
		return d.Name
	}
	return d.ID
}

// Known are the first-party packages with a window. One is a definition while its package is
// available, unless the file defines the same id.
var Known = []Def{
	{ID: "objects", Name: "Object Editor", Icon: "✎", Package: "waypointmu/object-editor-client", Region: "right"},
	{ID: "map", Name: "Map", Icon: "◈", Package: "waypointmu/waypoint-mapper", Region: "right", Suggest: []string{"Room.Info"}, Families: roomGames},
	{ID: "vitals", Name: "Vitals", Icon: "♥", Package: "waypointmu/waypoint-vitals", Region: "top", Suggest: []string{"Char.Vitals"}, Families: roomGames},
	{ID: "chat", Name: "Chat", Icon: "✉", Package: "waypointmu/waypoint-chat", Region: "bottom", Suggest: []string{"Comm.Channel"}},
}

// roomGames are the families whose games have rooms to map and a character with vitals. A
// MUSH-type game (family mush) is a social game: a map or a health bar is not suggested there, even
// if the game happens to send the data.
var roomGames = []string{"diku", "lp", "moo", "evennia", "muck", "cold", "coffeemud", "ironrealms", "custom"}

// oldPackages are the package ids the first-party widgets were once defined with; they never matched
// an installed package. A definition that still names one means the package that replaced it.
var oldPackages = map[string]string{
	"waypointmu/object-editor": "waypointmu/object-editor-client",
	"waypointmu/map":           "waypointmu/waypoint-mapper",
	"waypointmu/vitals":        "waypointmu/waypoint-vitals",
	"waypointmu/chat":          "waypointmu/waypoint-chat",
}

type file struct {
	Schema  int    `json:"schema"`
	Widgets []Def  `json:"widgets"`
	// On lists the widgets switched on, by world key or AllWorlds; Off the worlds that switched
	// one off that is on in all worlds.
	On  map[string][]string `json:"on,omitempty"`
	Off map[string][]string `json:"off,omitempty"`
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

// Set is a client's view of widgets.json.
type Set struct {
	dir  string
	host Host

	mu     sync.Mutex
	seen   map[string]map[string]bool // world -> GMCP message names seen, lower case
	hinted map[string]map[string]bool // world -> widget ids already suggested in passing

	regions   map[string]string // script owner -> the region chosen for it (RegionFor)
	regionsAt time.Time
}

// New is the set of a data folder (~/.wpmu).
func New(dataDir string, h Host) *Set {
	return &Set{dir: dataDir, host: h, seen: map[string]map[string]bool{}, hinted: map[string]map[string]bool{}}
}

// Path is where the file is.
func (s *Set) Path() string { return filepath.Join(s.dir, "widgets.json") }

func (s *Set) read() (file, error) {
	f := file{Schema: 1}
	b, err := os.ReadFile(s.Path())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return f, err
	default:
		if err := json.Unmarshal(b, &f); err != nil {
			return f, fmt.Errorf("%s cannot be read: %w", s.Path(), err)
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

// defs are the file's definitions and the built-in ones whose package is available.
func (s *Set) defs(f file) []Def {
	out := slices.Clone(f.Widgets)
	for i := range out {
		out[i].Package = s.installedID(out[i].Package)
	}
	have := map[string]bool{}
	for _, d := range out {
		have[d.ID] = true
	}
	for _, d := range Known {
		if !have[d.ID] && s.available(d.Package) {
			d.BuiltIn = true
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title()) < strings.ToLower(out[j].Title()) })
	return out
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
	}
	switch d.Region {
	case "", "left", "right", "top", "bottom":
	default:
		return errors.New("a widget's region is left, right, top or bottom")
	}
	var names []string
	for _, n := range d.Suggest {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	d.Suggest = names
	replacing = strings.ToLower(replacing)
	var old Def
	had := false
	if replacing != "" {
		if old, had = s.Get(replacing); had && (old.Script != d.Script || old.Package != d.Package || old.ID != d.ID) && !old.BuiltIn {
			s.unloadEverywhere(old)
		}
	}
	err := s.mutate(func(f *file) error {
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
		return fmt.Errorf("%s comes with its package; /widget off %s switches it off", d.Title(), d.ID)
	}
	s.unloadEverywhere(d)
	return s.mutate(func(f *file) error {
		f.Widgets = slices.DeleteFunc(f.Widgets, func(x Def) bool { return x.ID == d.ID })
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
	// Held says why the game's data is not offering this widget: it suits other kinds of game.
	Held string `json:"held,omitempty"`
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
	if d.Script != "" {
		st.Enabled = slices.Contains(f.On[k], d.ID) || st.All && !slices.Contains(f.Off[k], d.ID)
		if _, err := os.Stat(d.Script); err != nil {
			st.Missing = "the file " + d.Script + " is gone"
		}
		st.Loaded = world != "" && s.host.ScriptLoaded(world, d.Script)
	} else if !s.available(d.Package) {
		st.Missing = "the package " + d.Package + " is not installed"
	} else if world != "" {
		// a package's switch is its activation in the world, however it was made
		act, _ := s.host.Packages().ActivationState(world, d.Package)
		switch act {
		case "", mpkg.ActInactive, mpkg.ActExcluded:
			st.Enabled = st.All && !slices.Contains(f.Off[k], d.ID)
		default:
			st.Enabled = true
			st.Loaded = act == mpkg.ActRunning
		}
	} else {
		st.Enabled = st.All
	}
	if !st.Enabled && st.Missing == "" && s.matches(world, d) {
		st.Held = s.heldBack(world, d)
		st.Suggested = st.Held == ""
	}
	return st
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
		if slices.Contains(f.On[AllWorlds], d.ID) {
			f.Off[k] = add(f.Off[k], d.ID)
		}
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
		case d.Package != "" && all && s.available(d.Package):
			// a package on in this world alone is started by the package manager, as ever
		default:
			continue
		}
		if err := s.load(world, d); err != nil {
			errs = append(errs, fmt.Errorf("widget %s: %w", d.ID, err))
		}
	}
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

func nameMatches(n, want string) bool {
	w := strings.ToLower(want)
	return n == w || strings.HasPrefix(n, w+".")
}

// anyWaitsFor reports whether some definition is suggested by the message name n (lower case).
func (s *Set) anyWaitsFor(n string) bool {
	f, err := s.read()
	if err != nil {
		return false
	}
	for _, l := range [][]Def{f.Widgets, Known} {
		for _, d := range l {
			for _, want := range d.Suggest {
				if nameMatches(n, want) {
					return true
				}
			}
		}
	}
	return false
}

// heldBack is why a suggestion for d is not made in world: "" when it is made. A widget with
// Families is not suggested until the game's type is settled, and then only to those families.
func (s *Set) heldBack(world string, d Def) string {
	if len(d.Families) == 0 {
		return ""
	}
	fh, ok := s.host.(FamilyHost)
	if !ok {
		return ""
	}
	fam, known := fh.GameFamily(world)
	switch {
	case !known:
		return "waiting to learn what kind of game this is"
	case fam == "" || slices.Contains(d.Families, fam):
		return ""
	}
	return fmt.Sprintf("it is not suggested for %s games", familyName(fam))
}

func familyName(f string) string {
	if f == "mush" {
		return "MUSH-type"
	}
	return f
}

func (s *Set) matches(world string, d Def) bool {
	if len(d.Suggest) == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := s.seen[world]
	for _, want := range d.Suggest {
		for n := range seen {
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
