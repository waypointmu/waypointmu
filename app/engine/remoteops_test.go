// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strconv"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/front/gui"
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
	if r.Error != nil || len(r.Values) != 1 || !strings.Contains(r.Values[0].Text, "r_") { // worlds are keyed by world id, the tab is inside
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

func TestRemoteSetVarChangesTFAndSettingsAndTheTree(t *testing.T) {
	e, _ := newEngine(t)
	if err := e.RemoteSetVar("tf", "", "my_var", "hello"); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.State().Get("vars/tf/my_var"); v.Value != "hello" {
		t.Fatalf("%+v", v)
	}
	all, _ := e.State().Get("vars/tf")
	if all.Value.(map[string]any)["my_var"] != "hello" {
		t.Fatalf("%+v", all.Value)
	}
	var seen []string
	cancel, _ := e.State().Watch("worlds/w1/settings", func(v statetree.Value) { seen = append(seen, v.Version) })
	defer cancel()
	if err := e.RemoteSetVar("settings", "w1", "scriptvar_x", "42"); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.State().Get("worlds/w1/settings/scriptvar_x"); s.Value != "42" {
		t.Fatalf("%+v", s)
	}
	if len(seen) < 2 {
		t.Fatalf("a watcher was not told: %v", seen)
	}
	for _, bad := range [][3]string{{"tf", "", "bad name"}, {"tf", "", ""}, {"settings", "", "a"}, {"zzz", "", "a"}} {
		if err := e.RemoteSetVar(bad[0], bad[1], bad[2], "v"); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	// a secret-looking TF variable is not read back
	_ = e.RemoteSetVar("tf", "", "my_password", "pw1")
	if v, _ := e.State().Get("vars/tf/my_password"); v.Value != "[redacted]" {
		t.Fatalf("%+v", v)
	}
	if all, _ = e.State().Get("vars/tf"); all.Value.(map[string]any)["my_password"] != "[redacted]" {
		t.Fatal("listed")
	}
}

// The Developer Tools data is in the tree from the one hub the panels read: the relay world's
// stream with its via, paged by seq, passwords removed.
func TestStateTreeHasTheDevtoolsData(t *testing.T) {
	e, _ := newEngine(t)
	e.dt.SetRecording(true)
	r := attachWorld(t, e, "circlemud")
	_ = e.Do(func() {
		r.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Session: attKeyT, Package: "Room.Info", Data: []byte(`{"num":1,"apiToken":"zzz"}`)}, true)
		e.dt.Log(devtools.LogEntry{Level: "error", Source: "js", Owner: "c/waypointmu/map", Text: "map failed: connect bob hunter22", Session: attTab})
		e.dt.Log(devtools.LogEntry{Level: "warn", Source: "lua", Owner: "c/waypointmu/chat", Text: "chat warns", Session: attTab})
	})
	reg := e.State()
	net, err := reg.Get("devtools/network?world=" + attTab)
	if err != nil {
		t.Fatal(err)
	}
	fr := net.Value.(map[string]any)["frames"].([]any)
	var gm map[string]any
	for _, f := range fr {
		if m := f.(map[string]any); m["name"] == "Room.Info" {
			gm = m
		}
	}
	if gm == nil || gm["via"] != "home" || gm["dir"] != "in" {
		t.Fatalf("%v", fr)
	}
	if v := gm["value"].(map[string]any); v["apiToken"] != "[redacted]" || v["num"] != float64(1) {
		t.Fatalf("%v", v)
	}
	// paging: nothing newer than the last seq
	next := int(net.Value.(map[string]any)["nextSince"].(float64))
	again, _ := reg.Get("devtools/network?world=" + attTab + "&since=" + strconv.Itoa(next))
	if len(again.Value.(map[string]any)["frames"].([]any)) != 0 {
		t.Fatalf("%v", again.Value)
	}
	con, _ := reg.Get("devtools/console?package=map")
	ents := con.Value.(map[string]any)["entries"].([]any)
	if len(ents) != 1 || strings.Contains(ents[0].(map[string]any)["text"].(string), "hunter22") {
		t.Fatalf("%v", ents)
	}
	if con, _ = reg.Get("devtools/console?level=warn&source=lua"); len(con.Value.(map[string]any)["entries"].([]any)) != 1 {
		t.Fatalf("%v", con.Value)
	}
	for _, p := range []string{"devtools/events", "devtools/sessions", "devtools/performance", "devtools/storage", "devtools/sources"} {
		if _, err := reg.Get(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if perf, _ := reg.Get("devtools/performance"); perf.Value.(map[string]any)["goroutines"] == nil {
		t.Errorf("%v", perf.Value)
	}
}

func TestStateTreeHasRunningScriptData(t *testing.T) {
	e, _ := newEngine(t)
	if r := e.RemoteEval("tf", "", `/def -t"hello*" -p7 greet = /echo hi`); r.Error != nil {
		t.Fatal(r.Error)
	}
	v, err := e.State().Get("worlds/anyworld/scripts/tf")
	if err != nil {
		t.Fatal(err)
	}
	var found map[string]any
	for _, m := range v.Value.([]any) {
		if m.(map[string]any)["name"] == "greet" {
			found = m.(map[string]any)
		}
	}
	if found == nil || found["trigger"] != "hello*" || found["priority"] != float64(7) || len(found["ran"].([]any)) != 4 {
		t.Fatalf("%v", v.Value)
	}
	if _, err := e.State().Get("worlds/anyworld/scripts/items"); err != nil {
		t.Fatal(err)
	}
	lim, err := e.State().Get("worlds/anyworld/scripts/limits")
	if err != nil || lim.Value.(map[string]any)["limits"] == nil {
		t.Fatalf("%v %v", lim, err)
	}
}

// The console realm keeps what a call made until it is reset.
func TestRealmKeepsGlobalsUntilReset(t *testing.T) {
	for _, lang := range []string{"lua", "js"} {
		e, _ := newEngine(t)
		set, get := "kept_value = 7", "kept_value"
		if lang == "js" {
			set, get = "globalThis.kept_value = 7", "typeof globalThis.kept_value === 'number' ? globalThis.kept_value : 'gone'"
		}
		if r := e.RemoteEval(lang, "", set); r.Error != nil {
			t.Fatalf("%s: %v", lang, r.Error)
		}
		if r := e.RemoteEval(lang, "", get); r.Error != nil || len(r.Values) != 1 || r.Values[0].Text != "7" {
			t.Fatalf("%s kept: %+v %v", lang, r.Values, r.Error)
		}
		if err := e.RemoteResetRealm(lang, ""); err != nil {
			t.Fatal(err)
		}
		r := e.RemoteEval(lang, "", get)
		if r.Error == nil && len(r.Values) == 1 && r.Values[0].Text == "7" {
			t.Errorf("%s: the global survived the reset", lang)
		}
	}
}

// A relay world's lines are kept by the client's link: the tree asks the client for them.
func TestStateTextportLinesOfAnAttachedWorldComeFromTheClient(t *testing.T) {
	e, _ := newEngine(t)
	attachWorld(t, e, "circlemud")
	mk := func(seq uint64, text string) gui.Line {
		return gui.Line{Seq: seq, Ts: 1000 + int64(seq), Kind: gui.KindGame, Spans: []gui.Span{{S: text, Fg: "red"}}}
	}
	e.SetStateLines(func(world string, before uint64, limit int) ([]gui.Line, bool) {
		if world != attTab {
			return nil, false
		}
		return []gui.Line{mk(1, "You see a door."), mk(2, "A troll arrives."), mk(3, "You are hit.")}, true
	})
	p := "worlds/" + statetree.Escape(attTab) + "/textports/main/lines"
	v, err := e.State().Get(p + "?match=troll")
	if err != nil {
		t.Fatal(err)
	}
	rows := v.Value.(map[string]any)["lines"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["text"] != "A troll arrives." || rows[0].(map[string]any)["style"] == nil {
		t.Fatalf("%v", v.Value)
	}
	all, _ := e.State().Get(p + "?limit=2")
	if r := all.Value.(map[string]any)["lines"].([]any); len(r) != 2 || r[0].(map[string]any)["seq"] != float64(2) {
		t.Fatalf("the newest two: %v", r)
	}
	if bad, _ := e.State().Get("worlds/nowhere/textports/main/lines"); bad.Value.(map[string]any)["error"] == nil {
		t.Fatalf("%v", bad.Value)
	}
}
