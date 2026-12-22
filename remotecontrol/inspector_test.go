// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/devtools"
)

// richHost is a stand-in client with every optional ability.
type richHost struct {
	fakeHost
	evals   []string
	ops     []string
	control ControlInfo
	slow    time.Duration
}

func (h *richHost) Worlds() ([]World, error) {
	return []World{{Name: "w", State: "connected"}, {Name: "@relay/s1", State: "connected", Relay: "home"}}, nil
}

func (h *richHost) Eval(lang, world, code string) devtools.Result {
	h.evals = append(h.evals, lang+"@"+world+": "+code)
	if h.slow > 0 {
		time.Sleep(h.slow)
	}
	if strings.Contains(code, "boom") {
		return devtools.Result{Error: &devtools.ScriptError{Message: "boom hunter22"}}
	}
	return devtools.Result{Lang: lang, Values: []devtools.Value{{Type: "table", Text: "table: 2 keys", Children: []devtools.Field{
		{Key: "name", Value: devtools.Value{Type: "string", Text: `"hp"`}},
		{Key: "apiToken", Value: devtools.Value{Type: "string", Text: `"abc123"`}},
	}}}}
}

func (h *richHost) ABITable() (string, []ABIEntry) {
	return "49", []ABIEntry{{"sync", "widgets.list", "opts"}, {"sync", "widgets.set", "world, id, on"}, {"stub", "commands.add", ""}, {"sync", "world.control", "world"}}
}

func (h *richHost) Widgets(world string) (WidgetReport, error) {
	return WidgetReport{World: world, Widgets: []WidgetState{{ID: "room-inventory", Package: "waypointmu/room-inventory", Enabled: true, Source: "rule",
		Label: "On: matched rule oob Room (Room.Info)", Windows: []WidgetWindow{{ID: "ri", Visible: true, Region: "right"}}}}}, nil
}

func (h *richHost) PackageReport(world string) (PackageReport, error) {
	return PackageReport{World: world, AttachedTo: "home", Packages: []PackageRow{{ID: "waypointmu/room-inventory", Kind: "world", Shipped: true,
		StateText: "Installed not active", Realms: []PackageRealm{{Realm: "client"}, {Realm: "relay", Note: "not inspectable"}}}}}, nil
}

func (h *richHost) PackageOp(op, id, world string) (string, error) {
	h.ops = append(h.ops, op+" "+id+" "+world)
	if id == "nope" {
		return "", errors.New("no such package")
	}
	return "% " + id + " is on.", nil
}

func (h *richHost) ControlStatus(w string) (ControlInfo, error) {
	i := h.control
	i.World = w
	return i, nil
}
func (h *richHost) ControlTake(w string, force bool) (ControlInfo, error) {
	h.control = ControlInfo{Supported: true, Mine: true, CanRelease: true}
	return h.ControlStatus(w)
}
func (h *richHost) ControlRelease(w string) (ControlInfo, error) {
	h.control = ControlInfo{Supported: true}
	return h.ControlStatus(w)
}

func richServer(t *testing.T, act bool) (*richHost, *Server, string) {
	t.Helper()
	h := &richHost{fakeHost: fakeHost{hub: devtools.NewHub(devtools.Options{})}}
	s := Start(config(t, h, Options{Inspect: true, Act: act}))
	t.Cleanup(s.Close)
	return h, s, s.logPath()
}

func TestInspectorToolsNeedActing(t *testing.T) {
	h, s, _ := richServer(t, false)
	cs := connect(t, s)
	for name, args := range map[string]map[string]any{"eval": {"code": "1"}, "abi_call": {"path": "widgets.list"},
		"package_enable": {"id": "x", "world": "w"}, "package_disable": {"id": "x", "world": "w"}, "package_restore": {"id": "x"},
		"control_take": {"world": "w"}, "control_release": {"world": "w"}} {
		got, isErr := call(t, cs, name, args)
		if !isErr || !strings.Contains(got, "acting is not allowed") {
			t.Fatalf("%s without act: %v %q", name, isErr, got)
		}
	}
	if len(h.evals) != 0 || len(h.ops) != 0 {
		t.Fatal("something ran", h.evals, h.ops)
	}
	// the read-only tools work in inspect mode
	for name, args := range map[string]map[string]any{"abi_list": {}, "widgets": {"world": "w"}, "package_state": {"world": "w"}, "control": {"world": "w"}} {
		if got, isErr := call(t, cs, name, args); isErr {
			t.Fatalf("%s: %s", name, got)
		}
	}
}

