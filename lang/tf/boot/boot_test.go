// SPDX-License-Identifier: GPL-3.0-or-later

package boot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/ledger"
	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// tfHost is the interpreter's host: output goes to the test log.
type tfHost struct{ t *testing.T }

func (h tfHost) Echo(s string)            { h.t.Log("echo: " + s) }
func (h tfHost) Send(string, string) bool { return false }

// fakeHost records what boot asks of the client. Background work runs at once; questions wait
// in asks until answered (answerAll), as a person would.
type fakeHost struct {
	in      *gtfparser.Interp
	out     []string
	steps   []string
	present map[string]string // id -> dir
	asks    []func(bool)
	qs      []Question
	inst    []string
}

func (h *fakeHost) Echo(l string) { h.out = append(h.out, l) }
func (h *fakeHost) Ask(q Question, a func(bool)) {
	h.qs = append(h.qs, q)
	h.asks = append(h.asks, a)
}
func (h *fakeHost) Background(work func(context.Context), done func()) {
	work(context.Background())
	done()
}
func (h *fakeHost) Locate(id string) (string, string, bool) {
	d, ok := h.present[id]
	return d, "1.0.0", ok
}
func (h *fakeHost) Installed(f pkg.Found, boot bool) { h.inst = append(h.inst, f.ID) }
func (h *fakeHost) Step(name string) {
	h.steps = append(h.steps, name)
	h.in.SetVar("order", h.in.Var("order")+" "+name)
}
func (h *fakeHost) answer(yes bool) {
	as := h.asks
	h.asks = nil
	for _, a := range as {
		a(yes)
	}
}

type fakeSource struct {
	host    *fakeHost
	tflib   string
	newest  map[string]string
	offline bool
}

func (s *fakeSource) rel(n pkg.Need, v string) pkg.Missing {
	return pkg.Missing{Need: n, Release: pkg.Release{Version: v, Size: 4096, Licence: "GPL", URL: "https://example/" + n.ID}}
}
func (s *fakeSource) Resolve(_ context.Context, needs []pkg.Need) ([]pkg.Missing, error) {
	if s.offline {
		return nil, errors.New("offline")
	}
	var out []pkg.Missing
	for _, n := range needs {
		out = append(out, s.rel(n, "1.0.0"))
	}
	return out, nil
}
func (s *fakeSource) Install(_ context.Context, m pkg.Missing) (pkg.Found, error) {
	d := "/libs/" + m.Need.ID
	if m.Need.ID == "tf-lib" {
		d = s.tflib
	}
	s.host.present[m.Need.ID] = d
	return pkg.Found{ID: m.Need.ID, Version: m.Release.Version, Dir: d}, nil
}
func (s *fakeSource) Newest(_ context.Context, needs []pkg.Need) ([]pkg.Missing, error) {
	if s.offline {
		return nil, errors.New("offline")
	}
	var out []pkg.Missing
	for _, n := range needs {
		if v, ok := s.newest[n.ID]; ok {
			out = append(out, s.rel(n, v))
		}
	}
	return out, nil
}

var needs = []pkg.Need{{ID: "tf-lib", Range: "^1.0.0"}, {ID: LibID, Range: "^1.0.0"}, {ID: "mudlet-lua", Range: "^1.0.0"}}

type rig struct {
	t    *testing.T
	in   *gtfparser.Interp
	h    *fakeHost
	src  *fakeSource
	b    *Boot
	data string
	now  time.Time
}

func newRig(t *testing.T, data string, mode Mode, present ...string) *rig {
	t.Helper()
	tflib, _ := filepath.Abs("testdata/tf-lib")
	in := gtfparser.New(tfHost{t})
	in.Warn = func(s string) { t.Log("warn: " + s) }
	h := &fakeHost{in: in, present: map[string]string{}}
	for _, id := range present {
		h.present[id] = "/libs/" + id
		if id == "tf-lib" {
			h.present[id] = tflib
		}
	}
	src := &fakeSource{host: h, tflib: tflib, newest: map[string]string{}}
	r := &rig{t: t, in: in, h: h, src: src, data: data, now: time.Unix(1764756000, 0)}
	r.b = New(in, Config{Front: "tui", Needs: needs, Source: src, Ledger: ledger.Open(data), Interactive: true, Mode: mode, Host: h,
		Now: func() time.Time { return r.now }})
	in.Exec("/def -hWPMU_BOOT_DONE bootdone = /set order=%{order} HOOK")
	return r
}

