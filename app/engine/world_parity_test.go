// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// world_parity_test.go: a direct world and a relay-attached world with the same facts must answer
// the same through every read ABI entry and state path. The two kinds are separate code paths in the
// engine (e.sessions against e.att.worlds), so each ABI has to remember both; this test lists where
// one of them does not. See ~/mush/qa/world-parity-20261223.md.
//
// How the gaps work: a probe returns flat fields. A field that differs between the two kinds (the
// name and transport forms excluded), or an "absolute" field (must_*) that is false, is a divergence
// "<scenario>/<probe>.<field>[/<kind>]". Every divergence must be in knownParityGaps with a reason; a
// listed gap that no longer diverges fails the test too, so a fix has to remove its line.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/statetree"
	"github.com/waypointmu/waypointmu/swp/proto"
)

const (
	pfSaved = "w_parity01" // the id of the world's saved record on this computer
	pfRelay = "home"
	pfName  = "Trek"
)

// knownParityGaps: divergence -> reason (branch that fixes it, when one does). Scenario "saved" has a
// saved world record for the address on this computer; "bare" has none (a quick connect, or a relay
// world never saved here).
var knownParityGaps = map[string]string{
	"bare/activation.must_keyIsCanonical/attached":        "no canonical world id exists: activation, settings, scripts-off and widget choices are keyed by the session name (direct) or 'host:port @relay' (attached) (activationKey, attached.go:204)",
	"bare/activation.must_keyIsCanonical/direct":          "no canonical world id exists: activation, settings, scripts-off and widget choices are keyed by the session name (direct) or 'host:port @relay' (attached) (activationKey, attached.go:204)",
	"bare/history.must_keyIsCanonical/attached":           "no saved record: history falls back to h-host:port, shared by every relay and direct connect of the address (history.go:379)",
	"bare/history.must_keyIsCanonical/direct":             "no saved record: history falls back to h-host:port (history.go:379)",
	"bare/layout.must_layoutKeyedByCanonicalId/attached":  "layout files are named by the world name or relay key (panels.go:30 wm.LayoutPath), not the world id; relay worlds cannot save (waypoint-favlayouts)",
	"bare/layout.must_layoutKeyedByCanonicalId/direct":    "layout files are named by the world name or relay key (panels.go:30 wm.LayoutPath), not the world id; relay worlds cannot save (waypoint-favlayouts)",
	"bare/reopen.history has no canonical id":             "no saved record: h-host:port",
	"saved/activation.must_keyIsCanonical/attached":       "no canonical world id exists: activation, settings, scripts-off and widget choices are keyed by the session name (direct) or 'host:port @relay' (attached) (activationKey, attached.go:204)",
	"saved/activation.must_keyIsCanonical/direct":         "no canonical world id exists: activation, settings, scripts-off and widget choices are keyed by the session name (direct) or 'host:port @relay' (attached) (activationKey, attached.go:204)",
	"saved/layout.must_layoutKeyedByCanonicalId/attached": "layout files are named by the world name or relay key (panels.go:30 wm.LayoutPath), not the world id; relay worlds cannot save (waypoint-favlayouts)",
	"saved/layout.must_layoutKeyedByCanonicalId/direct":   "layout files are named by the world name or relay key (panels.go:30 wm.LayoutPath), not the world id; relay worlds cannot save (waypoint-favlayouts)",
}

type pfWorld struct {
	e     *Engine
	kind  string // "direct" | "attached"
	name  string // what the engine calls it natively: the session id, or the relay tab
	key   string // the canonical key of the engine today: the session id, or "host:port @relay"
	label string // what a person calls it: "Trek", or "home/Trek"
	id    string // the expected canonical world id: the saved record's, else derived from the address (direct) or the relay and address (attached)
	host  string
	port  int
}

type pfRecords struct{ refs []js.WorldRef }

func (r pfRecords) WorldRefs() []js.WorldRef             { return append([]js.WorldRef(nil), r.refs...) }
func (r pfRecords) WorldExt(w, k string) (any, error)    { return nil, nil }
func (r pfRecords) SetWorldExt(w, k string, v any) error { return nil }

