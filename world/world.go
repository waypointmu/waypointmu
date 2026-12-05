// SPDX-License-Identifier: GPL-3.0-or-later

package world

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// Format names a world file format.
type Format int

const (
	FormatJSON Format = iota // worlds.json (the WaypointMU Client's, squatClient's before it)
	FormatTF                 // TF world file: /test addworld(...) lines, loaded by TF's own loader
)

// Origin records where a world was last loaded from.
type Origin struct {
	Format Format
	Path   string
}

// Login is the automatic login of a world (worlds.json "login").
type Login struct {
	Template    string `json:"template"`
	CharName    string `json:"charName,omitempty"`
	HasPassword bool   `json:"hasPassword"`
	DelayMs     int    `json:"delayMs,omitempty"`
}

// World is one world definition with every field either format carries
// (docs/design/03-go-client-api.md, "world").
type World struct {
	ID        string // stable id (worlds.json); generated for TF-born worlds
	Name      string
	Type      string // TF world type, e.g. "tiny.mush"
	Host      string
	Port      int
	TLS       bool   // TF flag 'x'
	TLSVerify string // "strict" (verify) | "pin" (trust on first use) | "insecure"
	SrcHost   string // TF -s
	NoProxy   bool   // TF flag 'p'
	Echo      bool   // TF flag 'e'
	Charset   string // worlds.json "encoding"
	Character string
	HasSecret bool // a password is in the SecretStore (never in worlds.json)
	MacroFile string
	Temp      bool // made by /connect host port

	// Fields TF has no slot for; in TF they travel as /worldset lines.
	Group, Notes string
	Via          string // "direct" or a squatter id
	Login        *Login
	AutoConnect  bool
	Layout       string
	GameType     string

	Rev    uint64 // from the TF backend: changes on every change
	Origin Origin

	extra map[string]rawJSON // worlds.json keys this version does not know, kept on save
}

// Errors.
var (
	ErrInvalid   = errors.New("world: invalid world")
	ErrNotFound  = errors.New("world: no such world")
	ErrExists    = errors.New("world: a world with that name exists")
	ErrInUse     = errors.New("world: the world is connected")
	ErrNoBackend = errors.New("world: no TF backend: TF world files need the TF interpreter")
)

// TFRecord is a world as the TF interpreter holds it (gtfparser's World): the fields an
// addworld() call carries. Port is a string there, as TF allows service names.
type TFRecord struct {
	Name, Type, Host, Port         string
	Character, Password, MacroFile string
	SrcHost, Charset               string
	NoProxy, TLS, Echo, Temp       bool
	Rev                            uint64
}

// Backend is the TF interpreter's world database (lang/tf implements it over gtfparser). The Book
// drives it and follows it; gtfparser stays the source of TF world semantics and file format.
type Backend interface {
	TFWorlds() []TFRecord
	PutTF(r TFRecord) (TFRecord, error)
	DeleteTF(name string) error
	RenameTF(old, newName string) (TFRecord, error)
	// LoadFile runs a TF world file through TF's own loader (what /loadworld does).
	LoadFile(path string) error
	// SaveFile writes the TF world file (what /saveworld does).
	SaveFile(path string) error
}

// Options configure a Book.
type Options struct {
	Backend Backend           // nil: no TF files (the Book alone, e.g. a tool reading worlds.json)
	InUse   func(string) bool // reports a connected world; Delete refuses those
	NewID   func() string     // id generator for TF-born worlds (default: "w-<name>")
}

// Book is the one world model. It is loop-owned.
type Book struct {
	o      Options
	worlds map[string]*World // by lower-case name
	order  []string          // lower-case names in insertion order
	sets   Settings          // per-world overrides (/worldset)
	loaded []string          // lower-case names the last LoadJSON put
}

// NewBook returns an empty Book.
func NewBook(o Options) *Book {
	return &Book{o: o, worlds: map[string]*World{}, sets: Settings{}}
}

func key(name string) string { return strings.ToLower(name) }

// List returns every world in definition order.
func (b *Book) List() []World {
	out := make([]World, 0, len(b.order))
	for _, k := range b.order {
		out = append(out, b.worlds[k].copy())
	}
	return out
}

