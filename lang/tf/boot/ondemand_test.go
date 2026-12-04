// SPDX-License-Identifier: GPL-3.0-or-later

package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/ledger"
	"github.com/itsnotyoutoday/waypointmu/pkg"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// clientNeeds are a client's needs as wpmu and the Client declare them: only tf-lib and cairn-tf
// are start needs.
var clientNeeds = []pkg.Need{
	{ID: "tf-lib", Range: "^1.0.0"},
	{ID: LibID, Range: "^1.0.0"},
	{ID: "cmcp-0.2", Range: "^1.0.0", OnDemand: true},
	{ID: "wpmu-ui", Range: "^1.0.0", OnDemand: true},
	{ID: "mudlet-lua", Range: "^1.0.0", OnDemand: true},
}

func newDemandRig(t *testing.T, data string, present ...string) *rig {
	r := newRig(t, data, Mode{}, present...)
	r.b.cfg.Needs = clientNeeds
	return r
}

func (r *rig) said(s string) bool { return strings.Contains(strings.Join(r.h.out, "\n"), s) }

// First start with nothing installed but cairn-tf: the start-up asks about tf-lib alone.
func TestStartOffersOnlyStartNeeds(t *testing.T) {
	r := newDemandRig(t, t.TempDir(), LibID)
	r.start()
	if len(r.h.qs) != 1 {
		t.Fatalf("questions %v", r.h.qs)
	}
	d := strings.Join(r.h.qs[0].Details, "\n")
	if !strings.Contains(d, "tf-lib 1.0.0") || strings.Contains(d, "mudlet-lua") || strings.Contains(d, "cmcp-0.2") || strings.Contains(d, "wpmu-ui") {
		t.Fatalf("start offered more than tf-lib: %s", d)
	}
	if got := r.in.Exec("/test lib_missing()").String(); got != "tf-lib" {
		t.Fatalf("lib_missing() = %q", got)
	}
	r.h.answer(true)
	if !r.b.Finished() {
		t.Fatal("start-up did not finish")
	}
	for _, id := range []string{"cmcp-0.2", "wpmu-ui", "mudlet-lua"} {
		if ledger.Open(r.data).Lib(id).Decision != "" {
			t.Fatalf("%s got a decision at start", id)
		}
	}
}

// With the start needs installed, nothing at all is asked, however many on-demand libraries are missing.
func TestStartWithOnlyOnDemandMissingAsksNothing(t *testing.T) {
	r := newDemandRig(t, t.TempDir(), "tf-lib", LibID)
	r.start()
	if len(r.h.qs) != 0 || !r.b.Finished() {
		t.Fatalf("asked at start: %v", r.h.qs)
	}
	r.in.Exec("/lib list")
	if !r.said("offered when first needed") {
		t.Fatalf("/lib list does not say mudlet-lua is on demand: %v", r.h.out)
	}
}

func TestOfferAsksThenInstalls(t *testing.T) {
	r := newDemandRig(t, t.TempDir(), "tf-lib", LibID)
	r.start()
	var got []string
	r.b.Offer("cmcp-0.2", "Valhalla offers CMCP 0.2 screens.", func(s string) { got = append(got, s) })
	r.b.Offer("cmcp-0.2", "Valhalla offers CMCP 0.2 screens.", func(s string) { got = append(got, s) })
	if len(r.h.qs) != 1 || !strings.HasPrefix(r.h.qs[0].Text, "Valhalla offers CMCP 0.2 screens. Download cmcp-0.2 now?") || !r.h.qs[0].Default {
		t.Fatalf("questions %+v", r.h.qs)
	}
	if !strings.Contains(strings.Join(r.h.qs[0].Details, "\n"), "cmcp-0.2 1.0.0  4 KiB  licence: GPL") {
		t.Fatalf("details %v", r.h.qs[0].Details)
	}
	r.h.answer(true)
	if strings.Join(got, " ") != "installed installed" {
		t.Fatalf("results %v", got)
	}
	if len(r.h.inst) != 1 || r.h.inst[0] != "cmcp-0.2" || ledger.Open(r.data).Lib("cmcp-0.2").Decision != ledger.Installed {
		t.Fatalf("installed %v", r.h.inst)
	}
	var again string
	r.b.Offer("cmcp-0.2", "x", func(s string) { again = s })
	if again != OfferOK || len(r.h.qs) != 1 {
		t.Fatalf("second offer %q, questions %d", again, len(r.h.qs))
	}
}

