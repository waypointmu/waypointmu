package engine

import (
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/gtfparser"
)

// A set through the bus, and a change made by TinyFugue's own /wrap, both reach a subscriber.
func TestVarBusSubscribeAndSet(t *testing.T) {
	e, _ := newEngine(t)
	var mu sync.Mutex
	var got []string
	sub := e.VarSubscribe("wrapsize", func(name, value string) {
		mu.Lock()
		got = append(got, name+"="+value)
		mu.Unlock()
	})
	defer e.Unsubscribe(sub)

	if err := e.VarSet("wrapsize", "130"); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.VarGet("wrapsize"); v != "130" {
		t.Fatalf("VarGet after set = %q, want 130", v)
	}
	_ = e.Do(func() { e.in.Exec("/wrap 140") })
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) >= 2
	})
	mu.Lock()
	defer mu.Unlock()
	if got[0] != "wrapsize=130" || got[len(got)-1] != "wrapsize=140" {
		t.Fatalf("changes %v, want wrapsize=130 then wrapsize=140", got)
	}
}

// A refused set (an enum given a value outside its list) is an error, not a silent change.
func TestVarBusRefusesBadEnum(t *testing.T) {
	e, _ := newEngine(t)
	if err := e.VarSet("wrap", "sideways"); err == nil {
		t.Fatal("setting wrap to a value outside its list did not fail")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the subscriber")
}

// collect gathers the events of one watch, safely across the engine loop and the test.
type collect struct {
	mu  sync.Mutex
	evs []ItemEvent
}

func (c *collect) add(ev ItemEvent) { c.mu.Lock(); c.evs = append(c.evs, ev); c.mu.Unlock() }
func (c *collect) n() int           { c.mu.Lock(); defer c.mu.Unlock(); return len(c.evs) }
func (c *collect) at(i int) ItemEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.evs[i]
}

// A global item is typed by its content, a watch on its topic gets typed old and new values, and a
// declared kind refuses a value of another kind.
func TestGlobalItemTypedWatch(t *testing.T) {
	e, _ := newEngine(t)
	var c collect
	defer e.Unsubscribe(e.Watch("var.wrapsize", c.add))

	if err := e.GlobalSet("wrapsize", VarInt(130)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return c.n() >= 1 })
	ev := c.at(0)
	if ev.Topic != "var.wrapsize" || ev.Value != VarInt(130) {
		t.Fatalf("event %+v, want var.wrapsize = int 130", ev)
	}
	if v, ok := e.GlobalGet("wrapsize"); !ok || v != VarInt(130) {
		t.Fatalf("GlobalGet = %+v, %v", v, ok)
	}

	e.Declare("var.wrapsize", KindInt)
	if err := e.GlobalSet("wrapsize", VarString("wide")); err == nil {
		t.Fatal("a string was accepted by an int item")
	}
}

// A world item is stored under the world's canonical key, a set to the same value tells no one, a
// null clears it, and a declared kind is enforced.
func TestWorldItems(t *testing.T) {
	e, _ := newEngine(t)
	var c collect
	defer e.Unsubscribe(e.Watch("world.trek.var.*", c.add))

	if err := e.WorldSet("trek", "hp", VarInt(5)); err != nil {
		t.Fatal(err)
	}
	if err := e.WorldSet("trek", "hp", VarInt(5)); err != nil { // the same value: no event
		t.Fatal(err)
	}
	if err := e.WorldSet("trek", "hp", VarInt(4)); err != nil {
		t.Fatal(err)
	}
	if err := e.WorldSet("trek", "hp", VarNull()); err != nil { // clears it
		t.Fatal(err)
	}
	waitFor(t, func() bool { return c.n() >= 3 })
	if c.n() != 3 {
		t.Fatalf("%d events, want 3 (set, change, clear)", c.n())
	}
	if ev := c.at(1); ev.Topic != "world.trek.var.hp" || ev.World != "trek" || ev.Old != VarInt(5) || ev.Value != VarInt(4) {
		t.Fatalf("change event %+v", ev)
	}
	if ev := c.at(2); ev.Value.Kind != KindNull || ev.Old != VarInt(4) {
		t.Fatalf("clear event %+v", ev)
	}
	if _, ok := e.WorldGet("trek", "hp"); ok {
		t.Fatal("hp is still set after the clear")
	}

	e.Declare("world.trek.var.name", KindString)
	if err := e.WorldSet("trek", "name", VarInt(1)); err == nil {
		t.Fatal("an int was accepted by a string item")
	}
}

