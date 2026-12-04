// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/pkg"
	"github.com/itsnotyoutoday/waypointmu/pkg/resolve"
)

func readLock(t *testing.T, m *Manager, world string) resolve.Lock {
	t.Helper()
	b, err := os.ReadFile(m.lockPath(world))
	if err != nil {
		t.Fatal(err)
	}
	var l resolve.Lock
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

// Two Mudlet packages on Mudlet's library: the world resolves to Mudlet's whole library (its own
// LuaGlobal.lua), runtime.lock.json is written next to index.json, and kept while nothing changes.
func TestRuntimeLockAllMudlet(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, &choiceAsker{mudlet: true}, libs)
	r.install(t, "W", r.src)
	r.install(t, "W", writeLuaPack(t, "second"))
	l, err := r.m.Runtime("W")
	if err != nil {
		t.Fatal(err)
	}
	disk := readLock(t, r.m, "W")
	if disk.Inputs != l.Inputs || filepath.Dir(r.m.lockPath("W")) != filepath.Dir(r.m.indexPath("W")) {
		t.Fatalf("lock on disk %s, in memory %s", disk.Inputs, l.Inputs)
	}
	s := l.Main()
	if !s.Mudlet || !s.LuaGlobal || s.Impl("Geyser") != resolve.Mudlet || strings.Join(s.Packages, ",") != "pack,second" {
		t.Fatalf("main %+v", s)
	}
	if got := s.Load[len(s.Load)-3:]; strings.Join(got, ",") != "pkg:pack,pkg:second,user" {
		t.Errorf("load %v", s.Load)
	}
	// unchanged inputs: the lock is read, not resolved again
	st1, _ := os.Stat(r.m.lockPath("W"))
	r.m.locks = nil
	time.Sleep(10 * time.Millisecond)
	if l2, _ := r.m.Runtime("W"); l2.Inputs != l.Inputs {
		t.Fatal("inputs changed")
	}
	if st2, _ := os.Stat(r.m.lockPath("W")); !st2.ModTime().Equal(st1.ModTime()) {
		t.Error("lock written again with unchanged inputs")
	}
}

// Nothing of ours is built yet (VerifiedModules empty, no mudlet-compat): a package switched to
// our library waits with the reason, the world's other package still runs, and a dry resolution
// reports the conflict without applying it.
func TestRuntimeOursMissingWaits(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, &choiceAsker{mudlet: true}, libs)
	r.install(t, "W", r.src)
	r.install(t, "W", writeLuaPack(t, "second"))
	before := readLock(t, r.m, "W")

	n, _ := ApplyNeeds(nil, []string{"wpmu"})
	d, err := r.m.DryNeeds("W", "second", n, false)
	// ours is not built: isolation would not help either
	if err != nil || d.OK || len(d.Conflicts) != 1 || d.Conflicts[0].Kind != resolve.ConflictMissing ||
		!strings.Contains(d.Conflicts[0].Text, "second requires WaypointMU's own Inspect, which is not built yet") || strings.Join(d.Offers, ",") != "cancel" {
		t.Fatalf("dry %+v %v", d, err)
	}
	if e, _ := r.m.Library().Entry("second"); len(e.Needs) != 0 && needsMode(e.Needs) != LuaMudlet {
		t.Fatal("the dry run changed the package's needs")
	}
	if after := readLock(t, r.m, "W"); after.Inputs != before.Inputs {
		t.Fatal("the dry run wrote the lock")
	}
	// a per-world override, dry
	if d, _ := r.m.DryNeeds("W", "second", json.RawMessage(`{"lua":{"Geyser":"wpmu"}}`), true); d.OK || d.Conflicts[0].Module != "Geyser" {
		t.Fatalf("world dry %+v", d)
	}

	// applied: it waits, the other runs
	if err := r.m.SetNeeds("second", n); err != nil {
		t.Fatal(err)
	}
	r.st.loaded = map[string]int{}
	r.m.Attach("W", r.st)
	if r.st.loaded["pack"] != 1 || r.st.loaded["second"] != 0 {
		t.Fatalf("loaded %v", r.st.loaded)
	}
	state, why := r.m.ActivationState("W", "second")
	if state != ActWaiting || !strings.Contains(why, "WaypointMU's own") || !strings.Contains(why, "not built yet") {
		t.Fatalf("state %s %q", state, why)
	}
	if l := readLock(t, r.m, "W"); l.WaitingFor("second") == "" || l.Inputs == before.Inputs {
		t.Fatalf("lock %+v", l)
	}
	if _, err := r.m.Enable("W", "second"); err == nil || !strings.Contains(err.Error(), "second waits") {
		t.Fatalf("enable: %v", err)
	}
	// back to Mudlet's: it runs again
	n, _ = ApplyNeeds(n, []string{"mudlet"})
	_ = r.m.SetNeeds("second", n)
	if msg, err := r.m.Enable("W", "second"); err != nil || r.st.loaded["second"] != 1 {
		t.Fatalf("enable: %q %v %v", msg, err, r.st.loaded)
	}
}

