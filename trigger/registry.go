// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import "slices"

import "sort"

// Options configure a Registry.
type Options struct {
	// Order is the fixed order across languages. nil uses DefaultOrder (TF, Lua, JS).
	Order []string
	// Guard applies call limits to handlers. nil runs handlers without limits.
	Guard Guard
	// Timers schedules timer definitions; core.Loop satisfies it. Needed only for AddTimer.
	Timers TimerHost
}

// Registry holds the Lua and JS definitions and runs every language's stage in the fixed order.
// It is loop-owned: call it only on the engine loop (no locks).
//
// TF registers a Matcher but no definitions: TF macros, triggers and hooks stay in gtfparser's
// macro table, and lang/tf's Matcher calls gtfparser when its stage comes.
type Registry struct {
	// Secret, when set, says a typed line must reach no script (SecretLine, or hidden typing).
	Secret func(world, text string) bool

	order    []string
	matchers map[string]Matcher
	defs     map[ID]*Def
	byLang   map[string][]*Def
	timers   map[ID]*timer
	guard    Guard
	host     TimerHost
	nextID   ID
	nextSeq  uint64
}

// New returns an empty Registry.
func New(opts Options) *Registry {
	order := opts.Order
	if order == nil {
		order = DefaultOrder
	}
	g := opts.Guard
	if g == nil {
		g = NoGuard{}
	}
	return &Registry{
		order:    append([]string(nil), order...),
		matchers: map[string]Matcher{},
		defs:     map[ID]*Def{},
		byLang:   map[string][]*Def{},
		timers:   map[ID]*timer{},
		guard:    g,
		host:     opts.Timers,
	}
}

// Order returns the fixed order across languages.
func (r *Registry) Order() []string { return append([]string(nil), r.order...) }

// RegisterMatcher installs a language's matcher. The language must be in the order.
func (r *Registry) RegisterMatcher(m Matcher) error {
	for _, l := range r.order {
		if l == m.Lang() {
			r.matchers[l] = m
			return nil
		}
	}
	return ErrUnknownLang
}

// Add compiles d's pattern with its language's matcher and stores it.
func (r *Registry) Add(d Def) (ID, error) {
	if d.Pattern.Lang == LangTF {
		return 0, ErrTFDefs
	}
	m, ok := r.matchers[d.Pattern.Lang]
	if !ok {
		return 0, ErrNoMatcher
	}
	if d.Handler == nil {
		return 0, ErrNoHandler
	}
	if d.Shots < 0 {
		return 0, ErrBadShots
	}
	c, err := m.Compile(d.Pattern)
	if err != nil {
		return 0, err
	}
	r.nextID++
	r.nextSeq++
	nd := d
	nd.id, nd.compiled, nd.seq, nd.removed = r.nextID, c, r.nextSeq, false
	p := &nd
	r.defs[p.id] = p
	r.byLang[p.Pattern.Lang] = append(r.byLang[p.Pattern.Lang], p)
	return p.id, nil
}

// Get returns a stored definition (do not modify it except through the Registry).
func (r *Registry) Get(id ID) (*Def, bool) {
	d, ok := r.defs[id]
	return d, ok
}

// Remove deletes a definition. It reports whether it existed.
func (r *Registry) Remove(id ID) bool {
	d, ok := r.defs[id]
	if !ok {
		return false
	}
	r.drop(d)
	return true
}

func (r *Registry) drop(d *Def) {
	d.removed = true
	delete(r.defs, d.id)
	l := r.byLang[d.Pattern.Lang]
	for i, x := range l {
		if x == d {
			r.byLang[d.Pattern.Lang] = append(l[:i:i], l[i+1:]...)
			break
		}
	}
}

// RemoveOwner deletes every definition and timer of p (a package being unloaded). It returns how
// many were removed.
func (r *Registry) RemoveOwner(p Principal) int {
	n := 0
	for _, d := range r.sortedDefs() {
		if d.Owner == p {
			r.drop(d)
			n++
		}
	}
	for id, t := range r.timers {
		if t.def.Owner == p {
			r.RemoveTimer(id)
			n++
		}
	}
	return n
}

// Enable switches one definition on or off.
func (r *Registry) Enable(id ID, on bool) error {
	if d, ok := r.defs[id]; ok {
		d.Enabled = on
		return nil
	}
	if t, ok := r.timers[id]; ok {
		t.def.Enabled = on
		return nil
	}
	return ErrNotFound
}

// EnableGroup switches every definition and timer of owner's group on or off and returns how many
// it touched.
func (r *Registry) EnableGroup(owner Principal, group string, on bool) int {
	n := 0
	for _, d := range r.defs {
		if d.Owner == owner && d.Group == group {
			d.Enabled = on
			n++
		}
	}
	for _, t := range r.timers {
		if t.def.Owner == owner && t.def.Group == group {
			t.def.Enabled = on
			n++
		}
	}
	return n
}