func (r *rig) start() {
	d, _ := filepath.Abs("testdata/cairn-tf")
	r.b.Start(d)
}

func (r *rig) order() string { return strings.TrimSpace(r.in.Var("order")) }

func TestFullBootOrder(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{}, "tf-lib", LibID, "mudlet-lua")
	r.start()
	if got, want := r.order(), "tflib worlds startup activate restore done HOOK"; got != want {
		t.Fatalf("order %q, want %q (out %v)", got, want, r.h.out)
	}
	if r.in.FindMacro("wpmu_front_boot") == nil || len(r.h.qs) != 0 || !r.b.Finished() {
		t.Fatal("tui entry point not used, or a question was asked")
	}
	if r.in.FindMacro("lconnect") == nil || r.in.FindMacro("rconnect") == nil {
		t.Fatal("cairn-connect.tf not loaded: /lconnect and /rconnect missing")
	}
	if r.in.Var("wpmu_bootmode") != "normal" {
		t.Fatalf("wpmu_bootmode = %q", r.in.Var("wpmu_bootmode"))
	}
	for _, l := range r.h.out {
		if strings.Contains(l, "did not finish") {
			t.Fatalf("safety net ran: %v", r.h.out)
		}
	}
}

func TestMissingLibraryWaitsForAnswerThenInstalls(t *testing.T) {
	data := t.TempDir()
	r := newRig(t, data, Mode{}, LibID)
	r.start()
	if len(r.h.qs) != 1 || r.order() != "" {
		t.Fatalf("want one question and nothing run yet; qs %v order %q", r.h.qs, r.order())
	}
	if !strings.Contains(strings.Join(r.h.qs[0].Details, "\n"), "tf-lib 1.0.0") {
		t.Fatalf("details %v", r.h.qs[0].Details)
	}
	r.h.answer(true)
	if got, want := r.order(), "tflib worlds startup activate restore done HOOK"; got != want {
		t.Fatalf("order %q, want %q (out %v)", got, want, r.h.out)
	}
	if ledger.Open(data).Lib("tf-lib").Decision != ledger.Installed {
		t.Fatal("installed not recorded")
	}
}

func TestDeclinedIsRecordedAndNotAskedAgain(t *testing.T) {
	data := t.TempDir()
	r := newRig(t, data, Mode{}, LibID)
	r.start()
	r.h.answer(false)
	if got, want := r.order(), "worlds startup activate restore done HOOK"; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	if r.in.Var("wpstate_lib_tf_lib_decision") != "declined" {
		t.Fatalf("variable %q", r.in.Var("wpstate_lib_tf_lib_decision"))
	}
	r2 := newRig(t, data, Mode{}, LibID)
	r2.start()
	if len(r2.h.qs) != 0 || !r2.b.Finished() {
		t.Fatal("asked again after a no")
	}
}

func TestOfflineDoesNotBlock(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{}, LibID)
	r.src.offline = true
	r.start()
	if !r.b.Finished() || len(r.h.qs) != 0 {
		t.Fatalf("offline start should finish without asking: %v", r.h.out)
	}
}

func TestHeadlessNeverAsks(t *testing.T) {
	data := t.TempDir()
	r := newRig(t, data, Mode{}, LibID)
	r.b.cfg.Interactive = false
	r.start()
	if len(r.h.qs) != 0 || !r.b.Finished() {
		t.Fatal("headless asked")
	}
	if ledger.Open(data).Lib("tf-lib").Decision != "" {
		t.Fatal("headless recorded a decision")
	}
}

