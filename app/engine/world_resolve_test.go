package engine

import (
	"testing"

	"github.com/waypointmu/gtfparser"
)

// A world held by a relay must resolve by every name it goes by: the name the user defined it
// under, its relay key, its relay tab, and the current-world default.
func TestResolveWorldRelayNames(t *testing.T) {
	e, _ := newEngine(t)
	const key, tab = "trek.example:4201 @sq", "@sq/7"
	_ = e.Do(func() {
		e.att.worlds = map[string]*attWorld{key: {key: key, window: tab, open: true}}
		e.att.byWin = map[string]string{tab: key}
		if !e.in.DefineWorld(gtfparser.WorldInfo{Name: "trek", Host: "trek.example", Port: "4201"}) {
			t.Fatal("DefineWorld trek failed")
		}
	})
	cases := []struct {
		name, want string
	}{
		{"trek", key}, // the defined world's name, matched by its host and port
		{key, key},    // the relay key itself
		{tab, key},    // the relay tab
		{"Trek", key}, // world names are case-insensitive
	}
	for _, c := range cases {
		_ = e.Do(func() {
			ref, ok := e.resolveWorld(c.name)
			if !ok || ref.attach == nil || ref.attach.key != c.want {
				t.Errorf("resolveWorld(%q) = %+v, %v; want relay world %q", c.name, ref, ok, c.want)
			}
		})
	}
	_ = e.Do(func() {
		e.in.SetCurrentWorld("trek")
		if ref, ok := e.resolveWorld(""); !ok || ref.attach == nil || ref.attach.key != key {
			t.Errorf("current world trek: resolveWorld(\"\") = %+v, %v", ref, ok)
		}
		e.in.SetCurrentWorld("")
		if _, ok := e.resolveWorld("nosuchworld"); ok {
			t.Error("an unknown name resolved")
		}
	})
}

// Two relays holding the same address: the open one wins, whatever the map order.
func TestResolveWorldPrefersOpenRelay(t *testing.T) {
	e, _ := newEngine(t)
	const shut, open = "trek.example:4201 @aa", "trek.example:4201 @zz"
	_ = e.Do(func() {
		e.att.worlds = map[string]*attWorld{
			shut: {key: shut, window: "@aa/1", open: false},
			open: {key: open, window: "@zz/1", open: true},
		}
		e.in.DefineWorld(gtfparser.WorldInfo{Name: "trek", Host: "trek.example", Port: "4201"})
		if ref, ok := e.resolveWorld("trek"); !ok || ref.attach == nil || ref.attach.key != open {
			t.Errorf("resolveWorld(trek) = %+v, %v; want the open relay %q", ref, ok, open)
		}
	})
}
