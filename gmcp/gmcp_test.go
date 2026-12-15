// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type rec struct {
	events []string
	sent   []string
}

func (r *rec) Emit(session, name string, args ...any) {
	s := session + " " + name
	if len(args) > 0 { // the message's name; its body follows and is emitbody_test.go's
		s += " " + args[0].(string)
	}
	r.events = append(r.events, s)
}

func (r *rec) SendGMCP(session string, p []byte) error {
	r.sent = append(r.sent, session+" "+string(p))
	return nil
}

func newState() (*State, *rec) {
	r := &rec{}
	return New(Options{Client: "WaypointMU", Version: "0.1", Emitter: r, Sender: r}), r
}

func get(t *testing.T, s *State, sess, path string) string {
	t.Helper()
	b, ok := s.Get(sess, path)
	if !ok {
		return "<none>"
	}
	return string(b)
}

// Split follows Mudlet's ctelnet rule (07-lua-mudlet.md, "gmcp and sendGMCP"): the first space separates
// unless a newline comes first.
func TestSplit(t *testing.T) {
	for _, c := range []struct{ in, name, data string }{
		{"Core.Ping", "Core.Ping", ""},
		{`Char.Vitals {"hp": 10}`, "Char.Vitals", `{"hp": 10}`},
		{"Client.GUI 39\nhttps://x/y.mpackage", "Client.GUI", "39\nhttps://x/y.mpackage"},
		{"Client.GUI\n39 https://x", "Client.GUI", "39 https://x"},
		{"\xEF\xBB\xBFChar.Name {}", "Char.Name", "{}"},
		{"Bad.\xffName {}", "Bad.�Name", "{}"},
	} {
		n, d := Split([]byte(c.in))
		if n != c.name || string(d) != c.data {
			t.Errorf("Split(%q) = %q, %q; want %q, %q", c.in, n, d, c.name, c.data)
		}
	}
}

