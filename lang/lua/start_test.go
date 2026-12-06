// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// The start contract in Lua: start(gnext) with gnext.package.id and gnext.world; the deprecated
// start(ctx) fields stay on gnext (ctx, pkg); gnext:subscribe accepts only the installed manifest's
// <subscribe> list, given to LoadPackage.
func TestStartGNextLua(t *testing.T) {
	r, h := newRT(t, Options{})
	src := `function start(gnext)
  gnext:log("info", "id " .. gnext.package.id .. " world " .. gnext.world)
end`
	if err := r.LoadPackage("pkg:nexus", src, nil); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := r.StartPackage("pkg:nexus", "w"); err != nil {
		t.Fatalf("start: %v; logs\n%s", err, h.logText())
	}
	if logs := h.logText(); !strings.Contains(logs, "id nexus world w") {
		t.Fatalf("start(gnext) logs:\n%s", logs)
	}
}

// A package written for start(ctx) still reads ctx.pkg.id and ctx.world from its one argument.
func TestStartLegacyCtxLua(t *testing.T) {
	r, h := newRT(t, Options{})
	src := `function start(ctx)
  gnext:log("info", "old " .. ctx.pkg.id .. " " .. ctx.world .. " " .. gnext.ctx.edition)
end`
	if err := r.LoadPackage("pkg:old", src, nil); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := r.StartPackage("pkg:old", "w"); err != nil {
		t.Fatalf("start: %v; logs\n%s", err, h.logText())
	}
	if logs := h.logText(); !strings.Contains(logs, "old old w 0.3") {
		t.Fatalf("start(ctx) logs:\n%s", logs)
	}
}

// gnext:subscribe accepts exactly the manifest's list: a package declaring Space.Contacts may
// subscribe to it, one declaring nothing is refused, and the script cannot widen the list.
func TestSubscribeFromManifestLua(t *testing.T) {
	clk := core.NewFakeClock(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	tx := &gnxTx{}
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: tx})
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
	r, h := newRT(t, Options{GNext: &GNextBinding{Client: gc}})
	src := `function start(gnext)
  local ok, err = pcall(function() gnext:subscribe("Space.Contacts") end)
  gnext:log("info", "declared " .. tostring(ok) .. " " .. tostring(err))
  ok, err = pcall(function() gnext:subscribe("Space.Other") end)
  gnext:log("info", "other " .. tostring(ok) .. " " .. tostring(err))
end`
	if err := r.LoadPackage("pkg:declares", src, []string{"Space.Contacts"}); err != nil {
		t.Fatal(err)
	}
	if err := r.StartPackage("pkg:declares", "w"); err != nil {
		t.Fatalf("start: %v; logs\n%s", err, h.logText())
	}
	logs := h.logText()
	if !strings.Contains(logs, "declared true") {
		t.Fatalf("declared package refused:\n%s", logs)
	}
	if !strings.Contains(logs, "other false") || !strings.Contains(logs, "not_subscribable") {
		t.Fatalf("undeclared package accepted:\n%s", logs)
	}

	if err := r.LoadPackage("pkg:none", src, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.StartPackage("pkg:none", "w"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if logs := h.logText(); !strings.Contains(logs, "declared false") {
		t.Fatalf("package with no <subscribe> accepted Space.Contacts:\n%s", logs)
	}
}

// A package whose start(gnext) raises an error reports it to the server as a script_error support
// report (3.3.11) under the package's name. A second error from the same callback within the minute
// sends nothing; the call itself still returns the error.
func TestScriptErrorReportedForPackage(t *testing.T) {
	tx := &gnxTx{}
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: tx})
	gc := gnext.New(gm, gnext.Options{Clock: core.NewFakeClock(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))})
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	r, h := newRT(t, Options{GNext: &GNextBinding{Client: gc}})
	if err := r.LoadPackage("pkg:bad", "function start(gnext)\n  error(\"boom\")\nend", nil); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := r.StartPackage("pkg:bad", "w"); err == nil {
			t.Fatal("start did not return its error")
		}
	}
	var reports []string
	for _, m := range tx.sent {
		if strings.HasPrefix(m, "GNext.Support.Report ") {
			reports = append(reports, m)
		}
	}
	if len(reports) != 1 || !strings.Contains(reports[0], `"reason":"script_error"`) ||
		!strings.Contains(reports[0], `"kind":"package"`) || !strings.Contains(reports[0], `"package":"bad"`) {
		t.Fatalf("two errors of one callback sent %d reports: %q\nlogs:\n%s", len(reports), tx.sent, h.logText())
	}
}