func TestEvalReturnsRedactedValuesAndLogsTheCode(t *testing.T) {
	h, s, log := richServer(t, true)
	cs := connect(t, s)
	got, isErr := call(t, cs, "eval", map[string]any{"lang": "lua", "world": "w", "code": "return {name='hp'}"})
	if isErr || !strings.Contains(got, `\"hp\"`) || strings.Contains(got, "abc123") || !strings.Contains(got, "[redacted]") {
		t.Fatalf("%v %s", isErr, got)
	}
	if len(h.evals) != 1 || !strings.HasPrefix(h.evals[0], "lua@w:") {
		t.Fatal(h.evals)
	}
	got, _ = call(t, cs, "eval", map[string]any{"lang": "js", "code": "boom()"})
	if strings.Contains(got, "hunter22") {
		t.Fatalf("a password was returned: %s", got)
	}
	b, _ := os.ReadFile(log)
	l := string(b)
	if !strings.Contains(l, " ACT eval ") || !strings.Contains(l, "return {name='hp'}") || !strings.Contains(l, "answer=") {
		t.Fatalf("the activity log lacks the code or its label:\n%s", l)
	}
	if strings.Contains(l, "hunter22") || strings.Contains(l, s.token) {
		t.Fatal("a secret reached the log")
	}
}

func TestEvalTimeoutAndBadInput(t *testing.T) {
	h, s, _ := richServer(t, true)
	h.slow = 1500 * time.Millisecond
	cs := connect(t, s)
	got, isErr := call(t, cs, "eval", map[string]any{"code": "x", "timeoutSeconds": 1})
	if !isErr || !strings.Contains(got, "no answer in 1s") {
		t.Fatalf("%v %s", isErr, got)
	}
	if got, isErr = call(t, cs, "eval", map[string]any{"lang": "ruby", "code": "x"}); !isErr || !strings.Contains(got, "lua, js or tf") {
		t.Fatal(got)
	}
	if _, isErr = call(t, cs, "eval", map[string]any{"code": "  "}); !isErr {
		t.Fatal("empty code ran")
	}
	if _, isErr = call(t, cs, "eval", map[string]any{"code": "1", "world": "nowhere"}); !isErr {
		t.Fatal("an unknown world ran")
	}
}

func TestABICallBuildsTheCall(t *testing.T) {
	h, s, _ := richServer(t, true)
	cs := connect(t, s)
	if _, isErr := call(t, cs, "abi_call", map[string]any{"path": "widgets.set", "world": "w", "args": []any{"w", "room-inventory", true}}); isErr {
		t.Fatal("call failed")
	}
	if len(h.evals) != 1 || h.evals[0] != `js@w: wpmu.widgets.set("w", "room-inventory", true)` {
		t.Fatal(h.evals)
	}
	call(t, cs, "abi_call", map[string]any{"path": "widgets.rules.set", "lang": "lua", "world": "w", "args": []any{"id", map[string]any{"when": nil, "never": []any{1, "a"}}}})
	if got := h.evals[1]; got != `lua@w: wpmu.widgets.rules.set("id", {["never"] = {1, "a"}, ["when"] = nil})` {
		t.Fatal(got)
	}
	for _, bad := range []string{"widgets.list); os.exit(", "", "a b", "1x"} {
		if _, isErr := call(t, cs, "abi_call", map[string]any{"path": bad}); !isErr {
			t.Fatalf("path %q accepted", bad)
		}
	}
	if got, isErr := call(t, cs, "abi_call", map[string]any{"path": "widgets.list", "as": "player"}); !isErr || !strings.Contains(got, "only inspector") {
		t.Fatal(got)
	}
	if len(h.evals) != 2 {
		t.Fatal("a refused call ran", h.evals)
	}
}

