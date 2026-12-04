// SPDX-License-Identifier: GPL-3.0-or-later

// Package resolve is the runtime resolver of docs/design/16-standard-library.md 2.6 (phase P3):
// it merges the runtime needs of every package active in one world into one resolution per Lua
// state: the mudlet-compat/abi level, an implementation per library module (Mudlet's real module
// from the mudlet-lua library, or WaypointMU's own clean-room module from mudlet-compat/lib), the
// load order, and the conflicts. The result is the world's runtime.lock.json.
//
// The package is pure: it knows nothing of files, worlds or the package manager. pkg/mpkg
// collects the participants and the environment (what is installed, what of ours is verified)
// and writes the lock; lang/lua/mudlet loads the resolved modules.
//
// In C terms (16 2.2): the participants are the translation units, the needs their #includes,
// the resolution the link map, and the load order the link order.
package resolve

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// Schema is the version of the lock format.
const Schema = 1

// ABIModule is the needs key of the Mudlet C++ API level (16 2.3).
const ABIModule = "mudlet-compat/abi"

// MudletAPI is the Mudlet C++ API level lang/lua/mudlet provides (getMudletVersion; 16 1.6).
const MudletAPI = "5.1.2"

// MudletPin is the mudlet-lua release the clients require (16 1.6): the version a missing
// mudlet-lua is downloaded at.
const MudletPin = "5.1.2"

// Implementations of a library module (16 2.5).
const (
	Mudlet = "mudlet" // Mudlet's real module, from the mudlet-lua library
	WPMU   = "wpmu"   // WaypointMU's own (mudlet-compat/lib over cairn; 16 2.4)
	Any    = "any"
)

// Participant kinds.
const (
	KindMudlet = "mudlet" // a Mudlet package (.mpackage, .xml)
	KindWPK    = "wpk"    // a WaypointMU Lua package (.wpk)
	KindUser   = "user"   // the player's own scripts
)

// Modules are Mudlet's Lua library modules in LuaGlobal.lua's load order (16 2.6 step 5).
// Inspect is LuaGlobal.lua's 3rdparty/Inspect.lua.
var Modules = []string{"Inspect", "StringUtils", "TableUtils", "DebugTools", "DateTime", "DB", "Geyser",
	"GUIUtils", "Other", "GMCP", "KeyCodes", "CursorShapes", "TTSValues", "IDManager"}

// ModuleFiles are the files of each module under mudlet-lua's lua/ folder, as LuaGlobal.lua 5.1.2
// lists them (the filtered view of 16 2.6, "Search paths").
var ModuleFiles = map[string][]string{
	"Inspect":     {"3rdparty/Inspect.lua"},
	"StringUtils": {"StringUtils.lua"},
	"TableUtils":  {"TableUtils.lua"},
	"DebugTools":  {"DebugTools.lua"},
	"DateTime":    {"DateTime.lua"},
	"DB":          {"DB.lua"},
	"Geyser": {"geyser/Geyser.lua", "geyser/GeyserGeyser.lua", "geyser/GeyserUtil.lua", "geyser/GeyserColor.lua",
		"geyser/GeyserSetConstraints.lua", "geyser/GeyserStyleSheet.lua", "geyser/GeyserContainer.lua",
		"geyser/GeyserWindow.lua", "geyser/GeyserLabel.lua", "geyser/GeyserGauge.lua", "geyser/GeyserMiniConsole.lua",
		"geyser/GeyserMapper.lua", "geyser/GeyserReposition.lua", "geyser/GeyserScrollBox.lua", "geyser/GeyserHBox.lua",
		"geyser/GeyserVBox.lua", "geyser/GeyserUserWindow.lua", "geyser/GeyserAdjustableContainer.lua",
		"geyser/GeyserCommandLine.lua", "geyser/GeyserTextEdit.lua", "geyser/GeyserButton.lua", "geyser/GeyserTests.lua"},
	"GUIUtils":     {"GUIUtils.lua"},
	"Other":        {"Other.lua"},
	"GMCP":         {"GMCP.lua"},
	"KeyCodes":     {"KeyCodes.lua"},
	"CursorShapes": {"CursorShapes.lua"},
	"TTSValues":    {"TTSValues.lua"},
	"IDManager":    {"IDManager.lua"},
}