// Get returns a world by name (case-insensitive, as TF matches names).
func (b *Book) Get(name string) (World, bool) {
	w, ok := b.worlds[key(name)]
	if !ok {
		return World{}, false
	}
	return w.copy(), true
}

func (w *World) copy() World {
	c := *w
	if w.Login != nil {
		l := *w.Login
		c.Login = &l
	}
	if w.extra != nil {
		c.extra = map[string]rawJSON{}
		maps.Copy(c.extra, w.extra)
	}
	return c
}

func validName(n string) bool {
	return n != "" && !strings.ContainsAny(n, " \t\r\n\"\\") && !strings.EqualFold(n, "default")
}

// Put adds or replaces a world (by name). With a backend, the TF fields are written to the TF
// database too, keeping a password TF already holds.
func (b *Book) Put(w World) (World, error) {
	if !validName(w.Name) {
		return World{}, fmt.Errorf("%w: name %q", ErrInvalid, w.Name)
	}
	if w.Port < 0 || w.Port > 65535 {
		return World{}, fmt.Errorf("%w: port %d", ErrInvalid, w.Port)
	}
	if old, ok := b.worlds[key(w.Name)]; ok {
		if w.ID == "" {
			w.ID = old.ID
		}
		if w.extra == nil {
			w.extra = old.extra
		}
	}
	if w.ID == "" {
		w.ID = b.newID(w.Name)
	}
	if b.o.Backend != nil {
		r := toTF(w)
		for _, x := range b.o.Backend.TFWorlds() {
			if strings.EqualFold(x.Name, w.Name) {
				r.Password = x.Password
			}
		}
		got, err := b.o.Backend.PutTF(r)
		if err != nil {
			return World{}, err
		}
		w.Rev = got.Rev
	}
	b.store(w)
	return w.copy(), nil
}

func (b *Book) store(w World) {
	k := key(w.Name)
	if _, ok := b.worlds[k]; !ok {
		b.order = append(b.order, k)
	}
	c := w.copy()
	b.worlds[k] = &c
}

func (b *Book) newID(name string) string {
	if b.o.NewID != nil {
		return b.o.NewID()
	}
	id := "w-" + key(name)
	for n := 2; ; n++ {
		taken := false
		for _, x := range b.worlds {
			if x.ID == id {
				taken = true
				break
			}
		}
		if !taken {
			return id
		}
		id = fmt.Sprintf("w-%s-%d", key(name), n)
	}
}

// Delete removes a world; a connected world is refused (ErrInUse).
func (b *Book) Delete(name string) error {
	k := key(name)
	if _, ok := b.worlds[k]; !ok {
		return ErrNotFound
	}
	if b.o.InUse != nil && b.o.InUse(name) {
		return ErrInUse
	}
	if b.o.Backend != nil {
		if err := b.o.Backend.DeleteTF(name); err != nil {
			return err
		}
	}
	b.remove(k)
	delete(b.sets, k)
	return nil
}

func (b *Book) remove(k string) {
	delete(b.worlds, k)
	for i, x := range b.order {
		if x == k {
			b.order = append(b.order[:i], b.order[i+1:]...)
			break
		}
	}
}

// Rename renames a world; its per-world settings follow it.
func (b *Book) Rename(old, newName string) (World, error) {
	ok, nk := key(old), key(newName)
	w, found := b.worlds[ok]
	if !found {
		return World{}, ErrNotFound
	}
	if !validName(newName) {
		return World{}, fmt.Errorf("%w: name %q", ErrInvalid, newName)
	}
	if _, taken := b.worlds[nk]; taken && nk != ok {
		return World{}, ErrExists
	}
	if b.o.Backend != nil {
		r, err := b.o.Backend.RenameTF(old, newName)
		if err != nil {
			return World{}, err
		}
		w.Rev = r.Rev
	}
	b.Renamed(old, newName)
	got, _ := b.Get(newName)
	return got, nil
}

// Renamed follows a rename the TF interpreter made itself (/renameworld): the Book's entry and
// its settings move to the new name. The settings move also when the Book holds no entry for the
// world (a client that keeps only /worldset values in it). Unknown names are ignored.
func (b *Book) Renamed(old, newName string) {
	ok, nk := key(old), key(newName)
	if s, has := b.sets[ok]; has {
		s.name = newName
		if ok != nk {
			delete(b.sets, ok)
			b.sets[nk] = s
		}
	}
	w, found := b.worlds[ok]
	if !found || ok == nk && w.Name == newName {
		return
	}
	w.Name = newName
	if ok != nk {
		delete(b.worlds, ok)
		b.worlds[nk] = w
		for i, x := range b.order {
			if x == ok {
				b.order[i] = nk
			}
		}
	}
}

