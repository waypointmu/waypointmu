// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// recAsk answers every question with yes (or no) and keeps them.
type recAsk struct {
	yes bool
	got []Consent
}

func (r *recAsk) Confirm(c Consent, f func(bool)) {
	r.got = append(r.got, c)
	f(r.yes)
}

func (r *recAsk) last() Consent {
	if len(r.got) == 0 {
		return Consent{}
	}
	return r.got[len(r.got)-1]
}

type cmdRig struct {
	m       *Manager
	c       *Commands
	ft      *fakeTarget
	ask     *recAsk
	out     *[]string
	libChgs int
	types   map[string]string
}

func newCmdRig(t *testing.T, worlds ...string) *cmdRig {
	r := &cmdRig{ft: &fakeTarget{loaded: map[string]int{}}, ask: &recAsk{yes: true}, out: &[]string{}, types: map[string]string{}}
	r.m = NewManager(Options{DataDir: t.TempDir(), Target: func(string) Target { return r.ft }, Asker: r.ask,
		Output:         func(w, s string) { *r.out = append(*r.out, s) },
		Worlds:         func() []string { return worlds },
		LibraryChanged: func() { r.libChgs++ },
		GameType:       func(w string) string { return r.types[w] }})
	r.c = r.m.Commands()
	return r
}

// run runs /package in world and returns what it printed.
func (r *cmdRig) run(world, args string) string {
	*r.out = nil
	r.c.Package(world, args)
	return strings.Join(*r.out, "\n")
}

func TestParsePackageArgs(t *testing.T) {
	for _, c := range []struct {
		in   string
		want pkgArgs
		err  string
	}{
		{in: "", want: pkgArgs{}},
		{in: "list -l", want: pkgArgs{sub: "list", lib: true}},
		{in: "-w Achaea -e generic-map", want: pkgArgs{world: "Achaea", enable: "generic-map"}},
		{in: "-g -d notes", want: pkgArgs{global: true, disabl: "notes"}},
		{in: "-g -x Dune notes", want: pkgArgs{global: true, excl: "Dune", pos: []string{"notes"}}},
		{in: "install ~/My Packs/a.mpackage -n", want: pkgArgs{sub: "install", noAct: true, pos: []string{"~/My", "Packs/a.mpackage"}}},
		{in: `info "My Gui" -w Nexus`, want: pkgArgs{sub: "info", world: "Nexus", pos: []string{"My Gui"}}},
		{in: "order foo before bar", want: pkgArgs{sub: "order", pos: []string{"foo", "before", "bar"}}},
		{in: "uninstall foo -k everywhere", want: pkgArgs{sub: "uninstall", keep: true, pos: []string{"foo", "everywhere"}}},
		{in: "ENABLE foo", want: pkgArgs{sub: "enable", pos: []string{"foo"}}},
		{in: "rm foo", want: pkgArgs{sub: "uninstall", pos: []string{"foo"}}},
		{in: "autoadd map cobramush,pennmush", want: pkgArgs{sub: "autoadd", pos: []string{"map", "cobramush,pennmush"}}},
		{in: "order foo -1", want: pkgArgs{sub: "order", pos: []string{"foo", "-1"}}},
		{in: "-a -e foo", err: "auto-add rule"},
		{in: "-e a -d b", err: "not both"},
		{in: "-g -x A -i B p", err: "not both"},
		{in: "-w", err: "-w needs a value"},
		{in: "-z", err: "unknown option"},
		{in: "frobnicate x", err: "unknown subcommand"},
		{in: "-r den -e foo", err: "managed on the relay itself"},
	} {
		got, err := parsePackageArgs(c.in)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: err %v, want %q", c.in, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", c.in, got, c.want)
		}
	}
	if got := tokens(`a "b c" '' d`); !reflect.DeepEqual(got, []string{"a", "b c", "", "d"}) {
		t.Errorf("tokens: %q", got)
	}
}