func TestABIReadIsReadOnlyInInspectMode(t *testing.T) {
	h, s, _ := richServer(t, false)
	cs := connect(t, s)
	if got, isErr := call(t, cs, "abi_read", map[string]any{"path": "widgets.list", "world": "w", "args": []any{map[string]any{"world": "w"}}}); isErr {
		t.Fatal(got)
	}
	if len(h.evals) != 1 {
		t.Fatal(h.evals)
	}
	for _, p := range []string{"widgets.set", "commands.add", "no.such.get"} {
		if got, isErr := call(t, cs, "abi_read", map[string]any{"path": p, "world": "w"}); !isErr {
			t.Fatalf("abi_read ran %s: %s", p, got)
		}
	}
	got, _ := call(t, cs, "abi_list", map[string]any{"match": "widgets"})
	if !strings.Contains(got, "widgets.list") || strings.Contains(got, "world.control") || !strings.Contains(got, `"apiVersion": "49"`) {
		t.Fatal(got)
	}
	if !ReadOnlyEntry("ui.windows") || ReadOnlyEntry("send") || ReadOnlyEntry("widgets.set") {
		t.Fatal("read-only classification")
	}
}

func TestWidgetPackageAndControlTools(t *testing.T) {
	h, s, log := richServer(t, true)
	cs := connect(t, s)
	got, _ := call(t, cs, "widgets", map[string]any{"world": "@relay/s1"})
	if !strings.Contains(got, "On: matched rule oob Room") || !strings.Contains(got, `"source": "rule"`) {
		t.Fatal(got)
	}
	got, _ = call(t, cs, "package_state", map[string]any{"world": "@relay/s1"})
	if !strings.Contains(got, `"realm": "relay"`) || !strings.Contains(got, `"control"`) || !strings.Contains(got, "attachedViaRelay") {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "control_take", map[string]any{"world": "@relay/s1"}); !strings.Contains(got, `"controlledByThisClient": true`) {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "control", map[string]any{"world": "@relay/s1"}); !strings.Contains(got, `"controlledByThisClient": true`) {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "control_release", map[string]any{"world": "@relay/s1"}); strings.Contains(got, `"controlledByThisClient": true`) {
		t.Fatal(got)
	}
	call(t, cs, "package_enable", map[string]any{"world": "w", "id": "waypointmu/room-inventory"})
	call(t, cs, "package_disable", map[string]any{"world": "w", "id": "waypointmu/room-inventory"})
	call(t, cs, "package_enable", map[string]any{"id": "waypointmu/room-inventory", "everywhere": true})
	call(t, cs, "package_restore", map[string]any{"id": "waypointmu/room-inventory"})
	want := []string{"activate waypointmu/room-inventory w", "deactivate waypointmu/room-inventory w", "global-on waypointmu/room-inventory ", "restore waypointmu/room-inventory "}
	if strings.Join(h.ops, "|") != strings.Join(want, "|") {
		t.Fatal(h.ops)
	}
	if got, isErr := call(t, cs, "package_enable", map[string]any{"id": "x"}); !isErr || !strings.Contains(got, "give the world") {
		t.Fatal(got)
	}
	if got, isErr := call(t, cs, "package_enable", map[string]any{"world": "w", "id": "nope"}); !isErr || !strings.Contains(got, "no such package") {
		t.Fatal(got)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), " ACT package_enable ") || !strings.Contains(string(b), " ACT control_take ") {
		t.Fatal(string(b))
	}
}

func TestRelayWorldFramesCarryTheirRelay(t *testing.T) {
	h, s, _ := richServer(t, false)
	tap := h.hub.Relay("@relay/s1", "home")
	cs := connect(t, s)
	tap.GMCP("Room.Info", []byte(`{"name":"Hall","apiToken":"zzz"}`))
	tap.Line("You are in the hall.", false)
	got, isErr := call(t, cs, "traffic", map[string]any{"world": "@relay/s1"})
	if isErr || !strings.Contains(got, `"via": "home"`) || !strings.Contains(got, "Room.Info") || !strings.Contains(got, `"seq"`) {
		t.Fatal(isErr, got)
	}
	got, _ = call(t, cs, "network", map[string]any{"world": "@relay/s1"})
	if !strings.Contains(got, "via home") || !strings.Contains(got, "Room.Info") {
		t.Fatal(got)
	}
	// a world named by something else than its tab says which sessions hold frames
	got, _ = call(t, cs, "traffic", map[string]any{"world": "w"})
	if !strings.Contains(got, "framesBySession") || !strings.Contains(got, "@relay/s1") {
		t.Fatal(got)
	}
}