func pfOnLoop[T any](e *Engine, f func() T) (out T) {
	_ = e.Do(func() { out = f() })
	return
}

func pfDirect(t *testing.T, saved bool) *pfWorld {
	g := newScriptGame(t, "Welcome to PennMUSH 1.8.8 patchlevel 0\r\n", nil)
	e, r := newEngine(t)
	w := &pfWorld{e: e, kind: "direct", name: pfName, key: pfName, label: pfName, host: "127.0.0.1", port: g.port()}
	spec := WorldSpec{Name: pfName, Host: w.host, Port: w.port}
	w.id = "a_" + hash12(addrID(w.host, w.port, false))
	if saved {
		w.id = pfSaved
		spec.ID = pfSaved
		pfSaveRecord(e, w)
	}
	if _, err := e.Connect(spec); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the banner's game type", func() bool { return sessionGameType(e, pfName).GameType == "pennmush" })
	return w
}

func pfSaveRecord(e *Engine, w *pfWorld) {
	e.o.Worlds = func() []gtfparser.WorldInfo {
		return []gtfparser.WorldInfo{{Name: pfName, Host: w.host, Port: strconv.Itoa(w.port), ID: pfSaved}}
	}
	// what the desktop's SavedWorldID does: the saved world of a name, else of an address
	e.o.SavedWorldID = func(name, host string, port int) string {
		if strings.EqualFold(host, w.host) && port == w.port {
			return pfSaved
		}
		return ""
	}
	e.SetWorldRecords(pfRecords{refs: []js.WorldRef{{Name: pfName, ID: pfSaved, Host: w.host, Port: w.port, Game: abi.GameID(w.host, w.port)}}})
}

// pfSession delivers the relay's session state for session rid.
func pfSession(r *AttachedRunner, e *Engine, key, rid string, state string, relayID string) {
	_ = e.Do(func() {
		r.Session(key, proto.SessionInfo{ID: rid, Name: pfName, Host: "127.0.0.1", Port: pfPortOf(key), State: state,
			GameType: "pennmush", GameTypeSource: "banner", WorldID: relayID})
	})
}

func pfPortOf(key string) int {
	h := strings.Fields(key)[0]
	p, _ := strconv.Atoi(h[strings.LastIndex(h, ":")+1:])
	return p
}

func pfAttached(t *testing.T, saved bool, port int) (*pfWorld, *AttachedRunner) {
	e, _ := newEngine(t)
	key := fmt.Sprintf("127.0.0.1:%d @%s", port, pfRelay)
	r := e.AttachedRunner(pfRelay, func(rid string) string { return "@" + pfRelay + "/" + rid })
	w := &pfWorld{e: e, kind: "attached", name: "@" + pfRelay + "/s1", key: key, label: pfRelay + "/" + pfName, host: "127.0.0.1", port: port}
	relayID := ""
	w.id = "r_" + hash12(pfRelay, addrID(w.host, w.port, false)) // no holder id on the test link: the relay's name
	if saved {
		w.id = pfSaved
		relayID = "w_relay_own" // the relay's own record id, which is not this computer's
		pfSaveRecord(e, w)
	}
	pfSession(r, e, key, "s1", proto.StateConnected, relayID)
	return w, r
}

// ---- probes ----

type pfProbe struct {
	name string
	run  func(w *pfWorld) map[string]any
}

func pfState(w *pfWorld, path string) any {
	v, err := w.e.State().Get(path)
	if err != nil {
		return "error: " + err.Error()
	}
	return v.Value
}