// ModuleOf names the module a file of mudlet-lua's lua/ folder belongs to ("" for none).
func ModuleOf(file string) string {
	file = strings.TrimPrefix(strings.ReplaceAll(file, "\\", "/"), "./")
	for mod, fs := range ModuleFiles {
		for _, f := range fs {
			if f == file {
				return mod
			}
		}
	}
	return ""
}

// IsModule reports whether name is one of Mudlet's library modules.
func IsModule(name string) bool { return ModuleFiles[name] != nil }

// IsStdlib reports whether name is a module of our standard library, cairn (layer 2), whose
// implementation is always ours.
func IsStdlib(name string) bool { return name == "cairn" || strings.HasPrefix(name, "cairn.") }

// Participant is one package of a world (or the player's scripts) with its needs.
type Participant struct {
	// ID is "pkg:<name>" for a package, "user" for the player's scripts.
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Lua maps a module (a Mudlet library module, ABIModule, cairn or cairn.<x>) to what the
	// package accepts: for a Mudlet module wpmu, mudlet, any or a list (mudlet|wpmu), with an
	// optional @<range> on the implementation's version (mudlet@>=5.1); for ABIModule a range
	// (>=5.1); for cairn a range or wpmu/any. A module not listed is not needed.
	Lua map[string]string `json:"lua,omitempty"`
	// Deps are the packages (names) it depends on. Hard deps (a .wpk's deps) must be active or the
	// package waits; soft deps (Mudlet config.lua's dependencies, which Mudlet does not enforce)
	// only order the load.
	Deps     []string `json:"deps,omitempty"`
	SoftDeps bool     `json:"soft_deps,omitempty"`
	// Isolated: it runs in its own Lua state (16 2.6 (b)).
	Isolated bool `json:"isolated,omitempty"`
	// Source says where the needs came from (manifest, package override, world override,
	// default), for the reasons shown to the user.
	Source string `json:"source,omitempty"`
}

// Ours describes WaypointMU's own implementation of a Mudlet library module.
type Ours struct {
	// Present: the module is installed (mudlet-compat/lib holds it).
	Present bool   `json:"present,omitempty"`
	Version string `json:"version,omitempty"`
	// Verified is the Mudlet version the compatibility table marks it verified (✅) against
	// (16 2.9); "" when it is partial or unverified.
	Verified string `json:"verified,omitempty"`
}

// Pair is a refused combination from the compatibility table (16 2.6 step 4), each side
// "<impl>:<Module>", e.g. {"mudlet:GUIUtils", "wpmu:Geyser"}.
type Pair struct{ A, B string }

// Env is what the resolver knows of the machine and the world.
type Env struct {
	// ABI are the mudlet-compat/abi levels available (default MudletAPI).
	ABI []string `json:"abi,omitempty"`
	// Mudlet is the installed mudlet-lua version, "" when it is not installed (it is then
	// resolved at MudletPin and flagged for download).
	Mudlet string `json:"mudlet,omitempty"`
	// Ours are our own modules, by module name; a module missing here is not built.
	Ours map[string]Ours `json:"ours,omitempty"`
	// Libs are other installed libraries by id with their version (cairn, mudlet-compat).
	Libs map[string]string `json:"libs,omitempty"`
	// Force is lua_force_mudlet (16 2.7): module names, or "all".
	Force []string `json:"force,omitempty"`
	// Refused are the pairs the compatibility table refuses.
	Refused []Pair `json:"refused,omitempty"`
}

// Lock is a world's runtime.lock.json (16 2.6).
type Lock struct {
	Schema int `json:"schema"`
	// Inputs is the sha256 of the participants and the environment it was resolved from.
	Inputs string  `json:"inputs"`
	States []State `json:"states"`
	// Waiting are the packages the resolution could not include, with the reason.
	Waiting []Waiting `json:"waiting,omitempty"`
	// Notes are things worth knowing that block nothing (a Mudlet package's missing dependency).
	Notes []string `json:"notes,omitempty"`
}