// A relay-held world is named by the same key whatever it is called: set by its defined name, read by its key.
func TestWorldItemsUseTheResolvedKey(t *testing.T) {
	e, _ := newEngine(t)
	const key = "trek.example:4201 @sq"
	_ = e.Do(func() {
		e.att.worlds = map[string]*attWorld{key: {key: key, window: "@sq/7", open: true}}
		e.att.byWin = map[string]string{"@sq/7": key}
		e.in.DefineWorld(gtfparser.WorldInfo{Name: "trek", Host: "trek.example", Port: "4201"})
	})
	var c collect
	defer e.Unsubscribe(e.Watch("world.*", c.add))

	if err := e.WorldSet("trek", "hp", VarInt(9)); err != nil {
		t.Fatal(err)
	}
	if v, ok := e.WorldGet(key, "hp"); !ok || v != VarInt(9) {
		t.Fatalf("read by key = %+v, %v; want int 9", v, ok)
	}
	waitFor(t, func() bool { return c.n() >= 1 })
	if ev := c.at(0); ev.World != key || ev.Topic != "world."+key+".var.hp" {
		t.Fatalf("event %+v, want the relay key", ev)
	}
}

func TestVarValueRendering(t *testing.T) {
	cases := []struct {
		v    VarValue
		want string
	}{
		{VarInt(130), "130"}, {VarBool(true), "1"}, {VarBool(false), "0"}, {VarReal(1.5), "1.5"},
		{VarString("hi"), "hi"}, {VarNull(), ""},
	}
	for _, c := range cases {
		if got := c.v.String(); got != c.want {
			t.Errorf("%v.String() = %q, want %q", c.v, got, c.want)
		}
	}
	j, err := JSONValue(`{"a":[1,2]}`)
	if err != nil || j.String() != `{"a":[1,2]}` {
		t.Errorf("json value %+v, %v", j, err)
	}
	if _, err := JSONValue(`{nope`); err == nil {
		t.Error("invalid JSON accepted")
	}
	if fromTF("130") != VarInt(130) || fromTF("2.5") != VarReal(2.5) || fromTF("hello") != VarString("hello") {
		t.Error("fromTF typed a variable's text wrongly")
	}
}

// A script's own spellings of true and false, and a number it left as text, resolve to the declared kind;
// text that does not fit is kept as a string and TinyFugue is never refused.
func TestTFTextResolvesToDeclaredKind(t *testing.T) {
	e, _ := newEngine(t)
	e.Declare("var.flag", KindBool)
	e.Declare("var.count", KindInt)
	var c collect
	defer e.Unsubscribe(e.Watch("var.flag", c.add)) // a user variable is watched by its exact name
	defer e.Unsubscribe(e.Watch("var.count", c.add))

	for _, set := range []string{"/set flag=on", "/set flag=off", "/set flag=yes", "/set count=7", "/set count=lots"} {
		_ = e.Do(func() { e.in.Exec(set) })
	}
	waitFor(t, func() bool { return c.n() >= 5 })
	want := []VarValue{VarBool(true), VarBool(false), VarBool(true), VarInt(7), VarString("lots")}
	for i, w := range want {
		if got := c.at(i).Value; got != w {
			t.Errorf("event %d (%s) = %+v, want %+v", i, c.at(i).Topic, got, w)
		}
	}
	if v, _ := e.GlobalGet("flag"); v != VarBool(true) {
		t.Errorf("GlobalGet(flag) = %+v, want true", v)
	}
}

// The interpreter's own types are used without a Declare: wrap is an on/off enum (a boolean) and wrapsize
// an integer, so a script's /wrap off reaches a package as false and a string is refused for wrapsize.
func TestSpecialVariablesAreTypedByTheInterpreter(t *testing.T) {
	e, _ := newEngine(t)
	var c collect
	defer e.Unsubscribe(e.Watch("var.wrap", c.add))

	_ = e.Do(func() { e.in.Exec("/wrap off") })
	waitFor(t, func() bool { return c.n() >= 1 })
	if got := c.at(0).Value; got != VarBool(false) {
		t.Fatalf("/wrap off arrived as %+v, want false", got)
	}
	if err := e.GlobalSet("wrapsize", VarString("wide")); err == nil {
		t.Fatal("a string was accepted by wrapsize, which the interpreter types as an integer")
	}
}

// A prefix watch over the global items sees a user variable nobody named.
func TestPrefixWatchSeesUserVariables(t *testing.T) {
	e, _ := newEngine(t)
	var c collect
	defer e.Unsubscribe(e.Watch("var.*", c.add))

	_ = e.Do(func() { e.in.Exec("/set neverNamedBefore=42") })
	waitFor(t, func() bool {
		for i := 0; i < c.n(); i++ {
			if c.at(i).Name == "neverNamedBefore" {
				return true
			}
		}
		return false
	})
}

// A TinyFugue script can hook a variable change through the engine: the event is on, and the hook
// runs at the moment of the /set.
func TestTFScriptHooksVariableChange(t *testing.T) {
	e, r := newEngine(t)
	_ = e.Do(func() {
		e.in.Exec(`/def -h"VARCHANGE wrapspace *" wsw = /echo wrapspace is now %2`)
		e.in.Exec("/set wrapspace=7")
	})
	eventually(t, r, "hook output", func() bool { return r.has("wrapspace is now 7") })
}