func pfShape(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		if strings.HasPrefix(x, "error") {
			return "error"
		}
		return "string"
	}
	b, _ := json.Marshal(v)
	switch {
	case len(b) > 0 && b[0] == '[':
		return "array"
	case len(b) > 0 && b[0] == '{':
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

var pfProbes = []pfProbe{
	{"session", func(w *pfWorld) map[string]any { // wpmu.session.gameType/charset/character
		return pfOnLoop(w.e, func() map[string]any {
			g, ok := w.e.GameType(w.name)
			return map[string]any{"gameType": g.Type, "gameFamily": g.Family, "gameTypeKnown": ok,
				"charset": w.e.sessCharset(w.name), "character": w.e.sessCharacter(w.name)}
		})
	}},
	{"worlds_list", func(w *pfWorld) map[string]any { // wpmu.worlds.list
		return pfOnLoop(w.e, func() map[string]any {
			var hit []js.WorldRef
			for _, r := range (jsWorlds{w.e}).Worlds() {
				if r.Host == w.host && r.Port == w.port {
					hit = append(hit, r)
				}
			}
			if len(hit) == 0 {
				return map[string]any{"present": false, "must_singleEntry": false}
			}
			r := hit[len(hit)-1] // an attached world is appended after the saved ones
			return map[string]any{"present": true, "connected": r.Connected, "game": r.Game, "gameType": r.GameType,
				"must_singleEntry": len(hit) == 1, "must_nameIsOwn": r.Name == pfName && r.Label == w.label, "must_idIsCanonical": r.ID == w.id,
				"must_transportKept": r.Transport == w.name, "must_kind": r.Kind == w.kind, "x_id": r.ID, "x_label": r.Label, "x_name": r.Name, "x_transport": r.Transport}
		})
	}},
	{"state_world", func(w *pfWorld) map[string]any { // state tree worlds/<w>
		m, _ := pfState(w, "worlds/"+statetree.Escape(w.name)).(map[string]any)
		out := map[string]any{"present": m != nil}
		for _, k := range []string{"state", "host", "port", "gameType", "gameFamily", "scriptsOff"} {
			out[k] = m[k]
		}
		out["must_worldIdCanonical"] = m["worldId"] == w.id
		out["x_worldId"], out["x_label"], out["x_name"], out["x_transport"] = m["worldId"], m["label"], m["name"], m["transport"]
		all, _ := pfState(w, "worlds").(map[string]any)
		_, byID := all[w.id]
		out["must_listedByID"] = byID
		byLabel, _ := pfState(w, "worlds/"+statetree.Escape(w.label)).(map[string]any)
		out["must_pathByLabel"] = byLabel["worldId"] == w.id && byLabel["label"] == w.label && byLabel["name"] == pfName
		byTab, _ := pfState(w, "worlds/"+statetree.Escape(w.name)).(map[string]any)
		out["must_pathByTransport"] = byTab["worldId"] == w.id
		return out
	}},
	{"state_sub", func(w *pfWorld) map[string]any { // the sub-trees: same shape
		out := map[string]any{}
		for _, p := range []string{"windows", "slots", "widgets", "packages", "settings", "textports"} {
			out[p] = pfShape(pfState(w, "worlds/"+statetree.Escape(w.name)+"/"+p))
		}
		tp, _ := pfState(w, "worlds/"+statetree.Escape(w.name)+"/textports").([]map[string]any)
		out["textportsCount"] = len(tp)
		return out
	}},
	{"widgets_game", func(w *pfWorld) map[string]any { // the widget rules' view of the game
		return pfOnLoop(w.e, func() map[string]any {
			h := widgetHost{w.e}
			g := h.Game(w.name)
			fam, known := h.GameFamily(w.name)
			return map[string]any{"type": g.Type, "family": g.Family, "known": g.Known, "worldId": g.WorldID, "gfamily": fam, "gknown": known}
		})
	}},
	{"widgets_list", func(w *pfWorld) map[string]any { // the Widget Manager
		l, err := w.e.UserWidgetList(w.name)
		return map[string]any{"err": err != nil, "widgets": len(l.Widgets)}
	}},
	{"history", func(w *pfWorld) map[string]any { // where the world's history is kept
		t, err := w.e.historyTargetOf(w.name)
		return map[string]any{"key": t.key, "err": err != nil, "must_keyIsCanonical": strings.HasPrefix(w.id, "w_") && t.key == "w-"+w.id}
	}},
	{"activation", func(w *pfWorld) map[string]any { // where package activation, widget choices, settings are kept
		return pfOnLoop(w.e, func() map[string]any {
			k := w.e.activationKey(w.name)
			return map[string]any{"must_keyIsCanonical": k == w.id, "stableAcrossForms": w.e.activationKey(w.key) == k && w.e.activationKey(w.label) == k}
		})
	}},
	{"resolve", func(w *pfWorld) map[string]any { // one resolver accepting id, label and native names
		return pfOnLoop(w.e, func() map[string]any {
			ok := func(n string) bool { _, f := w.e.resolveWorld(n); return n != "" && f }
			same := func(a, b string) bool {
				x, ok1 := w.e.world(a)
				y, ok2 := w.e.world(b)
				return ok1 && ok2 && x.WorldID == y.WorldID && x.Transport == y.Transport
			}
			return map[string]any{"must_native": ok(w.name), "must_key": ok(w.key), "must_label": ok(w.label), "must_canonicalId": ok(w.id), "must_game": ok(w.host + ":" + strconv.Itoa(w.port)), "must_plainName": ok(pfName), "must_sameView": same(w.id, w.label) && same(w.id, w.key) && same(w.id, w.name)}
		})
	}},
	{"gplus", func(w *pfWorld) map[string]any {
		return map[string]any{"shape": pfShape(pfOnLoop(w.e, func() any { return w.e.gplusSummary(w.name) }))}
	}},
	{"layout", func(w *pfWorld) map[string]any { // the file a world's layouts are kept in
		p := w.e.layoutsPath(w.name)
		return map[string]any{"must_layoutKeyedByCanonicalId": strings.Contains(p, w.id)}
	}},
}

func pfCollect(w *pfWorld) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, p := range pfProbes {
		out[p.name] = p.run(w)
	}
	return out
}

func pfJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// pfDivergences lists a scenario's divergences: parity ones (a field differs between the kinds) and
// absolute ones (a must_* field is false).
func pfDivergences(sc string, d, a map[string]map[string]any) []string {
	var out []string
	for _, p := range pfProbes {
		fields := map[string]bool{}
		for k := range d[p.name] {
			fields[k] = true
		}
		for k := range a[p.name] {
			fields[k] = true
		}
		for f := range fields {
			dv, da := d[p.name][f], a[p.name][f]
			if strings.HasPrefix(f, "x_") { // carried for other tests, not compared
				continue
			}
			if strings.HasPrefix(f, "must_") {
				if dv != true {
					out = append(out, sc+"/"+p.name+"."+f+"/direct")
				}
				if da != true {
					out = append(out, sc+"/"+p.name+"."+f+"/attached")
				}
				continue
			}
			if pfJSON(dv) != pfJSON(da) {
				out = append(out, sc+"/"+p.name+"."+f)
			}
		}
	}
	sort.Strings(out)
	return out
}

func TestWorldParity(t *testing.T) {
	for _, sc := range []string{"saved", "bare"} {
		t.Run(sc, func(t *testing.T) {
			d := pfDirect(t, sc == "saved")
			a, _ := pfAttached(t, sc == "saved", d.port)
			dv, av := pfCollect(d), pfCollect(a)
			t.Logf("direct   %s", pfJSON(dv))
			t.Logf("attached %s", pfJSON(av))
			got := pfDivergences(sc, dv, av)
			seen := map[string]bool{}
			for _, g := range got {
				seen[g] = true
				if _, ok := knownParityGaps[g]; !ok {
					t.Errorf("new parity gap %s (direct %v, attached %v)", g, pfField(dv, g), pfField(av, g))
				}
			}
			for g, why := range knownParityGaps {
				if strings.HasPrefix(g, sc+"/") && !strings.HasPrefix(g, sc+"/reopen.") && !seen[g] {
					t.Errorf("gap %s is fixed (%s): remove it from knownParityGaps", g, why)
				}
			}
		})
	}
}