func TestPackageActivateDeactivateInWorlds(t *testing.T) {
	r := newCmdRig(t, "W", "V")
	install(t, r.m, "W", writePack(t, "pack", "1.0"))
	// -w names another world; a Mudlet package is asked about before it is added there
	n := len(r.ask.got)
	out := r.run("W", "-w v -e pack")
	if !strings.Contains(out, "active in V") || len(r.ask.got) != n+1 || r.ask.last().Warn == "" || !strings.Contains(r.ask.last().Title, "V") {
		t.Fatalf("activate: %s %+v", out, r.ask.last())
	}
	if rec, ok := r.m.Get("V", "pack"); !ok || !rec.Enabled {
		t.Fatalf("V: %+v", rec)
	}
	if out := r.run("V", "-d pack"); !strings.Contains(out, "disabled") {
		t.Fatalf("deactivate: %s", out)
	}
	if st, _ := r.m.ActivationState("V", "pack"); st != ActInactive {
		t.Errorf("state %s", st)
	}
	// the older spelling runs it again
	if out := r.run("V", "enable pack"); !strings.Contains(out, "enabled") {
		t.Fatalf("enable: %s", out)
	}
	// declined: nothing added
	r.ask.yes = false
	r.m.Uninstall("V", "pack", func(string, error) {})
	if out := r.run("V", "-e pack"); !strings.Contains(out, "declined") {
		t.Fatalf("declined: %s", out)
	}
	if _, ok := r.m.Get("V", "pack"); ok {
		t.Error("added although declined")
	}
	r.ask.yes = true
	// unknown worlds and packages, and no world at all
	if out := r.run("W", "-w Nope -e pack"); !strings.Contains(out, `no world "Nope"`) {
		t.Errorf("unknown world: %s", out)
	}
	if out := r.run("W", "-e nothing"); !strings.Contains(out, "no package") {
		t.Errorf("unknown package: %s", out)
	}
	if out := r.run("", "-e pack"); !strings.Contains(out, "which world") {
		t.Errorf("no world: %s", out)
	}
}

func TestPackageAdoptionNotice(t *testing.T) {
	r := newCmdRig(t, "Nexus", "Achaea")
	v, err := r.m.Library().Add(NewCopy{ID: "nexus-ui", Kind: KindMudlet, Trust: TrustGame,
		Version: LibVersion{Version: "2", SHA256: "abc", OriginWorlds: []string{"nexus"}, Installed: time.Now()},
		Fill: func(dir string) error {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, "config.lua"), []byte("mpackage='nexus-ui'"), 0o644); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "ui.xml"), []byte(sampleXML), 0o644)
		}})
	if err != nil || v.Key == "" {
		t.Fatal(err)
	}
	out := r.run("Achaea", "-e nexus-ui")
	if !strings.Contains(r.ask.last().Warn, "delivered by the game of world nexus") || !strings.Contains(out, "active in Achaea") {
		t.Fatalf("adoption: %s / %+v", out, r.ask.last())
	}
	if rec, _ := r.m.Get("Achaea", "nexus-ui"); rec.Trust != TrustUser || len(rec.AdoptedFrom) != 1 {
		t.Errorf("adopted: %+v", rec)
	}
	if out := r.run("Achaea", "list"); !strings.Contains(out, "delivered by the game of nexus") {
		t.Errorf("list: %s", out)
	}
	// a game package cannot go client-wide or carry a rule
	if out := r.run("Achaea", "-g -e nexus-ui"); !strings.Contains(out, "game") {
		t.Errorf("global game package: %s", out)
	}
	if out := r.run("Achaea", "autoadd nexus-ui all"); !strings.Contains(out, "game") {
		t.Errorf("rule on a game package: %s", out)
	}
}

