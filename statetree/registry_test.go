// SPDX-License-Identifier: GPL-3.0-or-later

package statetree

import (
	"errors"
	"strings"
	"testing"
)

func testTree() *Registry {
	r := New()
	r.Register("worlds", "the worlds", func(*Call) (any, error) {
		return map[string]any{"trek": map[string]any{"state": "connected"}, "home": map[string]any{"state": "ended"}}, nil
	})
	r.Register("worlds/*/widgets", "a world's widgets", func(c *Call) (any, error) {
		return []any{map[string]any{"id": "map", "world": c.Param(0), "on": true}, map[string]any{"id": "vitals", "apiKey": "zzz"}}, nil
	})
	r.Register("worlds/*/lines", "paged lines", func(c *Call) (any, error) {
		return map[string]any{"after": c.Int("after", 0), "limit": c.Int("limit", 10)}, nil
	})
	r.Register("client/settings", "settings", func(*Call) (any, error) {
		return map[string]any{"theme": "dark", "relayToken": "secret", "nested": map[string]any{"password": "p", "n": 3}}, nil
	})
	r.Register("broken", "fails", func(*Call) (any, error) { return nil, errors.New("not ready") })
	return r
}

func TestGetResolvesWildcardsAndDescendsIntoValues(t *testing.T) {
	r := testTree()
	v, err := r.Get("worlds/trek/widgets")
	if err != nil || len(v.Value.([]any)) != 2 || v.Version == "" {
		t.Fatalf("%+v %v", v, err)
	}
	// into an array by element id, and into a map by key
	if v, err = r.Get("worlds/trek/widgets/map/world"); err != nil || v.Value != "trek" {
		t.Fatalf("%+v %v", v, err)
	}
	if v, err = r.Get("worlds/home/state"); err != nil || v.Value != "ended" {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err = r.Get("worlds/trek/widgets/nope"); err == nil {
		t.Fatal("a missing member")
	}
	if _, err = r.Get("nothing/here"); err == nil || !strings.Contains(err.Error(), "no state at") {
		t.Fatal(err)
	}
	if _, err = r.Get("broken"); err == nil || err.Error() != "not ready" {
		t.Fatal(err)
	}
	// a query reaches the provider
	if v, _ = r.Get("worlds/trek/lines?after=7&limit=3"); v.Value.(map[string]any)["after"] != float64(7) || v.Value.(map[string]any)["limit"] != float64(3) {
		t.Fatalf("%+v", v)
	}
}

func TestEveryAnswerIsRedactedByName(t *testing.T) {
	r := testTree()
	v, _ := r.Get("client/settings")
	m := v.Value.(map[string]any)
	if m["relayToken"] != Hidden || m["nested"].(map[string]any)["password"] != Hidden || m["theme"] != "dark" || m["nested"].(map[string]any)["n"] != float64(3) {
		t.Fatalf("%+v", m)
	}
	if v, _ = r.Get("worlds/trek/widgets"); v.Value.([]any)[1].(map[string]any)["apiKey"] != Hidden {
		t.Fatal("a secret inside a list")
	}
	// reaching a secret by its own path gives the redacted value too
	if v, _ = r.Get("client/settings/relayToken"); v.Value != Hidden {
		t.Fatalf("%+v", v)
	}
}

func TestListIsDiscoverable(t *testing.T) {
	r := testTree()
	top, err := r.List("")
	names := func(l []Child) string {
		var s []string
		for _, c := range l {
			s = append(s, c.Name+":"+c.Kind)
		}
		return strings.Join(s, ",")
	}
	if err != nil || names(top) != "broken:provider,client:provider,providers:provider,worlds:provider" {
		t.Fatalf("%v %v", names(top), err)
	}
	l, _ := r.List("worlds")
	if names(l) != "home:object,trek:object" {
		t.Fatal(names(l))
	}
	// below a world: the members of its value and the providers registered under it
	l, _ = r.List("worlds/trek")
	if names(l) != "lines:provider,state:value,widgets:provider" {
		t.Fatal(names(l))
	}
	l, _ = r.List("worlds/trek/widgets")
	if names(l) != "map:object,vitals:object" {
		t.Fatal(names(l))
	}
	if _, err = r.List("zzz"); err == nil {
		t.Fatal("listing nothing")
	}
	ps, _ := r.Get("providers")
	if len(ps.Value.([]any)) != 6 {
		t.Fatalf("%+v", ps.Value)
	}
}

func TestWatchFiresOnlyWhenTheValueChanged(t *testing.T) {
	r := New()
	n := 0
	r.Register("counter", "n", func(*Call) (any, error) { return n, nil })
	var seen []float64
	cancel, err := r.Watch("counter", func(v Value) { seen = append(seen, v.Value.(float64)) })
	if err != nil || len(seen) != 1 {
		t.Fatal(err, seen)
	}
	r.Changed("counter") // nothing changed
	n = 5
	r.Changed("other") // not this path
	r.Changed("counter")
	r.Changed("") // everything, but unchanged since
	cancel()
	n = 6
	r.Changed("counter")
	if len(seen) != 2 || seen[1] != 5 {
		t.Fatal(seen)
	}
	if _, err := r.Watch("nothing", func(Value) {}); err == nil {
		t.Fatal("watching nothing")
	}
}

func TestReplacingAProviderAndSizeCap(t *testing.T) {
	r := New()
	r.Register("a", "one", func(*Call) (any, error) { return 1, nil })
	r.Register("/a/", "two", func(*Call) (any, error) { return 2, nil })
	if v, _ := r.Get("a"); v.Value != float64(2) {
		t.Fatal(v)
	}
	r.Register("big", "too big", func(*Call) (any, error) { return strings.Repeat("x", 100), nil })
	r.Register("bigs", "too many", func(*Call) (any, error) {
		l := make([]any, 600000)
		for i := range l {
			l[i] = "yyyyyyyy"
		}
		return l, nil
	})
	if _, err := r.Get("bigs"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatal(err)
	}
}

func TestNamesWithASlashAreEscaped(t *testing.T) {
	r := New()
	r.Register("worlds", "w", func(*Call) (any, error) { return map[string]any{"@home/s1": map[string]any{"state": "up"}}, nil })
	r.Register("worlds/*/x", "x", func(c *Call) (any, error) { return c.Param(0), nil })
	l, _ := r.List("worlds")
	if len(l) != 1 || l[0].Name != "@home%2Fs1" {
		t.Fatalf("%+v", l)
	}
	if v, err := r.Get("worlds/@home%2Fs1/state"); err != nil || v.Value != "up" {
		t.Fatalf("%+v %v", v, err)
	}
	if v, err := r.Get("worlds/@home%2Fs1/x"); err != nil || v.Value != "@home/s1" {
		t.Fatalf("%+v %v", v, err)
	}
}