func pfField(m map[string]map[string]any, gap string) any {
	rest := strings.SplitN(gap[strings.Index(gap, "/")+1:], "/", 2)[0]
	i := strings.LastIndex(rest, ".")
	if i < 0 {
		return nil
	}
	return m[rest[:i]][rest[i+1:]]
}

// Closing a relay world's tab and opening it again (a new session, so a new tab) is the same world:
// the canonical id, the key of every store, does not change, and every answer that carries an id
// carries that one.
func TestWorldParityReopenKeepsTheCanonicalID(t *testing.T) {
	for _, sc := range []string{"saved", "bare"} {
		t.Run(sc, func(t *testing.T) {
			a, r := pfAttached(t, sc == "saved", 4201)
			ids := func(w *pfWorld) map[string]string {
				pr := pfCollect(w)
				return map[string]string{"state": fmt.Sprint(pr["state_world"]["x_worldId"]), "widgets": fmt.Sprint(pr["widgets_game"]["worldId"]),
					"history": strings.TrimPrefix(fmt.Sprint(pr["history"]["key"]), "w-"), "worlds.list": fmt.Sprint(pr["worlds_list"]["x_id"])}
			}
			names := func(w *pfWorld) string { // what a person sees: the same before and after, only the transport moves
				pr := pfCollect(w)
				return fmt.Sprint(pr["state_world"]["x_name"], "|", pr["state_world"]["x_label"], "|", pr["worlds_list"]["x_name"], "|", pr["worlds_list"]["x_label"])
			}
			transport := func(w *pfWorld) string {
				pr := pfCollect(w)
				return fmt.Sprint(pr["state_world"]["x_transport"], "|", pr["worlds_list"]["x_transport"])
			}
			before, nb, tb := ids(a), names(a), transport(a)
			pfSession(r, a.e, a.key, "s1", proto.StateEnded, "")
			pfSession(r, a.e, a.key, "s2", proto.StateConnected, map[bool]string{true: "w_relay_own"}[sc == "saved"])
			a.name = "@" + pfRelay + "/s2"
			after := ids(a)
			if na := names(a); na != nb || !strings.Contains(na, pfName) || strings.Contains(na, "/s") && !strings.Contains(na, pfRelay+"/"+pfName) {
				t.Errorf("names changed or show a tab: before %s after %s", nb, na)
			}
			if ta := transport(a); ta == tb || !strings.Contains(ta, "/s2|@") {
				t.Errorf("the transport should move to the new tab: before %s after %s", tb, ta)
			}
			if ids := a.e; ids != nil { // every old ref form still names the world
				for _, ref := range []string{"@" + pfRelay + "/s1", "@" + pfRelay + "/s2", a.key, a.label, a.id} {
					var v WorldView
					var ok bool
					_ = a.e.Do(func() { v, ok = a.e.world(ref) })
					if !ok || v.WorldID != a.id {
						t.Errorf("ref %q after the reopen: ok=%v id=%q want %q", ref, ok, v.WorldID, a.id)
					}
				}
			}
			var got []string
			for k, v := range after {
				if v != before[k] {
					got = append(got, sc+"/reopen."+k+" changed")
				}
				if k == "widgets" && sc == "bare" {
					continue // the widget rules' GameInfo.WorldID is still the relay's own id (step 6)
				}
				if k != "history" && v != a.id {
					got = append(got, sc+"/reopen."+k+" is not the canonical id")
				}
				if k == "history" && strings.HasPrefix(v, "h-") {
					got = append(got, sc+"/reopen."+k+" has no canonical id")
				}
			}
			sort.Strings(got)
			for _, g := range got {
				if _, ok := knownParityGaps[g]; !ok {
					t.Errorf("new reopen gap %s (before %v after %v)", g, before, after)
				}
			}
			for g, why := range knownParityGaps {
				if strings.HasPrefix(g, sc+"/reopen.") {
					found := false
					for _, x := range got {
						found = found || x == g
					}
					if !found {
						t.Errorf("gap %s is fixed (%s): remove it", g, why)
					}
				}
			}
		})
	}
}
