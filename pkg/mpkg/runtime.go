// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// runtime.go: the world's runtime resolution (docs/design/16 2.6, phase P3; 25 4.1 to 4.3).
//
// Every Lua package active in a world, and the player's own scripts, are the participants of one
// resolution (pkg/resolve): which Mudlet library modules are Mudlet's real ones and which are
// ours, the mudlet-compat/abi level, the load order, and the packages that cannot join (they wait,
// with the reason). The result is <data>/packages/<world>/runtime.lock.json, regenerated only when
// its inputs change (a package, its needs, an override, what is installed or verified). The Lua
// layer loads the resolved modules (LuaRuntime) and Attach loads the packages in the resolved
// order, leaving out the ones that wait. DryActivate and DryNeeds resolve without applying
// anything: what an activation or a needs override would change, and its conflicts.
//
// Needs, most specific last (25 4.1): the package's own (a .wpk manifest's needs.lua; a Mudlet
// package's default, the installed abi level and any for every module), the user's override on
// the library entry, a per-world override on the activation. An override's mode sets every
// module (mudlet: Mudlet's own, wpmu: ours) or isolates the package; its lua entries set modules.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/resolve"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
)

// CompatID is WaypointMU's own Mudlet library (16 2.4: mudlet-compat, the abi shims and lib
// adapters), a library in packages.json. Its lib/<Module>.lua files are our clean-room modules.
const CompatID = "mudlet-compat"

// VerifiedAgainst is the Mudlet version VerifiedModules are verified against.
const VerifiedAgainst = "5.1.2"

// LockFile is the world's resolution, next to its index.json.
const LockFile = "runtime.lock.json"

// Needs sources, as the resolution's reasons name them.
const (
	NeedsManifest      = "manifest"
	NeedsDefault       = "default"
	NeedsPackage       = "package override"
	NeedsWorldOverride = "world override"
)

func (m *Manager) lockPath(world string) string {
	return filepath.Join(filepath.Dir(m.indexPath(world)), LockFile)
}

// luaParticipant reports whether a record takes part in the world's Lua resolution: Mudlet
// packages and Lua .wpk packages (JS realms resolve their own imports, 25 4.4; TF has none).
func luaParticipant(r *Record) bool {
	switch r.Kind {
	case KindMudlet:
		return true
	case KindWPK:
		return strings.EqualFold(r.Lang, "lua")
	}
	return false
}

// Participant is a package's participant in its world's resolution: its needs from the
// manifest or the default, with the library entry's and the world's overrides applied.
func (m *Manager) Participant(r Record) resolve.Participant {
	var entryNeeds json.RawMessage
	if e, ok := m.lib.Entry(r.Name); ok {
		entryNeeds = e.Needs
	}
	return m.participant(r, entryNeeds)
}

// participant is r's participant with entryNeeds as its library entry's override.
func (m *Manager) participant(r Record, entryNeeds json.RawMessage) resolve.Participant {
	p := resolve.Participant{ID: OwnerOf(r.Name), Name: r.Name, Source: NeedsDefault}
	e, hasEntry := m.lib.Entry(r.Name)
	var v *LibVersion
	if hasEntry {
		v = e.Version(r.LibKey)
		if v == nil {
			v = e.Newest()
		}
	}
	lua := map[string]string{}
	switch r.Kind {
	case KindMudlet:
		p.Kind = resolve.KindMudlet
		lua[resolve.ABIModule] = ">=" + resolve.MudletAPI
		for _, mod := range resolve.Modules {
			lua[mod] = resolve.Any
		}
		// config.lua's dependencies: Mudlet shows them and does not enforce them, so they only
		// order the load
		p.Deps, p.SoftDeps = splitDeps(r.Info["dependencies"]), true
	default:
		p.Kind = resolve.KindWPK
		if v != nil {
			if len(v.NeedsLua) > 0 {
				p.Source = NeedsManifest
			}
			for k, x := range v.NeedsLua {
				lua[k] = x
			}
			for d := range v.Deps {
				p.Deps = append(p.Deps, d)
			}
			sortStrings(p.Deps)
		}
	}
	if len(entryNeeds) > 0 && applyOverride(&p, lua, entryNeeds) {
		p.Source = NeedsPackage
	}
	if len(r.Needs) > 0 && applyOverride(&p, lua, r.Needs) {
		p.Source = NeedsWorldOverride
	}
	if len(lua) > 0 {
		p.Lua = lua
	}
	return p
}