// State is one Lua state's resolution: the world's shared one ("main") or an isolated package's.
type State struct {
	ID       string `json:"id"`
	Isolated bool   `json:"isolated,omitempty"`
	// Mudlet: some package in it needs the Mudlet layer (abi and library modules). When false
	// the modules below are what the layer would load if the world runs Mudlet-compatible Lua
	// for the player's own scripts.
	Mudlet bool `json:"mudlet"`
	// ABI is "mudlet-compat/abi@<level>".
	ABI string `json:"abi,omitempty"`
	// Modules maps each library module to "<impl>@<version>".
	Modules map[string]string `json:"modules,omitempty"`
	// Reasons say why each module got its implementation (16 2.7).
	Reasons map[string]string `json:"reasons,omitempty"`
	// By lists the packages that constrained each module (/lib why).
	By map[string][]string `json:"by,omitempty"`
	// LuaGlobal: every module is Mudlet's, so Mudlet's own LuaGlobal.lua runs (an all-Mudlet world
	// boots exactly as Mudlet does).
	LuaGlobal bool `json:"lua_global,omitempty"`
	// Path is the search path of 16 2.6: mudlet-lua (filtered to the chosen files when mixed),
	// mudlet-compat/lib, cairn.
	Path []string `json:"path,omitempty"`
	// Load is the load order: abi, cairn, the modules, the packages ("pkg:<name>"), "user".
	Load []string `json:"load"`
	// Packages are the packages in the state, in load order.
	Packages []string `json:"packages,omitempty"`
	// DownloadMudlet: a module is Mudlet's and mudlet-lua is not installed (offered, R6).
	DownloadMudlet bool `json:"download_mudlet,omitempty"`
}

// Impl returns a module's implementation (Mudlet, WPMU or "").
func (s *State) Impl(module string) string {
	impl, _, _ := strings.Cut(s.Modules[module], "@")
	return impl
}

// Main returns the world's shared state.
func (l *Lock) Main() *State {
	for i := range l.States {
		if l.States[i].ID == "main" {
			return &l.States[i]
		}
	}
	return nil
}

// WaitingFor reports why a package waits ("" when it does not).
func (l *Lock) WaitingFor(name string) string {
	for _, w := range l.Waiting {
		if strings.EqualFold(w.Package, name) {
			return w.Reason
		}
	}
	return ""
}

// Conflict kinds.
const (
	ConflictModule  = "module"     // no implementation every package accepts
	ConflictMissing = "missing"    // the only accepted implementation is ours, which is not built
	ConflictABI     = "abi"        // no abi level in every range
	ConflictPair    = "pair"       // a refused pair of implementations
	ConflictLibrary = "library"    // a standard-library module that is not installed
	ConflictDep     = "dependency" // a dependency that is not active
	ConflictCycle   = "cycle"      // a dependency cycle
	ConflictBad     = "invalid"    // needs that cannot be read
)

// Conflict is one reason a resolution fails.
type Conflict struct {
	Kind     string   `json:"kind"`
	Module   string   `json:"module,omitempty"`
	Packages []string `json:"packages,omitempty"`
	Text     string   `json:"text"`
}

// Waiting is a package left out of the resolution.
type Waiting struct {
	Package  string   `json:"package"`
	Reason   string   `json:"reason"`
	Conflict Conflict `json:"conflict"`
}