// Sync makes the Book follow the TF database: worlds TF defined are added or updated (their TF
// fields; the extra fields stay), worlds TF no longer has are removed. Call it after anything ran
// TF commands that change worlds (/addworld, /unworld, /loadworld, a world notification).
func (b *Book) Sync() {
	if b.o.Backend == nil {
		return
	}
	seen := map[string]bool{}
	for _, r := range b.o.Backend.TFWorlds() {
		k := key(r.Name)
		seen[k] = true
		w, ok := b.worlds[k]
		if !ok {
			nw := World{Name: r.Name, ID: b.newID(r.Name), Origin: Origin{Format: FormatTF}}
			fromTF(&nw, r)
			b.store(nw)
			continue
		}
		fromTF(w, r)
	}
	for _, k := range append([]string(nil), b.order...) {
		if !seen[k] {
			b.remove(k)
		}
	}
}

func toTF(w World) TFRecord {
	r := TFRecord{
		Name: w.Name, Type: w.Type, Host: w.Host, Character: w.Character, MacroFile: w.MacroFile,
		SrcHost: w.SrcHost, Charset: w.Charset, NoProxy: w.NoProxy, TLS: w.TLS, Echo: w.Echo, Temp: w.Temp,
	}
	if w.Port > 0 {
		r.Port = fmt.Sprint(w.Port)
	}
	if r.Character == "" && w.Login != nil {
		r.Character = w.Login.CharName
	}
	return r
}

func fromTF(w *World, r TFRecord) {
	w.Name, w.Type, w.Host = r.Name, r.Type, r.Host
	w.Port = 0
	fmt.Sscan(r.Port, &w.Port)
	w.Character, w.MacroFile, w.SrcHost = r.Character, r.MacroFile, r.SrcHost
	if r.Charset != "" {
		w.Charset = r.Charset
	}
	w.NoProxy, w.TLS, w.Echo, w.Temp = r.NoProxy, r.TLS, r.Echo, r.Temp
	w.HasSecret = w.HasSecret || r.Password != ""
	w.Rev = r.Rev
}

// LoadTF runs a TF world file through TF's loader and follows the result.
func (b *Book) LoadTF(path string) error {
	if b.o.Backend == nil {
		return ErrNoBackend
	}
	if err := b.o.Backend.LoadFile(path); err != nil {
		return err
	}
	b.Sync()
	for _, k := range b.order {
		if b.worlds[k].Origin.Path == "" {
			b.worlds[k].Origin = Origin{Format: FormatTF, Path: path}
		}
	}
	return nil
}

// SaveTF writes the TF world file the way /saveworld does. Extra fields are not in it: they are in
// the worldsets file (SaveSettings).
func (b *Book) SaveTF(path string) error {
	if b.o.Backend == nil {
		return ErrNoBackend
	}
	return b.o.Backend.SaveFile(path)
}

// Settings returns the per-world overrides.
func (b *Book) Settings() Settings { return b.sets }

// ScriptLimits returns global with the world's script_* overrides applied (zero fields inherit).
// An override that does not parse is skipped; the error names it.
func (b *Book) ScriptLimits(world string, global core.ScriptLimits) (core.ScriptLimits, error) {
	var o core.ScriptLimits
	var bad []string
	for k, v := range b.WorldSettings(world) {
		if !IsScriptLimit(k) {
			continue
		}
		if err := o.Set(k, v); err != nil {
			bad = append(bad, k+": "+err.Error())
		}
	}
	merged := global.Merge(o)
	if err := merged.Validate(); err != nil {
		return global, fmt.Errorf("world %s: %w", world, err)
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return merged, fmt.Errorf("world %s: %s", world, strings.Join(bad, "; "))
	}
	return merged, nil
}

// IsScriptLimit reports whether a setting name is one of the script limits.
func IsScriptLimit(name string) bool {
	return slices.Contains(core.ScriptLimitNames, name)
}