// Find returns the ids of owner's definitions and timers called name, in insertion order.
func (r *Registry) Find(owner Principal, name string) []ID {
	var ids []ID
	for _, d := range r.sortedDefs() {
		if d.Owner == owner && d.Name == name {
			ids = append(ids, d.id)
		}
	}
	var tids []ID
	for id, t := range r.timers {
		if t.def.Owner == owner && t.def.Name == name {
			tids = append(tids, id)
		}
	}
	slices.Sort(tids)
	return append(ids, tids...)
}

func (r *Registry) sortedDefs() []*Def {
	all := make([]*Def, 0, len(r.defs))
	for _, d := range r.defs {
		all = append(all, d)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].seq < all[j].seq })
	return all
}

// candidates returns lang's enabled definitions of kind for world, in insertion order. The slice
// is a copy, so firing (which may remove one-shot definitions) cannot disturb the dispatch.
func (r *Registry) candidates(lang string, kind Kind, world string) []*Def {
	var out []*Def
	for _, d := range r.byLang[lang] {
		if d.Kind == kind && d.Enabled && (d.World == "" || d.World == world) {
			out = append(out, d)
		}
	}
	return out
}

// Dispatch runs one line, prompt, key or hook through every language in the fixed order. Each
// language's stop ends only its own stage: every language sees every line, with the Cursor saying
// whether an earlier stage gagged it (docs/design/03-go-client-api.md, "The fixed dispatch
// order"). For keys the first language that stops consumes the key, and Dispatch reports true.
func (r *Registry) Dispatch(kind Kind, c *Context) (stopped bool) {
	c.r, c.kind = r, kind
	for _, lang := range r.order {
		m, ok := r.matchers[lang]
		if !ok {
			continue
		}
		stop := m.Dispatch(kind, r.candidates(lang, kind, c.World), c)
		if stop {
			stopped = true
			if kind == Key {
				return true
			}
		}
	}
	return stopped
}

// DispatchLine runs a game line (Line) through TF, then Lua, then JS.
func (r *Registry) DispatchLine(c *Context) { r.Dispatch(Line, c) }

// DispatchPrompt runs a prompt line through the Prompt definitions of each language.
func (r *Registry) DispatchPrompt(c *Context) { r.Dispatch(Prompt, c) }

// DispatchKey offers a key to each language in order; the first that stops consumes it.
func (r *Registry) DispatchKey(session, world, key string) bool {
	return r.Dispatch(Key, &Context{Session: session, World: world, Key: key})
}

// AtSend is the send boundary of decision C14. Every typed line first goes through gtfparser
// exactly as in gtf today (/commands run in TF; plain text goes through TF's SEND hooks); what TF
// sends to the world reaches Host.Send, which calls AtSend: Lua aliases, then JS aliases, see the
// line. A matching alias consumes it by setting *Input to "" (unless its handler sends something
// itself); an alias may also rewrite it. AtSend returns what is left for the world, and false when
// the line was consumed. TF is not consulted here: its stage already ran before the boundary, so a
// Mudlet alias whose pattern starts with "/" never fires (a documented difference from Mudlet).
func (r *Registry) AtSend(session, world, text string) (string, bool) {
	// hidden typing and login commands go to the game as typed: no script's input stage sees them
	if r.Secret != nil && r.Secret(world, text) {
		return text, true
	}
	line := text
	c := &Context{Session: session, World: world, Input: &line, r: r, kind: Alias}
	for _, lang := range r.order {
		if lang == LangTF {
			continue
		}
		m, ok := r.matchers[lang]
		if !ok {
			continue
		}
		m.Dispatch(Alias, r.candidates(lang, Alias, world), c)
		if line == "" {
			return "", false
		}
	}
	return line, true
}

// fire runs one definition's handler for c.
func (r *Registry) fire(d *Def, c *Context) bool {
	if d.removed || !d.Enabled {
		return false
	}
	prev := c.Def
	c.Def = d
	r.guard.Call(d.Pattern.Lang, d.Kind, c.World, d.Name, func() { d.Handler(c) })
	c.Def = prev
	if d.Shots > 0 {
		d.Shots--
		if d.Shots == 0 && !d.removed {
			r.drop(d)
		}
	}
	return true
}

// RenameWorld moves the definitions and timers of world to newName (the world was renamed while
// connected): they keep firing for it. Definitions for every world are unchanged.
func (r *Registry) RenameWorld(world, newName string) {
	if world == "" || world == newName {
		return
	}
	for _, d := range r.defs {
		if d.World == world {
			d.World = newName
		}
	}
	for _, t := range r.timers {
		if t.def.World == world {
			t.def.World = newName
		}
	}
}
