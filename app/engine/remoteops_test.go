// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/statetree"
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

// The state tree answers the same in Lua and JS (wpmu.state, the player's console holds
// state:read), and a secret-looking name is hidden by the registry.
func TestStateTreeFromTheConsoleRealms(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map")
	attachWorld(t, e, "circlemud")
	e.State().Register("test/secret", "a provider with a token", func(*statetree.Call) (any, error) {
		return map[string]any{"name": "n", "apiToken": "abc", "nested": map[string]any{"password": "p"}}, nil
	})
	r := e.RemoteEval("lua", "", `return wpmu.state.get("test/secret").value.apiToken`)
	if r.Error != nil || len(r.Values) != 1 || !strings.Contains(r.Values[0].Text, "[redacted]") {
		t.Fatalf("lua: %+v %v", r, r.Error)
	}
	r = e.RemoteEval("lua", "", `local l = wpmu.state.list("worlds"); return l[1].name`)
	if r.Error != nil || len(r.Values) != 1 || !strings.Contains(r.Values[0].Text, "@home%2Fs1") {
		t.Fatalf("lua list: %+v %v", r, r.Error)
	}
	r = e.RemoteEval("lua", "", `local v = wpmu.state.get("worlds"); return wpmu.state.changed("worlds", v.version) == nil`)
	if r.Error != nil || len(r.Values) != 1 || r.Values[0].Text != "true" {
		t.Fatalf("lua changed: %+v %v", r, r.Error)
	}
	if r = e.RemoteEval("lua", "", `local ok, err = wpmu.state.get("nowhere/at/all"); return err`); r.Error != nil || !strings.Contains(r.Values[0].Text, "no state at") {
		t.Fatalf("lua error: %+v", r)
	}
	r = e.RemoteEval("js", "", `JSON.stringify(wpmu.state.get("test/secret").value)`)
	if r.Error != nil || len(r.Values) != 1 || strings.Contains(r.Values[0].Text, "abc") || !strings.Contains(r.Values[0].Text, "redacted") {
		t.Fatalf("js: %+v %v", r, r.Error)
	}
	r = e.RemoteEval("js", "", `wpmu.state.providers().length > 5`)
	if r.Error != nil || len(r.Values) != 1 || r.Values[0].Text != "true" {
		t.Fatalf("js providers: %+v %v", r, r.Error)
	}
}

// Windows, widgets and packages of a relay-attached world are in the tree under its tab.
func TestStateTreeHasTheStructuredModel(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map")
	r := attachWorld(t, e, "circlemud")
	_ = e.Do(func() {
		r.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, true)
	})
	reg := e.State()
	w, err := reg.Get("worlds/" + statetree.Escape(attTab))
	if err != nil {
		t.Fatal(err)
	}
	m := w.Value.(map[string]any)
	if m["kind"] != "attached" || m["relay"] != "home" || m["worldKey"] != attKeyT {
		t.Fatalf("%v", m)
	}
	for _, p := range []string{"windows", "slots", "widgets", "packages", "settings", "textports"} {
		if _, err := reg.Get("worlds/" + statetree.Escape(attTab) + "/" + p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	wd, _ := reg.Get("worlds/" + statetree.Escape(attTab) + "/widgets/widgets/map/label")
	if s, _ := wd.Value.(string); s == "" {
		t.Errorf("widget label: %+v", wd)
	}
	if v, err := reg.Get("client/engine"); err != nil || v.Value.(map[string]any)["apiVersion"] == nil {
		t.Errorf("client/engine: %v %v", v, err)
	}
	if _, err := reg.Get("permissions"); err != nil {
		t.Error(err)
	}
	l, err := reg.List("worlds/" + statetree.Escape(attTab))
	if err != nil || len(l) < 6 {
		t.Errorf("list: %v %v", l, err)
	}
}
