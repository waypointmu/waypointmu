// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// Scope at the port (docs/design/25 2.1, 3.5, 7.1, 7.4; phase F). A package's principal, its
// confinement and its exclusions come from its activation, not from its file format:
//
//   - a world activation runs in its world's execution context (24 1.1) as a world package
//     (perm.WorldPkg, World = that world), strictly confined to that world: the context's
//     MainPort refuses every target naming another world (core.ErrOtherWorld), Mudlet packages
//     included, whatever they ask for (owner, 2026-12-04, 1.6);
//   - a client-wide activation runs in a global context as a client extension (perm.Extension,
//     World ""); it reaches other worlds only because the user made it client-wide and approved
//     that (7.2), and never a world excluded from its activation (core.ErrExcludedWorld);
//   - the user's own scripts are not packages: perm.User, never confined.
//
// The clients turn this on by giving their Lua and JS runtimes execution contexts whose options
// carry Excluded, and lua.Worlds.SetContexts the Confined hook (see the doc's "as built" note).

// Confined reports whether owner, a runtime owner in world's execution context, is confined to
// that world: every package ("pkg:<id>") running in a world context is, because a world context
// runs only world activations; the user's own scripts are not, and nothing in a global context
// ("" world) is confined by this hook. It is lua.Worlds.SetContexts's confined hook.
func Confined(world, owner string) bool {
	return world != "" && strings.HasPrefix(owner, "pkg:")
}

// Confined is the package function Confined, for clients that hand over a method.
func (m *Manager) Confined(world, owner string) bool { return Confined(world, owner) }

// Principal is who runtime owner is in world's context (25 3.5): a package with a world
// activation is a world package of that world (Pushed when a game delivered it there); in a global
// context ("" world) a package the user made client-wide and approved is a client extension with
// World ""; any other package stays a world package, so it never gets Client reach; anything else
// is the user's own scripts. Call it on the main loop (it reads the world's index).
func (m *Manager) Principal(world, owner string) perm.Principal {
	id, ok := strings.CutPrefix(owner, "pkg:")
	if !ok {
		return perm.Principal{Kind: perm.User, World: world, ID: owner}
	}
	if world != "" {
		p := perm.Principal{Kind: perm.WorldPkg, ID: id, World: world}
		if r := m.index(world).find(id); r != nil {
			p.ID, p.Hash = r.Name, r.SHA256
			p.Pushed = r.Origin == OriginGame || r.Trust == TrustGame
		}
		return p
	}
	e, ok := m.lib.Entry(id)
	if !ok || !m.globalReach(e) {
		return perm.Principal{Kind: perm.WorldPkg, ID: id}
	}
	p := perm.Principal{Kind: perm.Extension, ID: e.ID}
	if v := e.Newest(); v != nil {
		p.Hash = v.SHA256
		if v.Signer != "" {
			p.Hash = v.Signer
		}
	}
	return p
}

// globalReach reports whether e runs client-wide with the user's approval: a client extension, or
// a Mudlet or .wpk package with global scope approved in the client-level prompt and a client-wide
// activation in force.
func (m *Manager) globalReach(e LibEntry) bool {
	if e.Trust == TrustGame {
		return false
	}
	if e.Kind == KindMudlet || e.Kind == KindWPK {
		if e.Scope != ScopeGlobal || e.GlobalApproved.IsZero() {
			return false
		}
	}
	a, ok := m.acts.Get("", e.ID)
	return ok && inForce(a)
}

// inForce reports whether a shared activation runs anywhere: on, or on in some included world.
func inForce(a SharedActivation) bool { return a.State == StateActive || len(a.Included) > 0 }

// Excluded reports whether owner ("pkg:<id>", as Lua and JS name a package) may not act on world
// because the world is excluded from the package's client-wide or every-world activation (25 1.1,
// 7.4): the port refuses its messages naming the world and the runtimes do not deliver the world's
// events to it. It is core.ContextsOptions.Excluded. Safe from any goroutine: it reads a snapshot
// of activations.json, read again when the file changes.
func (m *Manager) Excluded(owner, world string) bool {
	id, ok := strings.CutPrefix(owner, "pkg:")
	if !ok || id == "" || world == "" {
		return false
	}
	for _, a := range m.shared.get(m.acts.path)[strings.ToLower(id)] {
		if inForce(a) && !a.On(world) {
			return true
		}
	}
	return false
}

// sharedSnapshot is activations.json's global and every-world activations by lower-case id.
type sharedSnapshot struct {
	mu   sync.Mutex
	read bool
	mod  time.Time
	size int64
	byID map[string][]SharedActivation
}

func (s *sharedSnapshot) get(path string) map[string][]SharedActivation {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := os.Stat(path)
	if err != nil {
		s.read, s.byID = false, nil
		return nil
	}
	if s.read && st.ModTime().Equal(s.mod) && st.Size() == s.size {
		return s.byID
	}
	f := (&Activations{path: path}).read()
	by := map[string][]SharedActivation{}
	for _, l := range [][]*SharedActivation{f.Global, f.Worlds[EveryWorld]} {
		for _, a := range l {
			k := strings.ToLower(a.ID)
			by[k] = append(by[k], *a)
		}
	}
	s.read, s.mod, s.size, s.byID = true, st.ModTime(), st.Size(), by
	return by
}

// ---------------------------------------------------------------- manifest scope (25 2.1)

// manifestScopes is the scope a .wpk world package's manifest declares: the default and the
// scopes it may take ("world" when it says nothing).
func manifestScopes(man pkg.WPKManifest) (string, []string, error) {
	if err := man.Scope.Check(); err != nil {
		return "", nil, fmt.Errorf("%s: manifest.json: %w", man.ID, err)
	}
	l := man.Scope.Norm(ScopeWorld)
	return l[0], l, nil
}