func TestOfferDeclinedIsRemembered(t *testing.T) {
	data := t.TempDir()
	r := newDemandRig(t, data, "tf-lib", LibID)
	r.start()
	var got string
	r.b.Offer("wpmu-ui", "JavaScript's wpmu.ui needs the wpmu-ui library.", func(s string) { got = s })
	r.h.answer(false)
	if got != OfferDeclined || ledger.Open(data).Lib("wpmu-ui").Decision != ledger.Declined {
		t.Fatalf("result %q", got)
	}
	r2 := newDemandRig(t, data, "tf-lib", LibID)
	r2.start()
	r2.b.Offer("wpmu-ui", "x", func(s string) { got = s })
	if got != OfferDeclined || len(r2.h.qs) != 0 || !r2.said("/lib install wpmu-ui") {
		t.Fatalf("asked again after a no: %q %v %v", got, r2.h.qs, r2.h.out)
	}
}

// A headless run asks nothing and downloads nothing on demand; it names the library once.
func TestOfferHeadlessDefers(t *testing.T) {
	data := t.TempDir()
	r := newDemandRig(t, data, "tf-lib", LibID)
	r.b.cfg.Interactive = false
	r.start()
	var got []string
	for i := 0; i < 2; i++ {
		r.b.Offer("mudlet-lua", "The package GUIFlex chose Mudlet's Lua library.", func(s string) { got = append(got, s) })
	}
	if len(r.h.qs) != 0 || strings.Join(got, " ") != "deferred deferred" || len(r.h.inst) != 0 {
		t.Fatalf("headless: qs %v results %v installed %v", r.h.qs, got, r.h.inst)
	}
	n := 0
	for _, l := range r.h.out {
		if strings.Contains(l, "mudlet-lua is not installed, and nothing can be asked here") {
			n++
		}
	}
	if n != 1 || ledger.Open(data).Lib("mudlet-lua").Decision != "" {
		t.Fatalf("want one notice and no decision: %v", r.h.out)
	}
}

func TestOfferOfflineAsksAgainLater(t *testing.T) {
	r := newDemandRig(t, t.TempDir(), "tf-lib", LibID)
	r.start()
	r.src.offline = true
	var got string
	r.b.Offer("cmcp-0.2", "x", func(s string) { got = s })
	if got != OfferOffline || len(r.h.qs) != 0 {
		t.Fatalf("offline: %q", got)
	}
	r.src.offline = false
	r.b.Offer("cmcp-0.2", "x", func(s string) { got = s })
	if len(r.h.qs) != 1 {
		t.Fatal("not asked once back online")
	}
}

func TestOfferUnknownLibrary(t *testing.T) {
	r := newDemandRig(t, t.TempDir(), "tf-lib", LibID)
	var got string
	r.b.Offer("nope", "x", func(s string) { got = s })
	if got != OfferUnknown {
		t.Fatal(got)
	}
}

// The old first-run "not now" (libs.declined) was about start-up: on-demand libraries stay
// offerable.
func TestMigrationLeavesOnDemandUndecided(t *testing.T) {
	data := t.TempDir()
	os.WriteFile(filepath.Join(data, "libs.declined"), []byte("2026\n"), 0o644)
	in := gtfparser.New(tfHost{t})
	h := &fakeHost{in: in, present: map[string]string{}}
	New(in, Config{Front: "tui", Needs: clientNeeds, Source: &fakeSource{host: h}, Ledger: ledger.Open(data), Host: h,
		Legacy: Legacy{Declined: filepath.Join(data, "libs.declined")}})
	l := ledger.Open(data)
	if l.Lib("tf-lib").Decision != ledger.Declined || l.Lib("cmcp-0.2").Decision != "" || l.Lib("mudlet-lua").Decision != "" {
		t.Fatalf("libs %+v %+v %+v", l.Lib("tf-lib"), l.Lib("cmcp-0.2"), l.Lib("mudlet-lua"))
	}
}

func TestStartNeeds(t *testing.T) {
	var ids []string
	for _, n := range pkg.StartNeeds(clientNeeds) {
		ids = append(ids, n.ID)
	}
	if strings.Join(ids, " ") != "tf-lib cairn-tf" {
		t.Fatal(ids)
	}
}

// The boot is the library store pkg/mpkg asks (Options.Libraries).
var _ mpkg.Libraries = (*Boot)(nil)
