// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// lualib.go: which Lua library a Mudlet package runs on (docs/design/16 2.5 to 2.9, 25 4.1), and
// fetching Mudlet's when it is needed (ruling R6).
//
// A Mudlet package can run on Mudlet's own Lua library (the mudlet-lua library: Mudlet's files,
// unmodified, GPL-2.0, downloaded from the WaypointMU registry) or on WaypointMU's own (cairn and
// the mudlet-compat adapters, the clean-room layer). Installing one asks the player which, with a
// recommendation, and stores the answer as the package's needs in its library entry (25 4.1:
// {"mode":"mudlet"} or {"mode":"wpmu"}), so it applies in every world and survives upgrades.
// Choosing Mudlet's library is the consent to download it: the question names its size and
// licence. Without a person to ask, the recommendation (Mudlet's) is recorded and nothing is
// downloaded; the library is offered when a world that needs it loads (EnsureLua).
//
// Whether a world's Lua state is Mudlet mode at all is decided here: a world runs Mudlet mode when
// any of its Mudlet packages runs on Mudlet's library (chosen, or undecided: the default while no
// module of ours is verified, 16 2.9), and native when every one chose ours. Inside a Mudlet-mode
// state the resolver (runtime.go, 16 P3) chooses each module's implementation.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// MudletLuaID is Mudlet's Lua library in the registry.
const MudletLuaID = "mudlet-lua"

// The Lua libraries a Mudlet package can run on (the needs mode, 25 4.1).
const (
	LuaMudlet = "mudlet" // Mudlet's own Lua library (mudlet-lua)
	LuaWPMU   = "wpmu"   // WaypointMU's own: cairn and mudlet-compat (16 2.4)
)

// QuestionLuaLibrary marks the Consent that asks which Lua library a Mudlet package runs on: yes
// is Mudlet's (Consent.Yes), no WaypointMU's own (Consent.No).
const QuestionLuaLibrary = "lua-library"

// Libraries is the client's script-library store as the manager needs it (R6: libraries are
// never in a binary, are verified before install and installed only with consent).
// lang/tf/boot's *Boot implements it.
type Libraries interface {
	// Usable reports whether a library can be used now.
	Usable(id string) bool
	// Lookup resolves what downloading a library means (version, size, licence), off the loop;
	// done runs on it.
	Lookup(id string, done func(m pkg.Missing, err error))
	// Fetch downloads, verifies and installs a resolved library the player has agreed to; done
	// runs on the loop.
	Fetch(m pkg.Missing, done func(f pkg.Found, err error))
	// Offer asks for a library a feature needs now (the player's consent, or a recorded no, or
	// "deferred" without a person); done gets boot's Offer result ("installed" when it is now usable).
	Offer(id, why string, done func(result string))
	// Interactive reports whether a person can answer questions here.
	Interactive() bool
}

// SetLibraries gives the manager the client's library store (Options.Libraries), for a client
// that makes it after the manager.
func (m *Manager) SetLibraries(l Libraries) { m.o.Libraries = l }

// MudletModules are Mudlet's Lua library modules (16 2.5), in LuaGlobal.lua's order.
var MudletModules = []string{"StringUtils", "TableUtils", "DebugTools", "DateTime", "DB", "Geyser", "GUIUtils",
	"Other", "GMCP", "KeyCodes", "CursorShapes", "TTSValues", "IDManager"}

// VerifiedModules are the modules of ours marked verified (✅) against Mudlet 5.1.2 in the
// compatibility table (16 2.9). None is yet: the harness (16 P4) and the adapters (P5, P9) set them.
var VerifiedModules = map[string]bool{}

// CleanRoom reports whether WaypointMU's own library can run Mudlet packages: every Mudlet module
// verified; unverified lists the ones that are not.
func CleanRoom() (ready bool, unverified []string) {
	for _, mod := range MudletModules {
		if !VerifiedModules[mod] {
			unverified = append(unverified, mod)
		}
	}
	return len(unverified) == 0, unverified
}

// needsMode reads the Lua library mode of a needs override (NeedsOverride.Mode, 25 4.1): LuaMudlet,
// LuaWPMU, or "" when it names neither.
func needsMode(raw json.RawMessage) string {
	n, err := ParseNeeds(raw)
	if err != nil {
		return ""
	}
	switch n.Mode {
	case LuaMudlet, LuaWPMU:
		return n.Mode
	}
	return ""
}