func TestDecode(t *testing.T) {
	for _, c := range []struct {
		in, want string
		bad      bool
	}{
		{"", `{}`, false},
		{"   ", `{}`, false},
		{`{"a":1}`, `{"a":1}`, false},
		{"{\"a\":\n1}", `{"a":1}`, false},
		{"\"x\x1by\"", `"x\u001by"`, false},
		{`12345678901234567890`, `12345678901234567890`, false},
		{`[1,2]`, `[1,2]`, false},
		{`not json`, ``, true},
		{`{"a":1} junk`, ``, true},
		{`{"a":`, ``, true},
	} {
		v, err := Decode([]byte(c.in))
		if c.bad {
			if err == nil {
				t.Errorf("Decode(%q) succeeded, want error", c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("Decode(%q): %v", c.in, err)
		}
		b, _ := json.Marshal(v)
		if string(b) != c.want {
			t.Errorf("Decode(%q) = %s, want %s", c.in, b, c.want)
		}
	}
}

// Merge semantics, per 07-lua-mudlet.md "gmcp and sendGMCP" and 03-go-client-api.md "gmcp": a message
// for A.B replaces gmcp.A.B; Char.Status (Mudlet's default merge key) merges one level deep.
func TestMergeSemantics(t *testing.T) {
	type step struct{ payload, path, want string }
	cases := []struct {
		name  string
		steps []step
		merge []string
	}{
		{"replace drops old fields", []step{
			{`Char.Vitals {"hp":10,"sp":5}`, "Char.Vitals", `{"hp":10,"sp":5}`},
			{`Char.Vitals {"hp":9}`, "Char.Vitals", `{"hp":9}`},
		}, nil},
		{"sibling packages untouched", []step{
			{`Char.Vitals {"hp":10}`, "", ``},
			{`Char.Name {"name":"Kirk"}`, "Char", `{"Name":{"name":"Kirk"},"Vitals":{"hp":10}}`},
		}, nil},
		{"Char.Status merges by default", []step{
			{`Char.Status {"level":1,"race":"human"}`, "", ``},
			{`Char.Status {"level":2}`, "Char.Status", `{"level":2,"race":"human"}`},
		}, nil},
		{"merge is one level deep", []step{
			{`Char.Status {"a":{"x":1,"y":2}}`, "", ``},
			{`Char.Status {"a":{"x":3}}`, "Char.Status.a", `{"x":3}`},
		}, nil},
		{"merge of a non-table replaces", []step{
			{`Char.Status {"level":1}`, "", ``},
			{`Char.Status "gone"`, "Char.Status", `"gone"`},
		}, nil},
		{"first message for a merge key is stored as is", []step{
			{`Char.Status {"level":1}`, "Char.Status", `{"level":1}`},
		}, nil},
		{"added merge key", []step{
			{`Room.Info {"num":1,"name":"Bridge"}`, "", ``},
			{`Room.Info {"num":2}`, "Room.Info", `{"name":"Bridge","num":2}`},
		}, []string{"Room.Info"}},
		{"arrays merge by position", []step{
			{`Char.Status [1,2,3]`, "", ``},
			{`Char.Status [9]`, "Char.Status", `[9,2,3]`},
		}, nil},
		{"intermediate scalar becomes a table", []step{
			{`Char 5`, "Char", `5`},
			{`Char.Vitals {"hp":1}`, "Char", `{"Vitals":{"hp":1}}`},
		}, nil},
		{"null removes", []step{
			{`Char.Vitals {"hp":1}`, "", ``},
			{`Char.Vitals null`, "Char.Vitals", `<none>`},
		}, nil},
		{"empty body is an empty table", []step{
			{`Core.Ping`, "Core.Ping", `{}`},
		}, nil},
		{"array elements are 1-based", []step{
			{`Room.Players [{"n":"a"},{"n":"b"}]`, "Room.Players.2.n", `"b"`},
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _ := newState()
			s.AddMergeKeys("w", c.merge...)
			for _, st := range c.steps {
				if _, err := s.Feed("w", []byte(st.payload)); err != nil {
					t.Fatalf("Feed(%q): %v", st.payload, err)
				}
				if st.want != "" {
					if got := get(t, s, "w", st.path); got != st.want {
						t.Errorf("after %q: %s = %s, want %s", st.payload, st.path, got, st.want)
					}
				}
			}
		})
	}
}

// Events: for Char.Vitals Mudlet raises gmcp.Char then gmcp.Char.Vitals, each with "gmcp.Char.Vitals",
// after the update (07-lua-mudlet.md). A message that fails to decode keeps the old value and raises nothing.
func TestEventsPerLevel(t *testing.T) {
	s, r := newState()
	var seen string
	s.o.Emitter = emitFunc(func(sess, name string, args ...any) {
		r.Emit(sess, name, args...)
		if name == "gmcp.Char.Vitals" {
			seen = get(t, s, "w", "Char.Vitals.hp")
		}
	})
	if _, err := s.Feed("w", []byte(`Char.Vitals {"hp":7}`)); err != nil {
		t.Fatal(err)
	}
	want := []string{"w gmcp.Char gmcp.Char.Vitals", "w gmcp.Char.Vitals gmcp.Char.Vitals"}
	if !reflect.DeepEqual(r.events, want) {
		t.Fatalf("events %q, want %q", r.events, want)
	}
	if seen != "7" {
		t.Fatalf("handler read %s before the update", seen)
	}
	r.events = nil
	if _, err := s.Feed("w", []byte(`Char.Vitals {broken`)); err == nil {
		t.Fatal("broken data accepted")
	}
	if len(r.events) != 0 {
		t.Fatalf("events raised for undecodable data: %q", r.events)
	}
	if got := get(t, s, "w", "Char.Vitals.hp"); got != "7" {
		t.Fatalf("old value lost: %s", got)
	}
}

type emitFunc func(session, name string, args ...any)

func (f emitFunc) Emit(session, name string, args ...any) { f(session, name, args...) }

func TestSessionsAreSeparate(t *testing.T) {
	s, _ := newState()
	s.Feed("a", []byte(`Char.Name {"name":"Kirk"}`))
	s.Feed("b", []byte(`Char.Name {"name":"Spock"}`))
	if get(t, s, "a", "Char.Name.name") != `"Kirk"` || get(t, s, "b", "Char.Name.name") != `"Spock"` {
		t.Fatal("sessions share state")
	}
	s.Drop("a")
	if _, ok := s.Get("a", "Char"); ok {
		t.Fatal("dropped session still has state")
	}
}

func TestTreeIsACopy(t *testing.T) {
	s, _ := newState()
	s.Feed("w", []byte(`Char.Vitals {"hp":1}`))
	tr := s.Tree("w")
	tr["Char"].(map[string]any)["Vitals"].(map[string]any)["hp"] = 99
	if get(t, s, "w", "Char.Vitals.hp") != "1" {
		t.Fatal("Tree exposed internal state")
	}
}

func TestTyped(t *testing.T) {
	s, _ := newState()
	s.Feed("w", []byte(`Char.Vitals {"hp":12,"maxhp":20}`))
	v, err := Typed[struct {
		HP    int `json:"hp"`
		MaxHP int `json:"maxhp"`
	}](s, "w", "Char.Vitals")
	if err != nil || v.HP != 12 || v.MaxHP != 20 {
		t.Fatalf("Typed = %+v, %v", v, err)
	}
	var pe *PathError
	if _, err := Typed[int](s, "w", "Char.Nope"); !errors.As(err, &pe) {
		t.Fatalf("missing path: %v", err)
	}
}

func TestEnableSendsHelloAndSupports(t *testing.T) {
	s, r := newState()
	s.RegisterSupports("engine", "Char 1", "Room 1")
	s.AddSupports("w", "Comm.Channel 1")
	if err := s.Enable("w"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`w Core.Hello {"client":"WaypointMU","version":"0.1"}`,
		`w Core.Supports.Set ["Char 1","Room 1","Comm.Channel 1"]`,
	}
	if !reflect.DeepEqual(r.sent, want) {
		t.Fatalf("sent %q\nwant %q", r.sent, want)
	}
	if r.events[len(r.events)-1] != "w gmcp.enabled" {
		t.Fatalf("no gmcp.enabled: %q", r.events)
	}
}

// A held entry is advertised only while an owner holds it for that world.
func TestHeldSupportsLifecycle(t *testing.T) {
	s, r := newState()
	s.RegisterSupports("engine", "Char 1")
	s.Enable("w")
	r.sent = nil
	if err := s.AddSupportsAs("w", "feature", "Extra 2"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddSupportsAs("w", "other", "Extra 2"); err != nil { // second holder: nothing new to send
		t.Fatal(err)
	}
	s.RemoveSupportsAs("w", "feature", "Extra 2") // still held by "other"
	s.RemoveSupportsAs("w", "other", "Extra 2")
	want := []string{`w Core.Supports.Add ["Extra 2"]`, `w Core.Supports.Remove ["Extra"]`}
	if !reflect.DeepEqual(r.sent, want) {
		t.Fatalf("sent %q\nwant %q", r.sent, want)
	}
	if got := s.Supports("w"); !reflect.DeepEqual(got, []string{"Char 1"}) {
		t.Fatalf("Supports = %q", got)
	}
	if s.Supports("other-world") == nil || len(s.Supports("other-world")) != 1 {
		t.Fatal("the gate leaked to another world")
	}
}

func TestSupportsBeforeEnableAreNotSent(t *testing.T) {
	s, r := newState()
	s.AddSupportsAs("w", "feature", "Extra 2")
	if len(r.sent) != 0 {
		t.Fatalf("sent before GMCP was negotiated: %q", r.sent)
	}
	s.Enable("w")
	if !strings.Contains(r.sent[1], `"Extra 2"`) {
		t.Fatalf("Set lacks the gate: %q", r.sent[1])
	}
}

func TestGlobalRegistrationReachesEnabledSessions(t *testing.T) {
	s, r := newState()
	s.Enable("a")
	s.AddSupports("a", "Char 1")
	r.sent = nil
	s.RegisterSupports("lua", "Char 1", "IRE.Rift 1") // "Char 1" already advertised on a
	s.UnregisterSupports("lua", "Char 1")             // still held by the session
	want := []string{`a Core.Supports.Add ["IRE.Rift 1"]`}
	if !reflect.DeepEqual(r.sent, want) {
		t.Fatalf("sent %q, want %q", r.sent, want)
	}
}

func TestSendRules(t *testing.T) {
	s, r := newState()
	if err := s.Send("w", "Char.Skills.Get", map[string]string{"group": "x"}); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("send before enable: %v", err)
	}
	s.Enable("w")
	r.sent = nil
	for _, bad := range []string{"", "Two Words", ".Lead", "Trail.", "Dou..ble"} {
		if err := s.Send("w", bad, nil); !errors.Is(err, ErrBadName) {
			t.Errorf("Send(%q) = %v", bad, err)
		}
	}
	if err := s.Send("w", "Core.Ping", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Send("w", "Char.Skills.Get", json.RawMessage(`{"group":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Send("w", "X.Y", json.RawMessage(`{bad`)); err == nil {
		t.Fatal("invalid raw JSON sent")
	}
	if err := s.SendRaw("w", "Comm.Channel.Players"); err != nil {
		t.Fatal(err)
	}
	s.Disable("w")
	if err := s.Send("w", "Core.Ping", nil); !errors.Is(err, ErrNotEnabled) {
		t.Fatal("sent after disable")
	}
	want := []string{"w Core.Ping", `w Char.Skills.Get {"group":"x"}`, "w Comm.Channel.Players"}
	if !reflect.DeepEqual(r.sent, want) {
		t.Fatalf("sent %q\nwant %q", r.sent, want)
	}
	if r.events[len(r.events)-1] != "w gmcp.disabled" {
		t.Fatalf("no gmcp.disabled: %q", r.events)
	}
}

func TestClaims(t *testing.T) {
	s, r := newState()
	var got []Message
	release, err := s.Claim("Feed", func(m Message) {
		got = append(got, m)
		if v := get(t, s, m.Session, m.Package); v != string(m.Data) {
			t.Errorf("handler ran before the update: %s vs %s", v, m.Data)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim("Feed.Screen", func(Message) {}); !errors.Is(err, ErrClaimed) {
		t.Fatalf("overlapping claim: %v", err)
	}
	if _, err := s.Claim("Feed", func(Message) {}); !errors.Is(err, ErrClaimed) {
		t.Fatalf("duplicate claim: %v", err)
	}
	if _, err := s.Claim("FeedX", func(Message) {}); err != nil {
		t.Fatalf("FeedX is a different namespace: %v", err)
	}
	s.Feed("w", []byte(`Feed.Server {"n":[2]}`))
	s.Feed("w", []byte(`Char.Vitals {"hp":1}`))
	s.Feed("w", []byte(`FeedX.Thing {}`))
	if len(got) != 1 || got[0].Package != "Feed.Server" || string(got[0].Data) != `{"n":[2]}` {
		t.Fatalf("claimed messages: %+v", got)
	}
	if !strings.Contains(strings.Join(r.events, "|"), "gmcp.Feed.Server") {
		t.Fatal("a claimed message must still raise its events")
	}
	release()
	if _, err := s.Claim("Feed.Screen", func(Message) {}); err != nil {
		t.Fatalf("claim after release: %v", err)
	}
}

func TestCovers(t *testing.T) {
	for _, c := range []struct {
		p, pkg string
		want   bool
	}{
		{"Feed", "Feed", true}, {"Feed", "Feed.Screen.Set", true}, {"Feed", "FeedX", false},
		{"Char.Vitals", "Char", false}, {"Char", "Char.Vitals", true},
	} {
		if got := Covers(c.p, c.pkg); got != c.want {
			t.Errorf("Covers(%q,%q) = %v", c.p, c.pkg, got)
		}
	}
}

func TestMalformedInput(t *testing.T) {
	s, r := newState()
	for _, p := range []string{"", " {}", "\n{}"} {
		if _, err := s.Feed("w", []byte(p)); !errors.Is(err, ErrBadName) {
			t.Errorf("Feed(%q) = %v, want ErrBadName", p, err)
		}
	}
	if len(r.events) != 0 {
		t.Fatalf("events for malformed input: %q", r.events)
	}
}

func TestClaimSessionIsPerSession(t *testing.T) {
	s := New(Options{})
	var a, b []string
	ra, err := s.ClaimSession("a", "Feed", func(m Message) { a = append(a, m.Package) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimSession("b", "Feed", func(m Message) { b = append(b, m.Package) }); err != nil {
		t.Fatalf("another session may claim the same namespace: %v", err)
	}
	if _, err := s.ClaimSession("a", "Feed.Scope", func(Message) {}); err != ErrClaimed {
		t.Fatalf("overlap within a session: %v", err)
	}
	_, _ = s.Feed("a", []byte(`Feed.Server {"n":[2]}`))
	_, _ = s.Feed("b", []byte(`Feed.Scope {"rev":1}`))
	if len(a) != 1 || a[0] != "Feed.Server" || len(b) != 1 || b[0] != "Feed.Scope" {
		t.Fatalf("a=%v b=%v", a, b)
	}
	ra()
	_, _ = s.Feed("a", []byte(`Feed.Server {}`))
	if len(a) != 1 {
		t.Fatalf("released claim still called: %v", a)
	}
}