// CheckReach refuses a package whose manifest declares more than its scope may (25 7.1): one whose
// default scope (scopes[0]) is world runs as a world package, so it may declare no Client
// (cross-world) capability and never process; anything else runs as a client extension and may
// declare anything (its Client capabilities go to the client-level prompt, 7.2). The error wraps
// perm.ErrWorldClientReach for a Client capability and names the package and the capability.
func CheckReach(id string, scopes, permissions []string) error {
	kind := perm.Extension
	if len(scopes) > 0 && scopes[0] == ScopeWorld {
		kind = perm.WorldPkg
	}
	caps := make([]perm.Capability, 0, len(permissions))
	for _, p := range permissions {
		if p = strings.TrimSpace(p); p != "" {
			caps = append(caps, perm.Capability(p))
		}
	}
	if err := perm.CheckManifest(kind, caps); err != nil {
		return fmt.Errorf("%s: %w; refused", id, err)
	}
	return nil
}

// CheckExtManifest is CheckReach for the extension in dir, by its extension.json (none: it
// declares nothing, so nothing is refused). The clients call it before loading an extension;
// /package install and /extensions dev call it before taking one.
func CheckExtManifest(id, dir string) error {
	m, ok := ReadExtManifest(dir)
	if !ok {
		return nil
	}
	return CheckReach(nz(m.ID, id), m.Scopes(), m.Permissions)
}

// ---------------------------------------------------------------- scope changes (25 2.1)

// Rescope changes where a package runs. A scope change is a re-activation, never an edit of the
// package (25 2.1), and the new scope is stored on the library entry:
//
//   - to global ("Run client-wide"), only with approved (the user said yes in the client-level
//     prompt, 7.2) unless it was approved before: it stops in every world it was active in (its
//     data there is kept; it never runs in a world context and client-wide at once) and is
//     activated client-wide;
//   - to world ("Run in worlds instead", narrowing, no prompt): its client-wide activation goes,
//     with its exclusions, and it is activated in worlds (none: it waits in the library until it
//     is added to a world).
//
// Only scopes the package may take are accepted (its manifest's; for Mudlet packages world or
// global, D5; game-delivered packages world only). done is called once.
func (m *Manager) Rescope(id, scope string, approved bool, worlds []string, done Done) {
	e, ok := m.lib.Entry(id)
	if !ok {
		done.call("", fmt.Errorf("no package %q in the library", id))
		return
	}
	switch scope {
	case ScopeGlobal:
		m.rescopeGlobal(e, approved, done)
	case ScopeWorld:
		m.rescopeWorld(e, worlds, done)
	default:
		done.call("", fmt.Errorf("scope is world or global, not %q", scope))
	}
}

func (m *Manager) rescopeGlobal(e LibEntry, approved bool, done Done) {
	if e.Suspended {
		done.call("", fmt.Errorf("%s is suspended everywhere; resume it first", e.ID))
		return
	}
	approved = approved || (e.Scope == ScopeGlobal && !e.GlobalApproved.IsZero())
	if e.Kind == KindMudlet || e.Kind == KindWPK {
		if err := m.SetScope(e.ID, ScopeGlobal, approved); err != nil {
			done.call("", err)
			return
		}
	} else if !allowsScope(e, ScopeGlobal) {
		done.call("", fmt.Errorf("%s cannot run client-wide (its manifest does not list global scope)", e.ID))
		return
	}
	left := m.activeIn(e.ID)
	for _, w := range left {
		if _, err := m.Disable(w, e.ID); err != nil {
			done.call("", fmt.Errorf("%s: stopping it in %s: %w", e.ID, w, err))
			return
		}
	}
	if err := m.ActivateGlobal(e.ID); err != nil {
		done.call("", err)
		return
	}
	m.libraryChanged()
	msg := fmt.Sprintf("%% %s runs client-wide now.", e.ID)
	if len(left) > 0 {
		msg += fmt.Sprintf(" It stopped in %s (its data there is kept).", strings.Join(left, ", "))
	}
	done.call(msg, nil)
}

func (m *Manager) rescopeWorld(e LibEntry, worlds []string, done Done) {
	if !allowsScope(e, ScopeWorld) {
		done.call("", fmt.Errorf("%s runs client-wide only (its manifest does not list world scope)", e.ID))
		return
	}
	_, wasGlobal := m.acts.Get("", e.ID)
	if wasGlobal {
		if err := m.acts.Mutate(func(f *activationsFile) error { f.drop("", e.ID); return nil }); err != nil {
			done.call("", err)
			return
		}
	}
	if e.Kind == KindMudlet || e.Kind == KindWPK {
		if err := m.SetScope(e.ID, ScopeWorld, false); err != nil {
			done.call("", err)
			return
		}
	}
	m.libraryChanged()
	msg := fmt.Sprintf("%% %s runs in worlds now", e.ID)
	if wasGlobal {
		msg += " (no longer client-wide)"
	}
	msg += "."
	var lines []string
	var next func(i int)
	next = func(i int) {
		if i == len(worlds) {
			if len(worlds) == 0 {
				msg += fmt.Sprintf(" /package -w <world> -e %s adds it to one.", e.ID)
			}
			done.call(strings.Join(append([]string{msg}, lines...), "\n"), nil)
			return
		}
		m.Activate(worlds[i], e.ID, ActivateOptions{}, func(s string, err error) {
			if err != nil {
				s = fmt.Sprintf("%% %s: %v", worlds[i], err)
			}
			if s != "" {
				lines = append(lines, s)
			}
			next(i + 1)
		})
	}
	next(0)
}
