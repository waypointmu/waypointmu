// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/resolve"
)

// The resolver's module table is LuaGlobal.lua's list, file for file and in its order.
func TestModuleFilesMatchLuaGlobal(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(testLib, "lua", "LuaGlobal.lua"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	i := strings.Index(body, "local packages = {")
	j := strings.Index(body[i:], "\n}")
	var files []string
	for _, mm := range regexp.MustCompile(`"([^"]+\.lua)"`).FindAllStringSubmatch(body[i:i+j], -1) {
		files = append(files, mm[1])
	}
	var ours []string
	for _, mod := range resolve.Modules {
		ours = append(ours, resolve.ModuleFiles[mod]...)
	}
	if strings.Join(files, " ") != strings.Join(ours, " ") {
		t.Fatalf("LuaGlobal.lua loads\n%v\nthe resolver knows\n%v", files, ours)
	}
}

// planFor resolves module to ours (every other module Mudlet's), with compat holding lib/<module>.lua.
func planFor(t *testing.T, module, src string) func() (*resolve.State, string) {
	compat := filepath.Join(t.TempDir(), "mudlet-compat")
	if src != "" {
		if err := os.MkdirAll(filepath.Join(compat, "lib"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(compat, "lib", module+".lua"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := &resolve.State{ID: "main", Mudlet: true, Modules: map[string]string{}}
	for _, m := range resolve.Modules {
		st.Modules[m] = "mudlet@5.1.2"
	}
	st.Modules[module] = "wpmu@1.0.0"
	return func() (*resolve.State, string) { return st, compat }
}

// A module resolved to ours runs in place of Mudlet's, once, in LuaGlobal.lua's order; the other
// modules are Mudlet's.
func TestLayerLoadsResolvedModules(t *testing.T) {
	_, m, h := newTestLayerWith(t, false, func(o *Options, _ string) {
		o.Modules = planFor(t, "Geyser", `
			oursRan = (oursRan or 0) + 1
			oursSawDB = db ~= nil            -- DB, before Geyser in the order, is loaded
			oursSawGUIUtils = cecho ~= nil   -- GUIUtils, after it, is not yet
			Geyser = { ours = true, Color = { parse = function() return 1, 2, 3 end } }
		`)
	})
	if m.Err() != nil {
		t.Fatal(m.Err())
	}
	if errs := h.errors(); len(errs) > 0 {
		t.Fatalf("errors while loading:\n%s", strings.Join(errs, "\n"))
	}
	if v := m.env.RawGetString("oursRan"); v != glua.LNumber(1) {
		t.Fatalf("ours ran %v times", v)
	}
	if m.env.RawGetString("oursSawDB") != glua.LTrue || m.env.RawGetString("oursSawGUIUtils") != glua.LFalse {
		t.Error("ours did not run at Geyser's place in the order")
	}
	g, ok := m.env.RawGetString("Geyser").(*glua.LTable)
	if !ok || g.RawGetString("ours") != glua.LTrue || g.RawGetString("Label") != glua.LNil {
		t.Fatalf("Geyser is not ours: %v", g)
	}
	for _, name := range []string{"cecho", "db", "spairs", "gmod"} {
		if m.env.RawGetString(name) == glua.LNil {
			t.Errorf("Mudlet's library did not define %s", name)
		}
	}
	// dofile is Mudlet's again after the boot
	if fn, ok := m.env.RawGetString("dofile").(*glua.LFunction); !ok || fn == nil {
		t.Error("dofile")
	}
}

// One-file modules too; a plan whose modules are all Mudlet's boots exactly as before.
func TestLayerOneFileModuleAndAllMudlet(t *testing.T) {
	_, m, _ := newTestLayerWith(t, false, func(o *Options, _ string) {
		o.Modules = planFor(t, "CursorShapes", `mudlet = mudlet or {}; mudlet.cursor = { Ours = 42 }`)
	})
	cur, _ := m.env.RawGetString("mudlet").(*glua.LTable).RawGetString("cursor").(*glua.LTable)
	if m.Err() != nil || cur == nil || cur.RawGetString("Ours") != glua.LNumber(42) || cur.RawGetString("Arrow") != glua.LNil {
		t.Fatalf("cursor %v err %v", cur, m.Err())
	}
	_, m, _ = newTestLayerWith(t, false, func(o *Options, _ string) {
		o.Modules = func() (*resolve.State, string) { return &resolve.State{ID: "main", LuaGlobal: true}, "" }
	})
	cur, _ = m.env.RawGetString("mudlet").(*glua.LTable).RawGetString("cursor").(*glua.LTable)
	if m.Err() != nil || cur == nil || cur.RawGetString("Arrow") != glua.LNumber(0) {
		t.Fatalf("all Mudlet's: cursor %v err %v", cur, m.Err())
	}
}

// Resolved to ours with mudlet-compat missing: the layer says so instead of half-loading.
func TestLayerOursMissing(t *testing.T) {
	h := newFakeHost()
	rt := lua.New(h, lua.Options{Clock: h.clock, MaxInstructions: -1, MaxHeapGrowth: -1})
	t.Cleanup(rt.Close)
	m := New(Options{World: "w", Dir: testLib, Modules: planFor(t, "DB", "")})
	err := rt.Use(m)
	if err == nil || !strings.Contains(err.Error(), "WaypointMU's own DB") {
		t.Fatalf("install: %v", err)
	}
}