// Inputs is the hash a lock records: it changes when any participant's needs or the environment
// changes, and only then is the world resolved again.
func Inputs(parts []Participant, env Env) string {
	b, _ := json.Marshal(struct {
		Schema int
		P      []Participant
		E      Env
	}{Schema, parts, env})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Resolve resolves a world: parts in world order (the player's scripts may be among them or are
// added last). Packages are admitted in dependency order; one that cannot join the resolution so
// far (a conflict, ours missing, a missing dependency) waits with the reason, and the rest still
// resolve. Isolated packages resolve alone, each in its own state.
func Resolve(parts []Participant, env Env) *Lock {
	env = env.norm()
	l := &Lock{Schema: Schema, Inputs: Inputs(parts, env)}
	var user *Participant
	var pk []Participant
	for i := range parts {
		if parts[i].Kind == KindUser {
			u := parts[i]
			user = &u
			continue
		}
		pk = append(pk, parts[i])
	}
	if user == nil {
		user = &Participant{ID: "user", Name: "user", Kind: KindUser}
	}
	ordered, waiting, notes := order(pk)
	l.Waiting, l.Notes = waiting, notes
	var shared []Participant
	var isolated []State
	waits := map[string]bool{}
	for _, w := range waiting {
		waits[strings.ToLower(w.Package)] = true
	}
	for _, p := range ordered {
		// a hard dependency that waits makes its dependents wait
		if dep := waitingDep(p, waits); dep != "" {
			c := Conflict{Kind: ConflictDep, Packages: []string{p.Name}, Text: fmt.Sprintf("%s needs %s, which waits", p.Name, dep)}
			l.Waiting = append(l.Waiting, Waiting{Package: p.Name, Reason: c.Text, Conflict: c})
			waits[strings.ToLower(p.Name)] = true
			continue
		}
		if p.Isolated {
			st, cs := resolveSet("pkg:"+p.Name, []Participant{p}, env)
			if len(cs) > 0 {
				l.Waiting = append(l.Waiting, Waiting{Package: p.Name, Reason: cs[0].Text, Conflict: cs[0]})
				waits[strings.ToLower(p.Name)] = true
				continue
			}
			st.Isolated = true
			isolated = append(isolated, st)
			continue
		}
		if _, cs := resolveSet("main", append(append([]Participant(nil), shared...), p), env); len(cs) > 0 {
			c := blame(cs, p)
			l.Waiting = append(l.Waiting, Waiting{Package: p.Name, Reason: c.Text, Conflict: c})
			waits[strings.ToLower(p.Name)] = true
			continue
		}
		shared = append(shared, p)
	}
	main, cs := resolveSet("main", append(shared, *user), env)
	if len(cs) > 0 {
		// the player's own needs conflict with the packages': the packages win, the player is told
		for _, c := range cs {
			l.Notes = append(l.Notes, "your scripts' needs: "+c.Text)
		}
		main, _ = resolveSet("main", shared, env)
		main.Load = append(main.Load, "user")
	}
	l.States = append([]State{main}, isolated...)
	return l
}

func waitingDep(p Participant, waits map[string]bool) string {
	if p.SoftDeps {
		return ""
	}
	for _, d := range p.Deps {
		if waits[strings.ToLower(d)] {
			return d
		}
	}
	return ""
}

// blame picks the conflict to report for p: one naming p first.
func blame(cs []Conflict, p Participant) Conflict {
	for _, c := range cs {
		for _, n := range c.Packages {
			if n == p.Name {
				return c
			}
		}
	}
	return cs[0]
}

func (e Env) norm() Env {
	if len(e.ABI) == 0 {
		e.ABI = []string{MudletAPI}
	}
	return e
}

// order sorts packages by dependencies, ties by their position (the world order). Hard deps that
// are not present, and hard cycles, make the package wait; soft ones are notes.
func order(parts []Participant) (out []Participant, waiting []Waiting, notes []string) {
	idx := map[string]int{}
	for i, p := range parts {
		idx[strings.ToLower(p.Name)] = i
	}
	deps := make([][]int, len(parts))
	gone := make([]bool, len(parts))
	for i, p := range parts {
		for _, d := range p.Deps {
			j, ok := idx[strings.ToLower(d)]
			switch {
			case ok && j != i:
				deps[i] = append(deps[i], j)
			case ok:
			case p.SoftDeps:
				notes = append(notes, fmt.Sprintf("%s lists %s as a dependency, which is not active in this world", p.Name, d))
			default:
				c := Conflict{Kind: ConflictDep, Packages: []string{p.Name}, Text: fmt.Sprintf("%s needs %s, which is not active in this world", p.Name, d)}
				waiting = append(waiting, Waiting{Package: p.Name, Reason: c.Text, Conflict: c})
				gone[i] = true
			}
		}
	}
	done := make([]bool, len(parts))
	ready := func(i int) bool {
		for _, j := range deps[i] {
			if !done[j] {
				return false
			}
		}
		return true
	}
	for n := 0; n < len(parts); {
		progressed := false
		for i := range parts {
			if done[i] || !ready(i) {
				continue
			}
			done[i] = true
			n++
			if !gone[i] {
				out = append(out, parts[i])
			}
			progressed = true
			break // lowest position first, then look again from the start
		}
		if progressed {
			continue
		}
		// a cycle: the first remaining package breaks it
		for i := range parts {
			if done[i] {
				continue
			}
			var names []string
			for _, j := range deps[i] {
				if !done[j] {
					names = append(names, parts[j].Name)
				}
			}
			done[i] = true
			n++
			if parts[i].SoftDeps || gone[i] {
				if !gone[i] {
					notes = append(notes, fmt.Sprintf("%s's dependencies form a cycle (through %s); it loads in its world order", parts[i].Name, strings.Join(names, ", ")))
					out = append(out, parts[i])
				}
			} else {
				c := Conflict{Kind: ConflictCycle, Packages: []string{parts[i].Name}, Text: fmt.Sprintf("%s's dependencies form a cycle (through %s)", parts[i].Name, strings.Join(names, ", "))}
				waiting = append(waiting, Waiting{Package: parts[i].Name, Reason: c.Text, Conflict: c})
			}
			break
		}
	}
	return out, waiting, notes
}

// accept is what one participant accepts for one module: implementation -> version range.
type accept map[string]*pkg.Range

func parseAccept(v string) (accept, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	impls, rng, hasRange := strings.Cut(v, "@")
	var r *pkg.Range
	if hasRange {
		x, err := parseRange(rng)
		if err != nil {
			return nil, err
		}
		r = &x
	}
	a := accept{}
	for _, x := range strings.Split(impls, "|") {
		switch strings.TrimSpace(x) {
		case Mudlet:
			a[Mudlet] = r
		case WPMU:
			a[WPMU] = r
		case Any, "":
			a[Mudlet], a[WPMU] = r, r
		default:
			return nil, fmt.Errorf("%q is not wpmu, mudlet or any", x)
		}
	}
	return a, nil
}

// parseRange reads a range, allowing short versions (">=5.1" is ">=5.1.0").
func parseRange(s string) (pkg.Range, error) {
	s = strings.TrimSpace(s)
	op := ""
	for _, p := range []string{">=", "^", "~", "="} {
		if strings.HasPrefix(s, p) {
			op, s = p, s[len(p):]
			break
		}
	}
	return pkg.ParseRange(op + fullVersion(s))
}

func fullVersion(s string) string {
	if s == "" || s == "*" {
		return s
	}
	core, pre, hasPre := strings.Cut(s, "-")
	for strings.Count(core, ".") < 2 {
		core += ".0"
	}
	if hasPre {
		return core + "-" + pre
	}
	return core
}

func allows(r *pkg.Range, version string) bool {
	if r == nil {
		return true
	}
	v, err := pkg.ParseVersion(fullVersion(version))
	if err != nil {
		return false
	}
	return r.Allows(v)
}

// newer reports whether version a is at least b.
func atLeast(a, b string) bool {
	va, ea := pkg.ParseVersion(fullVersion(a))
	vb, eb := pkg.ParseVersion(fullVersion(b))
	return ea == nil && eb == nil && va.Compare(vb) >= 0
}

func (e Env) forced(module string) bool {
	for _, f := range e.Force {
		if strings.EqualFold(f, "all") || strings.EqualFold(f, module) {
			return true
		}
	}
	return false
}

// resolveSet resolves one Lua state from its participants (16 2.6 steps 2 to 5).
func resolveSet(id string, parts []Participant, env Env) (State, []Conflict) {
	st := State{ID: id, Modules: map[string]string{}, Reasons: map[string]string{}, By: map[string][]string{}}
	var cs []Conflict
	// which participants need the Mudlet layer at all
	needsLayer := false
	for _, p := range parts {
		if p.Kind == KindMudlet {
			needsLayer = true
		}
		for k := range p.Lua {
			if k == ABIModule || IsModule(k) {
				needsLayer = true
			}
		}
	}
	st.Mudlet = needsLayer
	accepts := map[string]map[string]accept{} // module -> participant name -> accept
	raws := map[string]map[string]string{}
	for _, p := range parts {
		for k, v := range p.Lua {
			if k == ABIModule || IsStdlib(k) {
				continue
			}
			if !IsModule(k) {
				continue // a module we do not know is not ours to refuse; shown by the package page
			}
			a, err := parseAccept(v)
			if err != nil {
				cs = append(cs, Conflict{Kind: ConflictBad, Module: k, Packages: []string{p.Name}, Text: fmt.Sprintf("%s's needs for %s: %v", p.Name, k, err)})
				continue
			}
			if accepts[k] == nil {
				accepts[k], raws[k] = map[string]accept{}, map[string]string{}
			}
			accepts[k][p.Name], raws[k][p.Name] = a, v
		}
	}
	// 2. abi: the highest available level inside every range
	abi := ""
	var abiBy []string
	for _, lv := range sortedDesc(env.ABI) {
		ok := true
		abiBy = abiBy[:0]
		for _, p := range parts {
			v, has := p.Lua[ABIModule]
			if !has {
				continue
			}
			abiBy = append(abiBy, p.Name)
			r, err := parseRange(v)
			if err != nil {
				cs = append(cs, Conflict{Kind: ConflictBad, Module: ABIModule, Packages: []string{p.Name}, Text: fmt.Sprintf("%s's needs for %s: %v", p.Name, ABIModule, err)})
				ok = false
				break
			}
			if !allows(&r, lv) {
				ok = false
				break
			}
		}
		if ok {
			abi = lv
			break
		}
	}
	if abi == "" && len(cs) == 0 {
		var who []string
		for _, p := range parts {
			if v, has := p.Lua[ABIModule]; has {
				who = append(who, p.Name+" "+v)
			}
		}
		cs = append(cs, Conflict{Kind: ConflictABI, Module: ABIModule, Packages: names(parts, ABIModule),
			Text: fmt.Sprintf("no Mudlet API level fits every package (%s; this client provides %s)", strings.Join(who, ", "), strings.Join(env.ABI, ", "))})
	}
	if abi != "" {
		st.ABI = ABIModule + "@" + abi
		if len(abiBy) > 0 {
			st.By[ABIModule] = append([]string(nil), abiBy...)
		}
	}
	target := abi // the Mudlet version the participants target
	if target == "" {
		target = MudletAPI
	}
	mudletVer := env.Mudlet
	if mudletVer == "" {
		mudletVer = MudletPin
	}
	// 3. each library module
	for _, mod := range Modules {
		impl, reason, by, c := chooseModule(mod, accepts[mod], raws[mod], env, target, mudletVer)
		if c != nil {
			cs = append(cs, *c)
			continue
		}
		ver := mudletVer
		if impl == WPMU {
			ver = env.Ours[mod].Version
		}
		st.Modules[mod] = impl + "@" + ver
		st.Reasons[mod] = reason
		if len(by) > 0 {
			st.By[mod] = by
		}
	}
	// cairn, layer 2: always ours, from the installed cairn library
	needCairn := false
	for _, p := range parts {
		for k, v := range p.Lua {
			if !IsStdlib(k) {
				continue
			}
			needCairn = true
			st.By[k] = append(st.By[k], p.Name)
			have, ok := env.Libs["cairn"]
			if !ok {
				cs = append(cs, Conflict{Kind: ConflictLibrary, Module: k, Packages: []string{p.Name},
					Text: fmt.Sprintf("%s needs %s, and the cairn library is not installed", p.Name, k)})
				continue
			}
			lv := strings.ToLower(strings.TrimSpace(v))
			if lv == WPMU || lv == Any || lv == "" {
				continue
			}
			lv = strings.TrimPrefix(strings.TrimPrefix(lv, "wpmu@"), "any@")
			r, err := parseRange(lv)
			if err != nil {
				cs = append(cs, Conflict{Kind: ConflictBad, Module: k, Packages: []string{p.Name}, Text: fmt.Sprintf("%s's needs for %s: %v", p.Name, k, err)})
			} else if !allows(&r, have) {
				cs = append(cs, Conflict{Kind: ConflictLibrary, Module: k, Packages: []string{p.Name},
					Text: fmt.Sprintf("%s needs %s %s; cairn %s is installed", p.Name, k, v, have)})
			}
		}
	}
	// 4. refused pairs
	for _, pr := range env.Refused {
		if st.has(pr.A) && st.has(pr.B) {
			cs = append(cs, Conflict{Kind: ConflictPair, Packages: append(names(parts, modOf(pr.A)), names(parts, modOf(pr.B))...),
				Text: fmt.Sprintf("%s and %s do not work together (compatibility table)", pairText(pr.A), pairText(pr.B))})
		}
	}
	// 5. order and path
	mixed := false
	for _, mod := range Modules {
		if st.Impl(mod) != Mudlet {
			mixed = true
		}
	}
	anyMudlet, anyOurs := false, false
	var mudletFiles []string
	for _, mod := range Modules {
		switch st.Impl(mod) {
		case Mudlet:
			anyMudlet = true
			mudletFiles = append(mudletFiles, mod)
		case WPMU:
			anyOurs = true
		}
	}
	st.LuaGlobal = !mixed && len(cs) == 0
	if needsLayer {
		st.Load = append(st.Load, ABIModule)
	}
	if needCairn || (needsLayer && anyOurs) {
		st.Load = append(st.Load, "cairn")
	}
	if needsLayer {
		st.Load = append(st.Load, Modules...)
		st.DownloadMudlet = anyMudlet && env.Mudlet == ""
	}
	if anyMudlet && needsLayer {
		if mixed {
			st.Path = append(st.Path, fmt.Sprintf("mudlet-lua@%s[%s]", mudletVer, strings.Join(mudletFiles, ",")))
		} else {
			st.Path = append(st.Path, "mudlet-lua@"+mudletVer)
		}
	}
	if anyOurs && needsLayer {
		st.Path = append(st.Path, "mudlet-compat/lib@"+env.Libs["mudlet-compat"])
	}
	if needCairn || (anyOurs && needsLayer) {
		st.Path = append(st.Path, "cairn@"+env.Libs["cairn"])
	}
	for _, p := range parts {
		if p.Kind == KindUser {
			continue
		}
		st.Packages = append(st.Packages, p.Name)
		st.Load = append(st.Load, "pkg:"+p.Name)
	}
	st.Load = append(st.Load, "user")
	if len(st.By) == 0 {
		st.By = nil
	}
	return st, cs
}

func (s *State) has(implMod string) bool {
	impl, mod, ok := strings.Cut(implMod, ":")
	return ok && s.Impl(mod) == impl
}

func modOf(implMod string) string { _, m, _ := strings.Cut(implMod, ":"); return m }

func pairText(implMod string) string {
	impl, mod, _ := strings.Cut(implMod, ":")
	if impl == WPMU {
		return "our " + mod
	}
	return "Mudlet's " + mod
}

func names(parts []Participant, module string) []string {
	var out []string
	for _, p := range parts {
		if _, ok := p.Lua[module]; ok {
			out = append(out, p.Name)
		}
	}
	return out
}

// chooseModule is 16 2.6 step 3 for one module: intersect what the participants accept, then
// default by verified equivalence (2.9). raw are the participants' values, for the messages.
func chooseModule(mod string, acc map[string]accept, raw map[string]string, env Env, target, mudletVer string) (impl, reason string, by []string, c *Conflict) {
	ours := env.Ours[mod]
	var pnames []string
	for n := range acc {
		pnames = append(pnames, n)
	}
	sort.Strings(pnames)
	okM, okW := true, true
	only := map[string][]string{} // impl -> participants that accept only it
	for _, n := range pnames {
		a := acc[n]
		rM, hasM := a[Mudlet]
		rW, hasW := a[WPMU]
		if !hasM || !allows(rM, mudletVer) {
			okM = false
		}
		// ours when it is not built is judged below (missing), not as a version misfit
		if !hasW || (ours.Present && !allows(rW, ours.Version)) {
			okW = false
		}
		if !hasM {
			only[WPMU] = append(only[WPMU], n)
		}
		if !hasW {
			only[Mudlet] = append(only[Mudlet], n)
		}
	}
	by = pnames
	if env.forced(mod) {
		if okM {
			return Mudlet, "Mudlet's: lua_force_mudlet is set for this world", by, nil
		}
		return "", "", by, &Conflict{Kind: ConflictModule, Module: mod, Packages: pnames,
			Text: fmt.Sprintf("lua_force_mudlet asks for Mudlet's %s, which does not fit %s", mod, accepted(pnames, raw))}
	}
	switch {
	case okM && okW:
		switch {
		case !ours.Present:
			return Mudlet, "Mudlet's: ours is not built yet", by, nil
		case ours.Verified == "":
			return Mudlet, fmt.Sprintf("Mudlet's: ours is partial at %s", target), by, nil
		case !atLeast(ours.Verified, target):
			return Mudlet, fmt.Sprintf("Mudlet's: ours is verified against Mudlet %s, the packages target %s", ours.Verified, target), by, nil
		}
		return WPMU, fmt.Sprintf("ours, verified against Mudlet %s", ours.Verified), by, nil
	case okM:
		if len(only[Mudlet]) > 0 {
			return Mudlet, fmt.Sprintf("Mudlet's: %s requires it", strings.Join(only[Mudlet], ", ")), by, nil
		}
		return Mudlet, "Mudlet's: ours does not fit the packages' version ranges", by, nil
	case okW:
		who := only[WPMU]
		if len(who) == 0 {
			who = pnames
		}
		if !ours.Present {
			return "", "", by, &Conflict{Kind: ConflictMissing, Module: mod, Packages: who,
				Text: fmt.Sprintf("%s requires WaypointMU's own %s, which is not built yet (Mudlet's is the only one; /package needs %s mudlet)", strings.Join(who, ", "), mod, who[0])}
		}
		return WPMU, fmt.Sprintf("ours: %s requires it", strings.Join(who, ", ")), by, nil
	}
	if !ours.Present && len(only[WPMU]) > 0 {
		// what insists on ours could not run even alone: say that, not the clash
		who := only[WPMU]
		return "", "", by, &Conflict{Kind: ConflictMissing, Module: mod, Packages: who,
			Text: fmt.Sprintf("%s requires WaypointMU's own %s, which is not built yet (Mudlet's is the only one; /package needs %s mudlet)", strings.Join(who, ", "), mod, who[0])}
	}
	return "", "", by, &Conflict{Kind: ConflictModule, Module: mod, Packages: pnames,
		Text: fmt.Sprintf("no %s fits every package (%s; Mudlet's is %s, ours %s)", mod, accepted(pnames, raw), mudletVer, oursText(ours))}
}

func accepted(pnames []string, raw map[string]string) string {
	var parts []string
	for _, n := range pnames {
		parts = append(parts, n+" accepts "+raw[n])
	}
	return strings.Join(parts, "; ")
}

func oursText(o Ours) string {
	switch {
	case !o.Present:
		return "not built"
	case o.Verified == "":
		return o.Version + ", partial"
	}
	return o.Version + ", verified against " + o.Verified
}

func sortedDesc(vs []string) []string {
	out := append([]string(nil), vs...)
	sort.SliceStable(out, func(i, j int) bool { return atLeast(out[i], out[j]) && !atLeast(out[j], out[i]) })
	return out
}

// Change is what a dry resolution changes for the world's other packages (25 4.3).
type Change struct {
	Module string `json:"module"`
	From   string `json:"from"`
	To     string `json:"to"`
	// Packages are the other packages in the state, whose module changes.
	Packages []string `json:"packages,omitempty"`
}

// Dry is a dry resolution: what would happen if a participant were added or changed (16 2.6
// "Conflicts", 25 4.3). Nothing is applied.
type Dry struct {
	// OK: the package joins the world's shared state (or its own isolated one).
	OK bool `json:"ok"`
	// Conflicts are why it would not; Offers the choices left (16 2.6: isolate, cancel).
	Conflicts []Conflict `json:"conflicts,omitempty"`
	Offers    []string   `json:"offers,omitempty"`
	// Changes are the modules whose implementation changes for the others.
	Changes []Change `json:"changes,omitempty"`
	// Before and After are the two locks.
	Before *Lock `json:"-"`
	After  *Lock `json:"-"`
}

// DryRun resolves the world as it is (parts) and with p added (or replacing the participant with
// the same name), and reports conflicts and changes without applying anything.
func DryRun(parts []Participant, p Participant, env Env) Dry {
	before := Resolve(parts, env)
	var next []Participant
	replaced := false
	for _, x := range parts {
		if x.Kind != KindUser && strings.EqualFold(x.Name, p.Name) {
			next = append(next, p)
			replaced = true
			continue
		}
		next = append(next, x)
	}
	if !replaced {
		next = append(next, p)
	}
	after := Resolve(next, env)
	d := Dry{Before: before, After: after, OK: true}
	for _, w := range after.Waiting {
		if strings.EqualFold(w.Package, p.Name) {
			d.OK = false
			d.Conflicts = append(d.Conflicts, w.Conflict)
		}
	}
	if !d.OK {
		if !p.Isolated && d.Conflicts[0].Kind != ConflictDep && d.Conflicts[0].Kind != ConflictCycle && d.Conflicts[0].Kind != ConflictMissing {
			// alone it might resolve: isolation is an offer (16 2.6 (b))
			if _, cs := resolveSet("pkg:"+p.Name, []Participant{p}, env.norm()); len(cs) == 0 {
				d.Offers = append(d.Offers, "isolate")
			}
		}
		d.Offers = append(d.Offers, "cancel")
		return d
	}
	b, a := before.Main(), after.Main()
	for _, mod := range Modules {
		if b.Modules[mod] == a.Modules[mod] || !b.Mudlet {
			continue
		}
		var others []string
		for _, n := range b.Packages {
			if !strings.EqualFold(n, p.Name) {
				others = append(others, n)
			}
		}
		if len(others) > 0 {
			d.Changes = append(d.Changes, Change{Module: mod, From: b.Modules[mod], To: a.Modules[mod], Packages: others})
		}
	}
	return d
}