func TestPackageUninstallHereOrEverywhere(t *testing.T) {
	r := newCmdRig(t, "W", "V")
	src := writePack(t, "pack", "1")
	install(t, r.m, "W", src)
	install(t, r.m, "V", src)
	out := r.run("W", "uninstall pack")
	if !strings.Contains(out, "also active in V") || !strings.Contains(out, "/package here") {
		t.Fatalf("question: %s", out)
	}
	if _, ok := r.m.Get("W", "pack"); !ok {
		t.Fatal("removed before the answer")
	}
	if out := r.run("W", "no"); !strings.Contains(out, "Nothing was uninstalled") {
		t.Errorf("no: %s", out)
	}
	r.run("W", "uninstall pack")
	r.run("W", "here")
	if _, ok := r.m.Get("W", "pack"); ok {
		t.Error("still in W")
	}
	if _, ok := r.m.Get("V", "pack"); !ok {
		t.Error("removed from V too")
	}
	// the last world: no question
	if out := r.run("V", "uninstall pack"); strings.Contains(out, "also active") || !strings.Contains(out, "Uninstalled") {
		t.Errorf("last world: %s", out)
	}
	if _, ok := r.m.Library().Entry("pack"); ok {
		t.Error("library entry left")
	}
	// everywhere, keeping each world's data
	install(t, r.m, "W", src)
	install(t, r.m, "V", src)
	_ = os.WriteFile(filepath.Join(r.m.DataDir("V", "pack"), "mine.txt"), []byte("x"), 0o644)
	r.run("W", "uninstall pack -k")
	out = r.run("W", "everywhere")
	if !strings.Contains(out, "everywhere") || !strings.Contains(out, "data was kept") {
		t.Fatalf("everywhere: %s", out)
	}
	if len(r.m.List("W"))+len(r.m.List("V")) != 0 {
		t.Error("left in a world")
	}
	if _, err := os.Stat(filepath.Join(r.m.DataDir("V", "pack"), "mine.txt")); err != nil {
		t.Errorf("data not kept: %v", err)
	}
	// typed in a world that does not run it while another does: refused, with the way to do it
	install(t, r.m, "V", src)
	if out := r.run("W", "uninstall pack"); !strings.Contains(out, "uninstall pack everywhere") {
		t.Errorf("not here: %s", out)
	}
	if out := r.run("W", "uninstall pack everywhere"); !strings.Contains(out, "everywhere") || len(r.m.List("V")) != 0 {
		t.Errorf("explicit everywhere: %s", out)
	}
}

func TestPackageClientWide(t *testing.T) {
	r := newCmdRig(t, "W", "Dune")
	install(t, r.m, "W", writePack(t, "theme", "1"))
	r.ask.yes = false
	if out := r.run("W", "-g -e theme"); !strings.Contains(out, "declined") {
		t.Fatalf("declined: %s", out)
	}
	if !strings.Contains(r.ask.last().Title, "CLIENT-WIDE") || r.ask.last().Warn != ClientWideWarning {
		t.Errorf("prompt: %+v", r.ask.last())
	}
	r.ask.yes = true
	before := r.libChgs
	if out := r.run("W", "-g -e theme"); !strings.Contains(out, "active client-wide") {
		t.Fatalf("global: %s", out)
	}
	if r.libChgs == before {
		t.Error("LibraryChanged not called")
	}
	// approved once: not asked again
	n := len(r.ask.got)
	r.run("", "-g -d theme")
	r.run("", "-g -e theme")
	if len(r.ask.got) != n {
		t.Error("asked again")
	}
	if out := r.run("W", "-g -x dune theme"); !strings.Contains(out, "Dune is excluded from") {
		t.Fatalf("exclude: %s", out)
	}
	if st, _ := r.m.ActivationState("Dune", "theme"); st != ActExcluded {
		t.Errorf("Dune: %s", st)
	}
	if out := r.run("W", "list -g"); !strings.Contains(out, "theme") || !strings.Contains(out, "not dune") {
		t.Errorf("list -g: %s", out)
	}
	if out := r.run("W", "-g -i Dune theme"); !strings.Contains(out, "included again") {
		t.Errorf("include: %s", out)
	}
	// a scope change is a re-activation (25 2.1): to world, the client-wide activation goes
	// (with its exclusions) and -w adds it to a world
	if out := r.run("W", "scope theme world -w Dune"); !strings.Contains(out, "runs in worlds now (no longer client-wide)") || !strings.Contains(out, "active in Dune") {
		t.Errorf("narrowed while active: %s", out)
	}
	if _, ok := r.m.Activations().Get("", "theme"); ok {
		t.Error("client-wide activation kept")
	}
	if e, _ := r.m.Library().Entry("theme"); e.Scope != ScopeWorld || !e.GlobalApproved.IsZero() {
		t.Errorf("entry %+v", e)
	}
	if st, _ := r.m.ActivationState("Dune", "theme"); st == ActExcluded {
		t.Error("Dune still excluded")
	}
	if out := r.run("W", "scope theme world"); !strings.Contains(out, "runs in worlds now") {
		t.Errorf("scope world: %s", out)
	}
	// to global: asked again (narrowing dropped the approval), then it leaves its worlds
	n = len(r.ask.got)
	if out := r.run("W", "scope theme global"); !strings.Contains(out, "runs client-wide now") || !strings.Contains(out, "stopped in Dune, W") {
		t.Errorf("scope global: %s", out)
	}
	if len(r.ask.got) != n+1 {
		t.Error("not asked")
	}
	for _, w := range []string{"W", "Dune"} {
		if rec, ok := r.m.Get(w, "theme"); !ok || rec.Enabled {
			t.Errorf("%s: %+v %v", w, rec, ok)
		}
	}
	if a, ok := r.m.Activations().Get("", "theme"); !ok || a.State != StateActive {
		t.Errorf("global %+v %v", a, ok)
	}
	if out := r.run("W", "scope theme global"); !strings.Contains(out, "already runs client-wide") {
		t.Errorf("again: %s", out)
	}
	if out := r.run("W", "scope theme"); !strings.Contains(out, "global scope") {
		t.Errorf("scope: %s", out)
	}
	if out := r.run("W", "-g -e nothing"); !strings.Contains(out, "no package") {
		t.Errorf("unknown: %s", out)
	}
}

