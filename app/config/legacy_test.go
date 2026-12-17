package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The old folders (the client's own, then squatClient's) are read once into ~/.wpmu and never
// changed.
func TestMigrateOnce(t *testing.T) {
	legacy, old, dir := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), ".wpmu")
	if err := os.WriteFile(filepath.Join(legacy, "worlds.json"), []byte(`{"version":1,"worlds":[{"id":"a","name":"A","host":"h","port":1,"tlsVerify":"strict","encoding":"utf-8","via":"direct","notes":"n"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "settings.json"), []byte(`{"version":1,"settings":{"theme":"light"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(legacy, "history"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "history", "w-a.ndjson"), []byte(`{"id":1,"ts":1,"text":"look"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Migrate(dir, old, legacy)
	if err != nil || len(got) != 3 {
		t.Fatalf("migrate %v %v", got, err)
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ws := st.Worlds(); len(ws) != 1 || ws[0].Name != "A" || ws[0].ID != "a" || ws[0].Notes != "n" || st.Settings().Theme != "light" {
		t.Fatalf("worlds %+v", ws)
	}
	if _, err := os.Stat(filepath.Join(HistoryDir(dir), "w-a.ndjson")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "worlds.json")); err != nil {
		t.Fatal(err)
	}
	// a second start migrates nothing
	if got, err := Migrate(dir, old, legacy); err != nil || len(got) != 0 {
		t.Fatalf("second migrate %v %v", got, err)
	}
}
