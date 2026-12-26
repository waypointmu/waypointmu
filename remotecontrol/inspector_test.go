// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/statetree"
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
	return WidgetReport{World: world, Widgets: []WidgetState{{ID: "room-inventory", Package: "c/waypointmu/room-inventory", Enabled: true, Source: "rule",
		Label: "On: matched rule oob Room (Room.Info)", Windows: []WidgetWindow{{ID: "ri", Visible: true, Region: "right"}}}}}, nil
}

func (h *richHost) PackageReport(world string) (PackageReport, error) {
	return PackageReport{World: world, AttachedTo: "home", Packages: []PackageRow{{ID: "c/waypointmu/room-inventory", Kind: "world", Shipped: true,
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
	call(t, cs, "package_enable", map[string]any{"world": "w", "id": "c/waypointmu/room-inventory"})
	call(t, cs, "package_disable", map[string]any{"world": "w", "id": "c/waypointmu/room-inventory"})
	if got, isErr := call(t, cs, "package_enable", map[string]any{"id": "c/waypointmu/room-inventory", "everywhere": true}); !isErr || !strings.Contains(got, "did not approve") {
		t.Fatal("client-wide without a way to ask the person:", got)
	}
	call(t, cs, "package_restore", map[string]any{"id": "c/waypointmu/room-inventory"})
	want := []string{"activate c/waypointmu/room-inventory w", "deactivate c/waypointmu/room-inventory w", "restore c/waypointmu/room-inventory "}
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

func (h *richHost) ShellLogs(_ context.Context, since int64, limit int, level string) ([]ShellLog, error) {
	return []ShellLog{
		{Seq: 1, T: time.Now().Add(-time.Hour).UnixMilli(), Level: "error", Kind: "uncaught", Text: "old failure"},
		{Seq: 2, T: time.Now().UnixMilli(), Level: "error", Kind: "console.error", Text: "TypeError: x is undefined", Stack: "at WidgetSpace (a.tsx:1)"},
		{Seq: 3, T: time.Now().UnixMilli(), Level: "warn", Kind: "console.warn", Text: "key warning"},
	}, nil
}

func (h *richHost) ScreenshotRegion(_ context.Context, selector string, _ func(string) string) (Shot, error) {
	return Shot{Text: "picture of " + selector}, nil
}

func TestLogsFilterByPackageSinceAndSource(t *testing.T) {
	h, s, _ := richServer(t, false)
	now := time.Now()
	h.hub.Log(devtools.LogEntry{T: now.Add(-2 * time.Hour).UnixMilli(), Level: "error", Source: "lua", Owner: "c/waypointmu/chat", Text: "old chat failure"})
	h.hub.Log(devtools.LogEntry{T: now.UnixMilli(), Level: "error", Source: "js", Owner: "c/waypointmu/room-inventory", Text: "ri failed hunter22"})
	h.hub.Log(devtools.LogEntry{T: now.UnixMilli(), Level: "warn", Source: "lua", Owner: "c/waypointmu/chat", Text: "chat warns"})
	cs := connect(t, s)
	all, _ := call(t, cs, "logs", map[string]any{})
	if !strings.Contains(all, "old chat failure") || !strings.Contains(all, "TypeError: x is undefined") || !strings.Contains(all, "shell console.error") {
		t.Fatal(all)
	}
	if strings.Contains(all, "hunter22") {
		t.Fatal("a password in the log")
	}
	pkg, _ := call(t, cs, "logs", map[string]any{"package": "room-inventory"})
	if !strings.Contains(pkg, "ri failed") || strings.Contains(pkg, "chat") || strings.Contains(pkg, "shell") {
		t.Fatal(pkg)
	}
	recent, _ := call(t, cs, "logs", map[string]any{"since": "10m"})
	if strings.Contains(recent, "old chat failure") || strings.Contains(recent, "old failure") || !strings.Contains(recent, "chat warns") {
		t.Fatal(recent)
	}
	if got, _ := call(t, cs, "logs", map[string]any{"since": now.Add(-time.Minute).Format(time.RFC3339), "level": "warn"}); !strings.Contains(got, "chat warns") {
		t.Fatal(got)
	}
	shell, _ := call(t, cs, "logs", map[string]any{"source": "shell"})
	if !strings.Contains(shell, "shell console.error") || strings.Contains(shell, "chat") || !strings.Contains(shell, "a.tsx:1") {
		t.Fatal(shell)
	}
	lua, _ := call(t, cs, "logs", map[string]any{"source": "lua", "level": "error"})
	if !strings.Contains(lua, "old chat failure") || strings.Contains(lua, "ri failed") || strings.Contains(lua, "chat warns") {
		t.Fatal(lua)
	}
	if got, isErr := call(t, cs, "logs", map[string]any{"since": "tomorrowish"}); !isErr || !strings.Contains(got, "since:") {
		t.Fatal(got)
	}
}

func TestScreenshotOfOneElement(t *testing.T) {
	_, s, _ := richServer(t, false)
	cs := connect(t, s)
	if got, _ := call(t, cs, "screenshot", map[string]any{"selector": "[data-region=right]"}); got != "picture of [data-region=right]" {
		t.Fatal(got)
	}
	if got, _ := call(t, cs, "screenshot", map[string]any{}); got != "screen" {
		t.Fatal(got)
	}
}

type stateHost struct {
	richHost
	reg  *statetree.Registry
	vars map[string]string
}

func (h *stateHost) State() *statetree.Registry { return h.reg }
func (h *stateHost) SetVar(scope, world, name, value string) error {
	if scope != "tf" && scope != "settings" {
		return errors.New("scope")
	}
	h.vars[scope+"/"+world+"/"+name] = value
	return nil
}

func TestStateSurfacesAndVarsTools(t *testing.T) {
	h := &stateHost{richHost: richHost{fakeHost: fakeHost{hub: devtools.NewHub(devtools.Options{})}}, reg: statetree.New(), vars: map[string]string{}}
	h.reg.Register("worlds/*/windows", "w", func(c *statetree.Call) (any, error) {
		return []any{map[string]any{"id": "chat", "owner": "pkg:c/waypointmu/chat", "dock": "right", "visible": false, "token": "t"}}, nil
	})
	h.reg.Register("worlds/*/slots", "s", func(*statetree.Call) (any, error) { return []any{map[string]any{"slot": "input.above", "id": "bar"}}, nil })
	h.reg.Register("vars/tf", "tf", func(*statetree.Call) (any, error) { return map[string]string{"wrap": "on", "password": "pw"}, nil })
	h.reg.Register("vars/tf/*", "one", func(c *statetree.Call) (any, error) { return "v-" + c.Param(0), nil })
	h.reg.Register("worlds/*/settings", "set", func(*statetree.Call) (any, error) { return map[string]string{"reducedMotion": "on"}, nil })
	s := Start(config(t, h, Options{Inspect: true, Act: true}))
	t.Cleanup(s.Close)
	cs := connect(t, s)

	top, _ := call(t, cs, "state", map[string]any{})
	if !strings.Contains(top, "providers") || !strings.Contains(top, "worlds/*/windows") {
		t.Fatal(top)
	}
	got, _ := call(t, cs, "state", map[string]any{"path": "worlds/w/windows/chat/dock"})
	if !strings.Contains(got, `"right"`) {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "state", map[string]any{"path": "worlds/w/windows"}); strings.Contains(got, `"t"`) && !strings.Contains(got, "[redacted]") || !strings.Contains(got, "version") {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "state", map[string]any{"path": "worlds/w", "list": true}); !strings.Contains(got, "windows") || !strings.Contains(got, "settings") {
		t.Fatal(got)
	}
	if got, isErr := call(t, cs, "state", map[string]any{"path": "nowhere"}); !isErr || !strings.Contains(got, "no state at") {
		t.Fatal(got)
	}
	got, _ = call(t, cs, "surfaces", map[string]any{"world": "w"})
	if !strings.Contains(got, `"visible": false`) || !strings.Contains(got, "input.above") || !strings.Contains(got, "pkg:c/waypointmu/chat") {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "vars", map[string]any{"scope": "tf"}); !strings.Contains(got, `"wrap": "on"`) || strings.Contains(got, `"pw"`) {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "vars", map[string]any{"scope": "tf", "name": "wrap"}); !strings.Contains(got, "v-wrap") {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "vars", map[string]any{"scope": "settings", "world": "w"}); !strings.Contains(got, "reducedMotion") {
		t.Fatal(got)
	}
	if got, _ = call(t, cs, "vars", map[string]any{}); !strings.Contains(got, "scopes") {
		t.Fatal(got)
	}
	if _, isErr := call(t, cs, "vars", map[string]any{"scope": "nope"}); !isErr {
		t.Fatal("a bad scope")
	}
	if _, isErr := call(t, cs, "vars_set", map[string]any{"scope": "tf", "name": "wrap", "value": "off"}); isErr || h.vars["tf//wrap"] != "off" {
		t.Fatal(h.vars)
	}
	if _, isErr := call(t, cs, "vars_set", map[string]any{"scope": "settings", "world": "w", "name": "x", "value": "y"}); isErr || h.vars["settings/w/x"] != "y" {
		t.Fatal(h.vars)
	}
	if _, isErr := call(t, cs, "vars_set", map[string]any{"scope": "tf", "name": " ", "value": "y"}); !isErr {
		t.Fatal("an empty name")
	}
	// inspect-only: vars_set is refused
	h2 := &stateHost{richHost: richHost{fakeHost: fakeHost{hub: devtools.NewHub(devtools.Options{})}}, reg: h.reg, vars: map[string]string{}}
	s2 := Start(config(t, h2, Options{Inspect: true}))
	t.Cleanup(s2.Close)
	if got, isErr := call(t, connect(t, s2), "vars_set", map[string]any{"scope": "tf", "name": "a", "value": "b"}); !isErr || !strings.Contains(got, "acting is not allowed") || len(h2.vars) != 0 {
		t.Fatal(got)
	}
}

type approvingHost struct {
	richHost
	answer bool
	asked  []string
}

func (h *approvingHost) Approve(title, text string) bool {
	h.asked = append(h.asked, title)
	return h.answer
}
func (h *approvingHost) ResetRealm(lang, world string) error {
	h.ops = append(h.ops, "reset "+lang+" "+world)
	return nil
}

func TestClientWideEnableAsksThePersonAndEvalCanResetTheRealm(t *testing.T) {
	h := &approvingHost{richHost: richHost{fakeHost: fakeHost{hub: devtools.NewHub(devtools.Options{})}}}
	s := Start(config(t, h, Options{Inspect: true, Act: true}))
	t.Cleanup(s.Close)
	cs := connect(t, s)
	if got, isErr := call(t, cs, "package_enable", map[string]any{"id": "c/waypointmu/x", "everywhere": true}); !isErr || !strings.Contains(got, "did not approve") || len(h.ops) != 0 {
		t.Fatalf("refused without the answer: %v %s %v", isErr, got, h.ops)
	}
	h.answer = true
	if _, isErr := call(t, cs, "package_enable", map[string]any{"id": "c/waypointmu/x", "everywhere": true}); isErr || len(h.ops) != 1 || h.ops[0] != "scope-global c/waypointmu/x " {
		t.Fatalf("%v %v", isErr, h.ops)
	}
	if len(h.asked) != 2 || !strings.Contains(h.asked[0], "client-wide") {
		t.Fatal(h.asked)
	}
	// switching off client-wide needs no approval; one world's switch neither
	call(t, cs, "package_disable", map[string]any{"id": "c/waypointmu/x", "everywhere": true})
	call(t, cs, "package_enable", map[string]any{"id": "c/waypointmu/x", "world": "w"})
	if len(h.asked) != 2 || h.ops[1] != "global-off c/waypointmu/x " || h.ops[2] != "activate c/waypointmu/x w" {
		t.Fatal(h.asked, h.ops)
	}
	h.ops = nil
	call(t, cs, "eval", map[string]any{"lang": "js", "code": "1", "world": "w", "reset": true})
	if len(h.ops) != 1 || h.ops[0] != "reset js w" || len(h.evals) == 0 {
		t.Fatal(h.ops, h.evals)
	}
}
