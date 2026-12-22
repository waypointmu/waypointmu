// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// The Widget Manager's rows, read for the remote inspector, say why a relay-attached world's
// widget is on and which package it is, whether named by tab or by key.
func TestRemoteWidgetsOfAnAttachedWorld(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map")
	r := attachWorld(t, e, "circlemud")
	_ = e.Do(func() {
		r.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, true)
	})
	for _, name := range []string{attTab, attKeyT} {
		rep, err := e.RemoteWidgets(name)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Key != attKeyT {
			t.Errorf("%s: key %q", name, rep.Key)
		}
		var found bool
		for _, w := range rep.Widgets {
			if w.ID != "map" {
				continue
			}
			found = true
			if w.Label == "" || w.Rules == "" || (w.Source != "rule" && !w.Suggested) {
				t.Errorf("%s: map: %+v", name, w)
			}
		}
		if !found {
			t.Errorf("%s: no map widget in %+v", name, rep.Widgets)
		}
	}
}

// The Package Manager's rows say where an attached world's packages run: this client, and the
// relay's engine, which is not inspectable.
func TestRemotePackageReportNamesTheRealms(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map")
	attachWorld(t, e, "circlemud")
	rep, err := e.RemotePackageReport(attTab)
	if err != nil {
		t.Fatal(err)
	}
	if rep.AttachedTo != "home" || rep.Key != attKeyT {
		t.Fatalf("%+v", rep)
	}
	if len(rep.Packages) == 0 {
		t.Fatal("no packages")
	}
	for _, p := range rep.Packages {
		var realms []string
		for _, r := range p.Realms {
			realms = append(realms, r.Realm)
		}
		if strings.Join(realms, ",") != "client,relay" {
			t.Errorf("%s: realms %v", p.ID, realms)
		}
	}
	// a direct world has the client realm alone
	direct, err := e.RemotePackageReport("someworld")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range direct.Packages {
		if len(p.Realms) != 1 || direct.AttachedTo != "" {
			t.Errorf("%s: %+v", p.ID, p.Realms)
		}
	}
}

func TestRemotePackageOpRefusesOtherOperations(t *testing.T) {
	e, _ := newEngine(t)
	for _, op := range []string{"uninstall", "update", "scope", ""} {
		if _, err := e.RemotePackageOp(op, "x", "w"); err == nil {
			t.Errorf("%q ran", op)
		}
	}
	if _, err := e.RemotePackageOp("activate", "x", ""); err == nil {
		t.Error("a switch without a world")
	}
}

func TestRemoteABITableListsTheTable(t *testing.T) {
	e, _ := newEngine(t)
	v, es := e.RemoteABITable()
	if v == "" || len(es) < 100 {
		t.Fatalf("%q %d", v, len(es))
	}
	var ok bool
	for _, x := range es {
		ok = ok || x.Name == "widgets.list" && x.Kind == "sync"
	}
	if !ok {
		t.Fatal("widgets.list missing")
	}
}

// The console realm answers through RemoteEval as the Developer Tools console does.
func TestRemoteEvalLuaAndTF(t *testing.T) {
	e, _ := newEngine(t)
	r := e.RemoteEval("lua", "", "return 1 + 2")
	if r.Error != nil || len(r.Values) != 1 || r.Values[0].Text != "3" {
		t.Fatalf("%+v %v", r, r.Error)
	}
	if r := e.RemoteEval("lua", "", "error('boom')"); r.Error == nil || !strings.Contains(r.Error.Message, "boom") {
		t.Fatalf("%+v", r)
	}
	if r := e.RemoteEval("tf", "", "=1+1"); r.Error != nil || len(r.Values) != 1 || r.Values[0].Text != "2" {
		t.Fatalf("%+v", r)
	}
}
