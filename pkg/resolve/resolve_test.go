// SPDX-License-Identifier: GPL-3.0-or-later

package resolve

import (
	"reflect"
	"strings"
	"testing"
)

// mudletPkg is a Mudlet package with pkg/mpkg's default needs (16 2.5): abi at the installed
// level, any for every module.
func mudletPkg(name string) Participant {
	lua := map[string]string{ABIModule: ">=" + MudletAPI}
	for _, m := range Modules {
		lua[m] = Any
	}
	return Participant{ID: "pkg:" + name, Name: name, Kind: KindMudlet, Lua: lua, SoftDeps: true, Source: "default"}
}

func with(p Participant, kv ...string) Participant {
	lua := map[string]string{}
	for k, v := range p.Lua {
		lua[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		lua[kv[i]] = kv[i+1]
	}
	p.Lua = lua
	return p
}

// verifiedEnv has our Geyser built and verified against 5.1.2, the rest not built.
func verifiedEnv() Env {
	return Env{Mudlet: "5.1.2", Libs: map[string]string{"cairn": "1.0.0", "mudlet-compat": "1.0.0"},
		Ours: map[string]Ours{"Geyser": {Present: true, Version: "1.0.0", Verified: "5.1.2"}}}
}

func TestAllMudletWorldBootsLikeMudlet(t *testing.T) {
	l := Resolve([]Participant{mudletPkg("GUIFlex"), mudletPkg("gauges")}, Env{})
	if len(l.Waiting) != 0 || len(l.States) != 1 {
		t.Fatalf("waiting %v states %d", l.Waiting, len(l.States))
	}
	s := l.Main()
	if !s.Mudlet || !s.LuaGlobal || s.ABI != "mudlet-compat/abi@5.1.2" || !s.DownloadMudlet {
		t.Fatalf("state %+v", s)
	}
	for _, m := range Modules {
		if s.Modules[m] != "mudlet@5.1.2" || s.Reasons[m] != "Mudlet's: ours is not built yet" {
			t.Errorf("%s: %s (%s)", m, s.Modules[m], s.Reasons[m])
		}
	}
	want := append(append([]string{ABIModule}, Modules...), "pkg:GUIFlex", "pkg:gauges", "user")
	if !reflect.DeepEqual(s.Load, want) {
		t.Errorf("load %v", s.Load)
	}
	if !reflect.DeepEqual(s.Path, []string{"mudlet-lua@5.1.2"}) {
		t.Errorf("path %v", s.Path)
	}
	// installed: nothing to download
	if Resolve([]Participant{mudletPkg("GUIFlex")}, Env{Mudlet: "5.1.2"}).Main().DownloadMudlet {
		t.Error("download asked with mudlet-lua installed")
	}
}

func TestNativeWorldNeedsNoMudletLayer(t *testing.T) {
	l := Resolve([]Participant{{ID: "pkg:notes", Name: "notes", Kind: KindWPK}}, Env{})
	s := l.Main()
	if s.Mudlet || s.ABI == "" && s.Mudlet || s.DownloadMudlet || len(s.Path) != 0 {
		t.Fatalf("state %+v", s)
	}
	if !reflect.DeepEqual(s.Load, []string{"pkg:notes", "user"}) {
		t.Errorf("load %v", s.Load)
	}
	// the player's Mudlet-mode scripts would still get Mudlet's library
	if !s.LuaGlobal || s.Impl("Geyser") != Mudlet {
		t.Errorf("modules %v", s.Modules)
	}
}

// Nothing of ours is built: a package that insists on ours waits, honestly, and the world's other
// packages still run.
func TestOursMissingMakesOnlyThatPackageWait(t *testing.T) {
	strict := with(mudletPkg("strict"), "Geyser", WPMU)
	l := Resolve([]Participant{mudletPkg("GUIFlex"), strict}, Env{Mudlet: "5.1.2"})
	if len(l.Waiting) != 1 || l.Waiting[0].Package != "strict" || l.Waiting[0].Conflict.Kind != ConflictMissing {
		t.Fatalf("waiting %+v", l.Waiting)
	}
	if !strings.Contains(l.WaitingFor("strict"), "WaypointMU's own Geyser, which is not built yet") ||
		!strings.Contains(l.WaitingFor("strict"), "/package needs strict mudlet") {
		t.Errorf("reason %q", l.WaitingFor("strict"))
	}
	if s := l.Main(); !reflect.DeepEqual(s.Packages, []string{"GUIFlex"}) || !s.LuaGlobal {
		t.Errorf("main %+v", s)
	}
	// wpmu for every module (/package needs X wpmu), alone in a world
	all := mudletPkg("ours")
	for _, m := range Modules {
		all.Lua[m] = WPMU
	}
	l = Resolve([]Participant{all}, Env{})
	if l.WaitingFor("ours") == "" || l.Main().Mudlet {
		t.Errorf("waiting %v main %+v", l.Waiting, l.Main())
	}
}

func TestVerifiedOursIsTheDefault(t *testing.T) {
	l := Resolve([]Participant{mudletPkg("GUIFlex")}, verifiedEnv())
	s := l.Main()
	if s.Modules["Geyser"] != "wpmu@1.0.0" || s.Reasons["Geyser"] != "ours, verified against Mudlet 5.1.2" {
		t.Fatalf("Geyser %s (%s)", s.Modules["Geyser"], s.Reasons["Geyser"])
	}
	if s.Modules["DB"] != "mudlet@5.1.2" || s.LuaGlobal {
		t.Errorf("DB %s, LuaGlobal %v", s.Modules["DB"], s.LuaGlobal)
	}
	if len(s.Path) != 3 || !strings.HasPrefix(s.Path[0], "mudlet-lua@5.1.2[") || strings.Contains(s.Path[0], "Geyser") ||
		s.Path[1] != "mudlet-compat/lib@1.0.0" || s.Path[2] != "cairn@1.0.0" {
		t.Errorf("path %v", s.Path)
	}
	if s.Load[0] != ABIModule || s.Load[1] != "cairn" || s.Load[2] != "Inspect" {
		t.Errorf("load %v", s.Load)
	}
	// verified against 5.1.2 only: a package targeting a newer Mudlet gets Mudlet's (16 2.6 step 3)
	env := verifiedEnv()
	env.ABI = []string{"5.1.2", "5.2.0"}
	s = Resolve([]Participant{with(mudletPkg("new"), ABIModule, ">=5.2")}, env).Main()
	if s.ABI != "mudlet-compat/abi@5.2.0" || s.Impl("Geyser") != Mudlet || !strings.Contains(s.Reasons["Geyser"], "verified against Mudlet 5.1.2, the packages target 5.2.0") {
		t.Errorf("abi %s Geyser %s (%s)", s.ABI, s.Modules["Geyser"], s.Reasons["Geyser"])
	}
	// verified, but partial against nothing: Mudlet's
	env = verifiedEnv()
	env.Ours["Geyser"] = Ours{Present: true, Version: "1.0.0"}
	if s := Resolve([]Participant{mudletPkg("p")}, env).Main(); s.Impl("Geyser") != Mudlet || s.Reasons["Geyser"] != "Mudlet's: ours is partial at 5.1.2" {
		t.Errorf("partial: %s (%s)", s.Modules["Geyser"], s.Reasons["Geyser"])
	}
	// lua_force_mudlet
	env = verifiedEnv()
	env.Force = []string{"all"}
	if s := Resolve([]Participant{mudletPkg("p")}, env).Main(); s.Impl("Geyser") != Mudlet || !s.LuaGlobal {
		t.Errorf("forced: %s", s.Modules["Geyser"])
	}
}

func TestConflictFirstComeAndDryRun(t *testing.T) {
	env := verifiedEnv()
	a := with(mudletPkg("a"), "Geyser", WPMU)
	b := with(mudletPkg("b"), "Geyser", Mudlet)
	l := Resolve([]Participant{a, b}, env)
	if l.WaitingFor("b") == "" || l.WaitingFor("a") != "" || l.Main().Impl("Geyser") != WPMU {
		t.Fatalf("waiting %v", l.Waiting)
	}
	if c := l.Waiting[0].Conflict; c.Kind != ConflictModule || c.Module != "Geyser" || !strings.Contains(c.Text, "a accepts wpmu; b accepts mudlet") {
		t.Errorf("conflict %+v", c)
	}
	d := DryRun([]Participant{a}, b, env)
	if d.OK || len(d.Conflicts) != 1 || !reflect.DeepEqual(d.Offers, []string{"isolate", "cancel"}) {
		t.Fatalf("dry %+v", d)
	}
	// nothing applied: the dry run returns locks, the caller writes nothing
	if d.Before.Main().Impl("Geyser") != WPMU || d.After.WaitingFor("b") == "" {
		t.Errorf("before %v after %v", d.Before.Main().Modules["Geyser"], d.After.Waiting)
	}
	// (a): one says any, the other mudlet: Mudlet's for all, shown as a change for the others
	d = DryRun([]Participant{mudletPkg("GUIFlex")}, b, env)
	if !d.OK || len(d.Changes) != 1 || d.Changes[0].Module != "Geyser" || d.Changes[0].From != "wpmu@1.0.0" ||
		d.Changes[0].To != "mudlet@5.1.2" || !reflect.DeepEqual(d.Changes[0].Packages, []string{"GUIFlex"}) {
		t.Errorf("changes %+v", d)
	}
	// ours missing: isolation would not help
	d = DryRun(nil, with(mudletPkg("strict"), "Geyser", WPMU), Env{})
	if d.OK || !reflect.DeepEqual(d.Offers, []string{"cancel"}) {
		t.Errorf("missing: %+v", d)
	}
}

func TestIsolatedPackageResolvesAlone(t *testing.T) {
	env := verifiedEnv()
	iso := with(mudletPkg("strict-ui"), "Geyser", Mudlet)
	iso.Isolated = true
	l := Resolve([]Participant{with(mudletPkg("a"), "Geyser", WPMU), iso}, env)
	if len(l.Waiting) != 0 || len(l.States) != 2 {
		t.Fatalf("waiting %v states %v", l.Waiting, l.States)
	}
	s := l.States[1]
	if s.ID != "pkg:strict-ui" || !s.Isolated || s.Impl("Geyser") != Mudlet || !reflect.DeepEqual(s.Packages, []string{"strict-ui"}) {
		t.Errorf("isolated %+v", s)
	}
	if !reflect.DeepEqual(l.Main().Packages, []string{"a"}) {
		t.Errorf("main %v", l.Main().Packages)
	}
}

func TestDependencies(t *testing.T) {
	w := func(name string, deps ...string) Participant {
		return Participant{ID: "pkg:" + name, Name: name, Kind: KindWPK, Deps: deps}
	}
	// dependency order, ties by world order
	l := Resolve([]Participant{w("ui", "lib"), w("other"), w("lib")}, Env{})
	if !reflect.DeepEqual(l.Main().Packages, []string{"other", "lib", "ui"}) {
		t.Errorf("order %v", l.Main().Packages)
	}
	// a missing hard dependency waits, and so do its dependents
	l = Resolve([]Participant{w("ui", "lib"), w("lib", "core")}, Env{})
	if !strings.Contains(l.WaitingFor("lib"), "needs core, which is not active") || !strings.Contains(l.WaitingFor("ui"), "needs lib, which waits") {
		t.Errorf("waiting %v", l.Waiting)
	}
	// a cycle
	l = Resolve([]Participant{w("x", "y"), w("y", "x"), w("z")}, Env{})
	if l.WaitingFor("x") == "" || !reflect.DeepEqual(l.Main().Packages, []string{"y", "z"}) && !reflect.DeepEqual(l.Main().Packages, []string{"z"}) {
		t.Errorf("cycle: waiting %v packages %v", l.Waiting, l.Main().Packages)
	}
	// Mudlet's config.lua dependencies only order (Mudlet does not enforce them)
	m := mudletPkg("m")
	m.Deps = []string{"absent"}
	l = Resolve([]Participant{m}, Env{})
	if len(l.Waiting) != 0 || len(l.Notes) != 1 {
		t.Errorf("soft: waiting %v notes %v", l.Waiting, l.Notes)
	}
}

func TestABICairnPairsAndBadNeeds(t *testing.T) {
	l := Resolve([]Participant{with(mudletPkg("future"), ABIModule, ">=6.0")}, Env{})
	if c := l.Waiting; len(c) != 1 || c[0].Conflict.Kind != ConflictABI {
		t.Errorf("abi: %v", c)
	}
	native := Participant{ID: "pkg:n", Name: "n", Kind: KindWPK, Lua: map[string]string{"cairn.ui": "^1.0"}}
	if l := Resolve([]Participant{native}, Env{}); l.Waiting[0].Conflict.Kind != ConflictLibrary {
		t.Errorf("cairn missing: %v", l.Waiting)
	}
	l = Resolve([]Participant{native}, Env{Libs: map[string]string{"cairn": "1.2.0"}})
	if len(l.Waiting) != 0 || l.Main().Mudlet || !reflect.DeepEqual(l.Main().Load, []string{"cairn", "pkg:n", "user"}) {
		t.Errorf("cairn: %v %+v", l.Waiting, l.Main())
	}
	if l := Resolve([]Participant{native}, Env{Libs: map[string]string{"cairn": "2.0.0"}}); l.WaitingFor("n") == "" {
		t.Error("cairn 2.0.0 fits ^1.0")
	}
	env := verifiedEnv()
	env.Ours["GUIUtils"] = Ours{Present: true, Version: "1.0.0"}
	env.Refused = []Pair{{"mudlet:GUIUtils", "wpmu:Geyser"}}
	if l := Resolve([]Participant{mudletPkg("p")}, env); len(l.Waiting) != 1 || l.Waiting[0].Conflict.Kind != ConflictPair {
		t.Errorf("pair: %v", l.Waiting)
	}
	if l := Resolve([]Participant{with(mudletPkg("bad"), "DB", "sqlite")}, Env{}); l.Waiting[0].Conflict.Kind != ConflictBad {
		t.Errorf("bad: %v", l.Waiting)
	}
	// a version range on an implementation
	if l := Resolve([]Participant{with(mudletPkg("v"), "DB", "mudlet@>=5.2")}, Env{Mudlet: "5.1.2"}); l.WaitingFor("v") == "" ||
		!strings.Contains(l.WaitingFor("v"), "v accepts mudlet@>=5.2; Mudlet's is 5.1.2") {
		t.Errorf("range: %v", l.Waiting)
	}
}

func TestInputsChangeWithNeedsAndEnv(t *testing.T) {
	p := []Participant{mudletPkg("a")}
	i := Inputs(p, Env{})
	if i != Inputs([]Participant{mudletPkg("a")}, Env{}) {
		t.Error("inputs not stable")
	}
	if i == Inputs([]Participant{with(mudletPkg("a"), "DB", Mudlet)}, Env{}) || i == Inputs(p, Env{Mudlet: "5.1.2"}) {
		t.Error("inputs did not change")
	}
}

func TestModuleFiles(t *testing.T) {
	if ModuleOf("geyser/GeyserLabel.lua") != "Geyser" || ModuleOf("DB.lua") != "DB" || ModuleOf("3rdparty/Inspect.lua") != "Inspect" || ModuleOf("x.lua") != "" {
		t.Error("ModuleOf")
	}
	n := 0
	for _, m := range Modules {
		n += len(ModuleFiles[m])
	}
	if n != 35 || len(ModuleFiles) != len(Modules) {
		t.Errorf("%d files", n)
	}
}
