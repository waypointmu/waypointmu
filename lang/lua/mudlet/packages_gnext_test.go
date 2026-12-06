// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// gnxSender is the session end of the GNext client in these tests: it takes what the client sends.
type gnxSender struct{}

func (gnxSender) SendGMCP(string, []byte) error { return nil }

// An installed Lua package subscribes to exactly the packages its manifest's <subscribe> list names,
// through the load the Manager makes for a world that runs no Mudlet layer (mpkg.Target.LoadWPK,
// which TargetFor gives the runtime), where start(gnext) runs in the record's world. The record carries the list as the install copied it from the
// manifest. A package whose manifest declares nothing is refused.
func TestInstalledPackageSubscribesThroughLoadPath(t *testing.T) {
	clk := core.NewFakeClock(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: gnxSender{}})
	gc := gnext.New(gm, gnext.Options{Clock: clk})
	if err := gc.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	if _, err := gm.Feed("w", []byte(`GNext.Core.Welcome {"edition":1,"features":{"GNext.Core":1,"GNext.Cmd":1,"GNext.Subscribe":1},"limits":{"max_body":16384,"max_subs":3}}`)); err != nil {
		t.Fatal(err)
	}
	h := newFakeHost()
	rt := lua.New(h, lua.Options{Clock: h.clock, GNext: &lua.GNextBinding{Client: gc}})
	t.Cleanup(rt.Close)
	target := TargetFor(rt)
	const src = `function start(gnext)
  local ok, err = pcall(function() gnext:subscribe("Space.Contacts") end)
  gnext:log("info", "declared " .. tostring(ok) .. " " .. tostring(err))
end`

	declared := mpkg.Record{Name: "contacts", Kind: mpkg.KindWPK, Lang: "lua", Entry: "main.lua", World: "w", Subscribe: []string{"Space.Contacts"}}
	if err := target.LoadWPK(declared, []byte(src)); err != nil {
		t.Fatalf("load: %v; logs\n%s", err, strings.Join(h.logs, "\n"))
	}
	if logs := strings.Join(h.logs, "\n"); !strings.Contains(logs, "declared true") {
		t.Fatalf("declared package refused:\n%s", logs)
	}

	bare := mpkg.Record{Name: "bare", Kind: mpkg.KindWPK, Lang: "lua", Entry: "main.lua", World: "w"}
	if err := target.LoadWPK(bare, []byte(src)); err != nil {
		t.Fatalf("load: %v; logs\n%s", err, strings.Join(h.logs, "\n"))
	}
	if logs := strings.Join(h.logs, "\n"); !strings.Contains(logs, "declared false") || !strings.Contains(logs, "not_subscribable") {
		t.Fatalf("package with no <subscribe> accepted Space.Contacts:\n%s", logs)
	}
}

// Mudlet-mode Lua packages share the Mudlet globals but not their own: each runs in an environment
// of its own, so its gnext is bound to its own identity and subscribes to what its own manifest
// declares. Here the first declares Space.Contacts and subscribes; the second declares nothing and
// is refused. Neither sees the other's globals or gnext identity.
func TestMudletModePackagesHaveOwnGNext(t *testing.T) {
	clk := core.NewFakeClock(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: gnxSender{}})
	gc := gnext.New(gm, gnext.Options{Clock: clk})
	if err := gc.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	if _, err := gm.Feed("w", []byte(`GNext.Core.Welcome {"edition":1,"features":{"GNext.Core":1,"GNext.Cmd":1,"GNext.Subscribe":1},"limits":{"max_body":16384,"max_subs":3}}`)); err != nil {
		t.Fatal(err)
	}
	rt, m, h := newTestLayer(t, func(o *lua.Options) { o.GNext = &lua.GNextBinding{Client: gc} })

	// each package records its own id in a global, and logs the id the first package recorded
	const src = `function start(gnext)
  local ok, err = pcall(function() gnext:subscribe("Space.Contacts") end)
  local seen = tostring(first_id)
  first_id = first_id or gnext.package.id
  gnext:log("info", gnext.package.id .. " subscribed " .. tostring(ok) .. " " .. tostring(err) .. " sees " .. seen)
end`
	contacts := mpkg.Record{Name: "contacts", Kind: mpkg.KindWPK, Lang: "lua", Entry: "main.lua", World: "w", Subscribe: []string{"Space.Contacts"}}
	bare := mpkg.Record{Name: "bare", Kind: mpkg.KindWPK, Lang: "lua", Entry: "main.lua", World: "w"}

	if err := m.LoadWPK(contacts, []byte(src)); err != nil {
		t.Fatalf("load contacts: %v\n%s", err, strings.Join(h.logs, "\n"))
	}
	if err := m.LoadWPK(bare, []byte(src)); err != nil {
		t.Fatalf("load bare: %v\n%s", err, strings.Join(h.logs, "\n"))
	}
	logs := strings.Join(h.logs, "\n")
	if !strings.Contains(logs, "contacts subscribed true") {
		t.Errorf("declared package refused or misnamed:\n%s", logs)
	}
	if !strings.Contains(logs, "bare subscribed false") || !strings.Contains(logs, "not_subscribable") {
		t.Errorf("package with no <subscribe> accepted Space.Contacts:\n%s", logs)
	}
	if n := strings.Count(logs, "sees nil"); n != 2 {
		t.Errorf("a package saw another's global (want both to see nil, got %d):\n%s", n, logs)
	}
	if got := eval(t, rt, m, "first_id").String(); got != "nil" {
		t.Errorf("a package's global reached the shared Mudlet table: first_id = %s", got)
	}
}
