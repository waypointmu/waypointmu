// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"encoding/json"
	"strings"
	"testing"
)

type scoped struct {
	ID    string `json:"id,omitempty"`
	Scope Scopes `json:"scope,omitempty"`
}

// A manifest's scope is one string or a list (docs/design/25 2.1).
func TestScopes(t *testing.T) {
	for _, c := range []struct {
		in, def, norm string
		bad           bool
	}{
		{`{}`, "world", "world", false},
		{`{"scope": "global"}`, "world", "global", false},
		{`{"scope": "World"}`, "global", "world", false},
		{`{"scope": ["global", "world"]}`, "world", "global,world", false},
		{`{"scope": ["world", "world"]}`, "world", "", true},
		{`{"scope": "everywhere"}`, "world", "", true},
		{`{"scope": 3}`, "world", "", true},
	} {
		var m scoped
		if err := json.Unmarshal([]byte(c.in), &m); err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if err := m.Scope.Check(); (err != nil) != c.bad {
			t.Errorf("%s: Check %v", c.in, err)
			continue
		}
		if c.bad {
			continue
		}
		if got := strings.Join(m.Scope.Norm(c.def), ","); got != c.norm {
			t.Errorf("%s: %s", c.in, got)
		}
		if m.Scope.Default(c.def) != strings.Split(c.norm, ",")[0] || !m.Scope.Has(strings.Split(c.norm, ",")[0], c.def) {
			t.Errorf("%s: default", c.in)
		}
	}
	b, _ := json.Marshal(scoped{ID: "a", Scope: Scopes{"world"}})
	if !strings.Contains(string(b), `"scope":"world"`) {
		t.Errorf("one scope: %s", b)
	}
	b, _ = json.Marshal(scoped{ID: "a", Scope: Scopes{"global", "world"}})
	if !strings.Contains(string(b), `"scope":["global","world"]`) {
		t.Errorf("list: %s", b)
	}
	b, _ = json.Marshal(scoped{ID: "a"})
	if strings.Contains(string(b), "scope") {
		t.Errorf("empty: %s", b)
	}
}