// withMode sets the mode of a needs override, keeping its module entries.
func withMode(raw json.RawMessage, mode string) json.RawMessage {
	n, _ := ParseNeeds(raw)
	n.Mode = mode
	b, _ := json.Marshal(n)
	return b
}

// PackageLua is the Lua library a Mudlet package chose: its world's override, else its library
// entry's, else "" (undecided, which runs on Mudlet's while no module of ours is verified).
func (m *Manager) PackageLua(r Record) string {
	if v := needsMode(r.Needs); v != "" {
		return v
	}
	if e, ok := m.lib.Entry(r.Name); ok {
		return needsMode(e.Needs)
	}
	return ""
}

// LuaLibrary is the Lua library world's Mudlet packages need: "" with none, LuaMudlet when any
// runs on Mudlet's (chosen or undecided), LuaWPMU when every one chose WaypointMU's own.
func (m *Manager) LuaLibrary(world string) string {
	out := ""
	for _, r := range m.index(world).Packages {
		if r.Kind != KindMudlet {
			continue
		}
		if m.PackageLua(*r) == LuaWPMU {
			out = LuaWPMU
			continue
		}
		return LuaMudlet
	}
	return out
}

// mudletUsers names world's Mudlet packages that run on Mudlet's library.
func (m *Manager) mudletUsers(world string) []string {
	var out []string
	for _, r := range m.index(world).Packages {
		if r.Kind == KindMudlet && m.PackageLua(*r) != LuaWPMU {
			out = append(out, r.Name)
		}
	}
	return out
}

// EnsureLua offers Mudlet's Lua library when world needs it (LuaLibrary) and it is not installed:
// a world whose packages chose it loads, or a package installed while it could not be fetched.
// done gets true when the library is usable now (it was, or the player just installed it); the
// client then starts the world's Lua again in Mudlet mode. Without Options.Libraries it reports
// false at once, and the client says the library is missing as before.
func (m *Manager) EnsureLua(world string, done func(ok bool)) {
	l := m.o.Libraries
	if l == nil || m.LuaLibrary(world) != LuaMudlet {
		done(false)
		return
	}
	if l.Usable(MudletLuaID) {
		done(true)
		return
	}
	why := fmt.Sprintf("%s's Mudlet packages (%s) run on Mudlet's own Lua library, which is not installed.", world, strings.Join(m.mudletUsers(world), ", "))
	l.Offer(MudletLuaID, why, func(result string) { done(result == "installed" || result == "ok") })
}

// chooseLua asks which Lua library a newly installed Mudlet package runs on (before the world
// switches to Mudlet mode for it) and, when it is Mudlet's and not installed, downloads it. It
// asks only when the client gave Options.Libraries and the package has no choice yet; then runs
// next on the loop.
func (m *Manager) chooseLua(q Request, rec *Record, next func(note string)) {
	l := m.o.Libraries
	if l == nil || rec.Kind != KindMudlet || m.PackageLua(*rec) != "" {
		next("")
		return
	}
	world := q.World
	// one Lua state per world (16 2.6): when its other Mudlet packages already run on Mudlet's
	// library, this one joins them
	for _, r := range m.index(world).Packages {
		if r.Kind == KindMudlet && !strings.EqualFold(r.Name, rec.Name) && m.PackageLua(*r) != LuaWPMU {
			m.setChoice(rec.Name, LuaMudlet)
			m.ensureMudletLua(world, rec.Name, func(n string) {
				next(strings.TrimSpace(fmt.Sprintf("It runs on Mudlet's Lua library, as %s's other Mudlet packages do. %s", world, n)))
			})
			return
		}
	}
	if q.Asker == nil && m.o.Asker == nil && !l.Interactive() {
		// nobody to ask: the recommendation, without a download (offered when the world loads)
		m.setChoice(rec.Name, LuaMudlet)
		next("It runs on Mudlet's Lua library (recommended; nothing could be asked here). " + m.deferNote())
		return
	}
	ask := func(mi *pkg.Missing, lookupErr error) {
		m.askerFor(q.Asker).Confirm(m.luaConsent(world, rec.Name, mi, lookupErr), func(mudlet bool) {
			if !mudlet {
				m.setChoice(rec.Name, LuaWPMU)
				next("")
				return
			}
			m.setChoice(rec.Name, LuaMudlet)
			if mi == nil { // installed already, or the registry could not be reached
				if lookupErr != nil {
					next("Mudlet's Lua library could not be looked up (" + lookupErr.Error() + "); it is offered again when " + world + " loads.")
					return
				}
				next("")
				return
			}
			l.Fetch(*mi, func(_ pkg.Found, err error) {
				if err != nil {
					next("Mudlet's Lua library was not installed (" + err.Error() + "); it is offered again when " + world + " loads.")
					return
				}
				next("")
			})
		})
	}
	if l.Usable(MudletLuaID) {
		ask(nil, nil)
		return
	}
	l.Lookup(MudletLuaID, func(mi pkg.Missing, err error) {
		if err != nil {
			ask(nil, err)
			return
		}
		ask(&mi, nil)
	})
}