// extHost is a client's extensions.
type extHost struct{ switched []string }

func (e *extHost) Extensions(string) []ExtInfo          { return []ExtInfo{{ID: "cmcp-0.2", Global: true}} }
func (e *extHost) ReloadExtension(string, string) error { return nil }
func (e *extHost) ExtensionSwitched(w, id string, on bool) {
	e.switched = append(e.switched, w+"/"+id+map[bool]string{true: "+", false: "-"}[on])
}

func TestPackageClientExtensions(t *testing.T) {
	r := newCmdRig(t, "W", "Dune")
	h := &extHost{}
	r.m.o.Extensions = h
	if out := r.run("W", "-g -d cmcp-0.2"); !strings.Contains(out, "off client-wide") {
		t.Fatalf("off: %s", out)
	}
	if LoadExtSwitches(r.m.o.DataDir).GlobalOn("cmcp-0.2") {
		t.Error("still on")
	}
	r.run("W", "-g -e cmcp-0.2")
	r.run("W", "-g -x Dune cmcp-0.2")
	s := LoadExtSwitches(r.m.o.DataDir)
	if !s.GlobalOn("cmcp-0.2") || s.Enabled("Dune", "cmcp-0.2") || !s.Enabled("W", "cmcp-0.2") {
		t.Errorf("switches: %+v", s)
	}
	if strings.Join(h.switched, ",") != "/cmcp-0.2-,/cmcp-0.2+,Dune/cmcp-0.2-" {
		t.Errorf("switched: %v", h.switched)
	}
}

