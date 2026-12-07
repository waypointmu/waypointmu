// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The vectors shared with cairn's reader: cairn-lua beside this checkout, or $CAIRN_LUA.
func vectors(t *testing.T) string {
	dir := os.Getenv("CAIRN_LUA")
	if dir == "" {
		dir = filepath.Join("..", "..", "..", "cairn-lua")
	}
	dir = filepath.Join(dir, "tests", "vectors", "mudart")
	if _, err := os.Stat(filepath.Join(dir, "index.txt")); err != nil {
		t.Skip("no shared vectors: set CAIRN_LUA")
	}
	return dir
}

// same compares as the Lua test does: numbers within 1e-6; an empty object is an empty list.
func same(t *testing.T, path string, got, want any) {
	t.Helper()
	empty := func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			return len(x) == 0
		case []any:
			return len(x) == 0
		}
		return false
	}
	switch w := want.(type) {
	case float64:
		if g, ok := got.(float64); !ok || math.Abs(g-w) > 1e-6 {
			t.Errorf("%s: %v is not %v", path, got, w)
		}
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			if !empty(got) || !empty(want) {
				t.Errorf("%s: %v is not %v", path, got, want)
			}
			return
		}
		for k := range w {
			same(t, path+"."+k, g[k], w[k])
		}
		for k := range g {
			if _, ok := w[k]; !ok {
				t.Errorf("%s.%s is extra: %v", path, k, g[k])
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok && empty(got) && empty(want) {
			return
		}
		if !ok || len(g) != len(w) {
			t.Errorf("%s: %v is not %v", path, got, w)
			return
		}
		for i := range w {
			same(t, path, g[i], w[i])
		}
	default:
		if got != want {
			t.Errorf("%s: %v is not %v", path, got, want)
		}
	}
}

func TestSharedVectors(t *testing.T) {
	dir := vectors(t)
	index, err := os.ReadFile(filepath.Join(dir, "index.txt"))
	if err != nil {
		t.Fatal(err)
	}
	more, err := os.ReadFile(filepath.Join(dir, "index-0.2.txt"))
	if err != nil {
		t.Log("no 0.2 vectors")
	}
	for _, name := range strings.Fields(string(index) + "\n" + string(more)) {
		b, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Mudart json.RawMessage `json:"mudart"`
			State  State           `json:"state"`
			Expect any             `json:"expect"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		d, err := Read(c.Mudart)
		if err != nil {
			t.Fatal(name, err)
		}
		f, err := d.Frame(c.State)
		if err != nil {
			t.Fatal(name, err)
		}
		out, _ := json.Marshal(f)
		var got any
		_ = json.Unmarshal(out, &got)
		same(t, name, got, c.Expect)
	}
	b, err := os.ReadFile(filepath.Join(dir, "bridge.mudart"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := Read(b)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := d.Frame(State{}); err != nil || len(f.Layers) <= 20 || f.Boxes["textport"] == nil {
		t.Fatal("bridge", err)
	}
}

func TestRefused(t *testing.T) {
	for _, bad := range []string{"nonsense", "{}", `{"format":2}`, `{"format":1,"viewBox":[0,0,0,0],"layers":[]}`,
		`{"format":1,"viewBox":[0,0,1,1],"layers":[{"id":null,"svg":"x"}]}`,
		`{"format":1,"viewBox":[0,0,1,1],"layers":[{"id":"a","box":[0,0,1,1]}]}`,
		`{"format":1,"viewBox":[0,0,1,1],"layers":[{"id":"a","box":[0,0,1,1],"svg":"","parent":"b"},{"id":"b","box":[0,0,1,1],"svg":"","parent":"a"}]}`} {
		if _, err := Read([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