func TestNoCairnFixedOrder(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{}, "tf-lib")
	r.b.Start("")
	if got, want := r.order(), "tflib worlds startup activate restore done HOOK"; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	if len(r.h.out) != 0 {
		t.Fatalf("the fixed order must print nothing (compat): %v", r.h.out)
	}
	if r.b.Cairn() {
		t.Fatal("Cairn() with no entry point")
	}
}

func TestNoStdlibSkipsCairn(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{NoStdlib: true}, "tf-lib", LibID)
	r.start()
	if r.b.Cairn() || r.in.FindMacro("wpmu_boot") != nil {
		t.Fatal("--no-stdlib loaded cairn-tf")
	}
	if r.in.Var("wpmu_bootmode") != "no-stdlib" {
		t.Fatalf("bootmode %q", r.in.Var("wpmu_bootmode"))
	}
}

func TestBrokenEntryStillRunsStartup(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, EntryName("tui")), []byte("/set order=broken\n"), 0o644)
	r := newRig(t, t.TempDir(), Mode{}, "tf-lib", LibID)
	r.b.Start(d)
	if got, want := r.order(), "broken worlds startup activate restore done HOOK"; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	if !strings.Contains(strings.Join(r.h.out, "\n"), "did not finish start-up") {
		t.Fatalf("no note: %v", r.h.out)
	}
}

func TestSafeModeWorldsOnly(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{Safe: true}, "tf-lib", LibID)
	r.start()
	if got := r.order(); got != "worlds" {
		t.Fatalf("order %q", got)
	}
	if !strings.Contains(strings.Join(r.h.out, "\n"), "/lib status") {
		t.Fatalf("no repair hint: %v", r.h.out)
	}
	r.in.Exec("/set wpmu_bootmode=normal")
	r.in.PollVars()
	if r.in.Var("wpmu_bootmode") != "safe" {
		t.Fatal("wpmu_bootmode is not read-only")
	}
}

func TestStdlibPathMissingFallsBackToSafe(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{Stdlib: "/nonexistent/stdlib"}, "tf-lib", LibID)
	r.start()
	if !r.b.Mode().Safe || r.order() != "worlds" {
		t.Fatalf("mode %v order %q", r.b.Mode(), r.order())
	}
	if r.in.Var("wpmu_stdlib") != "/nonexistent/stdlib" {
		t.Fatalf("wpmu_stdlib %q", r.in.Var("wpmu_stdlib"))
	}
}

func TestStdlibFolder(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, EntryName("tui")), []byte("/set order=custom\n/wpmu_boot done\n"), 0o644)
	r := newRig(t, t.TempDir(), Mode{Stdlib: d}, "tf-lib", LibID)
	r.start()
	if got, want := r.order(), "custom worlds startup activate restore done HOOK"; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	if !strings.Contains(strings.Join(r.h.out, "\n"), "Booting the standard library from "+d) {
		t.Fatalf("no banner: %v", r.h.out)
	}
}

func TestNoExtSkipsActivation(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{NoExt: true}, "tf-lib", LibID, "mudlet-lua")
	r.start()
	if got, want := r.order(), "tflib worlds startup done HOOK"; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
}

func TestUpdateAskedAndSkipped(t *testing.T) {
	data := t.TempDir()
	r := newRig(t, data, Mode{}, "tf-lib", LibID, "mudlet-lua")
	r.src.newest["tf-lib"] = "1.1.0"
	r.start()
	if len(r.h.qs) != 1 || r.h.qs[0].Title != "Library updates" {
		t.Fatalf("questions %v", r.h.qs)
	}
	r.h.answer(false)
	if l := ledger.Open(data).Lib("tf-lib"); l.Skip != "1.1.0" || l.Latest != "1.1.0" || l.LastCheck == 0 {
		t.Fatalf("ledger %+v", l)
	}
	// the next start within a day: no network, the skipped version is not offered again
	r2 := newRig(t, data, Mode{}, "tf-lib", LibID, "mudlet-lua")
	r2.src.offline = true
	r2.start()
	if len(r2.h.qs) != 0 {
		t.Fatalf("asked again: %v", r2.h.qs)
	}
}