// applyOverride applies a needs override (NeedsOverride) to a participant.
func applyOverride(p *resolve.Participant, lua map[string]string, raw json.RawMessage) bool {
	n, err := ParseNeeds(raw)
	if err != nil {
		return false
	}
	switch n.Mode {
	case LuaMudlet, LuaWPMU:
		for _, mod := range resolve.Modules {
			lua[mod] = n.Mode
		}
	case "isolate":
		p.Isolated = true
	}
	for k, x := range n.Lua {
		lua[k] = x
	}
	return n.Mode != "" || len(n.Lua) > 0
}

func splitDeps(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' }) {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// running reports whether an activation takes part in its world's runtime now.
func (m *Manager) running(r *Record) bool {
	return r.Enabled && !r.Breached && !m.suspended(r.Name) && luaParticipant(r)
}

// participants are the world's active Lua packages in world order, then the player's scripts.
func (m *Manager) participants(world string) []resolve.Participant {
	var out []resolve.Participant
	for _, r := range m.index(world).Packages {
		if m.running(r) {
			out = append(out, m.Participant(*r))
		}
	}
	return append(out, resolve.Participant{ID: "user", Name: "user", Kind: resolve.KindUser})
}

// RuntimeEnv is what the resolver knows of this machine for world: the abi our binding provides,
// the installed mudlet-lua, our own modules (present in mudlet-compat, verified per
// VerifiedModules), the other libraries, and lua_force_mudlet.
func (m *Manager) RuntimeEnv(world string) resolve.Env {
	env := resolve.Env{ABI: []string{resolve.MudletAPI}, Libs: map[string]string{}, Ours: map[string]resolve.Ours{}}
	lf, err := (&pkg.Libs{Home: m.o.DataDir, Layers: paths.System().SystemShares()}).Merged()
	if err == nil {
		for id, e := range lf.Libs {
			env.Libs[id] = e.Version
		}
		if e, ok := lf.Libs[MudletLuaID]; ok {
			env.Mudlet = e.Version
		}
	}
	if env.Mudlet == "" && m.o.Libraries != nil && m.o.Libraries.Usable(MudletLuaID) {
		env.Mudlet = resolve.MudletPin // a bundled copy, which carries no version
	}
	if env.Libs[stdlib.Name] == "" {
		env.Libs[stdlib.Name] = stdlib.Sources["lua"].Version // the client's own
	}
	compat := m.CompatDir()
	for _, mod := range resolve.Modules {
		o := resolve.Ours{}
		if compat != "" {
			if st, err := os.Stat(filepath.Join(compat, "lib", mod+".lua")); err == nil && st.Mode().IsRegular() {
				o.Present, o.Version = true, env.Libs[CompatID]
			}
		}
		if o.Present && VerifiedModules[mod] {
			o.Verified = VerifiedAgainst
		}
		if o.Present {
			env.Ours[mod] = o
		}
	}
	if len(env.Ours) == 0 {
		env.Ours = nil
	}
	if len(env.Libs) == 0 {
		env.Libs = nil
	}
	if m.o.ForceMudlet != nil {
		env.Force = splitDeps(m.o.ForceMudlet(world))
	}
	return env
}

// CompatDir is the installed mudlet-compat library's folder ("" when it is not installed).
func (m *Manager) CompatDir() string {
	lf, err := (&pkg.Libs{Home: m.o.DataDir, Layers: paths.System().SystemShares()}).Merged()
	if err != nil {
		return ""
	}
	if e, ok := lf.Libs[CompatID]; ok {
		if st, err := os.Stat(e.Dir); err == nil && st.IsDir() {
			return e.Dir
		}
	}
	return ""
}

// Runtime is world's resolution: runtime.lock.json when its inputs are unchanged, else resolved
// again and written. A world with no package and no lock is resolved without writing a file.
func (m *Manager) Runtime(world string) (*resolve.Lock, error) {
	parts, env := m.participants(world), m.RuntimeEnv(world)
	in := resolve.Inputs(parts, env)
	key := SafeWorld(world)
	if l := m.locks[key]; l != nil && l.Inputs == in {
		return l, nil
	}
	p := m.lockPath(world)
	if b, err := os.ReadFile(p); err == nil {
		var l resolve.Lock
		if json.Unmarshal(b, &l) == nil && l.Schema == resolve.Schema && l.Inputs == in {
			m.cacheLock(key, &l)
			return &l, nil
		}
	}
	l := resolve.Resolve(parts, env)
	m.cacheLock(key, l)
	if len(parts) == 1 { // the player's scripts alone: nothing worth a file
		if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
			return l, nil
		}
	}
	if err := writeJSON(p, l); err != nil {
		return l, fmt.Errorf("writing %s: %w", p, err)
	}
	for _, w := range l.Waiting {
		m.logf(world, "%% %s waits in %s: %s", w.Package, world, w.Reason)
	}
	return l, nil
}