func TestPackageAutoAdd(t *testing.T) {
	r := newCmdRig(t, "W", "Penn", "Rot")
	r.types["Penn"], r.types["Rot"] = "pennmush", "rom"
	install(t, r.m, "W", writePack(t, "mapper", "1"))
	if out := r.run("W", "autoadd mapper"); !strings.Contains(out, "rule: off") {
		t.Errorf("show: %s", out)
	}
	if out := r.run("W", "autoadd mapper bogus"); !strings.Contains(out, "not a game type") {
		t.Errorf("bogus: %s", out)
	}
	out := r.run("W", "autoadd mapper mush")
	if !strings.Contains(r.ask.last().Lines[0], "Penn") || strings.Contains(r.ask.last().Lines[0], "Rot") {
		t.Fatalf("prompt: %+v", r.ask.last())
	}
	if !strings.Contains(out, "Added to Penn") {
		t.Fatalf("rule: %s", out)
	}
	if _, ok := r.m.Get("Penn", "mapper"); !ok {
		t.Error("not added to Penn")
	}
	if _, ok := r.m.Get("Rot", "mapper"); ok {
		t.Error("added to Rot")
	}
	// excluding a world: the rule leaves it alone
	if out := r.run("W", "autoadd mapper -x Rot"); !strings.Contains(out, "excluded from") {
		t.Errorf("exclude: %s", out)
	}
	r.run("W", "autoadd mapper all")
	if _, ok := r.m.Get("Rot", "mapper"); ok {
		t.Error("added to an excluded world")
	}
	if out := r.run("W", "autoadd mapper -i Rot"); !strings.Contains(out, "Added there now") {
		t.Errorf("include: %s", out)
	}
	if out := r.run("W", "-l"); !strings.Contains(out, "rule: all worlds") {
		t.Errorf("library: %s", out)
	}
	if out := r.run("W", "autoadd mapper off"); !strings.Contains(out, "rule: off") {
		t.Errorf("off: %s", out)
	}
}

func TestPackageOrderNeedsPinSuspend(t *testing.T) {
	r := newCmdRig(t, "W", "V")
	for _, n := range []string{"a", "b", "c"} {
		install(t, r.m, "W", writePack(t, n, "1"))
	}
	names := func() string {
		var s []string
		for _, x := range r.m.List("W") {
			s = append(s, x.Name)
		}
		return strings.Join(s, ",")
	}
	for _, c := range []struct{ args, want string }{
		{"order c first", "c,a,b"},
		{"order c last", "a,b,c"},
		{"order a after b", "b,a,c"},
		{"order c before b", "c,b,a"},
		{"order c 2", "b,c,a"},
	} {
		if out := r.run("W", c.args); names() != c.want || !strings.Contains(out, "Order in W") {
			t.Errorf("%s: %s (%s)", c.args, names(), out)
		}
	}
	if out := r.run("W", "order c 0"); !strings.Contains(out, "a position is") {
		t.Errorf("bad position: %s", out)
	}
	if out := r.run("W", "order c after zz"); !strings.Contains(out, "no package") {
		t.Errorf("bad other: %s", out)
	}

	// needs: every world, one world, reset
	if out := r.run("W", "needs a Geyser=mudlet DB=any"); !strings.Contains(out, "DB=any Geyser=mudlet") {
		t.Fatalf("needs: %s", out)
	}
	e, _ := r.m.Library().Entry("a")
	if n, _ := ParseNeeds(e.Needs); n.Lua["Geyser"] != "mudlet" {
		t.Errorf("stored: %s", e.Needs)
	}
	r.run("W", "needs a -w W isolate")
	if rec, _ := r.m.Get("W", "a"); !strings.Contains(string(rec.Needs), "isolate") {
		t.Errorf("world needs: %s", rec.Needs)
	}
	if out := r.run("W", "needs a"); !strings.Contains(out, "Geyser=mudlet") || !strings.Contains(out, "in W: isolate") {
		t.Errorf("show: %s", out)
	}
	if out := r.run("W", "needs a Geyser=nonsense"); !strings.Contains(out, "implementation") {
		t.Errorf("bad impl: %s", out)
	}
	r.run("W", "needs a reset")
	if e, _ := r.m.Library().Entry("a"); len(e.Needs) != 0 {
		t.Errorf("reset: %s", e.Needs)
	}

	// pin: update leaves it alone
	if out := r.run("W", "pin a"); !strings.Contains(out, "pinned to 1") {
		t.Fatalf("pin: %s", out)
	}
	if out := r.run("W", "update a"); !strings.Contains(out, "pinned") {
		t.Errorf("update pinned: %s", out)
	}
	if out := r.run("W", "pin a 9"); !strings.Contains(out, "no version 9") {
		t.Errorf("pin unknown: %s", out)
	}
	if out := r.run("W", "pin a off"); !strings.Contains(out, "no longer pinned") {
		t.Errorf("unpin: %s", out)
	}

	// suspend and resume
	if out := r.run("W", "suspend b"); !strings.Contains(out, "suspended everywhere") || r.ft.loaded["b"] != 0 {
		t.Errorf("suspend: %s %v", out, r.ft.loaded)
	}
	if out := r.run("W", "resume b"); !strings.Contains(out, "resumed") {
		t.Errorf("resume: %s", out)
	}

	// grants and settings
	r.run("W", "grant a fs:read:/profile/x")
	if out := r.run("W", "grants"); !strings.Contains(out, "a in W: fs:read:/profile/x") {
		t.Errorf("grants: %s", out)
	}
	if out := r.run("W", "grants b"); !strings.Contains(out, "no grants") {
		t.Errorf("grants b: %s", out)
	}
	if out := r.run("W", "settings a"); !strings.Contains(out, "keeps its settings itself") {
		t.Errorf("settings: %s", out)
	}
	if out := r.run("W", "info a"); !strings.Contains(out, "scope:") || !strings.Contains(out, "in W:") || !strings.Contains(out, "grants:") {
		t.Errorf("info: %s", out)
	}
}