// Activating a package the world does not have yet, dry: it would join, and nothing changes.
func TestDryActivate(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, &choiceAsker{mudlet: true}, libs)
	r.install(t, "W", r.src)
	d, err := r.m.DryActivate("Other", "pack")
	if err != nil || !d.OK || len(d.Changes) != 0 || strings.Join(d.After.Main().Packages, ",") != "pack" {
		t.Fatalf("dry %+v %v", d, err)
	}
	if _, err := os.Stat(r.m.lockPath("Other")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote a lock")
	}
	if _, err := r.m.DryActivate("W", "nope"); err == nil {
		t.Fatal("unknown package")
	}
}

// Our module present and verified: it becomes the default; lua_force_mudlet puts Mudlet's back.
func TestRuntimeEnvOursAndForce(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, &choiceAsker{mudlet: true}, libs)
	r.install(t, "W", r.src)
	compat := filepath.Join(t.TempDir(), "mudlet-compat")
	if err := os.MkdirAll(filepath.Join(compat, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(compat, "lib", "Geyser.lua"), []byte("Geyser = {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	lf := pkg.LockFile{Schema: 1, Libs: map[string]pkg.LockEntry{
		CompatID:    {Version: "1.0.0", Dir: compat},
		MudletLuaID: {Version: "5.1.2", Dir: t.TempDir()},
	}}
	b, _ := json.Marshal(lf)
	if err := os.WriteFile(filepath.Join(r.m.o.DataDir, "libs.lock"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	env := r.m.RuntimeEnv("W")
	if env.Mudlet != "5.1.2" || !env.Ours["Geyser"].Present || env.Ours["Geyser"].Verified != "" || len(env.Ours) != 1 {
		t.Fatalf("env %+v", env)
	}
	// mode mudlet (chosen at install) insists on Mudlet's; the default (no choice) takes ours
	// when it is verified
	if s, _ := r.m.LuaRuntime("W"); s.Impl("Geyser") != resolve.Mudlet || s.Reasons["Geyser"] != "Mudlet's: pack requires it" {
		t.Fatalf("chosen: %v", s.Reasons["Geyser"])
	}
	_ = r.m.SetNeeds("pack", nil)
	if s, _ := r.m.LuaRuntime("W"); s.Impl("Geyser") != resolve.Mudlet || s.Reasons["Geyser"] != "Mudlet's: ours is partial at 5.1.2" {
		t.Fatalf("unverified: %v", s.Reasons["Geyser"])
	}
	VerifiedModules["Geyser"] = true
	defer delete(VerifiedModules, "Geyser")
	s, dir := r.m.LuaRuntime("W")
	if s.Modules["Geyser"] != "wpmu@1.0.0" || s.LuaGlobal || dir != compat {
		t.Fatalf("verified: %+v %q", s, dir)
	}
	r.m.o.ForceMudlet = func(string) string { return "Geyser" }
	if s, _ := r.m.LuaRuntime("W"); s.Impl("Geyser") != resolve.Mudlet || !s.LuaGlobal {
		t.Fatalf("forced: %+v", s)
	}
}

// A .wpk's manifest needs.lua and deps are the package's own needs; Lua packages take part, JS
// and TF ones do not.
func TestParticipantFromManifest(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, &choiceAsker{mudlet: true}, libs)
	r.install(t, "W", r.src)
	if err := r.m.lib.Update("pack", func(e *LibEntry) error {
		e.Versions[0].NeedsLua = map[string]string{"cairn.ui": "^1.0", "DB": "mudlet"}
		e.Versions[0].Deps = map[string]string{"zlib": "^1", "alib": "^1"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	e, _ := r.m.Library().Entry("pack")
	rec := Record{Name: "pack", Kind: KindWPK, Lang: "lua", LibKey: e.Versions[0].Key}
	p := r.m.Participant(rec)
	if p.Kind != resolve.KindWPK || p.Lua["DB"] != "mudlet" || p.Lua["cairn.ui"] != "^1.0" || strings.Join(p.Deps, ",") != "alib,zlib" || p.SoftDeps {
		t.Fatalf("participant %+v", p)
	}
	// the library entry's override, then the world's
	rec.Needs = json.RawMessage(`{"mode":"isolate","lua":{"DB":"any"}}`)
	if p := r.m.Participant(rec); !p.Isolated || p.Lua["DB"] != "any" || p.Source != NeedsWorldOverride {
		t.Fatalf("override %+v", p)
	}
	if luaParticipant(&Record{Kind: KindWPK, Lang: "js"}) || !luaParticipant(&rec) {
		t.Fatal("luaParticipant")
	}
}