func (m *Manager) cacheLock(key string, l *resolve.Lock) {
	if m.locks == nil {
		m.locks = map[string]*resolve.Lock{}
	}
	m.locks[key] = l
}

// LuaRuntime is the resolution the Mudlet layer loads its library from (lang/lua/mudlet): the
// world's shared state and the mudlet-compat folder our modules come from. Nil when the world
// cannot be resolved (the layer then boots Mudlet's library as a whole, as before P3).
func (m *Manager) LuaRuntime(world string) (*resolve.State, string) {
	l, err := m.Runtime(world)
	if err != nil {
		m.logf(world, "%% packages: %v", err)
	}
	if l == nil {
		return nil, ""
	}
	return l.Main(), m.CompatDir()
}

// runtimeWaiting is why a package waits in its world's resolution ("" when it does not).
func (m *Manager) runtimeWaiting(world, name string) string {
	if l := m.locks[SafeWorld(world)]; l != nil {
		return l.WaitingFor(name)
	}
	return ""
}

// attachOrder is the world's enabled packages in load order: the Lua packages of the shared state
// in the resolution's order (dependencies first), in the places the world order gives Lua
// packages; the others where they are.
func attachOrder(list []*Record, l *resolve.Lock) []*Record {
	main := l.Main()
	if main == nil {
		return list
	}
	byName := map[string]*Record{}
	for _, r := range list {
		byName[strings.ToLower(r.Name)] = r
	}
	in := map[string]bool{}
	var seq []*Record
	for _, n := range main.Packages {
		if r := byName[strings.ToLower(n)]; r != nil {
			in[strings.ToLower(n)] = true
			seq = append(seq, r)
		}
	}
	out := make([]*Record, 0, len(list))
	for _, r := range list {
		if in[strings.ToLower(r.Name)] {
			out = append(out, seq[0])
			seq = seq[1:]
			continue
		}
		out = append(out, r)
	}
	return out
}

// dryParticipant is id as it would take part in world: its activation there, or a new one from
// the library entry.
func (m *Manager) dryParticipant(world, id string) (Record, error) {
	if r := m.index(world).find(id); r != nil {
		return *r, nil
	}
	e, ok := m.lib.Entry(id)
	if !ok {
		return Record{}, fmt.Errorf("no package %q in the library", id)
	}
	v := e.Version(e.Pinned)
	if v == nil {
		v = e.Newest()
	}
	if v == nil {
		return Record{}, fmt.Errorf("%s has no installed version", e.ID)
	}
	return Record{Name: e.ID, Kind: e.Kind, Lang: v.Lang, LibKey: v.Key, Info: v.Info, World: world, Enabled: true}, nil
}

// DryActivate resolves world as if id were active there (25 4.3): whether it joins, its conflicts
// and the offers left (isolate, cancel), and what it changes for the other packages. Nothing is
// applied or written.
func (m *Manager) DryActivate(world, id string) (resolve.Dry, error) {
	r, err := m.dryParticipant(world, id)
	if err != nil {
		return resolve.Dry{}, err
	}
	r.Enabled = true
	return m.dry(world, r), nil
}

// DryNeeds resolves world as if id's needs override were override: the world's own override when
// oneWorld, else the library entry's (every world). Nothing is applied or written.
func (m *Manager) DryNeeds(world, id string, override json.RawMessage, oneWorld bool) (resolve.Dry, error) {
	r, err := m.dryParticipant(world, id)
	if err != nil {
		return resolve.Dry{}, err
	}
	if _, err := ParseNeeds(override); err != nil {
		return resolve.Dry{}, err
	}
	if oneWorld {
		r.Needs = override
		return m.dry(world, r), nil
	}
	p := m.participant(r, override)
	return resolve.DryRun(m.participants(world), p, m.RuntimeEnv(world)), nil
}

func (m *Manager) dry(world string, r Record) resolve.Dry {
	return resolve.DryRun(m.participants(world), m.Participant(r), m.RuntimeEnv(world))
}

// resolverWaits is why r cannot join its world's resolution now ("" when it can, or is not a
// Lua package, or the world cannot be resolved).
func (m *Manager) resolverWaits(world string, r *Record) string {
	if !luaParticipant(r) || !r.Enabled {
		return ""
	}
	l, err := m.Runtime(world)
	if err != nil {
		m.logf(world, "%% packages: %v", err)
	}
	if l == nil {
		return ""
	}
	return l.WaitingFor(r.Name)
}