func TestPackageInstallLibraryOnlyAndRollback(t *testing.T) {
	r := newCmdRig(t, "W", "V")
	src1 := writePack(t, "pack", "1.0")
	if out := r.run("W", "install "+src1+" -n"); !strings.Contains(out, "into your package library") {
		t.Fatalf("-n: %s", out)
	}
	if _, ok := r.m.Get("W", "pack"); ok {
		t.Error("-n activated it")
	}
	if e, ok := r.m.Library().Entry("pack"); !ok || r.m.LibraryState(e.ID) != LibInstalled {
		t.Fatalf("library: %+v", e)
	}
	if out := r.run("", "list"); !strings.Contains(out, "pack") || !strings.Contains(out, "installed") {
		t.Errorf("no world lists the library: %s", out)
	}
	// both worlds run 1.0, then V moves to 2.0: rollback brings V back and pins it
	r.run("W", "-e pack")
	r.run("V", "-e pack")
	src2 := writePack(t, "pack", "2.0")
	var gotErr error
	r.m.Install(Request{World: "V", Arg: src2, Origin: "update"}, func(_ string, err error) { gotErr = err })
	if rec, _ := r.m.Get("V", "pack"); gotErr != nil || rec.Version != "2.0" {
		t.Fatalf("upgrade: %v %+v", gotErr, rec)
	}
	out := r.run("V", "rollback pack")
	if rec, _ := r.m.Get("V", "pack"); rec.Version != "1.0" || !strings.Contains(out, "pinned") {
		t.Fatalf("rollback: %s %+v", out, rec)
	}
	if e, _ := r.m.Library().Entry("pack"); e.Pinned != "1.0" {
		t.Errorf("pin: %q", e.Pinned)
	}
	if out := r.run("V", "rollback pack"); !strings.Contains(out, "no earlier version") {
		t.Errorf("nothing earlier: %s", out)
	}
}

func TestApplyNeeds(t *testing.T) {
	n, err := ApplyNeeds(nil, []string{"mudlet", "Geyser=wpmu@>=1.0", "DB=mudlet|wpmu"})
	if err != nil {
		t.Fatal(err)
	}
	o, _ := ParseNeeds(n)
	if o.Mode != "mudlet" || o.Lua["Geyser"] != "wpmu@>=1.0" || o.Lua["DB"] != "mudlet|wpmu" {
		t.Errorf("%s", n)
	}
	n, _ = ApplyNeeds(n, []string{"Geyser=reset"})
	if o, _ := ParseNeeds(n); o.Lua["Geyser"] != "" {
		t.Errorf("module reset: %s", n)
	}
	if n, _ := ApplyNeeds(n, []string{"reset"}); n != nil {
		t.Errorf("reset: %s", n)
	}
	for _, bad := range []string{"x", "=wpmu", "a=lua", "a=wpmu@1 2"} {
		if _, err := ApplyNeeds(nil, []string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
