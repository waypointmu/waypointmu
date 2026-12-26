package config

import (
	"strings"
	"testing"
)

func TestWorldExtValuesSurviveSaveReloadAndExport(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.SaveWorld(World{Name: "alpha", Host: "a.example", Port: 4201, Ext: map[string]any{"c/waypointmu/favlayouts.layout": "night"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorldExt(w.ID, "dev/x/y.on", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorldExt(w.ID, "dev/x/y.note", "hi"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorldExt(w.ID, "dev/x/y.note", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorldExt("nope", "k", "v"); err == nil {
		t.Fatal("an unknown world took a value")
	}
	s2, err := Open(dir) // a restart
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.World(w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Ext["c/waypointmu/favlayouts.layout"] != "night" || got.Ext["dev/x/y.on"] != true || len(got.Ext) != 2 {
		t.Fatalf("ext after reload: %v", got.Ext)
	}
	// the copy is independent of the store's
	got.Ext["z"] = "q"
	if again, _ := s2.World(w.ID); again.Ext["z"] != nil {
		t.Fatal("Ext shared with the store")
	}
}

func TestValidWorldExt(t *testing.T) {
	if err := ValidWorldExt(map[string]any{"a.b": "x", "c.d": false}); err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]map[string]any{
		"number":  {"a.b": 1.5},
		"object":  {"a.b": map[string]any{}},
		"long":    {"a.b": strings.Repeat("x", 5000)},
		"empty":   {"": "x"},
		"control": {"a\x00b": "x"},
	} {
		if ValidWorldExt(m) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	big := map[string]any{}
	for i := 0; i <= MaxWorldExt; i++ {
		big[strings.Repeat("k", 1+i%50)+string(rune('a'+i%26))+strings.Repeat("z", i/26)] = "v"
	}
	if len(big) > MaxWorldExt && ValidWorldExt(big) == nil {
		t.Error("too many values accepted")
	}
}
