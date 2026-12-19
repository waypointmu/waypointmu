package engine

import (
	"sync"
	"testing"
	"time"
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