// ensureMudletLua offers Mudlet's Lua library for a package that runs on it, when it is missing.
func (m *Manager) ensureMudletLua(world, name string, next func(note string)) {
	l := m.o.Libraries
	if l.Usable(MudletLuaID) {
		next("")
		return
	}
	l.Offer(MudletLuaID, fmt.Sprintf("The Mudlet package %s runs on Mudlet's own Lua library, which is not installed.", name), func(r string) {
		switch r {
		case "installed", "ok":
			next("")
		case "deferred":
			next(m.deferNote())
		default:
			next("Without Mudlet's Lua library it waits; `/lib install " + MudletLuaID + "` installs it.")
		}
	})
}

func (m *Manager) deferNote() string {
	return "Mudlet's Lua library is not downloaded without your consent; `/lib install " + MudletLuaID + "` installs it."
}

func (m *Manager) setChoice(id, mode string) {
	if err := m.lib.Update(id, func(e *LibEntry) error { e.Needs = withMode(e.Needs, mode); return nil }); err != nil {
		m.logf("", "%% %s: recording its Lua library: %v", id, err)
	}
}

// luaConsent is the question: Mudlet's library (recommended) or WaypointMU's own, said honestly.
func (m *Manager) luaConsent(world, name string, mi *pkg.Missing, lookupErr error) Consent {
	mudlet := "Use Mudlet's own Lua library"
	switch {
	case mi != nil:
		mudlet += fmt.Sprintf(" (download %s %s, %s, %s; recommended for Mudlet packages)", MudletLuaID, mi.Release.Version, humanSize(mi.Release.Size), mi.Release.Licence)
	case lookupErr != nil:
		mudlet += " (" + MudletLuaID + ", GPL-2.0; recommended for Mudlet packages; the registry cannot be reached now, so it is downloaded later)"
	default:
		mudlet += " (installed; recommended for Mudlet packages)"
	}
	ours := "Use WaypointMU's own libraries (cairn and mudlet-compat)"
	c := Consent{World: world, Kind: KindMudlet, Name: name, Question: QuestionLuaLibrary, Yes: mudlet, No: ours,
		Title: fmt.Sprintf("The package %q was written for Mudlet. Which Lua library should it run on?", name)}
	c.Lines = append(c.Lines, "Mudlet's library: "+mudlet+".")
	if mi != nil {
		c.Lines = append(c.Lines, "  from "+mi.Release.URL+"; checked against the WaypointMU registry's signature and its sha256 before it is installed.")
	}
	if ready, unverified := CleanRoom(); ready {
		c.Lines = append(c.Lines, "WaypointMU's own: "+ours+"; every Mudlet module is verified against Mudlet 5.1.2.")
	} else {
		c.Lines = append(c.Lines, "WaypointMU's own: "+ours+". It cannot run this package yet: "+
			fmt.Sprintf("%d of Mudlet's %d library modules (%s) are not yet verified against Mudlet 5.1.2, ", len(unverified), len(MudletModules), strings.Join(unverified, ", "))+
			"so the package stays installed but does not run until you switch it to Mudlet's library (/package needs "+name+" mudlet).")
	}
	c.Lines = append(c.Lines, "The choice is kept with the package, for every world it runs in.")
	return c
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