func TestAutoUpdateOnInstallsWithoutAsking(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{}, "tf-lib", LibID, "mudlet-lua")
	r.in.Exec("/lib autoupdate tf-lib on")
	r.src.newest["tf-lib"] = "1.1.0"
	r.start()
	if len(r.h.qs) != 0 || len(r.h.inst) != 1 {
		t.Fatalf("qs %v installed %v", r.h.qs, r.h.inst)
	}
}

func TestSessionOverrideWins(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{}, "tf-lib", LibID, "mudlet-lua")
	r.in.Exec("/lib autoupdate tf-lib on")
	r.in.Exec("/set wpstate_lib_tf_lib_autoupdate=off")
	if v := r.in.Exec("/test lib_autoupdate(\"tf-lib\")"); v.String() != "off" {
		t.Fatalf("lib_autoupdate = %q", v.String())
	}
	if ledger.Open(r.data).Lib("tf-lib").AutoUpdate != "on" {
		t.Fatal("a /set must not be written")
	}
}

func TestOtherProgramsWriteIsSeen(t *testing.T) {
	data := t.TempDir()
	r := newRig(t, data, Mode{}, "tf-lib", LibID, "mudlet-lua")
	time.Sleep(10 * time.Millisecond)
	ledger.Open(data).SetLib("mudlet-lua", func(l *ledger.Lib) { l.Decision = ledger.Declined })
	r.now = r.now.Add(2 * time.Second)
	r.b.Poll()
	if r.in.Var("wpstate_lib_mudlet_lua_decision") != "declined" {
		t.Fatal("the other program's write was not read")
	}
}

func TestMigration(t *testing.T) {
	data := t.TempDir()
	os.WriteFile(filepath.Join(data, "libs.declined"), []byte("2026\n"), 0o644)
	os.WriteFile(filepath.Join(data, "libs.upgrade-declined"), []byte("mudlet-lua ^1.0.0\n"), 0o644)
	os.WriteFile(filepath.Join(data, "update-state.json"), []byte(`{"lastCheck":1764756000000,"available":"0.0.4"}`), 0o644)
	in := gtfparser.New(tfHost{t})
	h := &fakeHost{in: in, present: map[string]string{}}
	New(in, Config{Front: "tui", Needs: needs, Source: &fakeSource{host: h}, Ledger: ledger.Open(data), Host: h,
		Legacy: Legacy{Declined: filepath.Join(data, "libs.declined"), UpgradeDeclined: filepath.Join(data, "libs.upgrade-declined"), UpdateState: filepath.Join(data, "update-state.json")}})
	l := ledger.Open(data)
	if l.Lib("tf-lib").Decision != ledger.Declined || l.Lib("mudlet-lua").DeclinedRange != "^1.0.0" {
		t.Fatalf("libs %+v %+v", l.Lib("tf-lib"), l.Lib("mudlet-lua"))
	}
	if l.Int(ledger.TUI, "update", "lastCheck") != 1764756000 || in.Var("wpstate_update_available") != "0.0.4" {
		t.Fatalf("update state %v", l.Section(ledger.TUI))
	}
}

func TestWpaskCallsBack(t *testing.T) {
	r := newRig(t, t.TempDir(), Mode{}, "tf-lib", LibID, "mudlet-lua")
	r.start()
	r.in.Exec("/def -i got = /set answer=%1")
	r.in.Exec("/wpask -cgot -dy -tA_title Proceed?")
	if len(r.h.qs) != 1 || r.h.qs[0].Title != "A title" || !r.h.qs[0].Default {
		t.Fatalf("qs %v", r.h.qs)
	}
	r.h.answer(true)
	if r.in.Var("answer") != "y" {
		t.Fatalf("answer %q", r.in.Var("answer"))
	}
}
