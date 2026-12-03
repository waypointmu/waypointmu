// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

const inventoryDoc = "../../../docs/design/14-mudlet-functions.md"

// TestInventoryStatus checks the inventory against what the layer installs: every phase-1
// function is a real wrapper, every other one a stub that raises an error.
func TestInventoryStatus(t *testing.T) {
	_, m, _ := newTestLayer(t)
	seen := map[string]bool{}
	for _, f := range inventory {
		if seen[f.name] {
			t.Errorf("%s listed twice", f.name)
		}
		seen[f.name] = true
		switch {
		case (f.status == phase1 || f.status == phase2 || f.status == pkgs) && m.stubs[f.name]:
			t.Errorf("%s is %s but only stubbed", f.name, f.status)
		case f.status != phase1 && f.status != phase2 && f.status != pkgs && !m.stubs[f.name]:
			t.Errorf("%s is %s but the layer implements it: mark it phase 2", f.name, f.status)
		}
	}
	// Every stub raises a clear error.
	for _, name := range []string{"addRoom", "spawn", "mmcp.chatAll", "setDiscordState"} {
		code := fmt.Sprintf("return pcall(%s)", name)
		fn, err := m.L.LoadString(code)
		if err != nil {
			t.Fatal(err)
		}
		fn.Env = m.env
		m.L.Push(fn)
		m.L.Call(0, 2)
		ok, msg := m.L.Get(-2), m.L.Get(-1).String()
		m.L.Pop(2)
		if ok != glua.LFalse || !strings.Contains(msg, name) || !strings.Contains(msg, "WaypointMU") {
			t.Errorf("%s: want a clear error, got %v %q", name, ok, msg)
		}
	}
}

// TestInventoryDoc keeps the inventory table in docs/design/14-mudlet-functions.md in step with
// inventory_data.go (-update rewrites it).
func TestInventoryDoc(t *testing.T) {
	doc, err := os.ReadFile(inventoryDoc)
	if err != nil {
		t.Fatal(err)
	}
	const begin, end = "<!-- inventory:begin -->\n", "<!-- inventory:end -->"
	s := string(doc)
	i, j := strings.Index(s, begin), strings.Index(s, end)
	if i < 0 || j < i {
		t.Fatalf("%s: inventory markers missing", inventoryDoc)
	}
	want := s[:i+len(begin)] + inventoryTable() + s[j:]
	if want == s {
		return
	}
	if *update {
		if err := os.WriteFile(inventoryDoc, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Errorf("%s is out of date: run go test ./lang/lua/mudlet -run TestInventoryDoc -update", inventoryDoc)
}

func inventoryTable() string {
	rows := append([]fn(nil), inventory...)
	sort.SliceStable(rows, func(a, b int) bool {
		if rows[a].status != rows[b].status {
			return rows[a].status < rows[b].status
		}
		return strings.ToLower(rows[a].name) < strings.ToLower(rows[b].name)
	})
	p1, p2, pk, lt, nv := inventoryCounts()
	var b strings.Builder
	fmt.Fprintf(&b, "%d functions: %d phase 1, %d phase 2, %d with packages, %d later, %d never.\n\n", len(rows), p1, p2, pk, lt, nv)
	b.WriteString("| Function | Mudlet source | Status | Client API it maps to |\n|---|---|---|---|\n")
	for _, f := range rows {
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", f.name, f.source, f.status, strings.ReplaceAll(f.api, "|", "\\|"))
	}
	return b.String()
}
