package themes

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/waypointmu/waypointmu/themes"
)

func TestFolderAndFile(t *testing.T) {
	m := New(t.TempDir() + "/themes")
	n := len(themes.Standard())
	if s := m.Load(); len(s.Themes) != n || len(s.Problems) != 0 {
		t.Fatalf("empty: %+v", s)
	}
	b, err := m.Export("dark")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Save("solar", `{"a":1}`); err == nil {
		t.Fatal("invalid theme accepted")
	}
	if err := m.Save("../x", string(b)); err == nil {
		t.Fatal("bad id accepted")
	}
	if err := m.Save("dark", string(b)); err != nil {
		t.Fatal(err)
	}
	if s := m.Load(); len(s.Themes) != n || s.Themes[1].File != "dark.json" {
		t.Fatalf("override: %+v", s)
	}
	if err := m.Delete("dark"); err != nil {
		t.Fatal(err)
	}
	if s := m.Load(); s.Themes[1].File != "" {
		t.Fatal("not deleted")
	}
}

// The browser preview's engine (and the frontend tests) use copies of the standard themes.
func TestMockThemesMatchStandard(t *testing.T) {
	for _, want := range themes.Standard() {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "waypointmu-ui-common", "src", "api", "mock-themes", want.ID+".json"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := themes.Parse(b)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("mock-themes/%s.json differs from the engine's themes/standard/%s.json: copy it over", want.ID, want.ID)
		}
	}
}
